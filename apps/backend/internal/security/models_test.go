package security

import (
	"strings"
	"testing"
	"time"
)

func TestSecurityResourceValidationRejectsUnsafeIntegrationAndSecretFields(t *testing.T) {
	input := ResourceInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		Kind:           "siem_integration",
		Name:           "Splunk production",
		Description:    "Tenant SIEM event connector.",
		Details: map[string]interface{}{
			"provider":             "splunk_hec",
			"endpoint":             "https://siem.example.test/services/collector",
			"credential_reference": "vault://security/splunk-hec",
		},
	}
	if err := ValidateResource(input); err != nil {
		t.Fatalf("valid SIEM integration rejected: %v", err)
	}
	input.Details["endpoint"] = "http://127.0.0.1:8080/collector"
	if ValidateResource(input) == nil {
		t.Fatal("non-HTTPS SIEM endpoints must be rejected")
	}
	input.Details["endpoint"] = "https://siem.example.test/services/collector"
	input.Details["api_token"] = "raw-secret-value"
	if ValidateResource(input) == nil {
		t.Fatal("raw secret-like detail fields must be rejected")
	}
}

func TestSecurityAccessRequestsAreTimeBoundAndLeastPrivilege(t *testing.T) {
	input := AccessRequestInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		Subject:        "user-subject",
		RoleCode:       "security-admin",
		Reason:         "Need to administer tenant security settings.",
		Privileged:     false,
		ExpiresAt:      time.Now().Add(24 * time.Hour),
	}
	if ValidateAccessRequest(input) == nil {
		t.Fatal("security-admin requests must be explicitly privileged")
	}
	input.Privileged = true
	input.ExpiresAt = time.Now().Add(31 * 24 * time.Hour)
	if ValidateAccessRequest(input) == nil {
		t.Fatal("privileged grants must expire within 30 days")
	}
	input.ExpiresAt = time.Now().Add(24 * time.Hour)
	if err := ValidateAccessRequest(input); err != nil {
		t.Fatalf("valid time-bound privileged request rejected: %v", err)
	}
}

func TestSecurityEventRejectsPersonalAndCredentialPayloadKeys(t *testing.T) {
	input := SecurityEventInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		Source:         "siem",
		EventType:      "authentication_failure",
		Severity:       "high",
		Details:        map[string]interface{}{"event_count": 1, "token_value": "must-not-be-recorded"},
	}
	if ValidateSecurityEvent(input) == nil {
		t.Fatal("security events must reject credential-bearing details")
	}
	input.Details = map[string]interface{}{"event_count": 1, "rule_id": "auth-01"}
	if err := ValidateSecurityEvent(input); err != nil {
		t.Fatalf("safe event metadata rejected: %v", err)
	}
}

func TestMaskPreservesOnlyConfiguredTrailingRunes(t *testing.T) {
	if got := Mask("user@example.test", 4); got != "*************test" {
		t.Fatalf("unexpected masked value: %q", got)
	}
	if got := Mask("短い", 4); got != "*い" {
		t.Fatalf("short input must retain at least one masked rune, got %q", got)
	}
	if strings.Contains(Mask("sensitive", 0), "sensitive") {
		t.Fatal("fully masked output leaked input")
	}
}
