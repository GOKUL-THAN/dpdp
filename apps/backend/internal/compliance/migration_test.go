package compliance

import (
	"os"
	"strings"
	"testing"
)

func TestComplianceMigrationEnforcesTenantIsolationAndEvidenceReview(t *testing.T) {
	raw, err := os.ReadFile("../../migrations/000019_compliance_management.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, required := range []string{
		"CREATE TABLE compliance_obligations",
		"CREATE TABLE compliance_controls",
		"CREATE TABLE compliance_control_mappings",
		"CREATE TABLE compliance_evidence",
		"CREATE TABLE compliance_assessments",
		"CREATE TABLE compliance_remediation_plans",
		"CREATE TABLE compliance_remediation_tasks",
		"CREATE TABLE compliance_audit_events",
		"NEW.reviewed_by=OLD.created_by",
		"verified','rejected','expired'",
		"compliance_assessment_append_only",
		"compliance_audit_append_only",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("compliance migration is missing safeguard %q", required)
		}
	}
}
