package transfers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidInput = errors.New("invalid transfer input")
	ErrNotFound     = errors.New("transfer record not found")
	ErrConflict     = errors.New("transfer workflow conflicts with current state")

	hashPattern         = regexp.MustCompile(`^[a-f0-9]{64}$`)
	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)
)

type Transfer struct {
	ID                                     string     `json:"id"`
	OrganisationID                         string     `json:"organisation_id"`
	ParentTransferID                       string     `json:"parent_transfer_id,omitempty"`
	SourceJurisdiction                     string     `json:"source_jurisdiction"`
	DestinationJurisdiction                string     `json:"destination_jurisdiction"`
	DataCategories                         []string   `json:"data_categories"`
	Purpose                                string     `json:"purpose"`
	Recipient                              string     `json:"recipient"`
	RecipientRole                          string     `json:"recipient_role"`
	DataLocation                           string     `json:"data_location"`
	EstimatedDataSubjects                  int64      `json:"estimated_data_subjects"`
	SensitiveDataSubjects                  int64      `json:"sensitive_data_subjects"`
	ChinaCumulativeNonSensitiveSubjectsYTD int64      `json:"china_cumulative_non_sensitive_subjects_ytd"`
	ChinaCumulativeSensitiveSubjectsYTD    int64      `json:"china_cumulative_sensitive_subjects_ytd"`
	ChinaCountingPeriodStart               *time.Time `json:"china_counting_period_start,omitempty"`
	ChinaExemptionBasis                    string     `json:"china_exemption_basis,omitempty"`
	ImportantData                          bool       `json:"important_data"`
	CriticalInfrastructureOperator         bool       `json:"critical_infrastructure_operator"`
	Status                                 string     `json:"status"`
	CreatedAt                              time.Time  `json:"created_at"`
	UpdatedAt                              time.Time  `json:"updated_at"`
	CreatedBy                              string     `json:"-"`
}

type TransferInput struct {
	OrganisationID                         string     `json:"organisation_id"`
	ParentTransferID                       string     `json:"parent_transfer_id"`
	SourceJurisdiction                     string     `json:"source_jurisdiction"`
	DestinationJurisdiction                string     `json:"destination_jurisdiction"`
	DataCategories                         []string   `json:"data_categories"`
	Purpose                                string     `json:"purpose"`
	Recipient                              string     `json:"recipient"`
	RecipientRole                          string     `json:"recipient_role"`
	DataLocation                           string     `json:"data_location"`
	EstimatedDataSubjects                  int64      `json:"estimated_data_subjects"`
	SensitiveDataSubjects                  int64      `json:"sensitive_data_subjects"`
	ChinaCumulativeNonSensitiveSubjectsYTD int64      `json:"china_cumulative_non_sensitive_subjects_ytd"`
	ChinaCumulativeSensitiveSubjectsYTD    int64      `json:"china_cumulative_sensitive_subjects_ytd"`
	ChinaCountingPeriodStart               *time.Time `json:"china_counting_period_start"`
	ChinaExemptionBasis                    string     `json:"china_exemption_basis"`
	ImportantData                          bool       `json:"important_data"`
	CriticalInfrastructureOperator         bool       `json:"critical_infrastructure_operator"`
}

