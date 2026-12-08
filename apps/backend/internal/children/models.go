package children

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
	ErrNotFound = errors.New("child privacy record not found")
	ErrConflict = errors.New("child privacy operation conflicts with current state")

	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(?:-[A-Z0-9]{2,3})?$`)
	codePattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:-]{0,99}$`)
	opaqueRefPattern    = regexp.MustCompile(`(?i)^(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$`)
	evidenceHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type Policy struct {
	ID                                 string     `json:"id"`
	OrganisationID                     string     `json:"organisation_id"`
	JurisdictionCode                   string     `json:"jurisdiction_code"`
	Version                            int        `json:"version"`
	MinimumDigitalConsentAge           int        `json:"minimum_digital_consent_age"`
	ChildAgeThreshold                  int        `json:"child_age_threshold"`
	AgeAssuranceRequired               bool       `json:"age_assurance_required"`
	GuardianConsentRequired            bool       `json:"guardian_consent_required"`
	GuardianConsentDirectOfferOnly     bool       `json:"guardian_consent_direct_offer_only"`
	GuardianConsentOnlyForConsentBasis bool       `json:"guardian_consent_only_for_consent_basis"`
	RequireVerifiedGuardian            bool       `json:"require_verified_guardian"`
	ProhibitBehavioralTracking         bool       `json:"prohibit_behavioral_tracking"`
	ProhibitBehavioralMonitoring       bool       `json:"prohibit_behavioral_monitoring"`
	ProhibitTargetedAdvertising        bool       `json:"prohibit_targeted_advertising"`
	EffectiveFrom                      time.Time  `json:"effective_from"`
	EffectiveTo                        *time.Time `json:"effective_to,omitempty"`
	OfficialSourceURL                  string     `json:"official_source_url"`
	LegalCitation                      string     `json:"legal_citation"`
	Status                             string     `json:"status"`
	CreatedBy                          string     `json:"-"`
	ReviewedBy                         string     `json:"reviewed_by,omitempty"`
	CreatedAt                          time.Time  `json:"created_at"`
}

type PolicyInput struct {
	OrganisationID                     string     `json:"organisation_id"`
	JurisdictionCode                   string     `json:"jurisdiction_code"`
	MinimumDigitalConsentAge           int        `json:"minimum_digital_consent_age"`
	ChildAgeThreshold                  int        `json:"child_age_threshold"`
	AgeAssuranceRequired               bool       `json:"age_assurance_required"`
	GuardianConsentRequired            bool       `json:"guardian_consent_required"`
	GuardianConsentDirectOfferOnly     bool       `json:"guardian_consent_direct_offer_only"`
	GuardianConsentOnlyForConsentBasis bool       `json:"guardian_consent_only_for_consent_basis"`
	RequireVerifiedGuardian            bool       `json:"require_verified_guardian"`
	ProhibitBehavioralTracking         bool       `json:"prohibit_behavioral_tracking"`
	ProhibitBehavioralMonitoring       bool       `json:"prohibit_behavioral_monitoring"`
	ProhibitTargetedAdvertising        bool       `json:"prohibit_targeted_advertising"`
	EffectiveFrom                      time.Time  `json:"effective_from"`
	EffectiveTo                        *time.Time `json:"effective_to,omitempty"`
	OfficialSourceURL                  string     `json:"official_source_url"`
	LegalCitation                      string     `json:"legal_citation"`
}

type PolicyReview struct {
	ID        string `json:"id"`
	Approved  bool   `json:"approved"`
	Rationale string `json:"rationale"`
}

type AgeAssessment struct {
	ID                       string    `json:"id"`
	OrganisationID           string    `json:"organisation_id"`
	SubjectRef               string    `json:"subject_ref"`
	JurisdictionCode         string    `json:"jurisdiction_code"`
	PolicyID                 string    `json:"policy_id"`
	MinimumDigitalConsentAge int       `json:"minimum_digital_consent_age"`
	ChildAgeThreshold        int       `json:"child_age_threshold"`
	AgeBand                  string    `json:"age_band"`
	Provider                 string    `json:"provider"`
	Method                   string    `json:"method"`
	EvidenceHash             string    `json:"evidence_hash"`
	AssessedAt               time.Time `json:"assessed_at"`
	ExpiresAt                time.Time `json:"expires_at"`
}

type AgeAssuranceRequest struct {
	OrganisationID   string `json:"organisation_id"`
	SubjectRef       string `json:"subject_ref"`
	JurisdictionCode string `json:"jurisdiction_code"`
	Assertion        string `json:"assertion"`
}

type AgeAssuranceInput struct {
	SubjectRef       string `json:"subject_ref"`
	JurisdictionCode string `json:"jurisdiction_code"`
	Assertion        string `json:"assertion"`
}

