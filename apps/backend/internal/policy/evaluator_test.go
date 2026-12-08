package policy

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRuleIsNotAppliedBeforeEffectiveDate(t *testing.T) {
	effective := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	rule := RuleVersion{
		ID: "rule-1", RuleKey: "cross-border-review", VersionLabel: "1.0",
		JurisdictionCode: "EU", Status: "active", Priority: 100,
		EffectiveFrom: &effective,
		ApplicabilityConditions: map[string]interface{}{
			"field": "cross_border", "operator": "equals", "value": true,
		},
		ObligationTemplate: map[string]interface{}{"obligation_key": "cross-border-review"},
	}
	result := EvaluateRules([]RuleVersion{rule}, EvaluationInput{
		JurisdictionCode: "EU",
		Processing:       map[string]interface{}{"cross_border": true},
		AsOf:             time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	})
	if len(result.AppliedRuleIDs) != 0 {
		t.Fatal("rule applied before effective date")
	}
	if len(result.Trace) == 0 || result.Trace[0].Outcome != "not_applied" {
		t.Fatal("simulator did not provide a not-applied trace")
	}
}

func TestJurisdictionIndustryAndExemption(t *testing.T) {
	rule := RuleVersion{
		ID: "rule-2", RuleKey: "employee-data-review", VersionLabel: "1.0",
		JurisdictionCode: "IN", IndustryCode: "healthcare", Status: "active",
		Priority: 100,
		ApplicabilityConditions: map[string]interface{}{
			"field": "employee_data", "operator": "equals", "value": true,
		},
		Exemptions: []interface{}{
			map[string]interface{}{"field": "small_scale", "operator": "equals", "value": true},
		},
	}
	exempted := EvaluateRules([]RuleVersion{rule}, EvaluationInput{
		JurisdictionCode: "IN", IndustryCode: "healthcare",
		Processing: map[string]interface{}{"employee_data": true, "small_scale": true},
	})
	if len(exempted.AppliedRuleIDs) != 0 {
		t.Fatal("exempted rule was applied")
	}
	if !strings.Contains(strings.Join(exempted.Trace[0].Reasons, " "), "exemption") {
		t.Fatal("trace did not explain exemption")
	}
}

func TestDependenciesAndPriorityConflict(t *testing.T) {
	rules := []RuleVersion{
		{
			ID: "rule-low", RuleKey: "base-review", VersionLabel: "1.0",
			JurisdictionCode: "EU", Status: "active", Priority: 50,
			ApplicabilityConditions: map[string]interface{}{"field": "cross_border", "operator": "equals", "value": true},
		},
		{
			ID: "rule-high", RuleKey: "enhanced-review", VersionLabel: "1.0",
			JurisdictionCode: "EU", Status: "active", Priority: 100,
			ConflictKey:             "transfer-review",
			Dependencies:            []string{"base-review"},
			ApplicabilityConditions: map[string]interface{}{"field": "cross_border", "operator": "equals", "value": true},
		},
	}
	result := EvaluateRules(rules, EvaluationInput{
		JurisdictionCode: "EU",
		Processing:       map[string]interface{}{"cross_border": true},
	})
	if len(result.AppliedRuleIDs) != 2 {
		t.Fatalf("expected base and dependent rule to apply, got %#v", result.AppliedRuleIDs)
	}
}

func TestConflictUsesHighestPriority(t *testing.T) {
	rules := []RuleVersion{
		{ID: "low", RuleKey: "low", Status: "active", Priority: 10, ConflictKey: "same", ApplicabilityConditions: map[string]interface{}{}},
		{ID: "high", RuleKey: "high", Status: "active", Priority: 100, ConflictKey: "same", ApplicabilityConditions: map[string]interface{}{}},
	}
	result := EvaluateRules(rules, EvaluationInput{})
	if len(result.AppliedRules) != 1 || result.AppliedRules[0] != "high" {
		t.Fatalf("priority conflict resolved incorrectly: %#v", result.AppliedRules)
	}
}

func TestPolicyRuleActivationRequiresApproval(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	rule, err := store.CreateRule(ctx, RuleVersion{RuleKey: "test-rule", VersionLabel: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ActivateRule(ctx, rule.ID); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("expected approval requirement, got %v", err)
	}
	if err := store.ApproveRule(ctx, rule.ID, "legal-reviewer", "approved source"); err != nil {
		t.Fatal(err)
	}
	activated, err := store.ActivateRule(ctx, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if activated.Status != "active" {
		t.Fatalf("expected active, got %q", activated.Status)
	}
}

func TestPolicyMigrationIncludesApprovalAndTenantIsolation(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000004_policy_rules.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"policy_rule_activation_guard",
		"policy rule activation requires approved legal review",
		"policy_evaluation_results ENABLE ROW LEVEL SECURITY",
		"tenant_isolation_policy_evaluations",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("policy migration missing %q", fragment)
		}
	}
}
