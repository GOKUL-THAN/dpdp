package vendors

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func scanEvidence(row interface{ Scan(...any) error }) (Evidence, error) {
	var item Evidence
	err := row.Scan(&item.ID, &item.OrganisationID, &item.VendorID, &item.ContractID,
		&item.EvidenceType, &item.Title, &item.Reference, &item.ContentHash,
		&item.ValidFrom, &item.ValidUntil, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Evidence{}, err
	}
	return item, nil
}

const evidenceColumns = `id,organisation_id,vendor_id,COALESCE(contract_id::text,''),
	evidence_type,title,reference,content_hash,valid_from,valid_until,created_by,created_at`

func (s *PostgresStore) AddEvidence(ctx context.Context, tenantID, actor string, input EvidenceInput) (Evidence, error) {
	if ValidateEvidence(input) != nil || strings.TrimSpace(actor) == "" {
		return Evidence{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if input.ContractID == "" {
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendors
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3)`,
			tenantID, input.OrganisationID, input.VendorID).Scan(&exists)
	} else {
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_contracts
			WHERE tenant_id=$1 AND organisation_id=$2 AND vendor_id=$3 AND id=$4)`,
			tenantID, input.OrganisationID, input.VendorID, input.ContractID).Scan(&exists)
	}
	if err != nil {
		return Evidence{}, err
	}
	if !exists {
		return Evidence{}, ErrNotFound
	}
	item, err := scanEvidence(tx.QueryRow(ctx, `INSERT INTO vendor_evidence
		(id,tenant_id,organisation_id,vendor_id,contract_id,evidence_type,title,reference,
		 content_hash,valid_from,valid_until,created_by)
		VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11,$12)
		RETURNING `+evidenceColumns, uuid.NewString(), tenantID, input.OrganisationID,
		input.VendorID, input.ContractID, input.EvidenceType, strings.TrimSpace(input.Title),
		strings.TrimSpace(input.Reference), input.ContentHash, input.ValidFrom, input.ValidUntil, actor))
	if err != nil {
		return Evidence{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, input.VendorID,
		"evidence", item.ID, "vendor_evidence_added", actor,
		map[string]interface{}{"evidence_type": item.EvidenceType, "title": item.Title}); err != nil {
		return Evidence{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Evidence{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, vendorID string) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+evidenceColumns+` FROM vendor_evidence
		WHERE tenant_id=$1 AND organisation_id=$2 AND vendor_id=$3
		ORDER BY valid_until NULLS LAST,created_at DESC`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		item, scanErr := scanEvidence(rows)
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

func scanAccess(row interface{ Scan(...any) error }) (VendorAccess, error) {
	var item VendorAccess
	err := row.Scan(&item.ID, &item.OrganisationID, &item.VendorID, &item.SystemName,
		&item.Principal, &item.AccessScope, &item.AccessLevel, &item.TicketReference,
		&item.ExpiresAt, &item.LastUsedAt, &item.Status, &item.RequestedBy,
		&item.ReviewedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return VendorAccess{}, err
	}
	return item, nil
}

const accessColumns = `id,organisation_id,vendor_id,system_name,principal,access_scope,
	access_level,ticket_reference,expires_at,last_used_at,status,requested_by,
	COALESCE(reviewed_by,''),created_at,updated_at`

func (s *PostgresStore) CreateAccess(ctx context.Context, tenantID, actor string, input VendorAccessInput) (VendorAccess, error) {
	if ValidateAccess(input, time.Now()) != nil || strings.TrimSpace(actor) == "" {
		return VendorAccess{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return VendorAccess{}, err
	}
	defer tx.Rollback(ctx)
	var vendorStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.VendorID).Scan(&vendorStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return VendorAccess{}, ErrNotFound
	}
	if err != nil {
		return VendorAccess{}, err
	}
	if vendorStatus != "approved" {
		return VendorAccess{}, ErrConflict
	}
	item, err := scanAccess(tx.QueryRow(ctx, `INSERT INTO vendor_access
		(id,tenant_id,organisation_id,vendor_id,system_name,principal,access_scope,
		 access_level,ticket_reference,expires_at,requested_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING `+accessColumns, uuid.NewString(), tenantID, input.OrganisationID,
		input.VendorID, strings.TrimSpace(input.SystemName), strings.TrimSpace(input.Principal),
		strings.TrimSpace(input.AccessScope), input.AccessLevel, strings.TrimSpace(input.TicketReference),
		input.ExpiresAt, actor))
	if err != nil {
		return VendorAccess{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, input.VendorID,
		"access", item.ID, "vendor_access_requested", actor,
		map[string]interface{}{"system_name": item.SystemName, "principal": item.Principal, "expires_at": item.ExpiresAt}); err != nil {
		return VendorAccess{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return VendorAccess{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListAccess(ctx context.Context, tenantID, organisationID, vendorID string) ([]VendorAccess, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+accessColumns+` FROM vendor_access
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR vendor_id=NULLIF($3,'')::uuid)
		ORDER BY expires_at DESC,created_at DESC`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]VendorAccess, 0)
	for rows.Next() {
		item, scanErr := scanAccess(rows)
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

func (s *PostgresStore) ReviewAccess(ctx context.Context, tenantID, actor string, input AccessActionInput) (VendorAccess, error) {
	if !validID(input.OrganisationID) || !validID(input.AccessID) ||
		!oneOf(input.Action, "approve", "reject", "revoke") ||
		!bounded(input.Rationale, 1, 4000) || strings.TrimSpace(actor) == "" {
		return VendorAccess{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return VendorAccess{}, err
	}
	defer tx.Rollback(ctx)
	var vendorID, requester, status string
	err = tx.QueryRow(ctx, `SELECT vendor_id,requested_by,status FROM vendor_access
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.AccessID).Scan(&vendorID, &requester, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return VendorAccess{}, ErrNotFound
	}
	if err != nil {
		return VendorAccess{}, err
	}
	if requester == actor {
		return VendorAccess{}, ErrConflict
	}
	if input.Action == "approve" {
		if err = requireCurrentDPA(ctx, tx, tenantID, input.OrganisationID, vendorID); err != nil {
			return VendorAccess{}, err
		}
	}
	decision := "approved"
	nextStatus := "active"
	switch input.Action {
	case "reject":
		decision, nextStatus = "rejected", "rejected"
		if status != "pending_approval" {
			return VendorAccess{}, ErrConflict
		}
	case "approve":
		if status != "pending_approval" {
			return VendorAccess{}, ErrConflict
		}
	case "revoke":
		decision, nextStatus = "revoked", "revoked"
		if status != "active" {
			return VendorAccess{}, ErrConflict
		}
	}
	if err = insertReview(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"access", input.AccessID, decision, actor, input.Rationale); err != nil {
		return VendorAccess{}, err
	}
	item, err := scanAccess(tx.QueryRow(ctx, `UPDATE vendor_access SET status=$4,
		reviewed_by=$5,revoked_at=CASE WHEN $4='revoked' THEN NOW() ELSE revoked_at END,
		updated_at=NOW() WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+accessColumns, tenantID, input.OrganisationID, input.AccessID, nextStatus, actor))
	if err != nil {
		return VendorAccess{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"access", item.ID, "vendor_access_"+nextStatus, actor,
		map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return VendorAccess{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return VendorAccess{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) RecordAccessUse(ctx context.Context, tenantID, organisationID, accessID, actor string) (VendorAccess, error) {
	if !validID(organisationID) || !validID(accessID) || strings.TrimSpace(actor) == "" {
		return VendorAccess{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return VendorAccess{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanAccess(tx.QueryRow(ctx, `UPDATE vendor_access SET last_used_at=NOW(),updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND status='active' AND expires_at>NOW()
		RETURNING `+accessColumns, tenantID, organisationID, accessID))
	if errors.Is(err, pgx.ErrNoRows) {
		return VendorAccess{}, ErrConflict
	}
	if err != nil {
		return VendorAccess{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, organisationID, item.VendorID,
		"access", item.ID, "vendor_access_used", actor,
		map[string]interface{}{"system_name": item.SystemName, "principal": item.Principal}); err != nil {
		return VendorAccess{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return VendorAccess{}, translateVendorError(err)
	}
	return item, nil
}

func scanRemediation(row interface{ Scan(...any) error }) (Remediation, error) {
	var item Remediation
	err := row.Scan(&item.ID, &item.OrganisationID, &item.VendorID, &item.AssessmentID,
		&item.Title, &item.Description, &item.Severity, &item.OwnerSubject, &item.DueAt,
		&item.Status, &item.ResolutionReference, &item.ResolutionHash, &item.CreatedBy,
		&item.VerifiedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Remediation{}, err
	}
	return item, nil
}

const remediationColumns = `id,organisation_id,vendor_id,assessment_id,title,description,severity,
	owner_subject,due_at,status,resolution_reference,COALESCE(resolution_hash,''),created_by,
	COALESCE(verified_by,''),created_at,updated_at`

func (s *PostgresStore) CreateRemediation(ctx context.Context, tenantID, actor string, input RemediationInput) (Remediation, error) {
	if ValidateRemediation(input, time.Now()) != nil || strings.TrimSpace(actor) == "" {
		return Remediation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Remediation{}, err
	}
	defer tx.Rollback(ctx)
	var assessmentStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM vendor_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND vendor_id=$3 AND id=$4`,
		tenantID, input.OrganisationID, input.VendorID, input.AssessmentID).Scan(&assessmentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Remediation{}, ErrNotFound
	}
	if err != nil {
		return Remediation{}, err
	}
	if assessmentStatus != "approved" {
		return Remediation{}, ErrConflict
	}
	item, err := scanRemediation(tx.QueryRow(ctx, `INSERT INTO vendor_remediations
		(id,tenant_id,organisation_id,vendor_id,assessment_id,title,description,severity,owner_subject,due_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING `+remediationColumns, uuid.NewString(), tenantID, input.OrganisationID,
		input.VendorID, input.AssessmentID, strings.TrimSpace(input.Title),
		strings.TrimSpace(input.Description), input.Severity, input.OwnerSubject, input.DueAt, actor))
	if err != nil {
		return Remediation{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, input.VendorID,
		"remediation", item.ID, "remediation_created", actor,
		map[string]interface{}{"severity": item.Severity, "due_at": item.DueAt, "owner_subject": item.OwnerSubject}); err != nil {
		return Remediation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Remediation{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListRemediations(ctx context.Context, tenantID, organisationID, vendorID string) ([]Remediation, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+remediationColumns+` FROM vendor_remediations
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR vendor_id=NULLIF($3,'')::uuid)
		ORDER BY due_at,status,created_at DESC`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Remediation, 0)
	for rows.Next() {
		item, scanErr := scanRemediation(rows)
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

func (s *PostgresStore) ActOnRemediation(ctx context.Context, tenantID, actor string, actorRoles []string, input RemediationActionInput) (Remediation, error) {
	if !validID(input.OrganisationID) || !validID(input.RemediationID) ||
		!oneOf(input.Action, "start", "resolve", "verify", "reopen") ||
		!bounded(input.Notes, 1, 4000) || strings.TrimSpace(actor) == "" {
		return Remediation{}, ErrInvalidInput
	}
	if input.Action == "resolve" &&
		(!bounded(input.ResolutionReference, 1, 1000) || !hashPattern.MatchString(input.ResolutionHash)) {
		return Remediation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Remediation{}, err
	}
	defer tx.Rollback(ctx)
	var vendorID, owner, status string
	err = tx.QueryRow(ctx, `SELECT vendor_id,owner_subject,status FROM vendor_remediations
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.RemediationID).Scan(&vendorID, &owner, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Remediation{}, ErrNotFound
	}
	if err != nil {
		return Remediation{}, err
	}
	next := ""
	switch input.Action {
	case "start":
		if status != "open" {
			return Remediation{}, ErrConflict
		}
		next = "in_progress"
	case "resolve":
		if status != "in_progress" {
			return Remediation{}, ErrConflict
		}
		next = "resolved"
	case "verify":
		if status != "resolved" || actor == owner {
			return Remediation{}, ErrConflict
		}
		next = "closed"
	case "reopen":
		if status != "closed" || !hasAnyRole(actorRoles, "vendor-manager", "privacy-admin", "security-analyst") {
			return Remediation{}, ErrConflict
		}
		next = "in_progress"
	}
	item, err := scanRemediation(tx.QueryRow(ctx, `UPDATE vendor_remediations SET status=$4,
		resolution_reference=CASE WHEN $5='resolve' THEN $6 ELSE resolution_reference END,
		resolution_hash=CASE WHEN $5='resolve' THEN $7 ELSE resolution_hash END,
		verified_by=CASE WHEN $5='verify' THEN $8 WHEN $5='reopen' THEN NULL ELSE verified_by END,
		updated_at=NOW() WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+remediationColumns, tenantID, input.OrganisationID, input.RemediationID,
		next, input.Action, strings.TrimSpace(input.ResolutionReference), input.ResolutionHash, actor))
	if err != nil {
		return Remediation{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"remediation", item.ID, "remediation_"+input.Action, actor,
		map[string]interface{}{"notes": input.Notes, "resolution_reference": input.ResolutionReference}); err != nil {
		return Remediation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Remediation{}, translateVendorError(err)
	}
	return item, nil
}

func hasAnyRole(roles []string, expected ...string) bool {
	for _, role := range roles {
		if oneOf(role, expected...) {
			return true
		}
	}
	return false
}
