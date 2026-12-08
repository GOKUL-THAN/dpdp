package assistant

import (
	"context"
	"errors"
	"strings"
	"time"
)

const (
	EmbeddingDimensions = 1536
	MaxDocumentRunes    = 60000
	MaxQuestionRunes    = 8000
	MaxMaterialRunes    = 30000
	MaxChunkRunes       = 1800
	ChunkOverlapRunes   = 180
)

var (
	ErrInvalidInput = errors.New("invalid assistant input")
	ErrNotFound     = errors.New("assistant resource not found")
	ErrConflict     = errors.New("assistant workflow conflict")
	ErrUnavailable  = errors.New("assistant service unavailable")
)

type Task string

const (
	TaskRegulatoryResearch  Task = "regulatory_research"
	TaskLegalDocumentSearch Task = "legal_document_search"
	TaskNoticeAnalysis      Task = "privacy_notice_analysis"
	TaskContractAnalysis    Task = "contract_analysis"
	TaskPIIClassification   Task = "pii_classification"
	TaskComplianceGap       Task = "compliance_gap_analysis"
	TaskRiskSummary         Task = "risk_summary"
	TaskBreachReport        Task = "breach_report_assistance"
	TaskAuditPreparation    Task = "audit_preparation"
	TaskRegulatoryChange    Task = "regulatory_change_summary"
	TaskInventorySearch     Task = "inventory_search"
)

func (t Task) Valid() bool {
	switch t {
	case TaskRegulatoryResearch, TaskLegalDocumentSearch, TaskNoticeAnalysis,
		TaskContractAnalysis, TaskPIIClassification, TaskComplianceGap,
		TaskRiskSummary, TaskBreachReport, TaskAuditPreparation,
		TaskRegulatoryChange, TaskInventorySearch:
		return true
	default:
		return false
	}
}

func (t Task) RequiresOfficialCitation() bool {
	return t != TaskPIIClassification && t != TaskInventorySearch
}

type DocumentInput struct {
	OrganisationID  string   `json:"organisation_id"`
	Title           string   `json:"title"`
	SourceType      string   `json:"source_type"`
	Content         string   `json:"content"`
	OfficialURL     string   `json:"official_source_url,omitempty"`
	Jurisdiction    string   `json:"jurisdiction,omitempty"`
	Regulation      string   `json:"regulation,omitempty"`
	LegalProvision  string   `json:"legal_provision,omitempty"`
	EffectiveDate   string   `json:"effective_date,omitempty"`
	VerifiedDate    string   `json:"verification_date,omitempty"`
	Authority       string   `json:"issuing_authority,omitempty"`
	AllowedRoles    []string `json:"allowed_roles,omitempty"`
	ConfirmProvider bool     `json:"confirm_external_processing"`
}

type Document struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"-"`
	OrganisationID string    `json:"organisation_id"`
	Title          string    `json:"title"`
	SourceType     string    `json:"source_type"`
	Status         string    `json:"status"`
	ContentHash    string    `json:"content_hash"`
	OfficialURL    string    `json:"official_source_url,omitempty"`
	Jurisdiction   string    `json:"jurisdiction,omitempty"`
	Regulation     string    `json:"regulation,omitempty"`
	LegalProvision string    `json:"legal_provision,omitempty"`
	EffectiveDate  string    `json:"effective_date,omitempty"`
	VerifiedDate   string    `json:"verification_date,omitempty"`
	Authority      string    `json:"issuing_authority,omitempty"`
	AllowedRoles   []string  `json:"allowed_roles"`
	CreatedBy      string    `json:"created_by"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type DocumentReview struct {
	OrganisationID string `json:"organisation_id"`
	DocumentID     string `json:"document_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Draft struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	Task           Task      `json:"task"`
	Status         string    `json:"status"`
	CreatedBy      string    `json:"created_by"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Answer         Answer    `json:"answer"`
}

