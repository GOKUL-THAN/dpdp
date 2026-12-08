package rights

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	Pool *pgxpool.Pool
}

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

func (s *PostgresStore) ListRules(ctx context.Context, tenantID, organisationID, jurisdictionCode string, activeOnly bool) ([]Rule, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,jurisdiction_code,right_code,display_name,
		legal_citation,official_source_url,version,deadline_amount,deadline_unit,deadline_starts,
		deadline_start_day,deadline_timezone,excluded_weekdays,
		COALESCE(ARRAY(SELECT to_char(day,'YYYY-MM-DD') FROM unnest(holiday_dates) AS day),'{}'),
		applicability,exemption_codes,effective_from,effective_to,review_status,
		COALESCE(reviewed_by,''),active,created_at
		FROM individual_rights_rules
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR jurisdiction_code=$3)
		  AND (NOT $4 OR (active AND review_status='approved'
		    AND effective_from<=CURRENT_DATE AND (effective_to IS NULL OR effective_to>=CURRENT_DATE)))
		ORDER BY jurisdiction_code,right_code,version DESC`,
		tenantID, organisationID, jurisdictionCode, activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := make([]Rule, 0)
	for rows.Next() {
		rule, scanErr := scanRule(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		rules = append(rules, rule)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return rules, tx.Commit(ctx)
}

func scanRule(row interface{ Scan(...any) error }) (Rule, error) {
	var rule Rule
	err := row.Scan(&rule.ID, &rule.OrganisationID, &rule.JurisdictionCode, &rule.RightCode,
		&rule.DisplayName, &rule.LegalCitation, &rule.OfficialSourceURL, &rule.Version,
		&rule.DeadlineAmount, &rule.DeadlineUnit, &rule.DeadlineStarts, &rule.DeadlineStartDay,
		&rule.DeadlineTimezone, &rule.ExcludedWeekdays, &rule.HolidayDates,
		&rule.Applicability, &rule.ExemptionCodes, &rule.EffectiveFrom, &rule.EffectiveTo,
		&rule.ReviewStatus, &rule.ReviewedBy, &rule.Active, &rule.CreatedAt)
	return rule, err
}

func (s *PostgresStore) CreateRule(ctx context.Context, tenantID, actor string, input RuleInput) (Rule, error) {
	if err := ValidateRule(input); err != nil {
		return Rule{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Rule{}, errors.New("rule creator is required")
	}
	if input.HolidayDates == nil {
		input.HolidayDates = []string{}
	}
	if input.ExemptionCodes == nil {
		input.ExemptionCodes = []string{}
	}
	holidayDates, err := parseHolidayDates(input.HolidayDates)
	if err != nil {
		return Rule{}, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback(ctx)
	var rule Rule
	err = tx.QueryRow(ctx, `INSERT INTO individual_rights_rules
		(id,tenant_id,organisation_id,jurisdiction_code,right_code,display_name,legal_citation,
		 official_source_url,version,deadline_amount,deadline_unit,deadline_starts,
		 deadline_start_day,deadline_timezone,excluded_weekdays,holiday_dates,
		 applicability,exemption_codes,effective_from,effective_to,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
		RETURNING id,organisation_id,jurisdiction_code,right_code,display_name,legal_citation,
		 official_source_url,version,deadline_amount,deadline_unit,deadline_starts,
		 deadline_start_day,deadline_timezone,excluded_weekdays,
		 COALESCE(ARRAY(SELECT to_char(day,'YYYY-MM-DD') FROM unnest(holiday_dates) AS day),'{}'),
		 applicability,exemption_codes,effective_from,effective_to,review_status,
		 COALESCE(reviewed_by,''),active,created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.JurisdictionCode, input.RightCode,
		input.DisplayName, input.LegalCitation, input.OfficialSourceURL, input.Version,
		input.DeadlineAmount, input.DeadlineUnit, input.DeadlineStarts, input.DeadlineStartDay,
		input.DeadlineTimezone, input.ExcludedWeekdays, holidayDates, input.Applicability, input.ExemptionCodes,
		input.EffectiveFrom, input.EffectiveTo, actor).
		Scan(&rule.ID, &rule.OrganisationID, &rule.JurisdictionCode, &rule.RightCode,
			&rule.DisplayName, &rule.LegalCitation, &rule.OfficialSourceURL, &rule.Version,
			&rule.DeadlineAmount, &rule.DeadlineUnit, &rule.DeadlineStarts, &rule.DeadlineStartDay,
			&rule.DeadlineTimezone, &rule.ExcludedWeekdays, &rule.HolidayDates,
			&rule.Applicability, &rule.ExemptionCodes, &rule.EffectiveFrom, &rule.EffectiveTo,
			&rule.ReviewStatus, &rule.ReviewedBy, &rule.Active, &rule.CreatedAt)
	if err != nil {
		return Rule{}, err
	}
	rule.CreatedBy = actor
	return rule, tx.Commit(ctx)
}

