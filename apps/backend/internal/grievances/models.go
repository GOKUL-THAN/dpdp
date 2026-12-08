package grievances

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/rights"
	"github.com/google/uuid"
)

var (
	ErrInvalidInput = errors.New("invalid grievance input")
	ErrNotFound     = errors.New("grievance record not found")
	ErrConflict     = errors.New("grievance workflow conflict")
	ErrStorage      = errors.New("grievance document storage unavailable")
	ErrIntegrity    = errors.New("grievance document integrity check failed")
)

const MaxDocumentSize = 10 << 20

var complaintCategories = []string{
	"data_access", "data_correction", "data_erasure", "privacy_notice",
	"consent", "marketing", "data_sharing", "security", "children_privacy", "other",
}

type TimelineRule struct {
	ID                  string     `json:"id"`
	OrganisationID      string     `json:"organisation_id"`
	JurisdictionCode    string     `json:"jurisdiction_code"`
	Category            string     `json:"category"`
	SourceType          string     `json:"source_type"`
	SourceReference     string     `json:"source_reference"`
	LegalCitation       string     `json:"legal_citation,omitempty"`
	OfficialSourceURL   string     `json:"official_source_url,omitempty"`
	Version             int        `json:"version"`
	DeadlineAmount      int        `json:"deadline_amount"`
	DeadlineUnit        string     `json:"deadline_unit"`
	DeadlineStarts      string     `json:"deadline_starts"`
	DeadlineStartDay    string     `json:"deadline_start_day"`
	DeadlineTimezone    string     `json:"deadline_timezone"`
	ExcludedWeekdays    []int16    `json:"excluded_weekdays,omitempty"`
	HolidayDates        []string   `json:"holiday_dates,omitempty"`
	EscalationLeadHours int        `json:"escalation_lead_hours"`
	EscalationTarget    string     `json:"escalation_target,omitempty"`
	EffectiveFrom       time.Time  `json:"effective_from"`
	EffectiveTo         *time.Time `json:"effective_to,omitempty"`
	ReviewStatus        string     `json:"review_status"`
	ReviewedBy          string     `json:"reviewed_by,omitempty"`
	Active              bool       `json:"active"`
	CreatedAt           time.Time  `json:"created_at"`
	CreatedBy           string     `json:"-"`
}

type TimelineRuleInput struct {
	OrganisationID      string     `json:"organisation_id"`
	JurisdictionCode    string     `json:"jurisdiction_code"`
	Category            string     `json:"category"`
	SourceType          string     `json:"source_type"`
	SourceReference     string     `json:"source_reference"`
	LegalCitation       string     `json:"legal_citation"`
	OfficialSourceURL   string     `json:"official_source_url"`
	Version             int        `json:"version"`
	DeadlineAmount      int        `json:"deadline_amount"`
	DeadlineUnit        string     `json:"deadline_unit"`
	DeadlineStarts      string     `json:"deadline_starts"`
	DeadlineStartDay    string     `json:"deadline_start_day"`
	DeadlineTimezone    string     `json:"deadline_timezone"`
	ExcludedWeekdays    []int16    `json:"excluded_weekdays"`
	HolidayDates        []string   `json:"holiday_dates"`
	EscalationLeadHours int        `json:"escalation_lead_hours"`
	EscalationTarget    string     `json:"escalation_target"`
	EffectiveFrom       time.Time  `json:"effective_from"`
	EffectiveTo         *time.Time `json:"effective_to,omitempty"`
}

