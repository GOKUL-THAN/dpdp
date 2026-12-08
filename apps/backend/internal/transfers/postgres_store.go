package transfers

import (
	"context"
	"encoding/json"
	"errors"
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

const transferSelect = `SELECT id,organisation_id,COALESCE(parent_transfer_id::text,''),source_jurisdiction,
	destination_jurisdiction,data_categories,purpose,recipient,recipient_role,data_location,
	estimated_data_subjects,sensitive_data_subjects,china_cumulative_non_sensitive_subjects_ytd,
	china_cumulative_sensitive_subjects_ytd,china_counting_period_start,china_exemption_basis,important_data,
	critical_infrastructure_operator,status,created_at,updated_at,created_by
	FROM transfer_cases`

func scanTransfer(row interface{ Scan(...any) error }) (Transfer, error) {
	var transfer Transfer
	var categories []byte
	err := row.Scan(&transfer.ID, &transfer.OrganisationID, &transfer.ParentTransferID,
		&transfer.SourceJurisdiction, &transfer.DestinationJurisdiction, &categories,
		&transfer.Purpose, &transfer.Recipient, &transfer.RecipientRole, &transfer.DataLocation,
		&transfer.EstimatedDataSubjects, &transfer.SensitiveDataSubjects,
		&transfer.ChinaCumulativeNonSensitiveSubjectsYTD, &transfer.ChinaCumulativeSensitiveSubjectsYTD,
		&transfer.ChinaCountingPeriodStart, &transfer.ChinaExemptionBasis, &transfer.ImportantData,
		&transfer.CriticalInfrastructureOperator, &transfer.Status, &transfer.CreatedAt,
		&transfer.UpdatedAt, &transfer.CreatedBy)
	if err != nil {
		return Transfer{}, err
	}
	if err = json.Unmarshal(categories, &transfer.DataCategories); err != nil {
		return Transfer{}, err
	}
	return transfer, nil
}

func (s *PostgresStore) CreateTransfer(ctx context.Context, tenantID, actor string, input TransferInput) (Transfer, error) {
	if err := ValidateTransfer(input); err != nil || strings.TrimSpace(actor) == "" {
		return Transfer{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Transfer{}, err
	}
	defer tx.Rollback(ctx)
	if input.ParentTransferID != "" {
		var parentDestination string
		err = tx.QueryRow(ctx, `SELECT destination_jurisdiction FROM transfer_cases
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR SHARE`,
			tenantID, input.OrganisationID, input.ParentTransferID).Scan(&parentDestination)
		if errors.Is(err, pgx.ErrNoRows) {
			return Transfer{}, ErrNotFound
		}
		if err != nil {
			return Transfer{}, err
		}
		if parentDestination != input.SourceJurisdiction {
			return Transfer{}, ErrInvalidInput
		}
	}
	id := uuid.NewString()
	categories, err := json.Marshal(input.DataCategories)
	if err != nil {
		return Transfer{}, err
	}
	var chinaCountingPeriodStart interface{}
	if input.ChinaCountingPeriodStart != nil {
		chinaCountingPeriodStart = input.ChinaCountingPeriodStart.UTC().Format("2006-01-02")
	}
	var transfer Transfer
	err = tx.QueryRow(ctx, `INSERT INTO transfer_cases
		(id,tenant_id,organisation_id,parent_transfer_id,source_jurisdiction,destination_jurisdiction,
		data_categories,purpose,recipient,recipient_role,data_location,estimated_data_subjects,
		sensitive_data_subjects,china_cumulative_non_sensitive_subjects_ytd,china_cumulative_sensitive_subjects_ytd,
		china_counting_period_start,china_exemption_basis,important_data,critical_infrastructure_operator,created_by)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		RETURNING id,organisation_id,COALESCE(parent_transfer_id::text,''),source_jurisdiction,destination_jurisdiction,
		data_categories,purpose,recipient,recipient_role,data_location,estimated_data_subjects,
		sensitive_data_subjects,china_cumulative_non_sensitive_subjects_ytd,china_cumulative_sensitive_subjects_ytd,
		china_counting_period_start,china_exemption_basis,important_data,critical_infrastructure_operator,status,
		created_at,updated_at,created_by`,
		id, tenantID, input.OrganisationID, input.ParentTransferID, input.SourceJurisdiction,
		input.DestinationJurisdiction, categories, input.Purpose, input.Recipient, input.RecipientRole,
		input.DataLocation, input.EstimatedDataSubjects, input.SensitiveDataSubjects,
		input.ChinaCumulativeNonSensitiveSubjectsYTD, input.ChinaCumulativeSensitiveSubjectsYTD,
		chinaCountingPeriodStart, input.ChinaExemptionBasis, input.ImportantData,
		input.CriticalInfrastructureOperator, actor).Scan(
		&transfer.ID, &transfer.OrganisationID, &transfer.ParentTransferID, &transfer.SourceJurisdiction,
		&transfer.DestinationJurisdiction, &categories, &transfer.Purpose, &transfer.Recipient,
		&transfer.RecipientRole, &transfer.DataLocation, &transfer.EstimatedDataSubjects,
		&transfer.SensitiveDataSubjects, &transfer.ChinaCumulativeNonSensitiveSubjectsYTD,
		&transfer.ChinaCumulativeSensitiveSubjectsYTD, &transfer.ChinaCountingPeriodStart,
		&transfer.ChinaExemptionBasis, &transfer.ImportantData, &transfer.CriticalInfrastructureOperator,
		&transfer.Status, &transfer.CreatedAt, &transfer.UpdatedAt, &transfer.CreatedBy)
	if err != nil {
		return Transfer{}, err
	}
	transfer.DataCategories = input.DataCategories
	eventType := "transfer_created"
	details := map[string]interface{}{
		"source_jurisdiction":              transfer.SourceJurisdiction,
		"destination_jurisdiction":         transfer.DestinationJurisdiction,
		"parent_transfer_id":               transfer.ParentTransferID,
		"data_categories":                  input.DataCategories,
		"purpose":                          transfer.Purpose,
		"recipient":                        transfer.Recipient,
		"recipient_role":                   transfer.RecipientRole,
		"data_location":                    transfer.DataLocation,
		"estimated_data_subjects":          transfer.EstimatedDataSubjects,
		"sensitive_data_subjects":          transfer.SensitiveDataSubjects,
		"china_cumulative_non_sensitive_subjects_ytd": transfer.ChinaCumulativeNonSensitiveSubjectsYTD,
		"china_cumulative_sensitive_subjects_ytd": transfer.ChinaCumulativeSensitiveSubjectsYTD,
		"china_counting_period_start":       transfer.ChinaCountingPeriodStart,
		"china_exemption_basis":             transfer.ChinaExemptionBasis,
		"important_data":                   transfer.ImportantData,
		"critical_infrastructure_operator": transfer.CriticalInfrastructureOperator,
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, transfer.ID, actor, eventType, details); err != nil {
		return Transfer{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Transfer{}, err
	}
	return transfer, nil
}

func (s *PostgresStore) ListTransfers(ctx context.Context, tenantID, organisationID string) ([]Transfer, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, transferSelect+`
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY updated_at DESC,id`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Transfer, 0)
	for rows.Next() {
		item, scanErr := scanTransfer(rows)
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

func (s *PostgresStore) GetTransfer(ctx context.Context, tenantID, organisationID, transferID string) (Transfer, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Transfer{}, err
	}
	defer tx.Rollback(ctx)
	transfer, err := scanTransfer(tx.QueryRow(ctx, transferSelect+`
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`, tenantID, organisationID, transferID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, ErrNotFound
	}
	if err != nil {
		return Transfer{}, err
	}
	return transfer, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvidence(ctx context.Context, tenantID, organisationID, transferID string) ([]Evidence, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = ensureTransferExists(ctx, tx, tenantID, organisationID, transferID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,transfer_id,evidence_type,COALESCE(jurisdiction_code,''),
		reference,description,content_hash,created_by,created_at FROM transfer_evidence
		WHERE tenant_id=$1 AND organisation_id=$2 AND transfer_id=$3 ORDER BY created_at,id`,
		tenantID, organisationID, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err = rows.Scan(&item.ID, &item.TransferID, &item.EvidenceType,
			&item.JurisdictionCode, &item.Reference, &item.Description, &item.ContentHash,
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

func (s *PostgresStore) AddEvidence(ctx context.Context, tenantID, actor string, input EvidenceInput) (Evidence, error) {
	if err := ValidateEvidence(input); err != nil || strings.TrimSpace(actor) == "" {
		return Evidence{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM transfer_cases
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.TransferID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, ErrNotFound
	}
	if err != nil {
		return Evidence{}, err
	}
	if status == "rejected" || status == "suspended" {
		return Evidence{}, ErrConflict
	}
	wasApproved := status == "approved"
	var item Evidence
	err = tx.QueryRow(ctx, `INSERT INTO transfer_evidence
		(id,tenant_id,organisation_id,transfer_id,evidence_type,jurisdiction_code,reference,
		description,content_hash,created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9,$10)
		RETURNING id,transfer_id,evidence_type,COALESCE(jurisdiction_code,''),reference,
		description,content_hash,created_by,created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.TransferID, input.EvidenceType,
		input.JurisdictionCode, input.Reference, input.Description, input.ContentHash, actor).
		Scan(&item.ID, &item.TransferID, &item.EvidenceType, &item.JurisdictionCode,
			&item.Reference, &item.Description, &item.ContentHash, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Evidence{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE transfer_cases SET status='pending_assessment',updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`, tenantID, input.OrganisationID, input.TransferID); err != nil {
		return Evidence{}, err
	}
	if wasApproved {
		if err = invalidateOnwardTransfers(ctx, tx, tenantID, input.OrganisationID,
			input.TransferID, actor, "parent transfer evidence changed"); err != nil {
			return Evidence{}, err
		}
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, input.TransferID, actor,
		"evidence_added", map[string]interface{}{
			"evidence_id": item.ID, "evidence_type": item.EvidenceType,
			"jurisdiction_code": item.JurisdictionCode, "content_hash": item.ContentHash,
			"reference": item.Reference, "description": item.Description,
		}); err != nil {
		return Evidence{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Evidence{}, err
	}
	return item, nil
}

func (s *PostgresStore) ListRules(ctx context.Context, tenantID, organisationID string) ([]Rule, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,rule_code,jurisdiction_code,applies_to,name,
		version,legal_citation,official_source_url,source_hash,effective_from,effective_to,requirements,
		review_status,source_verified,active,COALESCE(reviewed_by,''),created_by,created_at
		FROM transfer_rules WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY jurisdiction_code,rule_code,version`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Rule, 0)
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

func scanRule(row interface{ Scan(...any) error }) (Rule, error) {
	var item Rule
	var requirements []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.RuleCode, &item.JurisdictionCode,
		&item.AppliesTo, &item.Name, &item.Version, &item.LegalCitation, &item.OfficialSourceURL,
		&item.SourceHash, &item.EffectiveFrom, &item.EffectiveTo, &requirements, &item.ReviewStatus,
		&item.SourceVerified, &item.Active, &item.ReviewedBy, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Rule{}, err
	}
	if err = json.Unmarshal(requirements, &item.Requirements); err != nil {
		return Rule{}, err
	}
	return item, nil
}

func (s *PostgresStore) CreateRule(ctx context.Context, tenantID, actor string, input RuleInput) (Rule, error) {
	if err := ValidateRule(input); err != nil || strings.TrimSpace(actor) == "" {
		return Rule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback(ctx)
	requirements, err := json.Marshal(input.Requirements)
	if err != nil {
		return Rule{}, err
	}
	effectiveFrom := input.EffectiveFrom.UTC().Format("2006-01-02")
	var effectiveTo interface{}
	if input.EffectiveTo != nil {
		effectiveTo = input.EffectiveTo.UTC().Format("2006-01-02")
	}
	item, err := scanRule(tx.QueryRow(ctx, `INSERT INTO transfer_rules
		(id,tenant_id,organisation_id,rule_code,jurisdiction_code,applies_to,name,version,
		legal_citation,official_source_url,source_hash,effective_from,effective_to,requirements,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15)
		RETURNING id,organisation_id,rule_code,jurisdiction_code,applies_to,name,version,legal_citation,
		official_source_url,source_hash,effective_from,effective_to,requirements,review_status,
		source_verified,active,COALESCE(reviewed_by,''),created_by,created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.RuleCode, input.JurisdictionCode,
		input.AppliesTo, input.Name, input.Version, input.LegalCitation, input.OfficialSourceURL,
		input.SourceHash, effectiveFrom, effectiveTo, requirements, actor))
	if err != nil {
		return Rule{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, "", actor, "rule_created",
		map[string]interface{}{"rule_id": item.ID, "rule_code": item.RuleCode,
			"jurisdiction_code": item.JurisdictionCode}); err != nil {
		return Rule{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Rule{}, err
	}
	return item, nil
}

func (s *PostgresStore) ReviewRule(ctx context.Context, tenantID, organisationID, ruleID, actor, decision, comments string, sourceVerified bool) (Rule, error) {
	if !oneOf(decision, "approve", "reject") || !bounded(comments, 1, 4000) || strings.TrimSpace(actor) == "" {
		return Rule{}, ErrInvalidInput
	}
	if decision == "approve" && !sourceVerified {
		return Rule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback(ctx)
	var creator, status string
	err = tx.QueryRow(ctx, `SELECT created_by,review_status FROM transfer_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, ruleID).Scan(&creator, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rule{}, ErrNotFound
	}
	if err != nil {
		return Rule{}, err
	}
	if status != "pending" || (decision == "approve" && creator == actor) {
		return Rule{}, ErrConflict
	}
	dbDecision := "rejected"
	if decision == "approve" {
		dbDecision = "approved"
	}
	item, err := scanRule(tx.QueryRow(ctx, `UPDATE transfer_rules SET review_status=$4,
		source_verified=$5,reviewed_by=$6,reviewed_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,organisation_id,rule_code,jurisdiction_code,applies_to,name,version,legal_citation,
		official_source_url,source_hash,effective_from,effective_to,requirements,review_status,
		source_verified,active,COALESCE(reviewed_by,''),created_by,created_at`,
		tenantID, organisationID, ruleID, dbDecision, sourceVerified, actor))
	if err != nil {
		return Rule{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO transfer_rule_reviews
		(id,tenant_id,organisation_id,rule_id,decision,reviewer_subject,source_verified,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		uuid.NewString(), tenantID, organisationID, ruleID, dbDecision, actor, sourceVerified, comments)
	if err != nil {
		return Rule{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, "", actor, "rule_reviewed",
		map[string]interface{}{"rule_id": item.ID, "decision": dbDecision,
			"source_verified": sourceVerified, "comments": comments}); err != nil {
		return Rule{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Rule{}, err
	}
	return item, nil
}

func (s *PostgresStore) ActivateRule(ctx context.Context, tenantID, organisationID, ruleID, actor string, active bool) (Rule, error) {
	if strings.TrimSpace(actor) == "" {
		return Rule{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Rule{}, err
	}
	defer tx.Rollback(ctx)
	var status, ruleCode, jurisdiction, appliesTo string
	var effectiveFrom time.Time
	var effectiveTo *time.Time
	err = tx.QueryRow(ctx, `SELECT review_status,rule_code,jurisdiction_code,applies_to,effective_from,effective_to
		FROM transfer_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, ruleID).Scan(&status, &ruleCode, &jurisdiction, &appliesTo, &effectiveFrom, &effectiveTo)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rule{}, ErrNotFound
	}
	if err != nil {
		return Rule{}, err
	}
	if status != "approved" {
		return Rule{}, ErrConflict
	}
	var lockedOrgID string
	if err = tx.QueryRow(ctx, `SELECT id FROM organisations
		WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, organisationID).Scan(&lockedOrgID); err != nil {
		return Rule{}, err
	}
	if active {
		var overlap bool
		effectiveFromText := effectiveFrom.UTC().Format("2006-01-02")
		var effectiveToText interface{}
		if effectiveTo != nil {
			effectiveToText = effectiveTo.UTC().Format("2006-01-02")
		}
		err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM transfer_rules
			WHERE tenant_id=$1 AND organisation_id=$2 AND id<>$3 AND active=true
			AND rule_code=$4 AND jurisdiction_code=$5 AND applies_to=$6
			AND effective_from <= COALESCE($8::date,'infinity'::date)
			AND $7::date <= COALESCE(effective_to,'infinity'::date)
		)`, tenantID, organisationID, ruleID, ruleCode, jurisdiction, appliesTo,
			effectiveFromText, effectiveToText).Scan(&overlap)
		if err != nil {
			return Rule{}, err
		}
		if overlap {
			return Rule{}, ErrConflict
		}
	}
	item, err := scanRule(tx.QueryRow(ctx, `UPDATE transfer_rules SET active=$4
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,organisation_id,rule_code,jurisdiction_code,applies_to,name,version,legal_citation,
		official_source_url,source_hash,effective_from,effective_to,requirements,review_status,
		source_verified,active,COALESCE(reviewed_by,''),created_by,created_at`,
		tenantID, organisationID, ruleID, active))
	if err != nil {
		return Rule{}, err
	}
	decision := "deactivated"
	if active {
		decision = "activated"
	}
	_, err = tx.Exec(ctx, `INSERT INTO transfer_rule_reviews
		(id,tenant_id,organisation_id,rule_id,decision,reviewer_subject,source_verified,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, uuid.NewString(), tenantID, organisationID,
		ruleID, decision, actor, item.SourceVerified, "")
	if err != nil {
		return Rule{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, "", actor, "rule_activation_changed",
		map[string]interface{}{"rule_id": item.ID, "active": active}); err != nil {
		return Rule{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Rule{}, err
	}
	return item, nil
}

func (s *PostgresStore) Evaluate(ctx context.Context, tenantID, organisationID, actor, transferID string) (Assessment, error) {
	if strings.TrimSpace(actor) == "" {
		return Assessment{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Assessment{}, err
	}
	defer tx.Rollback(ctx)
	transfer, err := scanTransfer(tx.QueryRow(ctx, transferSelect+`
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, transferID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Assessment{}, ErrNotFound
	}
	if err != nil {
		return Assessment{}, err
	}
	if transfer.Status == "rejected" || transfer.Status == "suspended" {
		return Assessment{}, ErrConflict
	}
	wasApproved := transfer.Status == "approved"
	rules, err := loadRules(ctx, tx, tenantID, organisationID)
	if err != nil {
		return Assessment{}, err
	}
	evidence, err := loadEvidence(ctx, tx, tenantID, organisationID, transferID)
	if err != nil {
		return Assessment{}, err
	}
	now := time.Now().UTC()
	assessment := Assess(transfer, rules, evidence, now)
	if transfer.ParentTransferID != "" {
		var parentStatus string
		err = tx.QueryRow(ctx, `SELECT status FROM transfer_cases
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, transfer.ParentTransferID).Scan(&parentStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return Assessment{}, ErrNotFound
		}
		if err != nil {
			return Assessment{}, err
		}
		if parentStatus != "approved" {
			assessment.ReadyForReview = false
			assessment.Outcome = "evidence_or_rules_required"
			assessment.Reasons = append(assessment.Reasons, "parent transfer is not approved")
			assessment.Requirements = append(assessment.Requirements, RequirementResult{
				RuleCode: "onward-transfer", RequirementCode: "parent-approval",
				Description:     "The parent transfer must be approved before this onward transfer.",
				MissingEvidence: []string{"parent_transfer_approval"},
			})
		}
	}
	if wasApproved {
		if err = invalidateOnwardTransfers(ctx, tx, tenantID, organisationID,
			transferID, actor, "parent transfer was reassessed"); err != nil {
			return Assessment{}, err
		}
	}
	assessment.ID = uuid.NewString()
	assessment.AssessedBy = actor
	snapshots, err := json.Marshal(assessment.RuleSnapshots)
	if err != nil {
		return Assessment{}, err
	}
	evidenceSnapshot, err := json.Marshal(assessment.EvidenceSnapshots)
	if err != nil {
		return Assessment{}, err
	}
	requirements, err := json.Marshal(assessment.Requirements)
	if err != nil {
		return Assessment{}, err
	}
	reasons, err := json.Marshal(assessment.Reasons)
	if err != nil {
		return Assessment{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO transfer_assessments
		(id,tenant_id,organisation_id,transfer_id,outcome,ready_for_review,auto_approved,
		rule_snapshots,evidence_snapshot,requirement_results,reasons,assessed_by,assessed_at)
		VALUES ($1,$2,$3,$4,$5,$6,false,$7::jsonb,$8::jsonb,$9::jsonb,$10::jsonb,$11,$12)`,
		assessment.ID, tenantID, organisationID, transferID, assessment.Outcome,
		assessment.ReadyForReview, snapshots, evidenceSnapshot, requirements, reasons, actor, assessment.AssessedAt)
	if err != nil {
		return Assessment{}, err
	}
	nextStatus := "pending_assessment"
	if assessment.ReadyForReview {
		nextStatus = "pending_review"
	}
	_, err = tx.Exec(ctx, `UPDATE transfer_cases SET status=$4,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, transferID, nextStatus)
	if err != nil {
		return Assessment{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, transferID, actor, "transfer_assessed",
		map[string]interface{}{"assessment_id": assessment.ID, "outcome": assessment.Outcome,
			"ready_for_review": assessment.ReadyForReview, "auto_approved": false,
			"applied_rules": assessment.RuleSnapshots, "evidence_snapshot": assessment.EvidenceSnapshots,
			"requirements": assessment.Requirements,
			"reasons":      assessment.Reasons}); err != nil {
		return Assessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Assessment{}, err
	}
	return assessment, nil
}

func loadRules(ctx context.Context, tx pgx.Tx, tenantID, organisationID string) ([]Rule, error) {
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,rule_code,jurisdiction_code,applies_to,name,
		version,legal_citation,official_source_url,source_hash,effective_from,effective_to,requirements,
		review_status,source_verified,active,COALESCE(reviewed_by,''),created_by,created_at
		FROM transfer_rules WHERE tenant_id=$1 AND organisation_id=$2 AND active=true
		AND review_status='approved' AND source_verified=true`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Rule, 0)
	for rows.Next() {
		item, scanErr := scanRule(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func loadEvidence(ctx context.Context, tx pgx.Tx, tenantID, organisationID, transferID string) ([]Evidence, error) {
	rows, err := tx.Query(ctx, `SELECT id,transfer_id,evidence_type,COALESCE(jurisdiction_code,''),
		reference,description,content_hash,created_by,created_at FROM transfer_evidence
		WHERE tenant_id=$1 AND organisation_id=$2 AND transfer_id=$3 ORDER BY created_at,id`,
		tenantID, organisationID, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Evidence, 0)
	for rows.Next() {
		var item Evidence
		if err = rows.Scan(&item.ID, &item.TransferID, &item.EvidenceType,
			&item.JurisdictionCode, &item.Reference, &item.Description, &item.ContentHash,
			&item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *PostgresStore) ReviewTransfer(ctx context.Context, tenantID, actor string, input ReviewInput) (Transfer, error) {
	if !oneOf(input.Decision, "approve", "reject") || !bounded(input.Rationale, 1, 4000) || strings.TrimSpace(actor) == "" {
		return Transfer{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Transfer{}, err
	}
	defer tx.Rollback(ctx)
	transfer, err := scanTransfer(tx.QueryRow(ctx, transferSelect+`
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.TransferID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, ErrNotFound
	}
	if err != nil {
		return Transfer{}, err
	}
	if transfer.Status == "approved" || transfer.Status == "rejected" || transfer.Status == "suspended" {
		return Transfer{}, ErrConflict
	}
	var assessmentID, outcome, assessedBy string
	var ready bool
	var snapshotJSON []byte
	err = tx.QueryRow(ctx, `SELECT id,outcome,ready_for_review,assessed_by,rule_snapshots FROM transfer_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND transfer_id=$3
		ORDER BY assessed_at DESC,id DESC LIMIT 1 FOR SHARE`,
		tenantID, input.OrganisationID, input.TransferID).Scan(&assessmentID, &outcome, &ready, &assessedBy, &snapshotJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return Transfer{}, ErrConflict
	}
	if err != nil {
		return Transfer{}, err
	}
	var snapshots []RuleSnapshot
	if err = json.Unmarshal(snapshotJSON, &snapshots); err != nil {
		return Transfer{}, err
	}
	if actor == transfer.CreatedBy || actor == assessedBy {
		return Transfer{}, ErrConflict
	}
	reviewAssessment := Assessment{
		Outcome: outcome, ReadyForReview: ready, AssessedBy: assessedBy,
		RuleSnapshots: snapshots,
	}
	if input.Decision == "approve" {
		if transfer.ParentTransferID != "" {
			var parentStatus string
			err = tx.QueryRow(ctx, `SELECT status FROM transfer_cases
				WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
				tenantID, input.OrganisationID, transfer.ParentTransferID).Scan(&parentStatus)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && parentStatus != "approved") {
				return Transfer{}, ErrConflict
			}
			if err != nil {
				return Transfer{}, err
			}
		}
		var lockedOrgID string
		err = tx.QueryRow(ctx, `SELECT id FROM organisations
			WHERE tenant_id=$1 AND id=$2 FOR SHARE`, tenantID, input.OrganisationID).Scan(&lockedOrgID)
		if err != nil {
			return Transfer{}, err
		}
		rules, loadErr := loadRules(ctx, tx, tenantID, input.OrganisationID)
		if loadErr != nil {
			return Transfer{}, loadErr
		}
		if !ApprovalAllowed(transfer, reviewAssessment, rules, actor, time.Now().UTC()) {
			return Transfer{}, ErrConflict
		}
	}
	nextStatus := "rejected"
	dbDecision := "rejected"
	if input.Decision == "approve" {
		nextStatus = "approved"
		dbDecision = "approved"
	}
	_, err = tx.Exec(ctx, `INSERT INTO transfer_reviews
		(id,tenant_id,organisation_id,transfer_id,assessment_id,decision,reviewer_subject,rationale)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		uuid.NewString(), tenantID, input.OrganisationID, input.TransferID, assessmentID,
		dbDecision, actor, input.Rationale)
	if err != nil {
		return Transfer{}, err
	}
	transfer, err = scanTransfer(tx.QueryRow(ctx, `UPDATE transfer_cases SET status=$4,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,organisation_id,COALESCE(parent_transfer_id::text,''),source_jurisdiction,destination_jurisdiction,
		data_categories,purpose,recipient,recipient_role,data_location,estimated_data_subjects,
		sensitive_data_subjects,china_cumulative_non_sensitive_subjects_ytd,china_cumulative_sensitive_subjects_ytd,
		china_counting_period_start,china_exemption_basis,important_data,critical_infrastructure_operator,
		status,created_at,updated_at,created_by`,
		tenantID, input.OrganisationID, input.TransferID, nextStatus))
	if err != nil {
		return Transfer{}, err
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, input.TransferID, actor,
		"transfer_"+input.Decision, map[string]interface{}{
			"assessment_id": assessmentID, "decision": input.Decision,
			"rationale": input.Rationale,
		}); err != nil {
		return Transfer{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Transfer{}, err
	}
	return transfer, nil
}

func (s *PostgresStore) ListAssessments(ctx context.Context, tenantID, organisationID, transferID string) ([]Assessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = ensureTransferExists(ctx, tx, tenantID, organisationID, transferID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,transfer_id,outcome,ready_for_review,rule_snapshots,
		evidence_snapshot,requirement_results,reasons,auto_approved,assessed_by,assessed_at
		FROM transfer_assessments WHERE tenant_id=$1 AND organisation_id=$2 AND transfer_id=$3
		ORDER BY assessed_at,id`, tenantID, organisationID, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Assessment, 0)
	for rows.Next() {
		var item Assessment
		var snapshots, evidenceSnapshot, requirements, reasons []byte
		if err = rows.Scan(&item.ID, &item.TransferID, &item.Outcome, &item.ReadyForReview,
			&snapshots, &evidenceSnapshot, &requirements, &reasons,
			&item.AutoApproved, &item.AssessedBy, &item.AssessedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(snapshots, &item.RuleSnapshots); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(evidenceSnapshot, &item.EvidenceSnapshots); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(requirements, &item.Requirements); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(reasons, &item.Reasons); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvents(ctx context.Context, tenantID, organisationID, transferID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if err = ensureTransferExists(ctx, tx, tenantID, organisationID, transferID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,transfer_id,COALESCE(rule_id::text,''),event_type,actor,occurred_at,details
		FROM transfer_events WHERE tenant_id=$1 AND organisation_id=$2 AND transfer_id=$3
		ORDER BY occurred_at,id`, tenantID, organisationID, transferID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var details []byte
		if err = rows.Scan(&item.ID, &item.TransferID, &item.RuleID, &item.EventType, &item.Actor,
			&item.OccurredAt, &details); err != nil {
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

func (s *PostgresStore) ListRuleEvents(ctx context.Context, tenantID, organisationID, ruleID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM transfer_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3)`,
		tenantID, organisationID, ruleID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := tx.Query(ctx, `SELECT id,COALESCE(transfer_id::text,''),rule_id,event_type,actor,occurred_at,details
		FROM transfer_events WHERE tenant_id=$1 AND organisation_id=$2 AND rule_id=$3
		ORDER BY occurred_at,id`, tenantID, organisationID, ruleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var details []byte
		if err = rows.Scan(&item.ID, &item.TransferID, &item.RuleID, &item.EventType,
			&item.Actor, &item.OccurredAt, &details); err != nil {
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

func ensureTransferExists(ctx context.Context, tx pgx.Tx, tenantID, organisationID, transferID string) error {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM transfer_cases
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3)`,
		tenantID, organisationID, transferID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func invalidateOnwardTransfers(ctx context.Context, tx pgx.Tx, tenantID, organisationID, parentID, actor, reason string) error {
	rows, err := tx.Query(ctx, `WITH RECURSIVE descendants(id) AS (
		SELECT id FROM transfer_cases
		WHERE tenant_id=$1 AND organisation_id=$2 AND parent_transfer_id=$3
		UNION ALL
		SELECT child.id FROM transfer_cases child
		JOIN descendants parent ON child.parent_transfer_id=parent.id
		WHERE child.tenant_id=$1 AND child.organisation_id=$2
	), invalidated AS (
		UPDATE transfer_cases SET status='pending_assessment',updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id IN (SELECT id FROM descendants)
		AND status IN ('approved','pending_review')
		RETURNING id
	)
	SELECT id FROM invalidated`, tenantID, organisationID, parentID)
	if err != nil {
		return err
	}
	transferIDs := make([]string, 0)
	for rows.Next() {
		var transferID string
		if err = rows.Scan(&transferID); err != nil {
			rows.Close()
			return err
		}
		transferIDs = append(transferIDs, transferID)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, transferID := range transferIDs {
		if err = insertEvent(ctx, tx, tenantID, organisationID, transferID, actor,
			"onward_reassessment_required", map[string]interface{}{
				"parent_transfer_id": parentID, "reason": reason,
			}); err != nil {
			return err
		}
	}
	return nil
}

func insertEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, transferID, actor, eventType string, details map[string]interface{}) error {
	ruleID := ""
	if transferID == "" {
		var ok bool
		ruleID, ok = details["rule_id"].(string)
		if !ok || ruleID == "" {
			return ErrInvalidInput
		}
	}
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO transfer_events
		(id,tenant_id,organisation_id,transfer_id,rule_id,event_type,actor,details)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,$7,$8::jsonb)`,
		uuid.NewString(), tenantID, organisationID, transferID, ruleID, eventType, actor, payload)
	return err
}
