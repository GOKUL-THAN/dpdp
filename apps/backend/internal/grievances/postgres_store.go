package grievances

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/rights"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	Pool *pgxpool.Pool
}

var _ Store = (*PostgresStore)(nil)

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

func (s *PostgresStore) begin(ctx context.Context, tenantID string) (pgx.Tx, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func dbConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23503" || pgErr.Code == "23514") {
		return ErrConflict
	}
	return err
}

func insertEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, complaintID,
	actor, action string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO grievance_events
		(id,tenant_id,organisation_id,complaint_id,action,actor_subject,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)`,
		uuid.NewString(), tenantID, organisationID, complaintID, action, actor, encoded)
	return err
}

const ruleColumns = `id::text,organisation_id,jurisdiction_code,category,source_type,source_reference,
	legal_citation,official_source_url,version,deadline_amount,deadline_unit,deadline_starts,
	deadline_start_day,deadline_timezone,excluded_weekdays,
	COALESCE(ARRAY(SELECT to_char(holiday,'YYYY-MM-DD')
		FROM unnest(holiday_dates) AS holidays(holiday)),'{}'),
	escalation_lead_hours,escalation_target,effective_from,effective_to,review_status,
	COALESCE(reviewed_by,''),active,created_at,created_by`

func scanRule(row interface{ Scan(...any) error }) (TimelineRule, error) {
	var item TimelineRule
	err := row.Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode, &item.Category,
		&item.SourceType, &item.SourceReference, &item.LegalCitation, &item.OfficialSourceURL,
		&item.Version, &item.DeadlineAmount, &item.DeadlineUnit, &item.DeadlineStarts,
		&item.DeadlineStartDay, &item.DeadlineTimezone, &item.ExcludedWeekdays, &item.HolidayDates,
		&item.EscalationLeadHours, &item.EscalationTarget, &item.EffectiveFrom, &item.EffectiveTo,
		&item.ReviewStatus, &item.ReviewedBy, &item.Active, &item.CreatedAt, &item.CreatedBy)
	return item, err
}

func (s *PostgresStore) ListRules(ctx context.Context, tenantID, organisationID, jurisdictionCode,
	category string, activeOnly bool) ([]TimelineRule, error) {
	if !validID(organisationID) ||
		(jurisdictionCode != "" && !rights.ValidJurisdictionCode(jurisdictionCode)) ||
		(category != "" && !ValidCategory(category)) {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+ruleColumns+` FROM grievance_timeline_rules
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR jurisdiction_code=$3) AND ($4='' OR category=$4)
		  AND (NOT $5 OR (active AND review_status='approved'
		    AND effective_from<=(CURRENT_TIMESTAMP AT TIME ZONE deadline_timezone)::date
		    AND (effective_to IS NULL OR effective_to>=(CURRENT_TIMESTAMP AT TIME ZONE deadline_timezone)::date)))
		ORDER BY jurisdiction_code,category,version DESC`,
		tenantID, organisationID, jurisdictionCode, category, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]TimelineRule, 0)
	for rows.Next() {
		item, scanErr := scanRule(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func parseHolidayDates(values []string) ([]time.Time, error) {
	dates := make([]time.Time, 0, len(values))
	for _, value := range values {
		date, err := time.Parse("2006-01-02", value)
		if err != nil {
			return nil, ErrInvalidInput
		}
		dates = append(dates, date)
	}
	return dates, nil
}

func (s *PostgresStore) CreateRule(ctx context.Context, tenantID, actor string,
	input TimelineRuleInput) (TimelineRule, error) {
	if ValidateTimelineRule(input) != nil || strings.TrimSpace(actor) == "" {
		return TimelineRule{}, ErrInvalidInput
	}
	if input.ExcludedWeekdays == nil {
		input.ExcludedWeekdays = []int16{}
	}
	if input.HolidayDates == nil {
		input.HolidayDates = []string{}
	}
	holidays, err := parseHolidayDates(input.HolidayDates)
	if err != nil {
		return TimelineRule{}, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return TimelineRule{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanRule(tx.QueryRow(ctx, `INSERT INTO grievance_timeline_rules
		(id,tenant_id,organisation_id,jurisdiction_code,category,source_type,source_reference,
		 legal_citation,official_source_url,version,deadline_amount,deadline_unit,deadline_starts,
		 deadline_start_day,deadline_timezone,excluded_weekdays,holiday_dates,
		 escalation_lead_hours,escalation_target,effective_from,effective_to,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
		RETURNING `+ruleColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.JurisdictionCode, input.Category,
		input.SourceType, strings.TrimSpace(input.SourceReference), strings.TrimSpace(input.LegalCitation),
		strings.TrimSpace(input.OfficialSourceURL), input.Version, input.DeadlineAmount,
		input.DeadlineUnit, input.DeadlineStarts, input.DeadlineStartDay, input.DeadlineTimezone,
		input.ExcludedWeekdays, holidays, input.EscalationLeadHours, strings.TrimSpace(input.EscalationTarget),
		input.EffectiveFrom, input.EffectiveTo, actor))
	if err != nil {
		return TimelineRule{}, dbConflict(err)
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ReviewRule(ctx context.Context, tenantID, ruleID, reviewer string,
	approved bool, rationale string) (TimelineRule, error) {
	if !validID(ruleID) || strings.TrimSpace(reviewer) == "" ||
		len(strings.TrimSpace(rationale)) < 10 || len(rationale) > 2000 {
		return TimelineRule{}, ErrInvalidInput
	}
	status, decision := "rejected", "rejected"
	if approved {
		status, decision = "approved", "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return TimelineRule{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanRule(tx.QueryRow(ctx, `UPDATE grievance_timeline_rules SET review_status=$1,
		reviewed_by=$2,reviewed_at=NOW()
		WHERE tenant_id=$3 AND id=$4 AND review_status='draft' AND created_by<>$2
		RETURNING `+ruleColumns, status, reviewer, tenantID, ruleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return TimelineRule{}, ErrConflict
	}
	if err != nil {
		return TimelineRule{}, dbConflict(err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO grievance_timeline_rule_reviews
		(id,tenant_id,organisation_id,rule_id,decision,rationale,reviewer_subject)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uuid.NewString(), tenantID, item.OrganisationID, item.ID, decision, strings.TrimSpace(rationale), reviewer)
	if err != nil {
		return TimelineRule{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ActivateRule(ctx context.Context, tenantID, ruleID string, active bool) (TimelineRule, error) {
	if !validID(ruleID) {
		return TimelineRule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return TimelineRule{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "LOCK TABLE grievance_timeline_rules IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return TimelineRule{}, err
	}
	item, err := scanRule(tx.QueryRow(ctx, `UPDATE grievance_timeline_rules r SET active=$1
		WHERE r.tenant_id=$2 AND r.id=$3 AND (
			NOT $1 OR (
				r.review_status='approved'
				AND r.effective_from<=(CURRENT_TIMESTAMP AT TIME ZONE r.deadline_timezone)::date
				AND (r.effective_to IS NULL OR
					r.effective_to>=(CURRENT_TIMESTAMP AT TIME ZONE r.deadline_timezone)::date)
				AND NOT EXISTS (
					SELECT 1 FROM grievance_timeline_rules other
					WHERE other.tenant_id=r.tenant_id AND other.organisation_id=r.organisation_id
					  AND other.jurisdiction_code=r.jurisdiction_code AND other.category=r.category
					  AND other.active AND other.id<>r.id
					  AND daterange(other.effective_from,COALESCE(other.effective_to+1,'infinity'::date),'[)')
					      && daterange(r.effective_from,COALESCE(r.effective_to+1,'infinity'::date),'[)')
				)
			)
		)
		RETURNING `+ruleColumns, active, tenantID, ruleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return TimelineRule{}, ErrConflict
	}
	if err != nil {
		return TimelineRule{}, dbConflict(err)
	}
	return item, dbConflict(tx.Commit(ctx))
}

const complaintColumns = `id::text,organisation_id,reference::text,source,category,jurisdiction_code,
	jurisdiction_basis,timeline_rule_id::text,timeline_rule_version,reporter_name,reporter_email,
	subject_reference,description,status,assigned_department,assigned_officer,deadline_at,
	escalation_due_at,escalation_level,escalation_target,resolution,
	COALESCE(resolution_proposed_by,''),COALESCE(resolved_by,''),received_at,triaged_at,
	resolved_at,created_by,updated_at`

func scanComplaint(row interface{ Scan(...any) error }) (Complaint, error) {
	var item Complaint
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Reference, &item.Source,
		&item.Category, &item.JurisdictionCode, &item.JurisdictionBasis,
		&item.TimelineRuleID, &item.TimelineRuleVersion, &item.ReporterName, &item.ReporterEmail,
		&item.SubjectReference, &item.Description, &item.Status, &item.AssignedDepartment,
		&item.AssignedOfficer, &item.DeadlineAt, &item.EscalationDueAt, &item.EscalationLevel,
		&item.EscalationTarget, &item.Resolution, &item.ResolutionProposedBy, &item.ResolvedBy,
		&item.ReceivedAt, &item.TriagedAt, &item.ResolvedAt, &item.CreatedBy, &item.UpdatedAt)
	return item, err
}

func readRule(ctx context.Context, tx pgx.Tx, tenantID, organisationID, ruleID string) (TimelineRule, error) {
	item, err := scanRule(tx.QueryRow(ctx, `SELECT `+ruleColumns+` FROM grievance_timeline_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, ruleID))
	if errors.Is(err, pgx.ErrNoRows) {
		return TimelineRule{}, ErrNotFound
	}
	return item, err
}

