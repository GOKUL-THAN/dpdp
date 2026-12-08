package policy

import (
	"context"
	"encoding/json"
	"errors"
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
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func (s *PostgresStore) ListRules(ctx context.Context, jurisdictionCode, industryCode string) ([]RuleVersion, error) {
	query := `SELECT id,rule_key,COALESCE(jurisdiction_code,''),COALESCE(industry_code,''),version_label,
	                 effective_from,effective_to,priority,COALESCE(conflict_key,''),applicability_conditions,
	                 exemptions,legal_exceptions,dependencies,technical_expression,obligation_template,
	                 COALESCE(enforcement_action,''),COALESCE(legal_interpretation,''),policy_as_code,
	                 COALESCE(policy_document_url,''),source_urls,review_status,COALESCE(reviewed_by,''),
	                 status,COALESCE(superseded_by,'')
	          FROM policy_rule_versions WHERE 1=1`
	args := []interface{}{}
	if jurisdictionCode != "" {
		query += ` AND (jurisdiction_code=$1 OR jurisdiction_code IS NULL)`
		args = append(args, jurisdictionCode)
	}
	if industryCode != "" {
		query += ` AND (industry_code=$` + strconvI(len(args)+1) + ` OR industry_code IS NULL)`
		args = append(args, industryCode)
	}
	query += ` ORDER BY priority DESC,effective_from DESC`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rules []RuleVersion
	for rows.Next() {
		var rule RuleVersion
		if err := rows.Scan(&rule.ID, &rule.RuleKey, &rule.JurisdictionCode, &rule.IndustryCode,
			&rule.VersionLabel, &rule.EffectiveFrom, &rule.EffectiveTo, &rule.Priority,
			&rule.ConflictKey, &rule.ApplicabilityConditions, &rule.Exemptions,
			&rule.LegalExceptions, &rule.Dependencies, &rule.TechnicalExpression,
			&rule.ObligationTemplate, &rule.EnforcementAction, &rule.LegalInterpretation,
			&rule.PolicyAsCode, &rule.PolicyDocumentURL, &rule.SourceURLs,
			&rule.ReviewStatus, &rule.ReviewedBy, &rule.Status, &rule.SupersededBy); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

func strconvI(value int) string {
	if value == 1 {
		return "1"
	}
	if value == 2 {
		return "2"
	}
	return "3"
}

func (s *PostgresStore) CreateRule(ctx context.Context, rule RuleVersion) (RuleVersion, error) {
	rule.ID = uuid.NewString()
	conditions, _ := json.Marshal(rule.ApplicabilityConditions)
	exemptions, _ := json.Marshal(rule.Exemptions)
	exceptions, _ := json.Marshal(rule.LegalExceptions)
	technical, _ := json.Marshal(rule.TechnicalExpression)
	obligation, _ := json.Marshal(rule.ObligationTemplate)
	policyCode, _ := json.Marshal(rule.PolicyAsCode)
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO policy_rule_versions
		    (id,rule_key,jurisdiction_code,industry_code,version_label,effective_from,effective_to,
		     priority,conflict_key,applicability_conditions,exemptions,legal_exceptions,dependencies,
		     technical_expression,obligation_template,enforcement_action,legal_interpretation,
		     policy_as_code,policy_document_url,source_urls,review_status,status)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,
		        $14,$15,NULLIF($16,''),NULLIF($17,''),$18,NULLIF($19,''),$20,'draft','draft')
		RETURNING id,rule_key,COALESCE(jurisdiction_code,''),COALESCE(industry_code,''),version_label,
		          effective_from,effective_to,priority,COALESCE(conflict_key,''),applicability_conditions,
		          exemptions,legal_exceptions,dependencies,technical_expression,obligation_template,
		          COALESCE(enforcement_action,''),COALESCE(legal_interpretation,''),policy_as_code,
		          COALESCE(policy_document_url,''),source_urls,review_status,COALESCE(reviewed_by,''),
		          status,COALESCE(superseded_by,'')`,
		rule.ID, rule.RuleKey, rule.JurisdictionCode, rule.IndustryCode, rule.VersionLabel,
		rule.EffectiveFrom, rule.EffectiveTo, rule.Priority, rule.ConflictKey, conditions,
		exemptions, exceptions, rule.Dependencies, technical, obligation,
		rule.EnforcementAction, rule.LegalInterpretation, policyCode,
		rule.PolicyDocumentURL, rule.SourceURLs).
		Scan(&rule.ID, &rule.RuleKey, &rule.JurisdictionCode, &rule.IndustryCode,
			&rule.VersionLabel, &rule.EffectiveFrom, &rule.EffectiveTo, &rule.Priority,
			&rule.ConflictKey, &rule.ApplicabilityConditions, &rule.Exemptions,
			&rule.LegalExceptions, &rule.Dependencies, &rule.TechnicalExpression,
			&rule.ObligationTemplate, &rule.EnforcementAction, &rule.LegalInterpretation,
			&rule.PolicyAsCode, &rule.PolicyDocumentURL, &rule.SourceURLs,
			&rule.ReviewStatus, &rule.ReviewedBy, &rule.Status, &rule.SupersededBy)
	return rule, err
}

func (s *PostgresStore) ApproveRule(ctx context.Context, ruleID, reviewer, rationale string) error {
	_, err := s.Pool.Exec(ctx, `
		UPDATE policy_rule_versions
		SET review_status='approved',reviewed_by=$2,reviewed_at=NOW(),updated_at=NOW()
		WHERE id=$1`, ruleID, reviewer)
	return err
}

func (s *PostgresStore) ActivateRule(ctx context.Context, ruleID string) (RuleVersion, error) {
	var rule RuleVersion
	err := s.Pool.QueryRow(ctx, `
		UPDATE policy_rule_versions SET status='active',updated_at=NOW()
		WHERE id=$1
		RETURNING id,rule_key,COALESCE(jurisdiction_code,''),COALESCE(industry_code,''),version_label,
		          effective_from,effective_to,priority,COALESCE(conflict_key,''),applicability_conditions,
		          exemptions,legal_exceptions,dependencies,technical_expression,obligation_template,
		          COALESCE(enforcement_action,''),COALESCE(legal_interpretation,''),policy_as_code,
		          COALESCE(policy_document_url,''),source_urls,review_status,COALESCE(reviewed_by,''),
		          status,COALESCE(superseded_by,'')`, ruleID).
		Scan(&rule.ID, &rule.RuleKey, &rule.JurisdictionCode, &rule.IndustryCode,
			&rule.VersionLabel, &rule.EffectiveFrom, &rule.EffectiveTo, &rule.Priority,
			&rule.ConflictKey, &rule.ApplicabilityConditions, &rule.Exemptions,
			&rule.LegalExceptions, &rule.Dependencies, &rule.TechnicalExpression,
			&rule.ObligationTemplate, &rule.EnforcementAction, &rule.LegalInterpretation,
			&rule.PolicyAsCode, &rule.PolicyDocumentURL, &rule.SourceURLs,
			&rule.ReviewStatus, &rule.ReviewedBy, &rule.Status, &rule.SupersededBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return RuleVersion{}, ErrNotFound
	}
	return rule, err
}

func (s *PostgresStore) RollbackRule(ctx context.Context, ruleKey, fromVersionID, toVersionID, reason, approvedBy string) (RuleVersion, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return RuleVersion{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `UPDATE policy_rule_versions SET status='superseded',updated_at=NOW()
	                       WHERE id=$1 OR (rule_key=$2 AND status='active')`, fromVersionID, ruleKey)
	if err != nil {
		return RuleVersion{}, err
	}
	var rule RuleVersion
	err = tx.QueryRow(ctx, `
		UPDATE policy_rule_versions SET status='active',superseded_by=$2,updated_at=NOW()
		WHERE id=$1 AND review_status='approved'
		RETURNING id,rule_key,COALESCE(jurisdiction_code,''),COALESCE(industry_code,''),version_label,
		          effective_from,effective_to,priority,COALESCE(conflict_key,''),applicability_conditions,
		          exemptions,legal_exceptions,dependencies,technical_expression,obligation_template,
		          COALESCE(enforcement_action,''),COALESCE(legal_interpretation,''),policy_as_code,
		          COALESCE(policy_document_url,''),source_urls,review_status,COALESCE(reviewed_by,''),
		          status,COALESCE(superseded_by,'')`, toVersionID, fromVersionID).
		Scan(&rule.ID, &rule.RuleKey, &rule.JurisdictionCode, &rule.IndustryCode,
			&rule.VersionLabel, &rule.EffectiveFrom, &rule.EffectiveTo, &rule.Priority,
			&rule.ConflictKey, &rule.ApplicabilityConditions, &rule.Exemptions,
			&rule.LegalExceptions, &rule.Dependencies, &rule.TechnicalExpression,
			&rule.ObligationTemplate, &rule.EnforcementAction, &rule.LegalInterpretation,
			&rule.PolicyAsCode, &rule.PolicyDocumentURL, &rule.SourceURLs,
			&rule.ReviewStatus, &rule.ReviewedBy, &rule.Status, &rule.SupersededBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return RuleVersion{}, ErrApprovalRequired
	}
	if err != nil {
		return RuleVersion{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO policy_rule_rollbacks (id,rule_key,from_version_id,to_version_id,reason,approved_by,approved_at)
		VALUES ($1,$2,$3,$4,$5,$6,NOW())`,
		uuid.NewString(), ruleKey, fromVersionID, toVersionID, reason, approvedBy)
	if err != nil {
		return RuleVersion{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return RuleVersion{}, err
	}
	return rule, nil
}

func (s *PostgresStore) CreateTest(ctx context.Context, test RuleTest) (RuleTest, error) {
	test.ID = uuid.NewString()
	input, _ := json.Marshal(test.Input)
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO policy_rule_tests (id,rule_id,name,input,expected_outcome,expected_obligation_key,active)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),true)
		RETURNING id,rule_id,name,input,expected_outcome,COALESCE(expected_obligation_key,''),active`,
		test.ID, test.RuleID, test.Name, input, test.ExpectedOutcome, test.ExpectedObligationKey).
		Scan(&test.ID, &test.RuleID, &test.Name, &test.Input, &test.ExpectedOutcome,
			&test.ExpectedObligationKey, &test.Active)
	return test, err
}

func (s *PostgresStore) ListTests(ctx context.Context, ruleID string) ([]RuleTest, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id,rule_id,name,input,expected_outcome,COALESCE(expected_obligation_key,''),active
		FROM policy_rule_tests WHERE rule_id=$1 ORDER BY created_at`, ruleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tests []RuleTest
	for rows.Next() {
		var test RuleTest
		if err := rows.Scan(&test.ID, &test.RuleID, &test.Name, &test.Input,
			&test.ExpectedOutcome, &test.ExpectedObligationKey, &test.Active); err != nil {
			return nil, err
		}
		tests = append(tests, test)
	}
	return tests, rows.Err()
}

