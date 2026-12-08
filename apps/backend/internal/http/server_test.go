package http

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/global-privacy-os/backend/internal/assistant"
	"github.com/global-privacy-os/backend/internal/audit"
	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/deletion"
	"github.com/global-privacy-os/backend/internal/incidents"
	"github.com/global-privacy-os/backend/internal/integrations"
	"github.com/global-privacy-os/backend/internal/tenancy"
	"github.com/global-privacy-os/backend/internal/workflows"
)

type staticVerifier struct {
	claims auth.Claims
}

func (v staticVerifier) Verify(context.Context, string) (auth.Claims, error) {
	return v.claims, nil
}

type uncalledDeletionStore struct {
	deletion.Store
}

type scopedAuditStore struct {
	audit.Store
	restricted bool
	actor      string
}

type assistantTestStore struct{}

func (assistantTestStore) CreateDocument(context.Context, string, string, assistant.DocumentInput, []string, [][]float32) (assistant.Document, error) {
	return assistant.Document{}, nil
}
func (assistantTestStore) ListDocuments(context.Context, string, string) ([]assistant.Document, error) {
	return nil, nil
}
func (assistantTestStore) ReviewDocument(context.Context, string, string, string, assistant.DocumentReview) (assistant.Document, error) {
	return assistant.Document{}, nil
}
func (assistantTestStore) CreateDraft(_ context.Context, _, organisationID, subject string, task assistant.Task, answer assistant.Answer, _ string, _ []string, _ string) (assistant.Draft, error) {
	answer.ID = "draft-1"
	return assistant.Draft{ID: "draft-1", OrganisationID: organisationID,
		Task: task, Status: "pending_review", CreatedBy: subject, Answer: answer}, nil
}
func (assistantTestStore) ListDrafts(context.Context, string, string) ([]assistant.Draft, error) {
	return nil, nil
}
func (assistantTestStore) ReviewDraft(context.Context, string, string, string, assistant.DraftReview) (assistant.Draft, error) {
	return assistant.Draft{}, nil
}
func (assistantTestStore) SearchDocuments(context.Context, assistant.SearchScope, []float32, []string, int) ([]assistant.Source, error) {
	return nil, nil
}
func (assistantTestStore) SearchInventory(context.Context, assistant.SearchScope, string, int) ([]assistant.Source, error) {
	return nil, nil
}

type assistantTestProvider struct{}

func (assistantTestProvider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = make([]float32, assistant.EmbeddingDimensions)
	}
	return vectors, nil
}
func (assistantTestProvider) Complete(context.Context, assistant.Task, string, string, []assistant.Source) (assistant.ModelAnswer, error) {
	return assistant.ModelAnswer{Response: "draft", Confidence: "low"}, nil
}
func (assistantTestProvider) Model() string { return "test-model" }

func (s *scopedAuditStore) ListProjects(_ context.Context, _, _ string, actor string, restricted bool) ([]audit.Project, error) {
	s.restricted, s.actor = restricted, actor
	return []audit.Project{}, nil
}

func TestLiveness(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/health/live", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload response
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	if payload.Status != "ok" {
		t.Fatalf("expected ok status, got %q", payload.Status)
	}
}

func TestStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/api/v1/status", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestTenantRegistrationCannotSelfAssignEnterprisePlan(t *testing.T) {
	const subject = "plan-registration-user"
	server := Server{
		Auth:    &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{Subject: subject}}},
		Tenancy: tenancy.NewMemoryStore(),
	}
	request := httptest.NewRequest(nethttp.MethodPost, "/api/v1/tenants/register",
		strings.NewReader(`{"name":"Tenant","slug":"tenant","country":"US","plan_code":"enterprise"}`))
	request.Header.Set("Authorization", "Bearer test-token")
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != nethttp.StatusForbidden {
		t.Fatalf("self-service enterprise registration status = %d, want 403: %s",
			response.Code, response.Body.String())
	}
}

func TestOrganisationCreationHonoursStarterSubscriptionLimit(t *testing.T) {
	const subject = "org-limit-user"
	store := tenancy.NewMemoryStore()
	tenant, _, err := store.RegisterTenant(context.Background(), subject,
		"Tenant", "org-limit-tenant", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	server := Server{
		Auth:    &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{Subject: subject, TenantID: tenant.ID}}},
		Tenancy: store,
	}
	request := httptest.NewRequest(nethttp.MethodPost, "/api/v1/organisations",
		strings.NewReader(`{"legal_name":"Second","display_name":"Second"}`))
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-Tenant-ID", tenant.ID)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != nethttp.StatusForbidden {
		t.Fatalf("starter organisation limit status = %d, want 403: %s",
			response.Code, response.Body.String())
	}
}