type DraftReview struct {
	OrganisationID string `json:"organisation_id"`
	DraftID        string `json:"draft_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type SearchRequest struct {
	OrganisationID  string `json:"organisation_id"`
	Task            Task   `json:"task"`
	Question        string `json:"question"`
	Material        string `json:"material,omitempty"`
	ConfirmProvider bool   `json:"confirm_external_processing"`
}

type Citation struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	SourceType     string `json:"source_type"`
	Excerpt        string `json:"excerpt"`
	Official       bool   `json:"official"`
	Jurisdiction   string `json:"jurisdiction,omitempty"`
	Regulation     string `json:"regulation,omitempty"`
	LegalProvision string `json:"legal_provision,omitempty"`
	OfficialURL    string `json:"official_source_url,omitempty"`
	EffectiveDate  string `json:"effective_date,omitempty"`
	VerifiedDate   string `json:"verification_date,omitempty"`
	Authority      string `json:"issuing_authority,omitempty"`
}

type Answer struct {
	ID                  string     `json:"id"`
	Status              string     `json:"status"`
	Task                Task       `json:"task"`
	Response            string     `json:"response"`
	Citations           []Citation `json:"citations"`
	Confidence          string     `json:"confidence"`
	ConfidenceNote      string     `json:"confidence_note"`
	Limitations         []string   `json:"limitations"`
	RequiresHumanReview bool       `json:"requires_human_review"`
	ExecutionPerformed  bool       `json:"execution_performed"`
	Model               string     `json:"model"`
}

type Source struct {
	ID             string
	Title          string
	SourceType     string
	Text           string
	Official       bool
	Jurisdiction   string
	Regulation     string
	LegalProvision string
	OfficialURL    string
	EffectiveDate  string
	VerifiedDate   string
	Authority      string
}

type ModelAnswer struct {
	Response       string   `json:"response"`
	CitedSourceIDs []string `json:"cited_source_ids"`
	Confidence     string   `json:"confidence"`
	Limitations    []string `json:"limitations"`
}

type SearchScope struct {
	TenantID       string
	OrganisationID string
	Subject        string
	Roles          []string
}

type Store interface {
	CreateDocument(context.Context, string, string, DocumentInput, []string, [][]float32) (Document, error)
	ListDocuments(context.Context, string, string) ([]Document, error)
	ReviewDocument(context.Context, string, string, string, DocumentReview) (Document, error)
	CreateDraft(context.Context, string, string, string, Task, Answer, string, []string, string) (Draft, error)
	ListDrafts(context.Context, string, string) ([]Draft, error)
	ReviewDraft(context.Context, string, string, string, DraftReview) (Draft, error)
	SearchDocuments(context.Context, SearchScope, []float32, []string, int) ([]Source, error)
	SearchInventory(context.Context, SearchScope, string, int) ([]Source, error)
}

type Provider interface {
	Embed(context.Context, []string) ([][]float32, error)
	Complete(context.Context, Task, string, string, []Source) (ModelAnswer, error)
	Model() string
}

func ValidateDocumentInput(input DocumentInput) error {
	if input.OrganisationID == "" || input.Title == "" || input.Content == "" ||
		len([]rune(input.Title)) > 240 || len([]rune(input.Content)) > MaxDocumentRunes {
		return ErrInvalidInput
	}
	if len([]rune(input.OfficialURL)) > 2048 || len([]rune(input.Jurisdiction)) > 3 ||
		len([]rune(input.Regulation)) > 240 || len([]rune(input.LegalProvision)) > 240 ||
		len([]rune(input.Authority)) > 240 {
		return ErrInvalidInput
	}
	switch input.SourceType {
	case "official_legal", "privacy_notice", "contract", "assessment", "incident", "audit", "other":
	default:
		return ErrInvalidInput
	}
	if input.SourceType == "official_legal" {
		if input.OfficialURL == "" || input.Jurisdiction == "" || input.Regulation == "" ||
			input.LegalProvision == "" || input.EffectiveDate == "" || input.VerifiedDate == "" ||
			input.Authority == "" {
			return ErrInvalidInput
		}
		if _, err := time.Parse("2006-01-02", input.EffectiveDate); err != nil {
			return ErrInvalidInput
		}
		if _, err := time.Parse("2006-01-02", input.VerifiedDate); err != nil {
			return ErrInvalidInput
		}
	}
	for _, role := range input.AllowedRoles {
		if strings.TrimSpace(role) == "" || len([]rune(role)) > 100 {
			return ErrInvalidInput
		}
	}
	if len(input.AllowedRoles) > 20 {
		return ErrInvalidInput
	}
	return nil
}