func (s *PostgresStore) RunTests(ctx context.Context, tenantID, ruleID, runBy string) ([]RuleTestRun, error) {
	rules, err := s.ListRules(ctx, "", "")
	if err != nil {
		return nil, err
	}
	var target *RuleVersion
	for index := range rules {
		if rules[index].ID == ruleID {
			target = &rules[index]
			break
		}
	}
	if target == nil {
		return nil, ErrNotFound
	}
	tests, err := s.ListTests(ctx, ruleID)
	if err != nil {
		return nil, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	runs := []RuleTestRun{}
	for _, test := range tests {
		if !test.Active {
			continue
		}
		input := evaluationInputFromTest(test.Input)
		result := EvaluateRules([]RuleVersion{*target}, input)
		actualOutcome := "not_applied"
		actualObligationKey := ""
		if len(result.AppliedRuleIDs) > 0 {
			actualOutcome = "applied"
		}
		for _, obligation := range result.Obligations {
			if value, ok := obligation["obligation_key"].(string); ok {
				actualObligationKey = value
			}
		}
		passed := actualOutcome == test.ExpectedOutcome
		if test.ExpectedObligationKey != "" && actualObligationKey != test.ExpectedObligationKey {
			passed = false
		}
		trace, _ := json.Marshal(map[string]interface{}{"trace": result.Trace})
		run := RuleTestRun{
			ID: uuid.NewString(), RuleID: ruleID, TestID: test.ID,
			TenantID: tenantID, Passed: passed, ActualOutcome: actualOutcome,
			ActualObligationKey: actualObligationKey, RunBy: runBy,
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO policy_rule_test_runs
			    (id,rule_id,test_id,tenant_id,passed,actual_outcome,actual_obligation_key,trace,run_by)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9)`,
			run.ID, ruleID, test.ID, tenantID, passed, actualOutcome,
			actualObligationKey, trace, runBy)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return runs, nil
}

func (s *PostgresStore) Evaluate(ctx context.Context, tenantID, organisationID, processingActivityID string, input EvaluationInput) (EvaluationResult, error) {
	rules, err := s.ListRules(ctx, input.JurisdictionCode, input.IndustryCode)
	if err != nil {
		return EvaluationResult{}, err
	}
	result := EvaluateRules(rules, input)
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return EvaluationResult{}, err
	}
	defer tx.Rollback(ctx)
	inputSnapshot, _ := json.Marshal(input)
	conflicts, _ := json.Marshal(result.ConflictResolution)
	trace, _ := json.Marshal(map[string]interface{}{"trace": result.Trace})
	asOf := input.AsOf
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO policy_evaluation_results
		    (id,tenant_id,organisation_id,processing_activity_id,jurisdiction_code,industry_code,
		     as_of_date,input_snapshot,applied_rule_ids,generated_obligation_ids,conflict_resolution,trace,evaluated_by)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,$8,$9,$10,$11,$12,$13)`,
		uuid.NewString(), tenantID, organisationID, processingActivityID,
		input.JurisdictionCode, input.IndustryCode, asOf,
		inputSnapshot, result.AppliedRuleIDs, []string{}, conflicts, trace, "")
	if err != nil {
		return EvaluationResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return EvaluationResult{}, err
	}
	return result, nil
}