type AgeAssuranceResult struct {
	AgeBand      string    `json:"age_band"`
	Provider     string    `json:"provider"`
	Method       string    `json:"method"`
	EvidenceHash string    `json:"evidence_hash"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type AgeAssurer interface {
	Assess(context.Context, AgeAssuranceRequest, int, int) (AgeAssuranceResult, error)
}

type GuardianRelationship struct {
	ID                 string     `json:"id"`
	OrganisationID     string     `json:"organisation_id"`
	ChildSubjectRef    string     `json:"child_subject_ref"`
	GuardianSubject    string     `json:"guardian_subject_ref"`
	RelationshipType   string     `json:"relationship_type"`
	VerificationMethod string     `json:"verification_method"`
	EvidenceHash       string     `json:"evidence_hash"`
	Status             string     `json:"status"`
	RequestedBy        string     `json:"-"`
	ReviewedBy         string     `json:"reviewed_by,omitempty"`
	ReviewRationale    string     `json:"review_rationale,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	ReviewedAt         *time.Time `json:"reviewed_at,omitempty"`
}

type GuardianRelationshipInput struct {
	OrganisationID     string `json:"organisation_id"`
	ChildSubjectRef    string `json:"child_subject_ref"`
	RelationshipType   string `json:"relationship_type"`
	VerificationMethod string `json:"verification_method"`
	EvidenceHash       string `json:"evidence_hash"`
}

type GuardianRelationshipReview struct {
	ID        string `json:"id"`
	Decision  string `json:"decision"`
	Rationale string `json:"rationale"`
}

type GuardianConsentInput struct {
	OrganisationID   string `json:"organisation_id"`
	ChildSubjectRef  string `json:"child_subject_ref"`
	JurisdictionCode string `json:"jurisdiction_code"`
	PurposeCode      string `json:"purpose_code"`
	Action           string `json:"action"`
	NoticeID         string `json:"notice_id"`
	EvidenceHash     string `json:"evidence_hash"`
	IdempotencyKey   string `json:"idempotency_key"`
}

type GuardianConsentEvent struct {
	ID               string    `json:"id"`
	OrganisationID   string    `json:"organisation_id"`
	ChildSubjectRef  string    `json:"child_subject_ref"`
	GuardianSubject  string    `json:"guardian_subject_ref"`
	JurisdictionCode string    `json:"jurisdiction_code"`
	PurposeCode      string    `json:"purpose_code"`
	PolicyID         string    `json:"policy_id"`
	NoticeID         string    `json:"notice_id"`
	NoticeCode       string    `json:"notice_code"`
	NoticeVersion    int       `json:"notice_version"`
	NoticeHash       string    `json:"notice_hash"`
	Action           string    `json:"action"`
	EvidenceHash     string    `json:"evidence_hash"`
	OccurredAt       time.Time `json:"occurred_at"`
}

type EvaluationInput struct {
	OrganisationID       string `json:"organisation_id"`
	SubjectRef           string `json:"subject_ref"`
	JurisdictionCode     string `json:"jurisdiction_code"`
	PurposeCode          string `json:"purpose_code"`
	DirectOfferToChild   bool   `json:"direct_offer_to_child"`
	ConsentIsLegalBasis  bool   `json:"consent_is_legal_basis"`
	BehavioralTracking   bool   `json:"behavioral_tracking"`
	BehavioralMonitoring bool   `json:"behavioral_monitoring"`
	TargetedAdvertising  bool   `json:"targeted_advertising"`
}

type EvaluationResult struct {
	Decision         string    `json:"decision"`
	Reasons          []string  `json:"reasons"`
	PolicyID         string    `json:"policy_id,omitempty"`
	PolicyVersion    int       `json:"policy_version,omitempty"`
	JurisdictionCode string    `json:"jurisdiction_code"`
	AgeBand          string    `json:"age_band,omitempty"`
	GuardianConsent  bool      `json:"guardian_consent"`
	EvaluatedAt      time.Time `json:"evaluated_at"`
}

type AuditEvent struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	EventType      string                 `json:"event_type"`
	ActorSubject   string                 `json:"actor_subject"`
	SubjectRef     string                 `json:"subject_ref,omitempty"`
	TargetID       string                 `json:"target_id,omitempty"`
	Details        map[string]interface{} `json:"details"`
	OccurredAt     time.Time              `json:"occurred_at"`
}

