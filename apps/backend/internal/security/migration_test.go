package security

import (
	"os"
	"strings"
	"testing"
)

func TestSecurityMigrationEnforcesTenantIsolationAndWorkflowGuards(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000017_enterprise_security.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"CREATE TABLE security_resources",
		"CREATE TABLE security_access_requests",
		"CREATE TABLE security_access_assignments",
		"CREATE TABLE security_events",
		"CREATE TABLE security_audit_events",
		"security_access_one_effective_assignment",
		"security assignment requires a matching approved access request",
		"security resources are retained for audit",
		"security events are immutable and may only be acknowledged once",
		"security audit events are append-only",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("security migration missing required guard %q", fragment)
		}
	}
}
