package impact

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid impact assessment input")
	ErrNotFound     = errors.New("impact assessment record not found")
	ErrConflict     = errors.New("impact assessment workflow conflicts with current state")

	idPattern           = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	hashPattern         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)
)

type ProcessingProfile struct {
	Jurisdictions                  []string `json:"jurisdictions"`
	DataCategories                 []string `json:"data_categories"`
	DataSensitivity                string   `json:"data_sensitivity"`
	Scale                          string   `json:"scale"`
	PersonalData                   bool     `json:"personal_data"`
	LikelyHighRisk                 bool     `json:"likely_high_risk"`
	GDPRAuthorityList              bool     `json:"gdpr_authority_list"`
	AutomatedSignificantDecisions  bool     `json:"automated_significant_decisions"`
	LargeScaleSpecialOrCriminal    bool     `json:"large_scale_special_or_criminal_data"`
	LargeScalePublicMonitoring     bool     `json:"large_scale_public_monitoring"`
	SignificantDataFiduciary       bool     `json:"significant_data_fiduciary"`
	SDFDesignationKnown            bool     `json:"sdf_designation_known"`
	AutomatedDecisionMaking        bool     `json:"automated_decision_making"`
	EntrustedProcessing            bool     `json:"entrusted_processing"`
	ThirdPartyProvision            bool     `json:"third_party_provision"`
	PublicDisclosure               bool     `json:"public_disclosure"`
	CrossBorderTransfer            bool     `json:"cross_border_transfer"`
	SignificantRightsImpact        bool     `json:"significant_rights_impact"`
	ANPDDPIARequested              bool     `json:"anpd_dpia_requested"`
	ControllerRoleKnown            bool     `json:"controller_role_known"`
	IsController                   bool     `json:"is_controller"`
	ApplicabilityScreeningComplete bool     `json:"applicability_screening_complete"`
}

type ApplicabilityResult struct {
	JurisdictionCode string   `json:"jurisdiction_code"`
	TemplateCode     string   `json:"template_code"`
	Recommendation   string   `json:"recommendation"`
	LegalDecision    string   `json:"legal_decision,omitempty"`
	LegalCitation    string   `json:"legal_citation"`
	OfficialSource   string   `json:"official_source"`
	Reasons          []string `json:"reasons"`
}

type Template struct {
	Code              string   `json:"code"`
	AssessmentType    string   `json:"assessment_type"`
	JurisdictionCode  string   `json:"jurisdiction_code,omitempty"`
	Name              string   `json:"name"`
	LegalCitation     string   `json:"legal_citation,omitempty"`
	OfficialSourceURL string   `json:"official_source_url,omitempty"`
	Applicability     []string `json:"applicability"`
	Contents          []string `json:"contents"`
}

type Assessment struct {
	ID                   string                `json:"id"`
	OrganisationID       string                `json:"organisation_id"`
	Title                string                `json:"title"`
	AssessmentType       string                `json:"assessment_type"`
	Profile              ProcessingProfile     `json:"processing_profile"`
	Applicability        []ApplicabilityResult `json:"applicability"`
	Status               string                `json:"status"`
	ApplicabilityStatus  string                `json:"applicability_status"`
	OverallRiskScore     int                   `json:"overall_risk_score"`
	ResidualRiskScore    int                   `json:"residual_risk_score"`
	RiskLevel            string                `json:"risk_level"`
	ReassessmentDays     int                   `json:"reassessment_interval_days"`
	NextReassessmentAt   time.Time             `json:"next_reassessment_at"`
	PreviousAssessmentID string                `json:"previous_assessment_id,omitempty"`
	AssetID              string                `json:"asset_id,omitempty"`
	NoticeID             string                `json:"notice_id,omitempty"`
	TransferID           string                `json:"transfer_id,omitempty"`
	TransferAssessmentID string                `json:"transfer_assessment_id,omitempty"`
	CreatedBy            string                `json:"created_by,omitempty"`
	ReviewedBy           string                `json:"reviewed_by,omitempty"`
	CreatedAt            time.Time             `json:"created_at"`
	UpdatedAt            time.Time             `json:"updated_at"`
}

type AssessmentInput struct {
	OrganisationID       string            `json:"organisation_id"`
	Title                string            `json:"title"`
	AssessmentType       string            `json:"assessment_type"`
	Profile              ProcessingProfile `json:"processing_profile"`
	ReassessmentDays     int               `json:"reassessment_interval_days"`
	PreviousAssessmentID string            `json:"previous_assessment_id"`
	AssetID              string            `json:"asset_id"`
	NoticeID             string            `json:"notice_id"`
	TransferID           string            `json:"transfer_id"`
	TransferAssessmentID string            `json:"transfer_assessment_id"`
}

