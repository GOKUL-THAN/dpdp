package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

func auditDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23503" || pgErr.Code == "23514") {
		return ErrConflict
	}
	return err
}

func lockProject(ctx context.Context, tx pgx.Tx, tenantID, organisationID, projectID string) (string, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM audit_projects
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, projectID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return status, err
}

func requireActive(status string) error {
	if status != "active" {
		return ErrConflict
	}
	return nil
}

func recordEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, projectID,
	actor, eventType, entityType, entityID string, details map[string]interface{}) error {
	previousHash := strings.Repeat("0", 64)
	var sequence int64
	err := tx.QueryRow(ctx, `SELECT sequence_number,event_hash FROM audit_events
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3
		ORDER BY sequence_number DESC LIMIT 1`,
		tenantID, organisationID, projectID).Scan(&sequence, &previousHash)
	if errors.Is(err, pgx.ErrNoRows) {
		sequence, err = 0, nil
	}
	if err != nil {
		return err
	}
	sequence++
	if details == nil {
		details = map[string]interface{}{}
	}
	detailsJSON, err := json.Marshal(details)
	if err != nil {
		return err
	}
	occurredAt := time.Now().UTC().Truncate(time.Microsecond)
	hashInput := struct {
		Sequence     int64           `json:"sequence"`
		PreviousHash string          `json:"previous_hash"`
		EventType    string          `json:"event_type"`
		EntityType   string          `json:"entity_type"`
		EntityID     string          `json:"entity_id"`
		ActorSubject string          `json:"actor_subject"`
		Details      json.RawMessage `json:"details"`
		OccurredAt   string          `json:"occurred_at"`
	}{sequence, previousHash, eventType, entityType, entityID, actor, detailsJSON,
		occurredAt.Format(time.RFC3339Nano)}
	canonical, err := json.Marshal(hashInput)
	if err != nil {
		return err
	}
	eventHash := sha256.Sum256(canonical)
	_, err = tx.Exec(ctx, `INSERT INTO audit_events
		(id,tenant_id,organisation_id,project_id,sequence_number,previous_hash,event_hash,
		 event_type,entity_type,entity_id,actor_subject,details,occurred_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11,$12::jsonb,$13)`,
		uuid.NewString(), tenantID, organisationID, projectID, sequence, previousHash,
		hex.EncodeToString(eventHash[:]), eventType, entityType, entityID, actor, detailsJSON, occurredAt)
	return err
}

const projectColumns = `id::text,organisation_id,project_code,title,description,audit_type,status,
	starts_at,due_at,created_by,COALESCE(reviewed_by,''),created_at`

