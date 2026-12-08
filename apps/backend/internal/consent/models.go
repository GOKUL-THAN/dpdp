package consent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrNotFound              = errors.New("consent record not found")
	ErrConflict              = errors.New("consent action conflicts with current state")
	ErrIdempotencyConflict   = errors.New("idempotency key reused with different request")
	ErrUnauthorizedConnector = errors.New("connector is not authorized for this destination")
	ErrUnauthorized          = errors.New("user is not authorized for this organisation")
)

type Purpose struct {
	ID                  string    `json:"id"`
	OrganisationID      string    `json:"organisation_id"`
	PurposeCode         string    `json:"purpose_code"`
	PurposeName         string    `json:"purpose_name"`
	Description         string    `json:"description,omitempty"`
	ProcessingAuthority string    `json:"processing_authority"`
	JurisdictionCodes   []string  `json:"jurisdiction_codes"`
	ConsentExpiryDays   *int      `json:"consent_expiry_days,omitempty"`
	Active              bool      `json:"active"`
	CreatedBy           string    `json:"-"`
	CreatedAt           time.Time `json:"created_at"`
}

type JurisdictionRule struct {
	ID                   string                 `json:"id"`
	OrganisationID       string                 `json:"organisation_id"`
	JurisdictionCode     string                 `json:"jurisdiction_code"`
	RuleCode             string                 `json:"rule_code"`
	MechanismCode        string                 `json:"mechanism_code"`
	SupportedAuthorities []string               `json:"supported_authorities"`
	PreferenceCodes      []string               `json:"preference_codes"`
	SupportedChoices     []string               `json:"supported_choices"`
	EffectiveFrom        *time.Time             `json:"effective_from,omitempty"`
	EffectiveTo          *time.Time             `json:"effective_to,omitempty"`
	OfficialSourceURL    string                 `json:"official_source_url,omitempty"`
	ReviewStatus         string                 `json:"review_status"`
	ReviewedBy           string                 `json:"reviewed_by,omitempty"`
	Active               bool                   `json:"active"`
	CreatedBy            string                 `json:"-"`
	Configuration        map[string]interface{} `json:"configuration"`
	CreatedAt            time.Time              `json:"created_at"`
}

type Notice struct {
	ID                string     `json:"id"`
	OrganisationID    string     `json:"organisation_id"`
	NoticeCode        string     `json:"notice_code"`
	Version           int        `json:"version"`
	Title             string     `json:"title"`
	NoticeURL         string     `json:"notice_url,omitempty"`
	Content           string     `json:"content"`
	ContentHash       string     `json:"content_hash"`
	JurisdictionCodes []string   `json:"jurisdiction_codes"`
	LanguageCode      string     `json:"language_code"`
	TemplateID        string     `json:"template_id,omitempty"`
	PurposeIDs        []string   `json:"purpose_ids"`
	ActivityAssetIDs  []string   `json:"processing_activity_asset_ids"`
	Locales           []string   `json:"locales"`
	EffectiveFrom     *time.Time `json:"effective_from,omitempty"`
	Status            string     `json:"status"`
	ReviewStatus      string     `json:"review_status"`
	ReviewedBy        string     `json:"reviewed_by,omitempty"`
	ReviewNotes       string     `json:"review_notes,omitempty"`
	PublishedBy       string     `json:"published_by,omitempty"`
	PublishedAt       *time.Time `json:"published_at,omitempty"`
	PublicURL         string     `json:"public_url,omitempty"`
	CreatedBy         string     `json:"-"`
	CreatedAt         time.Time  `json:"created_at"`
}

type NoticeTemplate struct {
	ID               string    `json:"id"`
	OrganisationID   string    `json:"organisation_id"`
	JurisdictionCode string    `json:"jurisdiction_code"`
	LanguageCode     string    `json:"language_code"`
	TemplateCode     string    `json:"template_code"`
	Version          int       `json:"version"`
	TemplateName     string    `json:"template_name"`
	Content          string    `json:"content"`
	SourceURL        string    `json:"source_url,omitempty"`
	ReviewStatus     string    `json:"review_status"`
	ReviewedBy       string    `json:"reviewed_by,omitempty"`
	CreatedBy        string    `json:"-"`
	CreatedAt        time.Time `json:"created_at"`
}