type Risk struct {
	ID                 string     `json:"id"`
	AssessmentID       string     `json:"assessment_id"`
	Title              string     `json:"title"`
	Category           string     `json:"category"`
	Description        string     `json:"description"`
	Likelihood         int        `json:"likelihood"`
	Impact             int        `json:"impact"`
	InherentScore      int        `json:"inherent_score"`
	ResidualLikelihood int        `json:"residual_likelihood"`
	ResidualImpact     int        `json:"residual_impact"`
	ResidualScore      int        `json:"residual_score"`
	MitigationPlan     string     `json:"mitigation_plan"`
	Treatment          string     `json:"treatment"`
	OwnerSubject       string     `json:"owner_subject"`
	DueAt              *time.Time `json:"due_at,omitempty"`
	Status             string     `json:"status"`
	CreatedBy          string     `json:"created_by,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type RiskInput struct {
	OrganisationID     string     `json:"organisation_id"`
	AssessmentID       string     `json:"assessment_id"`
	Title              string     `json:"title"`
	Category           string     `json:"category"`
	Description        string     `json:"description"`
	Likelihood         int        `json:"likelihood"`
	Impact             int        `json:"impact"`
	ResidualLikelihood int        `json:"residual_likelihood"`
	ResidualImpact     int        `json:"residual_impact"`
	MitigationPlan     string     `json:"mitigation_plan"`
	Treatment          string     `json:"treatment"`
	OwnerSubject       string     `json:"owner_subject"`
	DueAt              *time.Time `json:"due_at"`
}

type RiskActionInput struct {
	OrganisationID     string `json:"organisation_id"`
	AssessmentID       string `json:"assessment_id"`
	RiskID             string `json:"risk_id"`
	ResidualLikelihood int    `json:"residual_likelihood"`
	ResidualImpact     int    `json:"residual_impact"`
	MitigationPlan     string `json:"mitigation_plan"`
	Treatment          string `json:"treatment"`
	Status             string `json:"status"`
	Rationale          string `json:"rationale"`
}

type Control struct {
	ID           string     `json:"id"`
	AssessmentID string     `json:"assessment_id"`
	RiskID       string     `json:"risk_id,omitempty"`
	ControlCode  string     `json:"control_code"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Status       string     `json:"status"`
	OwnerSubject string     `json:"owner_subject"`
	EvidenceRef  string     `json:"evidence_reference,omitempty"`
	EvidenceHash string     `json:"evidence_hash,omitempty"`
	DueAt        *time.Time `json:"due_at,omitempty"`
	CreatedBy    string     `json:"created_by,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

type ControlInput struct {
	OrganisationID string     `json:"organisation_id"`
	AssessmentID   string     `json:"assessment_id"`
	RiskID         string     `json:"risk_id"`
	ControlCode    string     `json:"control_code"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Status         string     `json:"status"`
	OwnerSubject   string     `json:"owner_subject"`
	EvidenceRef    string     `json:"evidence_reference"`
	EvidenceHash   string     `json:"evidence_hash"`
	DueAt          *time.Time `json:"due_at"`
}

