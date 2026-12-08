package tenancy

import (
	"context"
	"errors"
	"testing"
)

func TestRegistrationGrantsOnlyStarterEntitlements(t *testing.T) {
	store := NewMemoryStore()
	tenant, _, err := store.RegisterTenant(
		context.Background(), "owner", "Tenant", "tenant", "IN", "ap-south-1",
	)
	if err != nil {
		t.Fatal(err)
	}
	if tenant.SubscriptionPlanID != "starter-plan" {
		t.Fatalf("new tenant plan = %q, want starter-plan", tenant.SubscriptionPlanID)
	}
	entitlements, err := store.ListEntitlements(context.Background(), tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	enabled := map[string]bool{}
	for _, entitlement := range entitlements {
		if entitlement.Source != "plan" {
			t.Errorf("starter entitlement source = %q, want plan", entitlement.Source)
		}
		enabled[entitlement.FeatureCode] = entitlement.Enabled
	}
	if !enabled["data_inventory"] || !enabled["consent"] || !enabled["rights"] {
		t.Fatalf("starter feature entitlements are incomplete: %#v", enabled)
	}
	if enabled["ai"] {
		t.Fatal("starter plan must not enable AI")
	}
}

func TestRegionalResidencyRequiresEntitlementWithoutBlockingPrimaryRegion(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	tenant, _, err := store.RegisterTenant(ctx, "owner", "Tenant", "tenant", "IN", "ap-south-1")
	if err != nil {
		t.Fatalf("primary region should not require regional residency entitlement: %v", err)
	}
	if _, err = store.UpdateTenant(ctx, tenant.ID, "Tenant", "IN", "ap-south-1",
		map[string]interface{}{"data_residency_region": "eu-west-1"}); !errors.Is(err, ErrFeatureNotEntitled) {
		t.Fatalf("regional residency change error = %v, want ErrFeatureNotEntitled", err)
	}
	store.Entitlements[tenant.ID] = append(store.Entitlements[tenant.ID],
		FeatureEntitlement{TenantID: tenant.ID, FeatureCode: "regional_residency",
			Enabled: true, Source: "plan"})
	updated, err := store.UpdateTenant(ctx, tenant.ID, "Tenant", "IN", "ap-south-1",
		map[string]interface{}{"data_residency_region": "eu-west-1"})
	if err != nil {
		t.Fatalf("entitled tenant should update data residency: %v", err)
	}
	if updated.PrimaryRegion != "ap-south-1" ||
		updated.Configuration["data_residency_region"] != "eu-west-1" {
		t.Fatalf("residency update changed the wrong settings: %#v", updated)
	}
}

func TestStarterPlanEnforcesTenantResourceLimits(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	tenant, organisation, err := store.RegisterTenant(ctx, "owner", "Tenant", "tenant", "IN", "ap-south-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateOrganisation(ctx, tenant.ID, Organisation{
		LegalName: "Second", DisplayName: "Second",
	}); !errors.Is(err, ErrSubscriptionLimit) {
		t.Fatalf("starter organisation limit error = %v, want ErrSubscriptionLimit", err)
	}

	for i := 0; i < 5; i++ {
		if _, err = store.CreateBranch(ctx, tenant.ID, Branch{
			OrganisationID: organisation.ID, Name: "Branch",
		}); err != nil {
			t.Fatalf("create starter branch %d: %v", i+1, err)
		}
	}
	if _, err = store.CreateBranch(ctx, tenant.ID, Branch{
		OrganisationID: organisation.ID, Name: "Over limit",
	}); !errors.Is(err, ErrSubscriptionLimit) {
		t.Fatalf("starter branch limit error = %v, want ErrSubscriptionLimit", err)
	}

	for i := 0; i < 20; i++ {
		if _, err = store.CreateDepartment(ctx, tenant.ID, Department{
			OrganisationID: organisation.ID, Name: "Department",
		}); err != nil {
			t.Fatalf("create starter department %d: %v", i+1, err)
		}
	}
	if _, err = store.CreateDepartment(ctx, tenant.ID, Department{
		OrganisationID: organisation.ID, Name: "Over limit",
	}); !errors.Is(err, ErrSubscriptionLimit) {
		t.Fatalf("starter department limit error = %v, want ErrSubscriptionLimit", err)
	}

	for i := 0; i < 50; i++ {
		if _, err = store.CreateEmployee(ctx, tenant.ID, Employee{
			OrganisationID: organisation.ID, Email: "employee@example.test",
		}); err != nil {
			t.Fatalf("create starter employee %d: %v", i+1, err)
		}
	}
	if _, err = store.CreateEmployee(ctx, tenant.ID, Employee{
		OrganisationID: organisation.ID, Email: "over-limit@example.test",
	}); !errors.Is(err, ErrSubscriptionLimit) {
		t.Fatalf("starter employee limit error = %v, want ErrSubscriptionLimit", err)
	}
}

