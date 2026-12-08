package vendors

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid vendor input")
	ErrNotFound     = errors.New("vendor record not found")
	ErrConflict     = errors.New("vendor workflow conflicts with current state")

	hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
	uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type Vendor struct {
	ID                      string    `json:"id"`
	OrganisationID          string    `json:"organisation_id"`
	Name                    string    `json:"name"`
	LegalName               string    `json:"legal_name"`
	CountryCode             string    `json:"country_code"`
	Region                  string    `json:"region,omitempty"`
	Website                 string    `json:"website,omitempty"`
	Role                    string    `json:"role"`
	ServiceDescription      string    `json:"service_description"`
	PrivacyContact          string    `json:"privacy_contact,omitempty"`
	SecurityContact         string    `json:"security_contact,omitempty"`
	DataCategories          []string  `json:"data_categories"`
	ProcessingJurisdictions []string  `json:"processing_jurisdictions"`
	Status                  string    `json:"status"`
	CreatedBy               string    `json:"created_by,omitempty"`
	ReviewedBy              string    `json:"reviewed_by,omitempty"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type VendorInput struct {
	OrganisationID          string   `json:"organisation_id"`
	Name                    string   `json:"name"`
	LegalName               string   `json:"legal_name"`
	CountryCode             string   `json:"country_code"`
	Region                  string   `json:"region"`
	Website                 string   `json:"website"`
	Role                    string   `json:"role"`
	ServiceDescription      string   `json:"service_description"`
	PrivacyContact          string   `json:"privacy_contact"`
	SecurityContact         string   `json:"security_contact"`
	DataCategories          []string `json:"data_categories"`
	ProcessingJurisdictions []string `json:"processing_jurisdictions"`
}

type VendorReviewInput struct {
	OrganisationID string `json:"organisation_id"`
	VendorID       string `json:"vendor_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Relationship struct {
	ID                      string    `json:"id"`
	OrganisationID          string    `json:"organisation_id"`
	ParentVendorID          string    `json:"parent_vendor_id"`
	SubprocessorVendorID    string    `json:"subprocessor_vendor_id"`
	ServiceDescription      string    `json:"service_description"`
	DataCategories          []string  `json:"data_categories"`
	ProcessingJurisdictions []string  `json:"processing_jurisdictions"`
	Status                  string    `json:"status"`
	CreatedBy               string    `json:"created_by,omitempty"`
	ReviewedBy              string    `json:"reviewed_by,omitempty"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type RelationshipInput struct {
	OrganisationID          string   `json:"organisation_id"`
	ParentVendorID          string   `json:"parent_vendor_id"`
	SubprocessorVendorID    string   `json:"subprocessor_vendor_id"`
	ServiceDescription      string   `json:"service_description"`
	DataCategories          []string `json:"data_categories"`
	ProcessingJurisdictions []string `json:"processing_jurisdictions"`
}

type RelationshipReviewInput struct {
	OrganisationID string `json:"organisation_id"`
	RelationshipID string `json:"relationship_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Contract struct {
	ID                string     `json:"id"`
	OrganisationID    string     `json:"organisation_id"`
	VendorID          string     `json:"vendor_id"`
	ContractType      string     `json:"contract_type"`
	Title             string     `json:"title"`
	ContractReference string     `json:"contract_reference"`
	DocumentReference string     `json:"document_reference"`
	ContentHash       string     `json:"content_hash"`
	EffectiveAt       time.Time  `json:"effective_at"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	AutoRenewal       bool       `json:"auto_renewal"`
	Status            string     `json:"status"`
	CreatedBy         string     `json:"created_by,omitempty"`
	ReviewedBy        string     `json:"reviewed_by,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type ContractInput struct {
	OrganisationID    string     `json:"organisation_id"`
	VendorID          string     `json:"vendor_id"`
	ContractType      string     `json:"contract_type"`
	Title             string     `json:"title"`
	ContractReference string     `json:"contract_reference"`
	DocumentReference string     `json:"document_reference"`
	ContentHash       string     `json:"content_hash"`
	EffectiveAt       time.Time  `json:"effective_at"`
	ExpiresAt         *time.Time `json:"expires_at"`
	AutoRenewal       bool       `json:"auto_renewal"`
}

