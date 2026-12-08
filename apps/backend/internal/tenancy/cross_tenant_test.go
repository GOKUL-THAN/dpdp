package tenancy

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestCrossTenantOrganisationAccessIsDenied(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()

	tenantA, organisationA, err := store.RegisterTenant(ctx, "subject-a", "Tenant A", "tenant-a", "IN", "india")
	if err != nil {
		t.Fatal(err)
	}
	tenantB, organisationB, err := store.RegisterTenant(ctx, "subject-b", "Tenant B", "tenant-b", "US", "us-east")
	if err != nil {
		t.Fatal(err)
	}

	visible, err := store.GetOrganisation(ctx, tenantA.ID, organisationA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if visible.TenantID != tenantA.ID {
		t.Fatalf("tenant A received organisation for tenant %q", visible.TenantID)
	}

	if _, err := store.GetOrganisation(ctx, tenantA.ID, organisationB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant organisation access must return not found, got %v", err)
	}
	if _, err := store.SwitchTenant(ctx, "subject-a", tenantB.ID); !errors.Is(err, ErrTenantNotMember) {
		t.Fatalf("tenant switch must require membership, got %v", err)
	}
}

func TestTenantMembershipDoesNotRevealOtherTenant(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	tenantA, _, _ := store.RegisterTenant(ctx, "subject-a", "Tenant A", "tenant-a", "IN", "india")
	store.RegisterTenant(ctx, "subject-b", "Tenant B", "tenant-b", "US", "us-east")

	tenants, err := store.ListTenantMemberships(ctx, "subject-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(tenants) != 1 || tenants[0].ID != tenantA.ID {
		t.Fatalf("subject-a membership disclosure was invalid: %#v", tenants)
	}
}

func TestMigrationEnablesForcedTenantRLS(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000002_enterprise_tenants.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	required := []string{
		"ALTER TABLE organisations ENABLE ROW LEVEL SECURITY",
		"ALTER TABLE organisations FORCE ROW LEVEL SECURITY",
		"CREATE POLICY tenant_isolation_organisations ON organisations",
		"ALTER TABLE employees ENABLE ROW LEVEL SECURITY",
		"CREATE POLICY tenant_isolation_employees ON employees",
	}
	for _, fragment := range required {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("RLS migration missing %q", fragment)
		}
	}
}
