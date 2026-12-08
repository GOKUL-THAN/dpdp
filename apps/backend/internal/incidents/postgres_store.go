package incidents

import (
	"context"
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

const incidentSelect = `SELECT id,organisation_id,reference,title,description,source,status,
	severity,reportability,risk_level,awareness_at,assigned_department,assigned_to,
	root_cause,remediation,lessons_learned,closed_at,created_at,updated_at,created_by
	FROM security_incidents`

func scanIncident(row interface{ Scan(...any) error }) (Incident, error) {
	var incident Incident
	err := row.Scan(&incident.ID, &incident.OrganisationID, &incident.Reference, &incident.Title,
		&incident.Description, &incident.Source, &incident.Status, &incident.Severity,
		&incident.Reportability, &incident.RiskLevel, &incident.AwarenessAt,
		&incident.AssignedDepartment, &incident.AssignedTo, &incident.RootCause,
		&incident.Remediation, &incident.LessonsLearned, &incident.ClosedAt,
		&incident.CreatedAt, &incident.UpdatedAt, &incident.CreatedBy)
	return incident, err
}

func (s *PostgresStore) ListIncidents(ctx context.Context, tenantID, organisationID string) ([]Incident, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, incidentSelect+`
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY updated_at DESC,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Incident, 0)
	for rows.Next() {
		item, scanErr := scanIncident(rows)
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

func (s *PostgresStore) CreateIncident(ctx context.Context, tenantID, actor string, input IncidentInput) (Incident, error) {
	if err := ValidateIncident(input); err != nil {
		return Incident{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Incident{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Incident{}, err
	}
	defer tx.Rollback(ctx)
	id, reference := uuid.NewString(), uuid.NewString()
	var incident Incident
	err = tx.QueryRow(ctx, `INSERT INTO security_incidents
		(id,tenant_id,organisation_id,reference,title,description,source,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id,organisation_id,reference,title,description,source,status,severity,
		 reportability,risk_level,awareness_at,assigned_department,assigned_to,root_cause,
		 remediation,lessons_learned,closed_at,created_at,updated_at,created_by`,
		id, tenantID, input.OrganisationID, reference, input.Title, input.Description, input.Source, actor).
		Scan(&incident.ID, &incident.OrganisationID, &incident.Reference, &incident.Title,
			&incident.Description, &incident.Source, &incident.Status, &incident.Severity,
			&incident.Reportability, &incident.RiskLevel, &incident.AwarenessAt,
			&incident.AssignedDepartment, &incident.AssignedTo, &incident.RootCause,
			&incident.Remediation, &incident.LessonsLearned, &incident.ClosedAt,
			&incident.CreatedAt, &incident.UpdatedAt, &incident.CreatedBy)
	if err != nil {
		return Incident{}, err
	}
	if input.AlertID != "" {
		tag, updateErr := tx.Exec(ctx, `UPDATE incident_alerts SET incident_id=$4
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND incident_id IS NULL`,
			tenantID, input.OrganisationID, input.AlertID, incident.ID)
		if updateErr != nil {
			return Incident{}, updateErr
		}
		if tag.RowsAffected() != 1 {
			return Incident{}, ErrConflict
		}
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, incident.ID, actor,
		"incident_registered", time.Now().UTC(), map[string]any{
			"source": input.Source, "linked_alert_id": input.AlertID,
		}); err != nil {
		return Incident{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Incident{}, err
	}
	return incident, nil
}

func (s *PostgresStore) ApplyAction(ctx context.Context, tenantID, organisationID, actor string, action WorkflowAction) (Incident, error) {
	if err := ValidateWorkflowAction(action); err != nil {
		return Incident{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Incident{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Incident{}, err
	}
	defer tx.Rollback(ctx)
	incident, err := scanIncident(tx.QueryRow(ctx, incidentSelect+`
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, action.IncidentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, ErrNotFound
	}
	if err != nil {
		return Incident{}, err
	}
	eventType := action.Action
	occurredAt := time.Now().UTC()
	details := map[string]any{"note": strings.TrimSpace(action.Note)}
	switch action.Action {
	case "establish_awareness":
		if incident.AwarenessAt != nil {
			return Incident{}, ErrConflict
		}
		if err = tx.QueryRow(ctx, `UPDATE security_incidents
			SET awareness_at=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 RETURNING awareness_at`,
			tenantID, organisationID, incident.ID, action.OccurredAt.UTC()).Scan(&incident.AwarenessAt); err != nil {
			return Incident{}, err
		}
		occurredAt = action.OccurredAt.UTC()
	case "establish_processor_awareness":
		occurredAt = action.OccurredAt.UTC()
	case "confirm_breach":
		if incident.Reportability == "not_reportable" || incident.Status == "closed" ||
			incident.Status == "false_positive" {
			return Incident{}, ErrConflict
		}
		incident.Reportability = "reportable"
		if incident.Status == "open" {
			incident.Status = "investigating"
		}
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET reportability=$4,status=$5,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.Reportability, incident.Status)
	case "mark_not_reportable":
		if incident.Reportability == "reportable" || incident.Status == "closed" {
			return Incident{}, ErrConflict
		}
		incident.Reportability = "not_reportable"
		if incident.Status == "open" {
			incident.Status = "investigating"
		}
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET reportability=$4,status=$5,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.Reportability, incident.Status)
	case "mark_false_positive":
		if incident.Reportability == "reportable" || incident.Status == "closed" ||
			incident.Status == "false_positive" {
			return Incident{}, ErrConflict
		}
		incident.Status = "false_positive"
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET status='false_positive',updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID)
	case "start_investigation":
		if incident.Status != "open" {
			return Incident{}, ErrConflict
		}
		incident.Status = "investigating"
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET status=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.Status)
	case "classify_severity":
		incident.Severity = action.Severity
		details["severity"] = action.Severity
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET severity=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.Severity)
	case "assess_risk":
		if incident.Reportability == "not_reportable" {
			return Incident{}, ErrConflict
		}
		incident.RiskLevel = action.RiskLevel
		details["risk_level"] = action.RiskLevel
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET risk_level=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.RiskLevel)
	case "assign":
		if incident.Status == "closed" || incident.Status == "false_positive" {
			return Incident{}, ErrConflict
		}
		incident.AssignedDepartment, incident.AssignedTo = strings.TrimSpace(action.Department), strings.TrimSpace(action.Assignee)
		details["department"], details["assignee"] = incident.AssignedDepartment, incident.AssignedTo
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET assigned_department=$4,assigned_to=$5,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.AssignedDepartment, incident.AssignedTo)
	case "record_root_cause":
		if incident.Status == "closed" {
			return Incident{}, ErrConflict
		}
		incident.RootCause = strings.TrimSpace(action.RootCause)
		details["root_cause"] = incident.RootCause
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET root_cause=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.RootCause)
	case "record_remediation":
		if incident.Status == "closed" {
			return Incident{}, ErrConflict
		}
		incident.Remediation = strings.TrimSpace(action.Remediation)
		details["remediation"] = incident.Remediation
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET remediation=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.Remediation)
	case "record_lessons":
		if incident.Status == "closed" {
			return Incident{}, ErrConflict
		}
		incident.LessonsLearned = strings.TrimSpace(action.LessonsLearned)
		details["lessons_learned"] = incident.LessonsLearned
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET lessons_learned=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, incident.LessonsLearned)
	case "close":
		if incident.Status == "closed" || incident.Status == "false_positive" ||
			strings.TrimSpace(incident.RootCause) == "" || strings.TrimSpace(incident.Remediation) == "" {
			return Incident{}, ErrConflict
		}
		var openObligations bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM incident_notification_obligations
			WHERE tenant_id=$1 AND organisation_id=$2 AND incident_id=$3
			  AND status IN ('pending_review','approved')
		)`, tenantID, organisationID, incident.ID).Scan(&openObligations); err != nil {
			return Incident{}, err
		}
		if openObligations {
			return Incident{}, ErrConflict
		}
		incident.Status = "closed"
		now := time.Now().UTC()
		incident.ClosedAt = &now
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET status='closed',closed_at=$4,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID, now)
	case "reopen":
		if incident.Status != "closed" {
			return Incident{}, ErrConflict
		}
		incident.Status, incident.ClosedAt = "investigating", nil
		_, err = tx.Exec(ctx, `UPDATE security_incidents SET status='investigating',closed_at=NULL,updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, incident.ID)
	default:
		return Incident{}, ErrInvalidInput
	}
	if err != nil {
		return Incident{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, incident.ID, actor, eventType, occurredAt, details); err != nil {
		return Incident{}, err
	}
	incident, err = scanIncident(tx.QueryRow(ctx, incidentSelect+` WHERE tenant_id=$1 AND id=$2`,
		tenantID, incident.ID))
	if err != nil {
		return Incident{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Incident{}, err
	}
	return incident, nil
}

func (s *PostgresStore) ListAlerts(ctx context.Context, tenantID, organisationID string) ([]Alert, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,COALESCE(incident_id::text,''),source,
		external_id,title,details,payload_hash,received_at,created_by
		FROM incident_alerts WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY received_at DESC,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Alert, 0)
	for rows.Next() {
		var item Alert
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.IncidentID, &item.Source,
			&item.ExternalID, &item.Title, &item.Details, &item.PayloadHash, &item.ReceivedAt, &item.CreatedBy); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) IngestAlert(ctx context.Context, tenantID, actor string, input AlertInput) (Alert, error) {
	if err := ValidateAlert(input); err != nil || strings.TrimSpace(actor) == "" {
		return Alert{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Alert{}, err
	}
	defer tx.Rollback(ctx)
	id := uuid.NewString()
	var item Alert
	err = tx.QueryRow(ctx, `INSERT INTO incident_alerts
		(id,tenant_id,organisation_id,incident_id,source,external_id,title,details,payload_hash,created_by)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (tenant_id,organisation_id,source,external_id) DO NOTHING
		RETURNING id,organisation_id,COALESCE(incident_id::text,''),source,external_id,title,details,payload_hash,received_at,created_by`,
		id, tenantID, input.OrganisationID, input.IncidentID, input.Source, input.ExternalID,
		input.Title, input.Details, input.PayloadHash, actor).
		Scan(&item.ID, &item.OrganisationID, &item.IncidentID, &item.Source,
			&item.ExternalID, &item.Title, &item.Details, &item.PayloadHash, &item.ReceivedAt, &item.CreatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id,organisation_id,COALESCE(incident_id::text,''),source,
			external_id,title,details,payload_hash,received_at,created_by
			FROM incident_alerts
			WHERE tenant_id=$1 AND organisation_id=$2 AND source=$3 AND external_id=$4`,
			tenantID, input.OrganisationID, input.Source, input.ExternalID).
			Scan(&item.ID, &item.OrganisationID, &item.IncidentID, &item.Source,
				&item.ExternalID, &item.Title, &item.Details, &item.PayloadHash, &item.ReceivedAt, &item.CreatedBy)
		if err != nil {
			return Alert{}, err
		}
		if item.PayloadHash != input.PayloadHash {
			return Alert{}, ErrConflict
		}
		return item, tx.Commit(ctx)
	}
	if err != nil {
		return Alert{}, err
	}
	if input.IncidentID != "" {
		if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, input.IncidentID, actor,
			"alert_received", item.ReceivedAt, map[string]any{
				"alert_id": item.ID, "source": item.Source, "external_id": item.ExternalID,
			}); err != nil {
			return Alert{}, err
		}
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListTargets(ctx context.Context, tenantID, organisationID, incidentID string) ([]Target, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,incident_id,target_type,reference,description,
		data_categories,estimated_count,created_by,created_at
		FROM incident_targets WHERE tenant_id=$1 AND organisation_id=$2 AND incident_id=$3
		ORDER BY created_at,id`, tenantID, organisationID, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Target, 0)
	for rows.Next() {
		var item Target
		if err = rows.Scan(&item.ID, &item.IncidentID, &item.TargetType, &item.Reference,
			&item.Description, &item.DataCategories, &item.EstimatedCount, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) AddTarget(ctx context.Context, tenantID, actor, organisationID string, input TargetInput) (Target, error) {
	if err := ValidateTarget(input); err != nil || strings.TrimSpace(actor) == "" {
		return Target{}, ErrInvalidInput
	}
	if input.DataCategories == nil {
		input.DataCategories = []string{}
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Target{}, err
	}
	defer tx.Rollback(ctx)
	var item Target
	err = tx.QueryRow(ctx, `INSERT INTO incident_targets
		(id,tenant_id,organisation_id,incident_id,target_type,reference,description,data_categories,estimated_count,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id,incident_id,target_type,reference,description,data_categories,estimated_count,created_by,created_at`,
		uuid.NewString(), tenantID, organisationID, input.IncidentID, input.TargetType,
		strings.TrimSpace(input.Reference), strings.TrimSpace(input.Description),
		input.DataCategories, input.EstimatedCount, actor).
		Scan(&item.ID, &item.IncidentID, &item.TargetType, &item.Reference, &item.Description,
			&item.DataCategories, &item.EstimatedCount, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Target{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, input.IncidentID, actor,
		"affected_target_recorded", time.Now().UTC(), map[string]any{
			"target_id": item.ID, "target_type": item.TargetType, "reference": item.Reference,
		}); err != nil {
		return Target{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvents(ctx context.Context, tenantID, organisationID, incidentID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,incident_id,event_type,actor_subject,occurred_at,recorded_at,details
		FROM incident_events WHERE tenant_id=$1 AND organisation_id=$2 AND incident_id=$3
		ORDER BY occurred_at,recorded_at,id`, tenantID, organisationID, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var raw []byte
		if err = rows.Scan(&item.ID, &item.IncidentID, &item.EventType, &item.Actor,
			&item.OccurredAt, &item.RecordedAt, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &item.Details); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, incidentID string) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,incident_id,evidence_type,description,external_reference,
		content_hash,created_by,created_at FROM incident_evidence
		WHERE tenant_id=$1 AND organisation_id=$2 AND incident_id=$3 ORDER BY created_at,id`,
		tenantID, organisationID, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err = rows.Scan(&item.ID, &item.IncidentID, &item.EvidenceType, &item.Description,
			&item.ExternalReference, &item.ContentHash, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) AddEvidence(ctx context.Context, tenantID, actor, organisationID string, input EvidenceInput) (Evidence, error) {
	if err := ValidateEvidence(input); err != nil || strings.TrimSpace(actor) == "" {
		return Evidence{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var item Evidence
	err = tx.QueryRow(ctx, `INSERT INTO incident_evidence
		(id,tenant_id,organisation_id,incident_id,evidence_type,description,external_reference,content_hash,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id,incident_id,evidence_type,description,external_reference,content_hash,created_by,created_at`,
		uuid.NewString(), tenantID, organisationID, input.IncidentID, input.EvidenceType,
		input.Description, input.ExternalReference, input.ContentHash, actor).
		Scan(&item.ID, &item.IncidentID, &item.EvidenceType, &item.Description,
			&item.ExternalReference, &item.ContentHash, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Evidence{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, input.IncidentID, actor,
		"evidence_added", item.CreatedAt, map[string]any{
			"evidence_id": item.ID, "evidence_type": item.EvidenceType, "content_hash": item.ContentHash,
		}); err != nil {
		return Evidence{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListRules(ctx context.Context, tenantID, organisationID, jurisdictionCode string) ([]NotificationRule, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,jurisdiction_code,recipient_class,legal_citation,
		official_source_url,source_hash,version,trigger_event_type,deadline_kind,deadline_amount,
		deadline_unit,effective_timezone,applicability,exception_conditions,extension_allowed,extension_terms,
		effective_from,effective_to,review_status,source_verified,COALESCE(reviewed_by,''),
		active,created_at,created_by
		FROM incident_notification_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR jurisdiction_code=$3)
		ORDER BY jurisdiction_code,recipient_class,version DESC`,
		tenantID, organisationID, jurisdictionCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]NotificationRule, 0)
	for rows.Next() {
		var item NotificationRule
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode,
			&item.RecipientClass, &item.LegalCitation, &item.OfficialSourceURL, &item.SourceHash,
			&item.Version, &item.TriggerEventType, &item.DeadlineKind, &item.DeadlineAmount,
			&item.DeadlineUnit, &item.EffectiveTimezone, &item.Applicability, &item.ExceptionConditions,
			&item.ExtensionAllowed, &item.ExtensionTerms, &item.EffectiveFrom, &item.EffectiveTo,
			&item.ReviewStatus, &item.SourceVerified, &item.ReviewedBy, &item.Active,
			&item.CreatedAt, &item.CreatedBy); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateRule(ctx context.Context, tenantID, actor string, input RuleInput) (NotificationRule, error) {
	if err := ValidateRule(input); err != nil || strings.TrimSpace(actor) == "" {
		return NotificationRule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NotificationRule{}, err
	}
	defer tx.Rollback(ctx)
	var item NotificationRule
	err = tx.QueryRow(ctx, `INSERT INTO incident_notification_rules
		(id,tenant_id,organisation_id,jurisdiction_code,recipient_class,legal_citation,official_source_url,
		 source_hash,version,trigger_event_type,deadline_kind,deadline_amount,deadline_unit,effective_timezone,
		 applicability,exception_conditions,extension_allowed,extension_terms,effective_from,effective_to,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
		RETURNING id,organisation_id,jurisdiction_code,recipient_class,legal_citation,official_source_url,
		 source_hash,version,trigger_event_type,deadline_kind,deadline_amount,deadline_unit,effective_timezone,applicability,
		 exception_conditions,extension_allowed,extension_terms,effective_from,effective_to,review_status,
		 source_verified,COALESCE(reviewed_by,''),active,created_at,created_by`,
		uuid.NewString(), tenantID, input.OrganisationID, input.JurisdictionCode, input.RecipientClass,
		input.LegalCitation, input.OfficialSourceURL, input.SourceHash, input.Version, input.TriggerEventType,
		input.DeadlineKind, input.DeadlineAmount, input.DeadlineUnit, input.EffectiveTimezone, input.Applicability,
		input.ExceptionConditions, input.ExtensionAllowed, input.ExtensionTerms, input.EffectiveFrom,
		input.EffectiveTo, actor).
		Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode, &item.RecipientClass,
			&item.LegalCitation, &item.OfficialSourceURL, &item.SourceHash, &item.Version,
			&item.TriggerEventType, &item.DeadlineKind, &item.DeadlineAmount, &item.DeadlineUnit,
			&item.EffectiveTimezone, &item.Applicability, &item.ExceptionConditions, &item.ExtensionAllowed, &item.ExtensionTerms,
			&item.EffectiveFrom, &item.EffectiveTo, &item.ReviewStatus, &item.SourceVerified,
			&item.ReviewedBy, &item.Active, &item.CreatedAt, &item.CreatedBy)
	if err != nil {
		return NotificationRule{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewRule(ctx context.Context, tenantID, ruleID, reviewer string, approved, sourceVerified bool, comments string) (NotificationRule, error) {
	if strings.TrimSpace(reviewer) == "" || len(comments) > 4000 || (approved && !sourceVerified) {
		return NotificationRule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NotificationRule{}, err
	}
	defer tx.Rollback(ctx)
	var item NotificationRule
	err = tx.QueryRow(ctx, `SELECT id,organisation_id,jurisdiction_code,recipient_class,legal_citation,
		official_source_url,source_hash,version,trigger_event_type,deadline_kind,deadline_amount,
		deadline_unit,effective_timezone,applicability,exception_conditions,extension_allowed,extension_terms,
		effective_from,effective_to,review_status,source_verified,COALESCE(reviewed_by,''),
		active,created_at,created_by
		FROM incident_notification_rules WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		tenantID, ruleID).
		Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode, &item.RecipientClass,
			&item.LegalCitation, &item.OfficialSourceURL, &item.SourceHash, &item.Version,
			&item.TriggerEventType, &item.DeadlineKind, &item.DeadlineAmount, &item.DeadlineUnit,
			&item.EffectiveTimezone, &item.Applicability, &item.ExceptionConditions, &item.ExtensionAllowed, &item.ExtensionTerms,
			&item.EffectiveFrom, &item.EffectiveTo, &item.ReviewStatus, &item.SourceVerified,
			&item.ReviewedBy, &item.Active, &item.CreatedAt, &item.CreatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationRule{}, ErrNotFound
	}
	if err != nil {
		return NotificationRule{}, err
	}
	if item.ReviewStatus != "pending" || item.CreatedBy == reviewer || (approved && item.EffectiveFrom == nil) {
		return NotificationRule{}, ErrConflict
	}
	decision := "rejected"
	if approved {
		decision = "approved"
	}
	now := time.Now().UTC()
	if _, err = tx.Exec(ctx, `INSERT INTO incident_notification_rule_reviews
		(id,tenant_id,organisation_id,rule_id,decision,reviewer_subject,source_verified,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		uuid.NewString(), tenantID, item.OrganisationID, ruleID, decision, reviewer, sourceVerified, strings.TrimSpace(comments)); err != nil {
		return NotificationRule{}, err
	}
	err = tx.QueryRow(ctx, `UPDATE incident_notification_rules SET review_status=$3,source_verified=$4,
		reviewed_by=$5,reviewed_at=$6
		WHERE tenant_id=$1 AND id=$2
		RETURNING id,organisation_id,jurisdiction_code,recipient_class,legal_citation,official_source_url,
		 source_hash,version,trigger_event_type,deadline_kind,deadline_amount,deadline_unit,effective_timezone,applicability,
		 exception_conditions,extension_allowed,extension_terms,effective_from,effective_to,review_status,
		 source_verified,COALESCE(reviewed_by,''),active,created_at,created_by`,
		tenantID, ruleID, decision, sourceVerified, reviewer, now).
		Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode, &item.RecipientClass,
			&item.LegalCitation, &item.OfficialSourceURL, &item.SourceHash, &item.Version,
			&item.TriggerEventType, &item.DeadlineKind, &item.DeadlineAmount, &item.DeadlineUnit,
			&item.EffectiveTimezone, &item.Applicability, &item.ExceptionConditions, &item.ExtensionAllowed, &item.ExtensionTerms,
			&item.EffectiveFrom, &item.EffectiveTo, &item.ReviewStatus, &item.SourceVerified,
			&item.ReviewedBy, &item.Active, &item.CreatedAt, &item.CreatedBy)
	if err != nil {
		return NotificationRule{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ActivateRule(ctx context.Context, tenantID, ruleID, actor string, active bool) (NotificationRule, error) {
	if strings.TrimSpace(actor) == "" {
		return NotificationRule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NotificationRule{}, err
	}
	defer tx.Rollback(ctx)
	var item NotificationRule
	if active {
		err = tx.QueryRow(ctx, `UPDATE incident_notification_rules SET active=true
			WHERE tenant_id=$1 AND id=$2 AND review_status='approved' AND source_verified
			  AND effective_from IS NOT NULL
			RETURNING id,organisation_id,jurisdiction_code,recipient_class,legal_citation,official_source_url,
			 source_hash,version,trigger_event_type,deadline_kind,deadline_amount,deadline_unit,effective_timezone,applicability,
			 exception_conditions,extension_allowed,extension_terms,effective_from,effective_to,review_status,
			 source_verified,COALESCE(reviewed_by,''),active,created_at,created_by`, tenantID, ruleID).
			Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode, &item.RecipientClass,
				&item.LegalCitation, &item.OfficialSourceURL, &item.SourceHash, &item.Version,
				&item.TriggerEventType, &item.DeadlineKind, &item.DeadlineAmount, &item.DeadlineUnit,
				&item.EffectiveTimezone, &item.Applicability, &item.ExceptionConditions, &item.ExtensionAllowed, &item.ExtensionTerms,
				&item.EffectiveFrom, &item.EffectiveTo, &item.ReviewStatus, &item.SourceVerified,
				&item.ReviewedBy, &item.Active, &item.CreatedAt, &item.CreatedBy)
	} else {
		err = tx.QueryRow(ctx, `UPDATE incident_notification_rules SET active=false
			WHERE tenant_id=$1 AND id=$2
			RETURNING id,organisation_id,jurisdiction_code,recipient_class,legal_citation,official_source_url,
			 source_hash,version,trigger_event_type,deadline_kind,deadline_amount,deadline_unit,effective_timezone,applicability,
			 exception_conditions,extension_allowed,extension_terms,effective_from,effective_to,review_status,
			 source_verified,COALESCE(reviewed_by,''),active,created_at,created_by`, tenantID, ruleID).
			Scan(&item.ID, &item.OrganisationID, &item.JurisdictionCode, &item.RecipientClass,
				&item.LegalCitation, &item.OfficialSourceURL, &item.SourceHash, &item.Version,
				&item.TriggerEventType, &item.DeadlineKind, &item.DeadlineAmount, &item.DeadlineUnit,
				&item.EffectiveTimezone, &item.Applicability, &item.ExceptionConditions, &item.ExtensionAllowed, &item.ExtensionTerms,
				&item.EffectiveFrom, &item.EffectiveTo, &item.ReviewStatus, &item.SourceVerified,
				&item.ReviewedBy, &item.Active, &item.CreatedAt, &item.CreatedBy)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationRule{}, ErrConflict
	}
	if err != nil {
		return NotificationRule{}, err
	}
	decision := "deactivated"
	if active {
		decision = "activated"
	}
	if _, err = tx.Exec(ctx, `INSERT INTO incident_notification_rule_reviews
		(id,tenant_id,organisation_id,rule_id,decision,reviewer_subject,source_verified,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'')`,
		uuid.NewString(), tenantID, item.OrganisationID, ruleID, decision, actor, item.SourceVerified); err != nil {
		return NotificationRule{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListObligations(ctx context.Context, tenantID, organisationID, incidentID string) ([]Obligation, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, obligationSelect+`
		WHERE o.tenant_id=$1 AND o.organisation_id=$2 AND ($3='' OR o.incident_id::text=$3)
		ORDER BY o.deadline_at NULLS FIRST,o.created_at`, tenantID, organisationID, incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Obligation, 0)
	for rows.Next() {
		item, scanErr := scanObligation(rows)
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

const obligationSelect = `SELECT o.id,o.organisation_id,o.incident_id,o.rule_id,r.jurisdiction_code,r.recipient_class,
	o.trigger_event_id,o.trigger_at,o.deadline_at,o.extended_deadline_at,o.extension_reference,
	o.deadline_kind,r.extension_allowed,o.status,o.notification_draft,
	o.created_by,COALESCE(o.approved_by,''),o.sent_at,o.sent_reference,o.created_at
	FROM incident_notification_obligations o
	JOIN incident_notification_rules r ON r.tenant_id=o.tenant_id
		AND r.organisation_id=o.organisation_id AND r.id=o.rule_id`

func scanObligation(row interface{ Scan(...any) error }) (Obligation, error) {
	var item Obligation
	err := row.Scan(&item.ID, &item.OrganisationID, &item.IncidentID, &item.RuleID, &item.JurisdictionCode,
		&item.RecipientClass, &item.TriggerEventID, &item.TriggerAt, &item.DeadlineAt,
		&item.ExtendedDeadlineAt, &item.ExtensionReference, &item.DeadlineKind, &item.ExtensionAllowed,
		&item.Status, &item.NotificationDraft, &item.CreatedBy,
		&item.ApprovedBy, &item.SentAt, &item.SentReference, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) CreateObligation(ctx context.Context, tenantID, actor string, input ObligationInput) (Obligation, error) {
	if strings.TrimSpace(input.IncidentID) == "" || strings.TrimSpace(input.RuleID) == "" ||
		strings.TrimSpace(input.NotificationDraft) == "" || len(input.NotificationDraft) > 12000 ||
		strings.TrimSpace(actor) == "" {
		return Obligation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Obligation{}, err
	}
	defer tx.Rollback(ctx)
	var triggerEventID, organisationID, recipient, jurisdiction, applicability, eventType, kind, unit, effectiveTimezone string
	var triggerAt time.Time
	var effectiveFrom, effectiveTo *time.Time
	var riskLevel string
	var amount int
	err = tx.QueryRow(ctx, `SELECT r.organisation_id,r.jurisdiction_code,r.recipient_class,r.applicability,
		r.trigger_event_type,r.deadline_kind,r.deadline_amount,r.deadline_unit,r.effective_timezone,
		r.effective_from,r.effective_to,e.id,e.occurred_at,
		i.risk_level
		FROM incident_notification_rules r
		JOIN security_incidents i ON i.tenant_id=r.tenant_id AND i.organisation_id=r.organisation_id
			AND i.id=$3 AND i.reportability='reportable'
		JOIN LATERAL (
			SELECT id,occurred_at FROM incident_events
			WHERE tenant_id=r.tenant_id AND organisation_id=r.organisation_id
			  AND incident_id=i.id AND event_type=r.trigger_event_type
			ORDER BY occurred_at ASC,recorded_at ASC LIMIT 1
		) e ON true
		WHERE r.tenant_id=$1 AND r.id=$2 AND r.active AND r.review_status='approved'
		  AND r.source_verified AND r.effective_from IS NOT NULL
		  AND (e.occurred_at AT TIME ZONE r.effective_timezone)::date>=r.effective_from
		  AND (r.effective_to IS NULL OR (e.occurred_at AT TIME ZONE r.effective_timezone)::date<=r.effective_to)`,
		tenantID, input.RuleID, input.IncidentID).
		Scan(&organisationID, &jurisdiction, &recipient, &applicability, &eventType,
			&kind, &amount, &unit, &effectiveTimezone, &effectiveFrom, &effectiveTo,
			&triggerEventID, &triggerAt, &riskLevel)
	if errors.Is(err, pgx.ErrNoRows) {
		return Obligation{}, ErrConflict
	}
	if err != nil {
		return Obligation{}, err
	}
	if !applies(applicability, riskLevel) {
		return Obligation{}, ErrConflict
	}
	deadline, err := ComputeDeadline(triggerAt, kind, amount, unit, effectiveTimezone)
	if err != nil {
		return Obligation{}, err
	}
	var item Obligation
	var extensionAllowed bool
	err = tx.QueryRow(ctx, `SELECT extension_allowed FROM incident_notification_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, input.RuleID).Scan(&extensionAllowed)
	if err != nil {
		return Obligation{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO incident_notification_obligations
		(id,tenant_id,organisation_id,incident_id,rule_id,trigger_event_id,trigger_at,deadline_at,
		 deadline_kind,extension_allowed,status,notification_draft,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'pending_review',$11,$12)
		RETURNING id,organisation_id,incident_id,rule_id,$13,$14,trigger_event_id,trigger_at,deadline_at,
		 extended_deadline_at,extension_reference,deadline_kind,extension_allowed,status,notification_draft,
		 created_by,COALESCE(approved_by,''),sent_at,
		 sent_reference,created_at`,
		uuid.NewString(), tenantID, organisationID, input.IncidentID, input.RuleID,
		triggerEventID, triggerAt, deadline, kind, extensionAllowed, input.NotificationDraft, actor, jurisdiction, recipient).
		Scan(&item.ID, &item.OrganisationID, &item.IncidentID, &item.RuleID, &item.JurisdictionCode,
			&item.RecipientClass, &item.TriggerEventID, &item.TriggerAt, &item.DeadlineAt,
			&item.ExtendedDeadlineAt, &item.ExtensionReference, &item.DeadlineKind, &item.ExtensionAllowed,
			&item.Status, &item.NotificationDraft, &item.CreatedBy,
			&item.ApprovedBy, &item.SentAt, &item.SentReference, &item.CreatedAt)
	if err != nil {
		return Obligation{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, input.IncidentID, actor,
		"notification_obligation_created", time.Now().UTC(), map[string]any{
			"obligation_id": item.ID, "rule_id": item.RuleID, "recipient_class": recipient,
			"jurisdiction_code": jurisdiction, "deadline_at": deadline,
		}); err != nil {
		return Obligation{}, err
	}
	return item, tx.Commit(ctx)
}

func applies(applicability, riskLevel string) bool {
	switch applicability {
	case "confirmed_breach":
		return true
	case "risk":
		return riskLevel == "risk" || riskLevel == "high_risk"
	case "high_risk":
		return riskLevel == "high_risk"
	default:
		return false
	}
}

func (s *PostgresStore) ApplyObligationAction(ctx context.Context, tenantID, actor string, action ObligationAction) (Obligation, error) {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(action.ID) == "" || len(action.Comments) > 4000 {
		return Obligation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Obligation{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanObligation(tx.QueryRow(ctx, obligationSelect+` WHERE o.tenant_id=$1 AND o.id=$2 FOR UPDATE OF o`,
		tenantID, action.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Obligation{}, ErrNotFound
	}
	if err != nil {
		return Obligation{}, err
	}
	var actorType string
	switch action.Action {
	case "approve":
		if item.Status != "pending_review" || item.CreatedBy == actor {
			return Obligation{}, ErrConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE incident_notification_obligations SET status='approved',approved_by=$3
			WHERE tenant_id=$1 AND id=$2`, tenantID, action.ID, actor); err != nil {
			return Obligation{}, err
		}
		item.Status, item.ApprovedBy = "approved", actor
		actorType = "notification_approved"
	case "record_sent":
		if item.Status != "approved" || strings.TrimSpace(action.SentReference) == "" ||
			len(action.SentReference) > 1000 || !hashPattern.MatchString(action.EvidenceHash) {
			return Obligation{}, ErrConflict
		}
		now := time.Now().UTC()
		if _, err = tx.Exec(ctx, `UPDATE incident_notification_obligations
			SET status='sent',sent_at=$3,sent_reference=$4,sent_evidence_hash=$5
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, action.ID, now, action.SentReference, action.EvidenceHash); err != nil {
			return Obligation{}, err
		}
		item.Status, item.SentAt, item.SentReference = "sent", &now, action.SentReference
		actorType = "notification_sent_recorded"
	case "not_required":
		if item.Status != "pending_review" || item.CreatedBy == actor ||
			strings.TrimSpace(action.Comments) == "" {
			return Obligation{}, ErrConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE incident_notification_obligations
			SET status='not_required',approved_by=$3,sent_reference=$4
			WHERE tenant_id=$1 AND id=$2`, tenantID, action.ID, actor, strings.TrimSpace(action.Comments)); err != nil {
			return Obligation{}, err
		}
		item.Status, item.ApprovedBy, item.SentReference = "not_required", actor, strings.TrimSpace(action.Comments)
		actorType = "notification_not_required"
	case "request_extension":
		if !item.ExtensionAllowed || item.Status == "sent" || item.Status == "not_required" ||
			item.ExtendedDeadlineAt != nil || strings.TrimSpace(action.Comments) == "" {
			return Obligation{}, ErrConflict
		}
		var alreadyRequested bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM incident_events
			WHERE tenant_id=$1 AND organisation_id=$2 AND incident_id=$3
			  AND event_type='notification_extension_requested'
			  AND details->>'obligation_id'=$4
		)`, tenantID, item.OrganisationID, item.IncidentID, item.ID).Scan(&alreadyRequested); err != nil {
			return Obligation{}, err
		}
		if alreadyRequested {
			return Obligation{}, ErrConflict
		}
		actorType = "notification_extension_requested"
	case "record_extension_granted":
		if item.Status == "sent" || item.Status == "not_required" || item.ExtendedDeadlineAt != nil ||
			item.DeadlineAt == nil || ValidateExtension(item.ExtensionAllowed, *item.DeadlineAt,
			action.ExtendedDeadlineAt, action.ExtensionReference, action.EvidenceHash) != nil {
			return Obligation{}, ErrConflict
		}
		var requestRecorded bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM incident_events
			WHERE tenant_id=$1 AND organisation_id=$2 AND incident_id=$3
			  AND event_type='notification_extension_requested'
			  AND details->>'obligation_id'=$4
		)`, tenantID, item.OrganisationID, item.IncidentID, item.ID).Scan(&requestRecorded); err != nil {
			return Obligation{}, err
		}
		if !requestRecorded {
			return Obligation{}, ErrConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE incident_notification_obligations
			SET extended_deadline_at=$3,extension_reference=$4,extension_evidence_hash=$5,extension_approved_by=$6
			WHERE tenant_id=$1 AND id=$2`,
			tenantID, action.ID, action.ExtendedDeadlineAt.UTC(), action.ExtensionReference,
			action.EvidenceHash, actor); err != nil {
			return Obligation{}, err
		}
		deadline := action.ExtendedDeadlineAt.UTC()
		item.ExtendedDeadlineAt, item.ExtensionReference = &deadline, action.ExtensionReference
		actorType = "notification_extension_granted"
	default:
		return Obligation{}, ErrInvalidInput
	}
	if err = insertEvent(ctx, tx, tenantID, item.OrganisationID, item.IncidentID, actor, actorType, time.Now().UTC(), map[string]any{
		"obligation_id": item.ID, "action": action.Action, "sent_reference": action.SentReference,
		"evidence_hash": action.EvidenceHash, "comments": action.Comments,
		"extended_deadline_at": action.ExtendedDeadlineAt, "extension_reference": action.ExtensionReference,
	}); err != nil {
		return Obligation{}, err
	}
	if action.Action == "record_sent" {
		if err = insertEvent(ctx, tx, tenantID, item.OrganisationID, item.IncidentID, actor,
			"initial_notification_sent", *item.SentAt, map[string]any{
				"obligation_id": item.ID, "recipient_class": item.RecipientClass,
				"jurisdiction_code": item.JurisdictionCode, "sent_reference": item.SentReference,
			}); err != nil {
			return Obligation{}, err
		}
	}
	if err = tx.QueryRow(ctx, `SELECT sent_at FROM incident_notification_obligations WHERE tenant_id=$1 AND id=$2`,
		tenantID, action.ID).Scan(&item.SentAt); err != nil {
		return Obligation{}, err
	}
	return item, tx.Commit(ctx)
}

func insertEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, incidentID, actor, eventType string, occurredAt time.Time, details map[string]any) error {
	if organisationID == "" || incidentID == "" || actor == "" {
		return ErrInvalidInput
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode incident event details: %w", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO incident_events
		(id,tenant_id,organisation_id,incident_id,event_type,actor_subject,occurred_at,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		uuid.NewString(), tenantID, organisationID, incidentID, eventType, actor, occurredAt, raw)
	return err
}
