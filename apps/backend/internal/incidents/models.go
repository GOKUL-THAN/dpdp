package incidents

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"
)

var (
	ErrInvalidInput = errors.New("invalid incident input")
	ErrNotFound     = errors.New("incident record not found")
	ErrConflict     = errors.New("incident workflow conflicts with current state")

	hashPattern         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)
)

type Incident struct {
	ID                 string     `json:"id"`
	OrganisationID     string     `json:"organisation_id"`
	Reference          string     `json:"reference"`
	Title              string     `json:"title"`
	Description        string     `json:"description"`
	Source             string     `json:"source"`
	Status             string     `json:"status"`
	Severity           string     `json:"severity"`
	Reportability      string     `json:"reportability"`
	RiskLevel          string     `json:"risk_level"`
	AwarenessAt        *time.Time `json:"awareness_at,omitempty"`
	AssignedDepartment string     `json:"assigned_department,omitempty"`
	AssignedTo         string     `json:"assigned_to,omitempty"`
	RootCause          string     `json:"root_cause,omitempty"`
	Remediation        string     `json:"remediation,omitempty"`
	LessonsLearned     string     `json:"lessons_learned,omitempty"`
	ClosedAt           *time.Time `json:"closed_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	CreatedBy          string     `json:"-"`
}

type IncidentInput struct {
	OrganisationID string `json:"organisation_id"`
	AlertID        string `json:"alert_id"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Source         string `json:"source"`
}

func ValidateExtension(ruleAllows bool, original, proposed time.Time, reference, evidenceHash string) error {
	if !ruleAllows || original.IsZero() || proposed.IsZero() || !proposed.After(original) ||
		strings.TrimSpace(reference) == "" || len(reference) > 1000 || !hashPattern.MatchString(evidenceHash) {
		return ErrInvalidInput
	}
	return nil
}

type Alert struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	IncidentID     string    `json:"incident_id,omitempty"`
	Source         string    `json:"source"`
	ExternalID     string    `json:"external_id"`
	Title          string    `json:"title"`
	Details        string    `json:"details"`
	PayloadHash    string    `json:"payload_hash"`
	ReceivedAt     time.Time `json:"received_at"`
	CreatedBy      string    `json:"created_by,omitempty"`
}

type AlertInput struct {
	OrganisationID string `json:"organisation_id"`
	IncidentID     string `json:"incident_id"`
	Source         string `json:"source"`
	ExternalID     string `json:"external_id"`
	Title          string `json:"title"`
	Details        string `json:"details"`
	PayloadHash    string `json:"payload_hash"`
}

type Target struct {
	ID             string    `json:"id"`
	IncidentID     string    `json:"incident_id"`
	TargetType     string    `json:"target_type"`
	Reference      string    `json:"reference"`
	Description    string    `json:"description"`
	DataCategories []string  `json:"data_categories,omitempty"`
	EstimatedCount *int64    `json:"estimated_count,omitempty"`
	CreatedBy      string    `json:"created_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type TargetInput struct {
	IncidentID     string   `json:"incident_id"`
	TargetType     string   `json:"target_type"`
	Reference      string   `json:"reference"`
	Description    string   `json:"description"`
	DataCategories []string `json:"data_categories"`
	EstimatedCount *int64   `json:"estimated_count"`
}

type Event struct {
	ID         string                 `json:"id"`
	IncidentID string                 `json:"incident_id"`
	EventType  string                 `json:"event_type"`
	Actor      string                 `json:"actor"`
	OccurredAt time.Time              `json:"occurred_at"`
	RecordedAt time.Time              `json:"recorded_at"`
	Details    map[string]interface{} `json:"details"`
}

type Evidence struct {
	ID                string    `json:"id"`
	IncidentID        string    `json:"incident_id"`
	EvidenceType      string    `json:"evidence_type"`
	Description       string    `json:"description"`
	ExternalReference string    `json:"external_reference"`
	ContentHash       string    `json:"content_hash"`
	CreatedBy         string    `json:"created_by,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type EvidenceInput struct {
	IncidentID        string `json:"incident_id"`
	EvidenceType      string `json:"evidence_type"`
	Description       string `json:"description"`
	ExternalReference string `json:"external_reference"`
	ContentHash       string `json:"content_hash"`
}

