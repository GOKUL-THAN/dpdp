package children

import (
	"os"
	"strings"
	"testing"
)

func TestChildrenPrivacyMigrationProtectsEvidenceAndTenantBoundaries(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000018_child_privacy_guardians.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, required := range []string{
		"CREATE TABLE child_privacy_policies",
		"CREATE TABLE child_age_assessments",
		"CREATE TABLE child_guardian_relationships",
		"CREATE TABLE child_guardian_consent_events",
		"CREATE TABLE child_privacy_audit_events",
		"guardian consent requires a verified relationship, active policy and purpose, and published notice",
		"privacy_notice_purposes np",
		"active child privacy policy dates may not overlap",
		"child privacy evidence and audit events are append-only",
		"FORCE ROW LEVEL SECURITY",
		"minimum_digital_consent_age <= child_age_threshold",
		"child_age_threshold BETWEEN 1 AND 21",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("children privacy migration missing safeguard %q", required)
		}
	}
	for _, prohibited := range []string{"date_of_birth", "government_id", "identity_document"} {
		if strings.Contains(sql, prohibited) {
			t.Errorf("migration must not persist excessive identity data field %q", prohibited)
		}
	}
}