type Complaint struct {
	ID                   string     `json:"id"`
	OrganisationID       string     `json:"organisation_id"`
	Reference            string     `json:"reference"`
	Source               string     `json:"source"`
	Category             string     `json:"category"`
	JurisdictionCode     string     `json:"jurisdiction_code"`
	JurisdictionBasis    string     `json:"jurisdiction_basis"`
	TimelineRuleID       string     `json:"timeline_rule_id"`
	TimelineRuleVersion  int        `json:"timeline_rule_version"`
	ReporterName         string     `json:"reporter_name"`
	ReporterEmail        string     `json:"reporter_email"`
	SubjectReference     string     `json:"subject_reference,omitempty"`
	Description          string     `json:"description"`
	Status               string     `json:"status"`
	AssignedDepartment   string     `json:"assigned_department,omitempty"`
	AssignedOfficer      string     `json:"assigned_officer,omitempty"`
	DeadlineAt           *time.Time `json:"deadline_at,omitempty"`
	EscalationDueAt      *time.Time `json:"escalation_due_at,omitempty"`
	EscalationLevel      int        `json:"escalation_level"`
	EscalationTarget     string     `json:"escalation_target,omitempty"`
	Resolution           string     `json:"resolution,omitempty"`
	ResolutionProposedBy string     `json:"resolution_proposed_by,omitempty"`
	ResolvedBy           string     `json:"resolved_by,omitempty"`
	ReceivedAt           time.Time  `json:"received_at"`
	TriagedAt            *time.Time `json:"triaged_at,omitempty"`
	ResolvedAt           *time.Time `json:"resolved_at,omitempty"`
	CreatedBy            string     `json:"-"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type ComplaintInput struct {
	OrganisationID    string `json:"organisation_id"`
	Category          string `json:"category"`
	JurisdictionCode  string `json:"jurisdiction_code"`
	JurisdictionBasis string `json:"jurisdiction_basis"`
	ReporterName      string `json:"reporter_name"`
	ReporterEmail     string `json:"reporter_email"`
	SubjectReference  string `json:"subject_reference"`
	Description       string `json:"description"`
}

type PublicReceipt struct {
	Reference     string     `json:"reference"`
	TrackingToken string     `json:"tracking_token"`
	Status        string     `json:"status"`
	DeadlineAt    *time.Time `json:"deadline_at,omitempty"`
	ReceivedAt    time.Time  `json:"received_at"`
}

type PublicStatus struct {
	Reference        string          `json:"reference"`
	Category         string          `json:"category"`
	JurisdictionCode string          `json:"jurisdiction_code"`
	Status           string          `json:"status"`
	DeadlineAt       *time.Time      `json:"deadline_at,omitempty"`
	Resolution       string          `json:"resolution,omitempty"`
	ReceivedAt       time.Time       `json:"received_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	Messages         []PublicMessage `json:"messages"`
}

type PublicMessage struct {
	Subject   string    `json:"subject,omitempty"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type ActionInput struct {
	OrganisationID    string `json:"organisation_id"`
	ComplaintID       string `json:"complaint_id"`
	Action            string `json:"action"`
	Note              string `json:"note"`
	Department        string `json:"department"`
	Officer           string `json:"officer"`
	Category          string `json:"category"`
	JurisdictionCode  string `json:"jurisdiction_code"`
	JurisdictionBasis string `json:"jurisdiction_basis"`
	Resolution        string `json:"resolution"`
	EscalationTarget  string `json:"escalation_target"`
}

type ResolutionReview struct {
	OrganisationID string `json:"organisation_id"`
	ComplaintID    string `json:"complaint_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Communication struct {
	ID                string    `json:"id"`
	ComplaintID       string    `json:"complaint_id"`
	Direction         string    `json:"direction"`
	Channel           string    `json:"channel"`
	Subject           string    `json:"subject,omitempty"`
	Message           string    `json:"message"`
	Visibility        string    `json:"visibility"`
	ExternalReference string    `json:"external_reference,omitempty"`
	CreatedBy         string    `json:"created_by"`
	CreatedAt         time.Time `json:"created_at"`
}

type CommunicationInput struct {
	OrganisationID    string `json:"organisation_id"`
	ComplaintID       string `json:"complaint_id"`
	Direction         string `json:"direction"`
	Channel           string `json:"channel"`
	Subject           string `json:"subject"`
	Message           string `json:"message"`
	Visibility        string `json:"visibility"`
	ExternalReference string `json:"external_reference"`
}

