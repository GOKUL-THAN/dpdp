package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalidInput = errors.New("invalid audit input")
	ErrNotFound     = errors.New("audit record not found")
	ErrConflict     = errors.New("audit workflow conflict")
	ErrStorage      = errors.New("audit document storage unavailable")
	ErrIntegrity    = errors.New("audit evidence integrity check failed")
)

const MaxAttachmentSize = 25 << 20

type Project struct {
	ID             string     `json:"id"`
	OrganisationID string     `json:"organisation_id"`
	Code           string     `json:"code"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	AuditType      string     `json:"audit_type"`
	Status         string     `json:"status"`
	StartsAt       *time.Time `json:"starts_at,omitempty"`
	DueAt          *time.Time `json:"due_at,omitempty"`
	CreatedBy      string     `json:"created_by"`
	ReviewedBy     string     `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type ProjectInput struct {
	OrganisationID string     `json:"organisation_id"`
	Code           string     `json:"code"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	AuditType      string     `json:"audit_type"`
	StartsAt       *time.Time `json:"starts_at,omitempty"`
	DueAt          *time.Time `json:"due_at,omitempty"`
}

type ProjectReview struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type ProjectClosure struct {
	ID               string     `json:"id"`
	OrganisationID   string     `json:"organisation_id"`
	ProjectID        string     `json:"project_id"`
	Version          int        `json:"version"`
	Status           string     `json:"status"`
	RequestRationale string     `json:"request_rationale"`
	RequestedBy      string     `json:"requested_by"`
	ReviewRationale  string     `json:"review_rationale,omitempty"`
	ReviewedBy       string     `json:"reviewed_by,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	ReviewedAt       *time.Time `json:"reviewed_at,omitempty"`
}

type ProjectClosureInput struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	Rationale      string `json:"rationale"`
}

type ProjectClosureReview struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	ClosureID      string `json:"closure_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Scope struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	ProjectID      string    `json:"project_id"`
	ScopeType      string    `json:"scope_type"`
	Reference      string    `json:"reference,omitempty"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

type ScopeInput struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	ScopeType      string `json:"scope_type"`
	Reference      string `json:"reference,omitempty"`
	Title          string `json:"title"`
	Description    string `json:"description"`
}

type Assignment struct {
	ID             string     `json:"id"`
	OrganisationID string     `json:"organisation_id"`
	ProjectID      string     `json:"project_id"`
	ScopeID        string     `json:"scope_id"`
	AuditorSubject string     `json:"auditor_subject"`
	AssignedBy     string     `json:"assigned_by"`
	Status         string     `json:"status"`
	RevokedBy      string     `json:"revoked_by,omitempty"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type AssignmentInput struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	ScopeID        string `json:"scope_id"`
	AuditorSubject string `json:"auditor_subject"`
}

type AssignmentRevocation struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	AssignmentID   string `json:"assignment_id"`
	Rationale      string `json:"rationale"`
}

type ControlTest struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	ProjectID      string    `json:"project_id"`
	ScopeID        string    `json:"scope_id"`
	ControlRef     string    `json:"control_reference"`
	Procedure      string    `json:"procedure"`
	Outcome        string    `json:"outcome"`
	Notes          string    `json:"notes"`
	TestedBy       string    `json:"tested_by"`
	TestedAt       time.Time `json:"tested_at"`
	SupersedesID   string    `json:"supersedes_id,omitempty"`
}

type ControlTestInput struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	ScopeID        string `json:"scope_id"`
	ControlRef     string `json:"control_reference"`
	Procedure      string `json:"procedure"`
	Outcome        string `json:"outcome"`
	Notes          string `json:"notes"`
	SupersedesID   string `json:"supersedes_id,omitempty"`
}

type Evidence struct {
	ID             string            `json:"id"`
	OrganisationID string            `json:"organisation_id"`
	ProjectID      string            `json:"project_id"`
	ScopeID        string            `json:"scope_id"`
	Title          string            `json:"title"`
	Description    string            `json:"description"`
	Status         string            `json:"status"`
	CreatedBy      string            `json:"created_by"`
	CreatedAt      time.Time         `json:"created_at"`
	Versions       []EvidenceVersion `json:"versions,omitempty"`
}

type EvidenceInput struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	ScopeID        string `json:"scope_id"`
	Title          string `json:"title"`
	Description    string `json:"description"`
}

type EvidenceVersion struct {
	ID              string     `json:"id"`
	OrganisationID  string     `json:"organisation_id"`
	EvidenceID      string     `json:"evidence_id"`
	Version         int        `json:"version"`
	FileName        string     `json:"file_name"`
	ContentType     string     `json:"content_type"`
	ContentHash     string     `json:"content_sha256"`
	SizeBytes       int64      `json:"size_bytes"`
	Status          string     `json:"status"`
	UploadedBy      string     `json:"uploaded_by"`
	ReviewedBy      string     `json:"reviewed_by,omitempty"`
	ReviewRationale string     `json:"review_rationale,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
}