func TestTenantAndOrganisationMutationsRequireOwnerOrPrivacyAdmin(t *testing.T) {
	const ownerSubject = "tenant-owner"
	const memberSubject = "tenant-member"
	store := tenancy.NewMemoryStore()
	tenant, organisation, err := store.RegisterTenant(context.Background(), ownerSubject,
		"Tenant", "tenant-role-check", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	store.Memberships[memberSubject] = []string{tenant.ID}
	store.MembershipRoles[tenant.ID][memberSubject] = "tenant-member"

	tests := []struct {
		name   string
		method string
		path   string
		body   string
		status int
	}{
		{"update tenant", nethttp.MethodPatch, "/api/v1/tenants/current", `{"name":"Changed"}`, nethttp.StatusForbidden},
		{"create organisation", nethttp.MethodPost, "/api/v1/organisations", `{"legal_name":"Second"}`, nethttp.StatusForbidden},
		{"update organisation", nethttp.MethodPatch, "/api/v1/organisations/" + organisation.ID, `{"legal_name":"Changed"}`, nethttp.StatusForbidden},
		{"create branch", nethttp.MethodPost, "/api/v1/branches?organisation_id=" + organisation.ID, `{"name":"Branch"}`, nethttp.StatusForbidden},
		{"create department", nethttp.MethodPost, "/api/v1/departments?organisation_id=" + organisation.ID, `{"name":"Department"}`, nethttp.StatusForbidden},
		{"create employee", nethttp.MethodPost, "/api/v1/employees?organisation_id=" + organisation.ID, `{"email":"employee@example.test"}`, nethttp.StatusForbidden},
		{"read organisations", nethttp.MethodGet, "/api/v1/organisations", "", nethttp.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := Server{
				Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
					Subject: memberSubject, TenantID: tenant.ID,
				}}},
				Tenancy: store,
			}
			request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer test-token")
			request.Header.Set("X-Tenant-ID", tenant.ID)
			response := httptest.NewRecorder()
			server.Routes().ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.status, response.Body.String())
			}
		})
	}

	if got := store.Tenants[tenant.ID].Name; got != "Tenant" {
		t.Fatalf("unauthorized tenant update changed name to %q", got)
	}
	if got := len(store.Organisations[tenant.ID]); got != 1 {
		t.Fatalf("unauthorized organisation mutation changed organisation count to %d", got)
	}
	if len(store.Branches[tenant.ID]) != 0 || len(store.Departments[tenant.ID]) != 0 || len(store.Employees[tenant.ID]) != 0 {
		t.Fatal("unauthorized organization-structure mutation persisted records")
	}
}

func TestTenantOwnerAndPrivacyAdminCanUpdateTenant(t *testing.T) {
	const ownerSubject = "tenant-owner-update"
	const memberSubject = "tenant-member-update"
	store := tenancy.NewMemoryStore()
	tenant, _, err := store.RegisterTenant(context.Background(), ownerSubject,
		"Tenant", "tenant-owner-update", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	store.Memberships[memberSubject] = []string{tenant.ID}
	store.MembershipRoles[tenant.ID][memberSubject] = "tenant-member"

	for _, subject := range []string{ownerSubject, memberSubject} {
		roles := []string(nil)
		if subject == memberSubject {
			roles = []string{"privacy-admin"}
		}
		server := Server{
			Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
				Subject: subject, TenantID: tenant.ID, Roles: roles,
			}}},
			Tenancy: store,
		}
		request := httptest.NewRequest(nethttp.MethodPatch, "/api/v1/tenants/current",
			strings.NewReader(`{"name":"Updated"}`))
		request.Header.Set("Authorization", "Bearer test-token")
		request.Header.Set("X-Tenant-ID", tenant.ID)
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request)
		if response.Code != nethttp.StatusOK {
			t.Fatalf("%s tenant update status = %d, want 200: %s", subject, response.Code, response.Body.String())
		}
	}
}

