package tenancy

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

type MemoryStore struct {
	Tenants         map[string]Tenant
	Memberships     map[string][]string
	MembershipRoles map[string]map[string]string
	Organisations   map[string][]Organisation
	Branches        map[string][]Branch
	Departments     map[string][]Department
	Employees       map[string][]Employee
	Plans           []SubscriptionPlan
	Entitlements    map[string][]FeatureEntitlement
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		Tenants:         map[string]Tenant{},
		Memberships:     map[string][]string{},
		MembershipRoles: map[string]map[string]string{},
		Organisations:   map[string][]Organisation{},
		Branches:        map[string][]Branch{},
		Departments:     map[string][]Department{},
		Employees:       map[string][]Employee{},
		Plans: []SubscriptionPlan{
			{
				ID: "starter-plan", Code: "starter", Name: "Starter",
				MaxOrganisations: intPointer(1), MaxBranches: intPointer(5),
				MaxDepartments: intPointer(20), MaxEmployees: intPointer(50),
				Features: map[string]interface{}{
					"data_inventory": true, "consent": true, "rights": true, "ai": false,
				},
			},
			{
				ID: "enterprise-plan", Code: "enterprise", Name: "Enterprise",
				Features: map[string]interface{}{
					"data_inventory": true, "consent": true, "rights": true, "ai": true,
					"regional_residency": true, "advanced_reporting": true,
				},
			},
		},
		Entitlements: map[string][]FeatureEntitlement{},
	}
}

func intPointer(value int) *int {
	return &value
}

func (m *MemoryStore) RegisterTenant(ctx context.Context, subject, tenantName, slug, country, region string) (Tenant, Organisation, error) {
	var plan SubscriptionPlan
	for _, candidate := range m.Plans {
		if candidate.Code == "starter" {
			plan = candidate
			break
		}
	}
	if plan.ID == "" {
		return Tenant{}, Organisation{}, ErrNotFound
	}
	tenantID := uuid.NewString()
	organisationID := uuid.NewString()
	now := time.Now().UTC()
	tenant := Tenant{ID: tenantID, Slug: slug, Name: tenantName, Status: "trial", SubscriptionPlanID: plan.ID, PrimaryCountry: country, PrimaryRegion: region, Configuration: map[string]interface{}{}, CreatedAt: now, UpdatedAt: now}
	organisation := Organisation{ID: organisationID, TenantID: tenantID, LegalName: tenantName, DisplayName: tenantName, Country: country, JurisdictionCodes: []string{country}, Address: map[string]interface{}{}, Configuration: map[string]interface{}{}, CreatedAt: now, UpdatedAt: now}
	m.Tenants[tenantID] = tenant
	m.Memberships[subject] = append(m.Memberships[subject], tenantID)
	if m.MembershipRoles[tenantID] == nil {
		m.MembershipRoles[tenantID] = map[string]string{}
	}
	m.MembershipRoles[tenantID][subject] = "tenant-owner"
	m.Organisations[tenantID] = []Organisation{organisation}
	for code, value := range plan.Features {
		enabled, ok := value.(bool)
		if !ok {
			continue
		}
		m.Entitlements[tenantID] = append(m.Entitlements[tenantID], FeatureEntitlement{
			TenantID: tenantID, FeatureCode: code, Enabled: enabled, Source: "plan",
			Configuration: map[string]interface{}{},
		})
	}
	return tenant, organisation, nil
}

func (m *MemoryStore) ListTenantMemberships(ctx context.Context, subject string) ([]Tenant, error) {
	var tenants []Tenant
	for _, tenantID := range m.Memberships[subject] {
		tenants = append(tenants, m.Tenants[tenantID])
	}
	return tenants, nil
}

func (m *MemoryStore) SwitchTenant(ctx context.Context, subject, tenantID string) (Tenant, error) {
	for _, memberTenantID := range m.Memberships[subject] {
		if memberTenantID == tenantID {
			return m.Tenants[tenantID], nil
		}
	}
	return Tenant{}, ErrTenantNotMember
}

func (m *MemoryStore) IsTenantOwner(ctx context.Context, tenantID, subject string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return m.MembershipRoles[tenantID][subject] == "tenant-owner", nil
}

func (m *MemoryStore) GetTenant(ctx context.Context, tenantID string) (Tenant, error) {
	tenant, ok := m.Tenants[tenantID]
	if !ok {
		return Tenant{}, ErrNotFound
	}
	return tenant, nil
}

