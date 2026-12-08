package vendors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func scanContract(row interface{ Scan(...any) error }) (Contract, error) {
	var item Contract
	err := row.Scan(&item.ID, &item.OrganisationID, &item.VendorID, &item.ContractType,
		&item.Title, &item.ContractReference, &item.DocumentReference, &item.ContentHash,
		&item.EffectiveAt, &item.ExpiresAt, &item.AutoRenewal, &item.Status,
		&item.CreatedBy, &item.ReviewedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Contract{}, err
	}
	return item, nil
}

const contractColumns = `id,organisation_id,vendor_id,contract_type,title,contract_reference,
	document_reference,content_hash,effective_at,expires_at,auto_renewal,status,created_by,
	COALESCE(reviewed_by,''),created_at,updated_at`

func (s *PostgresStore) CreateContract(ctx context.Context, tenantID, actor string, input ContractInput) (Contract, error) {
	if ValidateContract(input) != nil || strings.TrimSpace(actor) == "" {
		return Contract{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Contract{}, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3)`,
		tenantID, input.OrganisationID, input.VendorID).Scan(&exists); err != nil {
		return Contract{}, err
	}
	if !exists {
		return Contract{}, ErrNotFound
	}
	item, err := scanContract(tx.QueryRow(ctx, `INSERT INTO vendor_contracts
		(id,tenant_id,organisation_id,vendor_id,contract_type,title,contract_reference,
		 document_reference,content_hash,effective_at,expires_at,auto_renewal,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING `+contractColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.VendorID, input.ContractType,
		strings.TrimSpace(input.Title), strings.TrimSpace(input.ContractReference),
		strings.TrimSpace(input.DocumentReference), input.ContentHash, input.EffectiveAt,
		input.ExpiresAt, input.AutoRenewal, actor))
	if err != nil {
		return Contract{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, item.VendorID,
		"contract", item.ID, "contract_created", actor,
		map[string]interface{}{"contract_type": item.ContractType, "status": item.Status}); err != nil {
		return Contract{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Contract{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListContracts(ctx context.Context, tenantID, organisationID, vendorID string) ([]Contract, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+contractColumns+` FROM vendor_contracts
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR vendor_id=NULLIF($3,'')::uuid)
		ORDER BY COALESCE(expires_at,'infinity'::date),created_at DESC`,
		tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Contract, 0)
	for rows.Next() {
		item, scanErr := scanContract(rows)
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

func (s *PostgresStore) SubmitContract(ctx context.Context, tenantID, organisationID, actor, contractID string) (Contract, error) {
	if !validID(organisationID) || !validID(contractID) || strings.TrimSpace(actor) == "" {
		return Contract{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Contract{}, err
	}
	defer tx.Rollback(ctx)
	var vendorID, status string
	err = tx.QueryRow(ctx, `SELECT vendor_id,status FROM vendor_contracts
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, contractID).Scan(&vendorID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Contract{}, ErrNotFound
	}
	if err != nil {
		return Contract{}, err
	}
	if status != "draft" && status != "rejected" {
		return Contract{}, ErrConflict
	}
	item, err := scanContract(tx.QueryRow(ctx, `UPDATE vendor_contracts
		SET status='pending_review',reviewed_by=NULL,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+contractColumns, tenantID, organisationID, contractID))
	if err != nil {
		return Contract{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, organisationID, vendorID,
		"contract", contractID, "contract_submitted_for_review", actor, nil); err != nil {
		return Contract{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Contract{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ReviewContract(ctx context.Context, tenantID, actor string, input ContractActionInput) (Contract, error) {
	if !validID(input.OrganisationID) || !validID(input.ContractID) ||
		!oneOf(input.Decision, "approved", "rejected") || !bounded(input.Rationale, 1, 4000) ||
		strings.TrimSpace(actor) == "" {
		return Contract{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Contract{}, err
	}
	defer tx.Rollback(ctx)
	var vendorID, creator, status string
	err = tx.QueryRow(ctx, `SELECT vendor_id,created_by,status FROM vendor_contracts
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.ContractID).Scan(&vendorID, &creator, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Contract{}, ErrNotFound
	}
	if err != nil {
		return Contract{}, err
	}
	if status != "pending_review" || creator == actor {
		return Contract{}, ErrConflict
	}
	if err = insertReview(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"contract", input.ContractID, input.Decision, actor, input.Rationale); err != nil {
		return Contract{}, err
	}
	item, err := scanContract(tx.QueryRow(ctx, `UPDATE vendor_contracts
		SET status=$4,reviewed_by=$5,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+contractColumns, tenantID, input.OrganisationID, input.ContractID, input.Decision, actor))
	if err != nil {
		return Contract{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"contract", item.ID, "contract_"+input.Decision, actor,
		map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Contract{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Contract{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListExpiringContracts(ctx context.Context, tenantID, organisationID string, withinDays int) ([]Contract, error) {
	if !validID(organisationID) || withinDays < 1 || withinDays > 365 {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+contractColumns+` FROM vendor_contracts
		WHERE tenant_id=$1 AND organisation_id=$2 AND status='approved'
		  AND expires_at IS NOT NULL AND expires_at <= CURRENT_DATE + $3::integer
		ORDER BY expires_at, vendor_id`, tenantID, organisationID, withinDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Contract, 0)
	for rows.Next() {
		item, scanErr := scanContract(rows)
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

func scanAssessment(row interface{ Scan(...any) error }) (Assessment, error) {
	var item Assessment
	var profile, answers []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.VendorID, &item.QuestionnaireVersion,
		&profile, &answers,
		&item.InherentScore, &item.ControlMaturity, &item.ResidualScore, &item.RiskLevel,
		&item.Status, &item.ReassessmentIntervalDays, &item.NextReassessmentAt,
		&item.CreatedBy, &item.ReviewedBy, &item.CreatedAt)
	if err != nil {
		return Assessment{}, err
	}
	if err = json.Unmarshal(profile, &item.RiskProfile); err != nil {
		return Assessment{}, err
	}
	if err = json.Unmarshal(answers, &item.Answers); err != nil {
		return Assessment{}, err
	}
	return item, nil
}

const assessmentColumns = `id,organisation_id,vendor_id,questionnaire_version,risk_profile,questionnaire_answers,
	inherent_score,control_maturity,residual_score,risk_level,status,reassessment_interval_days,
	next_reassessment_at,created_by,COALESCE(reviewed_by,''),created_at`

func (s *PostgresStore) CreateAssessment(ctx context.Context, tenantID, actor string, input AssessmentInput) (Assessment, error) {
	calculated, err := ValidateAssessment(input)
	if err != nil || strings.TrimSpace(actor) == "" {
		return Assessment{}, ErrInvalidInput
	}
	profile, err := json.Marshal(input.RiskProfile)
	if err != nil {
		return Assessment{}, err
	}
	answers, err := json.Marshal(input.Answers)
	if err != nil {
		return Assessment{}, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3)`,
		tenantID, input.OrganisationID, input.VendorID).Scan(&exists); err != nil {
		return Assessment{}, err
	}
	if !exists {
		return Assessment{}, ErrNotFound
	}
	now := time.Now().UTC()
	calculated.ID = uuid.NewString()
	calculated.NextReassessmentAt = now.AddDate(0, 0, calculated.ReassessmentIntervalDays)
	calculated.CreatedBy = actor
	item, err := scanAssessment(tx.QueryRow(ctx, `INSERT INTO vendor_assessments
		(id,tenant_id,organisation_id,vendor_id,questionnaire_version,risk_profile,questionnaire_answers,inherent_score,
		 control_maturity,residual_score,risk_level,reassessment_interval_days,next_reassessment_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8,$9,$10,$11,$12,$13,$14)
		RETURNING `+assessmentColumns,
		calculated.ID, tenantID, input.OrganisationID, input.VendorID,
		calculated.QuestionnaireVersion, profile, answers,
		calculated.InherentScore, calculated.ControlMaturity, calculated.ResidualScore,
		calculated.RiskLevel, calculated.ReassessmentIntervalDays, calculated.NextReassessmentAt, actor))
	if err != nil {
		return Assessment{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, input.VendorID,
		"assessment", item.ID, "risk_assessment_created", actor,
		map[string]interface{}{"inherent_score": item.InherentScore, "residual_score": item.ResidualScore, "risk_level": item.RiskLevel}); err != nil {
		return Assessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Assessment{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListAssessments(ctx context.Context, tenantID, organisationID, vendorID string) ([]Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+assessmentColumns+` FROM vendor_assessments
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR vendor_id=NULLIF($3,'')::uuid)
		ORDER BY created_at DESC,id`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Assessment, 0)
	for rows.Next() {
		item, scanErr := scanAssessment(rows)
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

func (s *PostgresStore) ReviewAssessment(ctx context.Context, tenantID, actor string, input AssessmentReviewInput) (Assessment, error) {
	if !validID(input.OrganisationID) || !validID(input.AssessmentID) ||
		!oneOf(input.Decision, "approved", "rejected") || !bounded(input.Rationale, 1, 4000) ||
		strings.TrimSpace(actor) == "" {
		return Assessment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	var vendorID, creator, status string
	err = tx.QueryRow(ctx, `SELECT vendor_id,created_by,status FROM vendor_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.AssessmentID).Scan(&vendorID, &creator, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Assessment{}, ErrNotFound
	}
	if err != nil {
		return Assessment{}, err
	}
	if status != "pending_review" || creator == actor {
		return Assessment{}, ErrConflict
	}
	var latestID string
	if err = tx.QueryRow(ctx, `SELECT id FROM vendor_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND vendor_id=$3
		ORDER BY created_at DESC,id DESC LIMIT 1`,
		tenantID, input.OrganisationID, vendorID).Scan(&latestID); err != nil {
		return Assessment{}, err
	}
	if latestID != input.AssessmentID {
		return Assessment{}, ErrConflict
	}
	if err = insertReview(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"assessment", input.AssessmentID, input.Decision, actor, input.Rationale); err != nil {
		return Assessment{}, err
	}
	item, err := scanAssessment(tx.QueryRow(ctx, `UPDATE vendor_assessments
		SET status=$4,reviewed_by=$5 WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+assessmentColumns, tenantID, input.OrganisationID, input.AssessmentID, input.Decision, actor))
	if err != nil {
		return Assessment{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, vendorID,
		"assessment", item.ID, "risk_assessment_"+input.Decision, actor,
		map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Assessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Assessment{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListDueAssessments(ctx context.Context, tenantID, organisationID string) ([]Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+assessmentColumns+` FROM vendor_assessments a
		WHERE a.tenant_id=$1 AND a.organisation_id=$2 AND a.status='approved'
		  AND a.next_reassessment_at<=NOW()
		  AND NOT EXISTS (
			SELECT 1 FROM vendor_assessments newer
			WHERE newer.tenant_id=a.tenant_id AND newer.organisation_id=a.organisation_id
			  AND newer.vendor_id=a.vendor_id AND newer.created_at>a.created_at
		  )
		ORDER BY a.next_reassessment_at,a.vendor_id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Assessment, 0)
	for rows.Next() {
		item, scanErr := scanAssessment(rows)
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