func TestTenantRegistrationAllowsPrimaryRegionButRejectsUnentitledResidency(t *testing.T) {
	const subject = "regional-plan-user"
	store := tenancy.NewMemoryStore()
	server := Server{
		Auth:    &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{Subject: subject}}},
		Tenancy: store,
	}
	request := httptest.NewRequest(nethttp.MethodPost, "/api/v1/tenants/register",
		strings.NewReader(`{"name":"Tenant","slug":"regional-tenant","country":"US","region":"us-east-1"}`))
	request.Header.Set("Authorization", "Bearer test-token")
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != nethttp.StatusCreated {
		t.Fatalf("primary region registration status = %d, want 201: %s", response.Code, response.Body.String())
	}
	var result struct {
		Tenant tenancy.Tenant `json:"tenant"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	update := httptest.NewRequest(nethttp.MethodPatch, "/api/v1/tenants/current",
		strings.NewReader(`{"name":"Tenant","country":"US","region":"us-east-1","configuration":{"data_residency_region":"eu-west-1"}}`))
	update.Header.Set("Authorization", "Bearer test-token")
	update.Header.Set("X-Tenant-ID", result.Tenant.ID)
	updateResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(updateResponse, update)
	if updateResponse.Code != nethttp.StatusForbidden {
		t.Fatalf("unentitled residency update status = %d, want 403: %s",
			updateResponse.Code, updateResponse.Body.String())
	}
}

func TestSecurityManagementRoutesRequireAuthenticationAndAreDocumented(t *testing.T) {
	server := Server{}
	unauthenticated := httptest.NewRecorder()
	server.Routes().ServeHTTP(unauthenticated,
		httptest.NewRequest(nethttp.MethodGet, "/api/v1/security/events?organisation_id=00000000-0000-4000-8000-000000000001", nil))
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("expected unauthenticated security request to return 401, got %d", unauthenticated.Code)
	}

	metrics := httptest.NewRecorder()
	server.Routes().ServeHTTP(metrics, httptest.NewRequest(nethttp.MethodGet, "/metrics", nil))
	if metrics.Code != nethttp.StatusServiceUnavailable {
		t.Fatalf("metrics should fail closed without a scrape token, got %d", metrics.Code)
	}

	documentResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(documentResponse, httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(documentResponse.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/metrics", "/api/v1/security/resources", "/api/v1/security/roles", "/api/v1/security/access",
		"/api/v1/security/access/review", "/api/v1/security/events",
		"/api/v1/security/events/ack", "/api/v1/security/audit",
		"/api/v1/security/mask", "/api/v1/security/tokenize", "/api/v1/security/keys/status",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("security path %q missing from OpenAPI", path)
		}
	}
}

func TestRetentionAndDeletionAPIsAreDocumented(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/retention/policies",
		"/api/v1/retention/holds",
		"/api/v1/retention/schedules",
		"/api/v1/retention/lifecycle/events",
		"/api/v1/retention/evaluate",
		"/api/v1/retention/report",
		"/api/v1/deletion/connectors",
		"/api/v1/deletion/connectors/active",
		"/api/v1/deletion/requests",
		"/api/v1/deletion/requests/review",
		"/api/v1/deletion/jobs",
		"/api/v1/deletion/jobs/process",
		"/api/v1/deletion/attempts",
		"/api/v1/deletion/backups",
		"/api/v1/deletion/backups/check",
		"/api/v1/deletion/certificates",
		"/api/v1/deletion/history",
		"/api/v1/children/policies",
		"/api/v1/children/policies/submit",
		"/api/v1/children/policies/review",
		"/api/v1/children/policies/activate",
		"/api/v1/children/age-assurance",
		"/api/v1/children/guardians/relationships",
		"/api/v1/children/guardians/relationships/review",
		"/api/v1/children/guardians/consents",
		"/api/v1/children/evaluate",
		"/api/v1/children/audit",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("retention path %q missing from OpenAPI", path)
		}
	}
	for path, methods := range document.Paths {
		if len(path) >= len("/api/v1/retention/") && path[:len("/api/v1/retention/")] == "/api/v1/retention/" {
			if _, exists := methods["delete"]; exists {
				t.Errorf("retention module must not execute deletion through %q", path)
			}
		}
	}
}

func TestIntegrationRoutesAreDocumentedAndRequireDedicatedRoles(t *testing.T) {
	const subject = "connector-agent"
	tenancyStore := tenancy.NewMemoryStore()
	tenant, _, err := tenancyStore.RegisterTenant(context.Background(), subject,
		"Integration tenant", "integration-tenant", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	server := Server{
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: subject, TenantID: tenant.ID, Roles: []string{"integration-agent"},
		}}},
		Tenancy:      tenancyStore,
		Integrations: integrations.NewService(nil),
	}
	request := httptest.NewRequest(nethttp.MethodPost,
		"/api/v1/integrations/connectors", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer test-token")
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != nethttp.StatusForbidden {
		t.Fatalf("discovery agents must not register connectors, got %d: %s", response.Code, response.Body.String())
	}

	documentResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(documentResponse,
		httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err = json.Unmarshal(documentResponse.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/integrations/connector-types",
		"/api/v1/integrations/connectors",
		"/api/v1/integrations/connectors/{connectorId}",
		"/api/v1/integrations/discovery/runs",
		"/api/v1/integrations/audit",
		"/api/v1/integrations/agent/runs/claim",
		"/api/v1/integrations/agent/runs/{runId}/report",
		"/api/v1/integrations/agent/runs/{runId}/fail",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("integration API path %q missing from OpenAPI", path)
		}
	}
}

func TestComplianceRoutesAreDocumentedAndRequireAuthentication(t *testing.T) {
	unauthenticated := httptest.NewRecorder()
	Server{}.Routes().ServeHTTP(unauthenticated,
		httptest.NewRequest(nethttp.MethodGet, "/api/v1/compliance/frameworks", nil))
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("expected unauthenticated compliance request to return 401, got %d", unauthenticated.Code)
	}

	rec := httptest.NewRecorder()
	Server{}.Routes().ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/compliance/frameworks",
		"/api/v1/compliance/obligations",
		"/api/v1/compliance/obligations/review",
		"/api/v1/compliance/controls",
		"/api/v1/compliance/controls/status",
		"/api/v1/compliance/controls/owner",
		"/api/v1/compliance/mappings",
		"/api/v1/compliance/mappings/review",
		"/api/v1/compliance/evidence",
		"/api/v1/compliance/evidence/review",
		"/api/v1/compliance/assessments",
		"/api/v1/compliance/remediations/plans",
		"/api/v1/compliance/remediations/tasks",
		"/api/v1/compliance/remediations/tasks/action",
		"/api/v1/compliance/report",
		"/api/v1/compliance/audit",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("compliance route %q missing from OpenAPI", path)
		}
	}
}

func TestAuditRoutesAreDocumentedAndRequireAuthentication(t *testing.T) {
	server := Server{}
	unauthenticated := httptest.NewRecorder()
	server.Routes().ServeHTTP(unauthenticated,
		httptest.NewRequest(nethttp.MethodGet, "/api/v1/audits/projects?organisation_id=00000000-0000-4000-8000-000000000001", nil))
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("expected unauthenticated audit request to return 401, got %d", unauthenticated.Code)
	}

	rec := httptest.NewRecorder()
	server.Routes().ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/audits/projects", "/api/v1/audits/projects/review",
		"/api/v1/audits/project-closures", "/api/v1/audits/project-closures/review",
		"/api/v1/audits/scopes", "/api/v1/audits/assignments",
		"/api/v1/audits/assignments/revoke", "/api/v1/audits/control-tests",
		"/api/v1/audits/evidence", "/api/v1/audits/evidence/versions",
		"/api/v1/audits/evidence/review", "/api/v1/audits/evidence/download",
		"/api/v1/audits/findings", "/api/v1/audits/findings/review",
		"/api/v1/audits/corrective-actions", "/api/v1/audits/corrective-actions/action",
		"/api/v1/audits/reports", "/api/v1/audits/reports/review",
		"/api/v1/audits/history", "/api/v1/audits/integrity",
	} {
		methods, ok := document.Paths[path]
		if !ok {
			t.Errorf("audit path %q missing from OpenAPI", path)
			continue
		}
		if _, ok := methods["delete"]; ok {
			t.Errorf("audit records must not expose destructive deletion through %q", path)
		}
	}
}

func TestPrivacyAuditorCanOnlyReadAssignedScopesAndCannotWriteAuditRecords(t *testing.T) {
	const subject = "external-auditor-1"
	tenancyStore := tenancy.NewMemoryStore()
	tenant, organisation, err := tenancyStore.RegisterTenant(context.Background(), subject,
		"Audit tenant", "audit-tenant", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	store := &scopedAuditStore{}
	server := Server{
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: subject, TenantID: tenant.ID, Roles: []string{"privacy-auditor"},
		}}},
		Tenancy: tenancyStore,
		Audit:   store,
	}
	read := httptest.NewRecorder()
	readRequest := httptest.NewRequest(nethttp.MethodGet,
		"/api/v1/audits/projects?organisation_id="+organisation.ID, nil)
	readRequest.Header.Set("Authorization", "Bearer test-token")
	server.Routes().ServeHTTP(read, readRequest)
	if read.Code != nethttp.StatusOK {
		t.Fatalf("assigned-scope audit reader should be able to read projects, got %d: %s", read.Code, read.Body.String())
	}
	if !store.restricted || store.actor != subject {
		t.Fatalf("auditor read must be restricted to the authenticated subject, restricted=%v actor=%q",
			store.restricted, store.actor)
	}

	write := httptest.NewRecorder()
	writeRequest := httptest.NewRequest(nethttp.MethodPost, "/api/v1/audits/control-tests",
		strings.NewReader(`{}`))
	writeRequest.Header.Set("Authorization", "Bearer test-token")
	server.Routes().ServeHTTP(write, writeRequest)
	if write.Code != nethttp.StatusForbidden {
		t.Fatalf("privacy auditor must be read-only, got %d: %s", write.Code, write.Body.String())
	}
}

func TestAuditProjectClosureReviewRequiresReviewerMFA(t *testing.T) {
	const subject = "audit-reviewer-1"
	tenancyStore := tenancy.NewMemoryStore()
	tenant, _, err := tenancyStore.RegisterTenant(context.Background(), subject,
		"Audit tenant", "audit-closure-tenant", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	server := Server{
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: subject, TenantID: tenant.ID, Roles: []string{"audit-reviewer"},
		}}},
		Tenancy: tenancyStore,
		Audit:   &scopedAuditStore{},
	}
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(nethttp.MethodPost,
		"/api/v1/audits/project-closures/review", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer test-token")
	server.Routes().ServeHTTP(rec, request)
	if rec.Code != nethttp.StatusForbidden {
		t.Fatalf("closure reviewer without trusted MFA should be denied, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestIncidentRuleTemplatesAreDocumentedAndAvailableToLegalReviewers(t *testing.T) {
	unauthenticated := httptest.NewRecorder()
	unauthenticatedRequest := httptest.NewRequest(nethttp.MethodGet, "/api/v1/incidents/rules/templates", nil)
	Server{}.Routes().ServeHTTP(unauthenticated, unauthenticatedRequest)
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("expected unauthenticated template request to return 401, got %d", unauthenticated.Code)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	if _, ok := document.Paths["/api/v1/incidents/rules/templates"]; !ok {
		t.Fatal("incident notification rule template path missing from OpenAPI")
	}

	server := Server{
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: "legal-reviewer", Roles: []string{"legal-reviewer"},
		}}},
	}
	handler := server.Auth.Authenticate(nethttp.HandlerFunc(server.incidentRuleTemplates))
	req = httptest.NewRequest(nethttp.MethodGet, "/api/v1/incidents/rules/templates", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusOK {
		t.Fatalf("expected legal reviewer to read templates, got %d: %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Templates []incidents.RuleTemplate `json:"templates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("invalid template response: %v", err)
	}
	if len(response.Templates) != 6 {
		t.Fatalf("got %d rule templates, want 6", len(response.Templates))
	}
}

