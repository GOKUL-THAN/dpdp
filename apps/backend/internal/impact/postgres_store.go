package impact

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

const assessmentColumns = `id,organisation_id,title,assessment_type,processing_profile,
	applicability_results,applicability_decisions,applicability_status,overall_risk_score,
	residual_risk_score,risk_level,reassessment_interval_days,next_reassessment_at,
	COALESCE(previous_assessment_id::text,''),COALESCE(asset_id::text,''),COALESCE(notice_id::text,''),
	COALESCE(transfer_id::text,''),COALESCE(transfer_assessment_id::text,''),status,
	created_by,COALESCE(reviewed_by,''),created_at,updated_at`

func scanAssessment(row interface{ Scan(...any) error }) (Assessment, error) {
	var item Assessment
	var profileRaw, applicabilityRaw, decisionsRaw []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Title, &item.AssessmentType,
		&profileRaw, &applicabilityRaw, &decisionsRaw, &item.ApplicabilityStatus,
		&item.OverallRiskScore, &item.ResidualRiskScore, &item.RiskLevel,
		&item.ReassessmentDays, &item.NextReassessmentAt, &item.PreviousAssessmentID,
		&item.AssetID, &item.NoticeID, &item.TransferID, &item.TransferAssessmentID,
		&item.Status, &item.CreatedBy, &item.ReviewedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Assessment{}, err
	}
	if err = json.Unmarshal(profileRaw, &item.Profile); err != nil {
		return Assessment{}, err
	}
	if err = json.Unmarshal(applicabilityRaw, &item.Applicability); err != nil {
		return Assessment{}, err
	}
	var decisions map[string]string
	if err = json.Unmarshal(decisionsRaw, &decisions); err != nil {
		return Assessment{}, err
	}
	for i := range item.Applicability {
		item.Applicability[i].LegalDecision = decisions[item.Applicability[i].JurisdictionCode]
	}
	return item, nil
}

