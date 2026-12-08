package rights

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"
)

var (
	ErrNotFound = errors.New("individual rights record not found")
	ErrConflict = errors.New("individual rights action conflicts with current state")

	jurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)
	codePattern         = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	hashPattern         = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

var SupportedRightCodes = []string{
	"access",
	"correction",
	"rectification",
	"completion",
	"erasure",
	"portability",
	"restriction",
	"objection",
	"consent_withdrawal",
	"grievance",
	"nomination",
	"opt_out",
}

func ValidJurisdictionCode(code string) bool {
	return jurisdictionPattern.MatchString(code)
}

type Rule struct {
	ID                string     `json:"id"`
	OrganisationID    string     `json:"organisation_id"`
	JurisdictionCode  string     `json:"jurisdiction_code"`
	RightCode         string     `json:"right_code"`
	DisplayName       string     `json:"display_name"`
	LegalCitation     string     `json:"legal_citation"`
	OfficialSourceURL string     `json:"official_source_url"`
	Version           int        `json:"version"`
	DeadlineAmount    int        `json:"deadline_amount"`
	DeadlineUnit      string     `json:"deadline_unit"`
	DeadlineStarts    string     `json:"deadline_starts"`
	DeadlineStartDay  string     `json:"deadline_start_day"`
	DeadlineTimezone  string     `json:"deadline_timezone"`
	ExcludedWeekdays  []int16    `json:"excluded_weekdays,omitempty"`
	HolidayDates      []string   `json:"holiday_dates,omitempty"`
	Applicability     string     `json:"applicability,omitempty"`
	ExemptionCodes    []string   `json:"exemption_codes,omitempty"`
	EffectiveFrom     time.Time  `json:"effective_from"`
	EffectiveTo       *time.Time `json:"effective_to,omitempty"`
	ReviewStatus      string     `json:"review_status"`
	ReviewedBy        string     `json:"reviewed_by,omitempty"`
	Active            bool       `json:"active"`
	CreatedAt         time.Time  `json:"created_at"`
	CreatedBy         string     `json:"-"`
}

type PublicRule struct {
	RightCode            string `json:"right_code"`
	DisplayName          string `json:"display_name"`
	LegalCitation        string `json:"legal_citation"`
	OfficialSourceURL    string `json:"official_source_url"`
	DeadlineAmount       int    `json:"deadline_amount"`
	DeadlineUnit         string `json:"deadline_unit"`
	DeadlineStarts       string `json:"deadline_starts"`
	DeadlineStartDay     string `json:"deadline_start_day"`
	DeadlineTimezone     string `json:"deadline_timezone"`
	Applicability        string `json:"applicability,omitempty"`
	ExemptionsConfigured bool   `json:"exemptions_configured"`
}

type RuleInput struct {
	OrganisationID    string     `json:"organisation_id"`
	JurisdictionCode  string     `json:"jurisdiction_code"`
	RightCode         string     `json:"right_code"`
	DisplayName       string     `json:"display_name"`
	LegalCitation     string     `json:"legal_citation"`
	OfficialSourceURL string     `json:"official_source_url"`
	Version           int        `json:"version"`
	DeadlineAmount    int        `json:"deadline_amount"`
	DeadlineUnit      string     `json:"deadline_unit"`
	DeadlineStarts    string     `json:"deadline_starts"`
	DeadlineStartDay  string     `json:"deadline_start_day"`
	DeadlineTimezone  string     `json:"deadline_timezone"`
	ExcludedWeekdays  []int16    `json:"excluded_weekdays"`
	HolidayDates      []string   `json:"holiday_dates"`
	Applicability     string     `json:"applicability"`
	ExemptionCodes    []string   `json:"exemption_codes"`
	EffectiveFrom     time.Time  `json:"effective_from"`
	EffectiveTo       *time.Time `json:"effective_to,omitempty"`
}