func TestInternationalTransferGovernanceRoutesAreDocumentedAndAuthenticated(t *testing.T) {
	expectedPaths := []string{
		"/api/v1/transfers",
		"/api/v1/transfers/{transferId}",
		"/api/v1/transfers/evidence",
		"/api/v1/transfers/rules/templates",
		"/api/v1/transfers/rules",
		"/api/v1/transfers/rules/review",
		"/api/v1/transfers/rules/activate",
		"/api/v1/transfers/evaluate",
		"/api/v1/transfers/review",
		"/api/v1/transfers/assessments",
		"/api/v1/transfers/history",
		"/api/v1/transfers/rule-history",
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range expectedPaths {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("international transfer path %q missing from OpenAPI", path)
		}
	}

	unauthenticated := httptest.NewRecorder()
	unauthenticatedRequest := httptest.NewRequest(nethttp.MethodGet, "/api/v1/transfers/rules/templates", nil)
	Server{}.Routes().ServeHTTP(unauthenticated, unauthenticatedRequest)
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("expected unauthenticated transfer template request to return 401, got %d", unauthenticated.Code)
	}
}

func TestTransferRuleTemplatesRequireGovernanceRole(t *testing.T) {
	tests := []struct {
		name       string
		roles      []string
		statusCode int
	}{
		{name: "unauthorized role", roles: []string{"employee"}, statusCode: nethttp.StatusForbidden},
		{name: "legal reviewer", roles: []string{"legal-reviewer"}, statusCode: nethttp.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := Server{
				Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
					Subject: "reviewer", Roles: test.roles,
				}}},
			}
			handler := server.Auth.Authenticate(nethttp.HandlerFunc(server.transferRuleTemplates))
			req := httptest.NewRequest(nethttp.MethodGet, "/api/v1/transfers/rules/templates", nil)
			req.Header.Set("Authorization", "Bearer test-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != test.statusCode {
				t.Fatalf("expected %d, got %d", test.statusCode, rec.Code)
			}
			if rec.Code != nethttp.StatusOK {
				return
			}
			var payload struct {
				Templates []struct {
					Code             string `json:"code"`
					JurisdictionCode string `json:"jurisdiction_code"`
				} `json:"templates"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("invalid template response: %v", err)
			}
			if len(payload.Templates) != 3 {
				t.Fatalf("expected three verified jurisdiction templates, got %d", len(payload.Templates))
			}
		})
	}
}

func TestVendorGovernanceRoutesAndQuestionnaireAuthorization(t *testing.T) {
	expectedPaths := []string{
		"/api/v1/vendors",
		"/api/v1/vendors/{vendorId}",
		"/api/v1/vendors/review",
		"/api/v1/vendors/relationships",
		"/api/v1/vendors/relationships/review",
		"/api/v1/vendors/contracts",
		"/api/v1/vendors/contracts/submit",
		"/api/v1/vendors/contracts/review",
		"/api/v1/vendors/contracts/expiring",
		"/api/v1/vendors/questionnaire",
		"/api/v1/vendors/assessments",
		"/api/v1/vendors/assessments/review",
		"/api/v1/vendors/assessments/due",
		"/api/v1/vendors/evidence",
		"/api/v1/vendors/access",
		"/api/v1/vendors/access/review",
		"/api/v1/vendors/access/use",
		"/api/v1/vendors/remediations",
		"/api/v1/vendors/remediations/action",
		"/api/v1/vendors/mappings",
		"/api/v1/vendors/history",
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range expectedPaths {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("vendor governance path %q missing from OpenAPI", path)
		}
	}

	for _, test := range []struct {
		name       string
		roles      []string
		statusCode int
	}{
		{name: "unauthorized role", roles: []string{"employee"}, statusCode: nethttp.StatusForbidden},
		{name: "security analyst", roles: []string{"security-analyst"}, statusCode: nethttp.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := Server{
				Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
					Subject: "reviewer", Roles: test.roles,
				}}},
			}
			handler := server.Auth.Authenticate(nethttp.HandlerFunc(server.vendorQuestionnaire))
			request := httptest.NewRequest(nethttp.MethodGet, "/api/v1/vendors/questionnaire", nil)
			request.Header.Set("Authorization", "Bearer test-token")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.statusCode {
				t.Fatalf("expected %d, got %d", test.statusCode, response.Code)
			}
			if response.Code == nethttp.StatusOK {
				var payload struct {
					Questions []json.RawMessage `json:"questions"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
					t.Fatalf("invalid vendor questionnaire response: %v", err)
				}
				if len(payload.Questions) < 5 {
					t.Fatalf("expected a substantive security questionnaire, got %d questions", len(payload.Questions))
				}
			}
		})
	}
}

