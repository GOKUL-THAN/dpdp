package change

import "time"

type SourceMonitor struct {
	ID                 string     `json:"id"`
	SourceID           string     `json:"source_id"`
	Enabled            bool       `json:"enabled"`
	PollingIntervalMin int        `json:"polling_interval_minutes"`
	LastCheckedAt      *time.Time `json:"last_checked_at,omitempty"`
	NextRunAt          *time.Time `json:"next_run_at,omitempty"`
	LastDocumentHash   string     `json:"last_document_hash"`
	LastHTTPStatus     int        `json:"last_http_status"`
	LastError          string     `json:"last_error"`
}

type IngestedDocument struct {
	ID                   string     `json:"id"`
	SourceID             string     `json:"source_id"`
	SourceURL            string     `json:"source_url"`
	Title                string     `json:"title"`
	DocumentHash         string     `json:"document_hash"`
	PreviousDocumentHash string     `json:"previous_document_hash"`
	HTTPStatus           int        `json:"http_status"`
	ContentType          string     `json:"content_type"`
	PublicationDate      *time.Time `json:"publication_date,omitempty"`
	EffectiveDate        *time.Time `json:"effective_date,omitempty"`
	IngestionStatus      string     `json:"ingestion_status"`
	ExtractionStatus     string     `json:"extraction_status"`
	ExtractionSummary    string     `json:"extraction_summary"`
}

type DocumentVersion struct {
	ID                   string                 `json:"id"`
	DocumentID           string                 `json:"document_id"`
	SourceID             string                 `json:"source_id"`
	DocumentHash         string                 `json:"document_hash"`
	PreviousDocumentHash string                 `json:"previous_document_hash"`
	PublicationDate      *time.Time             `json:"publication_date,omitempty"`
	EffectiveDate        *time.Time             `json:"effective_date,omitempty"`
	ChangeSummary        string                 `json:"change_summary"`
	DiffSummary          map[string]interface{} `json:"diff_summary"`
	SourceURL            string                 `json:"source_url"`
}

type AmendmentDetection struct {
	ID               string `json:"id"`
	JurisdictionCode string `json:"jurisdiction_code"`
	RegulationID     string `json:"regulation_id"`
	OldDocumentID    string `json:"old_document_id"`
	NewDocumentID    string `json:"new_document_id"`
	OldHash          string `json:"old_hash"`
	NewHash          string `json:"new_hash"`
	ChangeSummary    string `json:"change_summary"`
	ReviewStatus     string `json:"review_status"`
	Status           string `json:"status"`
}

type AIChangeSummary struct {
	ID             string        `json:"id"`
	ChangeID       string        `json:"change_id"`
	ModelProvider  string        `json:"model_provider"`
	ModelName      string        `json:"model_name"`
	PromptVersion  string        `json:"prompt_version"`
	Summary        string        `json:"summary"`
	Citations      []interface{} `json:"citations"`
	Uncertainty    string        `json:"uncertainty"`
	DocumentHashes []string      `json:"document_hashes"`
	HumanApproved  bool          `json:"human_approved"`
	ReviewedBy     string        `json:"reviewed_by"`
}

type CustomerImpact struct {
	ID                   string        `json:"id"`
	TenantID             string        `json:"tenant_id"`
	OrganisationID       string        `json:"organisation_id"`
	ChangeID             string        `json:"change_id"`
	ProcessingActivityID string        `json:"processing_activity_id"`
	AssessmentStatus     string        `json:"assessment_status"`
	Affected             *bool         `json:"affected"`
	ImpactSummary        string        `json:"impact_summary"`
	RecommendedActions   []interface{} `json:"recommended_actions"`
	AISummaryID          string        `json:"ai_summary_id"`
	HumanApproved        bool          `json:"human_approved"`
	ReviewedBy           string        `json:"reviewed_by"`
}

type ComplianceTask struct {
	ID               string     `json:"id"`
	TenantID         string     `json:"tenant_id"`
	OrganisationID   string     `json:"organisation_id"`
	CustomerImpactID string     `json:"customer_impact_id"`
	ChangeID         string     `json:"change_id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	AssigneeSubject  string     `json:"assignee_subject"`
	DueDate          *time.Time `json:"due_date,omitempty"`
	Priority         string     `json:"priority"`
	Status           string     `json:"status"`
	SourceURL        string     `json:"source_url"`
}

type ChangeAlert struct {
	ID             string `json:"id"`
	TenantID       string `json:"tenant_id"`
	OrganisationID string `json:"organisation_id"`
	ChangeID       string `json:"change_id"`
	Severity       string `json:"severity"`
	Title          string `json:"title"`
	Message        string `json:"message"`
	Channel        string `json:"channel"`
	Status         string `json:"status"`
}

type ChangeHistory struct {
	ID            string                 `json:"id"`
	ChangeID      string                 `json:"change_id"`
	ActorSubject  string                 `json:"actor_subject"`
	Action        string                 `json:"action"`
	PreviousState map[string]interface{} `json:"previous_state"`
	NewState      map[string]interface{} `json:"new_state"`
	SourceURL     string                 `json:"source_url"`
	DocumentHash  string                 `json:"document_hash"`
	EvidenceURL   string                 `json:"evidence_url"`
}