type ContractActionInput struct {
	OrganisationID string `json:"organisation_id"`
	ContractID     string `json:"contract_id"`
	Action         string `json:"action"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type RiskProfile struct {
	DataSensitivity       string `json:"data_sensitivity"`
	DataVolume            string `json:"data_volume"`
	SystemCriticality     string `json:"system_criticality"`
	AccessLevel           string `json:"access_level"`
	InternationalTransfer bool   `json:"international_transfer"`
	SubprocessorCount     int    `json:"subprocessor_count"`
}

type QuestionnaireQuestion struct {
	Code     string `json:"code"`
	Prompt   string `json:"prompt"`
	Weight   int    `json:"weight"`
	AllowsNA bool   `json:"allows_not_applicable"`
}

type QuestionnaireAnswer struct {
	Code              string `json:"code"`
	Response          string `json:"response"`
	EvidenceReference string `json:"evidence_reference,omitempty"`
}

type Assessment struct {
	ID                       string                `json:"id"`
	OrganisationID           string                `json:"organisation_id"`
	VendorID                 string                `json:"vendor_id"`
	QuestionnaireVersion     string                `json:"questionnaire_version"`
	RiskProfile              RiskProfile           `json:"risk_profile"`
	Answers                  []QuestionnaireAnswer `json:"answers"`
	InherentScore            int                   `json:"inherent_score"`
	ControlMaturity          int                   `json:"control_maturity"`
	ResidualScore            int                   `json:"residual_score"`
	RiskLevel                string                `json:"risk_level"`
	Status                   string                `json:"status"`
	ReassessmentIntervalDays int                   `json:"reassessment_interval_days"`
	NextReassessmentAt       time.Time             `json:"next_reassessment_at"`
	CreatedBy                string                `json:"created_by,omitempty"`
	ReviewedBy               string                `json:"reviewed_by,omitempty"`
	CreatedAt                time.Time             `json:"created_at"`
}

const questionnaireVersion = "1"

type AssessmentInput struct {
	OrganisationID           string                `json:"organisation_id"`
	VendorID                 string                `json:"vendor_id"`
	RiskProfile              RiskProfile           `json:"risk_profile"`
	Answers                  []QuestionnaireAnswer `json:"answers"`
	ReassessmentIntervalDays int                   `json:"reassessment_interval_days"`
}

type AssessmentReviewInput struct {
	OrganisationID string `json:"organisation_id"`
	AssessmentID   string `json:"assessment_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Evidence struct {
	ID             string     `json:"id"`
	OrganisationID string     `json:"organisation_id"`
	VendorID       string     `json:"vendor_id"`
	ContractID     string     `json:"contract_id,omitempty"`
	EvidenceType   string     `json:"evidence_type"`
	Title          string     `json:"title"`
	Reference      string     `json:"reference"`
	ContentHash    string     `json:"content_hash"`
	ValidFrom      *time.Time `json:"valid_from,omitempty"`
	ValidUntil     *time.Time `json:"valid_until,omitempty"`
	CreatedBy      string     `json:"created_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type EvidenceInput struct {
	OrganisationID string     `json:"organisation_id"`
	VendorID       string     `json:"vendor_id"`
	ContractID     string     `json:"contract_id"`
	EvidenceType   string     `json:"evidence_type"`
	Title          string     `json:"title"`
	Reference      string     `json:"reference"`
	ContentHash    string     `json:"content_hash"`
	ValidFrom      *time.Time `json:"valid_from"`
	ValidUntil     *time.Time `json:"valid_until"`
}

type VendorAccess struct {
	ID              string     `json:"id"`
	OrganisationID  string     `json:"organisation_id"`
	VendorID        string     `json:"vendor_id"`
	SystemName      string     `json:"system_name"`
	Principal       string     `json:"principal"`
	AccessScope     string     `json:"access_scope"`
	AccessLevel     string     `json:"access_level"`
	TicketReference string     `json:"ticket_reference"`
	ExpiresAt       time.Time  `json:"expires_at"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	Status          string     `json:"status"`
	RequestedBy     string     `json:"requested_by,omitempty"`
	ReviewedBy      string     `json:"reviewed_by,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type VendorAccessInput struct {
	OrganisationID  string    `json:"organisation_id"`
	VendorID        string    `json:"vendor_id"`
	SystemName      string    `json:"system_name"`
	Principal       string    `json:"principal"`
	AccessScope     string    `json:"access_scope"`
	AccessLevel     string    `json:"access_level"`
	TicketReference string    `json:"ticket_reference"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type AccessActionInput struct {
	OrganisationID string `json:"organisation_id"`
	AccessID       string `json:"access_id"`
	Action         string `json:"action"`
	Rationale      string `json:"rationale"`
}

type Remediation struct {
	ID                  string    `json:"id"`
	OrganisationID      string    `json:"organisation_id"`
	VendorID            string    `json:"vendor_id"`
	AssessmentID        string    `json:"assessment_id"`
	Title               string    `json:"title"`
	Description         string    `json:"description"`
	Severity            string    `json:"severity"`
	OwnerSubject        string    `json:"owner_subject"`
	DueAt               time.Time `json:"due_at"`
	Status              string    `json:"status"`
	ResolutionReference string    `json:"resolution_reference,omitempty"`
	ResolutionHash      string    `json:"resolution_hash,omitempty"`
	CreatedBy           string    `json:"created_by,omitempty"`
	VerifiedBy          string    `json:"verified_by,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type RemediationInput struct {
	OrganisationID string    `json:"organisation_id"`
	VendorID       string    `json:"vendor_id"`
	AssessmentID   string    `json:"assessment_id"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	Severity       string    `json:"severity"`
	OwnerSubject   string    `json:"owner_subject"`
	DueAt          time.Time `json:"due_at"`
}

type RemediationActionInput struct {
	OrganisationID      string `json:"organisation_id"`
	RemediationID       string `json:"remediation_id"`
	Action              string `json:"action"`
	Notes               string `json:"notes"`
	ResolutionReference string `json:"resolution_reference"`
	ResolutionHash      string `json:"resolution_hash"`
}

type Mapping struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	VendorID       string    `json:"vendor_id"`
	TargetType     string    `json:"target_type"`
	TargetID       string    `json:"target_id"`
	RelatedAssetID string    `json:"related_asset_id,omitempty"`
	Relationship   string    `json:"relationship"`
	CreatedBy      string    `json:"created_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type MappingInput struct {
	OrganisationID string `json:"organisation_id"`
	VendorID       string `json:"vendor_id"`
	TargetType     string `json:"target_type"`
	TargetID       string `json:"target_id"`
	RelatedAssetID string `json:"related_asset_id"`
	Relationship   string `json:"relationship"`
}

type Event struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	VendorID       string                 `json:"vendor_id"`
	ResourceType   string                 `json:"resource_type"`
	ResourceID     string                 `json:"resource_id,omitempty"`
	EventType      string                 `json:"event_type"`
	Actor          string                 `json:"actor"`
	Details        map[string]interface{} `json:"details"`
	OccurredAt     time.Time              `json:"occurred_at"`
}

type Store interface {
	CreateVendor(context.Context, string, string, VendorInput) (Vendor, error)
	ListVendors(context.Context, string, string) ([]Vendor, error)
	GetVendor(context.Context, string, string, string) (Vendor, error)
	ReviewVendor(context.Context, string, string, VendorReviewInput) (Vendor, error)
	CreateRelationship(context.Context, string, string, RelationshipInput) (Relationship, error)
	ListRelationships(context.Context, string, string, string) ([]Relationship, error)
	ReviewRelationship(context.Context, string, string, RelationshipReviewInput) (Relationship, error)
	CreateContract(context.Context, string, string, ContractInput) (Contract, error)
	ListContracts(context.Context, string, string, string) ([]Contract, error)
	SubmitContract(context.Context, string, string, string, string) (Contract, error)
	ReviewContract(context.Context, string, string, ContractActionInput) (Contract, error)
	ListExpiringContracts(context.Context, string, string, int) ([]Contract, error)
	CreateAssessment(context.Context, string, string, AssessmentInput) (Assessment, error)
	ListAssessments(context.Context, string, string, string) ([]Assessment, error)
	ReviewAssessment(context.Context, string, string, AssessmentReviewInput) (Assessment, error)
	ListDueAssessments(context.Context, string, string) ([]Assessment, error)
	AddEvidence(context.Context, string, string, EvidenceInput) (Evidence, error)
	ListEvidence(context.Context, string, string, string) ([]Evidence, error)
	CreateAccess(context.Context, string, string, VendorAccessInput) (VendorAccess, error)
	ListAccess(context.Context, string, string, string) ([]VendorAccess, error)
	ReviewAccess(context.Context, string, string, AccessActionInput) (VendorAccess, error)
	RecordAccessUse(context.Context, string, string, string, string) (VendorAccess, error)
	CreateRemediation(context.Context, string, string, RemediationInput) (Remediation, error)
	ListRemediations(context.Context, string, string, string) ([]Remediation, error)
	ActOnRemediation(context.Context, string, string, []string, RemediationActionInput) (Remediation, error)
	AddMapping(context.Context, string, string, MappingInput) (Mapping, error)
	ListMappings(context.Context, string, string, string) ([]Mapping, error)
	ListEvents(context.Context, string, string, string) ([]Event, error)
}

var questionnaire = []QuestionnaireQuestion{
	{Code: "security_program", Prompt: "Is there an approved, regularly reviewed information-security program?", Weight: 5},
	{Code: "encryption", Prompt: "Are personal data encrypted in transit and at rest with managed keys?", Weight: 5},
	{Code: "access_control", Prompt: "Are privileged access, authentication, and access reviews controlled and logged?", Weight: 5},
	{Code: "incident_response", Prompt: "Are security incidents investigated, contained, and evidenced through a tested process?", Weight: 5},
	{Code: "breach_notification", Prompt: "Does the contract require timely breach notification and cooperation?", Weight: 4},
	{Code: "retention_deletion", Prompt: "Are retention limits, return, and secure deletion controls documented and tested?", Weight: 4},
	{Code: "subprocessor_oversight", Prompt: "Are subprocessors approved, monitored, and bound by equivalent obligations?", Weight: 4, AllowsNA: true},
	{Code: "transfer_safeguards", Prompt: "Are cross-border transfers covered by documented lawful mechanisms and safeguards?", Weight: 4, AllowsNA: true},
	{Code: "audit_rights", Prompt: "Can the customer obtain audit evidence and verify contractual controls?", Weight: 2},
	{Code: "business_continuity", Prompt: "Are continuity and recovery controls tested for the contracted service?", Weight: 2},
}

func Questionnaire() []QuestionnaireQuestion {
	return append([]QuestionnaireQuestion(nil), questionnaire...)
}

func ValidateVendor(in VendorInput) error {
	if !validID(in.OrganisationID) || !bounded(in.Name, 1, 200) ||
		!bounded(in.LegalName, 1, 300) || !countryCode(in.CountryCode) ||
		!oneOf(in.Role, "controller", "processor", "joint_controller", "subprocessor") ||
		!bounded(in.ServiceDescription, 1, 4000) || !boundedOptional(in.Region, 200) ||
		!boundedOptional(in.Website, 1000) || !boundedOptional(in.PrivacyContact, 320) ||
		!boundedOptional(in.SecurityContact, 320) ||
		!validStringList(in.DataCategories, 100, 100) ||
		!validCountryList(in.ProcessingJurisdictions) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRelationship(in RelationshipInput) error {
	if !validID(in.OrganisationID) || !validID(in.ParentVendorID) || !validID(in.SubprocessorVendorID) ||
		in.ParentVendorID == in.SubprocessorVendorID ||
		!bounded(in.ServiceDescription, 1, 4000) ||
		!validStringList(in.DataCategories, 100, 100) ||
		!validCountryList(in.ProcessingJurisdictions) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateContract(in ContractInput) error {
	if !validID(in.OrganisationID) || !validID(in.VendorID) || !oneOf(in.ContractType, "master_services", "data_processing_agreement",
		"security_addendum", "transfer_addendum", "other") ||
		!bounded(in.Title, 1, 300) || !bounded(in.ContractReference, 1, 500) ||
		!bounded(in.DocumentReference, 1, 1000) || !hashPattern.MatchString(in.ContentHash) ||
		in.EffectiveAt.IsZero() || (in.ExpiresAt != nil && in.ExpiresAt.Before(in.EffectiveAt)) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateAssessment(in AssessmentInput) (Assessment, error) {
	if !validID(in.OrganisationID) || !validID(in.VendorID) || !oneOf(in.RiskProfile.DataSensitivity, "public", "personal", "sensitive", "special_category") ||
		!oneOf(in.RiskProfile.DataVolume, "low", "medium", "high", "very_high") ||
		!oneOf(in.RiskProfile.SystemCriticality, "low", "medium", "high", "critical") ||
		!oneOf(in.RiskProfile.AccessLevel, "none", "limited", "standard", "privileged") ||
		in.RiskProfile.SubprocessorCount < 0 || in.RiskProfile.SubprocessorCount > 10000 {
		return Assessment{}, ErrInvalidInput
	}
	interval := in.ReassessmentIntervalDays
	if interval == 0 {
		interval = 365
	}
	if interval < 30 || interval > 365 {
		return Assessment{}, ErrInvalidInput
	}
	answers, maturity, err := validateAnswers(in.Answers, in.RiskProfile)
	if err != nil {
		return Assessment{}, err
	}
	inherent := scoreInherent(in.RiskProfile)
	residual := int(math.Round(float64(inherent) * (1 - 0.35*float64(maturity)/100)))
	return Assessment{
		OrganisationID: in.OrganisationID, VendorID: in.VendorID, RiskProfile: in.RiskProfile,
		QuestionnaireVersion: questionnaireVersion,
		Answers: answers, InherentScore: inherent, ControlMaturity: maturity,
		ResidualScore: residual, RiskLevel: riskLevel(residual),
		ReassessmentIntervalDays: interval,
	}, nil
}

func validateAnswers(answers []QuestionnaireAnswer, profile RiskProfile) ([]QuestionnaireAnswer, int, error) {
	if len(answers) != len(questionnaire) {
		return nil, 0, ErrInvalidInput
	}
	byCode := make(map[string]QuestionnaireAnswer, len(answers))
	for _, answer := range answers {
		if !bounded(answer.EvidenceReference, 0, 1000) ||
			!oneOf(answer.Response, "yes", "partial", "no", "not_applicable") {
			return nil, 0, ErrInvalidInput
		}
		if _, exists := byCode[answer.Code]; exists {
			return nil, 0, ErrInvalidInput
		}
		byCode[answer.Code] = answer
	}
	points, applicableWeight := 0, 0
	for _, question := range questionnaire {
		answer, ok := byCode[question.Code]
		if !ok || (answer.Response == "not_applicable" &&
			(!question.AllowsNA ||
				(question.Code == "subprocessor_oversight" && profile.SubprocessorCount > 0) ||
				(question.Code == "transfer_safeguards" && profile.InternationalTransfer))) {
			return nil, 0, ErrInvalidInput
		}
		if answer.Response == "not_applicable" {
			continue
		}
		applicableWeight += question.Weight
		switch answer.Response {
		case "yes":
			points += question.Weight
		case "partial":
			points += question.Weight / 2
		}
	}
	if applicableWeight == 0 {
		return nil, 0, ErrInvalidInput
	}
	return answers, int(math.Round(float64(points) * 100 / float64(applicableWeight))), nil
}

func scoreInherent(profile RiskProfile) int {
	sensitivity := map[string]int{"public": 0, "personal": 10, "sensitive": 20, "special_category": 25}[profile.DataSensitivity]
	volume := map[string]int{"low": 3, "medium": 8, "high": 12, "very_high": 15}[profile.DataVolume]
	criticality := map[string]int{"low": 5, "medium": 12, "high": 20, "critical": 25}[profile.SystemCriticality]
	access := map[string]int{"none": 0, "limited": 5, "standard": 10, "privileged": 20}[profile.AccessLevel]
	subprocessors := 0
	switch {
	case profile.SubprocessorCount == 0:
		subprocessors = 0
	case profile.SubprocessorCount <= 2:
		subprocessors = 1
	case profile.SubprocessorCount <= 5:
		subprocessors = 3
	default:
		subprocessors = 5
	}
	transfer := 0
	if profile.InternationalTransfer {
		transfer = 10
	}
	return sensitivity + volume + criticality + access + transfer + subprocessors
}

func riskLevel(score int) string {
	switch {
	case score < 25:
		return "low"
	case score < 50:
		return "moderate"
	case score < 75:
		return "high"
	default:
		return "critical"
	}
}

func ValidateEvidence(in EvidenceInput) error {
	if !validID(in.OrganisationID) || !validID(in.VendorID) || (in.ContractID != "" && !validID(in.ContractID)) ||
		!oneOf(in.EvidenceType, "certification", "security_audit", "questionnaire",
			"privacy_assessment", "insurance", "other") ||
		!bounded(in.Title, 1, 300) || !bounded(in.Reference, 1, 1000) ||
		!hashPattern.MatchString(in.ContentHash) ||
		(in.ValidFrom != nil && in.ValidUntil != nil && in.ValidUntil.Before(*in.ValidFrom)) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateAccess(in VendorAccessInput, now time.Time) error {
	if !validID(in.OrganisationID) || !validID(in.VendorID) || !bounded(in.SystemName, 1, 300) ||
		!bounded(in.Principal, 1, 300) || !bounded(in.AccessScope, 1, 2000) ||
		!oneOf(in.AccessLevel, "read_only", "standard", "privileged", "administrative") ||
		!bounded(in.TicketReference, 1, 500) || in.ExpiresAt.IsZero() ||
		!in.ExpiresAt.After(now) || in.ExpiresAt.After(now.AddDate(2, 0, 0)) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRemediation(in RemediationInput, now time.Time) error {
	if !validID(in.OrganisationID) || !validID(in.VendorID) || !validID(in.AssessmentID) ||
		!bounded(in.Title, 1, 300) || !bounded(in.Description, 1, 4000) ||
		!oneOf(in.Severity, "low", "medium", "high", "critical") ||
		!bounded(in.OwnerSubject, 1, 300) || in.DueAt.IsZero() || !in.DueAt.After(now) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateMapping(in MappingInput) error {
	if !validID(in.OrganisationID) || !validID(in.VendorID) || !validID(in.TargetID) ||
		!oneOf(in.TargetType, "data_asset", "processing_activity", "international_transfer") ||
		!bounded(in.Relationship, 1, 300) {
		return ErrInvalidInput
	}
	if in.TargetType == "processing_activity" {
		if !validID(in.RelatedAssetID) {
			return ErrInvalidInput
		}
	} else if in.RelatedAssetID != "" {
		return ErrInvalidInput
	}
	return nil
}

func validID(value string) bool {
	return uuidPattern.MatchString(value)
}

func countryCode(value string) bool {
	return len(value) == 2 && value == strings.ToUpper(value) &&
		value[0] >= 'A' && value[0] <= 'Z' && value[1] >= 'A' && value[1] <= 'Z'
}

func validCountryList(values []string) bool {
	if len(values) > 100 {
		return false
	}
	seen := map[string]bool{}
	for _, value := range values {
		if !countryCode(value) || seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

func validStringList(values []string, maxCount, maxLength int) bool {
	if len(values) > maxCount {
		return false
	}
	seen := map[string]bool{}
	for _, value := range values {
		normalized := strings.ToLower(strings.TrimSpace(value))
		if !bounded(value, 1, maxLength) || seen[normalized] {
			return false
		}
		seen[normalized] = true
	}
	return true
}

func bounded(value string, min, max int) bool {
	length := len(strings.TrimSpace(value))
	return length >= min && length <= max
}

func boundedOptional(value string, max int) bool {
	return strings.TrimSpace(value) == "" || bounded(value, 1, max)
}

func oneOf(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if value == candidate {
			return true
		}
	}
	return false
}
