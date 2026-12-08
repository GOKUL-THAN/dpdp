package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const evidenceColumns = `id::text,organisation_id,project_id::text,scope_id::text,title,
	description,created_by,created_at`

func scanEvidence(row interface{ Scan(...any) error }) (Evidence, error) {
	var item Evidence
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.ScopeID,
		&item.Title, &item.Description, &item.CreatedBy, &item.CreatedAt)
	return item, err
}

const evidenceVersionColumns = `id::text,organisation_id,evidence_id::text,version_number,
	file_name,content_type,content_hash,size_bytes,status,uploaded_by,COALESCE(reviewed_by,''),
	COALESCE(review_rationale,''),created_at,reviewed_at`

func scanEvidenceVersion(row interface{ Scan(...any) error }) (EvidenceVersion, error) {
	var item EvidenceVersion
	err := row.Scan(&item.ID, &item.OrganisationID, &item.EvidenceID, &item.Version,
		&item.FileName, &item.ContentType, &item.ContentHash, &item.SizeBytes, &item.Status,
		&item.UploadedBy, &item.ReviewedBy, &item.ReviewRationale, &item.CreatedAt, &item.ReviewedAt)
	return item, err
}

func (s *PostgresStore) CreateEvidence(ctx context.Context, tenantID, actor string, input EvidenceInput) (Evidence, error) {
	if !ValidEvidenceInput(input) || strings.TrimSpace(actor) == "" {
		return Evidence{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return Evidence{}, err
	}
	if err = requireActive(status); err != nil {
		return Evidence{}, err
	}
	item, err := scanEvidence(tx.QueryRow(ctx, `INSERT INTO audit_evidence
		(id,tenant_id,organisation_id,project_id,scope_id,title,description,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+evidenceColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID, input.ScopeID,
		strings.TrimSpace(input.Title), strings.TrimSpace(input.Description), actor))
	if err != nil {
		return Evidence{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"evidence_created", "evidence", item.ID, map[string]interface{}{"scope_id": item.ScopeID, "title": item.Title}); err != nil {
		return Evidence{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) AddEvidenceVersion(ctx context.Context, tenantID, actor, evidenceID string,
	input EvidenceVersionInput, storage DocumentStorage) (item EvidenceVersion, retErr error) {
	if !ValidID(evidenceID) || !ValidEvidenceVersionInput(input) || strings.TrimSpace(actor) == "" {
		return EvidenceVersion{}, ErrInvalidInput
	}
	if storage == nil {
		return EvidenceVersion{}, ErrStorage
	}
	contentHash := fileHash(input.Content)
	item = EvidenceVersion{ID: uuid.NewString(), Version: 1, FileName: input.FileName,
		ContentType: input.ContentType, ContentHash: contentHash,
		SizeBytes: int64(len(input.Content)), Status: "pending_review", UploadedBy: actor}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return EvidenceVersion{}, err
	}
	defer tx.Rollback(ctx)
	var organisationID, projectID, scopeID string
	err = tx.QueryRow(ctx, `SELECT organisation_id,project_id::text,scope_id::text
		FROM audit_evidence WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		tenantID, evidenceID).Scan(&organisationID, &projectID, &scopeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return EvidenceVersion{}, ErrNotFound
	}
	if err != nil {
		return EvidenceVersion{}, err
	}
	status, err := lockProject(ctx, tx, tenantID, organisationID, projectID)
	if err != nil {
		return EvidenceVersion{}, err
	}
	if err = requireActive(status); err != nil {
		return EvidenceVersion{}, err
	}
	var latest int
	err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_number),0) FROM audit_evidence_versions
		WHERE tenant_id=$1 AND organisation_id=$2 AND evidence_id=$3`,
		tenantID, organisationID, evidenceID).Scan(&latest)
	if err != nil {
		return EvidenceVersion{}, err
	}
	item.Version = latest + 1
	item.OrganisationID, item.EvidenceID = organisationID, evidenceID
	storageKey := item.ID
	if err = storage.Put(ctx, tenantID, storageKey, input.Content); err != nil {
		return EvidenceVersion{}, err
	}
	stored := false
	defer func() {
		if !stored {
			if cleanupErr := storage.Delete(context.Background(), tenantID, storageKey); cleanupErr != nil {
				retErr = fmt.Errorf("%w; failed to remove uncommitted attachment: %v", ErrStorage, cleanupErr)
			}
		}
	}()
	item, err = scanEvidenceVersion(tx.QueryRow(ctx, `INSERT INTO audit_evidence_versions
		(id,tenant_id,organisation_id,project_id,evidence_id,version_number,storage_key,file_name,
		 content_type,content_hash,size_bytes,uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+evidenceVersionColumns,
		item.ID, tenantID, organisationID, projectID, evidenceID, item.Version, storageKey,
		input.FileName, input.ContentType, contentHash, len(input.Content), actor))
	if err != nil {
		return EvidenceVersion{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, organisationID, projectID, actor,
		"evidence_version_uploaded", "evidence_version", item.ID,
		map[string]interface{}{"evidence_id": evidenceID, "version": item.Version, "sha256": item.ContentHash}); err != nil {
		return EvidenceVersion{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return EvidenceVersion{}, auditDBError(err)
	}
	stored = true
	return item, nil
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+evidenceColumns+` FROM audit_evidence e
		JOIN audit_projects p ON p.tenant_id=e.tenant_id AND p.organisation_id=e.organisation_id
		 AND p.id=e.project_id
		WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.project_id=$3
		  AND (NOT $5 OR p.status IN ('active','closed'))
		  AND (NOT $5 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=e.tenant_id AND a.organisation_id=e.organisation_id
			  AND a.project_id=e.project_id AND a.scope_id=e.scope_id AND a.auditor_subject=$4
			  AND a.status='active'))
		  AND (NOT $5 OR EXISTS (SELECT 1 FROM audit_evidence_versions v
			WHERE v.tenant_id=e.tenant_id AND v.organisation_id=e.organisation_id
			  AND v.evidence_id=e.id AND v.status='approved'))
		ORDER BY e.created_at DESC,e.id LIMIT 500`, tenantID, organisationID, projectID, actor, restricted)
	if err != nil {
		return nil, err
	}
	items := make([]Evidence, 0)
	for rows.Next() {
		item, scanErr := scanEvidence(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		item.Versions = make([]EvidenceVersion, 0)
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for index := range items {
		versionRows, queryErr := tx.Query(ctx, `SELECT `+evidenceVersionColumns+` FROM audit_evidence_versions
			WHERE tenant_id=$1 AND organisation_id=$2 AND evidence_id=$3
			  AND (NOT $4 OR status='approved')
			ORDER BY version_number`, tenantID, organisationID, items[index].ID, restricted)
		if queryErr != nil {
			return nil, queryErr
		}
		for versionRows.Next() {
			version, scanErr := scanEvidenceVersion(versionRows)
			if scanErr != nil {
				versionRows.Close()
				return nil, scanErr
			}
			items[index].Versions = append(items[index].Versions, version)
		}
		if queryErr = versionRows.Err(); queryErr != nil {
			versionRows.Close()
			return nil, queryErr
		}
		versionRows.Close()
		if len(items[index].Versions) > 0 {
			items[index].Status = items[index].Versions[len(items[index].Versions)-1].Status
		} else {
			items[index].Status = "awaiting_attachment"
		}
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewEvidenceVersion(ctx context.Context, tenantID, actor string, input EvidenceVersionReview) (EvidenceVersion, error) {
	if !ValidEvidenceReview(input) || strings.TrimSpace(actor) == "" {
		return EvidenceVersion{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return EvidenceVersion{}, err
	}
	defer tx.Rollback(ctx)
	var projectID, uploadedBy, status string
	err = tx.QueryRow(ctx, `SELECT project_id::text,uploaded_by,status FROM audit_evidence_versions
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.VersionID).Scan(&projectID, &uploadedBy, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return EvidenceVersion{}, ErrNotFound
	}
	if err != nil {
		return EvidenceVersion{}, err
	}
	if uploadedBy == actor || status != "pending_review" {
		return EvidenceVersion{}, ErrConflict
	}
	if _, err = lockProject(ctx, tx, tenantID, input.OrganisationID, projectID); err != nil {
		return EvidenceVersion{}, err
	}
	next := "approved"
	if input.Decision == "reject" {
		next = "rejected"
	}
	item, err := scanEvidenceVersion(tx.QueryRow(ctx, `UPDATE audit_evidence_versions
		SET status=$4,reviewed_by=$5,review_rationale=$6,reviewed_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 RETURNING `+evidenceVersionColumns,
		tenantID, input.OrganisationID, input.VersionID, next, actor, strings.TrimSpace(input.Rationale)))
	if err != nil {
		return EvidenceVersion{}, err
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, projectID, actor,
		"evidence_version_"+next, "evidence_version", item.ID,
		map[string]interface{}{"rationale": input.Rationale, "sha256": item.ContentHash}); err != nil {
		return EvidenceVersion{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) GetEvidenceDocument(ctx context.Context, tenantID, actor, versionID string,
	restricted bool, storage DocumentStorage) (EvidenceDocument, error) {
	if !ValidID(versionID) || strings.TrimSpace(actor) == "" {
		return EvidenceDocument{}, ErrInvalidInput
	}
	if storage == nil {
		return EvidenceDocument{}, ErrStorage
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return EvidenceDocument{}, err
	}
	defer tx.Rollback(ctx)
	var projectID, scopeID, storageKey string
	var item EvidenceVersion
	err = tx.QueryRow(ctx, `SELECT v.id::text,v.organisation_id,v.evidence_id::text,v.version_number,
		 v.file_name,v.content_type,v.content_hash,v.size_bytes,v.status,v.uploaded_by,
		 COALESCE(v.reviewed_by,''),COALESCE(v.review_rationale,''),v.created_at,v.reviewed_at,
		 v.project_id::text,e.scope_id::text,v.storage_key::text
		FROM audit_evidence_versions v JOIN audit_evidence e
		  ON e.tenant_id=v.tenant_id AND e.organisation_id=v.organisation_id
		 AND e.project_id=v.project_id AND e.id=v.evidence_id
		JOIN audit_projects p ON p.tenant_id=e.tenant_id AND p.organisation_id=e.organisation_id
		  AND p.id=e.project_id
		WHERE v.tenant_id=$1 AND v.id=$2 AND (NOT $4 OR p.status IN ('active','closed'))
		  AND (NOT $4 OR v.status='approved')
		  AND (NOT $4 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=e.tenant_id AND a.organisation_id=e.organisation_id
			  AND a.project_id=e.project_id AND a.scope_id=e.scope_id AND a.auditor_subject=$3
			  AND a.status='active'))`,
		tenantID, versionID, actor, restricted).Scan(
		&item.ID, &item.OrganisationID, &item.EvidenceID, &item.Version, &item.FileName,
		&item.ContentType, &item.ContentHash, &item.SizeBytes, &item.Status, &item.UploadedBy,
		&item.ReviewedBy, &item.ReviewRationale, &item.CreatedAt, &item.ReviewedAt,
		&projectID, &scopeID, &storageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return EvidenceDocument{}, ErrNotFound
	}
	if err != nil {
		return EvidenceDocument{}, err
	}
	if err = lockProjectForRead(ctx, tx, tenantID, item.OrganisationID, projectID); err != nil {
		return EvidenceDocument{}, err
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, projectID, actor,
		"evidence_version_accessed", "evidence_version", item.ID,
		map[string]interface{}{"scope_id": scopeID, "version": item.Version}); err != nil {
		return EvidenceDocument{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return EvidenceDocument{}, err
	}
	content, err := storage.Get(ctx, tenantID, storageKey)
	if err != nil {
		return EvidenceDocument{}, err
	}
	if int64(len(content)) != item.SizeBytes || fileHash(content) != item.ContentHash {
		return EvidenceDocument{}, ErrIntegrity
	}
	return EvidenceDocument{Version: item, Content: content}, nil
}

func lockProjectForRead(ctx context.Context, tx pgx.Tx, tenantID, organisationID, projectID string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM audit_projects
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, projectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

const findingColumns = `id::text,organisation_id,project_id::text,scope_id::text,
	COALESCE(test_id::text,''),title,description,severity,status,created_by,
	COALESCE(reviewed_by,''),created_at`

func scanFinding(row interface{ Scan(...any) error }) (Finding, error) {
	var item Finding
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.ScopeID,
		&item.TestID, &item.Title, &item.Description, &item.Severity, &item.Status,
		&item.CreatedBy, &item.ReviewedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) CreateFinding(ctx context.Context, tenantID, actor string, input FindingInput) (Finding, error) {
	if !ValidFindingInput(input) || strings.TrimSpace(actor) == "" {
		return Finding{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Finding{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return Finding{}, err
	}
	if err = requireActive(status); err != nil {
		return Finding{}, err
	}
	item, err := scanFinding(tx.QueryRow(ctx, `INSERT INTO audit_findings
		(id,tenant_id,organisation_id,project_id,scope_id,test_id,title,description,severity,created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10) RETURNING `+findingColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID, input.ScopeID,
		input.TestID, strings.TrimSpace(input.Title), strings.TrimSpace(input.Description), input.Severity, actor))
	if err != nil {
		return Finding{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"finding_created", "finding", item.ID, map[string]interface{}{"scope_id": item.ScopeID, "severity": item.Severity}); err != nil {
		return Finding{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) ListFindings(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) ([]Finding, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+findingColumns+` FROM audit_findings f
		JOIN audit_projects p ON p.tenant_id=f.tenant_id AND p.organisation_id=f.organisation_id
		 AND p.id=f.project_id
		WHERE f.tenant_id=$1 AND f.organisation_id=$2 AND f.project_id=$3
		  AND (NOT $5 OR (p.status IN ('active','closed') AND EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=f.tenant_id AND a.organisation_id=f.organisation_id
			  AND a.project_id=f.project_id AND a.scope_id=f.scope_id AND a.auditor_subject=$4
			  AND a.status='active')))
		ORDER BY f.created_at DESC,f.id`, tenantID, organisationID, projectID, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Finding, 0)
	for rows.Next() {
		item, scanErr := scanFinding(rows)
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

func (s *PostgresStore) ReviewFinding(ctx context.Context, tenantID, actor string, input FindingReview) (Finding, error) {
	if !ValidFindingReview(input) || strings.TrimSpace(actor) == "" {
		return Finding{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Finding{}, err
	}
	defer tx.Rollback(ctx)
	var projectID, createdBy, status string
	err = tx.QueryRow(ctx, `SELECT project_id::text,created_by,status FROM audit_findings
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.FindingID).Scan(&projectID, &createdBy, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Finding{}, ErrNotFound
	}
	if err != nil {
		return Finding{}, err
	}
	if createdBy == actor || status != "pending_review" {
		return Finding{}, ErrConflict
	}
	if _, err = lockProject(ctx, tx, tenantID, input.OrganisationID, projectID); err != nil {
		return Finding{}, err
	}
	next := "accepted"
	if input.Decision == "reject" {
		next = "rejected"
	}
	item, err := scanFinding(tx.QueryRow(ctx, `UPDATE audit_findings SET status=$4,reviewed_by=$5,
		review_rationale=$6,reviewed_at=NOW() WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+findingColumns, tenantID, input.OrganisationID, input.FindingID,
		next, actor, strings.TrimSpace(input.Rationale)))
	if err != nil {
		return Finding{}, err
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"finding_"+next, "finding", item.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Finding{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

const actionColumns = `id::text,organisation_id,project_id::text,finding_id::text,title,
	owner_subject,due_at,status,COALESCE(resolution,''),created_by,COALESCE(verified_by,''),
	created_at,updated_at`
const actionListColumns = `c.id::text,c.organisation_id,c.project_id::text,c.finding_id::text,c.title,
	c.owner_subject,c.due_at,c.status,COALESCE(c.resolution,''),c.created_by,
	COALESCE(c.verified_by,''),c.created_at,c.updated_at`

func scanCorrectiveAction(row interface{ Scan(...any) error }) (CorrectiveAction, error) {
	var item CorrectiveAction
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.FindingID,
		&item.Title, &item.OwnerSubject, &item.DueAt, &item.Status, &item.Resolution,
		&item.CreatedBy, &item.VerifiedBy, &item.CreatedAt, &item.UpdatedAt)
	return item, err
}

func (s *PostgresStore) CreateCorrectiveAction(ctx context.Context, tenantID, actor string, input CorrectiveActionInput) (CorrectiveAction, error) {
	if !ValidCorrectiveActionInput(input, time.Now()) || strings.TrimSpace(actor) == "" {
		return CorrectiveAction{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return CorrectiveAction{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return CorrectiveAction{}, err
	}
	if err = requireActive(status); err != nil {
		return CorrectiveAction{}, err
	}
	var findingStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM audit_findings
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3 AND id=$4`,
		tenantID, input.OrganisationID, input.ProjectID, input.FindingID).Scan(&findingStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return CorrectiveAction{}, ErrNotFound
	}
	if err != nil {
		return CorrectiveAction{}, err
	}
	if findingStatus != "accepted" {
		return CorrectiveAction{}, ErrConflict
	}
	item, err := scanCorrectiveAction(tx.QueryRow(ctx, `INSERT INTO audit_corrective_actions
		(id,tenant_id,organisation_id,project_id,finding_id,title,owner_subject,due_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+actionColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID, input.FindingID,
		strings.TrimSpace(input.Title), strings.TrimSpace(input.OwnerSubject), input.DueAt, actor))
	if err != nil {
		return CorrectiveAction{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"corrective_action_created", "corrective_action", item.ID,
		map[string]interface{}{"finding_id": item.FindingID, "owner_subject": item.OwnerSubject, "due_at": item.DueAt}); err != nil {
		return CorrectiveAction{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) UpdateCorrectiveAction(ctx context.Context, tenantID, actor string,
	actorRoles []string, input CorrectiveActionUpdate) (CorrectiveAction, error) {
	if !ValidCorrectiveActionUpdate(input) || strings.TrimSpace(actor) == "" {
		return CorrectiveAction{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return CorrectiveAction{}, err
	}
	defer tx.Rollback(ctx)
	var owner, projectID, status string
	err = tx.QueryRow(ctx, `SELECT owner_subject,project_id::text,status FROM audit_corrective_actions
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ActionID).Scan(&owner, &projectID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return CorrectiveAction{}, ErrNotFound
	}
	if err != nil {
		return CorrectiveAction{}, err
	}
	projectStatus, err := lockProject(ctx, tx, tenantID, input.OrganisationID, projectID)
	if err != nil {
		return CorrectiveAction{}, err
	}
	if projectStatus != "active" {
		return CorrectiveAction{}, ErrConflict
	}
	manager := hasAuditRole(actorRoles, "audit-manager", "privacy-admin")
	reviewer := hasAuditRole(actorRoles, "audit-reviewer", "audit-manager", "privacy-admin")
	next := ""
	switch input.Decision {
	case "start":
		if status != "open" || (!manager && owner != actor) {
			return CorrectiveAction{}, ErrConflict
		}
		next = "in_progress"
	case "resolve":
		if status != "in_progress" || (!manager && owner != actor) {
			return CorrectiveAction{}, ErrConflict
		}
		next = "resolved"
	case "verify":
		if status != "resolved" || owner == actor || !reviewer {
			return CorrectiveAction{}, ErrConflict
		}
		next = "verified"
	case "reopen":
		if status != "resolved" || !manager {
			return CorrectiveAction{}, ErrConflict
		}
		next = "in_progress"
	case "cancel":
		if !manager || (status != "open" && status != "in_progress") {
			return CorrectiveAction{}, ErrConflict
		}
		next = "cancelled"
	}
	item, err := scanCorrectiveAction(tx.QueryRow(ctx, `UPDATE audit_corrective_actions
		SET status=$4,resolution=CASE WHEN $5='resolve' THEN $6 ELSE resolution END,
		    verified_by=CASE WHEN $5='verify' THEN $7 WHEN $5='reopen' THEN NULL ELSE verified_by END,
		    updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 RETURNING `+actionColumns,
		tenantID, input.OrganisationID, input.ActionID, next, input.Decision,
		strings.TrimSpace(input.Resolution), actor))
	if err != nil {
		return CorrectiveAction{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"corrective_action_"+input.Decision, "corrective_action", item.ID,
		map[string]interface{}{"from": status, "to": next, "rationale": input.Rationale}); err != nil {
		return CorrectiveAction{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func hasAuditRole(roles []string, expected ...string) bool {
	for _, role := range roles {
		for _, candidate := range expected {
			if role == candidate {
				return true
			}
		}
	}
	return false
}

func (s *PostgresStore) ListCorrectiveActions(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) ([]CorrectiveAction, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+actionListColumns+` FROM audit_corrective_actions c
		JOIN audit_findings f ON f.tenant_id=c.tenant_id AND f.organisation_id=c.organisation_id
		 AND f.project_id=c.project_id AND f.id=c.finding_id
		JOIN audit_projects p ON p.tenant_id=c.tenant_id AND p.organisation_id=c.organisation_id
		 AND p.id=c.project_id
		WHERE c.tenant_id=$1 AND c.organisation_id=$2 AND c.project_id=$3
		  AND (NOT $5 OR (p.status IN ('active','closed') AND (c.owner_subject=$4 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=f.tenant_id AND a.organisation_id=f.organisation_id
			  AND a.project_id=f.project_id AND a.scope_id=f.scope_id AND a.auditor_subject=$4
			  AND a.status='active'))))
		ORDER BY c.due_at,c.id`, tenantID, organisationID, projectID, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]CorrectiveAction, 0)
	for rows.Next() {
		item, scanErr := scanCorrectiveAction(rows)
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

func (s *PostgresStore) CreateReport(ctx context.Context, tenantID, actor, organisationID, projectID string) (Report, error) {
	if !ValidID(organisationID) || !ValidID(projectID) || strings.TrimSpace(actor) == "" {
		return Report{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, organisationID, projectID)
	if err != nil {
		return Report{}, err
	}
	if status != "active" {
		return Report{}, ErrConflict
	}
	var snapshot []byte
	err = tx.QueryRow(ctx, `SELECT jsonb_build_object(
		'project', (SELECT jsonb_build_object('id',p.id,'code',p.project_code,'title',p.title,
			'audit_type',p.audit_type,'starts_at',p.starts_at,'due_at',p.due_at)
			FROM audit_projects p WHERE p.tenant_id=$1 AND p.organisation_id=$2 AND p.id=$3),
		'generated_at',NOW(),
		'scopes',COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'id',s.id,'scope_type',s.scope_type,'reference',s.reference,'title',s.title,
			'description',s.description) ORDER BY s.created_at,s.id)
			FROM audit_scopes s WHERE s.tenant_id=$1 AND s.organisation_id=$2 AND s.project_id=$3),'[]'::jsonb),
		'control_tests',COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'id',t.id,'scope_id',t.scope_id,'control_reference',t.control_reference,
			'procedure',t.procedure,'outcome',t.outcome,'notes',t.notes,
			'tested_by',t.tested_by,'tested_at',t.tested_at,'supersedes_id',t.supersedes_id)
			ORDER BY t.tested_at,t.id)
			FROM audit_control_tests t WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND t.project_id=$3),'[]'::jsonb),
		'findings',COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'id',f.id,'scope_id',f.scope_id,'test_id',f.test_id,'title',f.title,
			'description',f.description,'severity',f.severity,'status',f.status,
			'created_by',f.created_by,'reviewed_by',f.reviewed_by,
			'review_rationale',f.review_rationale,'created_at',f.created_at)
			ORDER BY f.created_at,f.id)
			FROM audit_findings f WHERE f.tenant_id=$1 AND f.organisation_id=$2 AND f.project_id=$3),'[]'::jsonb),
		'corrective_actions',COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'id',c.id,'finding_id',c.finding_id,'title',c.title,'owner_subject',c.owner_subject,
			'due_at',c.due_at,'status',c.status,'resolution',c.resolution,
			'verified_by',c.verified_by,'updated_at',c.updated_at)
			ORDER BY c.due_at,c.id)
			FROM audit_corrective_actions c WHERE c.tenant_id=$1 AND c.organisation_id=$2 AND c.project_id=$3),'[]'::jsonb),
		'approved_evidence',COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'evidence_id',e.id,'scope_id',e.scope_id,'title',e.title,
			'version_id',v.id,'version',v.version_number,'file_name',v.file_name,
			'content_type',v.content_type,'content_sha256',v.content_hash,'size_bytes',v.size_bytes,
			'uploaded_by',v.uploaded_by,'reviewed_by',v.reviewed_by,'review_rationale',v.review_rationale)
			ORDER BY e.created_at,e.id,v.version_number)
			FROM audit_evidence_versions v JOIN audit_evidence e
			  ON e.tenant_id=v.tenant_id AND e.organisation_id=v.organisation_id
			 AND e.project_id=v.project_id AND e.id=v.evidence_id
			WHERE v.tenant_id=$1 AND v.organisation_id=$2 AND v.project_id=$3 AND v.status='approved'),'[]'::jsonb),
		'auditor_assignments',COALESCE((SELECT jsonb_agg(jsonb_build_object(
			'scope_id',a.scope_id,'auditor_subject',a.auditor_subject,'assigned_by',a.assigned_by,
			'assigned_at',a.created_at) ORDER BY a.scope_id,a.auditor_subject)
			FROM audit_assignments a WHERE a.tenant_id=$1 AND a.organisation_id=$2
			  AND a.project_id=$3 AND a.status='active'),'[]'::jsonb)
	)::text`, tenantID, organisationID, projectID).Scan(&snapshot)
	if err != nil {
		return Report{}, err
	}
	canonicalSnapshot, err := canonicalJSON(snapshot)
	if err != nil {
		return Report{}, err
	}
	digest := sha256.Sum256(canonicalSnapshot)
	var version int
	err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_number),0)+1 FROM audit_reports
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3`,
		tenantID, organisationID, projectID).Scan(&version)
	if err != nil {
		return Report{}, err
	}
	item := Report{ID: uuid.NewString(), OrganisationID: organisationID, ProjectID: projectID,
		Version: version, Snapshot: snapshot, SnapshotHash: hex.EncodeToString(digest[:]),
		Status: "pending_review", CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO audit_reports
		(id,tenant_id,organisation_id,project_id,version_number,snapshot,snapshot_hash,created_by)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8)
		RETURNING created_at`, item.ID, tenantID, organisationID, projectID, version,
		snapshot, item.SnapshotHash, actor).Scan(&item.CreatedAt)
	if err != nil {
		return Report{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, organisationID, projectID, actor,
		"report_generated", "report", item.ID, map[string]interface{}{"version": version, "snapshot_sha256": item.SnapshotHash}); err != nil {
		return Report{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

const reportColumns = `id::text,organisation_id,project_id::text,version_number,snapshot,
	snapshot_hash,status,created_by,COALESCE(reviewed_by,''),COALESCE(review_rationale,''),created_at`

func scanReport(row interface{ Scan(...any) error }) (Report, error) {
	var item Report
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.Version,
		&item.Snapshot, &item.SnapshotHash, &item.Status, &item.CreatedBy,
		&item.ReviewedBy, &item.ReviewRationale, &item.CreatedAt)
	if err != nil {
		return Report{}, err
	}
	canonical, err := canonicalJSON(item.Snapshot)
	if err != nil {
		return Report{}, err
	}
	digest := sha256.Sum256(canonical)
	if hex.EncodeToString(digest[:]) != item.SnapshotHash {
		return Report{}, ErrIntegrity
	}
	return item, err
}

func (s *PostgresStore) ListReports(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) ([]Report, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+reportColumns+` FROM audit_reports r
		JOIN audit_projects p ON p.tenant_id=r.tenant_id AND p.organisation_id=r.organisation_id
		 AND p.id=r.project_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.project_id=$3
		  AND (NOT $5 OR (p.status IN ('active','closed') AND NOT EXISTS (SELECT 1 FROM audit_scopes s
			WHERE s.tenant_id=r.tenant_id AND s.organisation_id=r.organisation_id
			  AND s.project_id=r.project_id AND NOT EXISTS (
				SELECT 1 FROM audit_assignments a WHERE a.tenant_id=s.tenant_id
				  AND a.organisation_id=s.organisation_id AND a.project_id=s.project_id
				  AND a.scope_id=s.id AND a.auditor_subject=$4 AND a.status='active'))))
		ORDER BY r.version_number DESC`, tenantID, organisationID, projectID, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Report, 0)
	for rows.Next() {
		item, scanErr := scanReport(rows)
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

func (s *PostgresStore) ReviewReport(ctx context.Context, tenantID, actor string, input ReportReview) (Report, error) {
	if !ValidReportReview(input) || strings.TrimSpace(actor) == "" {
		return Report{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback(ctx)
	var projectID, createdBy, status string
	err = tx.QueryRow(ctx, `SELECT project_id::text,created_by,status FROM audit_reports
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ReportID).Scan(&projectID, &createdBy, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, ErrNotFound
	}
	if err != nil {
		return Report{}, err
	}
	if createdBy == actor || status != "pending_review" {
		return Report{}, ErrConflict
	}
	if _, err = lockProject(ctx, tx, tenantID, input.OrganisationID, projectID); err != nil {
		return Report{}, err
	}
	next := "approved"
	if input.Decision == "reject" {
		next = "rejected"
	}
	item, err := scanReport(tx.QueryRow(ctx, `UPDATE audit_reports SET status=$4,
		reviewed_by=$5,review_rationale=$6,reviewed_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 RETURNING `+reportColumns,
		tenantID, input.OrganisationID, input.ReportID, next, actor, strings.TrimSpace(input.Rationale)))
	if err != nil {
		return Report{}, err
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, projectID, actor,
		"report_"+next, "report", item.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Report{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

const eventColumns = `sequence_number,previous_hash,event_hash,event_type,entity_type,
	COALESCE(entity_id::text,''),actor_subject,details,occurred_at`

func (s *PostgresStore) ListHistory(ctx context.Context, tenantID, organisationID, projectID, actor string,
	restricted bool, beforeSequence int64, limit int) ([]AuditEvent, error) {
	if !ValidID(organisationID) || !ValidID(projectID) || strings.TrimSpace(actor) == "" ||
		beforeSequence < 0 || limit < 1 || limit > 1000 {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT e.sequence_number,e.previous_hash,e.event_hash,e.event_type,
		e.entity_type,COALESCE(e.entity_id::text,''),e.actor_subject,e.details,e.occurred_at
		FROM audit_events e WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.project_id=$3
		  AND ($4=0 OR e.sequence_number<$4)
		  AND (NOT $7 OR EXISTS (SELECT 1 FROM audit_projects p
			WHERE p.tenant_id=e.tenant_id AND p.organisation_id=e.organisation_id
			  AND p.id=e.project_id AND p.status IN ('active','closed')))
		  AND (NOT $7 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=e.tenant_id AND a.organisation_id=e.organisation_id
			  AND a.project_id=e.project_id AND a.auditor_subject=$6 AND a.status='active' AND (
			    (e.entity_type='scope' AND e.entity_id=a.scope_id) OR
			    (e.entity_type='control_test' AND EXISTS (SELECT 1 FROM audit_control_tests t
			      WHERE t.tenant_id=e.tenant_id AND t.organisation_id=e.organisation_id
			        AND t.project_id=e.project_id AND t.id=e.entity_id AND t.scope_id=a.scope_id)) OR
			    (e.entity_type='evidence' AND EXISTS (SELECT 1 FROM audit_evidence v
			      WHERE v.tenant_id=e.tenant_id AND v.organisation_id=e.organisation_id
			        AND v.project_id=e.project_id AND v.id=e.entity_id AND v.scope_id=a.scope_id)) OR
			    (e.entity_type='evidence_version' AND EXISTS (SELECT 1 FROM audit_evidence_versions v
			      JOIN audit_evidence d ON d.tenant_id=v.tenant_id AND d.organisation_id=v.organisation_id
			        AND d.project_id=v.project_id AND d.id=v.evidence_id
			      WHERE v.tenant_id=e.tenant_id AND v.organisation_id=e.organisation_id
			        AND v.project_id=e.project_id AND v.id=e.entity_id AND d.scope_id=a.scope_id)) OR
			    (e.entity_type='finding' AND EXISTS (SELECT 1 FROM audit_findings f
			      WHERE f.tenant_id=e.tenant_id AND f.organisation_id=e.organisation_id
			        AND f.project_id=e.project_id AND f.id=e.entity_id AND f.scope_id=a.scope_id)) OR
			    (e.entity_type='corrective_action' AND EXISTS (SELECT 1 FROM audit_corrective_actions c
			      JOIN audit_findings f ON f.tenant_id=c.tenant_id AND f.organisation_id=c.organisation_id
			        AND f.project_id=c.project_id AND f.id=c.finding_id
			      WHERE c.tenant_id=e.tenant_id AND c.organisation_id=e.organisation_id
			        AND c.project_id=e.project_id AND c.id=e.entity_id AND f.scope_id=a.scope_id))
			  )))
		ORDER BY e.sequence_number DESC LIMIT $5`,
		tenantID, organisationID, projectID, beforeSequence, limit, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]AuditEvent, 0)
	for rows.Next() {
		var item AuditEvent
		var details []byte
		if err = rows.Scan(&item.Sequence, &item.PreviousHash, &item.EventHash, &item.EventType,
			&item.EntityType, &item.EntityID, &item.ActorSubject, &details, &item.OccurredAt); err != nil {
			return nil, err
		}
		item.Details = append(json.RawMessage(nil), details...)
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) VerifyIntegrity(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) (IntegrityResult, error) {
	if !ValidID(organisationID) || !ValidID(projectID) || strings.TrimSpace(actor) == "" {
		return IntegrityResult{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return IntegrityResult{}, err
	}
	defer tx.Rollback(ctx)
	var projectExists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_projects
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND ($4=FALSE OR status IN ('active','closed')))`,
		tenantID, organisationID, projectID, restricted).Scan(&projectExists)
	if err != nil {
		return IntegrityResult{}, err
	}
	if !projectExists {
		return IntegrityResult{}, ErrNotFound
	}
	if restricted {
		var allScopesAssigned bool
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS (
			SELECT 1 FROM audit_scopes s WHERE s.tenant_id=$1 AND s.organisation_id=$2
			  AND s.project_id=$3 AND NOT EXISTS (
				SELECT 1 FROM audit_assignments a WHERE a.tenant_id=s.tenant_id
				  AND a.organisation_id=s.organisation_id AND a.project_id=s.project_id
				  AND a.scope_id=s.id AND a.auditor_subject=$4 AND a.status='active'))`,
			tenantID, organisationID, projectID, actor).Scan(&allScopesAssigned)
		if err != nil {
			return IntegrityResult{}, err
		}
		if !allScopesAssigned {
			return IntegrityResult{}, ErrNotFound
		}
	}
	rows, err := tx.Query(ctx, `SELECT `+eventColumns+` FROM audit_events
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3 ORDER BY sequence_number`,
		tenantID, organisationID, projectID)
	if err != nil {
		return IntegrityResult{}, err
	}
	result := IntegrityResult{Valid: true, HeadHash: strings.Repeat("0", 64)}
	expectedPrevious := result.HeadHash
	for rows.Next() {
		var item AuditEvent
		var details []byte
		if err = rows.Scan(&item.Sequence, &item.PreviousHash, &item.EventHash, &item.EventType,
			&item.EntityType, &item.EntityID, &item.ActorSubject, &details, &item.OccurredAt); err != nil {
			rows.Close()
			return IntegrityResult{}, err
		}
		result.EventCount++
		canonicalDetails, canonicalErr := canonicalJSON(details)
		if canonicalErr != nil {
			rows.Close()
			return IntegrityResult{}, canonicalErr
		}
		calculated, hashErr := calculateEventHash(item, expectedPrevious, canonicalDetails)
		if hashErr != nil {
			rows.Close()
			return IntegrityResult{}, hashErr
		}
		if item.Sequence != result.EventCount || item.PreviousHash != expectedPrevious ||
			item.EventHash != calculated {
			result.Valid = false
		}
		expectedPrevious = item.EventHash
		result.HeadHash = item.EventHash
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return IntegrityResult{}, err
	}
	rows.Close()
	if err = tx.Commit(ctx); err != nil {
		return IntegrityResult{}, err
	}
	return result, nil
}

func canonicalJSON(value []byte) ([]byte, error) {
	var decoded interface{}
	if err := json.Unmarshal(value, &decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}

func calculateEventHash(item AuditEvent, previousHash string, details []byte) (string, error) {
	hashInput := struct {
		Sequence     int64           `json:"sequence"`
		PreviousHash string          `json:"previous_hash"`
		EventType    string          `json:"event_type"`
		EntityType   string          `json:"entity_type"`
		EntityID     string          `json:"entity_id"`
		ActorSubject string          `json:"actor_subject"`
		Details      json.RawMessage `json:"details"`
		OccurredAt   string          `json:"occurred_at"`
	}{item.Sequence, previousHash, item.EventType, item.EntityType, item.EntityID,
		item.ActorSubject, details, item.OccurredAt.UTC().Format(time.RFC3339Nano)}
	canonical, err := json.Marshal(hashInput)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(canonical)
	return hex.EncodeToString(hash[:]), nil
}

var _ Store = (*PostgresStore)(nil)
