package http

import (
	"context"
	"encoding/json"
	"errors"
	nethttp "net/http"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/tenancy"
)

type tenantContextKeyType string

const tenantContextKey tenantContextKeyType = "tenant_id"

func tenantIDFromContext(ctx context.Context) string {
	tenantID, _ := ctx.Value(tenantContextKey).(string)
	return tenantID
}

type registerTenantRequest struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Country  string `json:"country"`
	Region   string `json:"region"`
	PlanCode string `json:"plan_code"`
}

func (s Server) registerTenant(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Tenancy == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "tenant_store_not_configured")
		return
	}
	var request registerTenantRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
		strings.TrimSpace(request.Name) == "" || strings.TrimSpace(request.Slug) == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_tenant_registration")
		return
	}
	if request.PlanCode != "" && request.PlanCode != "starter" {
		writeProblem(w, nethttp.StatusForbidden, "subscription_upgrade_requires_billing")
		return
	}
	claims, _ := auth.Principal(r.Context())
	tenant, organisation, err := s.Tenancy.RegisterTenant(r.Context(), claims.Subject,
		request.Name, request.Slug, request.Country, request.Region)
	if err != nil {
		if errors.Is(err, tenancy.ErrFeatureNotEntitled) {
			writeProblem(w, nethttp.StatusForbidden, "subscription_feature_not_entitled")
			return
		}
		writeProblem(w, nethttp.StatusBadRequest, "tenant_registration_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{
		"tenant":       tenant,
		"organisation": organisation,
	})
}

func (s Server) tenants(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	claims, _ := auth.Principal(r.Context())
	tenants, err := s.Tenancy.ListTenantMemberships(r.Context(), claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "tenant_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"tenants": tenants})
}

func (s Server) switchTenant(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		TenantID string `json:"tenant_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.TenantID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_tenant_switch")
		return
	}
	claims, _ := auth.Principal(r.Context())
	tenant, err := s.Tenancy.SwitchTenant(r.Context(), claims.Subject, request.TenantID)
	if err != nil {
		if err == tenancy.ErrTenantNotMember {
			writeProblem(w, nethttp.StatusForbidden, "tenant_membership_required")
			return
		}
		writeProblem(w, nethttp.StatusForbidden, "tenant_switch_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"tenant": tenant})
}

func (s Server) currentTenant(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodPatch {
		if !s.authorizeTenantAdministrator(w, r) {
			return
		}
		var request struct {
			Name          string                 `json:"name"`
			Country       string                 `json:"country"`
			Region        string                 `json:"region"`
			Configuration map[string]interface{} `json:"configuration"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_tenant_configuration")
			return
		}
		tenant, err := s.Tenancy.UpdateTenant(r.Context(), tenantID, request.Name, request.Country, request.Region, request.Configuration)
		if err != nil {
			if errors.Is(err, tenancy.ErrFeatureNotEntitled) {
				writeProblem(w, nethttp.StatusForbidden, "subscription_feature_not_entitled")
				return
			}
			writeProblem(w, nethttp.StatusBadGateway, "tenant_update_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"tenant": tenant})
		return
	}
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	tenant, err := s.Tenancy.GetTenant(r.Context(), tenantID)
	if err != nil {
		writeProblem(w, nethttp.StatusNotFound, "tenant_not_found")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"tenant": tenant})
}

