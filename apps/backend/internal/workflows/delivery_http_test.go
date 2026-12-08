package workflows

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testSecretResolver struct {
	secret []byte
}

func (r testSecretResolver) Resolve(context.Context, string, string, string) ([]byte, error) {
	return r.secret, nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestVaultSecretResolverReadsKVv2Secret(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/secret/data/tenants/"+testTenantID+
			"/organisations/"+testOrganisationID+"/workflows/email" {
			t.Errorf("unexpected Vault path %q", r.URL.Path)
		}
		if r.Header.Get("X-Vault-Token") != "vault-token" {
			t.Error("Vault authentication token was not sent")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"data":{"value":"delivery-secret"}}}`)
	}))
	defer server.Close()

	resolver, err := NewVaultSecretResolver(server.URL, "vault-token")
	if err != nil {
		t.Fatalf("create resolver: %v", err)
	}
	reference := "vault://secret/data/tenants/" + testTenantID +
		"/organisations/" + testOrganisationID + "/workflows/email"
	secret, err := resolver.Resolve(context.Background(), testTenantID, testOrganisationID, reference)
	if err != nil {
		t.Fatalf("resolve Vault secret: %v", err)
	}
	if string(secret) != "delivery-secret" {
		t.Fatalf("unexpected resolved secret %q", secret)
	}
	if _, err = resolver.Resolve(context.Background(), testTenantID, testOrganisationID,
		"aws-sm://tenants/"+testTenantID+"/organisations/"+testOrganisationID+"/workflows/email"); err == nil {
		t.Fatal("Vault resolver must reject references owned by other secret managers")
	}
	if _, err = resolver.Resolve(context.Background(), testTenantID, testOrganisationID,
		"vault://secret/data/tenants/"+testTenantID+"/organisations/00000000-0000-4000-8000-000000000003/workflows/email"); err == nil {
		t.Fatal("Vault resolver must reject references outside the organisation scope")
	}
}

func TestHTTPProviderSenderUsesSecretAndIdempotencyKey(t *testing.T) {
	var requestBody map[string]string
	sender, err := NewHTTPProviderSender("email", "https://mail.example.test/send",
		testSecretResolver{secret: []byte("provider-secret-01")})
	if err != nil {
		t.Fatalf("create provider sender: %v", err)
	}
	sender.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer provider-secret-01" {
			t.Error("provider bearer credential is missing")
		}
		if r.Header.Get("Idempotency-Key") != "delivery-key-0001" {
			t.Error("provider idempotency key is missing")
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Errorf("decode provider request: %v", err)
		}
		return &http.Response{StatusCode: http.StatusAccepted, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}
	err = sender.Send(context.Background(), WorkflowNotification{
		Channel: "email", Recipient: "privacy@example.test", Subject: "Review required",
		Body: "A workflow task is ready.", IdempotencyKey: "delivery-key-0001",
		TenantID: testTenantID, OrganisationID: testOrganisationID,
		CredentialReference: "vault://secret/data/tenants/" + testTenantID +
			"/organisations/" + testOrganisationID + "/workflows/email",
	})
	if err != nil {
		t.Fatalf("deliver email: %v", err)
	}
	if requestBody["to"] != "privacy@example.test" ||
		requestBody["idempotency_key"] != "delivery-key-0001" {
		t.Fatalf("unexpected provider payload: %#v", requestBody)
	}
}

func TestWebhookSenderSignsPayloadAndRejectsPrivateIP(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	sender, err := NewWebhookDeliverySender(testSecretResolver{secret: secret})
	if err != nil {
		t.Fatalf("create webhook sender: %v", err)
	}
	sender.client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://hooks.example.test/events" {
			t.Errorf("unexpected webhook target %q", request.URL)
		}
		if request.Header.Get("Authorization") != "" {
			t.Error("webhook secret must not be sent as a bearer token")
		}
		body, readErr := io.ReadAll(request.Body)
		if readErr != nil {
			return nil, readErr
		}
		mac := hmac.New(sha256.New, secret)
		_, _ = mac.Write(body)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if request.Header.Get("X-Workflow-Signature") != expected {
			t.Error("webhook HMAC signature does not match the body")
		}
		return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader("")), Request: request}, nil
	})}
	err = sender.Send(context.Background(), WorkflowNotification{
		Channel: "webhook", Recipient: "https://hooks.example.test/events",
		Subject: "Event", Body: `{"status":"open"}`, IdempotencyKey: "webhook-key-0001",
		TenantID: testTenantID, OrganisationID: testOrganisationID,
		CredentialReference: "vault://secret/data/tenants/" + testTenantID +
			"/organisations/" + testOrganisationID + "/workflows/webhook",
	})
	if err != nil {
		t.Fatalf("deliver webhook: %v", err)
	}

	for _, address := range []string{"127.0.0.1", "10.0.0.1", "100.64.1.1", "::1", "fd00::1"} {
		if isPublicDestinationIP(net.ParseIP(address)) {
			t.Errorf("restricted IP %s was allowed for webhook delivery", address)
		}
	}
	if !isPublicDestinationIP(net.ParseIP("1.1.1.1")) {
		t.Fatal("public unicast IP was unexpectedly blocked")
	}
}
