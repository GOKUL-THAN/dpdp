package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestRequireUserMFAAddsTOTPWithoutDroppingRequiredActions(t *testing.T) {
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer admin-token" {
			t.Errorf("missing Keycloak service authorization")
		}
		switch r.Method {
		case http.MethodGet:
			requests++
			if r.URL.Path == "/admin/realms/global-privacy-os/users/user-1/credentials" {
				_ = json.NewEncoder(w).Encode([]any{})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "user-1", "enabled": true, "requiredActions": []string{"UPDATE_PASSWORD"},
			})
		case http.MethodPut:
			requests++
			var representation map[string]any
			if err := json.NewDecoder(r.Body).Decode(&representation); err != nil {
				t.Error(err)
			}
			actions := representation["requiredActions"].([]any)
			got := make([]string, 0, len(actions))
			for _, action := range actions {
				got = append(got, action.(string))
			}
			if !reflect.DeepEqual(got, []string{"UPDATE_PASSWORD", "CONFIGURE_TOTP"}) {
				t.Errorf("required actions were not preserved and extended: %v", got)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	admin := &KeycloakAdmin{
		BaseURL: server.URL, Realm: "global-privacy-os", ClientID: "admin",
		ClientSecret: "configured", client: server.Client(), token: "admin-token",
		expiry: time.Now().Add(time.Minute),
	}
	ready, err := admin.RequireUserMFA(t.Context(), "user-1")
	if err != nil {
		t.Fatalf("RequireUserMFA failed: %v", err)
	}
	if ready {
		t.Fatal("MFA enrollment action must not be treated as completed MFA")
	}
	if requests != 3 {
		t.Fatalf("expected two GET calls and one PUT call, got %d", requests)
	}
}

func TestRequireUserMFADoesNotReconfigureExistingMFA(t *testing.T) {
	requests := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_ = json.NewEncoder(w).Encode([]map[string]string{{"type": "otp"}})
	}))
	defer server.Close()

	admin := &KeycloakAdmin{
		BaseURL: server.URL, Realm: "global-privacy-os", ClientID: "admin",
		ClientSecret: "configured", client: server.Client(), token: "admin-token",
		expiry: time.Now().Add(time.Minute),
	}
	ready, err := admin.RequireUserMFA(t.Context(), "user-1")
	if err != nil {
		t.Fatalf("RequireUserMFA failed: %v", err)
	}
	if !ready {
		t.Fatal("existing MFA credential should be accepted")
	}
	if requests != 1 {
		t.Fatalf("expected only the credential lookup, got %d requests", requests)
	}
}
