package retention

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

func (s *PostgresStore) ListPolicies(ctx context.Context, tenantID, organisationID string) ([]Policy, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,policy_code,version,name,description,
		status,active,created_by,COALESCE(reviewed_by,''),created_at
		FROM retention_policies
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY policy_code,version DESC`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	policies := make([]Policy, 0)
	for rows.Next() {
		var policy Policy
		if err = rows.Scan(&policy.ID, &policy.OrganisationID, &policy.PolicyCode, &policy.Version,
			&policy.Name, &policy.Description, &policy.Status, &policy.Active, &policy.CreatedBy,
			&policy.ReviewedBy, &policy.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		policy.Rules = []Rule{}
		policies = append(policies, policy)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for index := range policies {
		ruleRows, queryErr := tx.Query(ctx, `SELECT r.id,r.policy_id,p.policy_code,p.version,r.purpose_id,
			COALESCE(r.asset_id::text,''),COALESCE(r.asset_type,''),r.jurisdiction_code,
			r.retention_amount,r.retention_unit,r.clock_start,r.timezone,r.mandatory,
			r.legal_citation,r.official_source_url,r.effective_from,r.effective_to,p.status,p.active,r.created_at
			FROM retention_policy_rules r
			JOIN retention_policies p ON p.tenant_id=r.tenant_id
			 AND p.organisation_id=r.organisation_id AND p.id=r.policy_id
			WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.policy_id=$3
			ORDER BY r.jurisdiction_code,r.purpose_id,r.created_at`,
			tenantID, organisationID, policies[index].ID)
		if queryErr != nil {
			return nil, queryErr
		}
		for ruleRows.Next() {
			rule, scanErr := scanRule(ruleRows)
			if scanErr != nil {
				ruleRows.Close()
				return nil, scanErr
			}
			policies[index].Rules = append(policies[index].Rules, rule)
		}
		ruleRows.Close()
		if err = ruleRows.Err(); err != nil {
			return nil, err
		}
	}
	return policies, tx.Commit(ctx)
}

func scanRule(row interface{ Scan(...any) error }) (Rule, error) {
	var rule Rule
	err := row.Scan(&rule.ID, &rule.PolicyID, &rule.PolicyCode, &rule.PolicyVersion,
		&rule.PurposeID, &rule.AssetID, &rule.AssetType, &rule.JurisdictionCode,
		&rule.RetentionAmount, &rule.RetentionUnit, &rule.ClockStart, &rule.Timezone,
		&rule.Mandatory, &rule.LegalCitation, &rule.OfficialSourceURL,
		&rule.EffectiveFrom, &rule.EffectiveTo, &rule.ReviewStatus, &rule.Active, &rule.CreatedAt)
	return rule, err
}

func (s *PostgresStore) CreatePolicy(ctx context.Context, tenantID, actor string, input PolicyInput) (Policy, error) {
	if err := ValidatePolicy(input); err != nil {
		return Policy{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Policy{}, errors.New("policy creator is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	policy := Policy{
		ID: uuid.NewString(), OrganisationID: input.OrganisationID, PolicyCode: input.PolicyCode,
		Version: input.Version, Name: input.Name, Description: input.Description,
		Status: "draft", CreatedBy: actor, CreatedAt: time.Now().UTC(), Rules: make([]Rule, 0, len(input.Rules)),
	}
	err = tx.QueryRow(ctx, `INSERT INTO retention_policies
		(id,tenant_id,organisation_id,policy_code,version,name,description,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING created_at`, policy.ID, tenantID, policy.OrganisationID, policy.PolicyCode,
		policy.Version, policy.Name, policy.Description, actor).Scan(&policy.CreatedAt)
	if err != nil {
		return Policy{}, err
	}
	for _, ruleInput := range input.Rules {
		rule, insertErr := insertRule(ctx, tx, tenantID, policy, ruleInput)
		if insertErr != nil {
			return Policy{}, insertErr
		}
		policy.Rules = append(policy.Rules, rule)
	}
	if err = addEvent(ctx, tx, tenantID, policy.OrganisationID, "", "policy", policy.ID,
		"created", actor, map[string]interface{}{"policy_code": policy.PolicyCode, "version": policy.Version}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func insertRule(ctx context.Context, tx pgx.Tx, tenantID string, policy Policy, input RuleInput) (Rule, error) {
	if err := ValidateRule(input); err != nil {
		return Rule{}, err
	}
	rule := Rule{
		ID: uuid.NewString(), PolicyID: policy.ID, PolicyCode: policy.PolicyCode, PolicyVersion: policy.Version,
		PurposeID: input.PurposeID, AssetID: input.AssetID, AssetType: input.AssetType,
		JurisdictionCode: input.JurisdictionCode, RetentionAmount: input.RetentionAmount,
		RetentionUnit: input.RetentionUnit, ClockStart: input.ClockStart, Timezone: input.Timezone,
		Mandatory: input.Mandatory, LegalCitation: input.LegalCitation,
		OfficialSourceURL: input.OfficialSourceURL, EffectiveFrom: input.EffectiveFrom,
		EffectiveTo: input.EffectiveTo, ReviewStatus: "draft", CreatedAt: time.Now().UTC(),
	}
	err := tx.QueryRow(ctx, `INSERT INTO retention_policy_rules
		(id,tenant_id,organisation_id,policy_id,purpose_id,asset_id,asset_type,jurisdiction_code,
		 retention_amount,retention_unit,clock_start,timezone,mandatory,legal_citation,
		 official_source_url,effective_from,effective_to)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		RETURNING created_at`, rule.ID, tenantID, policy.OrganisationID, policy.ID,
		rule.PurposeID, nullIfEmpty(rule.AssetID), nullIfEmpty(rule.AssetType), rule.JurisdictionCode,
		rule.RetentionAmount, rule.RetentionUnit, rule.ClockStart, rule.Timezone, rule.Mandatory,
		rule.LegalCitation, rule.OfficialSourceURL, rule.EffectiveFrom, rule.EffectiveTo).
		Scan(&rule.CreatedAt)
	return rule, err
}

func (s *PostgresStore) ReviewPolicy(ctx context.Context, tenantID, policyID, actor, decision, comments string) (Policy, error) {
	if strings.TrimSpace(actor) == "" || len(comments) > 4000 {
		return Policy{}, errors.New("review actor is required and comments must be at most 4000 characters")
	}
	if decision != "submit" && decision != "approve" && decision != "reject" {
		return Policy{}, errors.New("policy decision must be submit, approve, or reject")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	var policy Policy
	var allowed string
	switch decision {
	case "submit":
		allowed = "draft"
		policy.Status = "submitted"
	case "approve":
		allowed = "submitted"
		policy.Status = "approved"
		policy.ReviewedBy = actor
	case "reject":
		allowed = "submitted"
		policy.Status = "rejected"
		policy.ReviewedBy = actor
	}
	err = tx.QueryRow(ctx, `UPDATE retention_policies SET status=$1,
		reviewed_by=CASE WHEN $1 IN ('approved','rejected') THEN $2 ELSE reviewed_by END,
		reviewed_at=CASE WHEN $1 IN ('approved','rejected') THEN NOW() ELSE reviewed_at END,
		updated_at=NOW()
		WHERE tenant_id=$3 AND id=$4 AND status=$5
		  AND ($1='submitted' OR created_by<>$2)
		RETURNING id,organisation_id,policy_code,version,name,description,status,active,
		 created_by,COALESCE(reviewed_by,''),created_at`,
		policy.Status, actor, tenantID, policyID, allowed).Scan(&policy.ID, &policy.OrganisationID,
		&policy.PolicyCode, &policy.Version, &policy.Name, &policy.Description, &policy.Status,
		&policy.Active, &policy.CreatedBy, &policy.ReviewedBy, &policy.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrConflict
	}
	if err != nil {
		return Policy{}, err
	}
	reviewDecision := decision
	if decision == "submit" {
		reviewDecision = "submitted"
	}
	if _, err = tx.Exec(ctx, `INSERT INTO retention_policy_reviews
		(id,tenant_id,organisation_id,policy_id,decision,reviewer_subject,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.NewString(), tenantID, policy.OrganisationID,
		policy.ID, reviewDecision, actor, comments); err != nil {
		return Policy{}, err
	}
	if err = addEvent(ctx, tx, tenantID, policy.OrganisationID, "", "policy", policy.ID,
		"review_"+reviewDecision, actor, map[string]interface{}{"comments": comments}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) ActivatePolicy(ctx context.Context, tenantID, policyID, actor string, active bool) (Policy, error) {
	if strings.TrimSpace(actor) == "" {
		return Policy{}, errors.New("policy activation actor is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	var policyOrganisationID string
	if err = tx.QueryRow(ctx, `SELECT organisation_id FROM retention_policies
		WHERE tenant_id=$1 AND id=$2`, tenantID, policyID).Scan(&policyOrganisationID); errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrNotFound
	} else if err != nil {
		return Policy{}, err
	}
	if err = lockOrganisationLifecycles(ctx, tx, tenantID, policyOrganisationID); err != nil {
		return Policy{}, err
	}
	var policy Policy
	err = tx.QueryRow(ctx, `UPDATE retention_policies p SET active=$1,updated_at=NOW()
		WHERE p.tenant_id=$2 AND p.id=$3 AND (NOT $1 OR (
			p.status='approved' AND EXISTS (
				SELECT 1 FROM retention_policy_rules r
				WHERE r.tenant_id=p.tenant_id AND r.organisation_id=p.organisation_id AND r.policy_id=p.id
			)
		))
		RETURNING p.id,p.organisation_id,p.policy_code,p.version,p.name,p.description,p.status,
		 p.active,p.created_by,COALESCE(p.reviewed_by,''),p.created_at`,
		active, tenantID, policyID).Scan(&policy.ID, &policy.OrganisationID, &policy.PolicyCode,
		&policy.Version, &policy.Name, &policy.Description, &policy.Status, &policy.Active,
		&policy.CreatedBy, &policy.ReviewedBy, &policy.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrConflict
	}
	if err != nil {
		return Policy{}, err
	}
	if err = addEvent(ctx, tx, tenantID, policy.OrganisationID, "", "policy", policy.ID,
		map[bool]string{true: "activated", false: "deactivated"}[active], actor,
		map[string]interface{}{"active": active}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) ListHolds(ctx context.Context, tenantID, organisationID string) ([]Hold, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,hold_code,name,scope,
		COALESCE(asset_id::text,''),COALESCE(record_reference,''),COALESCE(jurisdiction_code,''),
		reason,legal_citation,official_source_url,effective_from,status,created_by,
		COALESCE(approved_by,''),COALESCE(release_requested_by,''),COALESCE(released_by,''),
		release_reason,created_at
		FROM retention_legal_holds WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	holds := make([]Hold, 0)
	for rows.Next() {
		var hold Hold
		if err = rows.Scan(&hold.ID, &hold.OrganisationID, &hold.HoldCode, &hold.Name, &hold.Scope,
			&hold.AssetID, &hold.RecordReference, &hold.JurisdictionCode, &hold.Reason,
			&hold.LegalCitation, &hold.OfficialSourceURL, &hold.EffectiveFrom, &hold.Status,
			&hold.CreatedBy, &hold.ApprovedBy, &hold.ReleaseRequestedBy, &hold.ReleasedBy,
			&hold.ReleaseReason, &hold.CreatedAt); err != nil {
			return nil, err
		}
		holds = append(holds, hold)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return holds, tx.Commit(ctx)
}

func (s *PostgresStore) CreateHold(ctx context.Context, tenantID, actor string, input HoldInput) (Hold, error) {
	if err := ValidateHold(input); err != nil {
		return Hold{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Hold{}, errors.New("hold creator is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Hold{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockHeldLifecycleRows(ctx, tx, tenantID, input); err != nil {
		return Hold{}, err
	}
	var hold Hold
	err = tx.QueryRow(ctx, `INSERT INTO retention_legal_holds
		(id,tenant_id,organisation_id,hold_code,name,scope,asset_id,record_reference,
		 jurisdiction_code,reason,legal_citation,official_source_url,effective_from,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING id,organisation_id,hold_code,name,scope,COALESCE(asset_id::text,''),
		 COALESCE(record_reference,''),COALESCE(jurisdiction_code,''),reason,legal_citation,
		 official_source_url,effective_from,status,created_by,COALESCE(approved_by,''),
		 COALESCE(release_requested_by,''),COALESCE(released_by,''),release_reason,created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.HoldCode, input.Name, input.Scope,
		nullIfEmpty(input.AssetID), nullIfEmpty(input.RecordReference), nullIfEmpty(input.JurisdictionCode),
		input.Reason, input.LegalCitation, input.OfficialSourceURL, input.EffectiveFrom, actor).
		Scan(&hold.ID, &hold.OrganisationID, &hold.HoldCode, &hold.Name, &hold.Scope, &hold.AssetID,
			&hold.RecordReference, &hold.JurisdictionCode, &hold.Reason, &hold.LegalCitation,
			&hold.OfficialSourceURL, &hold.EffectiveFrom, &hold.Status, &hold.CreatedBy,
			&hold.ApprovedBy, &hold.ReleaseRequestedBy, &hold.ReleasedBy, &hold.ReleaseReason,
			&hold.CreatedAt)
	if err != nil {
		return Hold{}, err
	}
	if err = addEvent(ctx, tx, tenantID, hold.OrganisationID, "", "hold", hold.ID,
		"created_pending_review", actor, map[string]interface{}{"scope": hold.Scope}); err != nil {
		return Hold{}, err
	}
	return hold, tx.Commit(ctx)
}

func lockHeldLifecycleRows(ctx context.Context, tx pgx.Tx, tenantID string, input HoldInput) error {
	rows, err := tx.Query(ctx, `SELECT id FROM retention_lifecycle
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='organisation'
		    OR ($3='asset' AND asset_id=$4)
		    OR ($3='record' AND asset_id=$4 AND record_reference=$5))
		  AND ($6='' OR jurisdiction_code=$6)
		ORDER BY id FOR UPDATE`,
		tenantID, input.OrganisationID, input.Scope, nullIfEmpty(input.AssetID),
		nullIfEmpty(input.RecordReference), input.JurisdictionCode)
	if err != nil {
		return err
	}
	for rows.Next() {
		var lifecycleID string
		if err = rows.Scan(&lifecycleID); err != nil {
			rows.Close()
			return err
		}
	}
	rows.Close()
	return rows.Err()
}

func (s *PostgresStore) ReviewHold(ctx context.Context, tenantID, holdID, reviewer, decision, comments string) (Hold, error) {
	if strings.TrimSpace(reviewer) == "" || len(comments) > 4000 {
		return Hold{}, errors.New("hold reviewer is required and comments must be at most 4000 characters")
	}
	if decision != "approve" && decision != "reject" && decision != "approve_release" && decision != "reject_release" {
		return Hold{}, errors.New("invalid legal-hold review decision")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Hold{}, err
	}
	defer tx.Rollback(ctx)
	var holdScope HoldInput
	err = tx.QueryRow(ctx, `SELECT organisation_id,hold_code,scope,
		COALESCE(asset_id::text,''),COALESCE(record_reference,''),COALESCE(jurisdiction_code,'')
		FROM retention_legal_holds WHERE tenant_id=$1 AND id=$2`,
		tenantID, holdID).Scan(&holdScope.OrganisationID, &holdScope.HoldCode,
		&holdScope.Scope, &holdScope.AssetID, &holdScope.RecordReference,
		&holdScope.JurisdictionCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrNotFound
	}
	if err != nil {
		return Hold{}, err
	}
	if err = lockHeldLifecycleRows(ctx, tx, tenantID, holdScope); err != nil {
		return Hold{}, err
	}
	var hold Hold
	var nextStatus string
	var reviewDecision string
	switch decision {
	case "approve":
		nextStatus, reviewDecision = "active", "approved"
	case "reject":
		nextStatus, reviewDecision = "rejected", "rejected"
	case "approve_release":
		nextStatus, reviewDecision = "released", "release_approved"
	case "reject_release":
		nextStatus, reviewDecision = "active", "release_rejected"
	}
	expectedStatus := "pending_review"
	if strings.Contains(decision, "release") {
		expectedStatus = "release_pending"
	}
	err = tx.QueryRow(ctx, `UPDATE retention_legal_holds SET status=$1,
		approved_by=CASE WHEN $2='approve' THEN $3 ELSE approved_by END,
		released_by=CASE WHEN $2='approve_release' THEN $3 ELSE released_by END,
		updated_at=NOW()
		WHERE tenant_id=$4 AND id=$5 AND status=$6
		  AND CASE WHEN $2 IN ('approve','reject') THEN created_by<>$3
		           ELSE release_requested_by<>$3 END
		RETURNING id,organisation_id,hold_code,name,scope,COALESCE(asset_id::text,''),
		 COALESCE(record_reference,''),COALESCE(jurisdiction_code,''),reason,legal_citation,
		 official_source_url,effective_from,status,created_by,COALESCE(approved_by,''),
		 COALESCE(release_requested_by,''),COALESCE(released_by,''),release_reason,created_at`,
		nextStatus, decision, reviewer, tenantID, holdID, expectedStatus).
		Scan(&hold.ID, &hold.OrganisationID, &hold.HoldCode, &hold.Name, &hold.Scope,
			&hold.AssetID, &hold.RecordReference, &hold.JurisdictionCode, &hold.Reason,
			&hold.LegalCitation, &hold.OfficialSourceURL, &hold.EffectiveFrom, &hold.Status,
			&hold.CreatedBy, &hold.ApprovedBy, &hold.ReleaseRequestedBy, &hold.ReleasedBy,
			&hold.ReleaseReason, &hold.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrConflict
	}
	if err != nil {
		return Hold{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO retention_hold_reviews
		(id,tenant_id,organisation_id,hold_id,decision,reviewer_subject,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.NewString(), tenantID, hold.OrganisationID,
		hold.ID, reviewDecision, reviewer, comments); err != nil {
		return Hold{}, err
	}
	if err = addEvent(ctx, tx, tenantID, hold.OrganisationID, "", "hold", hold.ID,
		"review_"+reviewDecision, reviewer, map[string]interface{}{"comments": comments}); err != nil {
		return Hold{}, err
	}
	return hold, tx.Commit(ctx)
}

func (s *PostgresStore) RequestHoldRelease(ctx context.Context, tenantID, holdID, organisationID, actor, reason string) (Hold, error) {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" || len(reason) > 4000 {
		return Hold{}, errors.New("release requester and release reason are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Hold{}, err
	}
	defer tx.Rollback(ctx)
	var hold Hold
	err = tx.QueryRow(ctx, `UPDATE retention_legal_holds SET status='release_pending',
		release_requested_by=$1,release_reason=$2,updated_at=NOW()
		WHERE tenant_id=$3 AND organisation_id=$4 AND id=$5 AND status='active'
		RETURNING id,organisation_id,hold_code,name,scope,COALESCE(asset_id::text,''),
		 COALESCE(record_reference,''),COALESCE(jurisdiction_code,''),reason,legal_citation,
		 official_source_url,effective_from,status,created_by,COALESCE(approved_by,''),
		 COALESCE(release_requested_by,''),COALESCE(released_by,''),release_reason,created_at`,
		actor, reason, tenantID, organisationID, holdID).Scan(&hold.ID, &hold.OrganisationID,
		&hold.HoldCode, &hold.Name, &hold.Scope, &hold.AssetID, &hold.RecordReference,
		&hold.JurisdictionCode, &hold.Reason, &hold.LegalCitation, &hold.OfficialSourceURL,
		&hold.EffectiveFrom, &hold.Status, &hold.CreatedBy, &hold.ApprovedBy,
		&hold.ReleaseRequestedBy, &hold.ReleasedBy, &hold.ReleaseReason, &hold.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Hold{}, ErrConflict
	}
	if err != nil {
		return Hold{}, err
	}
	if err = addEvent(ctx, tx, tenantID, hold.OrganisationID, "", "hold", hold.ID,
		"release_requested", actor, map[string]interface{}{"reason": reason}); err != nil {
		return Hold{}, err
	}
	return hold, tx.Commit(ctx)
}

func (s *PostgresStore) CreateSchedule(ctx context.Context, tenantID, actor string, input LifecycleInput) (Lifecycle, error) {
	if err := ValidateLifecycle(input); err != nil {
		return Lifecycle{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Lifecycle{}, errors.New("schedule creator is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Lifecycle{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `SELECT a.asset_type FROM data_inventory_assets a
		JOIN privacy_purposes p ON p.tenant_id=a.tenant_id AND p.organisation_id=a.organisation_id
		WHERE a.tenant_id=$1 AND a.organisation_id=$2 AND a.id=$3
		  AND a.status='active' AND p.id=$4 AND p.active
		  AND (cardinality(p.jurisdiction_codes)=0 OR $5=ANY(p.jurisdiction_codes))`,
		tenantID, input.OrganisationID, input.AssetID, input.PurposeID, input.JurisdictionCode).
		Scan(&input.AssetType)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lifecycle{}, ErrNotFound
	}
	if err != nil {
		return Lifecycle{}, err
	}
	now := time.Now().UTC()
	rules, err := loadRules(ctx, tx, tenantID, input)
	if err != nil {
		return Lifecycle{}, err
	}
	evaluation := EvaluatePolicy(EvaluationContext{Input: input, Rules: rules, AsOf: now})
	missingClockOnly := evaluation.Outcome == "blocked_invalid_rule" &&
		len(evaluation.RuleIDs) > 0 && len(evaluation.Reasons) > 0
	for _, reason := range evaluation.Reasons {
		if !strings.HasPrefix(reason, "missing_clock_start:") &&
			reason != "one or more matching approved rules could not be evaluated" {
			missingClockOnly = false
		}
	}
	if (evaluation.Outcome == "blocked_invalid_rule" && !missingClockOnly) ||
		evaluation.Outcome == "blocked_no_applicable_policy" || len(evaluation.RuleIDs) == 0 {
		return Lifecycle{}, ErrConflict
	}
	ruleIDs := make(map[string]struct{}, len(evaluation.RuleIDs))
	for _, id := range evaluation.RuleIDs {
		ruleIDs[id] = struct{}{}
	}
	ruleSnapshot := make([]Rule, 0, len(evaluation.RuleIDs))
	for _, rule := range rules {
		if _, ok := ruleIDs[rule.ID]; ok && ruleEffectiveInLocation(rule, now) {
			ruleSnapshot = append(ruleSnapshot, rule)
		}
	}
	if len(ruleSnapshot) == 0 {
		return Lifecycle{}, errors.New("retention rules do not have a valid jurisdiction timezone")
	}
	ruleSnapshotJSON, err := json.Marshal(ruleSnapshot)
	if err != nil {
		return Lifecycle{}, err
	}
	var lifecycle Lifecycle
	err = tx.QueryRow(ctx, `INSERT INTO retention_lifecycle
		(id,tenant_id,organisation_id,asset_id,asset_type,purpose_id,jurisdiction_code,record_reference,
		 record_created_at,purpose_ended_at,last_activity_at,scheduled_expiry_at,rule_snapshot,status,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,
		 CASE WHEN $12<=NOW() THEN 'due' ELSE 'active' END,$14)
		RETURNING id,organisation_id,asset_id,asset_type,purpose_id,jurisdiction_code,record_reference,
		 record_created_at,purpose_ended_at,last_activity_at,scheduled_expiry_at,status,created_at,updated_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.AssetID, input.AssetType,
		input.PurposeID, input.JurisdictionCode, input.RecordReference, input.RecordCreatedAt,
		input.PurposeEndedAt, input.LastActivityAt, evaluation.RequiredUntil, ruleSnapshotJSON, actor).
		Scan(&lifecycle.ID, &lifecycle.OrganisationID, &lifecycle.AssetID, &lifecycle.AssetType,
			&lifecycle.PurposeID, &lifecycle.JurisdictionCode, &lifecycle.RecordReference,
			&lifecycle.RecordCreatedAt, &lifecycle.PurposeEndedAt, &lifecycle.LastActivityAt,
			&lifecycle.ScheduledExpiryAt, &lifecycle.Status, &lifecycle.CreatedAt, &lifecycle.UpdatedAt)
	if err != nil {
		return Lifecycle{}, err
	}
	if err = addEvent(ctx, tx, tenantID, lifecycle.OrganisationID, lifecycle.ID,
		"lifecycle", lifecycle.ID, "schedule_created", actor,
		map[string]interface{}{"scheduled_expiry_at": lifecycle.ScheduledExpiryAt, "rule_ids": evaluation.RuleIDs}); err != nil {
		return Lifecycle{}, err
	}
	return lifecycle, tx.Commit(ctx)
}

func (s *PostgresStore) ListSchedules(ctx context.Context, tenantID, organisationID string) ([]Lifecycle, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT l.id,l.organisation_id,l.asset_id,a.name,l.asset_type,l.purpose_id,
		p.purpose_code,l.jurisdiction_code,l.record_reference,l.record_created_at,l.purpose_ended_at,
		l.last_activity_at,l.scheduled_expiry_at,l.status,COALESCE(l.latest_decision_id::text,''),
		l.last_evaluated_at,l.created_at,l.updated_at
		FROM retention_lifecycle l
		JOIN data_inventory_assets a ON a.tenant_id=l.tenant_id AND a.organisation_id=l.organisation_id AND a.id=l.asset_id
		JOIN privacy_purposes p ON p.tenant_id=l.tenant_id AND p.organisation_id=l.organisation_id AND p.id=l.purpose_id
		WHERE l.tenant_id=$1 AND l.organisation_id=$2
		ORDER BY l.scheduled_expiry_at,l.created_at DESC`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]Lifecycle, 0)
	for rows.Next() {
		var lifecycle Lifecycle
		if err = rows.Scan(&lifecycle.ID, &lifecycle.OrganisationID, &lifecycle.AssetID,
			&lifecycle.AssetName, &lifecycle.AssetType, &lifecycle.PurposeID, &lifecycle.PurposeCode,
			&lifecycle.JurisdictionCode, &lifecycle.RecordReference, &lifecycle.RecordCreatedAt,
			&lifecycle.PurposeEndedAt, &lifecycle.LastActivityAt, &lifecycle.ScheduledExpiryAt,
			&lifecycle.Status, &lifecycle.LatestDecisionID, &lifecycle.LastEvaluatedAt,
			&lifecycle.CreatedAt, &lifecycle.UpdatedAt); err != nil {
			return nil, err
		}
		values = append(values, lifecycle)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return values, tx.Commit(ctx)
}

func (s *PostgresStore) RecordLifecycleEvent(ctx context.Context, tenantID, actor string, input LifecycleEventInput) (Lifecycle, error) {
	if strings.TrimSpace(actor) == "" {
		return Lifecycle{}, invalidInput("lifecycle event actor is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Lifecycle{}, err
	}
	defer tx.Rollback(ctx)
	lifecycle, err := loadLifecycle(ctx, tx, tenantID, input.OrganisationID, input.LifecycleID, true)
	if err != nil {
		return Lifecycle{}, err
	}
	if err = ValidateLifecycleEvent(input, lifecycle, time.Now().UTC()); err != nil {
		return Lifecycle{}, err
	}
	err = tx.QueryRow(ctx, `UPDATE retention_lifecycle SET
		record_created_at=CASE WHEN $1='record_created' THEN $2 ELSE record_created_at END,
		purpose_ended_at=CASE WHEN $1='purpose_ended' THEN $2 ELSE purpose_ended_at END,
		last_activity_at=CASE WHEN $1='last_activity' THEN $2 ELSE last_activity_at END,
		updated_at=NOW()
		WHERE tenant_id=$3 AND organisation_id=$4 AND id=$5
		RETURNING id,organisation_id,asset_id,asset_type,purpose_id,jurisdiction_code,
		 record_reference,record_created_at,purpose_ended_at,last_activity_at,
		 scheduled_expiry_at,status,COALESCE(latest_decision_id::text,''),last_evaluated_at,
		 created_at,updated_at`,
		input.Action, input.OccurredAt, tenantID, input.OrganisationID, input.LifecycleID).
		Scan(&lifecycle.ID, &lifecycle.OrganisationID, &lifecycle.AssetID, &lifecycle.AssetType,
			&lifecycle.PurposeID, &lifecycle.JurisdictionCode, &lifecycle.RecordReference,
			&lifecycle.RecordCreatedAt, &lifecycle.PurposeEndedAt, &lifecycle.LastActivityAt,
			&lifecycle.ScheduledExpiryAt, &lifecycle.Status, &lifecycle.LatestDecisionID,
			&lifecycle.LastEvaluatedAt, &lifecycle.CreatedAt, &lifecycle.UpdatedAt)
	if err != nil {
		return Lifecycle{}, err
	}
	if err = addEvent(ctx, tx, tenantID, lifecycle.OrganisationID, lifecycle.ID,
		"lifecycle", lifecycle.ID, input.Action, actor,
		map[string]interface{}{"occurred_at": input.OccurredAt}); err != nil {
		return Lifecycle{}, err
	}
	return lifecycle, tx.Commit(ctx)
}

func (s *PostgresStore) CreateException(ctx context.Context, tenantID, actor string, input ExceptionInput) (RetentionException, error) {
	if strings.TrimSpace(actor) == "" {
		return RetentionException{}, errors.New("exception requester is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RetentionException{}, err
	}
	defer tx.Rollback(ctx)
	var organisationID string
	var scheduledExpiry time.Time
	var hasExpiry bool
	err = tx.QueryRow(ctx, `SELECT organisation_id,COALESCE(scheduled_expiry_at,NOW()),
		scheduled_expiry_at IS NOT NULL
		FROM retention_lifecycle WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.LifecycleID).Scan(&organisationID, &scheduledExpiry, &hasExpiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return RetentionException{}, ErrNotFound
	}
	if err != nil {
		return RetentionException{}, err
	}
	if !hasExpiry {
		return RetentionException{}, ErrConflict
	}
	if err = ValidateException(input, scheduledExpiry, time.Now().UTC()); err != nil {
		return RetentionException{}, err
	}
	var exception RetentionException
	err = tx.QueryRow(ctx, `INSERT INTO retention_exceptions
		(id,tenant_id,organisation_id,lifecycle_id,requested_until,reason,legal_basis,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id,lifecycle_id,requested_until,reason,legal_basis,status,created_by,
		 COALESCE(reviewed_by,''),created_at`,
		uuid.NewString(), tenantID, organisationID, input.LifecycleID, input.RequestedUntil,
		input.Reason, input.LegalBasis, actor).Scan(&exception.ID, &exception.LifecycleID,
		&exception.RequestedUntil, &exception.Reason, &exception.LegalBasis, &exception.Status,
		&exception.CreatedBy, &exception.ReviewedBy, &exception.CreatedAt)
	if err != nil {
		return RetentionException{}, err
	}
	if err = addEvent(ctx, tx, tenantID, organisationID, input.LifecycleID,
		"exception", exception.ID, "created_pending_review", actor,
		map[string]interface{}{"requested_until": exception.RequestedUntil, "reason": exception.Reason}); err != nil {
		return RetentionException{}, err
	}
	return exception, tx.Commit(ctx)
}

func (s *PostgresStore) ListExceptions(ctx context.Context, tenantID, organisationID string) ([]RetentionException, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,lifecycle_id,requested_until,reason,legal_basis,status,
		created_by,COALESCE(reviewed_by,''),created_at
		FROM retention_exceptions
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC LIMIT 1000`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	exceptions := make([]RetentionException, 0)
	for rows.Next() {
		var exception RetentionException
		if err = rows.Scan(&exception.ID, &exception.LifecycleID, &exception.RequestedUntil,
			&exception.Reason, &exception.LegalBasis, &exception.Status, &exception.CreatedBy,
			&exception.ReviewedBy, &exception.CreatedAt); err != nil {
			return nil, err
		}
		exceptions = append(exceptions, exception)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return exceptions, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewException(ctx context.Context, tenantID, exceptionID, reviewer string, approved bool, comments string) (RetentionException, error) {
	if strings.TrimSpace(reviewer) == "" || len(comments) > 4000 {
		return RetentionException{}, errors.New("exception reviewer is required and comments must be at most 4000 characters")
	}
	status := "rejected"
	if approved {
		status = "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RetentionException{}, err
	}
	defer tx.Rollback(ctx)
	var lifecycleID, exceptionOrganisationID string
	err = tx.QueryRow(ctx, `SELECT organisation_id,lifecycle_id FROM retention_exceptions
		WHERE tenant_id=$1 AND id=$2`, tenantID, exceptionID).
		Scan(&exceptionOrganisationID, &lifecycleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RetentionException{}, ErrNotFound
	}
	if err != nil {
		return RetentionException{}, err
	}
	if _, err = loadLifecycle(ctx, tx, tenantID, exceptionOrganisationID, lifecycleID, true); err != nil {
		return RetentionException{}, err
	}
	var exception RetentionException
	organisationID := exceptionOrganisationID
	err = tx.QueryRow(ctx, `UPDATE retention_exceptions SET status=$1,reviewed_by=$2,
		reviewed_at=NOW()
		WHERE tenant_id=$3 AND id=$4 AND status='pending_review' AND created_by<>$2
		RETURNING id,organisation_id,lifecycle_id,requested_until,reason,legal_basis,
		 status,created_by,COALESCE(reviewed_by,''),created_at`,
		status, reviewer, tenantID, exceptionID).Scan(&exception.ID, &organisationID,
		&exception.LifecycleID, &exception.RequestedUntil, &exception.Reason, &exception.LegalBasis,
		&exception.Status, &exception.CreatedBy, &exception.ReviewedBy, &exception.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RetentionException{}, ErrConflict
	}
	if err != nil {
		return RetentionException{}, err
	}
	if err = addEvent(ctx, tx, tenantID, organisationID, exception.LifecycleID,
		"exception", exception.ID, "review_"+status, reviewer,
		map[string]interface{}{"comments": comments}); err != nil {
		return RetentionException{}, err
	}
	return exception, tx.Commit(ctx)
}

func lockOrganisationLifecycles(ctx context.Context, tx pgx.Tx, tenantID, organisationID string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM retention_lifecycle
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY id FOR UPDATE`,
		tenantID, organisationID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var lifecycleID string
		if err = rows.Scan(&lifecycleID); err != nil {
			rows.Close()
			return err
		}
	}
	rows.Close()
	return rows.Err()
}

func (s *PostgresStore) Evaluate(ctx context.Context, tenantID, actor string, input EvaluationInput) (Evaluation, error) {
	if strings.TrimSpace(actor) == "" {
		return Evaluation{}, errors.New("evaluation actor is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Evaluation{}, err
	}
	defer tx.Rollback(ctx)
	result, err := s.EvaluateTx(ctx, tx, tenantID, actor, input)
	if err != nil {
		return Evaluation{}, err
	}
	return result, tx.Commit(ctx)
}

func (s *PostgresStore) EvaluateTx(ctx context.Context, tx pgx.Tx, tenantID, actor string, input EvaluationInput) (Evaluation, error) {
	if strings.TrimSpace(actor) == "" {
		return Evaluation{}, errors.New("evaluation actor is required")
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		return Evaluation{}, err
	}
	lifecycle, err := loadLifecycle(ctx, tx, tenantID, input.OrganisationID, input.LifecycleID, true)
	if err != nil {
		return Evaluation{}, err
	}
	lifecycleInput := LifecycleInput{
		OrganisationID: lifecycle.OrganisationID, AssetID: lifecycle.AssetID, AssetType: lifecycle.AssetType,
		PurposeID: lifecycle.PurposeID, JurisdictionCode: lifecycle.JurisdictionCode,
		RecordReference: lifecycle.RecordReference, RecordCreatedAt: lifecycle.RecordCreatedAt,
		PurposeEndedAt: lifecycle.PurposeEndedAt, LastActivityAt: lifecycle.LastActivityAt,
	}
	now := time.Now().UTC()
	rules, err := loadRules(ctx, tx, tenantID, lifecycleInput)
	if err != nil {
		return Evaluation{}, err
	}
	ruleIndexes := make(map[string]int, len(rules)+len(lifecycle.RuleSnapshot))
	for index := range rules {
		ruleIndexes[rules[index].ID] = index
	}
	for _, rule := range lifecycle.RuleSnapshot {
		if index, exists := ruleIndexes[rule.ID]; exists {
			rules[index].Snapshot = true
			continue
		}
		rule.Snapshot = true
		rules = append(rules, rule)
		ruleIndexes[rule.ID] = len(rules) - 1
	}
	holds, err := loadHolds(ctx, tx, tenantID, lifecycle.OrganisationID)
	if err != nil {
		return Evaluation{}, err
	}
	exceptions, err := loadExceptions(ctx, tx, tenantID, lifecycle.OrganisationID, lifecycle.ID)
	if err != nil {
		return Evaluation{}, err
	}
	result := EvaluatePolicy(EvaluationContext{
		Input: lifecycleInput, Rules: rules, Holds: holds, Exceptions: exceptions, AsOf: now,
	})
	result.ID = uuid.NewString()
	result.LifecycleID = lifecycle.ID
	reasonsJSON, err := json.Marshal(result.Reasons)
	if err != nil {
		return Evaluation{}, err
	}
	policyIDsJSON, err := json.Marshal(result.PolicyIDs)
	if err != nil {
		return Evaluation{}, err
	}
	ruleIDsJSON, err := json.Marshal(result.RuleIDs)
	if err != nil {
		return Evaluation{}, err
	}
	mandatoryIDsJSON, err := json.Marshal(result.MandatoryRuleIDs)
	if err != nil {
		return Evaluation{}, err
	}
	holdIDsJSON, err := json.Marshal(result.BlockingHoldIDs)
	if err != nil {
		return Evaluation{}, err
	}
	pendingExceptionIDsJSON, err := json.Marshal(result.PendingExceptionIDs)
	if err != nil {
		return Evaluation{}, err
	}
	approvedExceptionIDsJSON, err := json.Marshal(result.ApprovedExceptionIDs)
	if err != nil {
		return Evaluation{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO retention_decisions
		(id,tenant_id,organisation_id,lifecycle_id,outcome,deletion_eligible,required_until,
		 policy_ids,rule_ids,mandatory_rule_ids,blocking_hold_ids,pending_exception_ids,
		 approved_exception_ids,reasons,evaluated_by,evaluated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		result.ID, tenantID, lifecycle.OrganisationID, lifecycle.ID, result.Outcome,
		result.DeletionEligible, result.RequiredUntil, policyIDsJSON, ruleIDsJSON,
		mandatoryIDsJSON, holdIDsJSON, pendingExceptionIDsJSON, approvedExceptionIDsJSON,
		reasonsJSON, actor, result.EvaluatedAt)
	if err != nil {
		return Evaluation{}, err
	}
	nextStatus := "active"
	if result.RequiredUntil != nil && !now.Before(*result.RequiredUntil) {
		nextStatus = "due"
	}
	if result.Outcome == "blocked_by_legal_hold" {
		nextStatus = "held"
	} else if result.DeletionEligible {
		nextStatus = "deletion_eligible"
	}
	var expiry interface{}
	if result.RequiredUntil != nil {
		expiry = *result.RequiredUntil
	}
	if _, err = tx.Exec(ctx, `UPDATE retention_lifecycle SET scheduled_expiry_at=COALESCE($1,scheduled_expiry_at),status=$2,
		latest_decision_id=$3,last_evaluated_at=$4,updated_at=NOW()
		WHERE tenant_id=$5 AND organisation_id=$6 AND id=$7`,
		expiry, nextStatus, result.ID, result.EvaluatedAt, tenantID, lifecycle.OrganisationID, lifecycle.ID); err != nil {
		return Evaluation{}, err
	}
	if err = addEvent(ctx, tx, tenantID, lifecycle.OrganisationID, lifecycle.ID,
		"decision", result.ID, "evaluated", actor,
		map[string]interface{}{"outcome": result.Outcome, "deletion_eligible": result.DeletionEligible,
			"required_until": result.RequiredUntil, "reasons": result.Reasons}); err != nil {
		return Evaluation{}, err
	}
	return result, nil
}

func ruleEffectiveInLocation(rule Rule, at time.Time) bool {
	location, err := time.LoadLocation(rule.Timezone)
	if err != nil {
		return false
	}
	localDate := at.In(location).Format("2006-01-02")
	if rule.EffectiveFrom.Format("2006-01-02") > localDate {
		return false
	}
	return rule.EffectiveTo == nil || rule.EffectiveTo.Format("2006-01-02") >= localDate
}

func loadLifecycle(ctx context.Context, tx pgx.Tx, tenantID, organisationID, lifecycleID string, forUpdate bool) (Lifecycle, error) {
	query := `SELECT id,organisation_id,asset_id,asset_type,purpose_id,jurisdiction_code,record_reference,
		record_created_at,purpose_ended_at,last_activity_at,scheduled_expiry_at,rule_snapshot,status,
		COALESCE(latest_decision_id::text,''),last_evaluated_at,created_at,updated_at
		FROM retention_lifecycle WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`
	if forUpdate {
		query += " FOR UPDATE"
	}
	var lifecycle Lifecycle
	var ruleSnapshot []byte
	err := tx.QueryRow(ctx, query, tenantID, organisationID, lifecycleID).
		Scan(&lifecycle.ID, &lifecycle.OrganisationID, &lifecycle.AssetID, &lifecycle.AssetType,
			&lifecycle.PurposeID, &lifecycle.JurisdictionCode, &lifecycle.RecordReference,
			&lifecycle.RecordCreatedAt, &lifecycle.PurposeEndedAt, &lifecycle.LastActivityAt,
			&lifecycle.ScheduledExpiryAt, &ruleSnapshot, &lifecycle.Status, &lifecycle.LatestDecisionID,
			&lifecycle.LastEvaluatedAt, &lifecycle.CreatedAt, &lifecycle.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lifecycle{}, ErrNotFound
	}
	if err == nil {
		if decodeErr := json.Unmarshal(ruleSnapshot, &lifecycle.RuleSnapshot); decodeErr != nil {
			return Lifecycle{}, decodeErr
		}
	}
	return lifecycle, err
}

func loadRules(ctx context.Context, tx pgx.Tx, tenantID string, input LifecycleInput) ([]Rule, error) {
	rows, err := tx.Query(ctx, `SELECT r.id,r.policy_id,p.policy_code,p.version,r.purpose_id,
		COALESCE(r.asset_id::text,''),COALESCE(r.asset_type,''),r.jurisdiction_code,
		r.retention_amount,r.retention_unit,r.clock_start,r.timezone,r.mandatory,
		r.legal_citation,r.official_source_url,r.effective_from,r.effective_to,p.status,p.active,r.created_at
		FROM retention_policy_rules r
		JOIN retention_policies p ON p.tenant_id=r.tenant_id
		 AND p.organisation_id=r.organisation_id AND p.id=r.policy_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.purpose_id=$3
		  AND r.jurisdiction_code=$4 AND p.status='approved' AND p.active
		  AND (r.asset_id IS NULL OR r.asset_id=$5)
		  AND (r.asset_type IS NULL OR r.asset_type=$6)
		ORDER BY r.effective_from DESC,r.created_at DESC`,
		tenantID, input.OrganisationID, input.PurposeID, input.JurisdictionCode,
		input.AssetID, input.AssetType)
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
	return rules, rows.Err()
}

func loadHolds(ctx context.Context, tx pgx.Tx, tenantID, organisationID string) ([]Hold, error) {
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,hold_code,name,scope,
		COALESCE(asset_id::text,''),COALESCE(record_reference,''),COALESCE(jurisdiction_code,''),
		reason,legal_citation,official_source_url,effective_from,status,created_by,
		COALESCE(approved_by,''),COALESCE(release_requested_by,''),COALESCE(released_by,''),
		release_reason,created_at
		FROM retention_legal_holds
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND status IN ('pending_review','active','release_pending')`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	holds := make([]Hold, 0)
	for rows.Next() {
		var hold Hold
		if err = rows.Scan(&hold.ID, &hold.OrganisationID, &hold.HoldCode, &hold.Name, &hold.Scope,
			&hold.AssetID, &hold.RecordReference, &hold.JurisdictionCode, &hold.Reason,
			&hold.LegalCitation, &hold.OfficialSourceURL, &hold.EffectiveFrom, &hold.Status,
			&hold.CreatedBy, &hold.ApprovedBy, &hold.ReleaseRequestedBy, &hold.ReleasedBy,
			&hold.ReleaseReason, &hold.CreatedAt); err != nil {
			return nil, err
		}
		holds = append(holds, hold)
	}
	return holds, rows.Err()
}

func loadExceptions(ctx context.Context, tx pgx.Tx, tenantID, organisationID, lifecycleID string) ([]RetentionException, error) {
	rows, err := tx.Query(ctx, `SELECT id,lifecycle_id,requested_until,reason,legal_basis,status,
		created_by,COALESCE(reviewed_by,''),created_at
		FROM retention_exceptions
		WHERE tenant_id=$1 AND organisation_id=$2 AND lifecycle_id=$3
		  AND status IN ('pending_review','approved')`,
		tenantID, organisationID, lifecycleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	exceptions := make([]RetentionException, 0)
	for rows.Next() {
		var exception RetentionException
		if err = rows.Scan(&exception.ID, &exception.LifecycleID, &exception.RequestedUntil,
			&exception.Reason, &exception.LegalBasis, &exception.Status, &exception.CreatedBy,
			&exception.ReviewedBy, &exception.CreatedAt); err != nil {
			return nil, err
		}
		exceptions = append(exceptions, exception)
	}
	return exceptions, rows.Err()
}

func (s *PostgresStore) ProcessExpiryNotifications(ctx context.Context, tenantID, organisationID, actor string, days int) ([]Notification, error) {
	if strings.TrimSpace(actor) == "" {
		return nil, errors.New("notification processor actor is required")
	}
	if err := ValidateNotificationWindow(days); err != nil {
		return nil, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	now := time.Now().UTC()
	windowEnd := now.AddDate(0, 0, days)
	rows, err := tx.Query(ctx, `SELECT id,scheduled_expiry_at
		FROM retention_lifecycle
		WHERE tenant_id=$1 AND organisation_id=$2 AND scheduled_expiry_at<=$3
		  AND scheduled_expiry_at IS NOT NULL
		ORDER BY scheduled_expiry_at`,
		tenantID, organisationID, windowEnd)
	if err != nil {
		return nil, err
	}
	type scheduled struct {
		id     string
		expiry time.Time
	}
	items := make([]scheduled, 0)
	for rows.Next() {
		var item scheduled
		if err = rows.Scan(&item.id, &item.expiry); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	notifications := make([]Notification, 0)
	for _, item := range items {
		notificationType := "expiry_approaching"
		message := "A retention schedule is approaching its configured expiry; evaluate it before any deletion."
		if !item.expiry.After(now) {
			notificationType = "retention_due"
			message = "A retention schedule is due for review; re-evaluate all rules and legal holds before any deletion."
		}
		var notification Notification
		err = tx.QueryRow(ctx, `INSERT INTO retention_notifications
			(id,tenant_id,organisation_id,lifecycle_id,notification_type,message,expiry_date)
			VALUES ($1,$2,$3,$4,$5,$6,$7::date)
			ON CONFLICT (tenant_id,organisation_id,lifecycle_id,notification_type,expiry_date) DO NOTHING
			RETURNING id,lifecycle_id,notification_type,message,expiry_date,created_at`,
			uuid.NewString(), tenantID, organisationID, item.id, notificationType, message,
			item.expiry.Format("2006-01-02")).Scan(&notification.ID, &notification.LifecycleID,
			&notification.NotificationType, &notification.Message, &notification.ExpiryDate,
			&notification.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		notifications = append(notifications, notification)
		if err = addEvent(ctx, tx, tenantID, organisationID, notification.LifecycleID,
			"notification", notification.ID, "created", actor,
			map[string]interface{}{"notification_type": notification.NotificationType}); err != nil {
			return nil, err
		}
	}
	return notifications, tx.Commit(ctx)
}

func (s *PostgresStore) ListNotifications(ctx context.Context, tenantID, organisationID string) ([]Notification, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,lifecycle_id,notification_type,message,expiry_date,created_at
		FROM retention_notifications WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC LIMIT 1000`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Notification, 0)
	for rows.Next() {
		var notification Notification
		if err = rows.Scan(&notification.ID, &notification.LifecycleID, &notification.NotificationType,
			&notification.Message, &notification.ExpiryDate, &notification.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, notification)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListHistory(ctx context.Context, tenantID, organisationID, targetID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,COALESCE(lifecycle_id::text,''),target_type,target_id,
		action,actor_subject,details,created_at
		FROM retention_events
		WHERE tenant_id=$1 AND organisation_id=$2 AND target_id=$3::uuid
		ORDER BY created_at,id`, tenantID, organisationID, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		var details []byte
		if err = rows.Scan(&event.ID, &event.LifecycleID, &event.TargetType, &event.TargetID,
			&event.Action, &event.Actor, &details, &event.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(details, &event.Details); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return events, tx.Commit(ctx)
}

func (s *PostgresStore) Report(ctx context.Context, tenantID, organisationID string) (Report, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback(ctx)
	var report Report
	err = tx.QueryRow(ctx, `SELECT COUNT(*),
		COUNT(*) FILTER (WHERE l.scheduled_expiry_at<=NOW()),
		COUNT(*) FILTER (WHERE EXISTS (
			SELECT 1 FROM retention_legal_holds h
			WHERE h.tenant_id=l.tenant_id AND h.organisation_id=l.organisation_id
			  AND h.status IN ('pending_review','active','release_pending')
			  AND h.effective_from<=NOW()
			  AND (h.jurisdiction_code IS NULL OR h.jurisdiction_code=l.jurisdiction_code)
			  AND (h.scope='organisation' OR (h.scope='asset' AND h.asset_id=l.asset_id)
			    OR (h.scope='record' AND h.asset_id=l.asset_id AND h.record_reference=l.record_reference))
		)),
		COUNT(*) FILTER (WHERE d.deletion_eligible
			AND NOT EXISTS (
				SELECT 1 FROM retention_legal_holds h
				WHERE h.tenant_id=l.tenant_id AND h.organisation_id=l.organisation_id
				  AND h.status IN ('pending_review','active','release_pending')
				  AND h.effective_from<=NOW()
				  AND (h.jurisdiction_code IS NULL OR h.jurisdiction_code=l.jurisdiction_code)
				  AND (h.scope='organisation' OR (h.scope='asset' AND h.asset_id=l.asset_id)
				    OR (h.scope='record' AND h.asset_id=l.asset_id AND h.record_reference=l.record_reference))
			))
		FROM retention_lifecycle l
		LEFT JOIN retention_decisions d ON d.tenant_id=l.tenant_id
		 AND d.organisation_id=l.organisation_id AND d.id=l.latest_decision_id
		WHERE l.tenant_id=$1 AND l.organisation_id=$2`,
		tenantID, organisationID).Scan(&report.ScheduledCount, &report.DueCount,
		&report.HeldCount, &report.DeletionEligibleCount)
	if err != nil {
		return Report{}, err
	}
	report.DecisionOutcomes = map[string]int64{}
	rows, err := tx.Query(ctx, `SELECT d.outcome,COUNT(*)
		FROM retention_lifecycle l
		JOIN retention_decisions d ON d.tenant_id=l.tenant_id
		 AND d.organisation_id=l.organisation_id AND d.id=l.latest_decision_id
		WHERE l.tenant_id=$1 AND l.organisation_id=$2
		GROUP BY d.outcome`, tenantID, organisationID)
	if err != nil {
		return Report{}, err
	}
	for rows.Next() {
		var outcome string
		var count int64
		if err = rows.Scan(&outcome, &count); err != nil {
			rows.Close()
			return Report{}, err
		}
		report.DecisionOutcomes[outcome] = count
		if outcome == "blocked_no_applicable_policy" || outcome == "blocked_invalid_rule" {
			report.PolicyMissingCount += count
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return Report{}, err
	}
	return report, tx.Commit(ctx)
}

func addEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, lifecycleID, targetType, targetID, action, actor string, details map[string]interface{}) error {
	if strings.TrimSpace(actor) == "" {
		return errors.New("retention event actor is required")
	}
	if details == nil {
		details = map[string]interface{}{}
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO retention_events
		(id,tenant_id,organisation_id,lifecycle_id,target_type,target_id,action,actor_subject,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		uuid.NewString(), tenantID, organisationID, nullIfEmpty(lifecycleID),
		targetType, targetID, action, actor, encoded)
	return err
}

func nullIfEmpty(value string) interface{} {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

var _ Store = (*PostgresStore)(nil)