func TestMemoryStoreRejectsCrossTenantHierarchyReferences(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	tenantA, _, err := store.RegisterTenant(ctx, "owner-a", "Tenant A", "tenant-a", "IN", "ap-south-1")
	if err != nil {
		t.Fatal(err)
	}
	_, organisationB, err := store.RegisterTenant(ctx, "owner-b", "Tenant B", "tenant-b", "US", "us-east-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateBranch(ctx, tenantA.ID, Branch{
		OrganisationID: organisationB.ID, Name: "Cross-tenant branch",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant branch reference error = %v, want ErrNotFound", err)
	}
	if _, err = store.CreateDepartment(ctx, tenantA.ID, Department{
		OrganisationID: organisationB.ID, Name: "Cross-tenant department",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant department reference error = %v, want ErrNotFound", err)
	}
	if _, err = store.CreateEmployee(ctx, tenantA.ID, Employee{
		OrganisationID: organisationB.ID, Email: "cross-tenant@example.test",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant employee reference error = %v, want ErrNotFound", err)
	}
}

func TestMemoryStoreRejectsCrossOrganisationHierarchyReferences(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	tenant, organisationA, err := store.RegisterTenant(ctx, "owner", "Tenant", "tenant", "IN", "ap-south-1")
	if err != nil {
		t.Fatal(err)
	}
	tenant.SubscriptionPlanID = "enterprise-plan"
	store.Tenants[tenant.ID] = tenant
	organisationB, err := store.CreateOrganisation(ctx, tenant.ID, Organisation{
		LegalName: "Second", DisplayName: "Second",
	})
	if err != nil {
		t.Fatal(err)
	}
	branch, err := store.CreateBranch(ctx, tenant.ID, Branch{
		OrganisationID: organisationA.ID, Name: "Branch A",
	})
	if err != nil {
		t.Fatal(err)
	}
	department, err := store.CreateDepartment(ctx, tenant.ID, Department{
		OrganisationID: organisationA.ID, Name: "Department A",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreateDepartment(ctx, tenant.ID, Department{
		OrganisationID: organisationB.ID, Name: "Mismatched branch", BranchID: branch.ID,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-organisation branch relation error = %v, want ErrNotFound", err)
	}
	if _, err = store.CreateEmployee(ctx, tenant.ID, Employee{
		OrganisationID: organisationB.ID, Email: "mismatch@example.test",
		DepartmentID: department.ID,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-organisation department relation error = %v, want ErrNotFound", err)
	}
}

func TestMemoryStoreRejectsOrganisationParentCycles(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	tenant, organisationA, err := store.RegisterTenant(ctx, "owner", "Tenant", "tenant", "IN", "ap-south-1")
	if err != nil {
		t.Fatal(err)
	}
	tenant.SubscriptionPlanID = "enterprise-plan"
	store.Tenants[tenant.ID] = tenant
	organisationB, err := store.CreateOrganisation(ctx, tenant.ID, Organisation{
		LegalName: "Second", DisplayName: "Second",
	})
	if err != nil {
		t.Fatal(err)
	}
	organisationB.ParentOrganisationID = organisationA.ID
	if _, err = store.UpdateOrganisation(ctx, tenant.ID, organisationB); err != nil {
		t.Fatalf("set a valid parent: %v", err)
	}
	organisationA.ParentOrganisationID = organisationB.ID
	if _, err = store.UpdateOrganisation(ctx, tenant.ID, organisationA); !errors.Is(err, ErrInvalidRelationship) {
		t.Fatalf("cyclic organisation parent error = %v, want ErrInvalidRelationship", err)
	}
	organisationA.ParentOrganisationID = organisationA.ID
	if _, err = store.UpdateOrganisation(ctx, tenant.ID, organisationA); !errors.Is(err, ErrInvalidRelationship) {
		t.Fatalf("self-parent error = %v, want ErrInvalidRelationship", err)
	}
}