type WorkflowAction struct {
	IncidentID     string    `json:"incident_id"`
	Action         string    `json:"action"`
	Note           string    `json:"note"`
	OccurredAt     time.Time `json:"occurred_at"`
	Severity       string    `json:"severity"`
	RiskLevel      string    `json:"risk_level"`
	Department     string    `json:"department"`
	Assignee       string    `json:"assignee"`
	RootCause      string    `json:"root_cause"`
	Remediation    string    `json:"remediation"`
	LessonsLearned string    `json:"lessons_learned"`
	EvidenceRef    string    `json:"evidence_reference"`
	EvidenceHash   string    `json:"evidence_hash"`
}

type NotificationRule struct {
	ID                  string     `json:"id"`
	OrganisationID      string     `json:"organisation_id"`
	JurisdictionCode    string     `json:"jurisdiction_code"`
	RecipientClass      string     `json:"recipient_class"`
	LegalCitation       string     `json:"legal_citation"`
	OfficialSourceURL   string     `json:"official_source_url"`
	SourceHash          string     `json:"source_hash"`
	Version             int        `json:"version"`
	TriggerEventType    string     `json:"trigger_event_type"`
	DeadlineKind        string     `json:"deadline_kind"`
	DeadlineAmount      int        `json:"deadline_amount"`
	DeadlineUnit        string     `json:"deadline_unit"`
	EffectiveTimezone   string     `json:"effective_timezone"`
	Applicability       string     `json:"applicability"`
	ExceptionConditions string     `json:"exception_conditions"`
	ExtensionAllowed    bool       `json:"extension_allowed"`
	ExtensionTerms      string     `json:"extension_terms"`
	EffectiveFrom       *time.Time `json:"effective_from,omitempty"`
	EffectiveTo         *time.Time `json:"effective_to,omitempty"`
	ReviewStatus        string     `json:"review_status"`
	SourceVerified      bool       `json:"source_verified"`
	ReviewedBy          string     `json:"reviewed_by,omitempty"`
	Active              bool       `json:"active"`
	CreatedAt           time.Time  `json:"created_at"`
	CreatedBy           string     `json:"-"`
}

type RuleInput struct {
	OrganisationID      string     `json:"organisation_id"`
	JurisdictionCode    string     `json:"jurisdiction_code"`
	RecipientClass      string     `json:"recipient_class"`
	LegalCitation       string     `json:"legal_citation"`
	OfficialSourceURL   string     `json:"official_source_url"`
	SourceHash          string     `json:"source_hash"`
	Version             int        `json:"version"`
	TriggerEventType    string     `json:"trigger_event_type"`
	DeadlineKind        string     `json:"deadline_kind"`
	DeadlineAmount      int        `json:"deadline_amount"`
	DeadlineUnit        string     `json:"deadline_unit"`
	EffectiveTimezone   string     `json:"effective_timezone"`
	Applicability       string     `json:"applicability"`
	ExceptionConditions string     `json:"exception_conditions"`
	ExtensionAllowed    bool       `json:"extension_allowed"`
	ExtensionTerms      string     `json:"extension_terms"`
	EffectiveFrom       *time.Time `json:"effective_from"`
	EffectiveTo         *time.Time `json:"effective_to"`
}

type RuleTemplate struct {
	Code                string     `json:"code"`
	JurisdictionCode    string     `json:"jurisdiction_code"`
	RecipientClass      string     `json:"recipient_class"`
	LegalCitation       string     `json:"legal_citation"`
	OfficialSourceURL   string     `json:"official_source_url"`
	SourceHash          string     `json:"source_hash"`
	Version             int        `json:"version"`
	TriggerEventType    string     `json:"trigger_event_type"`
	DeadlineKind        string     `json:"deadline_kind"`
	DeadlineAmount      int        `json:"deadline_amount"`
	DeadlineUnit        string     `json:"deadline_unit"`
	EffectiveTimezone   string     `json:"effective_timezone"`
	Applicability       string     `json:"applicability"`
	ExceptionConditions string     `json:"exception_conditions"`
	ExtensionAllowed    bool       `json:"extension_allowed"`
	ExtensionTerms      string     `json:"extension_terms"`
	EffectiveFrom       *time.Time `json:"effective_from,omitempty"`
	ReviewRequired      bool       `json:"review_required"`
	ActivationAllowed   bool       `json:"activation_allowed"`
	ReviewNote          string     `json:"review_note"`
}