func parseHolidayDates(values []string) ([]time.Time, error) {
	dates := make([]time.Time, 0, len(values))
	for _, value := range values {
		parsed, err := time.Parse("2006-01-02", value)
		if err != nil {
			return nil, errors.New("business-day holidays must use YYYY-MM-DD")
		}
		dates = append(dates, parsed)
	}
	return dates, nil
}

func (s *PostgresStore) ReviewRule(ctx context.Context, tenantID, ruleID, reviewer string, approved bool) (Rule, error) {
	if strings.TrimSpace(reviewer) == "" {
		return Rule{}, errors.New("reviewer is required")
	}
	decision := "rejected"
	status := "rejected"
	if approved {
		decision = "approved"
		status = "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback(ctx)
	var rule Rule
	err = tx.QueryRow(ctx, `UPDATE individual_rights_rules SET review_status=$1,
		reviewed_by=$2,reviewed_at=NOW()
		WHERE tenant_id=$3 AND id=$4 AND review_status='draft' AND created_by<>$2
		RETURNING id,organisation_id,jurisdiction_code,right_code,display_name,legal_citation,
		 official_source_url,version,deadline_amount,deadline_unit,deadline_starts,
		 deadline_start_day,deadline_timezone,excluded_weekdays,
		 COALESCE(ARRAY(SELECT to_char(day,'YYYY-MM-DD') FROM unnest(holiday_dates) AS day),'{}'),
		 applicability,exemption_codes,effective_from,effective_to,review_status,
		 COALESCE(reviewed_by,''),active,created_at`,
		status, reviewer, tenantID, ruleID).Scan(&rule.ID, &rule.OrganisationID,
		&rule.JurisdictionCode, &rule.RightCode, &rule.DisplayName, &rule.LegalCitation,
		&rule.OfficialSourceURL, &rule.Version, &rule.DeadlineAmount, &rule.DeadlineUnit,
		&rule.DeadlineStarts, &rule.DeadlineStartDay, &rule.DeadlineTimezone, &rule.ExcludedWeekdays,
		&rule.HolidayDates, &rule.Applicability, &rule.ExemptionCodes,
		&rule.EffectiveFrom, &rule.EffectiveTo, &rule.ReviewStatus, &rule.ReviewedBy,
		&rule.Active, &rule.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rule{}, ErrConflict
	}
	if err != nil {
		return Rule{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO individual_rights_rule_reviews
		(id,tenant_id,organisation_id,rule_id,decision,reviewer_subject)
		VALUES ($1,$2,$3,$4,$5,$6)`, uuid.NewString(), tenantID, rule.OrganisationID,
		rule.ID, decision, reviewer); err != nil {
		return Rule{}, err
	}
	return rule, tx.Commit(ctx)
}

func (s *PostgresStore) ActivateRule(ctx context.Context, tenantID, ruleID string, active bool) (Rule, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "LOCK TABLE individual_rights_rules IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return Rule{}, err
	}
	var rule Rule
	err = tx.QueryRow(ctx, `UPDATE individual_rights_rules r SET active=$1
		WHERE r.tenant_id=$2 AND r.id=$3 AND (
			NOT $1 OR (
				r.review_status='approved' AND r.effective_from<=CURRENT_DATE
				AND (r.effective_to IS NULL OR r.effective_to>=CURRENT_DATE)
				AND NOT EXISTS (
					SELECT 1 FROM individual_rights_rules other
					WHERE other.tenant_id=r.tenant_id AND other.organisation_id=r.organisation_id
					  AND other.jurisdiction_code=r.jurisdiction_code AND other.right_code=r.right_code
					  AND other.active AND other.id<>r.id
					  AND other.effective_from<=COALESCE(r.effective_to,'infinity'::date)
					  AND COALESCE(other.effective_to,'infinity'::date)>=r.effective_from
				)
			)
		)
		RETURNING r.id,r.organisation_id,r.jurisdiction_code,r.right_code,r.display_name,
		 r.legal_citation,r.official_source_url,r.version,r.deadline_amount,r.deadline_unit,
		 r.deadline_starts,r.deadline_start_day,r.deadline_timezone,r.excluded_weekdays,
		 COALESCE(ARRAY(SELECT to_char(day,'YYYY-MM-DD') FROM unnest(r.holiday_dates) AS day),'{}'),
		 r.applicability,r.exemption_codes,r.effective_from,r.effective_to,r.review_status,
		 COALESCE(r.reviewed_by,''),r.active,r.created_at`, active, tenantID, ruleID).
		Scan(&rule.ID, &rule.OrganisationID, &rule.JurisdictionCode, &rule.RightCode,
			&rule.DisplayName, &rule.LegalCitation, &rule.OfficialSourceURL, &rule.Version,
			&rule.DeadlineAmount, &rule.DeadlineUnit, &rule.DeadlineStarts, &rule.DeadlineStartDay,
			&rule.DeadlineTimezone, &rule.ExcludedWeekdays, &rule.HolidayDates,
			&rule.Applicability, &rule.ExemptionCodes, &rule.EffectiveFrom, &rule.EffectiveTo,
			&rule.ReviewStatus, &rule.ReviewedBy, &rule.Active, &rule.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rule{}, ErrConflict
	}
	if err != nil {
		return Rule{}, err
	}
	return rule, tx.Commit(ctx)
}

func (s *PostgresStore) SubmitRequest(ctx context.Context, tenantID string, input SubmitInput) (PublicReceipt, error) {
	if err := ValidateSubmission(input); err != nil {
		return PublicReceipt{}, err
	}
	token, err := newAccessToken()
	if err != nil {
		return PublicReceipt{}, err
	}
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return PublicReceipt{}, err
	}
	defer tx.Rollback(ctx)
	var ruleID, starts, unit, startDay, timezone string
	var amount int
	var excludedWeekdays []int16
	var holidays []string
	err = tx.QueryRow(ctx, `SELECT id,deadline_starts,deadline_amount,deadline_unit,
		deadline_start_day,deadline_timezone,excluded_weekdays,
		COALESCE(ARRAY(SELECT to_char(day,'YYYY-MM-DD') FROM unnest(holiday_dates) AS day),'{}')
		FROM individual_rights_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3 AND right_code=$4
		  AND active AND review_status='approved' AND effective_from<=CURRENT_DATE
		  AND (effective_to IS NULL OR effective_to>=CURRENT_DATE)
		ORDER BY version DESC,effective_from DESC LIMIT 1`,
		tenantID, input.OrganisationID, input.JurisdictionCode, input.RightCode).
		Scan(&ruleID, &starts, &amount, &unit, &startDay, &timezone, &excludedWeekdays, &holidays)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicReceipt{}, ErrNotFound
	}
	if err != nil {
		return PublicReceipt{}, err
	}
	now := time.Now().UTC()
	var deadline *time.Time
	if starts == "received" {
		value, computeErr := ComputeDeadline(now, amount, unit, startDay, timezone, excludedWeekdays, holidays)
		if computeErr != nil {
			return PublicReceipt{}, computeErr
		}
		deadline = &value
	}
	requestID := uuid.NewString()
	reference := uuid.NewString()
	_, err = tx.Exec(ctx, `INSERT INTO individual_rights_requests
		(id,tenant_id,organisation_id,right_rule_id,request_reference,tracking_token_hash,
		 right_code,jurisdiction_code,jurisdiction_basis,requester_name,requester_email,
		 subject_reference,description,deadline_at,deadline_starts,deadline_timezone)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		requestID, tenantID, input.OrganisationID, ruleID, reference, hex.EncodeToString(tokenHash[:]),
		input.RightCode, input.JurisdictionCode, input.JurisdictionBasis, input.RequesterName,
		input.RequesterEmail, input.SubjectReference, input.Description, deadline, starts, timezone)
	if err != nil {
		return PublicReceipt{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, requestID, "submitted", "public-requester",
		map[string]any{"right_code": input.RightCode, "jurisdiction_code": input.JurisdictionCode}); err != nil {
		return PublicReceipt{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO individual_rights_notifications
		(id,tenant_id,organisation_id,request_id,message)
		VALUES ($1,$2,$3,$4,$5)`, uuid.NewString(), tenantID, input.OrganisationID,
		requestID, "Your request was received. Identity verification is still required."); err != nil {
		return PublicReceipt{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return PublicReceipt{}, err
	}
	return PublicReceipt{RequestReference: reference, AccessToken: token, Status: "submitted",
		IdentityStatus: "pending", DeadlineAt: deadline, DeadlineStarts: starts,
		DeadlineTimezone: timezone}, nil
}

func newAccessToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func (s *PostgresStore) GetPublicStatus(ctx context.Context, tenantID, organisationID, reference, accessToken string) (PublicStatus, error) {
	if accessToken == "" || len(accessToken) > 256 {
		return PublicStatus{}, ErrNotFound
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return PublicStatus{}, err
	}
	defer tx.Rollback(ctx)
	var output PublicStatus
	var expectedHash string
	err = tx.QueryRow(ctx, `SELECT request_reference,right_code,jurisdiction_code,status,identity_status,
		deadline_at,deadline_starts,deadline_timezone,resolution,received_at,updated_at,tracking_token_hash
		FROM individual_rights_requests
		WHERE tenant_id=$1 AND organisation_id=$2 AND request_reference=$3`,
		tenantID, organisationID, reference).Scan(&output.RequestReference, &output.RightCode,
		&output.JurisdictionCode, &output.Status, &output.IdentityStatus, &output.DeadlineAt,
		&output.DeadlineStarts, &output.DeadlineTimezone,
		&output.Resolution, &output.ReceivedAt, &output.UpdatedAt, &expectedHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicStatus{}, ErrNotFound
	}
	if err != nil {
		return PublicStatus{}, err
	}
	actual := sha256.Sum256([]byte(accessToken))
	expected, err := hex.DecodeString(expectedHash)
	if err != nil || len(expected) != len(actual) ||
		subtle.ConstantTimeCompare(actual[:], expected) != 1 {
		return PublicStatus{}, ErrNotFound
	}
	rows, err := tx.Query(ctx, `SELECT message,created_at FROM individual_rights_notifications
		WHERE tenant_id=$1 AND organisation_id=$2 AND request_id=(
			SELECT id FROM individual_rights_requests
			WHERE tenant_id=$1 AND organisation_id=$2 AND request_reference=$3)
		ORDER BY created_at,id`, tenantID, organisationID, reference)
	if err != nil {
		return PublicStatus{}, err
	}
	output.Notifications = make([]PublicNotification, 0)
	for rows.Next() {
		var notification PublicNotification
		if err = rows.Scan(&notification.Message, &notification.CreatedAt); err != nil {
			rows.Close()
			return PublicStatus{}, err
		}
		output.Notifications = append(output.Notifications, notification)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return PublicStatus{}, err
	}
	rows.Close()
	return output, tx.Commit(ctx)
}

func (s *PostgresStore) ListRequests(ctx context.Context, tenantID, organisationID string) ([]Request, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, requestSelect+` WHERE q.tenant_id=$1 AND q.organisation_id=$2
		ORDER BY (q.deadline_at IS NULL),q.deadline_at,q.received_at DESC LIMIT 1000`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	requests := make([]Request, 0)
	for rows.Next() {
		request, scanErr := scanRequest(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		requests = append(requests, request)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return requests, tx.Commit(ctx)
}

const requestSelect = `SELECT q.id,q.organisation_id,q.right_rule_id,q.right_code,q.jurisdiction_code,
	q.request_reference,q.requester_name,q.requester_email,q.subject_reference,q.description,
	q.jurisdiction_basis,q.status,q.identity_status,q.deadline_at,q.deadline_starts,q.deadline_timezone,
	q.assigned_department,q.assigned_to,q.approval_status,q.resolution,q.exemption_code,
	q.received_at,q.updated_at FROM individual_rights_requests q`

func scanRequest(row interface{ Scan(...any) error }) (Request, error) {
	var request Request
	err := row.Scan(&request.ID, &request.OrganisationID, &request.RightRuleID,
		&request.RightCode, &request.JurisdictionCode, &request.RequestReference,
		&request.RequesterName, &request.RequesterEmail, &request.SubjectReference,
		&request.Description, &request.JurisdictionBasis, &request.Status,
		&request.IdentityStatus, &request.DeadlineAt, &request.DeadlineStarts,
		&request.DeadlineTimezone,
		&request.AssignedDepartment, &request.AssignedTo, &request.ApprovalStatus,
		&request.Resolution, &request.ExemptionCode, &request.ReceivedAt, &request.UpdatedAt)
	return request, err
}

func (s *PostgresStore) ApplyAction(ctx context.Context, tenantID, organisationID, actor string, action WorkflowAction) (Request, error) {
	if strings.TrimSpace(actor) == "" || action.RequestID == "" || len(action.Note) > 4000 {
		return Request{}, errors.New("actor, request, and bounded action note are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Request{}, err
	}
	defer tx.Rollback(ctx)

	var request Request
	var verifiedAt *time.Time
	err = tx.QueryRow(ctx, requestSelect+` WHERE q.tenant_id=$1 AND q.organisation_id=$2
		AND q.id=$3 FOR UPDATE OF q`, tenantID, organisationID, action.RequestID).
		Scan(&request.ID, &request.OrganisationID, &request.RightRuleID, &request.RightCode,
			&request.JurisdictionCode, &request.RequestReference, &request.RequesterName,
			&request.RequesterEmail, &request.SubjectReference, &request.Description,
			&request.JurisdictionBasis, &request.Status, &request.IdentityStatus,
			&request.DeadlineAt, &request.DeadlineStarts, &request.DeadlineTimezone,
			&request.AssignedDepartment,
			&request.AssignedTo, &request.ApprovalStatus, &request.Resolution,
			&request.ExemptionCode, &request.ReceivedAt, &request.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	if err = tx.QueryRow(ctx, `SELECT identity_verified_at FROM individual_rights_requests
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, request.ID).Scan(&verifiedAt); err != nil {
		return Request{}, err
	}

	nextStatus := request.Status
	approvalStatus := request.ApprovalStatus
	updateDeadline := false
	var deadline *time.Time
	var updatedRuleID = request.RightRuleID
	var updatedJurisdiction = request.JurisdictionCode
	notification := ""
	details := map[string]any{"note": strings.TrimSpace(action.Note)}

	switch action.Action {
	case "verify_identity":
		if request.IdentityStatus != "pending" || strings.TrimSpace(action.VerificationMethod) == "" ||
			strings.TrimSpace(action.EvidenceReference) == "" || !hashPattern.MatchString(action.EvidenceHash) {
			return Request{}, ErrConflict
		}
		evidence := Evidence{ID: uuid.NewString(), EvidenceType: "identity_verification",
			Description: action.VerificationMethod, ExternalReference: action.EvidenceReference,
			ContentHash: action.EvidenceHash}
		if err = insertEvidence(ctx, tx, tenantID, organisationID, request.ID, actor, evidence); err != nil {
			return Request{}, err
		}
		nextStatus = "verified"
		details["verification_method"] = action.VerificationMethod
		details["evidence_id"] = evidence.ID
		notification = "Your identity verification is complete."
		if request.DeadlineStarts == "identity_verified" {
			deadline, err = deadlineForRule(ctx, tx, tenantID, request.RightRuleID, time.Now().UTC())
			if err != nil {
				return Request{}, err
			}
			updateDeadline = true
		}
	case "assign":
		if request.IdentityStatus != "verified" || request.Status == "resolved" ||
			request.Status == "rejected" || request.Status == "withdrawn" ||
			strings.TrimSpace(action.Department) == "" {
			return Request{}, ErrConflict
		}
		nextStatus = "in_progress"
		details["department"] = action.Department
		details["assignee"] = action.Assignee
		notification = "Your request has been assigned to the relevant department."
	case "confirm_jurisdiction":
		if !jurisdictionPattern.MatchString(action.JurisdictionCode) ||
			strings.TrimSpace(action.JurisdictionBasis) == "" {
			return Request{}, errors.New("confirmed jurisdiction and basis are required")
		}
		var ruleID, starts, timezone string
		err = tx.QueryRow(ctx, `SELECT id,deadline_starts,deadline_timezone FROM individual_rights_rules
			WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3 AND right_code=$4
			  AND active AND review_status='approved' AND effective_from<=CURRENT_DATE
			  AND (effective_to IS NULL OR effective_to>=CURRENT_DATE)
			ORDER BY version DESC,effective_from DESC LIMIT 1`,
			tenantID, organisationID, action.JurisdictionCode, request.RightCode).Scan(&ruleID, &starts, &timezone)
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, ErrConflict
		}
		if err != nil {
			return Request{}, err
		}
		updatedRuleID = ruleID
		updatedJurisdiction = action.JurisdictionCode
		request.DeadlineStarts = starts
		request.DeadlineTimezone = timezone
		if starts == "received" {
			deadline, err = deadlineForRule(ctx, tx, tenantID, ruleID, request.ReceivedAt)
			if err != nil {
				return Request{}, err
			}
			updateDeadline = true
		} else if verifiedAt != nil {
			deadline, err = deadlineForRule(ctx, tx, tenantID, ruleID, *verifiedAt)
			if err != nil {
				return Request{}, err
			}
			updateDeadline = true
		} else {
			updateDeadline = true
		}
		details["jurisdiction_code"] = action.JurisdictionCode
		details["jurisdiction_basis"] = action.JurisdictionBasis
		details["right_rule_id"] = ruleID
		notification = "The organisation has reviewed the jurisdiction for your request."
	case "request_information":
		if request.Status != "in_progress" || strings.TrimSpace(action.Note) == "" {
			return Request{}, ErrConflict
		}
		nextStatus = "awaiting_individual"
		notification = action.Note
	case "await_department":
		if request.Status != "in_progress" || strings.TrimSpace(action.Note) == "" {
			return Request{}, ErrConflict
		}
		nextStatus = "awaiting_department"
		notification = "The organisation is coordinating your request with a relevant department."
	case "resume":
		if request.Status != "awaiting_department" && request.Status != "awaiting_individual" &&
			request.Status != "escalated" {
			return Request{}, ErrConflict
		}
		nextStatus = "in_progress"
		notification = "Processing of your request has resumed."
	case "request_approval":
		if request.Status != "in_progress" {
			return Request{}, ErrConflict
		}
		nextStatus, approvalStatus = "awaiting_approval", "pending"
		notification = "Your request is undergoing internal review."
	case "approve":
		if request.Status != "awaiting_approval" || request.AssignedTo == actor {
			return Request{}, ErrConflict
		}
		nextStatus, approvalStatus = "in_progress", "approved"
		notification = "The internal review of your request is complete."
	case "reject_approval":
		if request.Status != "awaiting_approval" || request.AssignedTo == actor ||
			strings.TrimSpace(action.Note) == "" {
			return Request{}, ErrConflict
		}
		nextStatus, approvalStatus = "in_progress", "rejected"
		notification = "The organisation requires additional review before completing your request."
	case "resolve":
		if request.Status != "in_progress" || request.ApprovalStatus != "approved" ||
			strings.TrimSpace(action.Resolution) == "" {
			return Request{}, ErrConflict
		}
		nextStatus = "resolved"
		notification = action.Resolution
		details["resolution"] = action.Resolution
	case "deny":
		if request.Status != "in_progress" || request.ApprovalStatus != "approved" ||
			strings.TrimSpace(action.ExemptionCode) == "" ||
			strings.TrimSpace(action.ExemptionReason) == "" {
			return Request{}, ErrConflict
		}
		var allowed bool
		if err = tx.QueryRow(ctx, `SELECT $4=ANY(exemption_codes) FROM individual_rights_rules
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, request.RightRuleID, action.ExemptionCode).Scan(&allowed); err != nil {
			return Request{}, err
		}
		if !allowed {
			return Request{}, errors.New("exemption is not configured in the approved jurisdiction rule")
		}
		nextStatus = "rejected"
		notification = action.ExemptionReason
		details["exemption_code"] = action.ExemptionCode
		details["exemption_reason"] = action.ExemptionReason
	case "escalate":
		if request.Status == "resolved" || request.Status == "rejected" || request.Status == "withdrawn" ||
			strings.TrimSpace(action.Note) == "" {
			return Request{}, ErrConflict
		}
		nextStatus = "escalated"
		notification = action.Note
	default:
		return Request{}, errors.New("unsupported individual rights action")
	}

	_, err = tx.Exec(ctx, `UPDATE individual_rights_requests
		SET status=$1,approval_status=$2,assigned_department=CASE WHEN $3<>'' THEN $3 ELSE assigned_department END,
		    assigned_to=CASE WHEN $4<>'' THEN $4 ELSE assigned_to END,
		    right_rule_id=$5,jurisdiction_code=$6,
		    jurisdiction_basis=CASE WHEN $7<>'' THEN $7 ELSE jurisdiction_basis END,
		    deadline_at=CASE WHEN $8 THEN $9 ELSE deadline_at END,
	    deadline_starts=$10,deadline_timezone=$11,
	    identity_status=CASE WHEN $12 THEN 'verified' ELSE identity_status END,
	    identity_verified_at=CASE WHEN $12 THEN NOW() ELSE identity_verified_at END,
	    resolution=CASE WHEN $13<>'' THEN $13 ELSE resolution END,
	    exemption_code=CASE WHEN $14<>'' THEN $14 ELSE exemption_code END,
		    updated_at=NOW()
	WHERE tenant_id=$15 AND organisation_id=$16 AND id=$17`,
		nextStatus, approvalStatus, action.Department, action.Assignee, updatedRuleID,
		updatedJurisdiction, action.JurisdictionBasis, updateDeadline, deadline, request.DeadlineStarts,
		request.DeadlineTimezone, action.Action == "verify_identity", action.Resolution, action.ExemptionCode,
		tenantID, organisationID, request.ID)
	if err != nil {
		return Request{}, err
	}
	details["from_status"] = request.Status
	details["to_status"] = nextStatus
	if err = insertEvent(ctx, tx, tenantID, organisationID, request.ID, action.Action, actor, details); err != nil {
		return Request{}, err
	}
	if notification != "" {
		if _, err = tx.Exec(ctx, `INSERT INTO individual_rights_notifications
			(id,tenant_id,organisation_id,request_id,message)
			VALUES ($1,$2,$3,$4,$5)`, uuid.NewString(), tenantID, organisationID,
			request.ID, notification); err != nil {
			return Request{}, err
		}
	}
	err = tx.QueryRow(ctx, requestSelect+` WHERE q.tenant_id=$1 AND q.organisation_id=$2 AND q.id=$3`,
		tenantID, organisationID, request.ID).Scan(
		&request.ID, &request.OrganisationID, &request.RightRuleID, &request.RightCode,
		&request.JurisdictionCode, &request.RequestReference, &request.RequesterName,
		&request.RequesterEmail, &request.SubjectReference, &request.Description,
		&request.JurisdictionBasis, &request.Status, &request.IdentityStatus,
		&request.DeadlineAt, &request.DeadlineStarts, &request.DeadlineTimezone,
		&request.AssignedDepartment,
		&request.AssignedTo, &request.ApprovalStatus, &request.Resolution,
		&request.ExemptionCode, &request.ReceivedAt, &request.UpdatedAt)
	if err != nil {
		return Request{}, err
	}
	return request, tx.Commit(ctx)
}

func deadlineForRule(ctx context.Context, tx pgx.Tx, tenantID, ruleID string, start time.Time) (*time.Time, error) {
	var amount int
	var unit, startDay, timezone string
	var excludedWeekdays []int16
	var holidays []string
	if err := tx.QueryRow(ctx, `SELECT deadline_amount,deadline_unit,deadline_start_day,deadline_timezone,excluded_weekdays,
		COALESCE(ARRAY(SELECT to_char(day,'YYYY-MM-DD') FROM unnest(holiday_dates) AS day),'{}')
		FROM individual_rights_rules WHERE tenant_id=$1 AND id=$2`,
		tenantID, ruleID).Scan(&amount, &unit, &startDay, &timezone, &excludedWeekdays, &holidays); err != nil {
		return nil, err
	}
	deadline, err := ComputeDeadline(start, amount, unit, startDay, timezone, excludedWeekdays, holidays)
	if err != nil {
		return nil, err
	}
	return &deadline, nil
}

func (s *PostgresStore) AddEvidence(ctx context.Context, tenantID, actor, organisationID, requestID string, evidence Evidence) (Evidence, error) {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(evidence.EvidenceType) == "" ||
		strings.TrimSpace(evidence.Description) == "" || len(evidence.Description) > 2000 ||
		strings.TrimSpace(evidence.ExternalReference) == "" || len(evidence.ExternalReference) > 2000 ||
		!hashPattern.MatchString(evidence.ContentHash) {
		return Evidence{}, errors.New("evidence type, description, external reference, and SHA-256 hash are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	evidence.ID = uuid.NewString()
	if err = insertEvidence(ctx, tx, tenantID, organisationID, requestID, actor, evidence); err != nil {
		return Evidence{}, err
	}
	evidence.RequestID = requestID
	evidence.CreatedBy = actor
	evidence.CreatedAt = time.Now().UTC()
	if err = insertEvent(ctx, tx, tenantID, organisationID, requestID, "evidence_added", actor,
		map[string]any{"evidence_id": evidence.ID, "evidence_type": evidence.EvidenceType}); err != nil {
		return Evidence{}, err
	}
	return evidence, tx.Commit(ctx)
}

func insertEvidence(ctx context.Context, tx pgx.Tx, tenantID, organisationID, requestID, actor string, evidence Evidence) error {
	_, err := tx.Exec(ctx, `INSERT INTO individual_rights_evidence
		(id,tenant_id,organisation_id,request_id,evidence_type,description,external_reference,content_hash,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, evidence.ID, tenantID, organisationID, requestID,
		evidence.EvidenceType, evidence.Description, evidence.ExternalReference, evidence.ContentHash, actor)
	return err
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, requestID string) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,request_id,evidence_type,description,external_reference,
		content_hash,created_by,created_at FROM individual_rights_evidence
		WHERE tenant_id=$1 AND organisation_id=$2 AND request_id=$3
		ORDER BY created_at,id`, tenantID, organisationID, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	evidenceItems := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err = rows.Scan(&item.ID, &item.RequestID, &item.EvidenceType, &item.Description,
			&item.ExternalReference, &item.ContentHash, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		evidenceItems = append(evidenceItems, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return evidenceItems, tx.Commit(ctx)
}

func (s *PostgresStore) ListHistory(ctx context.Context, tenantID, organisationID, requestID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,action,actor_subject,details,created_at
		FROM individual_rights_events WHERE tenant_id=$1 AND organisation_id=$2 AND request_id=$3
		ORDER BY created_at,id`, tenantID, organisationID, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make([]Event, 0)
	for rows.Next() {
		var event Event
		var details []byte
		if err = rows.Scan(&event.ID, &event.Action, &event.Actor, &details, &event.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(details, &event.Details); err != nil {
			return nil, err
		}
		history = append(history, event)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return history, tx.Commit(ctx)
}

func insertEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, requestID, action, actor string, details map[string]any) error {
	content, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode individual rights audit details: %w", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO individual_rights_events
		(id,tenant_id,organisation_id,request_id,action,actor_subject,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uuid.NewString(), tenantID, organisationID, requestID, action, actor, content)
	return err
}
