package retention

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	_ "time/tzdata"
)

var (
	ErrNotFound     = errors.New("retention record not found")
	ErrConflict     = errors.New("retention workflow state conflict")
	ErrInvalidInput = errors.New("invalid retention input")

	codePattern         = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)
	referencePattern    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:@/-]{0,254}$`)
)

type Policy struct {
	ID             string    `json:"id"`
	OrganisationID string    `json:"organisation_id"`
	PolicyCode     string    `json:"policy_code"`
	Version        int       `json:"version"`
	Name           string    `json:"name"`
	Description    string    `json:"description,omitempty"`
	Status         string    `json:"status"`
	Active         bool      `json:"active"`
	CreatedBy      string    `json:"created_by,omitempty"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Rules          []Rule    `json:"rules,omitempty"`
}

type PolicyInput struct {
	OrganisationID string      `json:"organisation_id"`
	PolicyCode     string      `json:"policy_code"`
	Version        int         `json:"version"`
	Name           string      `json:"name"`
	Description    string      `json:"description"`
	Rules          []RuleInput `json:"rules"`
}

type Rule struct {
	ID                string     `json:"id"`
	PolicyID          string     `json:"policy_id"`
	PolicyCode        string     `json:"policy_code,omitempty"`
	PolicyVersion     int        `json:"policy_version,omitempty"`
	PurposeID         string     `json:"purpose_id"`
	AssetID           string     `json:"asset_id,omitempty"`
	AssetType         string     `json:"asset_type,omitempty"`
	JurisdictionCode  string     `json:"jurisdiction_code"`
	RetentionAmount   int        `json:"retention_amount"`
	RetentionUnit     string     `json:"retention_unit"`
	ClockStart        string     `json:"clock_start"`
	Timezone          string     `json:"timezone"`
	Mandatory         bool       `json:"mandatory"`
	LegalCitation     string     `json:"legal_citation,omitempty"`
	OfficialSourceURL string     `json:"official_source_url,omitempty"`
	EffectiveFrom     time.Time  `json:"effective_from"`
	EffectiveTo       *time.Time `json:"effective_to,omitempty"`
	ReviewStatus      string     `json:"review_status,omitempty"`
	Active            bool       `json:"active"`
	CreatedAt         time.Time  `json:"created_at,omitempty"`
	Snapshot          bool       `json:"-"`
}

type RuleInput struct {
	PurposeID         string     `json:"purpose_id"`
	AssetID           string     `json:"asset_id,omitempty"`
	AssetType         string     `json:"asset_type,omitempty"`
	JurisdictionCode  string     `json:"jurisdiction_code"`
	RetentionAmount   int        `json:"retention_amount"`
	RetentionUnit     string     `json:"retention_unit"`
	ClockStart        string     `json:"clock_start"`
	Timezone          string     `json:"timezone"`
	Mandatory         bool       `json:"mandatory"`
	LegalCitation     string     `json:"legal_citation,omitempty"`
	OfficialSourceURL string     `json:"official_source_url,omitempty"`
	EffectiveFrom     time.Time  `json:"effective_from"`
	EffectiveTo       *time.Time `json:"effective_to,omitempty"`
}

