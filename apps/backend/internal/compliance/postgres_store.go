package compliance

import (
	"context"
	"encoding/json"
	"errors"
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
	return s.beginWithIsolation(ctx, tenantID, pgx.ReadCommitted)
}

func (s *PostgresStore) beginWithIsolation(ctx context.Context, tenantID string, isolation pgx.TxIsoLevel) (pgx.Tx, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: isolation})
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func appendAudit(ctx context.Context, tx pgx.Tx, tenantID, organisationID, eventType, actor string,
	targetID string, details map[string]interface{}) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO compliance_audit_events
		(id,tenant_id,organisation_id,event_type,actor_subject,target_id,details)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7::jsonb)`,
		uuid.NewString(), tenantID, organisationID, eventType, actor, targetID, raw)
	return err
}

func translateError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23503" || pgErr.Code == "23514") {
		return ErrConflict
	}
	return err
}

func (s *PostgresStore) ListObligations(ctx context.Context, tenantID, organisationID, framework string) ([]Obligation, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,framework_code,jurisdiction_code,
		COALESCE(regulatory_obligation_id::text,''),obligation_code,title,requirement,source_citation,
		source_url,effective_from,effective_to,status,created_by,COALESCE(reviewed_by,''),
		COALESCE(review_rationale,''),created_at
		FROM compliance_obligations
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR framework_code=$3)
		ORDER BY framework_code,obligation_code`, tenantID, organisationID, framework)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Obligation, 0)
	for rows.Next() {
		var item Obligation
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.FrameworkCode,
			&item.JurisdictionCode, &item.RegulatoryObligationID, &item.Code, &item.Title,
			&item.Requirement, &item.SourceCitation, &item.SourceURL, &item.EffectiveFrom,
			&item.EffectiveTo, &item.Status, &item.CreatedBy, &item.ReviewedBy,
			&item.ReviewRationale, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateObligation(ctx context.Context, tenantID, actor string, input ObligationInput) (Obligation, error) {
	if ValidateObligation(input) != nil || actor == "" {
		return Obligation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Obligation{}, err
	}
	defer tx.Rollback(ctx)
	if input.RegulatoryObligationID != "" {
		var approved bool
		err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM regulatory_obligations
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
			  AND review_status='approved' AND status='active'
		)`, tenantID, input.OrganisationID, input.RegulatoryObligationID).Scan(&approved)
		if err != nil {
			return Obligation{}, err
		}
		if !approved {
			return Obligation{}, ErrConflict
		}
	}
	item := Obligation{ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		FrameworkCode: input.FrameworkCode, JurisdictionCode: input.JurisdictionCode,
		RegulatoryObligationID: input.RegulatoryObligationID, Code: input.Code,
		Title: input.Title, Requirement: input.Requirement, SourceCitation: input.SourceCitation,
		SourceURL: input.SourceURL, EffectiveFrom: input.EffectiveFrom, EffectiveTo: input.EffectiveTo,
		Status: "pending_review", CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO compliance_obligations
		(id,tenant_id,organisation_id,framework_code,jurisdiction_code,regulatory_obligation_id,
		 obligation_code,title,requirement,source_citation,source_url,effective_from,effective_to,created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING created_at`,
		item.ID, tenantID, item.OrganisationID, item.FrameworkCode, item.JurisdictionCode,
		item.RegulatoryObligationID, item.Code, item.Title, item.Requirement, item.SourceCitation,
		item.SourceURL, item.EffectiveFrom, item.EffectiveTo, actor).Scan(&item.CreatedAt)
	if err != nil {
		return Obligation{}, translateError(err)
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "obligation_created", actor,
		item.ID, map[string]interface{}{"framework_code": item.FrameworkCode, "code": item.Code}); err != nil {
		return Obligation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Obligation{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) ReviewObligation(ctx context.Context, tenantID, reviewer string, input ObligationReview) (Obligation, error) {
	if validateReview(input.ID, input.Decision, input.Rationale) != nil || reviewer == "" {
		return Obligation{}, ErrInvalidInput
	}
	status := "rejected"
	if input.Decision == "approve" {
		status = "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Obligation{}, err
	}
	defer tx.Rollback(ctx)
	var item Obligation
	err = tx.QueryRow(ctx, `UPDATE compliance_obligations SET status=$4,reviewed_by=$3,
		review_rationale=$5,reviewed_at=NOW()
		WHERE tenant_id=$1 AND id=$2 AND status='pending_review' AND created_by<>$3
		RETURNING id::text,organisation_id,framework_code,jurisdiction_code,
			COALESCE(regulatory_obligation_id::text,''),obligation_code,title,requirement,
			source_citation,source_url,effective_from,effective_to,status,created_by,reviewed_by,
			review_rationale,created_at`,
		tenantID, input.ID, reviewer, status, input.Rationale).Scan(
		&item.ID, &item.OrganisationID, &item.FrameworkCode, &item.JurisdictionCode,
		&item.RegulatoryObligationID, &item.Code, &item.Title, &item.Requirement,
		&item.SourceCitation, &item.SourceURL, &item.EffectiveFrom, &item.EffectiveTo,
		&item.Status, &item.CreatedBy, &item.ReviewedBy, &item.ReviewRationale, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Obligation{}, ErrConflict
	}
	if err != nil {
		return Obligation{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "obligation_"+status,
		reviewer, item.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Obligation{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListControls(ctx context.Context, tenantID, organisationID string) ([]Control, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,control_code,title,description,
		control_type,owner_subject,implementation_status,required_evidence,due_at,created_by,updated_at
		FROM compliance_controls WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY control_code`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Control, 0)
	for rows.Next() {
		var item Control
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.Code, &item.Title,
			&item.Description, &item.ControlType, &item.OwnerSubject, &item.ImplementationStatus,
			&item.RequiredEvidence, &item.DueAt, &item.CreatedBy, &item.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateControl(ctx context.Context, tenantID, actor string, input ControlInput) (Control, error) {
	if ValidateControl(input) != nil || actor == "" {
		return Control{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Control{}, err
	}
	defer tx.Rollback(ctx)
	item := Control{ID: uuid.NewString(), OrganisationID: input.OrganisationID, Code: input.Code,
		Title: input.Title, Description: input.Description, ControlType: input.ControlType,
		OwnerSubject: input.OwnerSubject, ImplementationStatus: input.ImplementationStatus,
		RequiredEvidence: input.RequiredEvidence, DueAt: input.DueAt, CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO compliance_controls
		(id,tenant_id,organisation_id,control_code,title,description,control_type,owner_subject,
		 implementation_status,required_evidence,due_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING updated_at`, item.ID, tenantID, item.OrganisationID, item.Code, item.Title,
		item.Description, item.ControlType, item.OwnerSubject, item.ImplementationStatus,
		item.RequiredEvidence, item.DueAt, actor).Scan(&item.UpdatedAt)
	if err != nil {
		return Control{}, translateError(err)
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "control_created", actor,
		item.ID, map[string]interface{}{"control_code": item.Code, "control_type": item.ControlType}); err != nil {
		return Control{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Control{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) UpdateControlStatus(ctx context.Context, tenantID, actor string, input ControlStatusInput) (Control, error) {
	if ValidateControlStatus(input) != nil || actor == "" {
		return Control{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Control{}, err
	}
	defer tx.Rollback(ctx)
	var current string
	err = tx.QueryRow(ctx, `SELECT implementation_status FROM compliance_controls
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ControlID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return Control{}, ErrNotFound
	}
	if err != nil {
		return Control{}, err
	}
	if !validControlTransition(current, input.ImplementationStatus) {
		return Control{}, ErrConflict
	}
	var item Control
	err = tx.QueryRow(ctx, `UPDATE compliance_controls SET implementation_status=$4,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id::text,organisation_id,control_code,title,description,control_type,owner_subject,
			implementation_status,required_evidence,due_at,created_by,updated_at`,
		tenantID, input.OrganisationID, input.ControlID, input.ImplementationStatus).Scan(
		&item.ID, &item.OrganisationID, &item.Code, &item.Title, &item.Description,
		&item.ControlType, &item.OwnerSubject, &item.ImplementationStatus, &item.RequiredEvidence,
		&item.DueAt, &item.CreatedBy, &item.UpdatedAt)
	if err != nil {
		return Control{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "control_status_changed", actor,
		item.ID, map[string]interface{}{"from": current, "to": item.ImplementationStatus, "rationale": input.Rationale}); err != nil {
		return Control{}, err
	}
	return item, tx.Commit(ctx)
}

func validControlTransition(current, next string) bool {
	if current == next {
		return false
	}
	switch current {
	case "not_implemented":
		return oneOf(next, "planned", "implemented", "ineffective")
	case "planned":
		return oneOf(next, "not_implemented", "implemented", "ineffective", "not_applicable")
	case "implemented":
		return oneOf(next, "planned", "ineffective", "not_applicable")
	case "ineffective":
		return oneOf(next, "planned", "implemented", "not_applicable")
	case "not_applicable":
		return oneOf(next, "planned", "not_implemented")
	default:
		return false
	}
}

func (s *PostgresStore) UpdateControlOwner(ctx context.Context, tenantID, actor string, input ControlOwnerInput) (Control, error) {
	if ValidateControlOwner(input) != nil || actor == "" {
		return Control{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Control{}, err
	}
	defer tx.Rollback(ctx)
	var oldOwner string
	err = tx.QueryRow(ctx, `SELECT owner_subject FROM compliance_controls
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ControlID).Scan(&oldOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return Control{}, ErrNotFound
	}
	if err != nil {
		return Control{}, err
	}
	if oldOwner == input.OwnerSubject {
		return Control{}, ErrConflict
	}
	var item Control
	err = tx.QueryRow(ctx, `UPDATE compliance_controls SET owner_subject=$4,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id::text,organisation_id,control_code,title,description,control_type,owner_subject,
			implementation_status,required_evidence,due_at,created_by,updated_at`,
		tenantID, input.OrganisationID, input.ControlID, input.OwnerSubject).Scan(
		&item.ID, &item.OrganisationID, &item.Code, &item.Title, &item.Description,
		&item.ControlType, &item.OwnerSubject, &item.ImplementationStatus, &item.RequiredEvidence,
		&item.DueAt, &item.CreatedBy, &item.UpdatedAt)
	if err != nil {
		return Control{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "control_owner_changed", actor,
		item.ID, map[string]interface{}{"from": oldOwner, "to": item.OwnerSubject,
			"rationale": input.Rationale}); err != nil {
		return Control{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListMappings(ctx context.Context, tenantID, organisationID string) ([]Mapping, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,obligation_id::text,control_id::text,
		rationale,status,created_by,COALESCE(reviewed_by,''),COALESCE(review_rationale,''),created_at
		FROM compliance_control_mappings WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Mapping, 0)
	for rows.Next() {
		var item Mapping
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.ObligationID, &item.ControlID,
			&item.Rationale, &item.Status, &item.CreatedBy, &item.ReviewedBy,
			&item.ReviewRationale, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateMapping(ctx context.Context, tenantID, actor string, input MappingInput) (Mapping, error) {
	if ValidateMapping(input) != nil || actor == "" {
		return Mapping{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Mapping{}, err
	}
	defer tx.Rollback(ctx)
	var eligible bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM compliance_obligations o JOIN compliance_controls c
		  ON c.tenant_id=o.tenant_id AND c.organisation_id=o.organisation_id
		WHERE o.tenant_id=$1 AND o.organisation_id=$2 AND o.id=$3 AND c.id=$4
		  AND o.status='approved' AND o.effective_from<=NOW()
		  AND (o.effective_to IS NULL OR o.effective_to>NOW())
	)`, tenantID, input.OrganisationID, input.ObligationID, input.ControlID).Scan(&eligible)
	if err != nil {
		return Mapping{}, err
	}
	if !eligible {
		return Mapping{}, ErrConflict
	}
	item := Mapping{ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		ObligationID: input.ObligationID, ControlID: input.ControlID, Rationale: input.Rationale,
		Status: "pending_review", CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO compliance_control_mappings
		(id,tenant_id,organisation_id,obligation_id,control_id,rationale,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`,
		item.ID, tenantID, item.OrganisationID, item.ObligationID, item.ControlID,
		item.Rationale, actor).Scan(&item.CreatedAt)
	if err != nil {
		return Mapping{}, translateError(err)
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "control_mapping_created",
		actor, item.ID, map[string]interface{}{"obligation_id": item.ObligationID, "control_id": item.ControlID}); err != nil {
		return Mapping{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Mapping{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) ReviewMapping(ctx context.Context, tenantID, reviewer string, input MappingReview) (Mapping, error) {
	if ValidateMappingReview(input) != nil || reviewer == "" {
		return Mapping{}, ErrInvalidInput
	}
	status := "rejected"
	if input.Decision == "approve" {
		status = "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Mapping{}, err
	}
	defer tx.Rollback(ctx)
	var item Mapping
	err = tx.QueryRow(ctx, `UPDATE compliance_control_mappings SET status=$3,reviewed_by=$4,
		review_rationale=$5,reviewed_at=NOW()
		WHERE tenant_id=$1 AND id=$2 AND status='pending_review' AND created_by<>$4
		RETURNING id::text,organisation_id,obligation_id::text,control_id::text,rationale,status,
			created_by,reviewed_by,review_rationale,created_at`,
		tenantID, input.ID, status, reviewer, input.Rationale).Scan(
		&item.ID, &item.OrganisationID, &item.ObligationID, &item.ControlID, &item.Rationale,
		&item.Status, &item.CreatedBy, &item.ReviewedBy, &item.ReviewRationale, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Mapping{}, ErrConflict
	}
	if err != nil {
		return Mapping{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "control_mapping_"+status,
		reviewer, item.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Mapping{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, controlID string) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,control_id::text,requirement_code,
		source_reference,content_hash,valid_until,status,created_by,COALESCE(reviewed_by,''),
		COALESCE(review_rationale,''),created_at
		FROM compliance_evidence WHERE tenant_id=$1 AND organisation_id=$2
		  AND (NULLIF($3,'')::uuid IS NULL OR control_id=NULLIF($3,'')::uuid)
		ORDER BY created_at DESC,id`, tenantID, organisationID, controlID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.ControlID, &item.RequirementCode,
			&item.SourceReference, &item.ContentHash, &item.ValidUntil, &item.Status, &item.CreatedBy,
			&item.ReviewedBy, &item.ReviewRationale, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateEvidence(ctx context.Context, tenantID, actor string, input EvidenceInput) (Evidence, error) {
	if ValidateEvidence(input) != nil || actor == "" {
		return Evidence{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var required bool
	err = tx.QueryRow(ctx, `SELECT $4=ANY(required_evidence) FROM compliance_controls
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.ControlID, input.RequirementCode).Scan(&required)
	if errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, ErrNotFound
	}
	if err != nil {
		return Evidence{}, err
	}
	if !required {
		return Evidence{}, ErrConflict
	}
	item := Evidence{ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		ControlID: input.ControlID, RequirementCode: input.RequirementCode,
		SourceReference: input.SourceReference, ContentHash: input.ContentHash,
		ValidUntil: input.ValidUntil, Status: "pending_review", CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO compliance_evidence
		(id,tenant_id,organisation_id,control_id,requirement_code,source_reference,content_hash,valid_until,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING created_at`,
		item.ID, tenantID, item.OrganisationID, item.ControlID, item.RequirementCode,
		item.SourceReference, item.ContentHash, item.ValidUntil, actor).Scan(&item.CreatedAt)
	if err != nil {
		return Evidence{}, translateError(err)
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "evidence_submitted",
		actor, item.ID, map[string]interface{}{"control_id": item.ControlID,
			"requirement_code": item.RequirementCode, "content_hash": item.ContentHash}); err != nil {
		return Evidence{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Evidence{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) ReviewEvidence(ctx context.Context, tenantID, reviewer string, input EvidenceReview) (Evidence, error) {
	if ValidateEvidenceReview(input) != nil || reviewer == "" {
		return Evidence{}, ErrInvalidInput
	}
	status := "rejected"
	if input.Decision == "approve" {
		status = "verified"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var item Evidence
	err = tx.QueryRow(ctx, `UPDATE compliance_evidence SET status=$3,reviewed_by=$4,
		review_rationale=$5,reviewed_at=NOW()
		WHERE tenant_id=$1 AND id=$2 AND status='pending_review' AND created_by<>$4
		  AND ($3<>'verified' OR valid_until IS NULL OR valid_until>NOW())
		RETURNING id::text,organisation_id,control_id::text,requirement_code,source_reference,
			content_hash,valid_until,status,created_by,reviewed_by,review_rationale,created_at`,
		tenantID, input.ID, status, reviewer, input.Rationale).Scan(
		&item.ID, &item.OrganisationID, &item.ControlID, &item.RequirementCode, &item.SourceReference,
		&item.ContentHash, &item.ValidUntil, &item.Status, &item.CreatedBy, &item.ReviewedBy,
		&item.ReviewRationale, &item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, ErrConflict
	}
	if err != nil {
		return Evidence{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "evidence_"+item.Status,
		reviewer, item.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Evidence{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) Assess(ctx context.Context, tenantID, actor string, input AssessmentInput) (Assessment, error) {
	if ValidateAssessment(input) != nil || actor == "" {
		return Assessment{}, ErrInvalidInput
	}
	tx, err := s.beginWithIsolation(ctx, tenantID, pgx.RepeatableRead)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	now := time.Now().UTC()
	result := Assessment{ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		FrameworkCode: input.FrameworkCode, AssessedAt: now, AssessedBy: actor,
		Results: make([]ObligationResult, 0)}
	rows, err := tx.Query(ctx, `SELECT id::text,obligation_code,title FROM compliance_obligations
		WHERE tenant_id=$1 AND organisation_id=$2 AND framework_code=$3 AND status='approved'
		  AND effective_from<=$4 AND (effective_to IS NULL OR effective_to>$4)
		ORDER BY obligation_code LIMIT 501`, tenantID, input.OrganisationID, input.FrameworkCode, now)
	if err != nil {
		return Assessment{}, err
	}
	type obligationRow struct{ id, code, title string }
	obligations := make([]obligationRow, 0)
	for rows.Next() {
		var row obligationRow
		if err = rows.Scan(&row.id, &row.code, &row.title); err != nil {
			rows.Close()
			return Assessment{}, err
		}
		obligations = append(obligations, row)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return Assessment{}, err
	}
	rows.Close()
	if len(obligations) > 500 {
		return Assessment{}, ErrConflict
	}
	totalControls := 0
	for _, obligation := range obligations {
		item := ObligationResult{ObligationID: obligation.id, Code: obligation.code,
			Title:    obligation.title,
			Controls: make([]ControlEvidenceResult, 0)}
		controlRows, queryErr := tx.Query(ctx, `SELECT c.id::text,c.control_code,c.implementation_status,c.required_evidence
			FROM compliance_control_mappings m
			JOIN compliance_controls c ON c.tenant_id=m.tenant_id
			  AND c.organisation_id=m.organisation_id AND c.id=m.control_id
			WHERE m.tenant_id=$1 AND m.organisation_id=$2 AND m.obligation_id=$3 AND m.status='approved'
			ORDER BY c.control_code`, tenantID, input.OrganisationID, obligation.id)
		if queryErr != nil {
			return Assessment{}, queryErr
		}
		controls := make([]ControlEvidenceResult, 0)
		for controlRows.Next() {
			var control ControlEvidenceResult
			if queryErr = controlRows.Scan(&control.ControlID, &control.ControlCode,
				&control.ImplementationStatus, &control.EvidenceRequirements); queryErr != nil {
				controlRows.Close()
				return Assessment{}, queryErr
			}
			controls = append(controls, control)
		}
		if queryErr = controlRows.Err(); queryErr != nil {
			controlRows.Close()
			return Assessment{}, queryErr
		}
		controlRows.Close()
		totalControls += len(controls)
		if totalControls > 5000 {
			return Assessment{}, ErrConflict
		}
		controlIDs := make([]string, len(controls))
		for i := range controls {
			controlIDs[i] = controls[i].ControlID
		}
		evidenceByControl := make(map[string]map[string]string, len(controls))
		if len(controlIDs) > 0 {
			evidenceRows, evidenceErr := tx.Query(ctx, `SELECT id::text,control_id::text,requirement_code
				FROM compliance_evidence
				WHERE tenant_id=$1 AND organisation_id=$2 AND control_id::text=ANY($3::text[])
				  AND status='verified' AND (valid_until IS NULL OR valid_until>$4)
				ORDER BY reviewed_at DESC,id DESC`, tenantID, input.OrganisationID, controlIDs, now)
			if evidenceErr != nil {
				return Assessment{}, evidenceErr
			}
			for evidenceRows.Next() {
				var evidenceID, controlID, requirement string
				if evidenceErr = evidenceRows.Scan(&evidenceID, &controlID, &requirement); evidenceErr != nil {
					evidenceRows.Close()
					return Assessment{}, evidenceErr
				}
				if evidenceByControl[controlID] == nil {
					evidenceByControl[controlID] = make(map[string]string)
				}
				if _, exists := evidenceByControl[controlID][requirement]; !exists {
					evidenceByControl[controlID][requirement] = evidenceID
				}
			}
			if evidenceErr = evidenceRows.Err(); evidenceErr != nil {
				evidenceRows.Close()
				return Assessment{}, evidenceErr
			}
			evidenceRows.Close()
		}
		for controlIndex := range controls {
			control := &controls[controlIndex]
			control.VerifiedEvidence = make([]VerifiedEvidenceReference, 0, len(control.EvidenceRequirements))
			control.MissingEvidence = make([]string, 0)
			for _, requirement := range control.EvidenceRequirements {
				if evidenceID, exists := evidenceByControl[control.ControlID][requirement]; exists {
					control.VerifiedEvidence = append(control.VerifiedEvidence, VerifiedEvidenceReference{
						RequirementCode: requirement, EvidenceID: evidenceID,
					})
				} else {
					control.MissingEvidence = append(control.MissingEvidence, requirement)
				}
			}
			item.Controls = append(item.Controls, *control)
		}
		item = classifyObligation(item)
		switch item.Status {
		case "not_assessed":
			result.NotAssessed++
		case "gap":
			result.Gaps++
		case "insufficient_evidence":
			result.InsufficientEvidence++
		case "supported":
			result.Supported++
		}
		result.Results = append(result.Results, item)
	}
	raw, err := json.Marshal(result.Results)
	if err != nil {
		return Assessment{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO compliance_assessments
		(id,tenant_id,organisation_id,framework_code,assessed_by,assessed_at,supported_count,
		 gap_count,insufficient_evidence_count,not_assessed_count,results)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb)`,
		result.ID, tenantID, result.OrganisationID, result.FrameworkCode, actor, result.AssessedAt,
		result.Supported, result.Gaps, result.InsufficientEvidence, result.NotAssessed, raw)
	if err != nil {
		return Assessment{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, input.OrganisationID, "compliance_assessment_completed",
		actor, result.ID, map[string]interface{}{
			"framework_code": result.FrameworkCode, "supported": result.Supported, "gaps": result.Gaps,
			"insufficient_evidence": result.InsufficientEvidence, "not_assessed": result.NotAssessed,
		}); err != nil {
		return Assessment{}, err
	}
	return result, tx.Commit(ctx)
}

func (s *PostgresStore) ListAssessments(ctx context.Context, tenantID, organisationID, framework string) ([]Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,framework_code,assessed_at,assessed_by,
		supported_count,gap_count,insufficient_evidence_count,not_assessed_count,results
		FROM compliance_assessments WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR framework_code=$3)
		ORDER BY assessed_at DESC,id DESC LIMIT 100`, tenantID, organisationID, framework)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Assessment, 0)
	for rows.Next() {
		var item Assessment
		var raw []byte
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.FrameworkCode, &item.AssessedAt,
			&item.AssessedBy, &item.Supported, &item.Gaps, &item.InsufficientEvidence,
			&item.NotAssessed, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &item.Results); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateRemediationPlan(ctx context.Context, tenantID, actor string, input RemediationPlanInput) (RemediationPlan, error) {
	if ValidateRemediationPlan(input) != nil || actor == "" {
		return RemediationPlan{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RemediationPlan{}, err
	}
	defer tx.Rollback(ctx)
	var eligible bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM compliance_obligations WHERE tenant_id=$1 AND organisation_id=$2
		  AND id=$3 AND status='approved'
	) AND (NULLIF($4,'')::uuid IS NULL OR EXISTS (
		SELECT 1 FROM compliance_control_mappings WHERE tenant_id=$1 AND organisation_id=$2
		  AND obligation_id=$3 AND control_id=NULLIF($4,'')::uuid AND status='approved'
	))`, tenantID, input.OrganisationID, input.ObligationID, input.ControlID).Scan(&eligible)
	if err != nil {
		return RemediationPlan{}, err
	}
	if !eligible {
		return RemediationPlan{}, ErrConflict
	}
	item := RemediationPlan{ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		ObligationID: input.ObligationID, ControlID: input.ControlID, Title: input.Title,
		Description: input.Description, AssignedTo: input.AssignedTo, DueAt: input.DueAt,
		Status: "open", CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO compliance_remediation_plans
		(id,tenant_id,organisation_id,obligation_id,control_id,title,description,assigned_to,due_at,created_by)
		VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10) RETURNING created_at`,
		item.ID, tenantID, item.OrganisationID, item.ObligationID, item.ControlID, item.Title,
		item.Description, item.AssignedTo, item.DueAt, actor).Scan(&item.CreatedAt)
	if err != nil {
		return RemediationPlan{}, translateError(err)
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "remediation_plan_created",
		actor, item.ID, map[string]interface{}{"obligation_id": item.ObligationID, "control_id": item.ControlID,
			"assigned_to": item.AssignedTo, "due_at": item.DueAt}); err != nil {
		return RemediationPlan{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return RemediationPlan{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListRemediationPlans(ctx context.Context, tenantID, organisationID string) ([]RemediationPlan, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,obligation_id::text,
		COALESCE(control_id::text,''),title,description,assigned_to,due_at,status,created_by,created_at
		FROM compliance_remediation_plans WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY due_at,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RemediationPlan, 0)
	for rows.Next() {
		var item RemediationPlan
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.ObligationID, &item.ControlID,
			&item.Title, &item.Description, &item.AssignedTo, &item.DueAt, &item.Status,
			&item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) CreateRemediationTask(ctx context.Context, tenantID, actor string, input RemediationTaskInput) (RemediationTask, error) {
	if ValidateRemediationTask(input) != nil || actor == "" {
		return RemediationTask{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RemediationTask{}, err
	}
	defer tx.Rollback(ctx)
	var planOpen bool
	err = tx.QueryRow(ctx, `SELECT status IN ('open','in_progress') FROM compliance_remediation_plans
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.PlanID).Scan(&planOpen)
	if errors.Is(err, pgx.ErrNoRows) {
		return RemediationTask{}, ErrNotFound
	}
	if err != nil {
		return RemediationTask{}, err
	}
	if !planOpen {
		return RemediationTask{}, ErrConflict
	}
	item := RemediationTask{ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		PlanID: input.PlanID, Title: input.Title, AssignedTo: input.AssignedTo,
		DueAt: input.DueAt, Status: "open"}
	err = tx.QueryRow(ctx, `INSERT INTO compliance_remediation_tasks
		(id,tenant_id,organisation_id,plan_id,title,assigned_to,due_at,updated_by,rationale)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'Task assigned')
		RETURNING updated_at`, item.ID, tenantID, item.OrganisationID, item.PlanID, item.Title,
		item.AssignedTo, item.DueAt, actor).Scan(&item.UpdatedAt)
	if err != nil {
		return RemediationTask{}, translateError(err)
	}
	_, err = tx.Exec(ctx, `UPDATE compliance_remediation_plans SET status='in_progress',updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND status='open'`,
		tenantID, item.OrganisationID, item.PlanID)
	if err != nil {
		return RemediationTask{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "remediation_task_created",
		actor, item.ID, map[string]interface{}{"plan_id": item.PlanID, "assigned_to": item.AssignedTo,
			"due_at": item.DueAt}); err != nil {
		return RemediationTask{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return RemediationTask{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) UpdateRemediationTask(ctx context.Context, tenantID, actor string, input RemediationTaskAction) (RemediationTask, error) {
	if ValidateRemediationTaskAction(input) != nil || actor == "" {
		return RemediationTask{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RemediationTask{}, err
	}
	defer tx.Rollback(ctx)
	var oldStatus, planID string
	err = tx.QueryRow(ctx, `SELECT status,plan_id::text FROM compliance_remediation_tasks
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.TaskID).Scan(&oldStatus, &planID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RemediationTask{}, ErrNotFound
	}
	if err != nil {
		return RemediationTask{}, err
	}
	if !validTaskTransition(oldStatus, input.Status) {
		return RemediationTask{}, ErrConflict
	}
	var lockedPlanID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM compliance_remediation_plans
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, planID).Scan(&lockedPlanID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RemediationTask{}, ErrNotFound
	}
	if err != nil {
		return RemediationTask{}, err
	}
	var item RemediationTask
	err = tx.QueryRow(ctx, `UPDATE compliance_remediation_tasks SET status=$4,updated_by=$5,
		rationale=$6,updated_at=NOW() WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id::text,organisation_id,plan_id::text,title,assigned_to,due_at,status,updated_at`,
		tenantID, input.OrganisationID, input.TaskID, input.Status, actor, input.Rationale).Scan(
		&item.ID, &item.OrganisationID, &item.PlanID, &item.Title, &item.AssignedTo, &item.DueAt,
		&item.Status, &item.UpdatedAt)
	if err != nil {
		return RemediationTask{}, err
	}
	_, err = tx.Exec(ctx, `UPDATE compliance_remediation_plans p
		SET status=CASE
			WHEN EXISTS (
				SELECT 1 FROM compliance_remediation_tasks t WHERE t.tenant_id=p.tenant_id
				  AND t.organisation_id=p.organisation_id AND t.plan_id=p.id
				  AND t.status='completed'
			) AND NOT EXISTS (
				SELECT 1 FROM compliance_remediation_tasks t WHERE t.tenant_id=p.tenant_id
				  AND t.organisation_id=p.organisation_id AND t.plan_id=p.id
				  AND t.status NOT IN ('completed','cancelled')
			) THEN 'completed'
			WHEN EXISTS (
				SELECT 1 FROM compliance_remediation_tasks t WHERE t.tenant_id=p.tenant_id
				  AND t.organisation_id=p.organisation_id AND t.plan_id=p.id
			) AND NOT EXISTS (
				SELECT 1 FROM compliance_remediation_tasks t WHERE t.tenant_id=p.tenant_id
				  AND t.organisation_id=p.organisation_id AND t.plan_id=p.id
				  AND t.status<>'cancelled'
			) THEN 'cancelled'
			WHEN EXISTS (
				SELECT 1 FROM compliance_remediation_tasks t WHERE t.tenant_id=p.tenant_id
				  AND t.organisation_id=p.organisation_id AND t.plan_id=p.id
				  AND t.status IN ('in_progress','blocked')
			) THEN 'in_progress'
			ELSE 'open' END,updated_at=NOW()
		WHERE p.tenant_id=$1 AND p.organisation_id=$2 AND p.id=$3 AND p.status<>'cancelled'`,
		tenantID, item.OrganisationID, planID)
	if err != nil {
		return RemediationTask{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, item.OrganisationID, "remediation_task_status_changed",
		actor, item.ID, map[string]interface{}{"from": oldStatus, "to": item.Status,
			"rationale": input.Rationale}); err != nil {
		return RemediationTask{}, err
	}
	return item, tx.Commit(ctx)
}

func validTaskTransition(current, next string) bool {
	switch current {
	case "open":
		return oneOf(next, "in_progress", "blocked", "cancelled")
	case "in_progress":
		return oneOf(next, "blocked", "completed", "cancelled")
	case "blocked":
		return oneOf(next, "in_progress", "cancelled")
	case "completed", "cancelled":
		return false
	default:
		return false
	}
}

func (s *PostgresStore) ListRemediationTasks(ctx context.Context, tenantID, organisationID, planID string) ([]RemediationTask, error) {
	if ValidateRemediationTaskQuery(organisationID, planID) != nil {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id,plan_id::text,title,assigned_to,
		due_at,status,updated_at FROM compliance_remediation_tasks
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND (NULLIF($3,'')::uuid IS NULL OR plan_id=NULLIF($3,'')::uuid)
		ORDER BY due_at,id LIMIT 500`, tenantID, organisationID, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RemediationTask, 0)
	for rows.Next() {
		var item RemediationTask
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.PlanID, &item.Title,
			&item.AssignedTo, &item.DueAt, &item.Status, &item.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) Report(ctx context.Context, tenantID, organisationID, framework string, now time.Time) (Report, error) {
	report := Report{OrganisationID: organisationID, FrameworkCode: framework,
		ObligationCounts: map[string]int{"approved": 0, "pending_review": 0, "rejected": 0},
		GeneratedAt:      now.UTC()}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT status,count(*) FROM compliance_obligations
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR framework_code=$3)
		GROUP BY status`, tenantID, organisationID, framework)
	if err != nil {
		return Report{}, err
	}
	for rows.Next() {
		var status string
		var count int
		if err = rows.Scan(&status, &count); err != nil {
			rows.Close()
			return Report{}, err
		}
		report.ObligationCounts[status] = count
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return Report{}, err
	}
	rows.Close()
	var assessmentID string
	var latest Assessment
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT id::text,framework_code,assessed_at,assessed_by,
		supported_count,gap_count,insufficient_evidence_count,not_assessed_count,results
		FROM compliance_assessments WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR framework_code=$3)
		ORDER BY assessed_at DESC,id DESC LIMIT 1`, tenantID, organisationID, framework).Scan(
		&assessmentID, &latest.FrameworkCode, &latest.AssessedAt, &latest.AssessedBy,
		&latest.Supported, &latest.Gaps, &latest.InsufficientEvidence, &latest.NotAssessed, &raw)
	if err == nil {
		latest.ID = assessmentID
		latest.OrganisationID = organisationID
		if err = json.Unmarshal(raw, &latest.Results); err != nil {
			return Report{}, err
		}
		report.FrameworkCode = latest.FrameworkCode
		report.LatestAssessment = &latest
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Report{}, err
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.status IN ('open','in_progress')),
		count(*) FILTER (WHERE p.status IN ('open','in_progress') AND p.due_at<$4)
		FROM compliance_remediation_plans p
		JOIN compliance_obligations o ON o.tenant_id=p.tenant_id AND o.organisation_id=p.organisation_id
		  AND o.id=p.obligation_id
		WHERE p.tenant_id=$1 AND p.organisation_id=$2 AND ($3='' OR o.framework_code=$3)`,
		tenantID, organisationID, framework, now).Scan(&report.OpenRemediations, &report.OverdueRemediations)
	if err != nil {
		return Report{}, err
	}
	return report, tx.Commit(ctx)
}

func (s *PostgresStore) ListAudit(ctx context.Context, tenantID, organisationID string, limit int) ([]map[string]interface{}, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,event_type,actor_subject,COALESCE(target_id::text,''),
		details,occurred_at FROM compliance_audit_events
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY occurred_at DESC,id DESC LIMIT $3`,
		tenantID, organisationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, eventType, actor, target string
		var detailsRaw []byte
		var occurredAt time.Time
		if err = rows.Scan(&id, &eventType, &actor, &target, &detailsRaw, &occurredAt); err != nil {
			return nil, err
		}
		var details map[string]interface{}
		if err = json.Unmarshal(detailsRaw, &details); err != nil {
			return nil, err
		}
		events = append(events, map[string]interface{}{
			"id": id, "event_type": eventType, "actor_subject": actor,
			"target_id": target, "details": details, "occurred_at": occurredAt,
		})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return events, tx.Commit(ctx)
}
