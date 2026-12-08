package compliance

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalidInput = errors.New("invalid compliance input")
	ErrNotFound     = errors.New("compliance record not found")
	ErrConflict     = errors.New("compliance workflow conflict")

	codePattern       = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.-]{1,39}$`)
	jurisdictionRegex = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)
	hashPattern       = regexp.MustCompile(`^[a-f0-9]{64}$`)
	evidencePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:-]{1,79}$`)
)

type Framework struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Jurisdiction string `json:"jurisdiction"`
}

func Frameworks() []Framework {
	return []Framework{
		{Code: "GDPR", Name: "General Data Protection Regulation", Jurisdiction: "EU"},
		{Code: "DPDP", Name: "Digital Personal Data Protection Act and applicable Rules", Jurisdiction: "IN"},
		{Code: "CCPA_CPRA", Name: "California Consumer Privacy Act, as amended by the CPRA", Jurisdiction: "US-CA"},
		{Code: "LGPD", Name: "Lei Geral de Proteção de Dados Pessoais", Jurisdiction: "BR"},
	}
}

type Obligation struct {
	ID                     string     `json:"id"`
	OrganisationID         string     `json:"organisation_id"`
	FrameworkCode          string     `json:"framework_code"`
	JurisdictionCode       string     `json:"jurisdiction_code"`
	RegulatoryObligationID string     `json:"regulatory_obligation_id,omitempty"`
	Code                   string     `json:"code"`
	Title                  string     `json:"title"`
	Requirement            string     `json:"requirement"`
	SourceCitation         string     `json:"source_citation"`
	SourceURL              string     `json:"source_url"`
	EffectiveFrom          time.Time  `json:"effective_from"`
	EffectiveTo            *time.Time `json:"effective_to,omitempty"`
	Status                 string     `json:"status"`
	CreatedBy              string     `json:"created_by"`
	ReviewedBy             string     `json:"reviewed_by,omitempty"`
	ReviewRationale        string     `json:"review_rationale,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
}

type ObligationInput struct {
	OrganisationID         string     `json:"organisation_id"`
	FrameworkCode          string     `json:"framework_code"`
	JurisdictionCode       string     `json:"jurisdiction_code"`
	RegulatoryObligationID string     `json:"regulatory_obligation_id,omitempty"`
	Code                   string     `json:"code"`
	Title                  string     `json:"title"`
	Requirement            string     `json:"requirement"`
	SourceCitation         string     `json:"source_citation"`
	SourceURL              string     `json:"source_url"`
	EffectiveFrom          time.Time  `json:"effective_from"`
	EffectiveTo            *time.Time `json:"effective_to,omitempty"`
}

type ObligationReview struct {
	ID        string `json:"id"`
	Decision  string `json:"decision"`
	Rationale string `json:"rationale"`
}

type Control struct {
	ID                   string     `json:"id"`
	OrganisationID       string     `json:"organisation_id"`
	Code                 string     `json:"code"`
	Title                string     `json:"title"`
	Description          string     `json:"description"`
	ControlType          string     `json:"control_type"`
	OwnerSubject         string     `json:"owner_subject"`
	ImplementationStatus string     `json:"implementation_status"`
	RequiredEvidence     []string   `json:"required_evidence"`
	DueAt                *time.Time `json:"due_at,omitempty"`
	CreatedBy            string     `json:"created_by"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type ControlInput struct {
	OrganisationID       string     `json:"organisation_id"`
	Code                 string     `json:"code"`
	Title                string     `json:"title"`
	Description          string     `json:"description"`
	ControlType          string     `json:"control_type"`
	OwnerSubject         string     `json:"owner_subject"`
	ImplementationStatus string     `json:"implementation_status"`
	RequiredEvidence     []string   `json:"required_evidence"`
	DueAt                *time.Time `json:"due_at,omitempty"`
}

type ControlStatusInput struct {
	OrganisationID       string `json:"organisation_id"`
	ControlID            string `json:"control_id"`
	ImplementationStatus string `json:"implementation_status"`
	Rationale            string `json:"rationale"`
}

type ControlOwnerInput struct {
	OrganisationID string `json:"organisation_id"`
	ControlID      string `json:"control_id"`
	OwnerSubject   string `json:"owner_subject"`
	Rationale      string `json:"rationale"`
}

type Mapping struct {
	ID              string    `json:"id"`
	OrganisationID  string    `json:"organisation_id"`
	ObligationID    string    `json:"obligation_id"`
	ControlID       string    `json:"control_id"`
	Rationale       string    `json:"rationale"`
	Status          string    `json:"status"`
	CreatedBy       string    `json:"created_by"`
	ReviewedBy      string    `json:"reviewed_by,omitempty"`
	ReviewRationale string    `json:"review_rationale,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type MappingInput struct {
	OrganisationID string `json:"organisation_id"`
	ObligationID   string `json:"obligation_id"`
	ControlID      string `json:"control_id"`
	Rationale      string `json:"rationale"`
}

type MappingReview struct {
	ID        string `json:"id"`
	Decision  string `json:"decision"`
	Rationale string `json:"rationale"`
}

type Evidence struct {
	ID              string     `json:"id"`
	OrganisationID  string     `json:"organisation_id"`
	ControlID       string     `json:"control_id"`
	RequirementCode string     `json:"requirement_code"`
	SourceReference string     `json:"source_reference"`
	ContentHash     string     `json:"content_hash"`
	ValidUntil      *time.Time `json:"valid_until,omitempty"`
	Status          string     `json:"status"`
	CreatedBy       string     `json:"created_by"`
	ReviewedBy      string     `json:"reviewed_by,omitempty"`
	ReviewRationale string     `json:"review_rationale,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

type EvidenceInput struct {
	OrganisationID  string     `json:"organisation_id"`
	ControlID       string     `json:"control_id"`
	RequirementCode string     `json:"requirement_code"`
	SourceReference string     `json:"source_reference"`
	ContentHash     string     `json:"content_hash"`
	ValidUntil      *time.Time `json:"valid_until,omitempty"`
}

type EvidenceReview struct {
	ID        string `json:"id"`
	Decision  string `json:"decision"`
	Rationale string `json:"rationale"`
}

type ControlEvidenceResult struct {
	ControlID            string                      `json:"control_id"`
	ControlCode          string                      `json:"control_code"`
	ImplementationStatus string                      `json:"implementation_status"`
	EvidenceRequirements []string                    `json:"evidence_requirements"`
	VerifiedEvidence     []VerifiedEvidenceReference `json:"verified_evidence"`
	MissingEvidence      []string                    `json:"missing_evidence"`
}

type VerifiedEvidenceReference struct {
	RequirementCode string `json:"requirement_code"`
	EvidenceID      string `json:"evidence_id"`
}

type ObligationResult struct {
	ObligationID string                  `json:"obligation_id"`
	Code         string                  `json:"code"`
	Title        string                  `json:"title"`
	Status       string                  `json:"status"`
	Reasons      []string                `json:"reasons"`
	Controls     []ControlEvidenceResult `json:"controls"`
}

type Assessment struct {
	ID                   string             `json:"id"`
	OrganisationID       string             `json:"organisation_id"`
	FrameworkCode        string             `json:"framework_code"`
	AssessedAt           time.Time          `json:"assessed_at"`
	AssessedBy           string             `json:"assessed_by"`
	Supported            int                `json:"supported"`
	Gaps                 int                `json:"gaps"`
	InsufficientEvidence int                `json:"insufficient_evidence"`
	NotAssessed          int                `json:"not_assessed"`
	Results              []ObligationResult `json:"results"`
}

type AssessmentInput struct {
	OrganisationID string `json:"organisation_id"`
	FrameworkCode  string `json:"framework_code"`
}

type RemediationPlan struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	ObligationID   string    `json:"obligation_id"`
	ControlID      string    `json:"control_id,omitempty"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	AssignedTo     string    `json:"assigned_to"`
	DueAt          time.Time `json:"due_at"`
	Status         string    `json:"status"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

type RemediationPlanInput struct {
	OrganisationID string    `json:"organisation_id"`
	ObligationID   string    `json:"obligation_id"`
	ControlID      string    `json:"control_id,omitempty"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	AssignedTo     string    `json:"assigned_to"`
	DueAt          time.Time `json:"due_at"`
}

type RemediationTask struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	PlanID         string    `json:"plan_id"`
	Title          string    `json:"title"`
	AssignedTo     string    `json:"assigned_to"`
	DueAt          time.Time `json:"due_at"`
	Status         string    `json:"status"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type RemediationTaskInput struct {
	OrganisationID string    `json:"organisation_id"`
	PlanID         string    `json:"plan_id"`
	Title          string    `json:"title"`
	AssignedTo     string    `json:"assigned_to"`
	DueAt          time.Time `json:"due_at"`
}

type RemediationTaskAction struct {
	OrganisationID string `json:"organisation_id"`
	TaskID         string `json:"task_id"`
	Status         string `json:"status"`
	Rationale      string `json:"rationale"`
}

type Report struct {
	OrganisationID      string         `json:"organisation_id"`
	FrameworkCode       string         `json:"framework_code"`
	LatestAssessment    *Assessment    `json:"latest_assessment,omitempty"`
	ObligationCounts    map[string]int `json:"obligation_counts"`
	OpenRemediations    int            `json:"open_remediations"`
	OverdueRemediations int            `json:"overdue_remediations"`
	GeneratedAt         time.Time      `json:"generated_at"`
}

func classifyObligation(item ObligationResult) ObligationResult {
	if len(item.Controls) == 0 {
		item.Status = "not_assessed"
		item.Reasons = []string{"no independently reviewed control mapping is available"}
		return item
	}
	gap, insufficient, evidenceMissing := false, false, false
	for _, control := range item.Controls {
		switch control.ImplementationStatus {
		case "not_implemented", "planned", "ineffective":
			gap = true
		case "not_applicable":
			insufficient = true
		case "implemented":
			if len(control.MissingEvidence) > 0 ||
				len(control.VerifiedEvidence) != len(control.EvidenceRequirements) {
				insufficient = true
			}
		default:
			insufficient = true
		}
		if len(control.MissingEvidence) > 0 ||
			control.ImplementationStatus == "implemented" &&
				len(control.VerifiedEvidence) != len(control.EvidenceRequirements) {
			evidenceMissing = true
		}
	}
	switch {
	case gap:
		item.Status = "gap"
		item.Reasons = []string{"at least one mapped control is not implemented or is ineffective"}
		if evidenceMissing {
			item.Reasons = append(item.Reasons, "one or more controls also lack current independently verified evidence")
		}
	case insufficient:
		item.Status = "insufficient_evidence"
		item.Reasons = []string{"implementation status and current verified evidence do not establish control effectiveness"}
	default:
		item.Status = "supported"
		item.Reasons = []string{"all approved mappings have implemented controls and current independently verified evidence"}
	}
	return item
}

type Store interface {
	ListObligations(context.Context, string, string, string) ([]Obligation, error)
	CreateObligation(context.Context, string, string, ObligationInput) (Obligation, error)
	ReviewObligation(context.Context, string, string, ObligationReview) (Obligation, error)
	ListControls(context.Context, string, string) ([]Control, error)
	CreateControl(context.Context, string, string, ControlInput) (Control, error)
	UpdateControlStatus(context.Context, string, string, ControlStatusInput) (Control, error)
	UpdateControlOwner(context.Context, string, string, ControlOwnerInput) (Control, error)
	ListMappings(context.Context, string, string) ([]Mapping, error)
	CreateMapping(context.Context, string, string, MappingInput) (Mapping, error)
	ReviewMapping(context.Context, string, string, MappingReview) (Mapping, error)
	ListEvidence(context.Context, string, string, string) ([]Evidence, error)
	CreateEvidence(context.Context, string, string, EvidenceInput) (Evidence, error)
	ReviewEvidence(context.Context, string, string, EvidenceReview) (Evidence, error)
	Assess(context.Context, string, string, AssessmentInput) (Assessment, error)
	ListAssessments(context.Context, string, string, string) ([]Assessment, error)
	CreateRemediationPlan(context.Context, string, string, RemediationPlanInput) (RemediationPlan, error)
	ListRemediationPlans(context.Context, string, string) ([]RemediationPlan, error)
	CreateRemediationTask(context.Context, string, string, RemediationTaskInput) (RemediationTask, error)
	UpdateRemediationTask(context.Context, string, string, RemediationTaskAction) (RemediationTask, error)
	ListRemediationTasks(context.Context, string, string, string) ([]RemediationTask, error)
	Report(context.Context, string, string, string, time.Time) (Report, error)
	ListAudit(context.Context, string, string, int) ([]map[string]interface{}, error)
}

func ValidateObligation(input ObligationInput) error {
	if !validUUID(input.OrganisationID) || !codePattern.MatchString(input.FrameworkCode) ||
		!jurisdictionRegex.MatchString(input.JurisdictionCode) || !codePattern.MatchString(input.Code) ||
		!bounded(input.Title, 1, 200) || !bounded(input.Requirement, 10, 8000) ||
		!bounded(input.SourceCitation, 1, 500) || !validHTTPS(input.SourceURL) ||
		input.EffectiveFrom.IsZero() ||
		input.EffectiveTo != nil && !input.EffectiveTo.After(input.EffectiveFrom) ||
		input.RegulatoryObligationID != "" && !validUUID(input.RegulatoryObligationID) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateControl(input ControlInput) error {
	if !validUUID(input.OrganisationID) || !codePattern.MatchString(input.Code) ||
		!bounded(input.Title, 1, 200) || !bounded(input.Description, 1, 4000) ||
		!oneOf(input.ControlType, "technical", "organisational") ||
		!bounded(input.OwnerSubject, 1, 200) ||
		!oneOf(input.ImplementationStatus, "not_implemented", "planned", "implemented", "ineffective", "not_applicable") ||
		len(input.RequiredEvidence) == 0 || len(input.RequiredEvidence) > 30 {
		return ErrInvalidInput
	}
	seen := map[string]bool{}
	for _, requirement := range input.RequiredEvidence {
		if !evidencePattern.MatchString(requirement) || seen[requirement] {
			return ErrInvalidInput
		}
		seen[requirement] = true
	}
	return nil
}

func ValidateControlStatus(input ControlStatusInput) error {
	return validateAction(input.OrganisationID, input.ControlID, input.ImplementationStatus,
		[]string{"not_implemented", "planned", "implemented", "ineffective", "not_applicable"}, input.Rationale)
}

func ValidateControlOwner(input ControlOwnerInput) error {
	if !validUUID(input.OrganisationID) || !validUUID(input.ControlID) ||
		!bounded(input.OwnerSubject, 1, 200) || !bounded(input.Rationale, 10, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateMapping(input MappingInput) error {
	if !validUUID(input.OrganisationID) || !validUUID(input.ObligationID) ||
		!validUUID(input.ControlID) || !bounded(input.Rationale, 10, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateMappingReview(input MappingReview) error {
	return validateReview(input.ID, input.Decision, input.Rationale)
}

func ValidateObligationReview(input ObligationReview) error {
	return validateReview(input.ID, input.Decision, input.Rationale)
}

func ValidateEvidence(input EvidenceInput) error {
	if !validUUID(input.OrganisationID) || !validUUID(input.ControlID) ||
		!evidencePattern.MatchString(input.RequirementCode) ||
		!validEvidenceReference(input.SourceReference) || !hashPattern.MatchString(input.ContentHash) ||
		input.ValidUntil != nil && !input.ValidUntil.After(time.Now()) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateEvidenceReview(input EvidenceReview) error {
	return validateReview(input.ID, input.Decision, input.Rationale)
}

func ValidateAssessment(input AssessmentInput) error {
	return validateUUIDAndCode(input.OrganisationID, input.FrameworkCode)
}

func ValidateRemediationPlan(input RemediationPlanInput) error {
	if !validUUID(input.OrganisationID) || !validUUID(input.ObligationID) ||
		input.ControlID != "" && !validUUID(input.ControlID) ||
		!bounded(input.Title, 1, 200) || !bounded(input.Description, 10, 4000) ||
		!bounded(input.AssignedTo, 1, 200) || input.DueAt.IsZero() ||
		!input.DueAt.After(time.Now().Add(-24*time.Hour)) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRemediationTask(input RemediationTaskInput) error {
	if !validUUID(input.OrganisationID) || !validUUID(input.PlanID) ||
		!bounded(input.Title, 1, 200) || !bounded(input.AssignedTo, 1, 200) ||
		input.DueAt.IsZero() || !input.DueAt.After(time.Now().Add(-24*time.Hour)) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRemediationTaskQuery(organisationID, planID string) error {
	if !validUUID(organisationID) || planID != "" && !validUUID(planID) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRemediationTaskAction(input RemediationTaskAction) error {
	return validateAction(input.OrganisationID, input.TaskID, input.Status,
		[]string{"open", "in_progress", "blocked", "completed", "cancelled"}, input.Rationale)
}

func validateReview(id, decision, rationale string) error {
	if !validUUID(id) || !oneOf(decision, "approve", "reject") || !bounded(rationale, 10, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func validateAction(organisationID, id, status string, statuses []string, rationale string) error {
	if !validUUID(organisationID) || !validUUID(id) || !oneOf(status, statuses...) ||
		!bounded(rationale, 10, 2000) {
		return ErrInvalidInput
	}
	return nil
}

func validateUUIDAndCode(id, code string) error {
	if !validUUID(id) || !codePattern.MatchString(code) {
		return ErrInvalidInput
	}
	return nil
}

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func ValidOrganisationID(value string) bool {
	return validUUID(value)
}

func validHTTPS(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && strings.EqualFold(parsed.Scheme, "https") && parsed.Host != "" && parsed.User == nil
}

func validEvidenceReference(value string) bool {
	if len(value) > 1000 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\r\n\t") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil {
		return false
	}
	return parsed.Host != "" && parsed.RawQuery == "" && parsed.Fragment == "" &&
		(strings.EqualFold(parsed.Scheme, "https") || parsed.Scheme == "s3" ||
			parsed.Scheme == "azure" || parsed.Scheme == "vault")
}

func bounded(value string, min, max int) bool {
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
