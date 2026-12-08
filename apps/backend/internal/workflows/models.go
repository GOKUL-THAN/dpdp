package workflows

import (
	"context"
	"errors"
	"net"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
)

var (
	ErrInvalidInput = errors.New("invalid workflow input")
	ErrNotFound     = errors.New("workflow resource not found")
	ErrConflict     = errors.New("workflow state conflict")

	idPattern          = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
	codePattern        = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,79}$`)
	templatePattern    = regexp.MustCompile(`\{\{([a-z][a-z0-9_.]{0,99})\}\}`)
	secretRefPattern   = regexp.MustCompile(`^(secret|vault|aws-sm|azure-kv|gcp-sm)://[A-Za-z0-9._:/-]{1,250}$`)
	phonePattern       = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	workflowDomains    = map[string]bool{"consent": true, "deletion": true, "rights": true, "incident": true, "vendor": true, "audit": true, "custom": true}
	workflowEventTypes = map[string]string{
		"consent.consent_granted":                "consent",
		"consent.consent_withdrawn":              "consent",
		"consent.consent_expired":                "consent",
		"consent.preference_changed":             "consent",
		"deletion.request_status_changed":        "deletion",
		"rights.request_status_changed":          "rights",
		"incident.status_changed":                "incident",
		"vendor.status_changed":                  "vendor",
		"vendor.assessment_status_changed":       "vendor",
		"audit.project_status_changed":           "audit",
		"audit.finding_status_changed":           "audit",
		"audit.corrective_action_status_changed": "audit",
	}
	allowedPayloadFields = map[string]bool{
		"entity_id": true, "entity_type": true, "status": true, "event_type": true,
		"severity": true, "risk_level": true, "source": true, "priority": true,
	}
	allowedConditionPaths = map[string]bool{
		"entity_id": true, "entity_type": true, "status": true, "event_type": true,
		"severity": true, "risk_level": true, "source": true, "priority": true,
	}
)

type Trigger struct {
	Type                    string `json:"type"`
	EventType               string `json:"event_type,omitempty"`
	ScheduleIntervalSeconds int    `json:"schedule_interval_seconds,omitempty"`
}

type Condition struct {
	Path     string `json:"path"`
	Operator string `json:"operator"`
	Value    any    `json:"value,omitempty"`
}

type Stage struct {
	Name                    string   `json:"name"`
	Kind                    string   `json:"kind"`
	Assignees               []string `json:"assignees"`
	CompletionPolicy        string   `json:"completion_policy"`
	SLASeconds              int      `json:"sla_seconds,omitempty"`
	EscalationAfterSeconds  int      `json:"escalation_after_seconds,omitempty"`
	EscalateTo              []string `json:"escalate_to,omitempty"`
	NotificationTemplateIDs []string `json:"notification_template_ids,omitempty"`
}

type WorkflowDefinitionInput struct {
	OrganisationID          string      `json:"organisation_id"`
	Name                    string      `json:"name"`
	Domain                  string      `json:"domain"`
	Trigger                 Trigger     `json:"trigger"`
	Conditions              []Condition `json:"conditions,omitempty"`
	Stages                  []Stage     `json:"stages"`
	NotificationTemplateIDs []string    `json:"notification_template_ids,omitempty"`
	Enabled                 bool        `json:"enabled"`
}