type NoticeTranslation struct {
	OrganisationID string    `json:"organisation_id,omitempty"`
	NoticeID       string    `json:"notice_id"`
	LanguageCode   string    `json:"language_code"`
	Title          string    `json:"title"`
	Content        string    `json:"content"`
	ContentHash    string    `json:"content_hash"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type NoticeReview struct {
	ID         string    `json:"id"`
	NoticeID   string    `json:"notice_id,omitempty"`
	TemplateID string    `json:"template_id,omitempty"`
	Decision   string    `json:"decision"`
	Reviewer   string    `json:"reviewer_subject"`
	Comments   string    `json:"comments,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type PublicNotice struct {
	OrganisationID string    `json:"organisation_id"`
	NoticeID       string    `json:"notice_id"`
	NoticeCode     string    `json:"notice_code"`
	Version        int       `json:"version"`
	Title          string    `json:"title"`
	LanguageCode   string    `json:"language_code"`
	Content        string    `json:"content"`
	ContentHash    string    `json:"content_hash"`
	PublishedAt    time.Time `json:"published_at"`
}

type NoticeAcknowledgement struct {
	NoticeID               string    `json:"notice_id"`
	SubjectRef             string    `json:"subject_ref"`
	LanguageCode           string    `json:"language_code"`
	SourceApplication      string    `json:"source_application"`
	AcknowledgementChannel string    `json:"acknowledgement_channel"`
	AcknowledgedAt         time.Time `json:"acknowledged_at"`
}