func selectActiveRule(ctx context.Context, tx pgx.Tx, tenantID, organisationID, jurisdictionCode,
	category string) (TimelineRule, error) {
	item, err := scanRule(tx.QueryRow(ctx, `SELECT `+ruleColumns+` FROM grievance_timeline_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3 AND category=$4
		  AND active AND review_status='approved'
		  AND effective_from<=(CURRENT_TIMESTAMP AT TIME ZONE deadline_timezone)::date
		  AND (effective_to IS NULL OR
		    effective_to>=(CURRENT_TIMESTAMP AT TIME ZONE deadline_timezone)::date)
		ORDER BY version DESC,effective_from DESC LIMIT 1`,
		tenantID, organisationID, jurisdictionCode, category))
	if errors.Is(err, pgx.ErrNoRows) {
		return TimelineRule{}, ErrNotFound
	}
	return item, err
}

func deadlineForRule(rule TimelineRule, receivedAt, triagedAt time.Time) (*time.Time, *time.Time, error) {
	var start time.Time
	switch rule.DeadlineStarts {
	case "received":
		start = receivedAt
	case "triaged":
		if triagedAt.IsZero() {
			return nil, nil, nil
		}
		start = triagedAt
	default:
		return nil, nil, ErrInvalidInput
	}
	deadline, err := ComputeDeadline(start, rule)
	if err != nil {
		return nil, nil, err
	}
	escalationDue := (*time.Time)(nil)
	if rule.EscalationLeadHours > 0 {
		escalation := deadline.Add(-time.Duration(rule.EscalationLeadHours) * time.Hour)
		escalationDue = &escalation
	}
	return &deadline, escalationDue, nil
}

