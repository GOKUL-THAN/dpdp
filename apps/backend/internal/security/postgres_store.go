package security

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

const resourceColumns = `id,organisation_id,kind,name,description,status,COALESCE(severity,''),
	COALESCE(external_ref,''),COALESCE(owner_subject,''),details,COALESCE(evidence_reference,''),
	COALESCE(evidence_hash,''),due_at,created_by,COALESCE(reviewed_by,''),created_at,updated_at`

func scanResource(row interface{ Scan(...any) error }) (Resource, error) {
	var item Resource
	var details []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Kind, &item.Name, &item.Description,
		&item.Status, &item.Severity, &item.ExternalRef, &item.OwnerSubject, &details,
		&item.EvidenceRef, &item.EvidenceHash, &item.DueAt, &item.CreatedBy, &item.ReviewedBy,
		&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Resource{}, err
	}
	if err = json.Unmarshal(details, &item.Details); err != nil {
		return Resource{}, err
	}
	return item, nil
}

func (s *PostgresStore) ListResources(ctx context.Context, tenantID, organisationID, kind string) ([]Resource, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+resourceColumns+` FROM security_resources
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR kind=$3)
		ORDER BY kind,name,id`, tenantID, organisationID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Resource, 0)
	for rows.Next() {
		item, scanErr := scanResource(rows)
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

func (s *PostgresStore) GetResource(ctx context.Context, tenantID, organisationID, resourceID string) (Resource, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Resource{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanResource(tx.QueryRow(ctx, `SELECT `+resourceColumns+`
		FROM security_resources WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, resourceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Resource{}, ErrNotFound
	}
	if err != nil {
		return Resource{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) CreateResource(ctx context.Context, tenantID, actor string, input ResourceInput) (Resource, error) {
	if ValidateResource(input) != nil || strings.TrimSpace(actor) == "" {
		return Resource{}, ErrInvalidInput
	}
	eventDetails := input.Details
	if eventDetails == nil {
		eventDetails = map[string]interface{}{}
	}
	details, err := json.Marshal(eventDetails)
	if err != nil {
		return Resource{}, ErrInvalidInput
	}
	status := initialResourceStatus(input.Kind)
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Resource{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanResource(tx.QueryRow(ctx, `INSERT INTO security_resources
		(id,tenant_id,organisation_id,kind,name,description,status,severity,external_ref,owner_subject,
		details,evidence_reference,evidence_hash,due_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),NULLIF($9,''),NULLIF($10,''),
		$11::jsonb,NULLIF($12,''),NULLIF($13,'')::char(64),$14,$15)
		RETURNING `+resourceColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.Kind, strings.TrimSpace(input.Name),
		strings.TrimSpace(input.Description), status, input.Severity, strings.TrimSpace(input.ExternalRef),
		strings.TrimSpace(input.OwnerSubject), details, strings.TrimSpace(input.EvidenceRef),
		input.EvidenceHash, input.DueAt, actor))
	if err != nil {
		return Resource{}, translateSecurityError(err)
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, input.OrganisationID, "resource_created", actor,
		item.ID, map[string]interface{}{"kind": item.Kind, "status": item.Status}); err != nil {
		return Resource{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Resource{}, translateSecurityError(err)
	}
	return item, nil
}

func initialResourceStatus(kind string) string {
	switch kind {
	case "encryption_posture", "key_inventory":
		return "observed"
	case "vulnerability":
		return "open"
	case "api_monitor":
		return "enabled"
	default:
		return "draft"
	}
}

func (s *PostgresStore) TransitionResource(ctx context.Context, tenantID, actor string, input ResourceActionInput) (Resource, error) {
	if ValidateResourceAction(input) != nil || strings.TrimSpace(actor) == "" {
		return Resource{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Resource{}, err
	}
	defer tx.Rollback(ctx)
	var oldStatus, creator, kind string
	err = tx.QueryRow(ctx, `SELECT status,created_by,kind FROM security_resources
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ResourceID).Scan(&oldStatus, &creator, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return Resource{}, ErrNotFound
	}
	if err != nil {
		return Resource{}, err
	}
	if oldStatus == "pending_review" && (actor == creator || input.Status == "pending_review") ||
		oldStatus == "draft" && input.Status != "pending_review" &&
			(kind == "security_policy" || kind == "control_assessment" || kind == "siem_integration") {
		return Resource{}, ErrConflict
	}
	reviewer := interface{}(nil)
	if oldStatus == "pending_review" {
		reviewer = actor
	}
	item, err := scanResource(tx.QueryRow(ctx, `UPDATE security_resources SET status=$4,
		reviewed_by=COALESCE($5,reviewed_by),updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+resourceColumns,
		tenantID, input.OrganisationID, input.ResourceID, input.Status, reviewer))
	if err != nil {
		return Resource{}, translateSecurityError(err)
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, input.OrganisationID, "resource_status_changed", actor,
		item.ID, map[string]interface{}{"kind": kind, "from": oldStatus, "to": item.Status, "rationale": strings.TrimSpace(input.Rationale)}); err != nil {
		return Resource{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Resource{}, translateSecurityError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListAccessRequests(ctx context.Context, tenantID, organisationID string) ([]AccessRequest, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,subject,role_code,reason,privileged,
		expires_at,status,requested_by,COALESCE(reviewed_by,''),created_at
		FROM security_access_requests WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]AccessRequest, 0)
	for rows.Next() {
		var item AccessRequest
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.Subject, &item.RoleCode,
			&item.Reason, &item.Privileged, &item.ExpiresAt, &item.Status, &item.RequestedBy,
			&item.ReviewedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListAccessAssignments(ctx context.Context, tenantID, organisationID string) ([]AccessAssignment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT a.id,a.organisation_id,a.subject,a.role_code,a.request_id,a.privileged,
		r.mfa_enforced,a.expires_at,a.granted_by,a.revoked_at,COALESCE(a.revoked_by,''),a.created_at
		FROM security_access_assignments a JOIN security_access_requests r
		  ON r.tenant_id=a.tenant_id AND r.organisation_id=a.organisation_id AND r.id=a.request_id
		WHERE a.tenant_id=$1 AND a.organisation_id=$2
		ORDER BY a.created_at DESC,a.id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]AccessAssignment, 0)
	for rows.Next() {
		var item AccessAssignment
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.Subject, &item.RoleCode,
			&item.RequestID, &item.Privileged, &item.MFAEnforced, &item.ExpiresAt, &item.GrantedBy,
			&item.RevokedAt, &item.RevokedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) RequestAccess(ctx context.Context, tenantID, actor string, input AccessRequestInput) (AccessRequest, error) {
	if ValidateAccessRequest(input) != nil || strings.TrimSpace(actor) == "" || actor == input.Subject {
		return AccessRequest{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return AccessRequest{}, err
	}
	defer tx.Rollback(ctx)
	var member bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenant_memberships
		WHERE tenant_id=$1 AND organisation_id=$2 AND user_subject=$3 AND status='active')`,
		tenantID, input.OrganisationID, input.Subject).Scan(&member)
	if err != nil {
		return AccessRequest{}, err
	}
	if !member {
		return AccessRequest{}, ErrNotFound
	}
	var item AccessRequest
	err = tx.QueryRow(ctx, `INSERT INTO security_access_requests
		(id,tenant_id,organisation_id,subject,role_code,reason,privileged,expires_at,requested_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id,organisation_id,subject,role_code,reason,privileged,expires_at,status,requested_by,
		COALESCE(reviewed_by,''),created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.Subject, input.RoleCode,
		strings.TrimSpace(input.Reason), input.Privileged, input.ExpiresAt.UTC(), actor).Scan(
		&item.ID, &item.OrganisationID, &item.Subject, &item.RoleCode, &item.Reason,
		&item.Privileged, &item.ExpiresAt, &item.Status, &item.RequestedBy,
		&item.ReviewedBy, &item.CreatedAt)
	if err != nil {
		return AccessRequest{}, translateSecurityError(err)
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, input.OrganisationID, "access_requested", actor,
		item.ID, map[string]interface{}{"subject": item.Subject, "role_code": item.RoleCode, "privileged": item.Privileged}); err != nil {
		return AccessRequest{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return AccessRequest{}, translateSecurityError(err)
	}
	return item, nil
}

func (s *PostgresStore) ReviewAccess(ctx context.Context, tenantID, actor string, input AccessReviewInput) (AccessRequest, error) {
	if ValidateAccessReview(input) != nil || strings.TrimSpace(actor) == "" {
		return AccessRequest{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return AccessRequest{}, err
	}
	defer tx.Rollback(ctx)
	var item AccessRequest
	err = tx.QueryRow(ctx, `SELECT id,organisation_id,subject,role_code,reason,privileged,
		expires_at,status,requested_by,COALESCE(reviewed_by,''),created_at
		FROM security_access_requests WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.RequestID).Scan(
		&item.ID, &item.OrganisationID, &item.Subject, &item.RoleCode, &item.Reason,
		&item.Privileged, &item.ExpiresAt, &item.Status, &item.RequestedBy,
		&item.ReviewedBy, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessRequest{}, ErrNotFound
	}
	if err != nil {
		return AccessRequest{}, err
	}
	if item.Status != "pending" || actor == item.RequestedBy || actor == item.Subject ||
		input.Decision == "approved" && !item.ExpiresAt.After(time.Now()) {
		return AccessRequest{}, ErrConflict
	}
	if input.Decision == "approved" {
		var member bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenant_memberships
			WHERE tenant_id=$1 AND organisation_id=$2 AND user_subject=$3 AND status='active')`,
			tenantID, input.OrganisationID, item.Subject).Scan(&member)
		if err != nil {
			return AccessRequest{}, err
		}
		if !member {
			return AccessRequest{}, ErrConflict
		}
	}
	err = tx.QueryRow(ctx, `UPDATE security_access_requests SET status=$4,reviewed_by=$5,
		review_rationale=$6,mfa_enforced=$7,reviewed_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,organisation_id,subject,role_code,reason,privileged,expires_at,status,
		requested_by,COALESCE(reviewed_by,''),created_at`,
		tenantID, input.OrganisationID, input.RequestID, input.Decision, actor,
		strings.TrimSpace(input.Rationale), input.MFAEnforced).Scan(
		&item.ID, &item.OrganisationID, &item.Subject, &item.RoleCode, &item.Reason,
		&item.Privileged, &item.ExpiresAt, &item.Status, &item.RequestedBy,
		&item.ReviewedBy, &item.CreatedAt)
	if err != nil {
		return AccessRequest{}, translateSecurityError(err)
	}
	if input.Decision == "approved" {
		var activeAssignment bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM security_access_assignments
			WHERE tenant_id=$1 AND organisation_id=$2 AND subject=$3 AND role_code=$4
			  AND revoked_at IS NULL AND expires_at>NOW())`,
			tenantID, input.OrganisationID, item.Subject, item.RoleCode).Scan(&activeAssignment)
		if err != nil {
			return AccessRequest{}, err
		}
		if activeAssignment {
			return AccessRequest{}, ErrConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE security_access_assignments
			SET revoked_at=NOW(),revoked_by=$4
			WHERE tenant_id=$1 AND organisation_id=$2 AND subject=$3 AND role_code=$5
			  AND revoked_at IS NULL AND expires_at<=NOW()`,
			tenantID, input.OrganisationID, item.Subject, actor, item.RoleCode); err != nil {
			return AccessRequest{}, translateSecurityError(err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO security_access_assignments
			(id,tenant_id,organisation_id,subject,role_code,request_id,privileged,expires_at,granted_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			uuid.NewString(), tenantID, input.OrganisationID, item.Subject, item.RoleCode,
			item.ID, item.Privileged, item.ExpiresAt, actor)
		if err != nil {
			return AccessRequest{}, translateSecurityError(err)
		}
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, input.OrganisationID, "access_"+input.Decision, actor,
		item.ID, map[string]interface{}{"subject": item.Subject, "role_code": item.RoleCode, "rationale": strings.TrimSpace(input.Rationale)}); err != nil {
		return AccessRequest{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return AccessRequest{}, translateSecurityError(err)
	}
	return item, nil
}

func (s *PostgresStore) RevokeAccess(ctx context.Context, tenantID, actor, organisationID, subject, roleCode string) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var assignmentID string
	err = tx.QueryRow(ctx, `UPDATE security_access_assignments SET revoked_at=NOW(),revoked_by=$5
		WHERE tenant_id=$1 AND organisation_id=$2 AND subject=$3 AND role_code=$4
		  AND revoked_at IS NULL
		RETURNING id`, tenantID, organisationID, subject, roleCode, actor).Scan(&assignmentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return translateSecurityError(err)
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, organisationID, "access_revoked", actor,
		assignmentID, map[string]interface{}{"subject": subject, "role_code": roleCode}); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return translateSecurityError(err)
	}
	return nil
}

func (s *PostgresStore) HasRole(ctx context.Context, tenantID, organisationID, subject, roleCode string) (bool, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var hasRole bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM security_access_assignments
		WHERE tenant_id=$1 AND organisation_id=$2 AND subject=$3 AND role_code=$4
		  AND revoked_at IS NULL AND expires_at>NOW())`,
		tenantID, organisationID, subject, roleCode).Scan(&hasRole)
	if err != nil {
		return false, err
	}
	return hasRole, tx.Commit(ctx)
}

func (s *PostgresStore) IsTenantOwner(ctx context.Context, tenantID, organisationID, subject string) (bool, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var owner bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenant_memberships
		WHERE tenant_id=$1 AND organisation_id=$2 AND user_subject=$3
		  AND role='tenant-owner' AND status='active')`,
		tenantID, organisationID, subject).Scan(&owner)
	if err != nil {
		return false, err
	}
	return owner, tx.Commit(ctx)
}

const eventColumns = `id,organisation_id,source,event_type,severity,COALESCE(resource_ref,''),
	COALESCE(external_id,''),details,actor,occurred_at,created_at,acknowledged_at,COALESCE(acknowledged_by,'')`

func scanSecurityEvent(row interface{ Scan(...any) error }) (SecurityEvent, error) {
	var item SecurityEvent
	var details []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Source, &item.EventType, &item.Severity,
		&item.ResourceRef, &item.ExternalID, &details, &item.Actor, &item.OccurredAt,
		&item.CreatedAt, &item.AcknowledgedAt, &item.AcknowledgedBy)
	if err != nil {
		return SecurityEvent{}, err
	}
	if err = json.Unmarshal(details, &item.Details); err != nil {
		return SecurityEvent{}, err
	}
	return item, nil
}

func (s *PostgresStore) CreateEvent(ctx context.Context, tenantID, actor string, input SecurityEventInput) (SecurityEvent, error) {
	if ValidateSecurityEvent(input) != nil || strings.TrimSpace(actor) == "" {
		return SecurityEvent{}, ErrInvalidInput
	}
	occurredAt := input.OccurredAt
	if occurredAt.IsZero() {
		occurredAt = time.Now().UTC()
	}
	eventDetails := input.Details
	if eventDetails == nil {
		eventDetails = map[string]interface{}{}
	}
	details, err := json.Marshal(eventDetails)
	if err != nil {
		return SecurityEvent{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return SecurityEvent{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanSecurityEvent(tx.QueryRow(ctx, `INSERT INTO security_events
		(id,tenant_id,organisation_id,source,event_type,severity,resource_ref,external_id,details,actor,occurred_at)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),NULLIF($8,''),$9::jsonb,$10,$11)
		ON CONFLICT (tenant_id,organisation_id,source,external_id)
		WHERE external_id IS NOT NULL DO NOTHING
		RETURNING `+eventColumns, uuid.NewString(), tenantID, input.OrganisationID,
		strings.TrimSpace(input.Source), strings.TrimSpace(input.EventType), input.Severity,
		strings.TrimSpace(input.ResourceRef), strings.TrimSpace(input.ExternalID), details, actor, occurredAt))
	if errors.Is(err, pgx.ErrNoRows) && input.ExternalID != "" {
		item, err = scanSecurityEvent(tx.QueryRow(ctx, `SELECT `+eventColumns+`
			FROM security_events WHERE tenant_id=$1 AND organisation_id=$2 AND source=$3 AND external_id=$4`,
			tenantID, input.OrganisationID, input.Source, input.ExternalID))
		if err != nil {
			return SecurityEvent{}, err
		}
		return item, tx.Commit(ctx)
	}
	if err != nil {
		return SecurityEvent{}, translateSecurityError(err)
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, input.OrganisationID, "security_event_ingested", actor,
		item.ID, map[string]interface{}{"source": item.Source, "event_type": item.EventType, "severity": item.Severity}); err != nil {
		return SecurityEvent{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return SecurityEvent{}, translateSecurityError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListEvents(ctx context.Context, tenantID string, filter EventFilter) ([]SecurityEvent, error) {
	if filter.Limit <= 0 || filter.Limit > 500 {
		filter.Limit = 100
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+eventColumns+` FROM security_events
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3::timestamptz IS NULL OR occurred_at>$3)
		ORDER BY occurred_at DESC,id LIMIT $4`,
		tenantID, filter.OrganisationID, nullableTime(filter.After), filter.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SecurityEvent, 0)
	for rows.Next() {
		item, scanErr := scanSecurityEvent(rows)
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

func (s *PostgresStore) AcknowledgeEvent(ctx context.Context, tenantID, actor string, input EventAckInput) (SecurityEvent, error) {
	if ValidateEventAck(input) != nil || strings.TrimSpace(actor) == "" {
		return SecurityEvent{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return SecurityEvent{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanSecurityEvent(tx.QueryRow(ctx, `UPDATE security_events
		SET acknowledged_at=NOW(),acknowledged_by=$4
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND acknowledged_at IS NULL
		RETURNING `+eventColumns, tenantID, input.OrganisationID, input.EventID, actor))
	if errors.Is(err, pgx.ErrNoRows) {
		return SecurityEvent{}, ErrNotFound
	}
	if err != nil {
		return SecurityEvent{}, translateSecurityError(err)
	}
	if err = appendSecurityAudit(ctx, tx, tenantID, input.OrganisationID, "security_event_acknowledged", actor,
		item.ID, map[string]interface{}{"rationale": strings.TrimSpace(input.Rationale)}); err != nil {
		return SecurityEvent{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return SecurityEvent{}, translateSecurityError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListAudit(ctx context.Context, tenantID, organisationID string, limit int) ([]SecurityAuditEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,event_type,actor,details,occurred_at
		FROM security_audit_events WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY occurred_at DESC,id LIMIT $3`, tenantID, organisationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]SecurityAuditEvent, 0)
	for rows.Next() {
		var item SecurityAuditEvent
		var details []byte
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.EventType, &item.Actor, &details, &item.OccurredAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(details, &item.Details); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func appendSecurityAudit(ctx context.Context, tx pgx.Tx, tenantID, organisationID, eventType, actor, targetID string, details map[string]interface{}) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO security_audit_events
		(id,tenant_id,organisation_id,event_type,actor,target_id,details)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7::jsonb)`,
		uuid.NewString(), tenantID, organisationID, eventType, actor, targetID, raw)
	return err
}

func nullableTime(value time.Time) interface{} {
	if value.IsZero() {
		return nil
	}
	return value
}

func translateSecurityError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" || pgErr.Code == "23514" || pgErr.Code == "23503" {
			return ErrConflict
		}
	}
	return err
}
