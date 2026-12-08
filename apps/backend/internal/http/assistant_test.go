package http

import (
	"context"
	"encoding/json"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/global-privacy-os/backend/internal/assistant"
	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/tenancy"
)

type assistantRouteStore struct{}

func (assistantRouteStore) CreateDocument(context.Context, string, string, assistant.DocumentInput, []string, [][]float32) (assistant.Document, error) {
	return assistant.Document{}, nil
}
func (assistantRouteStore) ListDocuments(context.Context, string, string) ([]assistant.Document, error) {
	return nil, nil
}
func (assistantRouteStore) ReviewDocument(context.Context, string, string, string, assistant.DocumentReview) (assistant.Document, error) {
	return assistant.Document{}, nil
}
func (assistantRouteStore) CreateDraft(_ context.Context, _, organisationID, subject string, task assistant.Task, answer assistant.Answer, _ string, _ []string, _ string) (assistant.Draft, error) {
	answer.ID = "draft-1"
	return assistant.Draft{ID: "draft-1", OrganisationID: organisationID,
		Task: task, Status: "pending_review", CreatedBy: subject, Answer: answer}, nil
}
func (assistantRouteStore) ListDrafts(context.Context, string, string) ([]assistant.Draft, error) {
	return nil, nil
}
func (assistantRouteStore) ReviewDraft(context.Context, string, string, string, assistant.DraftReview) (assistant.Draft, error) {
	return assistant.Draft{}, nil
}
func (assistantRouteStore) SearchDocuments(context.Context, assistant.SearchScope, []float32, []string, int) ([]assistant.Source, error) {
	return nil, nil
}
func (assistantRouteStore) SearchInventory(context.Context, assistant.SearchScope, string, int) ([]assistant.Source, error) {
	return nil, nil
}

type assistantRouteProvider struct{}

func (assistantRouteProvider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range vectors {
		vectors[i] = make([]float32, assistant.EmbeddingDimensions)
	}
	return vectors, nil
}
func (assistantRouteProvider) Complete(context.Context, assistant.Task, string, string, []assistant.Source) (assistant.ModelAnswer, error) {
	return assistant.ModelAnswer{Response: "draft", Confidence: "low"}, nil
}
func (assistantRouteProvider) Model() string { return "test-model" }

func TestAssistantRoutesRequireRoleAndMFA(t *testing.T) {
	tenancyStore := tenancy.NewMemoryStore()
	tenant, _, err := tenancyStore.RegisterTenant(context.Background(), "assistant-user-1",
		"Assistant tenant", "assistant-route-tenant", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	tenancyStore.Entitlements[tenant.ID] = append(tenancyStore.Entitlements[tenant.ID],
		tenancy.FeatureEntitlement{TenantID: tenant.ID, FeatureCode: "ai", Enabled: true, Source: "plan"})
	assistantService := assistant.NewService(assistantRouteStore{}, assistantRouteProvider{}, nil, true)
	serve := func(claims auth.Claims) *httptest.ResponseRecorder {
		server := Server{
			Auth:      &auth.Middleware{Verifier: staticVerifier{claims: claims}},
			Tenancy:   tenancyStore,
			Assistant: assistantService,
		}
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(nethttp.MethodPost, "/api/v1/assistant/ask",
			strings.NewReader(`{"organisation_id":"00000000-0000-4000-8000-000000000001","task":"inventory_search","question":"find health data","confirm_external_processing":true}`))
		request.Header.Set("Authorization", "Bearer test-token")
		request.Header.Set("X-Tenant-ID", tenant.ID)
		server.Routes().ServeHTTP(recorder, request)
		return recorder
	}
	claims := auth.Claims{Subject: "assistant-user-1", TenantID: tenant.ID}
	if got := serve(claims).Code; got != nethttp.StatusForbidden {
		t.Fatalf("assistant route without an assistant role should return 403, got %d", got)
	}
	claims.Roles = []string{"assistant-user"}
	if got := serve(claims).Code; got != nethttp.StatusForbidden {
		t.Fatalf("assistant query without MFA should return 403, got %d", got)
	}
	claims.MFA = true
	if got := serve(claims).Code; got != nethttp.StatusOK {
		t.Fatalf("authorized assistant query should pass, got %d", got)
	}

	openAPI := httptest.NewRecorder()
	Server{}.Routes().ServeHTTP(openAPI, httptest.NewRequest(nethttp.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]json.RawMessage `json:"paths"`
	}
	if err = json.Unmarshal(openAPI.Body.Bytes(), &document); err != nil {
		t.Fatalf("invalid OpenAPI document: %v", err)
	}
	for _, path := range []string{
		"/api/v1/assistant/ask", "/api/v1/assistant/documents", "/api/v1/assistant/documents/review",
		"/api/v1/assistant/answers", "/api/v1/assistant/answers/review",
	} {
		if _, ok := document.Paths[path]; !ok {
			t.Errorf("assistant API path %q missing from OpenAPI", path)
		}
	}

}

func TestStarterPlanCannotAccessAIEndpoints(t *testing.T) {
	const subject = "starter-ai-user"
	tenancyStore := tenancy.NewMemoryStore()
	tenant, _, err := tenancyStore.RegisterTenant(context.Background(), subject,
		"Starter tenant", "starter-ai-tenant", "US", "CA")
	if err != nil {
		t.Fatal(err)
	}
	server := Server{
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: subject, TenantID: tenant.ID,
		}}},
		Tenancy: tenancyStore,
	}
	request := httptest.NewRequest(nethttp.MethodGet, "/api/v1/assistant/documents", nil)
	request.Header.Set("Authorization", "Bearer test-token")
	request.Header.Set("X-Tenant-ID", tenant.ID)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != nethttp.StatusForbidden {
		t.Fatalf("starter AI endpoint status = %d, want 403: %s", response.Code, response.Body.String())
	}
}
