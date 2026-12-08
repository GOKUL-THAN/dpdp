package tenancy

import (
	"os"
	"strings"
	"testing"
)

func TestHierarchyMigrationScopesEveryRelationshipToTenantAndOrganisation(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000026_tenant_scoped_hierarchy_foreign_keys.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, constraint := range []string{
		"organisations_parent_tenant_fk",
		"branches_organisation_tenant_fk",
		"departments_organisation_tenant_fk",
		"departments_branch_scope_fk",
		"departments_parent_scope_fk",
		"employees_organisation_tenant_fk",
		"employees_branch_scope_fk",
		"employees_department_scope_fk",
	} {
		if !strings.Contains(sql, constraint) {
			t.Errorf("tenant hierarchy migration missing %q", constraint)
		}
	}
}
