package security

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid security input")
	ErrNotFound     = errors.New("security record not found")
	ErrConflict     = errors.New("security workflow conflict")
)

type Resource struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	Kind           string                 `json:"kind"`
	Name           string                 `json:"name"`
	Description    string                 `json:"description"`
	Status         string                 `json:"status"`
	Severity       string                 `json:"severity,omitempty"`
	ExternalRef    string                 `json:"external_ref,omitempty"`
	OwnerSubject   string                 `json:"owner_subject,omitempty"`
	Details        map[string]interface{} `json:"details"`
	EvidenceRef    string                 `json:"evidence_reference,omitempty"`
	EvidenceHash   string                 `json:"evidence_hash,omitempty"`
	DueAt          *time.Time             `json:"due_at,omitempty"`
	CreatedBy      string                 `json:"created_by,omitempty"`
	ReviewedBy     string                 `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

type ResourceInput struct {
	OrganisationID string                 `json:"organisation_id"`
	Kind           string                 `json:"kind"`
	Name           string                 `json:"name"`
	Description    string                 `json:"description"`
	Severity       string                 `json:"severity,omitempty"`
	ExternalRef    string                 `json:"external_ref,omitempty"`
	OwnerSubject   string                 `json:"owner_subject,omitempty"`
	Details        map[string]interface{} `json:"details"`
	EvidenceRef    string                 `json:"evidence_reference,omitempty"`
	EvidenceHash   string                 `json:"evidence_hash,omitempty"`
	DueAt          *time.Time             `json:"due_at,omitempty"`
}

type ResourceActionInput struct {
	OrganisationID string `json:"organisation_id"`
	ResourceID     string `json:"resource_id"`
	Status         string `json:"status"`
	Rationale      string `json:"rationale"`
}

type AccessRequest struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	Subject        string    `json:"subject"`
	RoleCode       string    `json:"role_code"`
	Reason         string    `json:"reason"`
	Privileged     bool      `json:"privileged"`
	ExpiresAt      time.Time `json:"expires_at"`
	Status         string    `json:"status"`
	RequestedBy    string    `json:"requested_by"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type RoleDefinition struct {
	Code        string   `json:"code"`
	Description string   `json:"description"`
	Privileged  bool     `json:"privileged"`
	Permissions []string `json:"permissions"`
}

type AccessRequestInput struct {
	OrganisationID string    `json:"organisation_id"`
	Subject        string    `json:"subject"`
	RoleCode       string    `json:"role_code"`
	Reason         string    `json:"reason"`
	Privileged     bool      `json:"privileged"`
	ExpiresAt      time.Time `json:"expires_at"`
}