type Document struct {
	ID          string    `json:"id"`
	ComplaintID string    `json:"complaint_id"`
	FileName    string    `json:"file_name"`
	ContentType string    `json:"content_type"`
	ContentHash string    `json:"content_sha256"`
	SizeBytes   int64     `json:"size_bytes"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

type DocumentInput struct {
	FileName    string
	ContentType string
	Content     []byte
}

type DocumentResult struct {
	Document Document
	Content  []byte
}

type DocumentStorage interface {
	Put(context.Context, string, string, []byte) error
	Get(context.Context, string, string) ([]byte, error)
	Delete(context.Context, string, string) error
}

type RegulatoryEscalation struct {
	ID                string     `json:"id"`
	ComplaintID       string     `json:"complaint_id"`
	JurisdictionCode  string     `json:"jurisdiction_code"`
	AuthorityName     string     `json:"authority_name"`
	SourceType        string     `json:"source_type"`
	SourceReference   string     `json:"source_reference"`
	LegalCitation     string     `json:"legal_citation,omitempty"`
	OfficialSourceURL string     `json:"official_source_url,omitempty"`
	Rationale         string     `json:"rationale"`
	Status            string     `json:"status"`
	ExternalReference string     `json:"external_reference,omitempty"`
	CreatedBy         string     `json:"created_by"`
	ReviewedBy        string     `json:"reviewed_by,omitempty"`
	ReviewRationale   string     `json:"review_rationale,omitempty"`
	SentBy            string     `json:"sent_by,omitempty"`
	SentAt            *time.Time `json:"sent_at,omitempty"`
	AcknowledgedAt    *time.Time `json:"acknowledged_at,omitempty"`
	ClosedAt          *time.Time `json:"closed_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type RegulatoryEscalationInput struct {
	OrganisationID    string `json:"organisation_id"`
	ComplaintID       string `json:"complaint_id"`
	JurisdictionCode  string `json:"jurisdiction_code"`
	AuthorityName     string `json:"authority_name"`
	SourceType        string `json:"source_type"`
	SourceReference   string `json:"source_reference"`
	LegalCitation     string `json:"legal_citation"`
	OfficialSourceURL string `json:"official_source_url"`
	Rationale         string `json:"rationale"`
}