type Store interface {
	ListPolicies(context.Context, string, string, string) ([]Policy, error)
	CreatePolicy(context.Context, string, string, PolicyInput) (Policy, error)
	ReviewPolicy(context.Context, string, string, PolicyReview) (Policy, error)
	SubmitPolicy(context.Context, string, string, string) (Policy, error)
	ActivatePolicy(context.Context, string, string, string, bool) (Policy, error)
	ActivePolicy(context.Context, string, string, string, time.Time) (Policy, error)
	RecordAgeAssessment(context.Context, string, string, AgeAssessment) (AgeAssessment, error)
	AgeAssessment(context.Context, string, string, string, string, time.Time) (AgeAssessment, error)
	CreateGuardianRelationship(context.Context, string, string, GuardianRelationshipInput) (GuardianRelationship, error)
	ListGuardianRelationships(context.Context, string, string, string) ([]GuardianRelationship, error)
	ReviewGuardianRelationship(context.Context, string, string, GuardianRelationshipReview) (GuardianRelationship, error)
	RecordGuardianConsent(context.Context, string, string, GuardianConsentInput, string) (GuardianConsentEvent, error)
	HasGuardianConsent(context.Context, string, string, string, string, string, string, time.Time) (bool, error)
	Evaluate(context.Context, string, string, EvaluationInput, time.Time) (EvaluationResult, error)
	ListAudit(context.Context, string, string, int) ([]AuditEvent, error)
}

func ValidatePolicy(input PolicyInput) error {
	if !ValidOrganisationID(input.OrganisationID) ||
		!jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		input.MinimumDigitalConsentAge < 1 || input.MinimumDigitalConsentAge > 21 ||
		input.ChildAgeThreshold < 1 || input.ChildAgeThreshold > 21 ||
		input.MinimumDigitalConsentAge > input.ChildAgeThreshold ||
		input.EffectiveFrom.IsZero() ||
		strings.TrimSpace(input.LegalCitation) == "" || len(input.LegalCitation) > 500 {
		return errors.New("organisation, jurisdiction, age threshold, effective date, and legal citation are required")
	}
	if input.EffectiveTo != nil && !input.EffectiveTo.After(input.EffectiveFrom) {
		return errors.New("policy effective end must not precede its start")
	}
	if err := validateSourceURL(input.OfficialSourceURL); err != nil {
		return err
	}
	if input.GuardianConsentDirectOfferOnly && !input.GuardianConsentRequired {
		return errors.New("direct-offer scope requires guardian consent to be enabled")
	}
	if input.GuardianConsentOnlyForConsentBasis && !input.GuardianConsentRequired {
		return errors.New("consent-basis scope requires guardian consent to be enabled")
	}
	return nil
}

func ValidateAgeAssuranceRequest(input AgeAssuranceInput) error {
	if !ValidOpaqueReference(input.SubjectRef) ||
		!jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		strings.TrimSpace(input.Assertion) == "" || len(input.Assertion) > 8192 {
		return errors.New("opaque subject reference, jurisdiction, and provider assertion are required")
	}
	return nil
}

func ValidateAgeAssuranceResult(result AgeAssuranceResult, minimumDigitalConsentAge, childAgeThreshold int, now time.Time) error {
	if minimumDigitalConsentAge < 1 || minimumDigitalConsentAge > 21 ||
		childAgeThreshold < 1 || childAgeThreshold > 21 ||
		minimumDigitalConsentAge > childAgeThreshold {
		return errors.New("age thresholds must be ordered and within supported bounds")
	}
	if result.AgeBand != "under_guardian_consent_age" &&
		result.AgeBand != "child_above_guardian_consent_age" &&
		result.AgeBand != "at_or_above_child_age" {
		return errors.New("age assurance must return a threshold-relative age band without exact age")
	}
	if result.AgeBand == "child_above_guardian_consent_age" &&
		minimumDigitalConsentAge == childAgeThreshold {
		return errors.New("age band is impossible when consent and child thresholds are equal")
	}
	if !codePattern.MatchString(result.Provider) || !codePattern.MatchString(result.Method) ||
		!evidenceHashPattern.MatchString(result.EvidenceHash) ||
		!result.ExpiresAt.After(now) || result.ExpiresAt.After(now.AddDate(1, 0, 0)) {
		return errors.New("provider, method, SHA-256 evidence hash, and expiry within one year are required")
	}
	return nil
}

func ValidateGuardianRelationship(input GuardianRelationshipInput) error {
	if !ValidOrganisationID(input.OrganisationID) || !ValidOpaqueReference(input.ChildSubjectRef) ||
		(input.RelationshipType != "parent" && input.RelationshipType != "legal_guardian") ||
		(input.VerificationMethod != "provider_attestation" && input.VerificationMethod != "document_review" &&
			input.VerificationMethod != "existing_relationship") ||
		!evidenceHashPattern.MatchString(input.EvidenceHash) {
		return errors.New("valid opaque child reference, relationship, verification method, and evidence hash are required")
	}
	return nil
}

