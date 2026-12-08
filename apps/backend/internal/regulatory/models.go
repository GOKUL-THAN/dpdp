package regulatory

import "time"

type Jurisdiction struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Region string `json:"region"`
	Status string `json:"status"`
}

type Authority struct {
	ID               string `json:"id"`
	JurisdictionCode string `json:"jurisdiction_code"`
	Name             string `json:"name"`
	OfficialURL      string `json:"official_url"`
	Active           bool   `json:"active"`
}

type OfficialSource struct {
	ID               string `json:"id"`
	JurisdictionCode string `json:"jurisdiction_code"`
	AuthorityID      string `json:"authority_id"`
	Title            string `json:"title"`
	SourceType       string `json:"source_type"`
	OfficialURL      string `json:"official_url"`
	LanguageCode     string `json:"language_code"`
	Verified         bool   `json:"verified"`
}

type Regulation struct {
	ID               string     `json:"id"`
	JurisdictionCode string     `json:"jurisdiction_code"`
	AuthorityID      string     `json:"authority_id"`
	OfficialSourceID string     `json:"official_source_id"`
	Name             string     `json:"name"`
	ShortName        string     `json:"short_name"`
	RegulationType   string     `json:"regulation_type"`
	Status           string     `json:"status"`
	ReviewStatus     string     `json:"review_status"`
	ReviewedBy       string     `json:"reviewed_by"`
	PublicationDate  *time.Time `json:"publication_date,omitempty"`
	EffectiveDate    *time.Time `json:"effective_date,omitempty"`
	ExpiryDate       *time.Time `json:"expiry_date,omitempty"`
	RepealDate       *time.Time `json:"repeal_date,omitempty"`
}

type RegulationVersion struct {
	ID               string     `json:"id"`
	RegulationID     string     `json:"regulation_id"`
	VersionLabel     string     `json:"version_label"`
	OfficialSourceID string     `json:"official_source_id"`
	DocumentURL      string     `json:"document_url"`
	DocumentSHA256   string     `json:"document_sha256"`
	EffectiveDate    *time.Time `json:"effective_date,omitempty"`
	ReviewStatus     string     `json:"review_status"`
	ReviewedBy       string     `json:"reviewed_by"`
	Status           string     `json:"status"`
	AmendmentOf      string     `json:"amendment_of,omitempty"`
}

type LegalProvision struct {
	ID                  string `json:"id"`
	RegulationVersionID string `json:"regulation_version_id"`
	ProvisionKey        string `json:"provision_key"`
	ProvisionLabel      string `json:"provision_label"`
	OfficialURL         string `json:"official_url"`
	SourceTextExcerpt   string `json:"source_text_excerpt"`
	ReviewStatus        string `json:"review_status"`
	Status              string `json:"status"`
}

type Amendment struct {
	ID                string     `json:"id"`
	RegulationID      string     `json:"regulation_id"`
	FromVersionID     string     `json:"from_version_id"`
	ToVersionID       string     `json:"to_version_id"`
	AmendmentSourceID string     `json:"amendment_source_id"`
	Title             string     `json:"title"`
	PublicationDate   *time.Time `json:"publication_date,omitempty"`
	EffectiveDate     *time.Time `json:"effective_date,omitempty"`
	Repealed          bool       `json:"repealed"`
	ReviewStatus      string     `json:"review_status"`
}

type ApplicabilityRule struct {
	ID                 string                 `json:"id"`
	JurisdictionCode   string                 `json:"jurisdiction_code"`
	RegulationID       string                 `json:"regulation_id"`
	IndustryCode       string                 `json:"industry_code"`
	RuleKey            string                 `json:"rule_key"`
	Conditions         map[string]interface{} `json:"conditions"`
	ObligationTemplate map[string]interface{} `json:"obligation_template"`
	ReviewStatus       string                 `json:"review_status"`
	Status             string                 `json:"status"`
}

type ApplicabilityAssessment struct {
	ID               string                 `json:"id"`
	TenantID         string                 `json:"tenant_id"`
	OrganisationID   string                 `json:"organisation_id"`
	JurisdictionCode string                 `json:"jurisdiction_code"`
	IndustryCode     string                 `json:"industry_code"`
	RegulationID     string                 `json:"regulation_id"`
	Applicable       *bool                  `json:"applicable"`
	Confidence       string                 `json:"confidence"`
	Evidence         map[string]interface{} `json:"evidence"`
	ReviewStatus     string                 `json:"review_status"`
	ReviewedBy       string                 `json:"reviewed_by"`
}

type RegulatoryObligation struct {
	ID               string `json:"id"`
	TenantID         string `json:"tenant_id"`
	OrganisationID   string `json:"organisation_id"`
	JurisdictionCode string `json:"jurisdiction_code"`
	RegulationID     string `json:"regulation_id"`
	ProvisionID      string `json:"provision_id"`
	ObligationKey    string `json:"obligation_key"`
	Title            string `json:"title"`
	Description      string `json:"description"`
	SourceURL        string `json:"source_url"`
	ReviewStatus     string `json:"review_status"`
	ReviewedBy       string `json:"reviewed_by"`
	Status           string `json:"status"`
}

type RegulatoryDeadline struct {
	ID               string     `json:"id"`
	TenantID         string     `json:"tenant_id"`
	OrganisationID   string     `json:"organisation_id"`
	ObligationID     string     `json:"obligation_id"`
	JurisdictionCode string     `json:"jurisdiction_code"`
	Title            string     `json:"title"`
	DueDate          *time.Time `json:"due_date,omitempty"`
	RecurringRule    string     `json:"recurring_rule"`
	Status           string     `json:"status"`
	SourceURL        string     `json:"source_url"`
}

type RegulatoryChange struct {
	ID               string `json:"id"`
	JurisdictionCode string `json:"jurisdiction_code"`
	RegulationID     string `json:"regulation_id"`
	SourceID         string `json:"source_id"`
	ChangeType       string `json:"change_type"`
	Summary          string `json:"summary"`
	ReviewStatus     string `json:"review_status"`
	Status           string `json:"status"`
}
