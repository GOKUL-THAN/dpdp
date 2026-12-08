package workflows

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	testOrganisationID = "00000000-0000-4000-8000-000000000001"
	testTenantID       = "00000000-0000-4000-8000-000000000002"
	testTemplateID     = "00000000-0000-4000-8000-000000000002"
)

func TestValidateDefinition(t *testing.T) {
	input := WorkflowDefinitionInput{
		OrganisationID: testOrganisationID,
		Name:           "Breach triage",
		Domain:         "incident",
		Trigger: Trigger{
			Type:      "event",
			EventType: "incident.status_changed",
		},
		Conditions: []Condition{{Path: "severity", Operator: "in", Value: []any{"high", "critical"}}},
		Stages: []Stage{{
			Name: "Incident review", Kind: "approval", Assignees: []string{"privacy-officer"},
			CompletionPolicy: "any", SLASeconds: 3600, EscalationAfterSeconds: 7200,
			EscalateTo: []string{"privacy-director"}, NotificationTemplateIDs: []string{testTemplateID},
		}},
		NotificationTemplateIDs: []string{testTemplateID},
		Enabled:                 true,
	}
	if err := ValidateDefinition(input); err != nil {
		t.Fatalf("valid incident workflow rejected: %v", err)
	}

	input.Stages[0].EscalateTo = nil
	if !errors.Is(ValidateDefinition(input), ErrInvalidInput) {
		t.Fatal("an escalation timer without an escalation recipient must be rejected")
	}
	input.Stages[0].EscalationAfterSeconds = 0
	input.Stages[0].EscalateTo = []string{"privacy-director"}
	input.Trigger.EventType = "incident.exfiltrate"
	if !errors.Is(ValidateDefinition(input), ErrInvalidInput) {
		t.Fatal("a domain workflow must not subscribe to an unregistered event type")
	}

	input.Domain = "custom"
	input.Trigger.Type = "manual"
	input.Trigger.EventType = "custom.assessment_submitted"
	if err := ValidateDefinition(input); err != nil {
		t.Fatalf("valid custom event workflow rejected: %v", err)
	}
	input.Domain = "incident"
	if !errors.Is(ValidateDefinition(input), ErrInvalidInput) {
		t.Fatal("custom triggers must not subscribe to registered domain events")
	}
	input.Domain = "custom"
	input.Stages[0].Assignees = []string{"same-subject", "same-subject"}
	if !errors.Is(ValidateDefinition(input), ErrInvalidInput) {
		t.Fatal("duplicate assignees must not create duplicate tasks")
	}
}

func TestValidateNotificationTemplate(t *testing.T) {
	for _, input := range []NotificationTemplateInput{
		{
			OrganisationID: testOrganisationID, Code: "rights.assigned",
			Name: "Rights task assigned", Channel: "in_app", Recipient: "user-123",
			Body: "A rights request task needs your review.",
		},
		{
			OrganisationID: testOrganisationID, Code: "incident.email",
			Name: "Incident alert", Channel: "email", Recipient: "privacy@example.test",
			Subject: "Incident {{payload.severity}}", Body: "A new incident is {{payload.status}}.\nPlease review.",
			CredentialReference: "vault://workflow/email",
		},
		{
			OrganisationID: testOrganisationID, Code: "vendor.webhook",
			Name: "Vendor webhook", Channel: "webhook", Recipient: "https://hooks.example.test/events",
			Body:                `{"status":"{{payload.status}}"}`,
			CredentialReference: "vault://workflow/webhook",
		},
	} {
		if err := ValidateNotificationTemplate(input); err != nil {
			t.Errorf("valid %s template rejected: %v", input.Channel, err)
		}
	}

	invalid := NotificationTemplateInput{
		OrganisationID: testOrganisationID, Code: "unsafe.webhook",
		Name: "Unsafe webhook", Channel: "webhook", Recipient: "http://127.0.0.1/admin",
		Body: "notify", CredentialReference: "vault://workflow/webhook",
	}
	if !errors.Is(ValidateNotificationTemplate(invalid), ErrInvalidInput) {
		t.Fatal("non-HTTPS webhook endpoints must be rejected")
	}
	invalid.Channel, invalid.Recipient = "email", "privacy@example.test"
	invalid.Subject, invalid.Body = "Hello", "{{environment.secret}}"
	if !errors.Is(ValidateNotificationTemplate(invalid), ErrInvalidInput) {
		t.Fatal("templates must not access environment or arbitrary execution context")
	}
	for _, endpoint := range []string{
		"https://127.0.0.1/hook",
		"https://10.1.2.3/hook",
		"https://localhost/hook",
		"https://service.internal/hook",
	} {
		invalid.Channel, invalid.Recipient, invalid.Subject = "webhook", endpoint, ""
		invalid.Body = "notify"
		if !errors.Is(ValidateNotificationTemplate(invalid), ErrInvalidInput) {
			t.Errorf("unsafe webhook endpoint %q must be rejected", endpoint)
		}
	}
}