type Request struct {
	ID                 string     `json:"id"`
	OrganisationID     string     `json:"organisation_id"`
	RightRuleID        string     `json:"right_rule_id"`
	RightCode          string     `json:"right_code"`
	JurisdictionCode   string     `json:"jurisdiction_code"`
	RequestReference   string     `json:"request_reference"`
	RequesterName      string     `json:"requester_name,omitempty"`
	RequesterEmail     string     `json:"requester_email,omitempty"`
	SubjectReference   string     `json:"subject_reference,omitempty"`
	Description        string     `json:"description,omitempty"`
	JurisdictionBasis  string     `json:"jurisdiction_basis,omitempty"`
	Status             string     `json:"status"`
	IdentityStatus     string     `json:"identity_status"`
	DeadlineAt         *time.Time `json:"deadline_at,omitempty"`
	DeadlineStarts     string     `json:"deadline_starts"`
	DeadlineTimezone   string     `json:"deadline_timezone"`
	AssignedDepartment string     `json:"assigned_department,omitempty"`
	AssignedTo         string     `json:"assigned_to,omitempty"`
	ApprovalStatus     string     `json:"approval_status"`
	Resolution         string     `json:"resolution,omitempty"`
	ExemptionCode      string     `json:"exemption_code,omitempty"`
	ReceivedAt         time.Time  `json:"received_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type SubmitInput struct {
	OrganisationID    string `json:"organisation_id"`
	RightCode         string `json:"right_code"`
	JurisdictionCode  string `json:"jurisdiction_code"`
	JurisdictionBasis string `json:"jurisdiction_basis"`
	RequesterName     string `json:"requester_name"`
	RequesterEmail    string `json:"requester_email"`
	SubjectReference  string `json:"subject_reference"`
	Description       string `json:"description"`
}

type PublicReceipt struct {
	RequestReference string     `json:"request_reference"`
	AccessToken      string     `json:"access_token"`
	Status           string     `json:"status"`
	IdentityStatus   string     `json:"identity_status"`
	DeadlineAt       *time.Time `json:"deadline_at,omitempty"`
	DeadlineStarts   string     `json:"deadline_starts"`
	DeadlineTimezone string     `json:"deadline_timezone"`
}

type PublicNotification struct {
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type PublicStatus struct {
	RequestReference string               `json:"request_reference"`
	RightCode        string               `json:"right_code"`
	JurisdictionCode string               `json:"jurisdiction_code"`
	Status           string               `json:"status"`
	IdentityStatus   string               `json:"identity_status"`
	DeadlineAt       *time.Time           `json:"deadline_at,omitempty"`
	DeadlineStarts   string               `json:"deadline_starts"`
	DeadlineTimezone string               `json:"deadline_timezone"`
	Resolution       string               `json:"resolution,omitempty"`
	ReceivedAt       time.Time            `json:"received_at"`
	UpdatedAt        time.Time            `json:"updated_at"`
	Notifications    []PublicNotification `json:"notifications"`
}

type WorkflowAction struct {
	RequestID          string `json:"request_id"`
	Action             string `json:"action"`
	Note               string `json:"note"`
	Department         string `json:"department"`
	Assignee           string `json:"assignee"`
	VerificationMethod string `json:"verification_method"`
	EvidenceReference  string `json:"evidence_reference"`
	EvidenceHash       string `json:"evidence_hash"`
	ExemptionCode      string `json:"exemption_code"`
	ExemptionReason    string `json:"exemption_reason"`
	Resolution         string `json:"resolution"`
	JurisdictionCode   string `json:"jurisdiction_code"`
	JurisdictionBasis  string `json:"jurisdiction_basis"`
}

type Evidence struct {
	ID                string    `json:"id"`
	RequestID         string    `json:"request_id"`
	EvidenceType      string    `json:"evidence_type"`
	Description       string    `json:"description"`
	ExternalReference string    `json:"external_reference"`
	ContentHash       string    `json:"content_hash"`
	CreatedBy         string    `json:"created_by"`
	CreatedAt         time.Time `json:"created_at"`
}

type Event struct {
	ID        string                 `json:"id"`
	Action    string                 `json:"action"`
	Actor     string                 `json:"actor"`
	Details   map[string]interface{} `json:"details"`
	CreatedAt time.Time              `json:"created_at"`
}

type Store interface {
	ListRules(ctx context.Context, tenantID, organisationID, jurisdictionCode string, activeOnly bool) ([]Rule, error)
	CreateRule(ctx context.Context, tenantID, actor string, input RuleInput) (Rule, error)
	ReviewRule(ctx context.Context, tenantID, ruleID, reviewer string, approved bool) (Rule, error)
	ActivateRule(ctx context.Context, tenantID, ruleID string, active bool) (Rule, error)
	SubmitRequest(ctx context.Context, tenantID string, input SubmitInput) (PublicReceipt, error)
	GetPublicStatus(ctx context.Context, tenantID, organisationID, reference, accessToken string) (PublicStatus, error)
	ListRequests(ctx context.Context, tenantID, organisationID string) ([]Request, error)
	ApplyAction(ctx context.Context, tenantID, organisationID, actor string, action WorkflowAction) (Request, error)
	AddEvidence(ctx context.Context, tenantID, actor, organisationID, requestID string, evidence Evidence) (Evidence, error)
	ListEvidence(ctx context.Context, tenantID, organisationID, requestID string) ([]Evidence, error)
	ListHistory(ctx context.Context, tenantID, organisationID, requestID string) ([]Event, error)
}

func ValidateRule(input RuleInput) error {
	if input.OrganisationID == "" || !jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		!isRightCode(input.RightCode) || strings.TrimSpace(input.DisplayName) == "" ||
		strings.TrimSpace(input.LegalCitation) == "" || input.Version < 1 ||
		input.DeadlineAmount < 1 || input.DeadlineAmount > 10000 || input.EffectiveFrom.IsZero() {
		return errors.New("organisation, jurisdiction, right, legal citation, version, and explicit deadline are required")
	}
	source, err := url.Parse(input.OfficialSourceURL)
	if err != nil || source.Scheme != "https" || source.Host == "" || source.User != nil {
		return errors.New("official legal source URL must use HTTPS")
	}
	if input.DeadlineUnit != "calendar_days" && input.DeadlineUnit != "calendar_months" &&
		input.DeadlineUnit != "business_days" {
		return errors.New("deadline unit must be explicitly configured")
	}
	if input.DeadlineStarts != "received" && input.DeadlineStarts != "identity_verified" {
		return errors.New("deadline trigger must be explicitly configured")
	}
	if input.DeadlineStartDay != "exclude" && input.DeadlineStartDay != "include" {
		return errors.New("deadline start-day counting must be explicitly configured")
	}
	if _, err := time.LoadLocation(input.DeadlineTimezone); err != nil {
		return errors.New("deadline timezone must be a valid IANA timezone")
	}
	if input.DeadlineUnit == "business_days" && len(input.ExcludedWeekdays) == 0 {
		return errors.New("business-day rules must explicitly configure excluded weekdays")
	}
	seenWeekdays := make(map[int16]struct{}, len(input.ExcludedWeekdays))
	for _, weekday := range input.ExcludedWeekdays {
		if weekday < 0 || weekday > 6 {
			return errors.New("excluded weekdays must use ISO-independent Go weekday values 0 through 6")
		}
		if _, exists := seenWeekdays[weekday]; exists {
			return errors.New("excluded weekdays must not contain duplicates")
		}
		seenWeekdays[weekday] = struct{}{}
	}
	if input.DeadlineUnit == "business_days" && len(seenWeekdays) == 7 {
		return errors.New("business-day rules must leave at least one working weekday")
	}
	if input.DeadlineUnit == "business_days" {
		for _, date := range input.HolidayDates {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return fmt.Errorf("invalid business-day holiday date %q", date)
			}
		}
	}
	if !input.EffectiveFrom.IsZero() && input.EffectiveTo != nil &&
		input.EffectiveTo.Before(input.EffectiveFrom) {
		return errors.New("rule effective end must not precede its start")
	}
	for _, code := range input.ExemptionCodes {
		if !codePattern.MatchString(code) {
			return errors.New("exemption codes must be machine-safe identifiers")
		}
	}
	if len(input.Applicability) > 4000 {
		return errors.New("applicability conditions are too long")
	}
	return nil
}

func ValidateSubmission(input SubmitInput) error {
	if input.OrganisationID == "" || !jurisdictionPattern.MatchString(input.JurisdictionCode) ||
		!isRightCode(input.RightCode) || strings.TrimSpace(input.JurisdictionBasis) == "" ||
		len(input.JurisdictionBasis) > 1000 || strings.TrimSpace(input.RequesterName) == "" ||
		len(input.RequesterName) > 200 || len(input.SubjectReference) > 500 ||
		strings.TrimSpace(input.Description) == "" || len(input.Description) > 10000 {
		return errors.New("requester, jurisdiction basis, right, and request details are required")
	}
	if len(input.RequesterEmail) > 254 {
		return errors.New("requester email is invalid")
	}
	address, err := mail.ParseAddress(input.RequesterEmail)
	if err != nil || address.Address != input.RequesterEmail {
		return errors.New("requester email is invalid")
	}
	return nil
}

func isRightCode(code string) bool {
	if !codePattern.MatchString(code) {
		return false
	}
	for _, supported := range SupportedRightCodes {
		if code == supported {
			return true
		}
	}
	return false
}

func ComputeDeadline(start time.Time, amount int, unit, startDay, timezone string, excludedWeekdays []int16, holidays []string) (time.Time, error) {
	if amount < 1 || amount > 10000 {
		return time.Time{}, errors.New("deadline amount is out of range")
	}
	if startDay != "include" && startDay != "exclude" {
		return time.Time{}, errors.New("deadline start-day counting must be explicitly configured")
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, errors.New("deadline timezone must be a valid IANA timezone")
	}
	start = start.In(location)
	switch unit {
	case "calendar_days":
		offset := amount
		if startDay == "include" {
			offset--
		}
		return start.AddDate(0, 0, offset), nil
	case "calendar_months":
		targetMonth := time.Date(start.Year(), start.Month()+time.Month(amount), 1,
			start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location())
		lastDay := time.Date(targetMonth.Year(), targetMonth.Month()+1, 0,
			start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), start.Location()).Day()
		day := start.Day()
		if day > lastDay {
			day = lastDay
		}
		deadline := time.Date(targetMonth.Year(), targetMonth.Month(), day, start.Hour(),
			start.Minute(), start.Second(), start.Nanosecond(), start.Location())
		if startDay == "include" {
			deadline = deadline.AddDate(0, 0, -1)
		}
		return deadline, nil
	case "business_days":
		holidaySet := make(map[string]struct{}, len(holidays))
		for _, holiday := range holidays {
			if _, err := time.Parse("2006-01-02", holiday); err != nil {
				return time.Time{}, errors.New("invalid business-day holiday")
			}
			holidaySet[holiday] = struct{}{}
		}
		excluded := make(map[time.Weekday]struct{}, len(excludedWeekdays))
		for _, weekday := range excludedWeekdays {
			if weekday < 0 || weekday > 6 {
				return time.Time{}, errors.New("excluded weekday is out of range")
			}
			excluded[time.Weekday(weekday)] = struct{}{}
		}
		if len(excluded) == 0 || len(excluded) == 7 {
			return time.Time{}, errors.New("business-day rule must configure between one and six excluded weekdays")
		}
		deadline := start
		added := 0
		if startDay == "include" {
			_, weekend := excluded[deadline.Weekday()]
			_, holiday := holidaySet[deadline.Format("2006-01-02")]
			if !weekend && !holiday {
				added++
			}
		}
		for added < amount {
			deadline = deadline.AddDate(0, 0, 1)
			if _, isExcluded := excluded[deadline.Weekday()]; isExcluded {
				continue
			}
			if _, holiday := holidaySet[deadline.Format("2006-01-02")]; holiday {
				continue
			}
			added++
		}
		return deadline, nil
	default:
		return time.Time{}, errors.New("unsupported deadline unit")
	}
}