func TestDeletionProcessingRequiresOperatorRole(t *testing.T) {
	server := Server{
		Auth:     &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{Subject: "reviewer", Roles: []string{"privacy-admin"}}}},
		Deletion: uncalledDeletionStore{},
	}
	tests := []struct {
		path    string
		handler nethttp.HandlerFunc
	}{
		{"/api/v1/deletion/jobs/process", server.deletionProcess},
		{"/api/v1/deletion/backups/check", server.deletionBackupCheck},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			handler := server.Auth.Authenticate(test.handler)
			req := httptest.NewRequest(nethttp.MethodPost, test.path, nil)
			req.Header.Set("Authorization", "Bearer test-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != nethttp.StatusForbidden {
				t.Fatalf("expected 403 for non-operator, got %d", rec.Code)
			}
		})
	}
}

func TestReadinessFailsWithoutDatabase(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/health/ready", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
}

func TestInventoryEndpointsRequireAuthentication(t *testing.T) {
	for _, path := range []string{
		"/api/v1/inventory/assets",
		"/api/v1/inventory/summary",
		"/api/v1/inventory/categories",
		"/api/v1/inventory/classification-schemes",
		"/api/v1/inventory/lineage",
		"/api/v1/inventory/export.csv",
		"/api/v1/inventory/discovery/import",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(nethttp.MethodGet, path, nil)
			Server{}.Routes().ServeHTTP(rec, req)
			if rec.Code != nethttp.StatusUnauthorized {
				t.Fatalf("expected 401 for unauthenticated request, got %d", rec.Code)
			}
		})
	}
}