type Review struct {
	ID         string    `json:"id"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	Decision   string    `json:"decision"`
	Reviewer   string    `json:"reviewer"`
	Comments   string    `json:"comments,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type Hold struct {
	ID                 string    `json:"id"`
	OrganisationID     string    `json:"organisation_id"`
	HoldCode           string    `json:"hold_code"`
	Name               string    `json:"name"`
	Scope              string    `json:"scope"`
	AssetID            string    `json:"asset_id,omitempty"`
	RecordReference    string    `json:"record_reference,omitempty"`
	JurisdictionCode   string    `json:"jurisdiction_code,omitempty"`
	Reason             string    `json:"reason"`
	LegalCitation      string    `json:"legal_citation"`
	OfficialSourceURL  string    `json:"official_source_url"`
	EffectiveFrom      time.Time `json:"effective_from"`
	Status             string    `json:"status"`
	CreatedBy          string    `json:"created_by,omitempty"`
	ApprovedBy         string    `json:"approved_by,omitempty"`
	ReleaseRequestedBy string    `json:"release_requested_by,omitempty"`
	ReleasedBy         string    `json:"released_by,omitempty"`
	ReleaseReason      string    `json:"release_reason,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
}

type HoldInput struct {
	OrganisationID    string    `json:"organisation_id"`
	HoldCode          string    `json:"hold_code"`
	Name              string    `json:"name"`
	Scope             string    `json:"scope"`
	AssetID           string    `json:"asset_id,omitempty"`
	RecordReference   string    `json:"record_reference,omitempty"`
	JurisdictionCode  string    `json:"jurisdiction_code,omitempty"`
	Reason            string    `json:"reason"`
	LegalCitation     string    `json:"legal_citation"`
	OfficialSourceURL string    `json:"official_source_url"`
	EffectiveFrom     time.Time `json:"effective_from"`
}

type RetentionException struct {
	ID             string    `json:"id"`
	LifecycleID    string    `json:"lifecycle_id"`
	RequestedUntil time.Time `json:"requested_until"`
	Reason         string    `json:"reason"`
	LegalBasis     string    `json:"legal_basis,omitempty"`
	Status         string    `json:"status"`
	CreatedBy      string    `json:"created_by,omitempty"`
	ReviewedBy     string    `json:"reviewed_by,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type ExceptionInput struct {
	OrganisationID string    `json:"organisation_id"`
	LifecycleID    string    `json:"lifecycle_id"`
	RequestedUntil time.Time `json:"requested_until"`
	Reason         string    `json:"reason"`
	LegalBasis     string    `json:"legal_basis"`
}

type LifecycleInput struct {
	OrganisationID   string     `json:"organisation_id"`
	AssetID          string     `json:"asset_id"`
	AssetType        string     `json:"asset_type,omitempty"`
	PurposeID        string     `json:"purpose_id"`
	JurisdictionCode string     `json:"jurisdiction_code"`
	RecordReference  string     `json:"record_reference"`
	RecordCreatedAt  *time.Time `json:"record_created_at,omitempty"`
	PurposeEndedAt   *time.Time `json:"purpose_ended_at,omitempty"`
	LastActivityAt   *time.Time `json:"last_activity_at,omitempty"`
}