type WorkflowDefinition struct {
	ID             string      `json:"id"`
	OrganisationID string      `json:"organisation_id"`
	Name           string      `json:"name"`
	Domain         string      `json:"domain"`
	Trigger        Trigger     `json:"trigger"`
	Conditions     []Condition `json:"conditions,omitempty"`
	Stages         []Stage     `json:"stages"`
	Notifications  []string    `json:"notification_template_ids,omitempty"`
	Version        int         `json:"version"`
	Enabled        bool        `json:"enabled"`
	CreatedBy      string      `json:"created_by"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type NotificationTemplateInput struct {
	OrganisationID      string `json:"organisation_id"`
	Code                string `json:"code"`
	Name                string `json:"name"`
	Channel             string `json:"channel"`
	Recipient           string `json:"recipient"`
	Subject             string `json:"subject,omitempty"`
	Body                string `json:"body"`
	CredentialReference string `json:"credential_reference,omitempty"`
}

type NotificationTemplate struct {
	ID                  string    `json:"id"`
	OrganisationID      string    `json:"organisation_id"`
	Code                string    `json:"code"`
	Name                string    `json:"name"`
	Channel             string    `json:"channel"`
	Recipient           string    `json:"recipient"`
	Subject             string    `json:"subject,omitempty"`
	Body                string    `json:"body"`
	Version             int       `json:"version"`
	CreatedBy           string    `json:"created_by"`
	CreatedAt           time.Time `json:"created_at"`
	CredentialReference string    `json:"-"`
}

type EventInput struct {
	OrganisationID string         `json:"organisation_id"`
	EventType      string         `json:"event_type"`
	Payload        map[string]any `json:"payload"`
	IdempotencyKey string         `json:"idempotency_key"`
}

type WorkflowRun struct {
	ID             string         `json:"id"`
	DefinitionID   string         `json:"workflow_id"`
	OrganisationID string         `json:"organisation_id"`
	EventType      string         `json:"event_type"`
	Status         string         `json:"status"`
	CurrentStage   int            `json:"current_stage"`
	IdempotencyKey string         `json:"idempotency_key"`
	Payload        map[string]any `json:"payload"`
	StartedAt      time.Time      `json:"started_at"`
	CompletedAt    *time.Time     `json:"completed_at,omitempty"`
}

type WorkflowTask struct {
	ID             string     `json:"id"`
	RunID          string     `json:"run_id"`
	WorkflowID     string     `json:"workflow_id"`
	OrganisationID string     `json:"organisation_id"`
	StageIndex     int        `json:"stage_index"`
	StageName      string     `json:"stage_name"`
	Kind           string     `json:"kind"`
	AssignedTo     string     `json:"assigned_to"`
	Status         string     `json:"status"`
	DueAt          *time.Time `json:"due_at,omitempty"`
	EscalateAt     *time.Time `json:"escalate_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type TaskAction struct {
	OrganisationID string `json:"organisation_id"`
	Action         string `json:"action"`
	Comment        string `json:"comment,omitempty"`
}

type WorkflowHistory struct {
	ID             string         `json:"id"`
	RunID          string         `json:"run_id"`
	OrganisationID string         `json:"organisation_id"`
	EventType      string         `json:"event_type"`
	ActorSubject   string         `json:"actor_subject"`
	Details        map[string]any `json:"details"`
	CreatedAt      time.Time      `json:"created_at"`
}

type WorkflowConfigurationHistory struct {
	ID             string         `json:"id"`
	OrganisationID string         `json:"organisation_id"`
	ResourceType   string         `json:"resource_type"`
	ResourceID     string         `json:"resource_id"`
	Action         string         `json:"action"`
	Version        int            `json:"version"`
	ActorSubject   string         `json:"actor_subject"`
	Details        map[string]any `json:"details"`
	CreatedAt      time.Time      `json:"created_at"`
}

type WorkflowNotification struct {
	ID                  string     `json:"id"`
	TenantID            string     `json:"-"`
	OrganisationID      string     `json:"organisation_id"`
	RunID               string     `json:"run_id,omitempty"`
	TaskID              string     `json:"task_id,omitempty"`
	Channel             string     `json:"channel"`
	Recipient           string     `json:"recipient"`
	Subject             string     `json:"subject,omitempty"`
	Body                string     `json:"body"`
	Status              string     `json:"status"`
	IdempotencyKey      string     `json:"idempotency_key"`
	AttemptCount        int        `json:"attempt_count"`
	CreatedAt           time.Time  `json:"created_at"`
	DeliveredAt         *time.Time `json:"delivered_at,omitempty"`
	ReadAt              *time.Time `json:"read_at,omitempty"`
	CredentialReference string     `json:"-"`
}

type DeliverySender interface {
	Send(context.Context, WorkflowNotification) error
}