func TestPrivacyAPIsRequireAuthentication(t *testing.T) {
	for _, path := range []string{
		"/api/v1/privacy/purposes",
		"/api/v1/privacy/jurisdiction-rules",
		"/api/v1/privacy/notices",
		"/api/v1/privacy/notices/review",
		"/api/v1/privacy/notices/translations",
		"/api/v1/privacy/notices/history",
		"/api/v1/privacy/notices/acknowledgements",
		"/api/v1/privacy/notices/acknowledge",
		"/api/v1/privacy/notices/notifications",
		"/api/v1/privacy/notices/notifications/ack",
		"/api/v1/privacy/notices/ai-draft",
		"/api/v1/privacy/notice-templates",
		"/api/v1/privacy/notice-templates/review",
		"/api/v1/privacy/consents/collect",
		"/api/v1/privacy/consents/withdraw",
		"/api/v1/privacy/consents/current",
		"/api/v1/privacy/consents/events",
		"/api/v1/privacy/preferences",
		"/api/v1/privacy/sync/destinations",
		"/api/v1/privacy/sync/pending",
		"/api/v1/privacy/sync/reconciliation/snapshot",
		"/api/v1/privacy/sync/reconciliation/report",
		"/api/v1/privacy/consents/expiry/process",
		"/api/v1/privacy/audit.csv",
		"/api/v1/rights/rules",
		"/api/v1/rights/rules/review",
		"/api/v1/rights/rules/activate",
		"/api/v1/rights/requests",
		"/api/v1/rights/requests/action",
		"/api/v1/rights/requests/history",
		"/api/v1/rights/requests/evidence",
		"/api/v1/retention/policies",
		"/api/v1/retention/policies/review",
		"/api/v1/retention/policies/activate",
		"/api/v1/retention/holds",
		"/api/v1/retention/holds/review",
		"/api/v1/retention/holds/release",
		"/api/v1/retention/schedules",
		"/api/v1/retention/exceptions",
		"/api/v1/retention/exceptions/review",
		"/api/v1/retention/evaluate",
		"/api/v1/retention/notifications",
		"/api/v1/retention/notifications/process",
		"/api/v1/retention/history",
		"/api/v1/retention/report",
		"/api/v1/deletion/connectors",
		"/api/v1/deletion/connectors/active",
		"/api/v1/deletion/requests",
		"/api/v1/deletion/jobs",
		"/api/v1/deletion/jobs/process",
		"/api/v1/deletion/attempts",
		"/api/v1/deletion/backups",
		"/api/v1/deletion/backups/check",
		"/api/v1/deletion/certificates",
		"/api/v1/deletion/history",
	} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(nethttp.MethodGet, path, nil)
			Server{}.Routes().ServeHTTP(rec, req)
			if rec.Code != nethttp.StatusUnauthorized {
				t.Fatalf("expected 401 for unauthenticated request, got %d", rec.Code)
			}
		})
	}
}