func (m *MemoryStore) UpdateTenant(ctx context.Context, tenantID, name, country, region string, configuration map[string]interface{}) (Tenant, error) {
	tenant, ok := m.Tenants[tenantID]
	if !ok {
		return Tenant{}, ErrNotFound
	}
	requestedResidency, _ := configuration["data_residency_region"].(string)
	currentResidency, _ := tenant.Configuration["data_residency_region"].(string)
	if strings.TrimSpace(requestedResidency) != strings.TrimSpace(currentResidency) &&
		strings.TrimSpace(requestedResidency) != "" && !m.hasFeature(tenantID, "regional_residency") {
		return Tenant{}, ErrFeatureNotEntitled
	}
	tenant.Name = name
	tenant.PrimaryCountry = country
	tenant.PrimaryRegion = region
	tenant.Configuration = configuration
	tenant.UpdatedAt = time.Now().UTC()
	m.Tenants[tenantID] = tenant
	return tenant, nil
}

func (m *MemoryStore) ListOrganisations(ctx context.Context, tenantID string) ([]Organisation, error) {
	return m.Organisations[tenantID], nil
}

func (m *MemoryStore) CreateOrganisation(ctx context.Context, tenantID string, organisation Organisation) (Organisation, error) {
	if _, ok := m.Tenants[tenantID]; !ok {
		return Organisation{}, ErrNotFound
	}
	if organisation.ParentOrganisationID != "" &&
		!m.hasOrganisation(tenantID, organisation.ParentOrganisationID) {
		return Organisation{}, ErrNotFound
	}
	if err := m.checkLimit(tenantID, "organisations", len(m.Organisations[tenantID])); err != nil {
		return Organisation{}, err
	}
	now := time.Now().UTC()
	organisation.ID = uuid.NewString()
	organisation.TenantID = tenantID
	organisation.CreatedAt = now
	organisation.UpdatedAt = now
	m.Organisations[tenantID] = append(m.Organisations[tenantID], organisation)
	return organisation, nil
}

func (m *MemoryStore) GetOrganisation(ctx context.Context, tenantID, organisationID string) (Organisation, error) {
	for _, organisation := range m.Organisations[tenantID] {
		if organisation.ID == organisationID {
			return organisation, nil
		}
	}
	return Organisation{}, ErrNotFound
}

func (m *MemoryStore) UpdateOrganisation(ctx context.Context, tenantID string, organisation Organisation) (Organisation, error) {
	for index, current := range m.Organisations[tenantID] {
		if current.ID == organisation.ID {
			if organisation.ParentOrganisationID == organisation.ID ||
				m.organisationParentCycle(tenantID, organisation.ID, organisation.ParentOrganisationID) {
				return Organisation{}, ErrInvalidRelationship
			}
			if organisation.ParentOrganisationID != "" &&
				!m.hasOrganisation(tenantID, organisation.ParentOrganisationID) {
				return Organisation{}, ErrNotFound
			}
			organisation.TenantID = tenantID
			organisation.UpdatedAt = time.Now().UTC()
			m.Organisations[tenantID][index] = organisation
			return organisation, nil
		}
	}
	return Organisation{}, ErrNotFound
}

func (m *MemoryStore) ListBranches(ctx context.Context, tenantID, organisationID string) ([]Branch, error) {
	var result []Branch
	for _, branch := range m.Branches[tenantID] {
		if branch.OrganisationID == organisationID {
			result = append(result, branch)
		}
	}
	return result, nil
}

func (m *MemoryStore) CreateBranch(ctx context.Context, tenantID string, branch Branch) (Branch, error) {
	if !m.hasOrganisation(tenantID, branch.OrganisationID) {
		return Branch{}, ErrNotFound
	}
	if err := m.checkLimit(tenantID, "branches", len(m.Branches[tenantID])); err != nil {
		return Branch{}, err
	}
	branch.ID = uuid.NewString()
	branch.TenantID = tenantID
	now := time.Now().UTC()
	branch.CreatedAt = now
	branch.UpdatedAt = now
	m.Branches[tenantID] = append(m.Branches[tenantID], branch)
	return branch, nil
}

func (m *MemoryStore) ListDepartments(ctx context.Context, tenantID, organisationID string) ([]Department, error) {
	var result []Department
	for _, department := range m.Departments[tenantID] {
		if department.OrganisationID == organisationID {
			result = append(result, department)
		}
	}
	return result, nil
}