type Evidence struct {
	ID               string    `json:"id"`
	TransferID       string    `json:"transfer_id"`
	EvidenceType     string    `json:"evidence_type"`
	JurisdictionCode string    `json:"jurisdiction_code,omitempty"`
	Reference        string    `json:"reference"`
	Description      string    `json:"description"`
	ContentHash      string    `json:"content_hash"`
	CreatedBy        string    `json:"created_by,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type EvidenceInput struct {
	OrganisationID   string `json:"organisation_id"`
	TransferID       string `json:"transfer_id"`
	EvidenceType     string `json:"evidence_type"`
	JurisdictionCode string `json:"jurisdiction_code"`
	Reference        string `json:"reference"`
	Description      string `json:"description"`
	ContentHash      string `json:"content_hash"`
}

type Requirement struct {
	Code         string     `json:"code"`
	Description  string     `json:"description"`
	AppliesWhen  string     `json:"applies_when,omitempty"`
	Alternatives [][]string `json:"evidence_alternatives,omitempty"`
}

type Rule struct {
	ID                string        `json:"id"`
	OrganisationID    string        `json:"organisation_id"`
	RuleCode          string        `json:"rule_code"`
	JurisdictionCode  string        `json:"jurisdiction_code"`
	AppliesTo         string        `json:"applies_to"`
	Name              string        `json:"name"`
	Version           int           `json:"version"`
	LegalCitation     string        `json:"legal_citation"`
	OfficialSourceURL string        `json:"official_source_url"`
	SourceHash        string        `json:"source_hash"`
	EffectiveFrom     time.Time     `json:"effective_from"`
	EffectiveTo       *time.Time    `json:"effective_to,omitempty"`
	Requirements      []Requirement `json:"requirements"`
	ReviewStatus      string        `json:"review_status"`
	SourceVerified    bool          `json:"source_verified"`
	Active            bool          `json:"active"`
	ReviewedBy        string        `json:"reviewed_by,omitempty"`
	CreatedBy         string        `json:"-"`
	CreatedAt         time.Time     `json:"created_at"`
}

type RuleInput struct {
	OrganisationID    string        `json:"organisation_id"`
	RuleCode          string        `json:"rule_code"`
	JurisdictionCode  string        `json:"jurisdiction_code"`
	AppliesTo         string        `json:"applies_to"`
	Name              string        `json:"name"`
	Version           int           `json:"version"`
	LegalCitation     string        `json:"legal_citation"`
	OfficialSourceURL string        `json:"official_source_url"`
	SourceHash        string        `json:"source_hash"`
	EffectiveFrom     time.Time     `json:"effective_from"`
	EffectiveTo       *time.Time    `json:"effective_to"`
	Requirements      []Requirement `json:"requirements"`
}

type RuleTemplate struct {
	Code              string        `json:"code"`
	JurisdictionCode  string        `json:"jurisdiction_code"`
	AppliesTo         string        `json:"applies_to"`
	Name              string        `json:"name"`
	LegalCitation     string        `json:"legal_citation"`
	OfficialSourceURL string        `json:"official_source_url"`
	Requirements      []Requirement `json:"requirements"`
	EffectiveFrom     time.Time     `json:"effective_from"`
}

type RuleSnapshot struct {
	RuleID            string        `json:"rule_id"`
	RuleCode          string        `json:"rule_code"`
	JurisdictionCode  string        `json:"jurisdiction_code"`
	AppliesTo         string        `json:"applies_to"`
	Version           int           `json:"version"`
	LegalCitation     string        `json:"legal_citation"`
	OfficialSourceURL string        `json:"official_source_url"`
	SourceHash        string        `json:"source_hash"`
	EffectiveFrom     time.Time     `json:"effective_from"`
	EffectiveTo       *time.Time    `json:"effective_to,omitempty"`
	Requirements      []Requirement `json:"requirements"`
}

type RequirementResult struct {
	RuleCode        string   `json:"rule_code"`
	RequirementCode string   `json:"requirement_code"`
	Description     string   `json:"description"`
	Satisfied       bool     `json:"satisfied"`
	MissingEvidence []string `json:"missing_evidence,omitempty"`
}

type EvidenceSnapshot struct {
	EvidenceID       string `json:"evidence_id"`
	EvidenceType     string `json:"evidence_type"`
	JurisdictionCode string `json:"jurisdiction_code,omitempty"`
	Reference        string `json:"reference"`
	ContentHash      string `json:"content_hash"`
}

type Assessment struct {
	ID                string              `json:"id"`
	TransferID        string              `json:"transfer_id"`
	Outcome           string              `json:"outcome"`
	ReadyForReview    bool                `json:"ready_for_review"`
	RuleSnapshots     []RuleSnapshot      `json:"applied_rules"`
	EvidenceSnapshots []EvidenceSnapshot  `json:"evidence_snapshot"`
	Requirements      []RequirementResult `json:"requirements"`
	Reasons           []string            `json:"reasons"`
	AutoApproved      bool                `json:"auto_approved"`
	AssessedBy        string              `json:"assessed_by,omitempty"`
	AssessedAt        time.Time           `json:"assessed_at"`
}

type Event struct {
	ID         string                 `json:"id"`
	TransferID string                 `json:"transfer_id"`
	RuleID     string                 `json:"rule_id,omitempty"`
	EventType  string                 `json:"event_type"`
	Actor      string                 `json:"actor"`
	OccurredAt time.Time              `json:"occurred_at"`
	Details    map[string]interface{} `json:"details"`
}

type ReviewInput struct {
	OrganisationID string `json:"organisation_id"`
	TransferID     string `json:"transfer_id"`
	Decision       string `json:"decision"`
	Rationale      string `json:"rationale"`
}

type Store interface {
	CreateTransfer(context.Context, string, string, TransferInput) (Transfer, error)
	ListTransfers(context.Context, string, string) ([]Transfer, error)
	GetTransfer(context.Context, string, string, string) (Transfer, error)
	ListEvidence(context.Context, string, string, string) ([]Evidence, error)
	AddEvidence(context.Context, string, string, EvidenceInput) (Evidence, error)
	ListRules(context.Context, string, string) ([]Rule, error)
	CreateRule(context.Context, string, string, RuleInput) (Rule, error)
	ReviewRule(context.Context, string, string, string, string, string, string, bool) (Rule, error)
	ActivateRule(context.Context, string, string, string, string, bool) (Rule, error)
	Evaluate(context.Context, string, string, string, string) (Assessment, error)
	ReviewTransfer(context.Context, string, string, ReviewInput) (Transfer, error)
	ListAssessments(context.Context, string, string, string) ([]Assessment, error)
	ListEvents(context.Context, string, string, string) ([]Event, error)
	ListRuleEvents(context.Context, string, string, string) ([]Event, error)
}

func ValidateTransfer(in TransferInput) error {
	if !validJurisdiction(in.SourceJurisdiction) || !validJurisdiction(in.DestinationJurisdiction) ||
		in.SourceJurisdiction == in.DestinationJurisdiction ||
		(in.ParentTransferID != "" && strings.TrimSpace(in.ParentTransferID) == "") ||
		!bounded(in.Purpose, 1, 2000) || !bounded(in.Recipient, 1, 500) ||
		!oneOf(in.RecipientRole, "controller", "processor", "joint_controller", "other") ||
		!bounded(in.DataLocation, 1, 255) ||
		in.EstimatedDataSubjects < 0 || in.SensitiveDataSubjects < 0 ||
		in.SensitiveDataSubjects > in.EstimatedDataSubjects ||
		in.ChinaCumulativeNonSensitiveSubjectsYTD < 0 || in.ChinaCumulativeSensitiveSubjectsYTD < 0 ||
		len(in.DataCategories) == 0 || len(in.DataCategories) > 100 {
		return ErrInvalidInput
	}
	if in.SourceJurisdiction == "CN" {
		if !oneOf(in.ChinaExemptionBasis, "none", "contract", "hr_management", "emergency",
			"foreign_data_return", "free_trade_zone", "other") ||
			(in.ChinaExemptionBasis == "none" && !validChinaCountingPeriod(in.ChinaCountingPeriodStart)) ||
			(in.ChinaCountingPeriodStart != nil && !validChinaCountingPeriod(in.ChinaCountingPeriodStart)) {
			return ErrInvalidInput
		}
	} else if in.ChinaCountingPeriodStart != nil || in.ChinaExemptionBasis != "" {
		return ErrInvalidInput
	}
	for _, category := range in.DataCategories {
		if !bounded(category, 1, 100) {
			return ErrInvalidInput
		}
	}
	return nil
}

func ValidateEvidence(in EvidenceInput) error {
	if !validEvidenceType(in.EvidenceType) ||
		(in.JurisdictionCode != "" && !validJurisdiction(in.JurisdictionCode)) ||
		!bounded(in.Reference, 1, 1000) || !bounded(in.Description, 1, 2000) ||
		!hashPattern.MatchString(in.ContentHash) {
		return ErrInvalidInput
	}
	return nil
}

func ValidateRule(in RuleInput) error {
	sourceURL, err := url.ParseRequestURI(in.OfficialSourceURL)
	if err != nil || sourceURL.Scheme != "https" || sourceURL.Host == "" ||
		!validJurisdiction(in.JurisdictionCode) ||
		!oneOf(in.AppliesTo, "source", "destination") ||
		!bounded(in.RuleCode, 1, 100) || !bounded(in.Name, 1, 300) ||
		!bounded(in.LegalCitation, 1, 1000) || !hashPattern.MatchString(in.SourceHash) ||
		in.Version < 1 || in.EffectiveFrom.IsZero() ||
		(in.EffectiveTo != nil && in.EffectiveTo.Before(in.EffectiveFrom)) ||
		len(in.Requirements) == 0 || len(in.Requirements) > 100 {
		return ErrInvalidInput
	}
	for _, requirement := range in.Requirements {
		if !bounded(requirement.Code, 1, 100) || !bounded(requirement.Description, 1, 2000) ||
			!validRequirementCondition(requirement.AppliesWhen) ||
			len(requirement.Alternatives) == 0 || len(requirement.Alternatives) > 10 {
			return ErrInvalidInput
		}
		if requirement.AppliesWhen != "" &&
			(in.JurisdictionCode != "CN" || in.AppliesTo != "source") {
			return ErrInvalidInput
		}
		for _, alternative := range requirement.Alternatives {
			if len(alternative) == 0 || len(alternative) > 20 {
				return ErrInvalidInput
			}
			for _, evidenceType := range alternative {
				if !validEvidenceType(evidenceType) {
					return ErrInvalidInput
				}
			}
		}
	}
	return nil
}

func Assess(transfer Transfer, rules []Rule, evidence []Evidence, assessedAt time.Time) Assessment {
	rules = append([]Rule(nil), rules...)
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].JurisdictionCode != rules[j].JurisdictionCode {
			return rules[i].JurisdictionCode < rules[j].JurisdictionCode
		}
		if rules[i].RuleCode != rules[j].RuleCode {
			return rules[i].RuleCode < rules[j].RuleCode
		}
		return rules[i].Version < rules[j].Version
	})
	result := Assessment{
		TransferID: transfer.ID,
		Outcome:    "unassessed",
		AssessedAt: assessedAt.UTC(),
	}
	for _, item := range evidence {
		result.EvidenceSnapshots = append(result.EvidenceSnapshots, EvidenceSnapshot{
			EvidenceID: item.ID, EvidenceType: item.EvidenceType,
			JurisdictionCode: item.JurisdictionCode, Reference: item.Reference,
			ContentHash: item.ContentHash,
		})
	}
	if transfer.ParentTransferID != "" {
		if !hasEvidenceFor(evidence, "onward_transfer_authorization", "") {
			result.Reasons = append(result.Reasons, "onward transfer authorization evidence is required")
			result.Requirements = append(result.Requirements, RequirementResult{
				RuleCode:        "onward-transfer",
				RequirementCode: "authorization",
				Description:     "Record authorization and safeguards for onward transfer.",
				MissingEvidence: []string{"onward_transfer_authorization"},
			})
		}
	}

	appliedJurisdictions := map[string]bool{}
	for _, rule := range rules {
		if !rule.Active || rule.ReviewStatus != "approved" || !rule.SourceVerified ||
			!ruleApplies(rule, transfer) || !ruleEffective(rule, assessedAt) {
			continue
		}
		evidenceJurisdiction := transfer.SourceJurisdiction
		if rule.AppliesTo == "destination" {
			evidenceJurisdiction = transfer.DestinationJurisdiction
		}
		appliedJurisdictions[rule.AppliesTo+":"+evidenceJurisdiction] = true
		result.RuleSnapshots = append(result.RuleSnapshots, RuleSnapshot{
			RuleID: rule.ID, RuleCode: rule.RuleCode, JurisdictionCode: rule.JurisdictionCode,
			AppliesTo: rule.AppliesTo, Version: rule.Version, LegalCitation: rule.LegalCitation,
			OfficialSourceURL: rule.OfficialSourceURL, SourceHash: rule.SourceHash,
			EffectiveFrom: rule.EffectiveFrom, EffectiveTo: rule.EffectiveTo,
			Requirements: rule.Requirements,
		})
		for _, requirement := range rule.Requirements {
			if !requirementApplies(requirement.AppliesWhen, transfer, assessedAt) {
				continue
			}
			missing := missingEvidence(requirement, evidence, evidenceJurisdiction)
			entry := RequirementResult{
				RuleCode: rule.RuleCode, RequirementCode: requirement.Code,
				Description: requirement.Description, Satisfied: len(missing) == 0,
				MissingEvidence: missing,
			}
			result.Requirements = append(result.Requirements, entry)
			if !entry.Satisfied {
				result.Reasons = append(result.Reasons,
					fmt.Sprintf("%s: %s", rule.RuleCode, requirement.Code))
			}
		}
	}

	if transfer.SourceJurisdiction == "CN" &&
		(transfer.ChinaExemptionBasis == "" || transfer.ChinaExemptionBasis == "none") {
		if transfer.ChinaCountingPeriodStart == nil ||
			transfer.ChinaCountingPeriodStart.UTC().Format("2006-01-02") !=
				time.Date(assessedAt.UTC().Year(), time.January, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02") {
			result.Reasons = append(result.Reasons, "China export counts must cover the current calendar year beginning January 1")
			result.Requirements = append(result.Requirements, RequirementResult{
				RuleCode: "china-cross-border-data-flows", RequirementCode: "current-year-counting-period",
				Description:     "Provide cumulative China export counts from January 1 of the current year.",
				MissingEvidence: []string{"china_counting_period_start"},
			})
		}
	}

	for _, scope := range []struct {
		name         string
		jurisdiction string
	}{
		{name: "source", jurisdiction: transfer.SourceJurisdiction},
		{name: "destination", jurisdiction: transfer.DestinationJurisdiction},
	} {
		if !appliedJurisdictions[scope.name+":"+scope.jurisdiction] {
			result.Reasons = append(result.Reasons,
				fmt.Sprintf("no active, source-verified %s-jurisdiction rules are configured for %s", scope.name, scope.jurisdiction))
		}
	}

	if len(result.RuleSnapshots) == 0 {
		result.Reasons = append(result.Reasons, "no active, source-verified rules apply to the transfer; legal review required")
	}
	if len(result.Reasons) == 0 {
		result.Outcome = "eligible_for_legal_review"
		result.ReadyForReview = true
	} else {
		result.Outcome = "evidence_or_rules_required"
	}
	// Assessment never grants approval. Approval requires a separate legal-review action.
	result.AutoApproved = false
	return result
}

func appliedRuleIDs(transfer Transfer, rules []Rule, at time.Time) []string {
	ids := make([]string, 0, len(rules))
	for _, rule := range rules {
		if rule.Active && rule.ReviewStatus == "approved" && rule.SourceVerified &&
			ruleApplies(rule, transfer) && ruleEffective(rule, at) {
			ids = append(ids, rule.ID)
		}
	}
	sort.Strings(ids)
	return ids
}

func snapshotRuleIDs(snapshots []RuleSnapshot) []string {
	ids := make([]string, 0, len(snapshots))
	for _, snapshot := range snapshots {
		ids = append(ids, snapshot.RuleID)
	}
	sort.Strings(ids)
	return ids
}

func ApprovalAllowed(transfer Transfer, assessment Assessment, rules []Rule, reviewer string, at time.Time) bool {
	if transfer.Status != "pending_review" || assessment.AutoApproved ||
		!assessment.ReadyForReview || assessment.Outcome != "eligible_for_legal_review" ||
		reviewer == "" || reviewer == transfer.CreatedBy || reviewer == assessment.AssessedBy {
		return false
	}
	return sameStrings(snapshotRuleIDs(assessment.RuleSnapshots), appliedRuleIDs(transfer, rules, at))
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func missingEvidence(requirement Requirement, evidence []Evidence, jurisdiction string) []string {
	if len(requirement.Alternatives) == 0 {
		return []string{"legal_review:" + requirement.Code}
	}
	var bestMissing []string
	for _, alternative := range requirement.Alternatives {
		missing := make([]string, 0, len(alternative))
		for _, evidenceType := range alternative {
			if !hasEvidenceFor(evidence, evidenceType, jurisdiction) {
				missing = append(missing, evidenceType)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		if bestMissing == nil || len(missing) < len(bestMissing) {
			bestMissing = missing
		}
	}
	return bestMissing
}

func hasEvidenceFor(evidence []Evidence, evidenceType, jurisdiction string) bool {
	for _, item := range evidence {
		if item.EvidenceType == evidenceType &&
			(jurisdiction == "" || item.JurisdictionCode == jurisdiction) {
			return true
		}
	}
	return false
}

func ruleApplies(rule Rule, transfer Transfer) bool {
	if rule.RuleCode == "gdpr-chapter-v" && rule.AppliesTo == "source" &&
		isEUJurisdiction(transfer.SourceJurisdiction) && isEUJurisdiction(transfer.DestinationJurisdiction) {
		return false
	}
	if rule.AppliesTo == "source" {
		return ruleJurisdictionMatches(rule.JurisdictionCode, transfer.SourceJurisdiction)
	}
	return rule.AppliesTo == "destination" &&
		ruleJurisdictionMatches(rule.JurisdictionCode, transfer.DestinationJurisdiction)
}

func ruleJurisdictionMatches(ruleJurisdiction, transferJurisdiction string) bool {
	if ruleJurisdiction == transferJurisdiction {
		return true
	}
	return ruleJurisdiction == "EU" && isEUJurisdiction(transferJurisdiction)
}

func isEUJurisdiction(jurisdiction string) bool {
	switch jurisdiction {
	case "EU", "AT", "BE", "BG", "HR", "CY", "CZ", "DK", "EE", "FI", "FR", "DE", "GR",
		"HU", "IE", "IT", "LV", "LT", "LU", "MT", "NL", "PL", "PT", "RO", "SK", "SI",
		"ES", "SE":
		return true
	default:
		return false
	}
}

func ruleEffective(rule Rule, at time.Time) bool {
	date := at.UTC().Format("2006-01-02")
	from := rule.EffectiveFrom.UTC().Format("2006-01-02")
	return date >= from && (rule.EffectiveTo == nil || date <= rule.EffectiveTo.UTC().Format("2006-01-02"))
}

func validJurisdiction(value string) bool {
	return jurisdictionPattern.MatchString(value)
}

func validEvidenceType(value string) bool {
	return oneOf(value, "adequacy_assessment", "adequacy_decision", "standard_contractual_clauses", "transfer_impact_assessment",
		"contractual_safeguards", "china_security_assessment", "china_scc_filing", "china_certification",
		"china_pipia", "china_transfer_volume", "china_exemption_assessment",
		"brazil_transfer_mechanism", "onward_transfer_authorization", "other")
}

func validRequirementCondition(condition string) bool {
	return condition == "" || oneOf(condition, "china_security_assessment_required",
		"china_scc_or_certification_required", "china_exemption_assessment_required",
		"china_counting_period_required")
}

func requirementApplies(condition string, transfer Transfer, assessedAt time.Time) bool {
	if condition == "" {
		return true
	}
	if transfer.SourceJurisdiction != "CN" {
		return false
	}
	if transfer.ChinaExemptionBasis != "" && transfer.ChinaExemptionBasis != "none" {
		switch condition {
		case "china_exemption_assessment_required":
			return true
		case "china_security_assessment_required":
			return transfer.ImportantData && transfer.ChinaExemptionBasis != "free_trade_zone"
		default:
			return false
		}
	}
	periodValid := transfer.ChinaCountingPeriodStart != nil &&
		transfer.ChinaCountingPeriodStart.UTC().Format("2006-01-02") ==
			time.Date(assessedAt.UTC().Year(), time.January, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	if !periodValid {
		return condition == "china_counting_period_required"
	}
	nonSensitive := transfer.ChinaCumulativeNonSensitiveSubjectsYTD
	sensitive := transfer.ChinaCumulativeSensitiveSubjectsYTD
	securityAssessmentRequired := transfer.CriticalInfrastructureOperator || transfer.ImportantData ||
		nonSensitive >= 1_000_000 || sensitive >= 10_000
	switch condition {
	case "china_security_assessment_required":
		return securityAssessmentRequired
	case "china_scc_or_certification_required":
		return !securityAssessmentRequired && (nonSensitive >= 100_000 || sensitive > 0)
	case "china_exemption_assessment_required":
		return !securityAssessmentRequired && nonSensitive < 100_000 && sensitive == 0
	case "china_counting_period_required":
		return true
	default:
		return false
	}
}

func validChinaCountingPeriod(value *time.Time) bool {
	return value != nil && value.UTC().Month() == time.January && value.UTC().Day() == 1
}

func bounded(value string, min, max int) bool {
	n := len(strings.TrimSpace(value))
	return n >= min && n <= max
}

func oneOf(value string, values ...string) bool {
	for _, candidate := range values {
		if value == candidate {
			return true
		}
	}
	return false
}