type AccessReviewInput struct {
	OrganisationID string `json:"organisation_id"`
	RequestID      string `json:"request_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
	MFAEnforced    bool   `json:"-"`
}

type AccessAssignment struct {
	ID             string     `json:"id"`
	OrganisationID string     `json:"organisation_id"`
	Subject        string     `json:"subject"`
	RoleCode       string     `json:"role_code"`
	RequestID      string     `json:"request_id"`
	Privileged     bool       `json:"privileged"`
	MFAEnforced    bool       `json:"mfa_enforced"`
	ExpiresAt      time.Time  `json:"expires_at"`
	GrantedBy      string     `json:"granted_by"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	RevokedBy      string     `json:"revoked_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type SecurityEvent struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	Source         string                 `json:"source"`
	EventType      string                 `json:"event_type"`
	Severity       string                 `json:"severity"`
	ResourceRef    string                 `json:"resource_ref,omitempty"`
	ExternalID     string                 `json:"external_id,omitempty"`
	Details        map[string]interface{} `json:"details"`
	Actor          string                 `json:"actor"`
	OccurredAt     time.Time              `json:"occurred_at"`
	CreatedAt      time.Time              `json:"created_at"`
	AcknowledgedAt *time.Time             `json:"acknowledged_at,omitempty"`
	AcknowledgedBy string                 `json:"acknowledged_by,omitempty"`
}

type SecurityEventInput struct {
	OrganisationID string                 `json:"organisation_id"`
	Source         string                 `json:"source"`
	EventType      string                 `json:"event_type"`
	Severity       string                 `json:"severity"`
	ResourceRef    string                 `json:"resource_ref,omitempty"`
	ExternalID     string                 `json:"external_id,omitempty"`
	Details        map[string]interface{} `json:"details"`
	OccurredAt     time.Time              `json:"occurred_at"`
}

type EventFilter struct {
	OrganisationID string
	After          time.Time
	Limit          int
}

type EventAckInput struct {
	OrganisationID string `json:"organisation_id"`
	EventID        string `json:"event_id"`
	Rationale      string `json:"rationale"`
}

type SecurityAuditEvent struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	EventType      string                 `json:"event_type"`
	Actor          string                 `json:"actor"`
	Details        map[string]interface{} `json:"details"`
	OccurredAt     time.Time              `json:"occurred_at"`
}

type MaskInput struct {
	Value      string `json:"value"`
	VisibleEnd int    `json:"visible_end"`
}

type MaskOutput struct {
	Masked string `json:"masked"`
}

type TokenizeInput struct {
	Value string `json:"value"`
}

type TokenizeOutput struct {
	Token     string `json:"token"`
	KeyID     string `json:"key_id"`
	Algorithm string `json:"algorithm"`
}

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
	hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	cvePattern  = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)
)

var resourceKinds = map[string][]string{
	"security_policy":     {"draft", "pending_review", "active", "rejected", "retired"},
	"control_assessment":  {"draft", "pending_review", "effective", "ineffective", "not_applicable"},
	"encryption_posture":  {"observed", "compliant", "non_compliant", "unknown"},
	"key_inventory":       {"observed", "active", "rotation_due", "disabled", "compromised"},
	"vulnerability":       {"open", "triaged", "in_progress", "accepted", "remediated", "closed"},
	"api_monitor":         {"enabled", "disabled", "degraded"},
	"siem_integration":    {"draft", "pending_review", "active", "disabled"},
	"masking_policy":      {"draft", "pending_review", "active", "rejected", "disabled"},
	"tokenization_policy": {"draft", "pending_review", "active", "rejected", "disabled"},
}

var allowedRoles = map[string]bool{
	"security-reader":   true,
	"security-analyst":  true,
	"security-auditor":  true,
	"security-operator": true,
	"security-admin":    true,
	"security-ingest":   true,
}

func Roles() []RoleDefinition {
	return []RoleDefinition{
		{Code: "security-reader", Description: "Read security resources and events.", Permissions: []string{"read"}},
		{Code: "security-analyst", Description: "Ingest events, manage findings, and use masking/tokenization.", Permissions: []string{"read", "write_findings", "ingest_events", "mask", "tokenize"}},
		{Code: "security-auditor", Description: "Read security resources, audit history, and key status.", Permissions: []string{"read", "read_audit", "read_key_status"}},
		{Code: "security-operator", Description: "Operate security monitoring and findings.", Permissions: []string{"read", "write_findings", "ingest_events", "acknowledge_events"}},
		{Code: "security-admin", Description: "Manage security roles, policies, integrations, and approvals.", Privileged: true, Permissions: []string{"read", "write", "manage_access", "approve", "read_audit", "read_key_status"}},
		{Code: "security-ingest", Description: "Ingest security events and read the normalized event feed for SIEM collection.", Permissions: []string{"ingest_events", "read_events"}},
	}
}

func ValidateResource(input ResourceInput) error {
	if !uuidPattern.MatchString(input.OrganisationID) ||
		!oneOf(input.Kind, "security_policy", "control_assessment", "encryption_posture",
			"key_inventory", "vulnerability", "api_monitor", "siem_integration",
			"masking_policy", "tokenization_policy") ||
		!bounded(input.Name, 1, 200) || !bounded(input.Description, 1, 4000) ||
		!bounded(input.ExternalRef, 0, 500) || !bounded(input.OwnerSubject, 0, 200) ||
		len(input.Details) == 0 || !safeDetails(input.Details) ||
		(input.EvidenceRef == "") != (input.EvidenceHash == "") ||
		input.EvidenceHash != "" && !hashPattern.MatchString(input.EvidenceHash) {
		return ErrInvalidInput
	}
	if input.Severity != "" && !oneOf(input.Severity, "informational", "low", "medium", "high", "critical") {
		return ErrInvalidInput
	}
	switch input.Kind {
	case "security_policy":
		if !requiredDetails(input.Details, "policy_code", "version", "scope") {
			return ErrInvalidInput
		}
	case "control_assessment":
		if !requiredDetails(input.Details, "framework", "control_code", "assessment_result") ||
			!oneOf(stringDetail(input.Details, "assessment_result"), "effective", "ineffective", "not_applicable") {
			return ErrInvalidInput
		}
	case "encryption_posture":
		if !requiredDetails(input.Details, "system", "encryption_at_rest", "encryption_in_transit", "key_reference") {
			return ErrInvalidInput
		}
		if _, ok := input.Details["encryption_at_rest"].(bool); !ok {
			return ErrInvalidInput
		}
		if _, ok := input.Details["encryption_in_transit"].(bool); !ok {
			return ErrInvalidInput
		}
	case "key_inventory":
		if !requiredDetails(input.Details, "provider", "key_reference", "rotation_interval_days") ||
			!oneOf(stringDetail(input.Details, "provider"), "vault", "aws_kms", "azure_key_vault", "gcp_kms") ||
			!validIntDetail(input.Details, "rotation_interval_days", 1, 3650) {
			return ErrInvalidInput
		}
	case "vulnerability":
		if !requiredDetails(input.Details, "asset", "finding", "discovered_at") {
			return ErrInvalidInput
		}
		if ref := input.ExternalRef; ref != "" && !cvePattern.MatchString(ref) {
			return ErrInvalidInput
		}
		if input.Severity == "" || input.DueAt == nil {
			return ErrInvalidInput
		}
	case "api_monitor":
		if !requiredDetails(input.Details, "service", "route_template", "window_seconds", "error_rate_threshold") ||
			!validIntDetail(input.Details, "window_seconds", 1, 86400) ||
			!validFloatDetail(input.Details, "error_rate_threshold", 0.001, 1) {
			return ErrInvalidInput
		}
	case "siem_integration":
		if !requiredDetails(input.Details, "provider", "endpoint", "credential_reference") ||
			!oneOf(stringDetail(input.Details, "provider"), "splunk_hec", "elastic", "generic_webhook") ||
			!validSecureEndpoint(stringDetail(input.Details, "endpoint")) ||
			!validCredentialReference(stringDetail(input.Details, "credential_reference")) {
			return ErrInvalidInput
		}
	case "masking_policy", "tokenization_policy":
		if !requiredDetails(input.Details, "data_class", "scope", "strategy") {
			return ErrInvalidInput
		}
	}
	return nil
}

func ValidateResourceAction(input ResourceActionInput) error {
	if !uuidPattern.MatchString(input.OrganisationID) || !uuidPattern.MatchString(input.ResourceID) ||
		!oneOf(input.Status, "pending_review", "active", "effective", "ineffective", "not_applicable",
			"disabled", "rejected", "triaged", "in_progress", "accepted", "remediated", "closed", "retired") ||
		!bounded(input.Rationale, 10, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateAccessRequest(input AccessRequestInput) error {
	if !uuidPattern.MatchString(input.OrganisationID) || !bounded(input.Subject, 1, 200) ||
		!allowedRoles[input.RoleCode] || !bounded(input.Reason, 10, 2000) ||
		input.ExpiresAt.IsZero() || !input.ExpiresAt.After(time.Now()) ||
		input.ExpiresAt.After(time.Now().Add(365*24*time.Hour)) {
		return ErrInvalidInput
	}
	if input.Privileged && input.ExpiresAt.After(time.Now().Add(30*24*time.Hour)) {
		return ErrInvalidInput
	}
	if !input.Privileged && oneOf(input.RoleCode, "security-admin", "security-operator") {
		return ErrInvalidInput
	}
	return nil
}

func ValidateAccessReview(input AccessReviewInput) error {
	if !uuidPattern.MatchString(input.OrganisationID) || !uuidPattern.MatchString(input.RequestID) ||
		!oneOf(input.Decision, "approved", "rejected") || !bounded(input.Rationale, 10, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateSecurityEvent(input SecurityEventInput) error {
	if !uuidPattern.MatchString(input.OrganisationID) || !bounded(input.Source, 1, 100) ||
		!bounded(input.EventType, 1, 200) ||
		!oneOf(input.Severity, "informational", "low", "medium", "high", "critical") ||
		!bounded(input.ResourceRef, 0, 500) || !bounded(input.ExternalID, 0, 200) ||
		len(input.Details) > 0 && !safeDetails(input.Details) {
		return ErrInvalidInput
	}
	if !input.OccurredAt.IsZero() && input.OccurredAt.After(time.Now().Add(5*time.Minute)) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateEventAck(input EventAckInput) error {
	if !uuidPattern.MatchString(input.OrganisationID) || !uuidPattern.MatchString(input.EventID) ||
		!bounded(input.Rationale, 5, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateMaskInput(input MaskInput) error {
	if input.Value == "" || len(input.Value) > 4096 || input.VisibleEnd < 0 || input.VisibleEnd > 4 {
		return ErrInvalidInput
	}
	return nil
}

func ValidateTokenizeInput(input TokenizeInput) error {
	if strings.TrimSpace(input.Value) == "" || len(input.Value) > 4096 {
		return ErrInvalidInput
	}
	return nil
}

func Mask(value string, visibleEnd int) string {
	runes := []rune(value)
	if visibleEnd > len(runes)-1 {
		visibleEnd = len(runes) - 1
	}
	visiblePrefix := len(runes) - visibleEnd
	if visiblePrefix < 0 {
		visiblePrefix = 0
	}
	return strings.Repeat("*", visiblePrefix) + string(runes[visiblePrefix:])
}

func ValidateTokenizationOutputKey(keyID string) error {
	if strings.TrimSpace(keyID) == "" || len(keyID) > 200 {
		return fmt.Errorf("%w: key id required", ErrInvalidInput)
	}
	return nil
}

func safeDetails(details map[string]interface{}) bool {
	raw, err := json.Marshal(details)
	if err != nil || len(raw) > 16*1024 {
		return false
	}
	return safeDetailValue(details, 0)
}

func safeDetailValue(value interface{}, depth int) bool {
	if depth > 8 {
		return false
	}
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, child := range typed {
			normalized := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
			if sensitiveDetailKey(normalized) ||
				!safeDetailValue(child, depth+1) {
				return false
			}
			if normalized == "credentialreference" {
				reference, ok := child.(string)
				if !ok || !validCredentialReference(reference) {
					return false
				}
			}
		}
	case []interface{}:
		if len(typed) > 100 {
			return false
		}
		for _, child := range typed {
			if !safeDetailValue(child, depth+1) {
				return false
			}
		}
	case string:
		if len(typed) > 4000 {
			return false
		}
	case nil, bool, float64, int, int64:
	default:
		return false
	}
	return true
}

func sensitiveDetailKey(key string) bool {
	if key == "credentialreference" {
		return false
	}
	for _, pattern := range []string{
		"password", "token", "secret", "authorization", "credential", "apikey", "privatekey",
		"email", "phone", "address", "personaldata", "rawvalue", "ssn", "nationalid",
		"passport", "biometric", "dateofbirth", "creditcard", "cardnumber", "accountnumber",
		"username", "subject",
	} {
		if strings.Contains(key, pattern) {
			return true
		}
	}
	return false
}

func validSecureEndpoint(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" ||
		parsed.Fragment != "" || !strings.EqualFold(parsed.Scheme, "https") {
		return false
	}
	return true
}

func validCredentialReference(value string) bool {
	if !strings.HasPrefix(value, "vault://") || len(value) > 250 {
		return false
	}
	path := strings.TrimPrefix(value, "vault://")
	if path == "" || strings.Contains(path, "..") || strings.ContainsAny(path, " \t\r\n?#") {
		return false
	}
	return true
}

func requiredDetails(details map[string]interface{}, keys ...string) bool {
	for _, key := range keys {
		value, ok := details[key]
		if !ok || value == nil || value == "" {
			return false
		}
	}
	return true
}

func stringDetail(details map[string]interface{}, key string) string {
	value, _ := details[key].(string)
	return value
}

func validIntDetail(details map[string]interface{}, key string, min, max int) bool {
	switch value := details[key].(type) {
	case float64:
		return value == float64(int(value)) && int(value) >= min && int(value) <= max
	case int:
		return value >= min && value <= max
	default:
		return false
	}
}

func validFloatDetail(details map[string]interface{}, key string, min, max float64) bool {
	switch value := details[key].(type) {
	case float64:
		return value >= min && value <= max
	case int:
		return float64(value) >= min && float64(value) <= max
	default:
		return false
	}
}

func bounded(value string, min, max int) bool {
	if min == 0 && value == "" {
		return true
	}
	return len(strings.TrimSpace(value)) >= min && len(value) <= max
}

func oneOf(value string, choices ...string) bool {
	for _, choice := range choices {
		if value == choice {
			return true
		}
	}
	return false
}

func IsRoleCode(value string) bool {
	return allowedRoles[value]
}