func NotificationRuleTemplates() []RuleTemplate {
	gdprEffective := time.Date(2018, time.May, 25, 0, 0, 0, 0, time.UTC)
	indiaBreachEffective := time.Date(2027, time.May, 14, 0, 0, 0, 0, time.UTC)
	return []RuleTemplate{
		{
			Code: "gdpr_supervisory_authority", JurisdictionCode: "EU",
			RecipientClass: "supervisory_authority", LegalCitation: "Regulation (EU) 2016/679, Article 33(1), (3), and (4)",
			OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj",
			Version:           1, TriggerEventType: "awareness_established", DeadlineKind: "fixed",
			DeadlineAmount: 72, DeadlineUnit: "hours", EffectiveTimezone: "UTC", Applicability: "risk",
			ExceptionConditions: "Notification is not required where the personal data breach is unlikely to result in a risk to the rights and freedoms of natural persons. If notification is late, record the reasons; information may be provided in phases without undue further delay.",
			EffectiveFrom:       &gdprEffective, ReviewRequired: true, ActivationAllowed: false,
			ReviewNote: "Supply the hash of the official EUR-Lex source and obtain independent legal review before activation.",
		},
		{
			Code: "gdpr_affected_individuals", JurisdictionCode: "EU",
			RecipientClass: "affected_individuals", LegalCitation: "Regulation (EU) 2016/679, Article 34(1)–(3)",
			OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj",
			Version:           1, TriggerEventType: "awareness_established", DeadlineKind: "without_delay",
			EffectiveTimezone: "UTC", Applicability: "high_risk",
			ExceptionConditions: "Assess the Article 34(3) exceptions separately and document the legal basis for any exception.",
			EffectiveFrom:       &gdprEffective, ReviewRequired: true, ActivationAllowed: false,
			ReviewNote: "Supply the hash of the official EUR-Lex source and obtain independent legal review before activation.",
		},
		{
			Code: "gdpr_processor_to_controller", JurisdictionCode: "EU",
			RecipientClass: "controller", LegalCitation: "Regulation (EU) 2016/679, Article 33(2)",
			OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj",
			Version:           1, TriggerEventType: "processor_awareness_established", DeadlineKind: "without_delay",
			EffectiveTimezone: "UTC", Applicability: "confirmed_breach", EffectiveFrom: &gdprEffective,
			ReviewRequired: true, ActivationAllowed: false,
			ReviewNote: "Supply the hash of the official EUR-Lex source and obtain independent legal review before activation.",
		},
		{
			Code: "india_rule_7_affected_principals", JurisdictionCode: "IN",
			RecipientClass: "affected_individuals", LegalCitation: "Digital Personal Data Protection Rules, 2025, Rule 7(1); G.S.R. 846(E), 14 November 2025",
			OfficialSourceURL: "https://egazette.gov.in/WriteReadData/2025/267650.pdf",
			Version:           1, TriggerEventType: "awareness_established", DeadlineKind: "without_delay",
			EffectiveTimezone: "Asia/Kolkata", Applicability: "confirmed_breach", EffectiveFrom: &indiaBreachEffective,
			ReviewRequired: true, ActivationAllowed: false,
			ReviewNote: "Rule 7 takes effect on 14 May 2027 under Rule 1(2). Compute the source hash from the official Gazette and obtain independent legal review before activation.",
		},
		{
			Code: "india_rule_7_board_initial", JurisdictionCode: "IN",
			RecipientClass: "supervisory_authority", LegalCitation: "Digital Personal Data Protection Rules, 2025, Rule 7(2)(a); G.S.R. 846(E), 14 November 2025",
			OfficialSourceURL: "https://egazette.gov.in/WriteReadData/2025/267650.pdf",
			Version:           1, TriggerEventType: "awareness_established", DeadlineKind: "without_delay",
			EffectiveTimezone: "Asia/Kolkata", Applicability: "confirmed_breach", EffectiveFrom: &indiaBreachEffective,
			ReviewRequired: true, ActivationAllowed: false,
			ReviewNote: "Rule 7 takes effect on 14 May 2027 under Rule 1(2). Compute the source hash from the official Gazette and obtain independent legal review before activation.",
		},
		{
			Code: "india_rule_7_board_details", JurisdictionCode: "IN",
			RecipientClass: "supervisory_authority", LegalCitation: "Digital Personal Data Protection Rules, 2025, Rule 7(2)(b); G.S.R. 846(E), 14 November 2025",
			OfficialSourceURL: "https://egazette.gov.in/WriteReadData/2025/267650.pdf",
			Version:           1, TriggerEventType: "awareness_established", DeadlineKind: "fixed",
			DeadlineAmount: 72, DeadlineUnit: "hours", Applicability: "confirmed_breach",
			EffectiveTimezone: "Asia/Kolkata", EffectiveFrom: &indiaBreachEffective,
			ExtensionAllowed: true,
			ExtensionTerms:   "A longer period may be permitted by the Board on written request; reviewer must confirm the exact text and procedure.",
			ReviewRequired:   true, ActivationAllowed: false,
			ReviewNote: "Rule 7 takes effect on 14 May 2027 under Rule 1(2). Compute the source hash from the official Gazette and obtain independent legal review before activation.",
		},
	}
}