func createComplaint(ctx context.Context, tx pgx.Tx, tenantID, actor string, input ComplaintInput,
	source, tokenHash string) (Complaint, error) {
	rule, err := selectActiveRule(ctx, tx, tenantID, input.OrganisationID,
		input.JurisdictionCode, input.Category)
	if err != nil {
		return Complaint{}, err
	}
	now := time.Now().UTC()
	deadline, escalationDue, err := deadlineForRule(rule, now, time.Time{})
	if err != nil {
		return Complaint{}, err
	}
	item := Complaint{
		ID: uuid.NewString(), OrganisationID: input.OrganisationID, Reference: uuid.NewString(),
		Source: source, Category: input.Category, JurisdictionCode: input.JurisdictionCode,
		JurisdictionBasis: strings.TrimSpace(input.JurisdictionBasis), TimelineRuleID: rule.ID,
		TimelineRuleVersion: rule.Version, ReporterName: strings.TrimSpace(input.ReporterName),
		ReporterEmail: strings.TrimSpace(input.ReporterEmail), SubjectReference: strings.TrimSpace(input.SubjectReference),
		Description: strings.TrimSpace(input.Description), Status: "received", DeadlineAt: deadline,
		EscalationDueAt: escalationDue, EscalationTarget: rule.EscalationTarget,
		ReceivedAt: now, CreatedBy: actor, UpdatedAt: now,
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_complaints
		(id,tenant_id,organisation_id,reference,source,tracking_token_hash,category,jurisdiction_code,
		 jurisdiction_basis,timeline_rule_id,timeline_rule_version,reporter_name,reporter_email,
		 subject_reference,description,deadline_at,escalation_due_at,escalation_target,created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::text,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		item.ID, tenantID, item.OrganisationID, item.Reference, source, tokenHash,
		item.Category, item.JurisdictionCode, item.JurisdictionBasis, item.TimelineRuleID,
		item.TimelineRuleVersion, item.ReporterName, item.ReporterEmail, item.SubjectReference,
		item.Description, item.DeadlineAt, item.EscalationDueAt, item.EscalationTarget, actor)
	if err != nil {
		return Complaint{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, item.OrganisationID, item.ID, actor,
		"complaint_registered", map[string]any{
			"source": source, "category": item.Category, "jurisdiction_code": item.JurisdictionCode,
			"timeline_rule_id": item.TimelineRuleID, "timeline_rule_version": item.TimelineRuleVersion,
		}); err != nil {
		return Complaint{}, err
	}
	return item, nil
}

func (s *PostgresStore) CreateComplaint(ctx context.Context, tenantID, actor string,
	input ComplaintInput) (Complaint, error) {
	if ValidateComplaintInput(input) != nil || strings.TrimSpace(actor) == "" {
		return Complaint{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Complaint{}, err
	}
	defer tx.Rollback(ctx)
	item, err := createComplaint(ctx, tx, tenantID, actor, input, "staff", "")
	if err != nil {
		return Complaint{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func newTrackingToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func (s *PostgresStore) SubmitPublicComplaint(ctx context.Context, tenantID string,
	input ComplaintInput) (PublicReceipt, error) {
	if ValidateComplaintInput(input) != nil {
		return PublicReceipt{}, ErrInvalidInput
	}
	token, err := newTrackingToken()
	if err != nil {
		return PublicReceipt{}, err
	}
	hash := sha256.Sum256([]byte(token))
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return PublicReceipt{}, err
	}
	defer tx.Rollback(ctx)
	item, err := createComplaint(ctx, tx, tenantID, "public-portal", input,
		"public_portal", hex.EncodeToString(hash[:]))
	if err != nil {
		return PublicReceipt{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return PublicReceipt{}, dbConflict(err)
	}
	return PublicReceipt{Reference: item.Reference, TrackingToken: token,
		Status: item.Status, DeadlineAt: item.DeadlineAt, ReceivedAt: item.ReceivedAt}, nil
}

func (s *PostgresStore) GetPublicStatus(ctx context.Context, tenantID, organisationID,
	reference, token string) (PublicStatus, error) {
	if !validID(organisationID) || !validID(reference) || token == "" || len(token) > 256 {
		return PublicStatus{}, ErrNotFound
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return PublicStatus{}, err
	}
	defer tx.Rollback(ctx)
	var result PublicStatus
	var expectedHash string
	err = tx.QueryRow(ctx, `SELECT reference::text,category,jurisdiction_code,status,deadline_at,
		CASE WHEN status='resolved' THEN resolution ELSE '' END,
		received_at,updated_at,COALESCE(tracking_token_hash,'')
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND reference=$3`,
		tenantID, organisationID, reference).Scan(&result.Reference, &result.Category,
		&result.JurisdictionCode, &result.Status, &result.DeadlineAt, &result.Resolution,
		&result.ReceivedAt, &result.UpdatedAt, &expectedHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicStatus{}, ErrNotFound
	}
	if err != nil {
		return PublicStatus{}, err
	}
	actualHash := sha256.Sum256([]byte(token))
	expected, err := hex.DecodeString(expectedHash)
	if err != nil || len(expected) != len(actualHash) ||
		subtle.ConstantTimeCompare(actualHash[:], expected) != 1 {
		return PublicStatus{}, ErrNotFound
	}
	rows, err := tx.Query(ctx, `SELECT subject,message,created_at FROM grievance_communications
		WHERE tenant_id=$1 AND organisation_id=$2 AND complaint_id=(
			SELECT id FROM privacy_complaints
			WHERE tenant_id=$1 AND organisation_id=$2 AND reference=$3)
		  AND direction='outbound' AND visibility='public'
		ORDER BY created_at,id`, tenantID, organisationID, reference)
	if err != nil {
		return PublicStatus{}, err
	}
	result.Messages = make([]PublicMessage, 0)
	for rows.Next() {
		var message PublicMessage
		if err = rows.Scan(&message.Subject, &message.Message, &message.CreatedAt); err != nil {
			rows.Close()
			return PublicStatus{}, err
		}
		result.Messages = append(result.Messages, message)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return PublicStatus{}, err
	}
	rows.Close()
	return result, tx.Commit(ctx)
}

func (s *PostgresStore) ListComplaints(ctx context.Context, tenantID, organisationID,
	actor string, manager bool, status string, limit int) ([]Complaint, error) {
	if !validID(organisationID) || strings.TrimSpace(actor) == "" || limit < 1 || limit > 500 {
		return nil, ErrInvalidInput
	}
	if status != "" && !oneOf(status, "received", "triaged", "investigating",
		"awaiting_complainant", "escalated", "resolution_pending_review", "resolved", "withdrawn") {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+complaintColumns+` FROM privacy_complaints
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3 OR assigned_officer=$4)
		  AND ($5='' OR status=$5)
		ORDER BY (deadline_at IS NULL),deadline_at,received_at DESC,id
		LIMIT $6`, tenantID, organisationID, manager, actor, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Complaint, 0)
	for rows.Next() {
		item, scanErr := scanComplaint(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ApplyAction(ctx context.Context, tenantID, organisationID, actor string,
	manager bool, input ActionInput) (Complaint, error) {
	if ValidateAction(input) != nil || input.OrganisationID != organisationID ||
		strings.TrimSpace(actor) == "" {
		return Complaint{}, ErrInvalidInput
	}
	if (input.Action == "assign" || input.Action == "triage" || input.Action == "reopen" ||
		input.Action == "withdraw") && !manager {
		return Complaint{}, ErrConflict
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Complaint{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanComplaint(tx.QueryRow(ctx, `SELECT `+complaintColumns+`
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, input.ComplaintID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Complaint{}, ErrNotFound
	}
	if err != nil {
		return Complaint{}, err
	}
	if !manager && item.AssignedOfficer != actor {
		return Complaint{}, ErrNotFound
	}
	now := time.Now().UTC()
	details := map[string]any{"note": strings.TrimSpace(input.Note)}
	eventAction := input.Action
	switch input.Action {
	case "triage":
		if item.Status != "received" {
			return Complaint{}, ErrConflict
		}
		rule := TimelineRule{}
		if input.Category == item.Category && input.JurisdictionCode == item.JurisdictionCode {
			rule, err = readRule(ctx, tx, tenantID, organisationID, item.TimelineRuleID)
		} else {
			rule, err = selectActiveRule(ctx, tx, tenantID, organisationID,
				input.JurisdictionCode, input.Category)
		}
		if err != nil {
			return Complaint{}, err
		}
		deadline, escalationDue, deadlineErr := deadlineForRule(rule, item.ReceivedAt, now)
		if deadlineErr != nil {
			return Complaint{}, deadlineErr
		}
		item.Category, item.JurisdictionCode = input.Category, input.JurisdictionCode
		item.JurisdictionBasis = strings.TrimSpace(input.JurisdictionBasis)
		item.TimelineRuleID, item.TimelineRuleVersion = rule.ID, rule.Version
		item.DeadlineAt, item.EscalationDueAt = deadline, escalationDue
		item.EscalationTarget = rule.EscalationTarget
		item.TriagedAt = &now
		item.AssignedDepartment, item.AssignedOfficer = strings.TrimSpace(input.Department), strings.TrimSpace(input.Officer)
		item.Status = "triaged"
		details["category"], details["jurisdiction_code"] = item.Category, item.JurisdictionCode
		details["timeline_rule_id"], details["timeline_rule_version"] = rule.ID, rule.Version
		details["assigned_department"], details["assigned_officer"] = item.AssignedDepartment, item.AssignedOfficer
		details["escalation_due_at"], details["escalation_target"] = item.EscalationDueAt, item.EscalationTarget
	case "assign":
		if item.Status == "resolved" || item.Status == "withdrawn" || item.Status == "received" {
			return Complaint{}, ErrConflict
		}
		item.AssignedDepartment, item.AssignedOfficer = strings.TrimSpace(input.Department), strings.TrimSpace(input.Officer)
		details["assigned_department"], details["assigned_officer"] = item.AssignedDepartment, item.AssignedOfficer
	case "start_investigation":
		if item.Status != "triaged" {
			return Complaint{}, ErrConflict
		}
		item.Status = "investigating"
	case "await_complainant":
		if item.Status != "investigating" {
			return Complaint{}, ErrConflict
		}
		item.Status = "awaiting_complainant"
	case "resume":
		if item.Status != "awaiting_complainant" && item.Status != "escalated" {
			return Complaint{}, ErrConflict
		}
		item.Status = "investigating"
	case "escalate":
		if item.Status != "triaged" && item.Status != "investigating" &&
			item.Status != "awaiting_complainant" && item.Status != "escalated" {
			return Complaint{}, ErrConflict
		}
		if item.EscalationLevel >= 5 {
			return Complaint{}, ErrConflict
		}
		item.Status = "escalated"
		item.EscalationLevel++
		item.EscalationTarget = strings.TrimSpace(input.EscalationTarget)
		details["escalation_level"], details["escalation_target"] = item.EscalationLevel, item.EscalationTarget
	case "propose_resolution":
		if item.Status != "investigating" && item.Status != "escalated" {
			return Complaint{}, ErrConflict
		}
		item.Status, item.Resolution, item.ResolutionProposedBy = "resolution_pending_review",
			strings.TrimSpace(input.Resolution), actor
	case "withdraw":
		if item.Status == "resolved" || item.Status == "withdrawn" {
			return Complaint{}, ErrConflict
		}
		item.Status = "withdrawn"
	case "reopen":
		if item.Status != "resolved" {
			return Complaint{}, ErrConflict
		}
		item.Status, item.ResolvedBy, item.ResolvedAt = "investigating", "", nil
	default:
		return Complaint{}, ErrInvalidInput
	}
	item.UpdatedAt = now
	_, err = tx.Exec(ctx, `UPDATE privacy_complaints SET
		category=$4,jurisdiction_code=$5,jurisdiction_basis=$6,timeline_rule_id=$7,
		timeline_rule_version=$8,status=$9,assigned_department=$10,assigned_officer=$11,
		deadline_at=$12,escalation_due_at=$13,escalation_level=$14,escalation_target=$15,
		resolution=$16,resolution_proposed_by=NULLIF($17,''),resolved_by=NULLIF($18,''),
		triaged_at=$19,resolved_at=$20,updated_at=$21
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, item.ID, item.Category, item.JurisdictionCode,
		item.JurisdictionBasis, item.TimelineRuleID, item.TimelineRuleVersion, item.Status,
		item.AssignedDepartment, item.AssignedOfficer, item.DeadlineAt, item.EscalationDueAt,
		item.EscalationLevel, item.EscalationTarget, item.Resolution,
		item.ResolutionProposedBy, item.ResolvedBy, item.TriagedAt, item.ResolvedAt, now)
	if err != nil {
		return Complaint{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, item.ID, actor, eventAction, details); err != nil {
		return Complaint{}, err
	}
	item, err = scanComplaint(tx.QueryRow(ctx, `SELECT `+complaintColumns+`
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, item.ID))
	if err != nil {
		return Complaint{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ReviewResolution(ctx context.Context, tenantID, actor string,
	input ResolutionReview) (Complaint, error) {
	if ValidateResolutionReview(input) != nil || strings.TrimSpace(actor) == "" {
		return Complaint{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Complaint{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanComplaint(tx.QueryRow(ctx, `SELECT `+complaintColumns+`
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ComplaintID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Complaint{}, ErrNotFound
	}
	if err != nil {
		return Complaint{}, err
	}
	if item.Status != "resolution_pending_review" || item.ResolutionProposedBy == actor {
		return Complaint{}, ErrConflict
	}
	now := time.Now().UTC()
	eventAction := "resolution_rejected"
	if input.Decision == "approve" {
		item.Status, item.ResolvedBy, item.ResolvedAt = "resolved", actor, &now
		eventAction = "resolution_approved"
	} else {
		item.Status = "investigating"
	}
	item.UpdatedAt = now
	_, err = tx.Exec(ctx, `UPDATE privacy_complaints SET status=$4,
		resolved_by=NULLIF($5,''),resolved_at=$6,updated_at=$7
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, item.ID, item.Status, item.ResolvedBy, item.ResolvedAt, now)
	if err != nil {
		return Complaint{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, item.ID, actor, eventAction,
		map[string]any{"rationale": strings.TrimSpace(input.Rationale)}); err != nil {
		return Complaint{}, err
	}
	item, err = scanComplaint(tx.QueryRow(ctx, `SELECT `+complaintColumns+`
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, item.ID))
	if err != nil {
		return Complaint{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) GetByReference(ctx context.Context, tenantID, organisationID,
	reference string) (Complaint, error) {
	if !validID(organisationID) || !validID(reference) {
		return Complaint{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Complaint{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanComplaint(tx.QueryRow(ctx, `SELECT `+complaintColumns+`
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND reference=$3`,
		tenantID, organisationID, reference))
	if errors.Is(err, pgx.ErrNoRows) {
		return Complaint{}, ErrNotFound
	}
	if err != nil {
		return Complaint{}, err
	}
	return item, tx.Commit(ctx)
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