func ValidateDefinition(input WorkflowDefinitionInput) error {
	if !validID(input.OrganisationID) || strings.TrimSpace(input.Name) == "" ||
		len([]rune(input.Name)) > 160 || hasControl(input.Name) ||
		!workflowDomains[input.Domain] || len(input.Conditions) > 20 ||
		len(input.Stages) > 20 || len(input.NotificationTemplateIDs) > 20 {
		return ErrInvalidInput
	}
	switch input.Trigger.Type {
	case "event", "manual":
		if input.Trigger.ScheduleIntervalSeconds != 0 ||
			!validEventType(input.Domain, input.Trigger.EventType, input.Trigger.Type == "manual") {
			return ErrInvalidInput
		}
	case "schedule":
		if input.Trigger.EventType != "" || input.Trigger.ScheduleIntervalSeconds < 60 ||
			input.Trigger.ScheduleIntervalSeconds > 31536000 {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}
	for _, condition := range input.Conditions {
		if err := validCondition(condition); err != nil {
			return err
		}
	}
	for _, stage := range input.Stages {
		if strings.TrimSpace(stage.Name) == "" || len([]rune(stage.Name)) > 120 ||
			hasControl(stage.Name) || (stage.Kind != "task" && stage.Kind != "approval") ||
			(stage.CompletionPolicy != "any" && stage.CompletionPolicy != "all") ||
			len(stage.Assignees) == 0 || len(stage.Assignees) > 20 ||
			stage.SLASeconds < 0 || stage.SLASeconds > 7776000 ||
			stage.EscalationAfterSeconds < 0 || stage.EscalationAfterSeconds > 7776000 ||
			len(stage.EscalateTo) > 20 || len(stage.NotificationTemplateIDs) > 20 {
			return ErrInvalidInput
		}
		if stage.EscalationAfterSeconds > 0 && len(stage.EscalateTo) == 0 {
			return ErrInvalidInput
		}
		seenAssignees := make(map[string]bool, len(stage.Assignees))
		for _, subject := range append(append([]string(nil), stage.Assignees...), stage.EscalateTo...) {
			if strings.TrimSpace(subject) == "" || len(subject) > 200 ||
				strings.TrimSpace(subject) != subject || hasControl(subject) {
				return ErrInvalidInput
			}
		}
		for _, subject := range stage.Assignees {
			if seenAssignees[subject] {
				return ErrInvalidInput
			}
			seenAssignees[subject] = true
		}
		for _, templateID := range stage.NotificationTemplateIDs {
			if !validID(templateID) {
				return ErrInvalidInput
			}
		}
	}
	for _, templateID := range input.NotificationTemplateIDs {
		if !validID(templateID) {
			return ErrInvalidInput
		}
	}
	return nil
}

func ValidateNotificationTemplate(input NotificationTemplateInput) error {
	if !validID(input.OrganisationID) || !codePattern.MatchString(input.Code) ||
		strings.TrimSpace(input.Name) == "" || len([]rune(input.Name)) > 120 ||
		len(input.Recipient) == 0 || len(input.Recipient) > 500 ||
		len(input.Subject) > 200 || len(input.Body) == 0 || len(input.Body) > 4000 ||
		hasControl(input.Name) || hasControl(input.Recipient) || hasControl(input.Subject) ||
		hasBodyControl(input.Body) || !validTemplateFields(input.Recipient) ||
		!validTemplateFields(input.Subject) || !validTemplateFields(input.Body) {
		return ErrInvalidInput
	}
	switch input.Channel {
	case "in_app":
		if len(input.Recipient) > 200 || strings.Contains(input.Recipient, "{{") ||
			input.CredentialReference != "" {
			return ErrInvalidInput
		}
	case "email":
		if input.Subject == "" || !validEmailRecipient(input.Recipient) ||
			!validSecretReference(input.CredentialReference) {
			return ErrInvalidInput
		}
	case "sms":
		if !phonePattern.MatchString(input.Recipient) ||
			!validSecretReference(input.CredentialReference) {
			return ErrInvalidInput
		}
	case "webhook":
		if !validWebhookURL(input.Recipient) ||
			!validSecretReference(input.CredentialReference) {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}
	return nil
}

func ValidateEvent(input EventInput) error {
	if !validID(input.OrganisationID) || len(input.IdempotencyKey) < 16 ||
		len(input.IdempotencyKey) > 128 || !strings.HasPrefix(input.EventType, "custom.") ||
		!codePattern.MatchString(input.EventType) || len(input.Payload) > len(allowedPayloadFields) {
		return ErrInvalidInput
	}
	for key, value := range input.Payload {
		if !allowedPayloadFields[key] || hasControl(key) {
			return ErrInvalidInput
		}
		switch typed := value.(type) {
		case string:
			if len(typed) > 500 || hasControl(typed) {
				return ErrInvalidInput
			}
		case bool, float64, int, int64, nil:
		default:
			return ErrInvalidInput
		}
	}
	return nil
}

func validCondition(condition Condition) error {
	if !allowedConditionPaths[condition.Path] {
		return ErrInvalidInput
	}
	switch condition.Operator {
	case "exists":
		if condition.Value != nil {
			return ErrInvalidInput
		}
	case "eq", "neq", "contains":
		if !isConditionScalar(condition.Value) {
			return ErrInvalidInput
		}
		if condition.Operator == "contains" {
			if _, ok := condition.Value.(string); !ok {
				return ErrInvalidInput
			}
		}
		if condition.Operator == "contains" && condition.Value == "" {
			return ErrInvalidInput
		}
	case "in":
		values, ok := condition.Value.([]any)
		if !ok || len(values) == 0 || len(values) > 20 {
			return ErrInvalidInput
		}
		for _, value := range values {
			if !isConditionScalar(value) {
				return ErrInvalidInput
			}
		}
	default:
		return ErrInvalidInput
	}
	return nil
}

func validEventType(domain, eventType string, manual bool) bool {
	if manual {
		return domain == "custom" && strings.HasPrefix(eventType, "custom.") &&
			codePattern.MatchString(eventType)
	}
	if expectedDomain, ok := workflowEventTypes[eventType]; ok {
		return expectedDomain == domain
	}
	return false
}

func validEmailRecipient(recipient string) bool {
	address, err := mail.ParseAddress(recipient)
	return err == nil && address.Address == recipient
}

func validWebhookURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		parsed.Port() != "" && parsed.Port() != "443" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil &&
		(ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() ||
			ip.IsLinkLocalUnicast() || ip.IsMulticast()) {
		return false
	}
	return true
}

func validTemplateFields(value string) bool {
	for _, match := range templatePattern.FindAllStringSubmatch(value, -1) {
		if !strings.HasPrefix(match[1], "payload.") ||
			!allowedPayloadFields[strings.TrimPrefix(match[1], "payload.")] {
			return false
		}
	}
	withoutFields := templatePattern.ReplaceAllString(value, "")
	return !strings.Contains(withoutFields, "{{") && !strings.Contains(withoutFields, "}}")
}

func validSecretReference(value string) bool {
	return secretRefPattern.MatchString(value)
}

func validScopedSecretReference(reference, tenantID, organisationID string) bool {
	if !validID(tenantID) || !validID(organisationID) || !validSecretReference(reference) {
		return false
	}
	parsed, err := url.Parse(reference)
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	secretPath := path.Clean(path.Join(parsed.Host, parsed.Path))
	parts := strings.Split(secretPath, "/")
	scopePath := secretPath
	if parsed.Scheme == "vault" && len(parts) >= 2 {
		if parts[1] == "data" && len(parts) >= 3 {
			scopePath = path.Join(parts[2:]...)
		} else {
			scopePath = path.Join(parts[1:]...)
		}
	} else if len(parts) >= 3 && parts[1] == "data" {
		scopePath = path.Join(parts[2:]...)
	}
	prefix := path.Join("tenants", tenantID, "organisations", organisationID, "workflows") + "/"
	return strings.HasPrefix(scopePath, prefix) && len(scopePath) > len(prefix)
}

func validID(value string) bool {
	return idPattern.MatchString(value)
}

func hasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func hasBodyControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return true
		}
	}
	return false
}

func isConditionScalar(value any) bool {
	switch typed := value.(type) {
	case string:
		return len(typed) <= 500 && !hasControl(typed)
	case bool, float64, int, int64:
		return true
	default:
		return false
	}
}
