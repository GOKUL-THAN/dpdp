package policy

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type MemoryStore struct {
	Rules       map[string]RuleVersion
	Tests       map[string][]RuleTest
	TestRuns    map[string][]RuleTestRun
	Evaluations map[string][]EvaluationResult
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		Rules:       map[string]RuleVersion{},
		Tests:       map[string][]RuleTest{},
		TestRuns:    map[string][]RuleTestRun{},
		Evaluations: map[string][]EvaluationResult{},
	}
}

func (m *MemoryStore) ListRules(ctx context.Context, jurisdictionCode, industryCode string) ([]RuleVersion, error) {
	var rules []RuleVersion
	for _, rule := range m.Rules {
		if jurisdictionCode != "" && rule.JurisdictionCode != "" && rule.JurisdictionCode != jurisdictionCode {
			continue
		}
		if industryCode != "" && rule.IndustryCode != "" && rule.IndustryCode != industryCode {
			continue
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

func (m *MemoryStore) CreateRule(ctx context.Context, rule RuleVersion) (RuleVersion, error) {
	rule.ID = uuid.NewString()
	rule.Status = "draft"
	rule.ReviewStatus = "draft"
	m.Rules[rule.ID] = rule
	return rule, nil
}

func (m *MemoryStore) ApproveRule(ctx context.Context, ruleID, reviewer, rationale string) error {
	rule, ok := m.Rules[ruleID]
	if !ok {
		return ErrNotFound
	}
	rule.ReviewStatus = "approved"
	rule.ReviewedBy = reviewer
	m.Rules[ruleID] = rule
	return nil
}

func (m *MemoryStore) ActivateRule(ctx context.Context, ruleID string) (RuleVersion, error) {
	rule, ok := m.Rules[ruleID]
	if !ok {
		return RuleVersion{}, ErrNotFound
	}
	if rule.ReviewStatus != "approved" {
		return RuleVersion{}, ErrApprovalRequired
	}
	rule.Status = "active"
	m.Rules[ruleID] = rule
	return rule, nil
}

func (m *MemoryStore) RollbackRule(ctx context.Context, ruleKey, fromVersionID, toVersionID, reason, approvedBy string) (RuleVersion, error) {
	var target RuleVersion
	found := false
	for _, rule := range m.Rules {
		if rule.ID == toVersionID {
			target = rule
			found = true
			break
		}
	}
	if !found {
		return RuleVersion{}, ErrNotFound
	}
	target.Status = "active"
	target.ReviewStatus = "approved"
	target.ReviewedBy = approvedBy
	m.Rules[target.ID] = target
	for _, rule := range m.Rules {
		if rule.RuleKey == ruleKey && rule.ID == fromVersionID {
			rule.Status = "superseded"
			m.Rules[rule.ID] = rule
		}
	}
	return target, nil
}

func (m *MemoryStore) CreateTest(ctx context.Context, test RuleTest) (RuleTest, error) {
	test.ID = uuid.NewString()
	test.Active = true
	m.Tests[test.RuleID] = append(m.Tests[test.RuleID], test)
	return test, nil
}

func (m *MemoryStore) ListTests(ctx context.Context, ruleID string) ([]RuleTest, error) {
	return m.Tests[ruleID], nil
}

func (m *MemoryStore) RunTests(ctx context.Context, tenantID, ruleID, runBy string) ([]RuleTestRun, error) {
	rule, ok := m.Rules[ruleID]
	if !ok {
		return nil, ErrNotFound
	}
	runs := []RuleTestRun{}
	for _, test := range m.Tests[ruleID] {
		if !test.Active {
			continue
		}
		input := evaluationInputFromTest(test.Input)
		result := EvaluateRules([]RuleVersion{rule}, input)
		actualOutcome := "not_applied"
		actualObligationKey := ""
		for _, obligation := range result.Obligations {
			if key, ok := obligation["obligation_key"].(string); ok {
				actualObligationKey = key
			}
			if key, ok := obligation["key"].(string); actualObligationKey == "" && ok {
				actualObligationKey = key
			}
		}
		if len(result.AppliedRuleIDs) > 0 {
			actualOutcome = "applied"
		}
		passed := actualOutcome == test.ExpectedOutcome
		if test.ExpectedObligationKey != "" && actualObligationKey != test.ExpectedObligationKey {
			passed = false
		}
		run := RuleTestRun{
			ID:                  uuid.NewString(),
			RuleID:              ruleID,
			TestID:              test.ID,
			TenantID:            tenantID,
			Passed:              passed,
			ActualOutcome:       actualOutcome,
			ActualObligationKey: actualObligationKey,
			Trace:               map[string]interface{}{"trace": result.Trace},
			RunBy:               runBy,
		}
		runs = append(runs, run)
		m.TestRuns[tenantID] = append(m.TestRuns[tenantID], run)
	}
	return runs, nil
}

func evaluationInputFromTest(input map[string]interface{}) EvaluationInput {
	result := EvaluationInput{
		Processing:   map[string]interface{}{},
		Organisation: map[string]interface{}{},
		AsOf:         time.Now().UTC(),
	}
	if jurisdiction, ok := input["jurisdiction_code"].(string); ok {
		result.JurisdictionCode = jurisdiction
	}
	if industry, ok := input["industry_code"].(string); ok {
		result.IndustryCode = industry
	}
	if country, ok := input["country"].(string); ok {
		result.Country = country
	}
	if processing, ok := input["processing"].(map[string]interface{}); ok {
		result.Processing = processing
	}
	if organisation, ok := input["organisation"].(map[string]interface{}); ok {
		result.Organisation = organisation
	}
	if asOf, ok := input["as_of"].(string); ok {
		if parsed, err := time.Parse(time.RFC3339, asOf); err == nil {
			result.AsOf = parsed
		}
	}
	return result
}

func (m *MemoryStore) Evaluate(ctx context.Context, tenantID, organisationID, processingActivityID string, input EvaluationInput) (EvaluationResult, error) {
	rules, err := m.ListRules(ctx, input.JurisdictionCode, input.IndustryCode)
	if err != nil {
		return EvaluationResult{}, err
	}
	result := EvaluateRules(rules, input)
	m.Evaluations[tenantID] = append(m.Evaluations[tenantID], result)
	return result, nil
}
