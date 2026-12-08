package tenancy

import (
	"context"
	"errors"
)

var ErrNotFound = errors.New("resource not found")
var ErrCrossTenantAccess = errors.New("cross-tenant access denied")
var ErrTenantNotMember = errors.New("user is not a member of tenant")
var ErrSubscriptionLimit = errors.New("subscription plan limit reached")
var ErrFeatureNotEntitled = errors.New("subscription feature not entitled")
var ErrInvalidRelationship = errors.New("invalid tenant hierarchy relationship")

type Store interface {
	RegisterTenant(ctx context.Context, subject, tenantName, slug, country, region string) (Tenant, Organisation, error)
	ListTenantMemberships(ctx context.Context, subject string) ([]Tenant, error)
	SwitchTenant(ctx context.Context, subject, tenantID string) (Tenant, error)
	IsTenantOwner(ctx context.Context, tenantID, subject string) (bool, error)
	GetTenant(ctx context.Context, tenantID string) (Tenant, error)
	UpdateTenant(ctx context.Context, tenantID, name, country, region string, configuration map[string]interface{}) (Tenant, error)
	ListOrganisations(ctx context.Context, tenantID string) ([]Organisation, error)
	CreateOrganisation(ctx context.Context, tenantID string, organisation Organisation) (Organisation, error)
	GetOrganisation(ctx context.Context, tenantID, organisationID string) (Organisation, error)
	UpdateOrganisation(ctx context.Context, tenantID string, organisation Organisation) (Organisation, error)
	ListBranches(ctx context.Context, tenantID, organisationID string) ([]Branch, error)
	CreateBranch(ctx context.Context, tenantID string, branch Branch) (Branch, error)
	ListDepartments(ctx context.Context, tenantID, organisationID string) ([]Department, error)
	CreateDepartment(ctx context.Context, tenantID string, department Department) (Department, error)
	ListEmployees(ctx context.Context, tenantID, organisationID string) ([]Employee, error)
	CreateEmployee(ctx context.Context, tenantID string, employee Employee) (Employee, error)
	ListPlans(ctx context.Context) ([]SubscriptionPlan, error)
	ListEntitlements(ctx context.Context, tenantID string) ([]FeatureEntitlement, error)
}