type Lifecycle struct {
	ID                string     `json:"id"`
	OrganisationID    string     `json:"organisation_id"`
	AssetID           string     `json:"asset_id"`
	AssetName         string     `json:"asset_name,omitempty"`
	AssetType         string     `json:"asset_type,omitempty"`
	PurposeID         string     `json:"purpose_id"`
	PurposeCode       string     `json:"purpose_code,omitempty"`
	JurisdictionCode  string     `json:"jurisdiction_code"`
	RecordReference   string     `json:"record_reference"`
	RecordCreatedAt   *time.Time `json:"record_created_at,omitempty"`
	PurposeEndedAt    *time.Time `json:"purpose_ended_at,omitempty"`
	LastActivityAt    *time.Time `json:"last_activity_at,omitempty"`
	ScheduledExpiryAt *time.Time `json:"scheduled_expiry_at,omitempty"`
	Status            string     `json:"status"`
	LatestDecisionID  string     `json:"latest_decision_id,omitempty"`
	LastEvaluatedAt   *time.Time `json:"last_evaluated_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	RuleSnapshot      []Rule     `json:"-"`
}

type EvaluationInput struct {
	OrganisationID string `json:"organisation_id"`
	LifecycleID    string `json:"lifecycle_id"`
}

type LifecycleEventInput struct {
	OrganisationID string    `json:"organisation_id"`
	LifecycleID    string    `json:"lifecycle_id"`
	Action         string    `json:"action"`
	OccurredAt     time.Time `json:"occurred_at"`
}

type Evaluation struct {
	ID                   string     `json:"id"`
	LifecycleID          string     `json:"lifecycle_id"`
	Outcome              string     `json:"outcome"`
	DeletionEligible     bool       `json:"deletion_eligible"`
	RequiredUntil        *time.Time `json:"required_until,omitempty"`
	PolicyIDs            []string   `json:"policy_ids"`
	RuleIDs              []string   `json:"rule_ids"`
	MandatoryRuleIDs     []string   `json:"mandatory_rule_ids"`
	BlockingHoldIDs      []string   `json:"blocking_hold_ids"`
	PendingExceptionIDs  []string   `json:"pending_exception_ids"`
	ApprovedExceptionIDs []string   `json:"approved_exception_ids"`
	Reasons              []string   `json:"reasons"`
	EvaluatedAt          time.Time  `json:"evaluated_at"`
}

type Notification struct {
	ID               string    `json:"id"`
	LifecycleID      string    `json:"lifecycle_id"`
	NotificationType string    `json:"notification_type"`
	Message          string    `json:"message"`
	ExpiryDate       time.Time `json:"expiry_date"`
	CreatedAt        time.Time `json:"created_at"`
}

type Event struct {
	ID          string                 `json:"id"`
	LifecycleID string                 `json:"lifecycle_id,omitempty"`
	TargetType  string                 `json:"target_type"`
	TargetID    string                 `json:"target_id"`
	Action      string                 `json:"action"`
	Actor       string                 `json:"actor"`
	Details     map[string]interface{} `json:"details"`
	CreatedAt   time.Time              `json:"created_at"`
}

type Report struct {
	ScheduledCount        int64            `json:"scheduled_count"`
	DueCount              int64            `json:"due_count"`
	HeldCount             int64            `json:"held_count"`
	DeletionEligibleCount int64            `json:"deletion_eligible_count"`
	PolicyMissingCount    int64            `json:"policy_missing_count"`
	DecisionOutcomes      map[string]int64 `json:"decision_outcomes"`
}

type Store interface {
	ListPolicies(context.Context, string, string) ([]Policy, error)
	CreatePolicy(context.Context, string, string, PolicyInput) (Policy, error)
	ReviewPolicy(context.Context, string, string, string, string, string) (Policy, error)
	ActivatePolicy(context.Context, string, string, string, bool) (Policy, error)
	ListHolds(context.Context, string, string) ([]Hold, error)
	CreateHold(context.Context, string, string, HoldInput) (Hold, error)
	ReviewHold(context.Context, string, string, string, string, string) (Hold, error)
	RequestHoldRelease(context.Context, string, string, string, string, string) (Hold, error)
	CreateSchedule(context.Context, string, string, LifecycleInput) (Lifecycle, error)
	ListSchedules(context.Context, string, string) ([]Lifecycle, error)
	RecordLifecycleEvent(context.Context, string, string, LifecycleEventInput) (Lifecycle, error)
	CreateException(context.Context, string, string, ExceptionInput) (RetentionException, error)
	ListExceptions(context.Context, string, string) ([]RetentionException, error)
	ReviewException(context.Context, string, string, string, bool, string) (RetentionException, error)
	Evaluate(context.Context, string, string, EvaluationInput) (Evaluation, error)
	ProcessExpiryNotifications(context.Context, string, string, string, int) ([]Notification, error)
	ListNotifications(context.Context, string, string) ([]Notification, error)
	ListHistory(context.Context, string, string, string) ([]Event, error)
	Report(context.Context, string, string) (Report, error)
}

func ValidatePolicy(input PolicyInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || !codePattern.MatchString(input.PolicyCode) ||
		input.Version < 1 || strings.TrimSpace(input.Name) == "" || len(input.Name) > 160 ||
		len(input.Description) > 4000 || len(input.Rules) == 0 || len(input.Rules) > 500 {
		return invalidInput("organisation, policy code, positive version, name, and at least one rule are required")
	}
	for _, rule := range input.Rules {
		if err := ValidateRule(rule); err != nil {
			return err
		}
	}
	return nil
}

func ValidateRule(input RuleInput) error {
	if strings.TrimSpace(input.PurposeID) == "" || !jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		input.RetentionAmount < 1 || input.RetentionAmount > 100000 || input.EffectiveFrom.IsZero() {
		return invalidInput("purpose, jurisdiction, positive retention period, and effective date are required")
	}
	if input.AssetType != "" && (len(input.AssetType) > 100 || strings.TrimSpace(input.AssetType) == "") {
		return invalidInput("asset type must be at most 100 characters")
	}
	switch input.RetentionUnit {
	case "days", "months", "years":
	default:
		return invalidInput("retention unit must be days, months, or years")
	}
	switch input.ClockStart {
	case "record_created", "purpose_ended", "last_activity":
	default:
		return invalidInput("retention clock start must be explicitly configured")
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil {
		return invalidInput("retention timezone must be a valid IANA timezone")
	}
	if input.Mandatory {
		if strings.TrimSpace(input.LegalCitation) == "" || strings.TrimSpace(input.OfficialSourceURL) == "" {
			return invalidInput("mandatory retention requires a legal citation and official source URL")
		}
	}
	if input.OfficialSourceURL != "" {
		source, err := url.Parse(input.OfficialSourceURL)
		if err != nil || source.Scheme != "https" || source.Host == "" || source.User != nil {
			return invalidInput("retention source URL must use HTTPS")
		}
	}
	if input.EffectiveTo != nil && input.EffectiveTo.Before(input.EffectiveFrom) {
		return invalidInput("retention rule end date must not precede its start")
	}
	return nil
}

func ValidateHold(input HoldInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || !codePattern.MatchString(input.HoldCode) ||
		strings.TrimSpace(input.Name) == "" || len(input.Name) > 160 ||
		strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 4000 ||
		strings.TrimSpace(input.LegalCitation) == "" || input.EffectiveFrom.IsZero() {
		return invalidInput("organisation, hold code, name, reason, legal citation, and effective date are required")
	}
	switch input.Scope {
	case "organisation":
		if input.AssetID != "" || input.RecordReference != "" {
			return invalidInput("organisation-wide holds cannot include asset or record scope")
		}
	case "asset":
		if input.AssetID == "" || input.RecordReference != "" {
			return invalidInput("asset holds require only an asset ID")
		}
	case "record":
		if input.AssetID == "" || !referencePattern.MatchString(input.RecordReference) {
			return invalidInput("record holds require asset and opaque record reference")
		}
	default:
		return invalidInput("hold scope must be organisation, asset, or record")
	}
	if input.JurisdictionCode != "" && !jurisdictionPattern.MatchString(input.JurisdictionCode) {
		return invalidInput("hold jurisdiction code is invalid")
	}
	source, err := url.Parse(input.OfficialSourceURL)
	if err != nil || source.Scheme != "https" || source.Host == "" || source.User != nil {
		return invalidInput("hold source URL must use HTTPS")
	}
	return nil
}

func ValidateLifecycle(input LifecycleInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.AssetID) == "" ||
		strings.TrimSpace(input.PurposeID) == "" || !jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		!referencePattern.MatchString(input.RecordReference) {
		return invalidInput("organisation, asset, purpose, jurisdiction, and opaque record reference are required")
	}
	if input.AssetType != "" && len(input.AssetType) > 100 {
		return invalidInput("asset type must be at most 100 characters")
	}
	return nil
}

func ValidateLifecycleEvent(input LifecycleEventInput, lifecycle Lifecycle, now time.Time) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.LifecycleID) == "" ||
		input.OccurredAt.IsZero() {
		return invalidInput("organisation, lifecycle, and event time are required")
	}
	if input.OccurredAt.After(now) {
		return invalidInput("lifecycle event time cannot be in the future")
	}
	switch input.Action {
	case "record_created":
		if lifecycle.RecordCreatedAt != nil {
			return ErrConflict
		}
		if (lifecycle.LastActivityAt != nil && input.OccurredAt.After(*lifecycle.LastActivityAt)) ||
			(lifecycle.PurposeEndedAt != nil && input.OccurredAt.After(*lifecycle.PurposeEndedAt)) {
			return invalidInput("record creation cannot follow later lifecycle events")
		}
	case "purpose_ended":
		if lifecycle.PurposeEndedAt != nil {
			return ErrConflict
		}
		if lifecycle.RecordCreatedAt != nil && input.OccurredAt.Before(*lifecycle.RecordCreatedAt) {
			return invalidInput("purpose end cannot precede record creation")
		}
		if lifecycle.LastActivityAt != nil && input.OccurredAt.Before(*lifecycle.LastActivityAt) {
			return invalidInput("purpose end cannot precede the last recorded activity")
		}
	case "last_activity":
		if lifecycle.RecordCreatedAt != nil && input.OccurredAt.Before(*lifecycle.RecordCreatedAt) {
			return invalidInput("activity cannot precede record creation")
		}
		if lifecycle.PurposeEndedAt != nil {
			return invalidInput("activity cannot be recorded after the purpose ended")
		}
		if lifecycle.LastActivityAt != nil && !input.OccurredAt.After(*lifecycle.LastActivityAt) {
			return invalidInput("activity timestamp must advance monotonically")
		}
	default:
		return invalidInput("lifecycle action must be record_created, purpose_ended, or last_activity")
	}
	return nil
}

func ValidateException(input ExceptionInput, existingExpiry time.Time, now time.Time) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.LifecycleID) == "" ||
		strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 4000 ||
		strings.TrimSpace(input.LegalBasis) == "" || len(input.LegalBasis) > 2000 ||
		!input.RequestedUntil.After(existingExpiry) || !input.RequestedUntil.After(now) {
		return invalidInput("exception must document a legal basis and extend the current expiry into the future")
	}
	return nil
}

func ComputeExpiry(start time.Time, amount int, unit, timezone string) (time.Time, error) {
	if amount < 1 || amount > 100000 {
		return time.Time{}, invalidInput("retention amount is out of range")
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, invalidInput("retention timezone must be a valid IANA timezone")
	}
	local := start.In(location)
	switch unit {
	case "days":
		return local.AddDate(0, 0, amount), nil
	case "months":
		return addCalendarMonths(local, amount), nil
	case "years":
		return addCalendarMonths(local, amount*12), nil
	default:
		return time.Time{}, invalidInput("unsupported retention unit")
	}
}

func addCalendarMonths(start time.Time, amount int) time.Time {
	targetMonth := time.Date(start.Year(), start.Month()+time.Month(amount), 1,
		start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location())
	lastDay := time.Date(targetMonth.Year(), targetMonth.Month()+1, 0,
		start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location()).Day()
	day := start.Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(targetMonth.Year(), targetMonth.Month(), day, start.Hour(),
		start.Minute(), start.Second(), start.Nanosecond(), start.Location())
}

type EvaluationContext struct {
	Input      LifecycleInput
	Rules      []Rule
	Holds      []Hold
	Exceptions []RetentionException
	AsOf       time.Time
}

func EvaluatePolicy(input EvaluationContext) Evaluation {
	now := input.AsOf
	if now.IsZero() {
		now = time.Now().UTC()
	}
	result := Evaluation{
		Outcome:              "blocked",
		DeletionEligible:     false,
		PolicyIDs:            []string{},
		RuleIDs:              []string{},
		MandatoryRuleIDs:     []string{},
		BlockingHoldIDs:      []string{},
		PendingExceptionIDs:  []string{},
		ApprovedExceptionIDs: []string{},
		Reasons:              []string{},
		EvaluatedAt:          now,
	}

	applicable := make([]Rule, 0, len(input.Rules))
	policySet := map[string]struct{}{}
	var requiredUntil *time.Time
	var mandatoryRequiredUntil *time.Time
	invalidRequiredRule := false
	for _, rule := range input.Rules {
		if !rule.Active || rule.ReviewStatus != "approved" ||
			rule.PurposeID != input.Input.PurposeID ||
			rule.JurisdictionCode != input.Input.JurisdictionCode ||
			(rule.AssetID != "" && rule.AssetID != input.Input.AssetID) ||
			(rule.AssetType != "" && rule.AssetType != input.Input.AssetType) {
			continue
		}
		effective := rule.Snapshot
		valid := true
		if !rule.Snapshot {
			effective, valid = ruleEffective(rule, now)
		} else if _, err := time.LoadLocation(rule.Timezone); err != nil {
			valid = false
		}
		if !valid {
			invalidRequiredRule = true
			result.Reasons = append(result.Reasons, "invalid_rule_timezone:"+rule.ID)
			continue
		}
		if !effective {
			continue
		}
		applicable = append(applicable, rule)
		result.RuleIDs = append(result.RuleIDs, rule.ID)
		if _, ok := policySet[rule.PolicyID]; !ok {
			policySet[rule.PolicyID] = struct{}{}
			result.PolicyIDs = append(result.PolicyIDs, rule.PolicyID)
		}
		if rule.Mandatory {
			result.MandatoryRuleIDs = append(result.MandatoryRuleIDs, rule.ID)
		}
		start := clockStart(input.Input, rule.ClockStart)
		if start == nil {
			result.Reasons = append(result.Reasons, "missing_clock_start:"+rule.ID)
			invalidRequiredRule = true
			continue
		}
		expiry, err := ComputeExpiry(*start, rule.RetentionAmount, rule.RetentionUnit, rule.Timezone)
		if err != nil {
			result.Reasons = append(result.Reasons, "invalid_rule:"+rule.ID)
			invalidRequiredRule = true
			continue
		}
		if requiredUntil == nil || expiry.After(*requiredUntil) {
			expiryCopy := expiry
			requiredUntil = &expiryCopy
		}
		if rule.Mandatory {
			if mandatoryRequiredUntil == nil || expiry.After(*mandatoryRequiredUntil) {
				expiryCopy := expiry
				mandatoryRequiredUntil = &expiryCopy
			}
		}
	}
	for _, hold := range input.Holds {
		if (hold.Status == "pending_review" || hold.Status == "active" || hold.Status == "release_pending") &&
			!hold.EffectiveFrom.After(now) && matchesHold(hold, input.Input) {
			result.BlockingHoldIDs = append(result.BlockingHoldIDs, hold.ID)
		}
	}
	for _, exception := range input.Exceptions {
		switch exception.Status {
		case "pending_review":
			result.PendingExceptionIDs = append(result.PendingExceptionIDs, exception.ID)
		case "approved":
			result.ApprovedExceptionIDs = append(result.ApprovedExceptionIDs, exception.ID)
			if requiredUntil != nil && exception.RequestedUntil.After(*requiredUntil) {
				expiry := exception.RequestedUntil
				requiredUntil = &expiry
			}
		}
	}
	result.RequiredUntil = requiredUntil
	if invalidRequiredRule {
		result.Outcome = "blocked_invalid_rule"
		result.Reasons = append(result.Reasons, "one or more matching approved rules could not be evaluated")
		if len(result.BlockingHoldIDs) > 0 {
			result.Reasons = append(result.Reasons, "active, pending, or release-pending legal hold applies")
		}
		return result
	}
	if len(applicable) == 0 {
		result.Outcome = "blocked_no_applicable_policy"
		result.Reasons = append(result.Reasons, "no active approved retention rule with a usable clock start")
		if len(result.BlockingHoldIDs) > 0 {
			result.Reasons = append(result.Reasons, "active, pending, or release-pending legal hold applies")
		}
		return result
	}
	if len(result.BlockingHoldIDs) > 0 {
		result.Outcome = "blocked_by_legal_hold"
		result.Reasons = append(result.Reasons, "active, pending, or release-pending legal hold applies")
		return result
	}
	if len(result.PendingExceptionIDs) > 0 {
		result.Outcome = "blocked_by_pending_exception"
		result.Reasons = append(result.Reasons, "a retention exception is awaiting independent review")
		return result
	}
	if now.Before(*result.RequiredUntil) {
		if mandatoryRequiredUntil != nil && now.Before(*mandatoryRequiredUntil) {
			result.Outcome = "blocked_by_mandatory_retention"
			result.Reasons = append(result.Reasons, "mandatory minimum retention period has not ended")
		} else {
			result.Outcome = "retention_period_active"
			result.Reasons = append(result.Reasons, "configured purpose retention period has not ended")
		}
		return result
	}
	result.Outcome = "deletion_eligible"
	result.DeletionEligible = true
	result.Reasons = append(result.Reasons, "all matching retention periods have ended and no blocking hold or pending exception applies")
	return result
}

func ruleEffective(rule Rule, at time.Time) (bool, bool) {
	location, err := time.LoadLocation(rule.Timezone)
	if err != nil {
		return false, false
	}
	localDate := at.In(location).Format("2006-01-02")
	if rule.EffectiveFrom.Format("2006-01-02") > localDate {
		return false, true
	}
	return rule.EffectiveTo == nil || rule.EffectiveTo.Format("2006-01-02") >= localDate, true
}

func clockStart(input LifecycleInput, event string) *time.Time {
	switch event {
	case "record_created":
		return input.RecordCreatedAt
	case "purpose_ended":
		return input.PurposeEndedAt
	case "last_activity":
		return input.LastActivityAt
	default:
		return nil
	}
}

func matchesHold(hold Hold, input LifecycleInput) bool {
	if hold.JurisdictionCode != "" && hold.JurisdictionCode != input.JurisdictionCode {
		return false
	}
	switch hold.Scope {
	case "organisation":
		return true
	case "asset":
		return hold.AssetID == input.AssetID
	case "record":
		return hold.AssetID == input.AssetID && hold.RecordReference == input.RecordReference
	default:
		return false
	}
}

func ValidateNotificationWindow(days int) error {
	if days < 0 || days > 3650 {
		return invalidInput("notification window must be between 0 and 3650 days")
	}
	return nil
}

func invalidInput(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, message)
}