func (s *PostgresStore) CreateAssessment(ctx context.Context, tenantID, actor string, input AssessmentInput) (Assessment, error) {
	if ValidateAssessment(input) != nil || strings.TrimSpace(actor) == "" {
		return Assessment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	if input.NoticeID != "" {
		var activityExists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_notice_processing_activities
			WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3 AND activity_asset_id=$4)`,
			tenantID, input.OrganisationID, input.NoticeID, input.AssetID).Scan(&activityExists)
		if err != nil {
			return Assessment{}, err
		}
		if !activityExists {
			return Assessment{}, ErrNotFound
		}
	}
	if input.PreviousAssessmentID != "" {
		var previousType, previousStatus string
		var previousAsset, previousNotice string
		err = tx.QueryRow(ctx, `SELECT assessment_type,status,COALESCE(asset_id::text,''),COALESCE(notice_id::text,'')
			FROM impact_assessments WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR SHARE`,
			tenantID, input.OrganisationID, input.PreviousAssessmentID).
			Scan(&previousType, &previousStatus, &previousAsset, &previousNotice)
		if errors.Is(err, pgx.ErrNoRows) {
			return Assessment{}, ErrNotFound
		}
		if err != nil {
			return Assessment{}, err
		}
		if previousStatus != "approved" || previousType != input.AssessmentType ||
			previousAsset != input.AssetID || previousNotice != input.NoticeID {
			return Assessment{}, ErrConflict
		}
	}
	if input.TransferID != "" {
		var latestAssessmentID, sourceJurisdiction, destinationJurisdiction string
		err = tx.QueryRow(ctx, `SELECT ta.id,tc.source_jurisdiction,tc.destination_jurisdiction
			FROM transfer_assessments ta JOIN transfer_cases tc
			  ON tc.tenant_id=ta.tenant_id AND tc.organisation_id=ta.organisation_id AND tc.id=ta.transfer_id
			WHERE ta.tenant_id=$1 AND ta.organisation_id=$2 AND ta.transfer_id=$3
			  AND ta.id=(SELECT latest.id FROM transfer_assessments latest
				WHERE latest.tenant_id=ta.tenant_id AND latest.organisation_id=ta.organisation_id
				  AND latest.transfer_id=ta.transfer_id
				ORDER BY latest.assessed_at DESC,latest.id DESC LIMIT 1)`,
			tenantID, input.OrganisationID, input.TransferID).
			Scan(&latestAssessmentID, &sourceJurisdiction, &destinationJurisdiction)
		if errors.Is(err, pgx.ErrNoRows) {
			return Assessment{}, ErrNotFound
		}
		if err != nil {
			return Assessment{}, err
		}
		if latestAssessmentID != input.TransferAssessmentID ||
			!profileIncludesJurisdiction(input.Profile, sourceJurisdiction) ||
			!profileIncludesJurisdiction(input.Profile, destinationJurisdiction) {
			return Assessment{}, ErrConflict
		}
	}
	profileRaw, err := json.Marshal(input.Profile)
	if err != nil {
		return Assessment{}, err
	}
	applicabilityRaw, err := json.Marshal(AssessApplicability(input.Profile, time.Now().UTC()))
	if err != nil {
		return Assessment{}, err
	}
	now := time.Now().UTC()
	item, err := scanAssessment(tx.QueryRow(ctx, `INSERT INTO impact_assessments
		(id,tenant_id,organisation_id,title,assessment_type,processing_profile,applicability_results,
		reassessment_interval_days,next_reassessment_at,previous_assessment_id,asset_id,notice_id,
		transfer_id,transfer_assessment_id,created_by)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8,$9,NULLIF($10,'')::uuid,
		NULLIF($11,'')::uuid,NULLIF($12,'')::uuid,NULLIF($13,'')::uuid,NULLIF($14,'')::uuid,$15)
		RETURNING `+assessmentColumns,
		uuid.NewString(), tenantID, input.OrganisationID, strings.TrimSpace(input.Title), input.AssessmentType,
		profileRaw, applicabilityRaw, input.ReassessmentDays, assessmentDeadline(now, input.ReassessmentDays),
		input.PreviousAssessmentID, input.AssetID, input.NoticeID, input.TransferID,
		input.TransferAssessmentID, actor))
	if err != nil {
		return Assessment{}, translateImpactError(err)
	}
	if err = appendEvent(ctx, tx, tenantID, input.OrganisationID, item.ID,
		"assessment_created", actor, map[string]interface{}{
			"assessment_type": item.AssessmentType, "applicability": item.Applicability,
			"previous_assessment_id": item.PreviousAssessmentID,
			"transfer_id":            item.TransferID, "transfer_assessment_id": item.TransferAssessmentID,
		}); err != nil {
		return Assessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Assessment{}, translateImpactError(err)
	}
	return item, nil
}

func profileIncludesJurisdiction(profile ProcessingProfile, jurisdiction string) bool {
	for _, code := range profile.Jurisdictions {
		if code == jurisdiction || code == "EU" && isEUJurisdiction(jurisdiction) {
			return true
		}
	}
	return false
}

func isEUJurisdiction(jurisdiction string) bool {
	switch jurisdiction {
	case "EU", "AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR",
		"HU", "IE", "IT", "LV", "LT", "LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI",
		"ES", "SE":
		return true
	default:
		return false
	}
}

func (s *PostgresStore) ListAssessments(ctx context.Context, tenantID, organisationID string) ([]Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+assessmentColumns+` FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY updated_at DESC,id`, tenantID, organisationID)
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

func (s *PostgresStore) GetAssessment(ctx context.Context, tenantID, organisationID, assessmentID string) (Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	item, err := scanAssessment(tx.QueryRow(ctx, `SELECT `+assessmentColumns+` FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`, tenantID, organisationID, assessmentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Assessment{}, ErrNotFound
	}
	if err != nil {
		return Assessment{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListDueAssessments(ctx context.Context, tenantID, organisationID string) ([]Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+assessmentColumns+` FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND status='approved'
		  AND next_reassessment_at<=NOW()
		  AND NOT EXISTS (
			SELECT 1 FROM impact_assessments newer
			WHERE newer.tenant_id=impact_assessments.tenant_id
			  AND newer.organisation_id=impact_assessments.organisation_id
			  AND newer.previous_assessment_id=impact_assessments.id
			  AND newer.status='approved'
		  )
		ORDER BY next_reassessment_at,id`, tenantID, organisationID)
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

const riskColumns = `id,assessment_id,title,category,description,likelihood,impact,inherent_score,
	residual_likelihood,residual_impact,residual_score,mitigation_plan,treatment,owner_subject,due_at,
	status,created_by,created_at,updated_at`

func scanRisk(row interface{ Scan(...any) error }) (Risk, error) {
	var item Risk
	err := row.Scan(&item.ID, &item.AssessmentID, &item.Title, &item.Category, &item.Description,
		&item.Likelihood, &item.Impact, &item.InherentScore, &item.ResidualLikelihood,
		&item.ResidualImpact, &item.ResidualScore, &item.MitigationPlan, &item.Treatment,
		&item.OwnerSubject, &item.DueAt, &item.Status, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt)
	return item, err
}

func (s *PostgresStore) ListRisks(ctx context.Context, tenantID, organisationID, assessmentID string) ([]Risk, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+riskColumns+` FROM impact_risks
		WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3
		ORDER BY created_at,id`, tenantID, organisationID, assessmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Risk, 0)
	for rows.Next() {
		item, scanErr := scanRisk(rows)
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

func (s *PostgresStore) AddRisk(ctx context.Context, tenantID, actor string, input RiskInput) (Risk, error) {
	if ValidateRisk(input) != nil || strings.TrimSpace(actor) == "" {
		return Risk{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Risk{}, err
	}
	defer tx.Rollback(ctx)
	if err = ensureAssessmentDraft(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID); err != nil {
		return Risk{}, err
	}
	id := uuid.NewString()
	item, err := scanRisk(tx.QueryRow(ctx, `INSERT INTO impact_risks
		(id,tenant_id,organisation_id,assessment_id,title,category,description,likelihood,impact,
		inherent_score,residual_likelihood,residual_impact,residual_score,mitigation_plan,treatment,
		owner_subject,due_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		RETURNING `+riskColumns, id, tenantID, input.OrganisationID, input.AssessmentID,
		strings.TrimSpace(input.Title), input.Category, strings.TrimSpace(input.Description),
		input.Likelihood, input.Impact, RiskScore(input.Likelihood, input.Impact),
		input.ResidualLikelihood, input.ResidualImpact, RiskScore(input.ResidualLikelihood, input.ResidualImpact),
		strings.TrimSpace(input.MitigationPlan), input.Treatment, strings.TrimSpace(input.OwnerSubject),
		input.DueAt, actor))
	if err != nil {
		return Risk{}, translateImpactError(err)
	}
	if err = refreshAssessmentRisk(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID); err != nil {
		return Risk{}, err
	}
	if err = appendEvent(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID,
		"risk_added", actor, map[string]interface{}{"risk_id": item.ID, "inherent_score": item.InherentScore}); err != nil {
		return Risk{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Risk{}, translateImpactError(err)
	}
	return item, nil
}

func (s *PostgresStore) ActOnRisk(ctx context.Context, tenantID, actor string, input RiskActionInput) (Risk, error) {
	if ValidateRiskAction(input) != nil || strings.TrimSpace(actor) == "" {
		return Risk{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Risk{}, err
	}
	defer tx.Rollback(ctx)
	var likelihood, impact int
	var currentRiskStatus, assessmentStatus string
	err = tx.QueryRow(ctx, `SELECT r.likelihood,r.impact,r.status,a.status
		FROM impact_risks r JOIN impact_assessments a
		  ON a.tenant_id=r.tenant_id AND a.organisation_id=r.organisation_id AND a.id=r.assessment_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.assessment_id=$3 AND r.id=$4
		FOR UPDATE OF r,a`,
		tenantID, input.OrganisationID, input.AssessmentID, input.RiskID).
		Scan(&likelihood, &impact, &currentRiskStatus, &assessmentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Risk{}, ErrNotFound
	}
	if err != nil {
		return Risk{}, err
	}
	if assessmentStatus != "draft" && assessmentStatus != "approved" || currentRiskStatus == "closed" {
		return Risk{}, ErrConflict
	}
	if !validRiskTransition(currentRiskStatus, input.Status) {
		return Risk{}, ErrConflict
	}
	if input.ResidualLikelihood > likelihood || input.ResidualImpact > impact {
		return Risk{}, ErrConflict
	}
	actionID := uuid.NewString()
	_, err = tx.Exec(ctx, `INSERT INTO impact_risk_actions
		(id,tenant_id,organisation_id,assessment_id,risk_id,residual_likelihood,residual_impact,
		 mitigation_plan,treatment,next_status,rationale,actor)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		actionID, tenantID, input.OrganisationID, input.AssessmentID, input.RiskID,
		input.ResidualLikelihood, input.ResidualImpact, strings.TrimSpace(input.MitigationPlan),
		input.Treatment, input.Status, strings.TrimSpace(input.Rationale), actor)
	if err != nil {
		return Risk{}, translateImpactError(err)
	}
	item, err := scanRisk(tx.QueryRow(ctx, `UPDATE impact_risks SET
		residual_likelihood=$5,residual_impact=$6,residual_score=$7,mitigation_plan=$8,
		treatment=$9,status=$10,last_action_id=$11,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND id=$4
		RETURNING `+riskColumns, tenantID, input.OrganisationID, input.AssessmentID, input.RiskID,
		input.ResidualLikelihood, input.ResidualImpact, RiskScore(input.ResidualLikelihood, input.ResidualImpact),
		strings.TrimSpace(input.MitigationPlan), input.Treatment, input.Status, actionID))
	if err != nil {
		return Risk{}, translateImpactError(err)
	}
	if err = refreshAssessmentRisk(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID); err != nil {
		return Risk{}, err
	}
	if err = appendEvent(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID,
		"risk_treatment_updated", actor, map[string]interface{}{
			"risk_id": item.ID, "residual_score": item.ResidualScore, "status": item.Status,
			"rationale": input.Rationale,
		}); err != nil {
		return Risk{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Risk{}, translateImpactError(err)
	}
	return item, nil
}

func validRiskTransition(current, next string) bool {
	if current == next {
		return true
	}
	switch current {
	case "open":
		return oneOf(next, "mitigating", "accepted", "closed")
	case "mitigating":
		return oneOf(next, "open", "accepted", "closed")
	case "accepted":
		return oneOf(next, "open", "mitigating", "closed")
	default:
		return false
	}
}

func refreshAssessmentRisk(ctx context.Context, tx pgx.Tx, tenantID, organisationID, assessmentID string) error {
	_, err := tx.Exec(ctx, `UPDATE impact_assessments SET
		overall_risk_score=COALESCE((SELECT MAX(inherent_score) FROM impact_risks
			WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND status<>'closed'),0),
		residual_risk_score=COALESCE((SELECT MAX(residual_score) FROM impact_risks
			WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND status<>'closed'),0),
		risk_level=CASE
			WHEN COALESCE((SELECT MAX(residual_score) FROM impact_risks
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND status<>'closed'),0)<25 THEN 'low'
			WHEN COALESCE((SELECT MAX(residual_score) FROM impact_risks
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND status<>'closed'),0)<50 THEN 'moderate'
			WHEN COALESCE((SELECT MAX(residual_score) FROM impact_risks
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND status<>'closed'),0)<75 THEN 'high'
			ELSE 'critical' END,
		updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, assessmentID)
	return err
}

func ensureAssessmentDraft(ctx context.Context, tx pgx.Tx, tenantID, organisationID, assessmentID string) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, assessmentID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if status != "draft" {
		return ErrConflict
	}
	return nil
}

const controlColumns = `id,assessment_id,COALESCE(risk_id::text,''),control_code,title,description,
	status,owner_subject,evidence_reference,COALESCE(evidence_hash,''),due_at,created_by,created_at`

func scanControl(row interface{ Scan(...any) error }) (Control, error) {
	var item Control
	err := row.Scan(&item.ID, &item.AssessmentID, &item.RiskID, &item.ControlCode,
		&item.Title, &item.Description, &item.Status, &item.OwnerSubject, &item.EvidenceRef,
		&item.EvidenceHash, &item.DueAt, &item.CreatedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) ListControls(ctx context.Context, tenantID, organisationID, assessmentID string) ([]Control, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+controlColumns+` FROM impact_controls
		WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 ORDER BY created_at,id`,
		tenantID, organisationID, assessmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Control, 0)
	for rows.Next() {
		item, scanErr := scanControl(rows)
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

func (s *PostgresStore) AddControl(ctx context.Context, tenantID, actor string, input ControlInput) (Control, error) {
	if ValidateControl(input) != nil || strings.TrimSpace(actor) == "" {
		return Control{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Control{}, err
	}
	defer tx.Rollback(ctx)
	if err = ensureAssessmentDraft(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID); err != nil {
		return Control{}, err
	}
	if input.RiskID != "" {
		var exists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM impact_risks
			WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 AND id=$4)`,
			tenantID, input.OrganisationID, input.AssessmentID, input.RiskID).Scan(&exists)
		if err != nil {
			return Control{}, err
		}
		if !exists {
			return Control{}, ErrNotFound
		}
	}
	item, err := scanControl(tx.QueryRow(ctx, `INSERT INTO impact_controls
		(id,tenant_id,organisation_id,assessment_id,risk_id,control_code,title,description,status,
		owner_subject,evidence_reference,evidence_hash,due_at,created_by)
		VALUES ($1,$2,$3,$4,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$11,NULLIF($12,'')::char(64),$13,$14)
		RETURNING `+controlColumns, uuid.NewString(), tenantID, input.OrganisationID,
		input.AssessmentID, input.RiskID, input.ControlCode, strings.TrimSpace(input.Title),
		strings.TrimSpace(input.Description), input.Status, strings.TrimSpace(input.OwnerSubject),
		strings.TrimSpace(input.EvidenceRef), input.EvidenceHash, input.DueAt, actor))
	if err != nil {
		return Control{}, translateImpactError(err)
	}
	if err = appendEvent(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID,
		"control_mapped", actor, map[string]interface{}{
			"control_id": item.ID, "risk_id": item.RiskID, "control_code": item.ControlCode,
		}); err != nil {
		return Control{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Control{}, translateImpactError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, assessmentID string) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,assessment_id,evidence_type,reference,description,
		content_hash,created_by,created_at FROM impact_evidence
		WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3 ORDER BY created_at,id`,
		tenantID, organisationID, assessmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err = rows.Scan(&item.ID, &item.AssessmentID, &item.EvidenceType,
			&item.Reference, &item.Description, &item.ContentHash, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) AddEvidence(ctx context.Context, tenantID, actor string, input EvidenceInput) (Evidence, error) {
	if ValidateEvidence(input) != nil || strings.TrimSpace(actor) == "" {
		return Evidence{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.AssessmentID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, ErrNotFound
	}
	if err != nil {
		return Evidence{}, err
	}
	if status != "draft" {
		return Evidence{}, ErrConflict
	}
	var item Evidence
	err = tx.QueryRow(ctx, `INSERT INTO impact_evidence
		(id,tenant_id,organisation_id,assessment_id,evidence_type,reference,description,content_hash,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id,assessment_id,evidence_type,reference,description,content_hash,created_by,created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.AssessmentID,
		input.EvidenceType, strings.TrimSpace(input.Reference), strings.TrimSpace(input.Description),
		input.ContentHash, actor).Scan(
		&item.ID, &item.AssessmentID, &item.EvidenceType, &item.Reference,
		&item.Description, &item.ContentHash, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Evidence{}, translateImpactError(err)
	}
	if err = appendEvent(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID,
		"evidence_added", actor, map[string]interface{}{"evidence_id": item.ID, "evidence_type": item.EvidenceType}); err != nil {
		return Evidence{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Evidence{}, translateImpactError(err)
	}
	return item, nil
}

func (s *PostgresStore) GetTransferLink(ctx context.Context, tenantID, organisationID, assessmentID string) (TransferLink, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return TransferLink{}, err
	}
	defer tx.Rollback(ctx)
	var item TransferLink
	err = tx.QueryRow(ctx, `SELECT a.id,a.transfer_id,a.transfer_assessment_id,ta.outcome,
		ta.ready_for_review,ta.assessed_at FROM impact_assessments a
		JOIN transfer_assessments ta ON ta.tenant_id=a.tenant_id AND ta.organisation_id=a.organisation_id
			AND ta.transfer_id=a.transfer_id AND ta.id=a.transfer_assessment_id
		WHERE a.tenant_id=$1 AND a.organisation_id=$2 AND a.id=$3`,
		tenantID, organisationID, assessmentID).Scan(&item.AssessmentID,
		&item.TransferID, &item.TransferAssessmentID, &item.Outcome, &item.ReadyForReview, &item.AssessedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TransferLink{}, ErrNotFound
	}
	if err != nil {
		return TransferLink{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) SubmitAssessment(ctx context.Context, tenantID, organisationID, actor, assessmentID string) (Assessment, error) {
	if !validID(organisationID) || !validID(assessmentID) || strings.TrimSpace(actor) == "" {
		return Assessment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	var status string
	var profileRaw []byte
	err = tx.QueryRow(ctx, `SELECT status,processing_profile FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, assessmentID).Scan(&status, &profileRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Assessment{}, ErrNotFound
	}
	if err != nil {
		return Assessment{}, err
	}
	if status != "draft" {
		return Assessment{}, ErrConflict
	}
	var profile ProcessingProfile
	if err = json.Unmarshal(profileRaw, &profile); err != nil {
		return Assessment{}, err
	}
	if profile.CrossBorderTransfer {
		var linked bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM impact_assessments
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND transfer_id IS NOT NULL)`,
			tenantID, organisationID, assessmentID).Scan(&linked); err != nil {
			return Assessment{}, err
		}
		if !linked {
			return Assessment{}, ErrConflict
		}
	}
	var riskCount int
	if err = tx.QueryRow(ctx, `SELECT COUNT(*) FROM impact_risks
		WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3`,
		tenantID, organisationID, assessmentID).Scan(&riskCount); err != nil {
		return Assessment{}, err
	}
	if riskCount == 0 {
		return Assessment{}, ErrConflict
	}
	item, err := scanAssessment(tx.QueryRow(ctx, `UPDATE impact_assessments SET status='pending_review',updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 RETURNING `+assessmentColumns,
		tenantID, organisationID, assessmentID))
	if err != nil {
		return Assessment{}, translateImpactError(err)
	}
	if err = appendEvent(ctx, tx, tenantID, organisationID, assessmentID,
		"assessment_submitted", actor, map[string]interface{}{"status": item.Status}); err != nil {
		return Assessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Assessment{}, translateImpactError(err)
	}
	return item, nil
}

func (s *PostgresStore) ReviewAssessment(ctx context.Context, tenantID, actor string, input ReviewInput) (Assessment, error) {
	if ValidateReview(input) != nil || strings.TrimSpace(actor) == "" {
		return Assessment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	var creator, status string
	var applicabilityRaw []byte
	err = tx.QueryRow(ctx, `SELECT created_by,status,applicability_results FROM impact_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.AssessmentID).Scan(&creator, &status, &applicabilityRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return Assessment{}, ErrNotFound
	}
	if err != nil {
		return Assessment{}, err
	}
	if status != "pending_review" || creator == actor {
		return Assessment{}, ErrConflict
	}
	var results []ApplicabilityResult
	if err = json.Unmarshal(applicabilityRaw, &results); err != nil {
		return Assessment{}, err
	}
	expected := make(map[string]bool, len(results))
	for _, result := range results {
		expected[result.JurisdictionCode] = true
	}
	if len(expected) != len(input.ApplicabilityDecisions) {
		return Assessment{}, ErrInvalidInput
	}
	for jurisdiction, decision := range input.ApplicabilityDecisions {
		if !expected[jurisdiction] || !oneOf(decision, "required", "not_required", "uncertain") {
			return Assessment{}, ErrInvalidInput
		}
		if input.Decision == "approved" && decision == "uncertain" {
			return Assessment{}, ErrConflict
		}
	}
	decisionsRaw, err := json.Marshal(input.ApplicabilityDecisions)
	if err != nil {
		return Assessment{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO impact_reviews
		(id,tenant_id,organisation_id,assessment_id,decision,applicability_decisions,reviewer_subject,rationale)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8)`,
		uuid.NewString(), tenantID, input.OrganisationID, input.AssessmentID,
		input.Decision, decisionsRaw, actor, strings.TrimSpace(input.Rationale))
	if err != nil {
		return Assessment{}, translateImpactError(err)
	}
	item, err := scanAssessment(tx.QueryRow(ctx, `UPDATE impact_assessments SET
		status=$4,applicability_status='reviewed',applicability_decisions=$5::jsonb,
		reviewed_by=$6,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 RETURNING `+assessmentColumns,
		tenantID, input.OrganisationID, input.AssessmentID, input.Decision, decisionsRaw, actor))
	if err != nil {
		return Assessment{}, translateImpactError(err)
	}
	if err = appendEvent(ctx, tx, tenantID, input.OrganisationID, input.AssessmentID,
		"assessment_"+input.Decision, actor, map[string]interface{}{
			"rationale": input.Rationale, "applicability_decisions": input.ApplicabilityDecisions,
		}); err != nil {
		return Assessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Assessment{}, translateImpactError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListRiskRegister(ctx context.Context, tenantID, organisationID string) ([]RiskRegisterEntry, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT r.id,r.assessment_id,r.title,r.category,r.description,
		r.likelihood,r.impact,r.inherent_score,r.residual_likelihood,r.residual_impact,r.residual_score,
		r.mitigation_plan,r.treatment,r.owner_subject,r.due_at,r.status,r.created_by,r.created_at,r.updated_at,
		a.organisation_id,a.title
		FROM impact_risks r JOIN impact_assessments a
		  ON a.tenant_id=r.tenant_id AND a.organisation_id=r.organisation_id AND a.id=r.assessment_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.status<>'closed'
		ORDER BY r.residual_score DESC,r.due_at NULLS LAST,r.created_at`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RiskRegisterEntry, 0)
	for rows.Next() {
		var item RiskRegisterEntry
		if err = rows.Scan(&item.ID, &item.AssessmentID, &item.Title, &item.Category,
			&item.Description, &item.Likelihood, &item.Impact, &item.InherentScore,
			&item.ResidualLikelihood, &item.ResidualImpact, &item.ResidualScore,
			&item.MitigationPlan, &item.Treatment, &item.OwnerSubject, &item.DueAt,
			&item.Status, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt,
			&item.OrganisationID, &item.AssessmentTitle); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvents(ctx context.Context, tenantID, organisationID, assessmentID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,assessment_id,event_type,actor,details,occurred_at
		FROM impact_events WHERE tenant_id=$1 AND organisation_id=$2 AND assessment_id=$3
		ORDER BY occurred_at,id`, tenantID, organisationID, assessmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var details []byte
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.AssessmentID,
			&item.EventType, &item.Actor, &details, &item.OccurredAt); err != nil {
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

func appendEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, assessmentID, eventType, actor string, details map[string]interface{}) error {
	if details == nil {
		details = map[string]interface{}{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO impact_events
		(id,tenant_id,organisation_id,assessment_id,event_type,actor,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)`,
		uuid.NewString(), tenantID, organisationID, assessmentID, eventType, actor, raw)
	return err
}

func translateImpactError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) {
		switch pgError.Code {
		case "23505", "23503", "23514":
			return ErrConflict
		}
	}
	return err
}
