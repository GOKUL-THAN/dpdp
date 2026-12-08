package audit

import (
	"os"
	"strings"
	"testing"
)

func TestAuditMigrationEnforcesTenantIsolationAndAppendOnlyEvidence(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000020_audit_evidence_management.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, required := range []string{
		"CREATE TABLE audit_projects",
		"CREATE TABLE audit_scopes",
		"CREATE TABLE audit_assignments",
		"CREATE TABLE audit_control_tests",
		"CREATE TABLE audit_evidence_versions",
		"CREATE TABLE audit_findings",
		"CREATE TABLE audit_corrective_actions",
		"CREATE TABLE audit_reports",
		"CREATE TABLE audit_events",
		"guard_audit_project_review",
		"guard_audit_scope_creation",
		"guard_audit_assignment_creation",
		"guard_audit_assignment_revoke",
		"guard_audit_active_record_creation",
		"guard_audit_evidence_review",
		"guard_audit_finding_review",
		"guard_audit_report_review",
		"audit_control_tests_append_only",
		"audit_events_append_only",
		"previous_hash",
		"event_hash",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("audit migration missing safeguard %q", required)
		}
	}
	for _, table := range []string{
		"audit_projects", "audit_scopes", "audit_assignments", "audit_control_tests",
		"audit_evidence", "audit_evidence_versions", "audit_findings",
		"audit_corrective_actions", "audit_reports", "audit_events",
	} {
		if !strings.Contains(sql, "'"+table+"'") {
			t.Errorf("audit migration must enable forced tenant RLS for %s", table)
		}
	}
	for _, prohibited := range []string{"document_bytes", "file_contents", "bytea"} {
		if strings.Contains(sql, prohibited) {
			t.Errorf("database must not store unencrypted attachment payload field %q", prohibited)
		}
	}
}

func TestAuditEventHashDependsOnImmutableEventContent(t *testing.T) {
	event := AuditEvent{
		Sequence: 1, EventType: "finding_created", EntityType: "finding",
		EntityID: testEvidenceID, ActorSubject: "auditor-1",
		Details: []byte(`{"severity":"high"}`),
	}

	details, err := canonicalJSON(event.Details)
	if err != nil {
		t.Fatal(err)
	}
	zeroHash := strings.Repeat("0", 64)
	first, err := calculateEventHash(event, zeroHash, details)
	if err != nil {
		t.Fatal(err)
	}
	changed := event
	changed.ActorSubject = "auditor-2"
	second, err := calculateEventHash(changed, zeroHash, details)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("changing the actor must invalidate the event hash")
	}
	changed = event
	changed.Details = []byte(`{"severity":"low"}`)
	changedDetails, err := canonicalJSON(changed.Details)
	if err != nil {
		t.Fatal(err)
	}
	third, err := calculateEventHash(changed, zeroHash, changedDetails)
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("changing event details must invalidate the event hash")
	}
}

func TestAuditProjectClosureMigrationGuardsTenantAndLifecycle(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000021_audit_project_closure.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, required := range []string{
		"CREATE TABLE audit_project_closures",
		"'close_pending_review'",
		"guard_audit_project_closure",
		"guard_audit_project_closure_creation",
		"audit_project_closure_ready",
		"FORCE ROW LEVEL SECURITY",
		"OLD.status='close_pending_review'",
		"idx_audit_project_closures_pending",
		"report_approved",
		"project_closure_requested",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("project closure migration missing safeguard %q", required)
		}
	}
}