func scanProject(row interface{ Scan(...any) error }) (Project, error) {
	var item Project
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Code, &item.Title, &item.Description,
		&item.AuditType, &item.Status, &item.StartsAt, &item.DueAt, &item.CreatedBy,
		&item.ReviewedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) CreateProject(ctx context.Context, tenantID, actor string, input ProjectInput) (Project, error) {
	if !ValidProjectInput(input) || strings.TrimSpace(actor) == "" {
		return Project{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanProject(tx.QueryRow(ctx, `INSERT INTO audit_projects
		(id,tenant_id,organisation_id,project_code,title,description,audit_type,starts_at,due_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+projectColumns,
		uuid.NewString(), tenantID, input.OrganisationID, strings.TrimSpace(input.Code),
		strings.TrimSpace(input.Title), strings.TrimSpace(input.Description), input.AuditType,
		input.StartsAt, input.DueAt, actor))
	if err != nil {
		return Project{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ID, actor,
		"project_created", "project", item.ID, map[string]interface{}{"code": item.Code, "audit_type": item.AuditType}); err != nil {
		return Project{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Project{}, auditDBError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListProjects(ctx context.Context, tenantID, organisationID, actor string, restricted bool) ([]Project, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+projectColumns+` FROM audit_projects p
		WHERE p.tenant_id=$1 AND p.organisation_id=$2
		  AND (NOT $4 OR p.status IN ('active','closed'))
		  AND (NOT $4 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=p.tenant_id AND a.organisation_id=p.organisation_id
			  AND a.project_id=p.id AND a.auditor_subject=$3 AND a.status='active'))
		ORDER BY p.created_at DESC,p.id`, tenantID, organisationID, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Project, 0)
	for rows.Next() {
		item, scanErr := scanProject(rows)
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

func (s *PostgresStore) ReviewProject(ctx context.Context, tenantID, actor string, input ProjectReview) (Project, error) {
	if !ValidProjectReview(input) || strings.TrimSpace(actor) == "" {
		return Project{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback(ctx)
	var createdBy string
	var status string
	err = tx.QueryRow(ctx, `SELECT created_by,status FROM audit_projects
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ProjectID).Scan(&createdBy, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	if status != "pending_review" || createdBy == actor {
		return Project{}, ErrConflict
	}
	var scopeCount int
	if input.Decision == "approve" {
		err = tx.QueryRow(ctx, `SELECT count(*) FROM audit_scopes
			WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3`,
			tenantID, input.OrganisationID, input.ProjectID).Scan(&scopeCount)
		if err != nil {
			return Project{}, err
		}
		if scopeCount == 0 {
			return Project{}, ErrConflict
		}
	}
	nextStatus := "active"
	if input.Decision == "reject" {
		nextStatus = "rejected"
	}
	item, err := scanProject(tx.QueryRow(ctx, `UPDATE audit_projects SET status=$4,reviewed_by=$5,
		review_rationale=$6,reviewed_at=NOW() WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+projectColumns, tenantID, input.OrganisationID, input.ProjectID, nextStatus,
		actor, strings.TrimSpace(input.Rationale)))
	if err != nil {
		return Project{}, err
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ID, actor,
		"project_"+nextStatus, "project", item.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Project{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func ensureProjectCloseReady(ctx context.Context, tx pgx.Tx, tenantID, organisationID, projectID string) error {
	var reportID, reportStatus, reportHash string
	var snapshot []byte
	err := tx.QueryRow(ctx, `SELECT id::text,status,snapshot,snapshot_hash FROM audit_reports
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3
		ORDER BY version_number DESC LIMIT 1`,
		tenantID, organisationID, projectID).Scan(&reportID, &reportStatus, &snapshot, &reportHash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && reportStatus != "approved") {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	canonicalSnapshot, err := canonicalJSON(snapshot)
	if err != nil {
		return err
	}
	reportDigest := sha256.Sum256(canonicalSnapshot)
	if hex.EncodeToString(reportDigest[:]) != reportHash {
		return ErrIntegrity
	}

	var ready bool
	err = tx.QueryRow(ctx, `SELECT audit_project_closure_ready($1,$2,$3)`,
		tenantID, organisationID, projectID).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return ErrConflict
	}
	return nil
}

const projectClosureColumns = `id::text,organisation_id,project_id::text,version_number,status,
	request_rationale,requested_by,COALESCE(review_rationale,''),COALESCE(reviewed_by,''),
	created_at,reviewed_at`

func scanProjectClosure(row interface{ Scan(...any) error }) (ProjectClosure, error) {
	var item ProjectClosure
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.Version, &item.Status,
		&item.RequestRationale, &item.RequestedBy, &item.ReviewRationale, &item.ReviewedBy,
		&item.CreatedAt, &item.ReviewedAt)
	return item, err
}

func (s *PostgresStore) RequestProjectClosure(ctx context.Context, tenantID, actor string,
	input ProjectClosureInput) (ProjectClosure, error) {
	if !ValidProjectClosureInput(input) || strings.TrimSpace(actor) == "" {
		return ProjectClosure{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ProjectClosure{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return ProjectClosure{}, err
	}
	if err = requireActive(status); err != nil {
		return ProjectClosure{}, err
	}
	if err = ensureProjectCloseReady(ctx, tx, tenantID, input.OrganisationID, input.ProjectID); err != nil {
		return ProjectClosure{}, err
	}
	var version int
	err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_number),0)+1 FROM audit_project_closures
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3`,
		tenantID, input.OrganisationID, input.ProjectID).Scan(&version)
	if err != nil {
		return ProjectClosure{}, err
	}
	item, err := scanProjectClosure(tx.QueryRow(ctx, `INSERT INTO audit_project_closures
		(id,tenant_id,organisation_id,project_id,version_number,request_rationale,requested_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+projectClosureColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID, version,
		strings.TrimSpace(input.Rationale), actor))
	if err != nil {
		return ProjectClosure{}, auditDBError(err)
	}
	_, err = tx.Exec(ctx, `UPDATE audit_projects SET status='close_pending_review'
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return ProjectClosure{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"project_closure_requested", "project_closure", item.ID,
		map[string]interface{}{"version": item.Version, "rationale": item.RequestRationale}); err != nil {
		return ProjectClosure{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) ListProjectClosures(ctx context.Context, tenantID, organisationID, projectID string) ([]ProjectClosure, error) {
	if !ValidID(organisationID) || !ValidID(projectID) {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_projects
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3)`,
		tenantID, organisationID, projectID).Scan(&exists)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := tx.Query(ctx, `SELECT `+projectClosureColumns+` FROM audit_project_closures
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3
		ORDER BY version_number DESC`, tenantID, organisationID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ProjectClosure, 0)
	for rows.Next() {
		item, scanErr := scanProjectClosure(rows)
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

func (s *PostgresStore) ReviewProjectClosure(ctx context.Context, tenantID, actor string,
	input ProjectClosureReview) (ProjectClosure, error) {
	if !ValidProjectClosureReview(input) || strings.TrimSpace(actor) == "" {
		return ProjectClosure{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ProjectClosure{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return ProjectClosure{}, err
	}
	if status != "close_pending_review" {
		return ProjectClosure{}, ErrConflict
	}
	var requestedBy, projectCreator string
	err = tx.QueryRow(ctx, `SELECT c.requested_by,p.created_by
		FROM audit_project_closures c JOIN audit_projects p
		  ON p.tenant_id=c.tenant_id AND p.organisation_id=c.organisation_id AND p.id=c.project_id
		WHERE c.tenant_id=$1 AND c.organisation_id=$2 AND c.project_id=$3 AND c.id=$4
		  AND c.status='pending_review' FOR UPDATE OF c`,
		tenantID, input.OrganisationID, input.ProjectID, input.ClosureID).Scan(&requestedBy, &projectCreator)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProjectClosure{}, ErrNotFound
	}
	if err != nil {
		return ProjectClosure{}, err
	}
	if requestedBy == actor || projectCreator == actor {
		return ProjectClosure{}, ErrConflict
	}
	if input.Decision == "approve" {
		if err = ensureProjectCloseReady(ctx, tx, tenantID, input.OrganisationID, input.ProjectID); err != nil {
			return ProjectClosure{}, err
		}
	}
	nextStatus := "approved"
	projectStatus := "closed"
	if input.Decision == "reject" {
		nextStatus = "rejected"
		projectStatus = "active"
	}
	item, err := scanProjectClosure(tx.QueryRow(ctx, `UPDATE audit_project_closures
		SET status=$5,review_rationale=$6,reviewed_by=$7,reviewed_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3 AND id=$4
		RETURNING `+projectClosureColumns, tenantID, input.OrganisationID, input.ProjectID,
		input.ClosureID, nextStatus, strings.TrimSpace(input.Rationale), actor))
	if err != nil {
		return ProjectClosure{}, auditDBError(err)
	}
	_, err = tx.Exec(ctx, `UPDATE audit_projects SET status=$4
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.ProjectID, projectStatus)
	if err != nil {
		return ProjectClosure{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"project_closure_"+nextStatus, "project_closure", item.ID,
		map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return ProjectClosure{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

const scopeColumns = `id::text,organisation_id,project_id::text,scope_type,reference,title,
	description,created_by,created_at`

func scanScope(row interface{ Scan(...any) error }) (Scope, error) {
	var item Scope
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.ScopeType,
		&item.Reference, &item.Title, &item.Description, &item.CreatedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) AddScope(ctx context.Context, tenantID, actor string, input ScopeInput) (Scope, error) {
	if !ValidScopeInput(input) || strings.TrimSpace(actor) == "" {
		return Scope{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Scope{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return Scope{}, err
	}
	if status != "pending_review" {
		return Scope{}, ErrConflict
	}
	item, err := scanScope(tx.QueryRow(ctx, `INSERT INTO audit_scopes
		(id,tenant_id,organisation_id,project_id,scope_type,reference,title,description,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+scopeColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID, input.ScopeType,
		strings.TrimSpace(input.Reference), strings.TrimSpace(input.Title),
		strings.TrimSpace(input.Description), actor))
	if err != nil {
		return Scope{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"scope_added", "scope", item.ID, map[string]interface{}{"scope_type": item.ScopeType, "title": item.Title}); err != nil {
		return Scope{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) ListScopes(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) ([]Scope, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+scopeColumns+` FROM audit_scopes s
		JOIN audit_projects p ON p.tenant_id=s.tenant_id AND p.organisation_id=s.organisation_id
		 AND p.id=s.project_id
		WHERE s.tenant_id=$1 AND s.organisation_id=$2 AND s.project_id=$3
		  AND (NOT $5 OR p.status IN ('active','closed'))
		  AND (NOT $5 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=s.tenant_id AND a.organisation_id=s.organisation_id
			  AND a.project_id=s.project_id AND a.scope_id=s.id AND a.auditor_subject=$4
			  AND a.status='active'))
		ORDER BY s.created_at,s.id`, tenantID, organisationID, projectID, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Scope, 0)
	for rows.Next() {
		item, scanErr := scanScope(rows)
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

const assignmentColumns = `id::text,organisation_id,project_id::text,scope_id::text,
	auditor_subject,assigned_by,status,COALESCE(revoked_by,''),revoked_at,created_at`

func scanAssignment(row interface{ Scan(...any) error }) (Assignment, error) {
	var item Assignment
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.ScopeID,
		&item.AuditorSubject, &item.AssignedBy, &item.Status, &item.RevokedBy,
		&item.RevokedAt, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) AssignAuditor(ctx context.Context, tenantID, actor string, input AssignmentInput) (Assignment, error) {
	if !ValidAssignmentInput(input) || strings.TrimSpace(actor) == "" || input.AuditorSubject == actor {
		return Assignment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return Assignment{}, err
	}
	if status != "pending_review" && status != "active" {
		return Assignment{}, ErrConflict
	}
	item, err := scanAssignment(tx.QueryRow(ctx, `INSERT INTO audit_assignments
		(id,tenant_id,organisation_id,project_id,scope_id,auditor_subject,assigned_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+assignmentColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID,
		input.ScopeID, strings.TrimSpace(input.AuditorSubject), actor))
	if err != nil {
		return Assignment{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"auditor_assigned", "assignment", item.ID,
		map[string]interface{}{"scope_id": item.ScopeID, "auditor_subject": item.AuditorSubject}); err != nil {
		return Assignment{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) ListAssignments(ctx context.Context, tenantID, organisationID, projectID string) ([]Assignment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+assignmentColumns+` FROM audit_assignments
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3
		ORDER BY created_at,scope_id,auditor_subject`, tenantID, organisationID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Assignment, 0)
	for rows.Next() {
		item, scanErr := scanAssignment(rows)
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

func (s *PostgresStore) RevokeAuditor(ctx context.Context, tenantID, actor string,
	input AssignmentRevocation) (Assignment, error) {
	if !ValidAssignmentRevocation(input) || strings.TrimSpace(actor) == "" {
		return Assignment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assignment{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return Assignment{}, err
	}
	if status == "close_pending_review" {
		return Assignment{}, ErrConflict
	}
	var auditor string
	err = tx.QueryRow(ctx, `SELECT auditor_subject FROM audit_assignments
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3 AND id=$4
		  AND status='active' FOR UPDATE`,
		tenantID, input.OrganisationID, input.ProjectID, input.AssignmentID).Scan(&auditor)
	if errors.Is(err, pgx.ErrNoRows) {
		return Assignment{}, ErrNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	item, err := scanAssignment(tx.QueryRow(ctx, `UPDATE audit_assignments
		SET status='revoked',revoked_by=$5,revoke_rationale=$6,revoked_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3 AND id=$4
		RETURNING `+assignmentColumns, tenantID, input.OrganisationID,
		input.ProjectID, input.AssignmentID, actor, strings.TrimSpace(input.Rationale)))
	if err != nil {
		return Assignment{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"auditor_assignment_revoked", "assignment", item.ID,
		map[string]interface{}{"scope_id": item.ScopeID, "auditor_subject": auditor,
			"rationale": input.Rationale}); err != nil {
		return Assignment{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

const testColumns = `id::text,organisation_id,project_id::text,scope_id::text,control_reference,
	procedure,outcome,notes,tested_by,tested_at,COALESCE(supersedes_id::text,'')`

func scanControlTest(row interface{ Scan(...any) error }) (ControlTest, error) {
	var item ControlTest
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ProjectID, &item.ScopeID,
		&item.ControlRef, &item.Procedure, &item.Outcome, &item.Notes, &item.TestedBy,
		&item.TestedAt, &item.SupersedesID)
	return item, err
}

func (s *PostgresStore) CreateControlTest(ctx context.Context, tenantID, actor string, input ControlTestInput) (ControlTest, error) {
	if !ValidControlTestInput(input) || strings.TrimSpace(actor) == "" {
		return ControlTest{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ControlTest{}, err
	}
	defer tx.Rollback(ctx)
	status, err := lockProject(ctx, tx, tenantID, input.OrganisationID, input.ProjectID)
	if err != nil {
		return ControlTest{}, err
	}
	if err = requireActive(status); err != nil {
		return ControlTest{}, err
	}
	if input.SupersedesID != "" {
		var supersededScope, supersededControl string
		err = tx.QueryRow(ctx, `SELECT scope_id::text,control_reference FROM audit_control_tests
			WHERE tenant_id=$1 AND organisation_id=$2 AND project_id=$3 AND id=$4`,
			tenantID, input.OrganisationID, input.ProjectID, input.SupersedesID).
			Scan(&supersededScope, &supersededControl)
		if errors.Is(err, pgx.ErrNoRows) {
			return ControlTest{}, ErrNotFound
		}
		if err != nil {
			return ControlTest{}, err
		}
		if supersededScope != input.ScopeID || supersededControl != input.ControlRef {
			return ControlTest{}, ErrConflict
		}
	}
	item, err := scanControlTest(tx.QueryRow(ctx, `INSERT INTO audit_control_tests
		(id,tenant_id,organisation_id,project_id,scope_id,control_reference,procedure,outcome,notes,tested_by,supersedes_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid) RETURNING `+testColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ProjectID, input.ScopeID,
		strings.TrimSpace(input.ControlRef), strings.TrimSpace(input.Procedure), input.Outcome,
		strings.TrimSpace(input.Notes), actor, input.SupersedesID))
	if err != nil {
		return ControlTest{}, auditDBError(err)
	}
	if err = recordEvent(ctx, tx, tenantID, item.OrganisationID, item.ProjectID, actor,
		"control_test_recorded", "control_test", item.ID,
		map[string]interface{}{"scope_id": item.ScopeID, "control_reference": item.ControlRef, "outcome": item.Outcome}); err != nil {
		return ControlTest{}, err
	}
	return item, auditDBError(tx.Commit(ctx))
}

func (s *PostgresStore) ListControlTests(ctx context.Context, tenantID, organisationID, projectID, actor string, restricted bool) ([]ControlTest, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+testColumns+` FROM audit_control_tests t
		JOIN audit_projects p ON p.tenant_id=t.tenant_id AND p.organisation_id=t.organisation_id
		 AND p.id=t.project_id
		WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND t.project_id=$3
		  AND (NOT $5 OR p.status IN ('active','closed'))
		  AND (NOT $5 OR EXISTS (SELECT 1 FROM audit_assignments a
			WHERE a.tenant_id=t.tenant_id AND a.organisation_id=t.organisation_id
			  AND a.project_id=t.project_id AND a.scope_id=t.scope_id AND a.auditor_subject=$4
			  AND a.status='active'))
		ORDER BY t.tested_at DESC,t.id`, tenantID, organisationID, projectID, actor, restricted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ControlTest, 0)
	for rows.Next() {
		item, scanErr := scanControlTest(rows)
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
