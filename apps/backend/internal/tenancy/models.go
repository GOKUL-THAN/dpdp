package tenancy

import "time"

type Tenant struct {
	ID                 string                 `json:"id"`
	Slug               string                 `json:"slug"`
	Name               string                 `json:"name"`
	Status             string                 `json:"status"`
	SubscriptionPlanID string                 `json:"subscription_plan_id"`
	PrimaryCountry     string                 `json:"primary_country,omitempty"`
	PrimaryRegion      string                 `json:"primary_region,omitempty"`
	Configuration      map[string]interface{} `json:"configuration"`
	CreatedAt          time.Time              `json:"created_at"`
	UpdatedAt          time.Time              `json:"updated_at"`
}

type Organisation struct {
	ID                   string                 `json:"id"`
	TenantID             string                 `json:"tenant_id"`
	ParentOrganisationID string                 `json:"parent_organisation_id,omitempty"`
	LegalName            string                 `json:"legal_name"`
	DisplayName          string                 `json:"display_name"`
	IndustryCode         string                 `json:"industry_code,omitempty"`
	IndustryName         string                 `json:"industry_name,omitempty"`
	Country              string                 `json:"country,omitempty"`
	JurisdictionCodes    []string               `json:"jurisdiction_codes"`
	CompanyNumber        string                 `json:"company_number,omitempty"`
	TaxID                string                 `json:"tax_id,omitempty"`
	Website              string                 `json:"website,omitempty"`
	Address              map[string]interface{} `json:"address"`
	Configuration        map[string]interface{} `json:"configuration"`
	CreatedAt            time.Time              `json:"created_at"`
	UpdatedAt            time.Time              `json:"updated_at"`
}

type Branch struct {
	ID                string                 `json:"id"`
	TenantID          string                 `json:"tenant_id"`
	OrganisationID    string                 `json:"organisation_id"`
	Name              string                 `json:"name"`
	Code              string                 `json:"code,omitempty"`
	Country           string                 `json:"country,omitempty"`
	JurisdictionCodes []string               `json:"jurisdiction_codes"`
	Address           map[string]interface{} `json:"address"`
	Active            bool                   `json:"active"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`
}

type Department struct {
	ID                 string    `json:"id"`
	TenantID           string    `json:"tenant_id"`
	OrganisationID     string    `json:"organisation_id"`
	ParentDepartmentID string    `json:"parent_department_id,omitempty"`
	Name               string    `json:"name"`
	Code               string    `json:"code,omitempty"`
	BranchID           string    `json:"branch_id,omitempty"`
	Active             bool      `json:"active"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type Employee struct {
	ID                      string    `json:"id"`
	TenantID                string    `json:"tenant_id"`
	OrganisationID          string    `json:"organisation_id"`
	DepartmentID            string    `json:"department_id,omitempty"`
	BranchID                string    `json:"branch_id,omitempty"`
	ExternalIdentitySubject string    `json:"external_identity_subject,omitempty"`
	Email                   string    `json:"email"`
	FirstName               string    `json:"first_name,omitempty"`
	LastName                string    `json:"last_name,omitempty"`
	JobTitle                string    `json:"job_title,omitempty"`
	Status                  string    `json:"status"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type SubscriptionPlan struct {
	ID               string                 `json:"id"`
	Code             string                 `json:"code"`
	Name             string                 `json:"name"`
	MaxOrganisations *int                   `json:"max_organisations"`
	MaxBranches      *int                   `json:"max_branches"`
	MaxDepartments   *int                   `json:"max_departments"`
	MaxEmployees     *int                   `json:"max_employees"`
	Features         map[string]interface{} `json:"features"`
}

type FeatureEntitlement struct {
	TenantID      string                 `json:"tenant_id"`
	FeatureCode   string                 `json:"feature_code"`
	Enabled       bool                   `json:"enabled"`
	Source        string                 `json:"source"`
	Configuration map[string]interface{} `json:"configuration"`
}