type NoticeNotification struct {
	ID         string    `json:"id"`
	NoticeID   string    `json:"notice_id"`
	NoticeCode string    `json:"notice_code"`
	Version    int       `json:"version"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}

type NoticeDraftRequest struct {
	OrganisationID    string   `json:"organisation_id"`
	NoticeCode        string   `json:"notice_code"`
	Title             string   `json:"title"`
	LanguageCode      string   `json:"language_code"`
	JurisdictionCodes []string `json:"jurisdiction_codes"`
	PurposeCodes      []string `json:"purpose_codes"`
	ActivityAssetIDs  []string `json:"processing_activity_asset_ids"`
	KnownFacts        string   `json:"known_facts"`
}

type NoticeDraftSuggestion struct {
	Title    string   `json:"title"`
	Content  string   `json:"content"`
	Warnings []string `json:"warnings"`
	Model    string   `json:"model"`
}

type NoticeDraftGenerator interface {
	Generate(context.Context, NoticeDraftRequest) (NoticeDraftSuggestion, error)
}

type ConsentRequest struct {
	OrganisationID    string                 `json:"organisation_id"`
	SubjectRef        string                 `json:"subject_ref"`
	PurposeCode       string                 `json:"purpose_code"`
	JurisdictionCode  string                 `json:"jurisdiction_code"`
	NoticeCode        string                 `json:"notice_code"`
	NoticeVersion     int                    `json:"notice_version"`
	CollectionChannel string                 `json:"collection_channel"`
	ExpiresAt         *time.Time             `json:"expires_at,omitempty"`
	Evidence          map[string]interface{} `json:"evidence"`
	IdempotencyKey    string                 `json:"idempotency_key,omitempty"`
}

type WithdrawalRequest struct {
	OrganisationID    string                 `json:"organisation_id"`
	SubjectRef        string                 `json:"subject_ref"`
	PurposeCode       string                 `json:"purpose_code"`
	JurisdictionCode  string                 `json:"jurisdiction_code"`
	CollectionChannel string                 `json:"collection_channel"`
	Evidence          map[string]interface{} `json:"evidence"`
	IdempotencyKey    string                 `json:"idempotency_key,omitempty"`
}

type PreferenceRequest struct {
	OrganisationID    string                 `json:"organisation_id"`
	SubjectRef        string                 `json:"subject_ref"`
	PreferenceCode    string                 `json:"preference_code"`
	JurisdictionCode  string                 `json:"jurisdiction_code"`
	Choice            string                 `json:"choice"`
	CollectionChannel string                 `json:"collection_channel"`
	NoticeCode        string                 `json:"notice_code,omitempty"`
	NoticeVersion     int                    `json:"notice_version,omitempty"`
	Evidence          map[string]interface{} `json:"evidence"`
	IdempotencyKey    string                 `json:"idempotency_key,omitempty"`
}

type Event struct {
	ID                string                 `json:"id"`
	OrganisationID    string                 `json:"organisation_id"`
	SubjectRef        string                 `json:"subject_ref"`
	PurposeCode       string                 `json:"purpose_code,omitempty"`
	PreferenceCode    string                 `json:"preference_code,omitempty"`
	JurisdictionCode  string                 `json:"jurisdiction_code"`
	EventType         string                 `json:"event_type"`
	PreferenceChoice  string                 `json:"preference_choice,omitempty"`
	NoticeCode        string                 `json:"notice_code,omitempty"`
	NoticeVersion     int                    `json:"notice_version,omitempty"`
	SourceApplication string                 `json:"source_application"`
	CollectionChannel string                 `json:"collection_channel"`
	OccurredAt        time.Time              `json:"occurred_at"`
	ExpiresAt         *time.Time             `json:"expires_at,omitempty"`
	EvidenceHash      string                 `json:"evidence_hash,omitempty"`
	Evidence          map[string]interface{} `json:"evidence"`
	ActorSubject      string                 `json:"actor_subject,omitempty"`
}

type ConsentState struct {
	SubjectRef       string     `json:"subject_ref"`
	PurposeCode      string     `json:"purpose_code"`
	JurisdictionCode string     `json:"jurisdiction_code"`
	State            string     `json:"state"`
	GrantedAt        *time.Time `json:"granted_at,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type PreferenceState struct {
	SubjectRef       string    `json:"subject_ref"`
	PreferenceCode   string    `json:"preference_code"`
	JurisdictionCode string    `json:"jurisdiction_code"`
	Choice           string    `json:"choice"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type SyncDestination struct {
	ID                 string    `json:"id"`
	OrganisationID     string    `json:"organisation_id"`
	DestinationCode    string    `json:"destination_code"`
	DestinationName    string    `json:"destination_name"`
	AuthorizedClientID string    `json:"authorized_client_id"`
	Enabled            bool      `json:"enabled"`
	CreatedBy          string    `json:"-"`
	CreatedAt          time.Time `json:"created_at"`
}

type SyncTask struct {
	ID              string    `json:"id"`
	DestinationCode string    `json:"destination_code"`
	SubjectRef      string    `json:"subject_ref"`
	Action          string    `json:"action"`
	Status          string    `json:"status"`
	AttemptCount    int       `json:"attempt_count"`
	CreatedAt       time.Time `json:"created_at"`
}

type SyncAcknowledgement struct {
	Success           bool   `json:"success"`
	ExternalReference string `json:"external_reference,omitempty"`
	ResponseSummary   string `json:"response_summary,omitempty"`
	ErrorCode         string `json:"error_code,omitempty"`
}

type ReconciliationReport struct {
	ID              string              `json:"id"`
	DestinationCode string              `json:"destination_code"`
	RecordsChecked  int                 `json:"records_checked"`
	MismatchCount   int                 `json:"mismatch_count"`
	Mismatches      []map[string]string `json:"mismatches"`
	CompletedAt     time.Time           `json:"completed_at"`
}

type ReconciliationInput struct {
	DestinationCode string              `json:"destination_code"`
	RecordsChecked  int                 `json:"records_checked"`
	Mismatches      []map[string]string `json:"mismatches"`
}

type Store interface {
	ListPurposes(context.Context, string, string) ([]Purpose, error)
	CreatePurpose(context.Context, string, Purpose) (Purpose, error)
	ListRules(context.Context, string, string) ([]JurisdictionRule, error)
	CreateRule(context.Context, string, JurisdictionRule) (JurisdictionRule, error)
	ReviewRule(context.Context, string, string, string, bool) (JurisdictionRule, error)
	ActivateRule(context.Context, string, string, bool) (JurisdictionRule, error)
	ListNotices(context.Context, string, string) ([]Notice, error)
	CreateNotice(context.Context, string, Notice) (Notice, error)
	UpdateNoticeDraft(context.Context, string, string, Notice) (Notice, error)
	ListNoticeTemplates(context.Context, string, string) ([]NoticeTemplate, error)
	CreateNoticeTemplate(context.Context, string, NoticeTemplate) (NoticeTemplate, error)
	ReviewNoticeTemplate(context.Context, string, string, string, bool) (NoticeTemplate, error)
	ListNoticeTranslations(context.Context, string, string, string) ([]NoticeTranslation, error)
	UpsertNoticeTranslation(context.Context, string, string, NoticeTranslation) (NoticeTranslation, error)
	ReviewNotice(context.Context, string, string, string, string, string) (Notice, error)
	ListNoticeHistory(context.Context, string, string, string) ([]NoticeReview, error)
	PublishNotice(context.Context, string, string, string) (Notice, error)
	GetPublicNotice(context.Context, string, string, string) (PublicNotice, error)
	AcknowledgeNotice(context.Context, string, string, string, string, string, string, string) (NoticeAcknowledgement, error)
	ListNoticeAcknowledgements(context.Context, string, string, string) ([]NoticeAcknowledgement, error)
	ListNoticeNotifications(context.Context, string, string, string) ([]NoticeNotification, error)
	AcknowledgeNoticeNotification(context.Context, string, string, string, string) error
	CollectConsent(context.Context, string, string, string, ConsentRequest) (Event, error)
	WithdrawConsent(context.Context, string, string, string, WithdrawalRequest) (Event, int, error)
	SetPreference(context.Context, string, string, string, PreferenceRequest) (Event, error)
	ListConsentStates(context.Context, string, string, string) ([]ConsentState, error)
	ListPreferences(context.Context, string, string, string) ([]PreferenceState, error)
	ListEvents(context.Context, string, string, string, time.Time, time.Time, int) ([]Event, error)
	ListDestinations(context.Context, string, string) ([]SyncDestination, error)
	CreateDestination(context.Context, string, SyncDestination) (SyncDestination, error)
	ListPendingTasks(context.Context, string, string, string, string, int) ([]SyncTask, error)
	AcknowledgeTask(context.Context, string, string, string, string, SyncAcknowledgement) error
	ReconciliationSnapshot(context.Context, string, string, string, string, time.Time) ([]ConsentState, []PreferenceState, error)
	SubmitReconciliation(context.Context, string, string, string, string, ReconciliationInput) (ReconciliationReport, error)
	ProcessExpiries(context.Context, string, string, int) (int, error)
}

var (
	codePattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:-]{0,99}$`)
	jurisdictionCode  = regexp.MustCompile(`^[A-Z]{2}$`)
	languageCode      = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z][a-z]{3})?(-([A-Z]{2}|[0-9]{3}))?$`)
	evidenceHashRegex = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

var processingAuthorities = map[string]bool{
	"consent": true, "contract": true, "legal_obligation": true,
	"vital_interests": true, "public_task": true, "legitimate_interests": true,
	"specified_use": true, "other": true,
}

func ValidatePurpose(purpose Purpose) error {
	if !codePattern.MatchString(purpose.PurposeCode) || strings.TrimSpace(purpose.PurposeName) == "" {
		return errors.New("valid purpose code and name are required")
	}
	if !processingAuthorities[purpose.ProcessingAuthority] {
		return errors.New("unsupported processing authority")
	}
	if purpose.ConsentExpiryDays != nil && (*purpose.ConsentExpiryDays < 1 || *purpose.ConsentExpiryDays > 36500) {
		return errors.New("consent expiry must be between 1 and 36500 days")
	}
	if purpose.ConsentExpiryDays != nil && purpose.ProcessingAuthority != "consent" {
		return errors.New("consent expiry may only be set for a consent-based purpose")
	}
	for _, code := range purpose.JurisdictionCodes {
		if !jurisdictionCode.MatchString(code) {
			return errors.New("jurisdiction codes must be uppercase ISO alpha-2 codes")
		}
	}
	return nil
}

func ConsentAllowed(processingAuthority string) bool {
	return processingAuthority == "consent"
}

func ValidateRule(rule JurisdictionRule) error {
	if !jurisdictionCode.MatchString(rule.JurisdictionCode) ||
		!codePattern.MatchString(rule.RuleCode) || !codePattern.MatchString(rule.MechanismCode) {
		return errors.New("valid jurisdiction, rule code, and mechanism code are required")
	}
	for _, authority := range rule.SupportedAuthorities {
		if !processingAuthorities[authority] {
			return errors.New("unsupported processing authority in jurisdiction rule")
		}
	}
	for _, code := range append(append([]string{}, rule.PreferenceCodes...), rule.SupportedChoices...) {
		if !codePattern.MatchString(code) {
			return errors.New("preference codes and choices must be machine-safe identifiers")
		}
	}
	if rule.EffectiveFrom != nil && rule.EffectiveTo != nil && rule.EffectiveTo.Before(*rule.EffectiveFrom) {
		return errors.New("rule effective end must not precede its start")
	}
	return nil
}

func ValidateNotice(notice Notice) error {
	if !codePattern.MatchString(notice.NoticeCode) || notice.Version < 1 ||
		strings.TrimSpace(notice.Title) == "" || strings.TrimSpace(notice.Content) == "" ||
		len(notice.Content) > 65536 || !evidenceHashRegex.MatchString(notice.ContentHash) ||
		!languageCode.MatchString(notice.LanguageCode) {
		return errors.New("notice code, positive version, title, and SHA-256 content hash are required")
	}
	hash := sha256.Sum256([]byte(notice.Content))
	if hex.EncodeToString(hash[:]) != notice.ContentHash {
		return errors.New("notice content hash does not match the supplied content")
	}
	for _, code := range notice.JurisdictionCodes {
		if !jurisdictionCode.MatchString(code) {
			return errors.New("jurisdiction codes must be uppercase ISO alpha-2 codes")
		}
	}
	return nil
}

func ValidateNoticeTemplate(template NoticeTemplate) error {
	if !jurisdictionCode.MatchString(template.JurisdictionCode) ||
		!languageCode.MatchString(template.LanguageCode) ||
		!codePattern.MatchString(template.TemplateCode) ||
		template.Version < 1 ||
		strings.TrimSpace(template.TemplateName) == "" ||
		strings.TrimSpace(template.Content) == "" ||
		len(template.Content) > 65536 {
		return errors.New("valid jurisdiction, language, template code, version, name, and content are required")
	}
	if template.SourceURL != "" {
		parsed, err := url.Parse(template.SourceURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
			return errors.New("template source URL must use HTTPS")
		}
	}
	return nil
}

func ValidateSubjectAndJurisdiction(subjectRef, jurisdiction, channel string) error {
	if strings.TrimSpace(subjectRef) == "" || len(subjectRef) > 256 ||
		!jurisdictionCode.MatchString(jurisdiction) || strings.TrimSpace(channel) == "" || len(channel) > 80 {
		return errors.New("subject reference, jurisdiction code, and collection channel are required")
	}
	return nil
}