func (m *MemoryStore) CreateDepartment(ctx context.Context, tenantID string, department Department) (Department, error) {
	if !m.hasOrganisation(tenantID, department.OrganisationID) {
		return Department{}, ErrNotFound
	}
	if !m.hasBranch(tenantID, department.OrganisationID, department.BranchID) ||
		!m.hasDepartment(tenantID, department.OrganisationID, department.ParentDepartmentID) {
		return Department{}, ErrNotFound
	}
	if err := m.checkLimit(tenantID, "departments", len(m.Departments[tenantID])); err != nil {
		return Department{}, err
	}
	department.ID = uuid.NewString()
	department.TenantID = tenantID
	now := time.Now().UTC()
	department.CreatedAt = now
	department.UpdatedAt = now
	m.Departments[tenantID] = append(m.Departments[tenantID], department)
	return department, nil
}

func (m *MemoryStore) ListEmployees(ctx context.Context, tenantID, organisationID string) ([]Employee, error) {
	var result []Employee
	for _, employee := range m.Employees[tenantID] {
		if employee.OrganisationID == organisationID {
			result = append(result, employee)
		}
	}
	return result, nil
}

func (m *MemoryStore) CreateEmployee(ctx context.Context, tenantID string, employee Employee) (Employee, error) {
	if !m.hasOrganisation(tenantID, employee.OrganisationID) {
		return Employee{}, ErrNotFound
	}
	if !m.hasBranch(tenantID, employee.OrganisationID, employee.BranchID) ||
		!m.hasDepartment(tenantID, employee.OrganisationID, employee.DepartmentID) {
		return Employee{}, ErrNotFound
	}
	if err := m.checkLimit(tenantID, "employees", len(m.Employees[tenantID])); err != nil {
		return Employee{}, err
	}
	employee.ID = uuid.NewString()
	employee.TenantID = tenantID
	now := time.Now().UTC()
	employee.CreatedAt = now
	employee.UpdatedAt = now
	m.Employees[tenantID] = append(m.Employees[tenantID], employee)
	return employee, nil
}

func (m *MemoryStore) ListPlans(ctx context.Context) ([]SubscriptionPlan, error) {
	return m.Plans, nil
}

func (m *MemoryStore) ListEntitlements(ctx context.Context, tenantID string) ([]FeatureEntitlement, error) {
	return m.Entitlements[tenantID], nil
}

func (m *MemoryStore) hasOrganisation(tenantID, organisationID string) bool {
	if organisationID == "" {
		return false
	}
	if _, ok := m.Tenants[tenantID]; !ok {
		return false
	}
	for _, organisation := range m.Organisations[tenantID] {
		if organisation.ID == organisationID {
			return true
		}
	}
	return false
}

func (m *MemoryStore) organisationParentCycle(tenantID, organisationID, parentID string) bool {
	visited := make(map[string]bool)
	for parentID != "" {
		if parentID == organisationID || visited[parentID] {
			return true
		}
		visited[parentID] = true
		nextParent := ""
		for _, organisation := range m.Organisations[tenantID] {
			if organisation.ID == parentID {
				nextParent = organisation.ParentOrganisationID
				break
			}
		}
		parentID = nextParent
	}
	return false
}

func (m *MemoryStore) hasBranch(tenantID, organisationID, branchID string) bool {
	if branchID == "" {
		return true
	}
	for _, branch := range m.Branches[tenantID] {
		if branch.ID == branchID && branch.OrganisationID == organisationID {
			return true
		}
	}
	return false
}

func (m *MemoryStore) hasDepartment(tenantID, organisationID, departmentID string) bool {
	if departmentID == "" {
		return true
	}
	for _, department := range m.Departments[tenantID] {
		if department.ID == departmentID && department.OrganisationID == organisationID {
			return true
		}
	}
	return false
}

func (m *MemoryStore) hasFeature(tenantID, featureCode string) bool {
	for _, entitlement := range m.Entitlements[tenantID] {
		if entitlement.FeatureCode == featureCode && entitlement.Enabled {
			return true
		}
	}
	return false
}

func (m *MemoryStore) checkLimit(tenantID, resource string, count int) error {
	tenant, ok := m.Tenants[tenantID]
	if !ok {
		return ErrNotFound
	}
	var plan *SubscriptionPlan
	for index := range m.Plans {
		if m.Plans[index].ID == tenant.SubscriptionPlanID {
			plan = &m.Plans[index]
			break
		}
	}
	if plan == nil {
		return ErrNotFound
	}
	var maximum *int
	switch resource {
	case "organisations":
		maximum = plan.MaxOrganisations
	case "branches":
		maximum = plan.MaxBranches
	case "departments":
		maximum = plan.MaxDepartments
	case "employees":
		maximum = plan.MaxEmployees
	default:
		return ErrNotFound
	}
	if maximum != nil && count >= *maximum {
		return ErrSubscriptionLimit
	}
	return nil
}