type EvidenceVersionInput struct {
	FileName    string
	ContentType string
	Content     []byte
}

type EvidenceVersionReview struct {
	OrganisationID string `json:"organisation_id"`
	VersionID      string `json:"version_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type EvidenceDocument struct {
	Version    EvidenceVersion
	Content    []byte
	storageKey string
}

type Finding struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	ProjectID      string    `json:"project_id"`
	ScopeID        string    `json:"scope_id"`
	TestID         string    `json:"test_id,omitempty"`
	Title          string    `json:"title"`
	Description    string    `json:"description"`
	Severity       string    `json:"severity"`
	Status         string    `json:"status"`
	CreatedBy      string    `json:"created_by"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type FindingInput struct {
	OrganisationID string `json:"organisation_id"`
	ProjectID      string `json:"project_id"`
	ScopeID        string `json:"scope_id"`
	TestID         string `json:"test_id,omitempty"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Severity       string `json:"severity"`
}

type FindingReview struct {
	OrganisationID string `json:"organisation_id"`
	FindingID      string `json:"finding_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type CorrectiveAction struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	ProjectID      string    `json:"project_id"`
	FindingID      string    `json:"finding_id"`
	Title          string    `json:"title"`
	OwnerSubject   string    `json:"owner_subject"`
	DueAt          time.Time `json:"due_at"`
	Status         string    `json:"status"`
	Resolution     string    `json:"resolution,omitempty"`
	CreatedBy      string    `json:"created_by"`
	VerifiedBy     string    `json:"verified_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type CorrectiveActionInput struct {
	OrganisationID string    `json:"organisation_id"`
	ProjectID      string    `json:"project_id"`
	FindingID      string    `json:"finding_id"`
	Title          string    `json:"title"`
	OwnerSubject   string    `json:"owner_subject"`
	DueAt          time.Time `json:"due_at"`
}

type CorrectiveActionUpdate struct {
	OrganisationID string `json:"organisation_id"`
	ActionID       string `json:"action_id"`
	Decision       string `json:"decision"`
	Resolution     string `json:"resolution,omitempty"`
	Rationale      string `json:"rationale"`
}

type Report struct {
	ID              string          `json:"id"`
	OrganisationID  string          `json:"organisation_id"`
	ProjectID       string          `json:"project_id"`
	Version         int             `json:"version"`
	Snapshot        json.RawMessage `json:"snapshot"`
	SnapshotHash    string          `json:"snapshot_sha256"`
	Status          string          `json:"status"`
	CreatedBy       string          `json:"created_by"`
	ReviewedBy      string          `json:"reviewed_by,omitempty"`
	ReviewRationale string          `json:"review_rationale,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
}

type ReportReview struct {
	OrganisationID string `json:"organisation_id"`
	ReportID       string `json:"report_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type AuditEvent struct {
	Sequence     int64           `json:"sequence"`
	PreviousHash string          `json:"previous_hash"`
	EventHash    string          `json:"event_hash"`
	EventType    string          `json:"event_type"`
	EntityType   string          `json:"entity_type"`
	EntityID     string          `json:"entity_id,omitempty"`
	ActorSubject string          `json:"actor_subject"`
	Details      json.RawMessage `json:"details"`
	OccurredAt   time.Time       `json:"occurred_at"`
}

type IntegrityResult struct {
	Valid      bool   `json:"valid"`
	EventCount int64  `json:"event_count"`
	HeadHash   string `json:"head_hash"`
}

type DocumentStorage interface {
	Put(context.Context, string, string, []byte) error
	Get(context.Context, string, string) ([]byte, error)
	Delete(context.Context, string, string) error
}

type Store interface {
	CreateProject(context.Context, string, string, ProjectInput) (Project, error)
	ListProjects(context.Context, string, string, string, bool) ([]Project, error)
	ReviewProject(context.Context, string, string, ProjectReview) (Project, error)
	RequestProjectClosure(context.Context, string, string, ProjectClosureInput) (ProjectClosure, error)
	ListProjectClosures(context.Context, string, string, string) ([]ProjectClosure, error)
	ReviewProjectClosure(context.Context, string, string, ProjectClosureReview) (ProjectClosure, error)
	AddScope(context.Context, string, string, ScopeInput) (Scope, error)
	ListScopes(context.Context, string, string, string, string, bool) ([]Scope, error)
	AssignAuditor(context.Context, string, string, AssignmentInput) (Assignment, error)
	ListAssignments(context.Context, string, string, string) ([]Assignment, error)
	RevokeAuditor(context.Context, string, string, AssignmentRevocation) (Assignment, error)
	CreateControlTest(context.Context, string, string, ControlTestInput) (ControlTest, error)
	ListControlTests(context.Context, string, string, string, string, bool) ([]ControlTest, error)
	CreateEvidence(context.Context, string, string, EvidenceInput) (Evidence, error)
	AddEvidenceVersion(context.Context, string, string, string, EvidenceVersionInput, DocumentStorage) (EvidenceVersion, error)
	ListEvidence(context.Context, string, string, string, string, bool) ([]Evidence, error)
	ReviewEvidenceVersion(context.Context, string, string, EvidenceVersionReview) (EvidenceVersion, error)
	GetEvidenceDocument(context.Context, string, string, string, bool, DocumentStorage) (EvidenceDocument, error)
	CreateFinding(context.Context, string, string, FindingInput) (Finding, error)
	ListFindings(context.Context, string, string, string, string, bool) ([]Finding, error)
	ReviewFinding(context.Context, string, string, FindingReview) (Finding, error)
	CreateCorrectiveAction(context.Context, string, string, CorrectiveActionInput) (CorrectiveAction, error)
	UpdateCorrectiveAction(context.Context, string, string, []string, CorrectiveActionUpdate) (CorrectiveAction, error)
	ListCorrectiveActions(context.Context, string, string, string, string, bool) ([]CorrectiveAction, error)
	CreateReport(context.Context, string, string, string, string) (Report, error)
	ListReports(context.Context, string, string, string, string, bool) ([]Report, error)
	ReviewReport(context.Context, string, string, ReportReview) (Report, error)
	ListHistory(context.Context, string, string, string, string, bool, int64, int) ([]AuditEvent, error)
	VerifyIntegrity(context.Context, string, string, string, string, bool) (IntegrityResult, error)
}

func ValidID(value string) bool { return uuid.Validate(value) == nil }

func ValidProjectInput(input ProjectInput) bool {
	return ValidID(input.OrganisationID) && bounded(input.Code, 2, 40) &&
		bounded(input.Title, 1, 200) && bounded(input.Description, 1, 4000) &&
		oneOf(input.AuditType, "internal", "external", "regulatory", "certification") &&
		(input.StartsAt == nil || input.DueAt == nil || !input.DueAt.Before(*input.StartsAt))
}

func ValidProjectReview(input ProjectReview) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) &&
		oneOf(input.Decision, "approve", "reject") && bounded(input.Rationale, 10, 2000)
}

func ValidProjectClosureInput(input ProjectClosureInput) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) &&
		bounded(input.Rationale, 10, 2000)
}

func ValidProjectClosureReview(input ProjectClosureReview) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) && ValidID(input.ClosureID) &&
		oneOf(input.Decision, "approve", "reject") && bounded(input.Rationale, 10, 2000)
}

func ValidScopeInput(input ScopeInput) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) &&
		oneOf(input.ScopeType, "control", "system", "process", "business_unit", "vendor") &&
		bounded(input.Reference, 0, 200) && bounded(input.Title, 1, 200) &&
		bounded(input.Description, 1, 4000)
}

func ValidAssignmentInput(input AssignmentInput) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) && ValidID(input.ScopeID) &&
		bounded(input.AuditorSubject, 1, 200)
}

func ValidAssignmentRevocation(input AssignmentRevocation) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) &&
		ValidID(input.AssignmentID) && bounded(input.Rationale, 10, 2000)
}

func ValidControlTestInput(input ControlTestInput) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) && ValidID(input.ScopeID) &&
		bounded(input.ControlRef, 1, 200) && bounded(input.Procedure, 1, 4000) &&
		oneOf(input.Outcome, "pass", "fail", "not_applicable", "needs_follow_up") &&
		bounded(input.Notes, 0, 4000) && (input.SupersedesID == "" || ValidID(input.SupersedesID))
}

func ValidEvidenceInput(input EvidenceInput) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) && ValidID(input.ScopeID) &&
		bounded(input.Title, 1, 200) && bounded(input.Description, 0, 2000)
}

func ValidEvidenceVersionInput(input EvidenceVersionInput) bool {
	if len(input.Content) == 0 || len(input.Content) > MaxAttachmentSize ||
		!oneOf(input.ContentType, "application/pdf", "text/plain", "image/png", "image/jpeg",
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet") {
		return false
	}
	name := filepath.Base(strings.TrimSpace(input.FileName))
	if name != input.FileName || !bounded(name, 1, 255) ||
		strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) {
		return false
	}
	extension := strings.ToLower(filepath.Ext(name))
	detected := http.DetectContentType(input.Content)
	switch input.ContentType {
	case "application/pdf":
		return extension == ".pdf" && detected == "application/pdf"
	case "text/plain":
		return extension == ".txt" && strings.HasPrefix(detected, "text/plain")
	case "image/png":
		return extension == ".png" && detected == "image/png"
	case "image/jpeg":
		return (extension == ".jpg" || extension == ".jpeg") && detected == "image/jpeg"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return extension == ".docx" && len(input.Content) >= 4 &&
			string(input.Content[:4]) == "PK\x03\x04"
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
		return extension == ".xlsx" && len(input.Content) >= 4 &&
			string(input.Content[:4]) == "PK\x03\x04"
	default:
		return false
	}
}

func ValidEvidenceReview(input EvidenceVersionReview) bool {
	return ValidID(input.OrganisationID) && ValidID(input.VersionID) &&
		oneOf(input.Decision, "approve", "reject") && bounded(input.Rationale, 10, 2000)
}

func ValidFindingInput(input FindingInput) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) && ValidID(input.ScopeID) &&
		(input.TestID == "" || ValidID(input.TestID)) && bounded(input.Title, 1, 200) &&
		bounded(input.Description, 1, 4000) && oneOf(input.Severity, "low", "medium", "high", "critical")
}

func ValidFindingReview(input FindingReview) bool {
	return ValidID(input.OrganisationID) && ValidID(input.FindingID) &&
		oneOf(input.Decision, "accept", "reject") && bounded(input.Rationale, 10, 2000)
}

func ValidCorrectiveActionInput(input CorrectiveActionInput, now time.Time) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ProjectID) && ValidID(input.FindingID) &&
		bounded(input.Title, 1, 200) && bounded(input.OwnerSubject, 1, 200) &&
		!input.DueAt.IsZero() && input.DueAt.After(now) && input.DueAt.Before(now.AddDate(5, 0, 0))
}

func ValidCorrectiveActionUpdate(input CorrectiveActionUpdate) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ActionID) &&
		oneOf(input.Decision, "start", "resolve", "verify", "reopen", "cancel") &&
		bounded(input.Resolution, 0, 4000) && bounded(input.Rationale, 10, 2000) &&
		(input.Decision != "resolve" || bounded(input.Resolution, 10, 4000))
}

func ValidReportReview(input ReportReview) bool {
	return ValidID(input.OrganisationID) && ValidID(input.ReportID) &&
		oneOf(input.Decision, "approve", "reject") && bounded(input.Rationale, 10, 2000)
}

func bounded(value string, min, max int) bool {
	length := len(strings.TrimSpace(value))
	return length >= min && length <= max
}

func oneOf(value string, allowed ...string) bool {
	for _, option := range allowed {
		if value == option {
			return true
		}
	}
	return false
}

func fileHash(content []byte) string {
	hash := sha256.Sum256(content)
	return hex.EncodeToString(hash[:])
}
