package security

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVaultTransitTokenizesWithTenantDomainSeparationAndReturnsMetadataOnly(t *testing.T) {
	var encodedInput string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "test-vault-token" {
			t.Errorf("Vault token header missing")
		}
		switch {
		case r.URL.Path == "/v1/transit/hmac/privacy-key/sha2-256":
			var request struct {
				Input string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Error(err)
			}
			encodedInput = request.Input
			_, _ = io.WriteString(w, `{"data":{"hmac":"vault:v1:opaque-token"}}`)
		case r.URL.Path == "/v1/transit/keys/privacy-key":
			_, _ = io.WriteString(w, `{"data":{"type":"hmac","latest_version":3,"exportable":false,"key_material":"must-not-leak"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := server.Client()
	vault := &VaultTransit{
		Address: server.URL, Token: "test-vault-token", KeyName: "privacy-key", Client: client,
	}
	output, err := vault.Tokenize(context.Background(), "tenant-1", "sensitive-value")
	if err != nil {
		t.Fatalf("Tokenize failed: %v", err)
	}
	if output.Token != "vault:v1:opaque-token" || output.KeyID != "privacy-key" {
		t.Fatalf("unexpected token output: %+v", output)
	}
	decoded, err := base64.StdEncoding.DecodeString(encodedInput)
	if err != nil {
		t.Fatalf("Vault input is not base64 encoded: %v", err)
	}
	if string(decoded) != "tenant-1\x00sensitive-value" || strings.Contains(output.Token, "sensitive-value") {
		t.Fatalf("tokenization input/output did not preserve tenant domain separation")
	}

	metadata, err := vault.KeyStatus(context.Background())
	if err != nil {
		t.Fatalf("KeyStatus failed: %v", err)
	}
	if metadata["latest_version"] != float64(3) || metadata["key_material"] != nil {
		t.Fatalf("key status exposed unexpected metadata: %+v", metadata)
	}
}