func TestChildrenPrivacyRoutesAreDocumented(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/children/policies",
		"/api/v1/children/policies/submit",
		"/api/v1/children/policies/review",
		"/api/v1/children/policies/activate",
		"/api/v1/children/age-assurance",
		"/api/v1/children/guardians/relationships",
		"/api/v1/children/guardians/relationships/review",
		"/api/v1/children/guardians/consents",
		"/api/v1/children/evaluate",
		"/api/v1/children/audit",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("children privacy path %q missing from OpenAPI", path)
		}
	}
}

func TestPublicIndividualRightsPortalDoesNotRequireLogin(t *testing.T) {
	for _, path := range []string{
		"/api/v1/public/individual-rights/00000000-0000-4000-8000-000000000001/00000000-0000-4000-8000-000000000002/rules?jurisdiction=IN",
		"/api/v1/public/individual-rights/00000000-0000-4000-8000-000000000001/00000000-0000-4000-8000-000000000002/requests",
	} {
		rec := httptest.NewRecorder()
		method := nethttp.MethodGet
		if path[len(path)-len("requests"):] == "requests" {
			method = nethttp.MethodPost
		}
		req := httptest.NewRequest(method, path, nil)
		Server{}.Routes().ServeHTTP(rec, req)
		if rec.Code != nethttp.StatusServiceUnavailable {
			t.Fatalf("public route %q should reach the unconfigured store (not require login); got %d", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("public route %q must disable caching, got %q", path, got)
		}
	}
}

func TestMalformedPublicNoticePathReturnsNotFoundWithoutAuthentication(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/api/v1/public/privacy-notices/not-a-tenant/not-a-notice/en", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	if rec.Code != nethttp.StatusNotFound {
		t.Fatalf("expected 404 for invalid public URL, got %d", rec.Code)
	}
}