func (s Server) organisations(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisations, err := s.Tenancy.ListOrganisations(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "organisation_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"organisations": organisations})
		return
	}
	if r.Method == nethttp.MethodPost {
		if !s.authorizeTenantAdministrator(w, r) {
			return
		}
		var organisation tenancy.Organisation
		if err := json.NewDecoder(r.Body).Decode(&organisation); err != nil || strings.TrimSpace(organisation.LegalName) == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_organisation")
			return
		}
		created, err := s.Tenancy.CreateOrganisation(r.Context(), tenantID, organisation)
		if err != nil {
			writeTenantMutationError(w, err, "organisation_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"organisation": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) organisationItem(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	organisationID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/organisations/"), "/")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if r.Method == nethttp.MethodGet {
		organisation, err := s.Tenancy.GetOrganisation(r.Context(), tenantID, organisationID)
		if err == tenancy.ErrNotFound {
			writeProblem(w, nethttp.StatusNotFound, "organisation_not_found")
			return
		}
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "organisation_lookup_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"organisation": organisation})
		return
	}
	if r.Method == nethttp.MethodPatch {
		if !s.authorizeTenantAdministrator(w, r) {
			return
		}
		var organisation tenancy.Organisation
		if err := json.NewDecoder(r.Body).Decode(&organisation); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_organisation")
			return
		}
		organisation.ID = organisationID
		updated, err := s.Tenancy.UpdateOrganisation(r.Context(), tenantID, organisation)
		if err == tenancy.ErrNotFound {
			writeProblem(w, nethttp.StatusNotFound, "organisation_not_found")
			return
		}
		if errors.Is(err, tenancy.ErrInvalidRelationship) {
			writeProblem(w, nethttp.StatusUnprocessableEntity, "invalid_organisation_hierarchy")
			return
		}
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "organisation_update_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"organisation": updated})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) branches(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if r.Method == nethttp.MethodGet {
		branches, err := s.Tenancy.ListBranches(r.Context(), tenantID, organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "branch_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"branches": branches})
		return
	}
	if r.Method == nethttp.MethodPost {
		if !s.authorizeTenantAdministrator(w, r) {
			return
		}
		var branch tenancy.Branch
		if err := json.NewDecoder(r.Body).Decode(&branch); err != nil || branch.Name == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_branch")
			return
		}
		branch.OrganisationID = organisationID
		created, err := s.Tenancy.CreateBranch(r.Context(), tenantID, branch)
		if err != nil {
			writeTenantMutationError(w, err, "branch_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"branch": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) departments(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if r.Method == nethttp.MethodGet {
		departments, err := s.Tenancy.ListDepartments(r.Context(), tenantID, organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "department_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"departments": departments})
		return
	}
	if r.Method == nethttp.MethodPost {
		if !s.authorizeTenantAdministrator(w, r) {
			return
		}
		var department tenancy.Department
		if err := json.NewDecoder(r.Body).Decode(&department); err != nil || department.Name == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_department")
			return
		}
		department.OrganisationID = organisationID
		created, err := s.Tenancy.CreateDepartment(r.Context(), tenantID, department)
		if err != nil {
			writeTenantMutationError(w, err, "department_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"department": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) employees(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if r.Method == nethttp.MethodGet {
		employees, err := s.Tenancy.ListEmployees(r.Context(), tenantID, organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "employee_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"employees": employees})
		return
	}
	if r.Method == nethttp.MethodPost {
		if !s.authorizeTenantAdministrator(w, r) {
			return
		}
		var employee tenancy.Employee
		if err := json.NewDecoder(r.Body).Decode(&employee); err != nil || employee.Email == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_employee")
			return
		}
		employee.OrganisationID = organisationID
		created, err := s.Tenancy.CreateEmployee(r.Context(), tenantID, employee)
		if err != nil {
			writeTenantMutationError(w, err, "employee_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"employee": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) plans(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	plans, err := s.Tenancy.ListPlans(r.Context())
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "plan_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"plans": plans})
}

func (s Server) entitlements(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	entitlements, err := s.Tenancy.ListEntitlements(r.Context(), tenantID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "entitlement_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"entitlements": entitlements})
}

func (s Server) authorizeTenantAdministrator(w nethttp.ResponseWriter, r *nethttp.Request) bool {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return false
	}
	if auth.ContainsRole(claims.Roles, "privacy-admin") {
		return true
	}
	if s.Tenancy == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "tenant_store_not_configured")
		return false
	}
	isOwner, err := s.Tenancy.IsTenantOwner(r.Context(), tenantIDFromContext(r.Context()), claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "tenant_authorization_failed")
		return false
	}
	if !isOwner {
		writeProblem(w, nethttp.StatusForbidden, "tenant_owner_required")
		return false
	}
	return true
}

func writeTenantMutationError(w nethttp.ResponseWriter, err error, failureCode string) {
	switch {
	case errors.Is(err, tenancy.ErrSubscriptionLimit):
		writeProblem(w, nethttp.StatusForbidden, "subscription_limit_reached")
	case errors.Is(err, tenancy.ErrNotFound):
		writeProblem(w, nethttp.StatusUnprocessableEntity, "tenant_relationship_not_found")
	default:
		writeProblem(w, nethttp.StatusBadGateway, failureCode)
	}
}
