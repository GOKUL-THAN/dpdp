package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenSearchFiltersMetadataSearchAndNeverIndexesDocumentBody(t *testing.T) {
	var sawQuery, sawIndex bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == "/"+legalSearchIndex:
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPut && r.URL.Path == "/"+legalSearchIndex:
			sawIndex = true
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/_doc/"):
			var source map[string]any
			if err := json.NewDecoder(r.Body).Decode(&source); err != nil {
				t.Fatal(err)
			}
			if _, exists := source["content"]; exists {
				t.Fatal("document body must not be sent to OpenSearch")
			}
			if source["tenant_id"] != "tenant-1" || source["status"] != "approved" {
				t.Fatalf("indexed metadata missing tenant/status scope: %#v", source)
			}
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPost && r.URL.Path == "/"+legalSearchIndex+"/_search":
			sawQuery = true
			var query map[string]any
			if err := json.NewDecoder(r.Body).Decode(&query); err != nil {
				t.Fatal(err)
			}
			serialized, _ := json.Marshal(query)
			for _, expected := range []string{"tenant-1", "org-1", "assistant-user", "approved", "official_legal"} {
				if !strings.Contains(string(serialized), expected) {
					t.Errorf("OpenSearch query missing security filter %q: %s", expected, serialized)
				}
			}
			_, _ = w.Write([]byte(`{"hits":{"hits":[{"_source":{"document_id":"doc-1"}}]}}`))
		default:
			t.Fatalf("unexpected OpenSearch request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()
	client, err := NewOpenSearchClient(server.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	document := Document{
		ID: "doc-1", TenantID: "tenant-1", OrganisationID: "org-1",
		SourceType: "official_legal", Title: "Privacy Act", Status: "pending_review",
		Jurisdiction: "IN", Regulation: "Privacy Act", LegalProvision: "Section 5",
		AllowedRoles: []string{"assistant-user"},
	}
	if err = client.IndexApprovedDocument(context.Background(), document); err != nil {
		t.Fatal(err)
	}
	ids, err := client.Search(context.Background(), SearchScope{
		TenantID: "tenant-1", OrganisationID: "org-1", Roles: []string{"assistant-user"},
	}, "Privacy Act section 5")
	if err != nil {
		t.Fatal(err)
	}
	if !sawIndex || !sawQuery || len(ids) != 1 || ids[0] != "doc-1" {
		t.Fatalf("unexpected metadata index/search result: indexed=%v queried=%v ids=%v", sawIndex, sawQuery, ids)
	}
}