type RuleReview struct {
	ID             string    `json:"id"`
	Decision       string    `json:"decision"`
	Reviewer       string    `json:"reviewer"`
	SourceVerified bool      `json:"source_verified"`
	Comments       string    `json:"comments"`
	CreatedAt      time.Time `json:"created_at"`
}

type Obligation struct {
	ID                 string     `json:"id"`
	OrganisationID     string     `json:"organisation_id"`
	IncidentID         string     `json:"incident_id"`
	RuleID             string     `json:"rule_id"`
	JurisdictionCode   string     `json:"jurisdiction_code"`
	RecipientClass     string     `json:"recipient_class"`
	TriggerEventID     string     `json:"trigger_event_id"`
	TriggerAt          time.Time  `json:"trigger_at"`
	DeadlineAt         *time.Time `json:"deadline_at,omitempty"`
	ExtendedDeadlineAt *time.Time `json:"extended_deadline_at,omitempty"`
	DeadlineKind       string     `json:"deadline_kind"`
	ExtensionAllowed   bool       `json:"extension_allowed"`
	Status             string     `json:"status"`
	NotificationDraft  string     `json:"notification_draft,omitempty"`
	CreatedBy          string     `json:"created_by,omitempty"`
	ApprovedBy         string     `json:"approved_by,omitempty"`
	SentAt             *time.Time `json:"sent_at,omitempty"`
	SentReference      string     `json:"sent_reference,omitempty"`
	ExtensionReference string     `json:"extension_reference,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

type ObligationInput struct {
	IncidentID        string `json:"incident_id"`
	RuleID            string `json:"rule_id"`
	NotificationDraft string `json:"notification_draft"`
}

type ObligationAction struct {
	ID                 string    `json:"id"`
	Action             string    `json:"action"`
	NotificationDraft  string    `json:"notification_draft"`
	SentReference      string    `json:"sent_reference"`
	EvidenceHash       string    `json:"evidence_hash"`
	Comments           string    `json:"comments"`
	ExtendedDeadlineAt time.Time `json:"extended_deadline_at"`
	ExtensionReference string    `json:"extension_reference"`
}

type Store interface {
	ListIncidents(ctx context.Context, tenantID, organisationID string) ([]Incident, error)
	CreateIncident(ctx context.Context, tenantID, actor string, input IncidentInput) (Incident, error)
	ApplyAction(ctx context.Context, tenantID, organisationID, actor string, action WorkflowAction) (Incident, error)
	ListAlerts(ctx context.Context, tenantID, organisationID string) ([]Alert, error)
	IngestAlert(ctx context.Context, tenantID, actor string, input AlertInput) (Alert, error)
	ListTargets(ctx context.Context, tenantID, organisationID, incidentID string) ([]Target, error)
	AddTarget(ctx context.Context, tenantID, actor, organisationID string, input TargetInput) (Target, error)
	ListEvents(ctx context.Context, tenantID, organisationID, incidentID string) ([]Event, error)
	ListEvidence(ctx context.Context, tenantID, organisationID, incidentID string) ([]Evidence, error)
	AddEvidence(ctx context.Context, tenantID, actor, organisationID string, input EvidenceInput) (Evidence, error)
	ListRules(ctx context.Context, tenantID, organisationID, jurisdictionCode string) ([]NotificationRule, error)
	CreateRule(ctx context.Context, tenantID, actor string, input RuleInput) (NotificationRule, error)
	ReviewRule(ctx context.Context, tenantID, ruleID, reviewer string, approved, sourceVerified bool, comments string) (NotificationRule, error)
	ActivateRule(ctx context.Context, tenantID, ruleID, actor string, active bool) (NotificationRule, error)
	ListObligations(ctx context.Context, tenantID, organisationID, incidentID string) ([]Obligation, error)
	CreateObligation(ctx context.Context, tenantID, actor string, input ObligationInput) (Obligation, error)
	ApplyObligationAction(ctx context.Context, tenantID, actor string, action ObligationAction) (Obligation, error)
}

func ValidateIncident(input IncidentInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.Title) == "" ||
		len(input.Title) > 250 || strings.TrimSpace(input.Description) == "" ||
		len(input.Description) > 10000 || strings.TrimSpace(input.Source) == "" || len(input.Source) > 120 {
		return ErrInvalidInput
	}
	return nil
}

func ValidateAlert(input AlertInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.Source) == "" ||
		len(input.Source) > 120 || strings.TrimSpace(input.ExternalID) == "" ||
		len(input.ExternalID) > 300 || strings.TrimSpace(input.Title) == "" ||
		len(input.Title) > 250 || len(input.Details) > 10000 || !hashPattern.MatchString(input.PayloadHash) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateTarget(input TargetInput) error {
	if strings.TrimSpace(input.IncidentID) == "" || (input.TargetType != "system" && input.TargetType != "data") ||
		strings.TrimSpace(input.Reference) == "" || len(input.Reference) > 500 ||
		len(input.Description) > 4000 || (input.EstimatedCount != nil && *input.EstimatedCount < 0) {
		return ErrInvalidInput
	}
	for _, category := range input.DataCategories {
		if strings.TrimSpace(category) == "" || len(category) > 120 {
			return ErrInvalidInput
		}
	}
	return nil
}

func ValidateEvidence(input EvidenceInput) error {
	if strings.TrimSpace(input.IncidentID) == "" || strings.TrimSpace(input.EvidenceType) == "" ||
		len(input.EvidenceType) > 120 || strings.TrimSpace(input.Description) == "" ||
		len(input.Description) > 2000 || strings.TrimSpace(input.ExternalReference) == "" ||
		len(input.ExternalReference) > 1000 || !hashPattern.MatchString(input.ContentHash) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRule(input RuleInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || !jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		!isRecipientClass(input.RecipientClass) || strings.TrimSpace(input.LegalCitation) == "" ||
		len(input.LegalCitation) > 500 || !hashPattern.MatchString(input.SourceHash) || input.Version < 1 ||
		!isTriggerEventType(input.TriggerEventType) || !isApplicability(input.Applicability) ||
		strings.TrimSpace(input.EffectiveTimezone) == "" ||
		len(input.ExceptionConditions) > 2000 ||
		len(input.ExtensionTerms) > 1000 {
		return ErrInvalidInput
	}
	if _, err := time.LoadLocation(input.EffectiveTimezone); err != nil {
		return fmt.Errorf("%w: effective timezone must be a valid IANA timezone", ErrInvalidInput)
	}
	source, err := url.Parse(input.OfficialSourceURL)
	if err != nil || source.Scheme != "https" || source.Host == "" || source.User != nil {
		return fmt.Errorf("%w: official legal source must use HTTPS", ErrInvalidInput)
	}
	switch input.DeadlineKind {
	case "without_delay":
		if input.DeadlineAmount != 0 || input.DeadlineUnit != "" {
			return fmt.Errorf("%w: without-delay rules must not claim a numeric deadline", ErrInvalidInput)
		}
	case "fixed":
		if input.DeadlineAmount < 1 || input.DeadlineAmount > 10000 ||
			(input.DeadlineUnit != "hours" && input.DeadlineUnit != "calendar_days") {
			return fmt.Errorf("%w: fixed deadline requires an explicit supported unit and amount", ErrInvalidInput)
		}
	default:
		return ErrInvalidInput
	}
	if input.ExtensionAllowed != (strings.TrimSpace(input.ExtensionTerms) != "") ||
		(input.ExtensionAllowed && input.DeadlineKind != "fixed") {
		return fmt.Errorf("%w: extension terms must be explicitly present only when extensions are allowed", ErrInvalidInput)
	}
	if input.EffectiveFrom != nil && input.EffectiveTo != nil && input.EffectiveTo.Before(*input.EffectiveFrom) {
		return ErrInvalidInput
	}
	return nil
}

func isApplicability(value string) bool {
	switch value {
	case "confirmed_breach", "risk", "high_risk":
		return true
	default:
		return false
	}
}

func ComputeDeadline(triggerAt time.Time, kind string, amount int, unit, effectiveTimezone string) (*time.Time, error) {
	if triggerAt.IsZero() {
		return nil, fmt.Errorf("%w: trigger timestamp is required", ErrInvalidInput)
	}
	if kind == "without_delay" {
		if amount != 0 || unit != "" {
			return nil, fmt.Errorf("%w: without-delay rule cannot produce a numeric deadline", ErrInvalidInput)
		}
		return nil, nil
	}
	if kind != "fixed" || amount < 1 || amount > 10000 {
		return nil, ErrInvalidInput
	}
	location, err := time.LoadLocation(effectiveTimezone)
	if err != nil {
		return nil, fmt.Errorf("%w: deadline rule has an invalid IANA timezone", ErrInvalidInput)
	}
	var deadline time.Time
	switch unit {
	case "hours":
		deadline = triggerAt.Add(time.Duration(amount) * time.Hour)
	case "calendar_days":
		deadline = triggerAt.In(location).AddDate(0, 0, amount).UTC()
	default:
		return nil, ErrInvalidInput
	}
	return &deadline, nil
}

func isRecipientClass(value string) bool {
	switch value {
	case "supervisory_authority", "affected_individuals", "controller", "other_required_party":
		return true
	default:
		return false
	}
}

func isTriggerEventType(value string) bool {
	switch value {
	case "awareness_established", "processor_awareness_established", "breach_confirmed", "initial_notification_sent":
		return true
	default:
		return false
	}
}

func isSeverity(value string) bool {
	switch value {
	case "low", "moderate", "high", "critical":
		return true
	default:
		return false
	}
}

func isRiskLevel(value string) bool {
	switch value {
	case "unlikely", "risk", "high_risk":
		return true
	default:
		return false
	}
}

func ValidateWorkflowAction(action WorkflowAction) error {
	if strings.TrimSpace(action.IncidentID) == "" || len(action.Note) > 4000 {
		return ErrInvalidInput
	}
	switch action.Action {
	case "establish_awareness":
		if action.OccurredAt.IsZero() || strings.TrimSpace(action.Note) == "" {
			return ErrInvalidInput
		}
	case "establish_processor_awareness":
		if action.OccurredAt.IsZero() || strings.TrimSpace(action.Note) == "" {
			return ErrInvalidInput
		}
	case "confirm_breach", "mark_not_reportable", "mark_false_positive", "start_investigation", "close", "reopen":
		if strings.TrimSpace(action.Note) == "" {
			return ErrInvalidInput
		}
	case "classify_severity":
		if !isSeverity(action.Severity) || strings.TrimSpace(action.Note) == "" {
			return ErrInvalidInput
		}
	case "assess_risk":
		if !isRiskLevel(action.RiskLevel) || strings.TrimSpace(action.Note) == "" {
			return ErrInvalidInput
		}
	case "assign":
		if strings.TrimSpace(action.Department) == "" || strings.TrimSpace(action.Assignee) == "" {
			return ErrInvalidInput
		}
	case "record_root_cause":
		if strings.TrimSpace(action.RootCause) == "" || len(action.RootCause) > 8000 {
			return ErrInvalidInput
		}
	case "record_remediation":
		if strings.TrimSpace(action.Remediation) == "" || len(action.Remediation) > 8000 {
			return ErrInvalidInput
		}
	case "record_lessons":
		if strings.TrimSpace(action.LessonsLearned) == "" || len(action.LessonsLearned) > 8000 {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}
	if !action.OccurredAt.IsZero() && action.OccurredAt.After(time.Now().Add(5*time.Minute)) {
		return fmt.Errorf("%w: event cannot be in the future", ErrInvalidInput)
	}
	return nil
}