func TestCredentialReferencesAreScopedToTenantAndOrganisation(t *testing.T) {
	reference := "vault://secret/data/tenants/" + testTenantID +
		"/organisations/" + testOrganisationID + "/workflows/email"
	if !validScopedSecretReference(reference, testTenantID, testOrganisationID) {
		t.Fatal("tenant- and organisation-scoped Vault references should be accepted")
	}
	kvV1Reference := "vault://secret/tenants/" + testTenantID +
		"/organisations/" + testOrganisationID + "/workflows/email"
	if !validScopedSecretReference(kvV1Reference, testTenantID, testOrganisationID) {
		t.Fatal("tenant- and organisation-scoped Vault KV v1 references should be accepted")
	}
	if validScopedSecretReference(reference, testOrganisationID, testTenantID) {
		t.Fatal("a secret reference must not be accepted for a different tenant or organisation")
	}
	crossScope := "vault://secret/data/tenants/" + testTenantID +
		"/organisations/" + testOrganisationID + "/workflows/../../other-org/webhook"
	if validScopedSecretReference(crossScope, testTenantID, testOrganisationID) {
		t.Fatal("a secret path that escapes its organisation scope must be rejected")
	}
}

func TestEventInputRejectsPersonalDataFields(t *testing.T) {
	input := EventInput{
		OrganisationID: testOrganisationID,
		EventType:      "custom.assessment_submitted",
		IdempotencyKey: strings.Repeat("a", 32),
		Payload:        map[string]any{"status": "pending", "priority": "high"},
	}
	if err := ValidateEvent(input); err != nil {
		t.Fatalf("valid minimal event rejected: %v", err)
	}
	input.Payload["email"] = "person@example.test"
	if !errors.Is(ValidateEvent(input), ErrInvalidInput) {
		t.Fatal("event ingestion must reject fields outside the metadata allowlist")
	}
}

func TestConditionsAndTemplateRendering(t *testing.T) {
	payload := map[string]any{"status": "open", "severity": "critical", "count": float64(3)}
	conditions := []Condition{
		{Path: "status", Operator: "neq", Value: "closed"},
		{Path: "severity", Operator: "in", Value: []any{"high", "critical"}},
		{Path: "count", Operator: "eq", Value: 3},
		{Path: "source", Operator: "exists"},
	}
	if MatchesConditions(conditions, payload) {
		t.Fatal("all configured conditions must match before a workflow starts")
	}
	conditions = conditions[:3]
	if !MatchesConditions(conditions, payload) {
		t.Fatal("valid equality and membership conditions did not match")
	}
	rendered, err := RenderTemplate("Severity={{payload.severity}}", payload)
	if err != nil || rendered != "Severity=critical" {
		t.Fatalf("template rendered incorrectly: %q, %v", rendered, err)
	}
	if _, err = RenderTemplate("Status={{payload.missing}}", payload); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("missing template fields must surface as errors")
	}
	largePayload := map[string]any{"status": strings.Repeat("x", 500)}
	if _, err = RenderTemplate(strings.Repeat("{{payload.status}}", 10), largePayload); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("rendered templates must remain within the delivery size limit")
	}
	if !reflect.DeepEqual(payload["severity"], "critical") {
		t.Fatal("template rendering must not mutate source event payload")
	}
}

func TestWorkflowMigrationPreservesTenantAndAuditBoundaries(t *testing.T) {
	migrationPath := filepath.Join("..", "..", "migrations", "000025_reusable_workflow_engine.up.sql")
	migration, err := os.ReadFile(migrationPath)
	if err != nil {
		t.Fatalf("read workflow migration: %v", err)
	}
	sql := string(migration)
	for _, required := range []string{
		"CREATE TABLE workflow_event_outbox",
		"CREATE TABLE workflow_runs",
		"CREATE TABLE workflow_tasks",
		"CREATE TABLE workflow_history",
		"CREATE TABLE workflow_notifications",
		"CREATE TABLE workflow_configuration_history",
		"FORCE ROW LEVEL SECURITY",
		"prevent_workflow_history_mutation",
		"workflow_configuration_history_append_only",
		"ON CONFLICT (tenant_id,idempotency_key) DO NOTHING",
		"'workflow-engine'",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("workflow migration missing required control %q", required)
		}
	}
	if strings.Contains(sql, "new_row->>'subject_ref'") ||
		strings.Contains(sql, "new_row->>'email'") ||
		strings.Contains(sql, "new_row->>'phone'") {
		t.Fatal("domain event payloads must not copy personal contact or subject fields")
	}
	rollbackPath := filepath.Join("..", "..", "migrations", "000025_reusable_workflow_engine.down.sql")
	rollback, err := os.ReadFile(rollbackPath)
	if err != nil {
		t.Fatalf("read workflow rollback migration: %v", err)
	}
	if !strings.Contains(string(rollback), "DROP TABLE IF EXISTS workflow_definitions") {
		t.Fatal("workflow rollback migration must remove created tables")
	}
}