func TestWorkflowRoutesAreAuthenticatedRoleProtectedAndDocumented(t *testing.T) {
	server := Server{}
	unauthenticated := httptest.NewRecorder()
	server.Routes().ServeHTTP(unauthenticated,
		httptest.NewRequest(nethttp.MethodGet, "/api/v1/workflows/definitions", nil))
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("workflow route should require authentication, got %d", unauthenticated.Code)
	}

	securedServer := Server{
		Workflows: workflows.NewService(nil),
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: "employee", Roles: []string{"employee"},
		}}},
	}
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(nethttp.MethodGet, "/api/v1/workflows/definitions", nil)
	request.Header.Set("Authorization", "Bearer test-token")
	securedServer.Auth.Authenticate(nethttp.HandlerFunc(securedServer.workflowDefinitions)).ServeHTTP(rec, request)
	if rec.Code != nethttp.StatusForbidden {
		t.Fatalf("workflow definition read should require a workflow role, got %d", rec.Code)
	}

	documentResponse := httptest.NewRecorder()
	server.Routes().ServeHTTP(documentResponse, httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(documentResponse.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/workflows/definitions",
		"/api/v1/workflows/definitions/{workflowId}/enabled",
		"/api/v1/workflows/notification-templates",
		"/api/v1/workflows/events",
		"/api/v1/workflows/runs",
		"/api/v1/workflows/tasks",
		"/api/v1/workflows/tasks/{taskId}",
		"/api/v1/workflows/history",
		"/api/v1/workflows/configuration-history",
		"/api/v1/workflows/notifications",
		"/api/v1/workflows/notifications/{notificationId}/read",
		"/api/v1/workflows/worker/process",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("workflow API path %q missing from OpenAPI", path)
		}
	}
}

func TestSafeCSVCellEscapesFormulaPrefix(t *testing.T) {
	if got := safeCSVCell("=HYPERLINK(\"https://example.test\")"); got[0] != '\'' {
		t.Fatalf("expected formula prefix to be escaped, got %q", got)
	}
	if got := safeCSVCell("healthy"); got != "healthy" {
		t.Fatalf("unexpected change to ordinary cell: %q", got)
	}
}

func TestImpactAssessmentEndpointsAreDocumentedAndRequireAuthentication(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil)
	Server{}.Routes().ServeHTTP(rec, req)
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/v1/impact-assessments/templates",
		"/api/v1/impact-assessments",
		"/api/v1/impact-assessments/cases",
		"/api/v1/impact-assessments/risks",
		"/api/v1/impact-assessments/controls",
		"/api/v1/impact-assessments/evidence",
		"/api/v1/impact-assessments/review",
		"/api/v1/impact-assessments/due",
		"/api/v1/impact-assessments/risk-register",
		"/api/v1/impact-assessments/transfer-link",
		"/api/v1/impact-assessments/history",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("impact assessment path %q missing from OpenAPI", path)
		}
	}
	for _, path := range []string{
		"/api/v1/impact-assessments",
		"/api/v1/impact-assessments/templates",
		"/api/v1/impact-assessments/risk-register",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(nethttp.MethodGet, path, nil)
		Server{}.Routes().ServeHTTP(rec, req)
		if rec.Code != nethttp.StatusUnauthorized {
			t.Errorf("expected 401 for unauthenticated %s, got %d", path, rec.Code)
		}
	}
}

func TestPublicGrievanceRoutesAreNoStoreAndDocumented(t *testing.T) {
	server := Server{}
	for _, path := range []string{
		"/api/v1/public/grievances/00000000-0000-4000-8000-000000000001/00000000-0000-4000-8000-000000000002/complaints",
		"/api/v1/public/grievances/00000000-0000-4000-8000-000000000001/00000000-0000-4000-8000-000000000002/complaints/00000000-0000-4000-8000-000000000003/status",
	} {
		rec := httptest.NewRecorder()
		server.Routes().ServeHTTP(rec, httptest.NewRequest(nethttp.MethodPost, path, strings.NewReader("{}")))
		if rec.Code != nethttp.StatusServiceUnavailable {
			t.Errorf("public grievance route %q should be reachable without login and fail closed without store, got %d",
				path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("public grievance route %q must disable caching, got %q", path, got)
		}
	}
	unauthenticated := httptest.NewRecorder()
	server.Routes().ServeHTTP(unauthenticated,
		httptest.NewRequest(nethttp.MethodGet, "/api/v1/grievances/complaints", nil))
	if unauthenticated.Code != nethttp.StatusUnauthorized {
		t.Fatalf("staff grievance routes must require authentication, got %d", unauthenticated.Code)
	}

	rec := httptest.NewRecorder()
	server.Routes().ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/v1/public/grievances/{tenantId}/{organisationId}/complaints",
		"/api/v1/public/grievances/{tenantId}/{organisationId}/complaints/{reference}/status",
		"/api/v1/grievances/rules",
		"/api/v1/grievances/complaints",
		"/api/v1/grievances/complaints/action",
		"/api/v1/grievances/complaints/review",
		"/api/v1/grievances/complaints/communications",
		"/api/v1/grievances/complaints/documents",
		"/api/v1/grievances/documents/{documentId}",
		"/api/v1/grievances/complaints/escalations",
		"/api/v1/grievances/escalations/action",
		"/api/v1/grievances/escalations/review",
		"/api/v1/grievances/complaints/history",
		"/api/v1/grievances/report",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("grievance path %q missing from OpenAPI", path)
		}
	}
}