type RegulatoryEscalationReview struct {
	OrganisationID string `json:"organisation_id"`
	EscalationID   string `json:"escalation_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type RegulatoryEscalationAction struct {
	OrganisationID    string `json:"organisation_id"`
	EscalationID      string `json:"escalation_id"`
	Action            string `json:"action"`
	Rationale         string `json:"rationale"`
	ExternalReference string `json:"external_reference"`
}

type Event struct {
	ID          string                 `json:"id"`
	ComplaintID string                 `json:"complaint_id"`
	Action      string                 `json:"action"`
	Actor       string                 `json:"actor"`
	Details     map[string]interface{} `json:"details"`
	CreatedAt   time.Time              `json:"created_at"`
}

type Report struct {
	GeneratedAt    time.Time      `json:"generated_at"`
	Total          int            `json:"total"`
	Overdue        int            `json:"overdue"`
	EscalationDue  int            `json:"escalation_due"`
	Unassigned     int            `json:"unassigned"`
	ByStatus       map[string]int `json:"by_status"`
	ByCategory     map[string]int `json:"by_category"`
	ByJurisdiction map[string]int `json:"by_jurisdiction"`
}

type Store interface {
	ListRules(context.Context, string, string, string, string, bool) ([]TimelineRule, error)
	CreateRule(context.Context, string, string, TimelineRuleInput) (TimelineRule, error)
	ReviewRule(context.Context, string, string, string, bool, string) (TimelineRule, error)
	ActivateRule(context.Context, string, string, bool) (TimelineRule, error)
	CreateComplaint(context.Context, string, string, ComplaintInput) (Complaint, error)
	SubmitPublicComplaint(context.Context, string, ComplaintInput) (PublicReceipt, error)
	GetPublicStatus(context.Context, string, string, string, string) (PublicStatus, error)
	ListComplaints(context.Context, string, string, string, bool, string, int) ([]Complaint, error)
	ApplyAction(context.Context, string, string, string, bool, ActionInput) (Complaint, error)
	ReviewResolution(context.Context, string, string, ResolutionReview) (Complaint, error)
	AddCommunication(context.Context, string, string, bool, CommunicationInput) (Communication, error)
	ListCommunications(context.Context, string, string, string, string, bool) ([]Communication, error)
	AddDocument(context.Context, string, string, string, bool, string, DocumentInput, DocumentStorage) (Document, error)
	ListDocuments(context.Context, string, string, string, string, bool, bool) ([]Document, error)
	GetDocument(context.Context, string, string, string, bool, bool, string, DocumentStorage) (DocumentResult, error)
	CreateRegulatoryEscalation(context.Context, string, string, bool, RegulatoryEscalationInput) (RegulatoryEscalation, error)
	ListRegulatoryEscalations(context.Context, string, string, string, string, bool) ([]RegulatoryEscalation, error)
	ReviewRegulatoryEscalation(context.Context, string, string, RegulatoryEscalationReview) (RegulatoryEscalation, error)
	ApplyRegulatoryEscalationAction(context.Context, string, string, bool, RegulatoryEscalationAction) (RegulatoryEscalation, error)
	ListHistory(context.Context, string, string, string, string, bool) ([]Event, error)
	BuildReport(context.Context, string, string) (Report, error)
}

func validID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func ValidCategory(value string) bool {
	for _, category := range complaintCategories {
		if value == category {
			return true
		}
	}
	return false
}

func ValidateTimelineRule(input TimelineRuleInput) error {
	if !validID(input.OrganisationID) || !rights.ValidJurisdictionCode(input.JurisdictionCode) ||
		!ValidCategory(input.Category) || (input.SourceType != "law" && input.SourceType != "policy") ||
		strings.TrimSpace(input.SourceReference) == "" || len(input.SourceReference) > 500 ||
		input.Version < 1 || input.DeadlineAmount < 1 || input.DeadlineAmount > 10000 ||
		input.EffectiveFrom.IsZero() || input.EscalationLeadHours < 0 || input.EscalationLeadHours > 8760 ||
		len(input.EscalationTarget) > 200 {
		return ErrInvalidInput
	}
	if input.SourceType == "law" && strings.TrimSpace(input.LegalCitation) == "" {
		return ErrInvalidInput
	}
	if len(input.LegalCitation) > 1000 || len(input.OfficialSourceURL) > 2000 {
		return ErrInvalidInput
	}
	if input.OfficialSourceURL != "" {
		source, err := url.Parse(input.OfficialSourceURL)
		if err != nil || source.Scheme != "https" || source.Host == "" || source.User != nil {
			return ErrInvalidInput
		}
	}
	if input.SourceType == "law" && input.OfficialSourceURL == "" {
		return ErrInvalidInput
	}
	if input.EscalationLeadHours > 0 && strings.TrimSpace(input.EscalationTarget) == "" {
		return ErrInvalidInput
	}
	if input.DeadlineUnit != "calendar_days" && input.DeadlineUnit != "calendar_months" &&
		input.DeadlineUnit != "business_days" {
		return ErrInvalidInput
	}
	if input.DeadlineStarts != "received" && input.DeadlineStarts != "triaged" {
		return ErrInvalidInput
	}
	if input.DeadlineStartDay != "include" && input.DeadlineStartDay != "exclude" {
		return ErrInvalidInput
	}
	if _, err := time.LoadLocation(input.DeadlineTimezone); err != nil {
		return ErrInvalidInput
	}
	if input.EffectiveTo != nil && input.EffectiveTo.Before(input.EffectiveFrom) {
		return ErrInvalidInput
	}
	if input.DeadlineUnit == "business_days" && (len(input.ExcludedWeekdays) == 0 ||
		len(input.ExcludedWeekdays) > 6) {
		return ErrInvalidInput
	}
	seen := make(map[int16]struct{}, len(input.ExcludedWeekdays))
	for _, weekday := range input.ExcludedWeekdays {
		if weekday < 0 || weekday > 6 {
			return ErrInvalidInput
		}
		if _, exists := seen[weekday]; exists {
			return ErrInvalidInput
		}
		seen[weekday] = struct{}{}
	}
	for _, date := range input.HolidayDates {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return ErrInvalidInput
		}
	}
	return nil
}

func ValidateComplaintInput(input ComplaintInput) error {
	if !validID(input.OrganisationID) || !ValidCategory(input.Category) ||
		!rights.ValidJurisdictionCode(input.JurisdictionCode) ||
		strings.TrimSpace(input.JurisdictionBasis) == "" || len(input.JurisdictionBasis) > 2000 ||
		strings.TrimSpace(input.ReporterName) == "" || len(input.ReporterName) > 200 ||
		len(input.ReporterEmail) > 254 || len(input.SubjectReference) > 500 ||
		strings.TrimSpace(input.Description) == "" || len(input.Description) > 20000 {
		return ErrInvalidInput
	}
	address, err := mail.ParseAddress(input.ReporterEmail)
	if err != nil || address.Address != input.ReporterEmail {
		return ErrInvalidInput
	}
	return nil
}

func ValidateAction(input ActionInput) error {
	if !validID(input.OrganisationID) || !validID(input.ComplaintID) ||
		len(input.Note) > 4000 || len(input.Department) > 200 || len(input.Officer) > 200 ||
		len(input.JurisdictionBasis) > 2000 || len(input.Resolution) > 10000 ||
		len(input.EscalationTarget) > 200 {
		return ErrInvalidInput
	}
	switch input.Action {
	case "triage":
		if !ValidCategory(input.Category) || !rights.ValidJurisdictionCode(input.JurisdictionCode) ||
			strings.TrimSpace(input.JurisdictionBasis) == "" ||
			strings.TrimSpace(input.Department) == "" || strings.TrimSpace(input.Officer) == "" {
			return ErrInvalidInput
		}
	case "start_investigation", "await_complainant", "resume":
	case "assign":
		if strings.TrimSpace(input.Department) == "" || strings.TrimSpace(input.Officer) == "" {
			return ErrInvalidInput
		}
	case "escalate":
		if strings.TrimSpace(input.Note) == "" || strings.TrimSpace(input.EscalationTarget) == "" {
			return ErrInvalidInput
		}
	case "propose_resolution":
		if len(strings.TrimSpace(input.Resolution)) < 10 {
			return ErrInvalidInput
		}
	case "withdraw", "reopen":
		if len(strings.TrimSpace(input.Note)) < 10 {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}
	return nil
}

func ValidateResolutionReview(input ResolutionReview) error {
	if !validID(input.OrganisationID) || !validID(input.ComplaintID) ||
		(input.Decision != "approve" && input.Decision != "reject") ||
		len(strings.TrimSpace(input.Rationale)) < 10 || len(input.Rationale) > 2000 {
		return ErrInvalidInput
	}
	return nil
}

func ValidateCommunication(input CommunicationInput) error {
	if !validID(input.OrganisationID) || !validID(input.ComplaintID) ||
		(input.Direction != "inbound" && input.Direction != "outbound") ||
		(input.Channel != "portal" && input.Channel != "email" && input.Channel != "phone" &&
			input.Channel != "letter" && input.Channel != "other") ||
		(input.Visibility != "public" && input.Visibility != "internal") ||
		strings.TrimSpace(input.Message) == "" || len(input.Subject) > 300 ||
		len(input.Message) > 10000 || len(input.ExternalReference) > 500 {
		return ErrInvalidInput
	}
	if input.Visibility == "public" && input.Direction != "outbound" {
		return ErrInvalidInput
	}
	return nil
}

func ValidateDocument(input DocumentInput) error {
	if len(input.Content) == 0 || len(input.Content) > MaxDocumentSize ||
		strings.TrimSpace(input.FileName) != input.FileName ||
		filepath.Base(input.FileName) != input.FileName ||
		strings.ContainsAny(input.FileName, `/\`) || len(input.FileName) > 255 {
		return ErrInvalidInput
	}
	detected := http.DetectContentType(input.Content)
	switch input.ContentType {
	case "application/pdf":
		if filepath.Ext(input.FileName) != ".pdf" || detected != "application/pdf" {
			return ErrInvalidInput
		}
	case "text/plain":
		if filepath.Ext(input.FileName) != ".txt" || !strings.HasPrefix(detected, "text/plain") {
			return ErrInvalidInput
		}
	case "image/png":
		if filepath.Ext(input.FileName) != ".png" || detected != "image/png" {
			return ErrInvalidInput
		}
	case "image/jpeg":
		extension := filepath.Ext(input.FileName)
		if (extension != ".jpg" && extension != ".jpeg") || detected != "image/jpeg" {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}
	return nil
}

func ValidateRegulatoryEscalation(input RegulatoryEscalationInput) error {
	if !validID(input.OrganisationID) || !validID(input.ComplaintID) ||
		!rights.ValidJurisdictionCode(input.JurisdictionCode) ||
		strings.TrimSpace(input.AuthorityName) == "" || len(input.AuthorityName) > 300 ||
		(input.SourceType != "law" && input.SourceType != "policy") ||
		strings.TrimSpace(input.SourceReference) == "" || len(input.SourceReference) > 500 ||
		len(input.LegalCitation) > 1000 || len(input.OfficialSourceURL) > 2000 ||
		len(strings.TrimSpace(input.Rationale)) < 10 || len(input.Rationale) > 4000 {
		return ErrInvalidInput
	}
	if input.SourceType == "law" && (strings.TrimSpace(input.LegalCitation) == "" ||
		!validHTTPSURL(input.OfficialSourceURL)) {
		return ErrInvalidInput
	}
	if input.OfficialSourceURL != "" && !validHTTPSURL(input.OfficialSourceURL) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRegulatoryEscalationReview(input RegulatoryEscalationReview) error {
	if !validID(input.OrganisationID) || !validID(input.EscalationID) ||
		(input.Decision != "approve" && input.Decision != "reject") ||
		len(strings.TrimSpace(input.Rationale)) < 10 || len(input.Rationale) > 2000 {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRegulatoryEscalationAction(input RegulatoryEscalationAction) error {
	if !validID(input.OrganisationID) || !validID(input.EscalationID) ||
		len(strings.TrimSpace(input.Rationale)) < 10 || len(input.Rationale) > 2000 ||
		len(input.ExternalReference) > 500 {
		return ErrInvalidInput
	}
	switch input.Action {
	case "mark_sent":
		if strings.TrimSpace(input.ExternalReference) == "" {
			return ErrInvalidInput
		}
		return nil
	case "acknowledge", "close":
		return nil
	default:
		return ErrInvalidInput
	}
}

func validHTTPSURL(value string) bool {
	source, err := url.Parse(value)
	return err == nil && source.Scheme == "https" && source.Host != "" && source.User == nil
}

func ComputeDeadline(start time.Time, rule TimelineRule) (time.Time, error) {
	return rights.ComputeDeadline(start, rule.DeadlineAmount, rule.DeadlineUnit,
		rule.DeadlineStartDay, rule.DeadlineTimezone, rule.ExcludedWeekdays, rule.HolidayDates)
}
