package consent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNoticeAIDraftUsesConfiguredProviderAndDoesNotSendOrganisationID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected provider request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Fatal("provider authorization header missing")
		}
		var request struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if len(request.Messages) != 2 || strings.Contains(request.Messages[1].Content, "organisation_id") {
			t.Fatal("draft request must omit internal organisation identifiers")
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Draft [LEGAL REVIEW REQUIRED: retention]"}}]}`))
	}))
	defer server.Close()

	drafter := NewOpenAICompatibleNoticeDrafter(server.URL+"/v1", "test-secret", "test-model")
	result, err := drafter.Generate(context.Background(), NoticeDraftRequest{
		OrganisationID: "internal-org-id", NoticeCode: "customer_notice", Title: "Privacy notice",
		LanguageCode: "en", JurisdictionCodes: []string{"IN"},
		PurposeCodes: []string{"service_delivery"}, KnownFacts: "Data is used for service delivery.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Content == "" || result.Model != "test-model" || len(result.Warnings) < 1 {
		t.Fatalf("unexpected draft result: %#v", result)
	}
}

func TestNoticeAIDraftRequiresConfiguredProvider(t *testing.T) {
	if _, err := (*OpenAICompatibleNoticeDrafter)(nil).Generate(context.Background(), NoticeDraftRequest{}); err == nil {
		t.Fatal("unconfigured drafting provider should fail explicitly")
	}
}