type Evidence struct {
	ID           string    `json:"id"`
	AssessmentID string    `json:"assessment_id"`
	EvidenceType string    `json:"evidence_type"`
	Reference    string    `json:"reference"`
	Description  string    `json:"description"`
	ContentHash  string    `json:"content_hash"`
	CreatedBy    string    `json:"created_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type EvidenceInput struct {
	OrganisationID string `json:"organisation_id"`
	AssessmentID   string `json:"assessment_id"`
	EvidenceType   string `json:"evidence_type"`
	Reference      string `json:"reference"`
	Description    string `json:"description"`
	ContentHash    string `json:"content_hash"`
}

type TransferLink struct {
	AssessmentID         string    `json:"assessment_id"`
	TransferID           string    `json:"transfer_id"`
	TransferAssessmentID string    `json:"transfer_assessment_id"`
	Outcome              string    `json:"outcome"`
	ReadyForReview       bool      `json:"ready_for_review"`
	AssessedAt           time.Time `json:"assessed_at"`
}

type ReviewInput struct {
	OrganisationID         string            `json:"organisation_id"`
	AssessmentID           string            `json:"assessment_id"`
	Decision               string            `json:"decision"`
	Rationale              string            `json:"rationale"`
	ApplicabilityDecisions map[string]string `json:"applicability_decisions"`
}

type RiskRegisterEntry struct {
	Risk
	OrganisationID  string `json:"organisation_id"`
	AssessmentTitle string `json:"assessment_title"`
}

type Event struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	AssessmentID   string                 `json:"assessment_id"`
	EventType      string                 `json:"event_type"`
	Actor          string                 `json:"actor"`
	Details        map[string]interface{} `json:"details"`
	OccurredAt     time.Time              `json:"occurred_at"`
}

type Store interface {
	CreateAssessment(context.Context, string, string, AssessmentInput) (Assessment, error)
	ListAssessments(context.Context, string, string) ([]Assessment, error)
	GetAssessment(context.Context, string, string, string) (Assessment, error)
	ListDueAssessments(context.Context, string, string) ([]Assessment, error)
	ListRisks(context.Context, string, string, string) ([]Risk, error)
	AddRisk(context.Context, string, string, RiskInput) (Risk, error)
	ActOnRisk(context.Context, string, string, RiskActionInput) (Risk, error)
	ListControls(context.Context, string, string, string) ([]Control, error)
	AddControl(context.Context, string, string, ControlInput) (Control, error)
	ListEvidence(context.Context, string, string, string) ([]Evidence, error)
	AddEvidence(context.Context, string, string, EvidenceInput) (Evidence, error)
	GetTransferLink(context.Context, string, string, string) (TransferLink, error)
	SubmitAssessment(context.Context, string, string, string, string) (Assessment, error)
	ReviewAssessment(context.Context, string, string, ReviewInput) (Assessment, error)
	ListRiskRegister(context.Context, string, string) ([]RiskRegisterEntry, error)
	ListEvents(context.Context, string, string, string) ([]Event, error)
}

func Templates() []Template {
	return []Template{
		{
			Code: "global-pia", AssessmentType: "pia", Name: "Global privacy impact assessment",
			Applicability: []string{"Voluntary governance assessment; it does not by itself establish a statutory DPIA requirement."},
			Contents:      []string{"processing purpose and context", "data subjects and data categories", "necessity and proportionality", "risks to people", "mitigations and controls", "residual risk and approval"},
		},
		{
			Code: "eu-gdpr-dpia", AssessmentType: "dpia", JurisdictionCode: "EU", Name: "EU GDPR Article 35 DPIA",
			LegalCitation:     "Regulation (EU) 2016/679, Articles 35 and 36",
			OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng",
			Applicability:     []string{"Required before processing likely to result in high risk (Article 35(1)).", "Article 35(3) examples: systematic and extensive automated evaluation with legal or similarly significant effects; large-scale special-category or criminal-conviction data; systematic large-scale monitoring of publicly accessible areas.", "Consider the applicable supervisory authority's Article 35(4) required-processing list and Article 35(5) exemptions."},
			Contents:          []string{"systematic description and purposes", "necessity and proportionality", "risks to data subjects", "measures and safeguards", "DPO advice where designated", "prior consultation where unmitigated high risk remains"},
		},
		{
			Code: "india-dpdp-sdf", AssessmentType: "dpia", JurisdictionCode: "IN", Name: "India DPDP Significant Data Fiduciary assessment",
			LegalCitation:     "Digital Personal Data Protection Act, 2023, section 10(2)(c); Digital Personal Data Protection Rules, 2025, Rule 13",
			OfficialSourceURL: "https://egazette.gov.in/WriteReadData/2025/267650.pdf",
			Applicability:     []string{"Conditional on the organisation being designated a Significant Data Fiduciary and the relevant statutory provisions and Rule 13 being in force.", "Rule commencement is staged; verify the effective date, designation, and current text before recording a legal conclusion."},
			Contents:          []string{"processing purpose and personal-data categories", "risks to data principals", "mitigation and safeguards", "periodic reassessment and audit evidence"},
		},
		{
			Code: "china-pipl-pipia", AssessmentType: "dpia", JurisdictionCode: "CN", Name: "China PIPL personal information protection impact assessment",
			LegalCitation:     "Personal Information Protection Law of the People's Republic of China, Articles 55-56",
			OfficialSourceURL: "https://www.gov.cn/xinwen/2021-08/20/content_5632486.htm",
			Applicability:     []string{"Conditional for Article 55 processing, including sensitive personal information, automated decision-making, entrustment, provision to another processor, public disclosure, cross-border transfer, or other activities with significant impact on individual rights and interests."},
			Contents:          []string{"lawfulness, legitimacy, and necessity", "impact on individual rights and security risks", "protective measures and effectiveness", "assessment record and retention"},
		},
		{
			Code: "brazil-lgpd-impact-report", AssessmentType: "dpia", JurisdictionCode: "BR", Name: "Brazil LGPD impact report",
			LegalCitation:     "Lei No. 13.709/2018 (LGPD), Article 38",
			OfficialSourceURL: "https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm",
			Applicability:     []string{"The ANPD may require the controller to prepare a personal-data protection impact report; do not presume it is mandatory for every processing activity."},
			Contents:          []string{"processing description and personal-data types", "risk analysis", "mitigation, safeguards, and security measures"},
		},
	}
}

func AssessApplicability(profile ProcessingProfile, _ time.Time) []ApplicabilityResult {
	jurisdictions := append([]string(nil), profile.Jurisdictions...)
	sort.Strings(jurisdictions)
	results := make([]ApplicabilityResult, 0, len(jurisdictions))
	for _, jurisdiction := range jurisdictions {
		switch jurisdiction {
		case "EU", "AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR", "HU", "IE", "IT", "LV", "LT", "LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI", "ES", "SE":
			result := ApplicabilityResult{
				JurisdictionCode: jurisdiction, TemplateCode: "eu-gdpr-dpia",
				Recommendation: "not_indicated", LegalCitation: "GDPR Articles 35-36",
				OfficialSource: "https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng",
				Reasons:        []string{"No supplied GDPR high-risk trigger is indicated; this is a screening result, not a legal determination."},
			}
			if !profile.PersonalData || !profile.ApplicabilityScreeningComplete {
				result.Recommendation = "insufficient_facts"
				result.Reasons = []string{"Confirm that the processing involves GDPR-regulated personal data and complete the applicability screening."}
			} else if profile.LikelyHighRisk || profile.GDPRAuthorityList ||
				profile.AutomatedSignificantDecisions || profile.LargeScaleSpecialOrCriminal ||
				(profile.Scale == "large" && oneOf(profile.DataSensitivity, "special_category", "criminal")) ||
				profile.LargeScalePublicMonitoring {
				result.Recommendation = "legal_review_required"
				result.Reasons = []string{"One or more Article 35 high-risk or enumerated criteria are indicated; a legal reviewer must confirm applicability and local supervisory-authority lists."}
			}
			results = append(results, result)
		case "IN":
			result := ApplicabilityResult{
				JurisdictionCode: jurisdiction, TemplateCode: "india-dpdp-sdf",
				Recommendation: "not_indicated",
				LegalCitation:  "DPDP Act 2023, section 10(2)(c); DPDP Rules 2025, Rule 13",
				OfficialSource: "https://egazette.gov.in/WriteReadData/2025/267650.pdf",
				Reasons:        []string{"The specific Significant Data Fiduciary designation and staged commencement must be verified."},
			}
			switch {
			case !profile.ApplicabilityScreeningComplete:
				result.Recommendation = "insufficient_facts"
				result.Reasons = []string{"Complete the scope screening and verify Significant Data Fiduciary designation and applicable commencement."}
			case !profile.PersonalData:
				result.Recommendation = "not_indicated"
				result.Reasons = []string{"The provided profile does not indicate digital personal data; confirm scope and applicability."}
			case !profile.SDFDesignationKnown:
				result.Recommendation = "insufficient_facts"
				result.Reasons = []string{"Confirm whether the organisation has been designated a Significant Data Fiduciary and verify the effective provisions."}
			case profile.SignificantDataFiduciary:
				result.Recommendation = "legal_review_required"
				result.Reasons = []string{"Significant Data Fiduciary duties may apply; verify Rule 13 commencement and current designation before concluding that a DPIA is legally due."}
			}
			results = append(results, result)
		case "CN":
			result := ApplicabilityResult{
				JurisdictionCode: jurisdiction, TemplateCode: "china-pipl-pipia",
				Recommendation: "not_indicated",
				LegalCitation:  "PIPL Articles 55-56",
				OfficialSource: "https://www.gov.cn/xinwen/2021-08/20/content_5632486.htm",
				Reasons:        []string{"No supplied PIPL Article 55 trigger is indicated; confirm other applicable laws and facts."},
			}
			if !profile.ApplicabilityScreeningComplete {
				result.Recommendation = "insufficient_facts"
				result.Reasons = []string{"Confirm personal-information processing and complete the PIPL applicability screening."}
			} else if !profile.PersonalData {
				result.Reasons = []string{"The profile does not indicate personal-information processing; confirm scope before relying on this screening."}
			} else if profile.DataSensitivity == "sensitive" || profile.DataSensitivity == "special_category" ||
				profile.AutomatedDecisionMaking ||
				profile.EntrustedProcessing || profile.ThirdPartyProvision || profile.PublicDisclosure ||
				profile.CrossBorderTransfer || profile.SignificantRightsImpact {
				result.Recommendation = "legal_review_required"
				result.Reasons = []string{"One or more PIPL Article 55 impact-assessment triggers are indicated; a legal reviewer must confirm scope and applicable requirements."}
			}
			results = append(results, result)
		case "BR":
			result := ApplicabilityResult{
				JurisdictionCode: jurisdiction, TemplateCode: "brazil-lgpd-impact-report",
				Recommendation: "not_indicated",
				LegalCitation:  "LGPD Article 38",
				OfficialSource: "https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm",
				Reasons:        []string{"Article 38 allows the ANPD to require a report; no authority request is recorded."},
			}
			if !profile.ApplicabilityScreeningComplete || !profile.ControllerRoleKnown {
				result.Recommendation = "insufficient_facts"
				result.Reasons = []string{"Confirm controller status, personal-data processing, and whether the ANPD has requested an impact report."}
			} else if !profile.PersonalData {
				result.Reasons = []string{"The profile does not indicate personal-data processing; confirm scope before relying on this screening."}
			} else if profile.ANPDDPIARequested && profile.IsController {
				result.Recommendation = "legal_review_required"
				result.Reasons = []string{"An ANPD request is recorded; legal review should confirm its scope and deadline."}
			} else if profile.ANPDDPIARequested {
				result.Reasons = []string{"An ANPD request is recorded, but the profile does not identify this organisation as controller; confirm role and obligations."}
			}
			results = append(results, result)
		default:
			results = append(results, ApplicabilityResult{
				JurisdictionCode: jurisdiction, TemplateCode: "",
				Recommendation: "manual_legal_review_required",
				Reasons:        []string{"No built-in assessment applicability template is available for this jurisdiction; obtain jurisdiction-specific legal review."},
			})
		}
	}
	return results
}

func ValidateAssessment(in AssessmentInput) error {
	if !validID(in.OrganisationID) || !bounded(in.Title, 1, 300) ||
		!oneOf(in.AssessmentType, "pia", "dpia") ||
		in.ReassessmentDays < 30 || in.ReassessmentDays > 730 ||
		(in.PreviousAssessmentID != "" && !validID(in.PreviousAssessmentID)) ||
		(in.AssetID != "" && !validID(in.AssetID)) ||
		(in.NoticeID != "" && !validID(in.NoticeID)) ||
		(in.NoticeID != "" && in.AssetID == "") ||
		(in.TransferID != "" && !validID(in.TransferID)) ||
		(in.TransferAssessmentID != "" && !validID(in.TransferAssessmentID)) ||
		((in.TransferID == "") != (in.TransferAssessmentID == "")) ||
		(in.TransferID != "" && !in.Profile.CrossBorderTransfer) ||
		ValidateProfile(in.Profile) != nil {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRiskAction(in RiskActionInput) error {
	if !validID(in.OrganisationID) || !validID(in.AssessmentID) || !validID(in.RiskID) ||
		!validRating(in.ResidualLikelihood) || !validRating(in.ResidualImpact) ||
		!bounded(in.MitigationPlan, 1, 4000) ||
		!oneOf(in.Treatment, "mitigate", "avoid", "transfer", "accept") ||
		!oneOf(in.Status, "open", "mitigating", "accepted", "closed") ||
		!bounded(in.Rationale, 1, 4000) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateProfile(profile ProcessingProfile) error {
	if len(profile.Jurisdictions) == 0 || !validJurisdictionList(profile.Jurisdictions) ||
		len(profile.DataCategories) == 0 || !validStringList(profile.DataCategories, 1, 100) ||
		!oneOf(profile.DataSensitivity, "unknown", "public", "personal", "sensitive", "special_category", "criminal") ||
		!oneOf(profile.Scale, "unknown", "small", "medium", "large") {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRisk(in RiskInput) error {
	if !validID(in.OrganisationID) || !validID(in.AssessmentID) ||
		!bounded(in.Title, 1, 300) || !oneOf(in.Category, "lawfulness", "transparency", "data_minimisation",
		"security", "retention", "data_subject_rights", "discrimination", "financial_loss",
		"identity_theft", "physical_harm", "confidentiality", "other") ||
		!bounded(in.Description, 1, 4000) || !validRating(in.Likelihood) || !validRating(in.Impact) ||
		!validRating(in.ResidualLikelihood) || !validRating(in.ResidualImpact) ||
		in.ResidualLikelihood > in.Likelihood || in.ResidualImpact > in.Impact ||
		!bounded(in.MitigationPlan, 1, 4000) ||
		!oneOf(in.Treatment, "mitigate", "avoid", "transfer", "accept") ||
		!bounded(in.OwnerSubject, 1, 300) ||
		(in.DueAt != nil && in.DueAt.IsZero()) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateControl(in ControlInput) error {
	if !validID(in.OrganisationID) || !validID(in.AssessmentID) ||
		(in.RiskID != "" && !validID(in.RiskID)) ||
		!oneOf(in.ControlCode, "data_minimisation", "purpose_limitation", "transparency",
			"access_control", "encryption", "retention_deletion", "rights_handling",
			"human_review", "vendor_oversight", "transfer_safeguards", "security_testing", "other") ||
		!bounded(in.Title, 1, 300) || !bounded(in.Description, 1, 2000) ||
		!oneOf(in.Status, "planned", "implemented", "verified") ||
		!bounded(in.OwnerSubject, 1, 300) ||
		!bounded(in.EvidenceRef, 0, 1000) ||
		(in.EvidenceHash != "" && !hashPattern.MatchString(in.EvidenceHash)) ||
		(in.EvidenceRef != "" && in.EvidenceHash == "") ||
		(in.DueAt != nil && in.DueAt.IsZero()) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateEvidence(in EvidenceInput) error {
	if !validID(in.OrganisationID) || !validID(in.AssessmentID) ||
		!oneOf(in.EvidenceType, "processing_description", "necessity_proportionality",
			"consultation", "security", "control_test", "legal_review", "transfer_assessment",
			"other") ||
		!bounded(in.Reference, 1, 1000) || !bounded(in.Description, 1, 2000) ||
		!hashPattern.MatchString(in.ContentHash) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateReview(in ReviewInput) error {
	if !validID(in.OrganisationID) || !validID(in.AssessmentID) ||
		!oneOf(in.Decision, "approved", "rejected") || !bounded(in.Rationale, 1, 4000) ||
		len(in.ApplicabilityDecisions) == 0 || len(in.ApplicabilityDecisions) > 20 {
		return ErrInvalidInput
	}
	for jurisdiction, decision := range in.ApplicabilityDecisions {
		if !validJurisdiction(jurisdiction) || !oneOf(decision, "required", "not_required", "uncertain") {
			return ErrInvalidInput
		}
	}
	return nil
}

func RiskScore(likelihood, impact int) int {
	if !validRating(likelihood) || !validRating(impact) {
		return 0
	}
	return likelihood * impact * 4
}

func RiskLevel(score int) string {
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

func validRating(value int) bool {
	return value >= 1 && value <= 5
}

func validID(value string) bool {
	return idPattern.MatchString(value)
}

func validJurisdiction(value string) bool {
	return jurisdictionPattern.MatchString(value)
}

func validJurisdictionList(values []string) bool {
	return validStringList(values, 1, 100) && unique(values) &&
		all(values, func(value string) bool {
			return jurisdictionPattern.MatchString(value)
		})
}

func validStringList(values []string, minLength, maxLength int) bool {
	return len(values) <= 100 && unique(values) &&
		all(values, func(value string) bool {
			return bounded(value, minLength, maxLength)
		})
}

func unique(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if seen[value] {
			return false
		}
		seen[value] = true
	}
	return true
}

func all[T any](items []T, predicate func(T) bool) bool {
	for _, item := range items {
		if !predicate(item) {
			return false
		}
	}
	return true
}

func bounded(value string, min, max int) bool {
	trimmed := strings.TrimSpace(value)
	return len(trimmed) >= min && len(trimmed) <= max
}

func oneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}

func assessmentDeadline(now time.Time, days int) time.Time {
	return now.UTC().AddDate(0, 0, days)
}