func ValidateGuardianConsent(input GuardianConsentInput) error {
	if !ValidOrganisationID(input.OrganisationID) || !ValidOpaqueReference(input.ChildSubjectRef) ||
		!jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		!codePattern.MatchString(input.PurposeCode) || !ValidOrganisationID(input.NoticeID) ||
		(input.Action != "grant" && input.Action != "withdraw") ||
		!evidenceHashPattern.MatchString(input.EvidenceHash) ||
		strings.TrimSpace(input.IdempotencyKey) == "" || len(input.IdempotencyKey) > 200 {
		return errors.New("child reference, jurisdiction, purpose, published notice identifier, consent evidence, and idempotency key are required")
	}
	return nil
}

func ValidateEvaluationInput(input EvaluationInput) error {
	if !ValidOrganisationID(input.OrganisationID) || !ValidOpaqueReference(input.SubjectRef) ||
		!jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		!codePattern.MatchString(input.PurposeCode) {
		return errors.New("organisation, opaque subject reference, jurisdiction, and purpose are required")
	}
	return nil
}

func Evaluate(profile Policy, input EvaluationInput, age AgeAssessment, relationshipVerified, guardianConsent bool, now time.Time) EvaluationResult {
	result := EvaluationResult{
		Decision: "deny", Reasons: []string{}, PolicyID: profile.ID, PolicyVersion: profile.Version,
		JurisdictionCode: input.JurisdictionCode, EvaluatedAt: now.UTC(),
	}
	if profile.Status != "active" || profile.JurisdictionCode != input.JurisdictionCode ||
		now.Before(profile.EffectiveFrom) || (profile.EffectiveTo != nil && !now.Before(*profile.EffectiveTo)) {
		result.Decision = "legal_review_required"
		result.Reasons = append(result.Reasons, "no active and effective reviewed policy applies")
		return result
	}
	if age.ID == "" || age.PolicyID != profile.ID ||
		age.MinimumDigitalConsentAge != profile.MinimumDigitalConsentAge ||
		age.ChildAgeThreshold != profile.ChildAgeThreshold ||
		!now.Before(age.ExpiresAt) ||
		(age.AgeBand == "child_above_guardian_consent_age" &&
			profile.MinimumDigitalConsentAge == profile.ChildAgeThreshold) ||
		(age.AgeBand != "under_guardian_consent_age" &&
			age.AgeBand != "child_above_guardian_consent_age" &&
			age.AgeBand != "at_or_above_child_age") {
		result.Decision = "age_assurance_required"
		result.Reasons = append(result.Reasons, "a current threshold-relative age signal is required; unknown age is never treated as adult")
		return result
	}
	result.AgeBand = age.AgeBand
	child := age.AgeBand != "at_or_above_child_age"
	if child {
		if profile.ProhibitBehavioralTracking && input.BehavioralTracking {
			result.Decision = "prohibited"
			result.Reasons = append(result.Reasons, "behavioral tracking is prohibited by the active jurisdiction profile")
		}
		if profile.ProhibitBehavioralMonitoring && input.BehavioralMonitoring {
			result.Decision = "prohibited"
			result.Reasons = append(result.Reasons, "behavioral monitoring is prohibited by the active jurisdiction profile")
		}
		if profile.ProhibitTargetedAdvertising && input.TargetedAdvertising {
			result.Decision = "prohibited"
			result.Reasons = append(result.Reasons, "targeted advertising is prohibited by the active jurisdiction profile")
		}
		if result.Decision == "prohibited" {
			return result
		}
		guardianConsentApplies := age.AgeBand == "under_guardian_consent_age" &&
			profile.GuardianConsentRequired &&
			(!profile.GuardianConsentDirectOfferOnly || input.DirectOfferToChild) &&
			(!profile.GuardianConsentOnlyForConsentBasis || input.ConsentIsLegalBasis)
		if guardianConsentApplies {
			if profile.RequireVerifiedGuardian && !relationshipVerified {
				result.Decision = "guardian_verification_required"
				result.Reasons = append(result.Reasons, "a verified parent or guardian relationship is required")
				return result
			}
			if !guardianConsent {
				result.Decision = "guardian_consent_required"
				result.Reasons = append(result.Reasons, "verifiable guardian consent for this purpose is required")
				return result
			}
			result.GuardianConsent = true
		}
	}
	result.Decision = "allow"
	result.Reasons = append(result.Reasons, "active jurisdiction policy permits the evaluated child-specific processing")
	return result
}

func ValidOpaqueReference(value string) bool {
	return opaqueRefPattern.MatchString(value)
}

func ValidOrganisationID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func validateSourceURL(value string) error {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return errors.New("official legal source URL must use HTTPS")
	}
	return nil
}
