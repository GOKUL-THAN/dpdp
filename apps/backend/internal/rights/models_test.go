package rights

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestRuleRequiresJurisdictionSpecificLegalSourceAndDeadline(t *testing.T) {
	input := RuleInput{
		OrganisationID: "org-id", JurisdictionCode: "IN", RightCode: "erasure",
		DisplayName: "Configured erasure request", LegalCitation: "Verified provision",
		OfficialSourceURL: "https://law.example.test/source", Version: 1,
		DeadlineAmount: 30, DeadlineUnit: "calendar_days", DeadlineStarts: "received",
		DeadlineStartDay: "exclude", DeadlineTimezone: "UTC",
		EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := ValidateRule(input); err != nil {
		t.Fatalf("valid explicitly sourced rule rejected: %v", err)
	}
	input.JurisdictionCode = "US-CA"
	if err := ValidateRule(input); err != nil {
		t.Fatalf("regional jurisdiction code rejected: %v", err)
	}
	input.JurisdictionCode = "IN"

	input.OfficialSourceURL = ""
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule without official source was accepted")
	}
	input.OfficialSourceURL = "https://law.example.test/source"
	input.DeadlineAmount = 0
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule without an explicitly configured deadline was accepted")
	}
	input.DeadlineAmount = 30
	input.JurisdictionCode = ""
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule without a jurisdiction was accepted")
	}
	input.JurisdictionCode = "IN"
	input.DeadlineTimezone = "Unknown/Zone"
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule without a valid local timezone was accepted")
	}
}

func TestBusinessDayRulesRequireExplicitLocalCalendar(t *testing.T) {
	input := RuleInput{
		OrganisationID: "org-id", JurisdictionCode: "US-CA", RightCode: "access",
		DisplayName: "Configured access request", LegalCitation: "Verified provision",
		OfficialSourceURL: "https://law.example.test/source", Version: 1,
		DeadlineAmount: 10, DeadlineUnit: "business_days", DeadlineStarts: "received",
		DeadlineStartDay: "exclude", DeadlineTimezone: "America/Los_Angeles",
		EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := ValidateRule(input); err == nil {
		t.Fatal("business-day rule without excluded weekdays was accepted")
	}
	input.ExcludedWeekdays = []int16{0, 6}
	if err := ValidateRule(input); err != nil {
		t.Fatalf("explicit regional business calendar rejected: %v", err)
	}
	input.ExcludedWeekdays = []int16{0, 0}
	if err := ValidateRule(input); err == nil {
		t.Fatal("duplicate excluded weekdays were accepted")
	}
}

func TestValidateSubmissionRejectsUnconfiguredRightCodes(t *testing.T) {
	input := SubmitInput{
		OrganisationID: "org-id", RightCode: "universal_right", JurisdictionCode: "US",
		JurisdictionBasis: "I live in the jurisdiction", RequesterName: "Example",
		RequesterEmail: "person@example.test", Description: "Please process my request",
	}
	if err := ValidateSubmission(input); err == nil {
		t.Fatal("unsupported right code accepted")
	}
	input.RightCode = "opt_out"
	if err := ValidateSubmission(input); err != nil {
		t.Fatalf("configured right taxonomy rejected: %v", err)
	}
}

func TestComputeDeadlineUsesConfiguredCountingAndCalendars(t *testing.T) {
	start := time.Date(2026, time.January, 31, 12, 0, 0, 0, time.UTC)
	monthDeadline, err := ComputeDeadline(start, 1, "calendar_months", "exclude", "UTC", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if monthDeadline.Format("2006-01-02") != "2026-02-28" {
		t.Fatalf("calendar month was not clamped to month end: %s", monthDeadline)
	}

	friday := time.Date(2026, time.June, 5, 9, 0, 0, 0, time.UTC)
	businessDeadline, err := ComputeDeadline(friday, 2, "business_days", "exclude", "UTC",
		[]int16{0, 6}, []string{"2026-06-08"})
	if err != nil {
		t.Fatal(err)
	}
	if businessDeadline.Format("2006-01-02") != "2026-06-10" {
		t.Fatalf("weekends and configured holidays were not excluded: %s", businessDeadline)
	}
	inclusiveDay, err := ComputeDeadline(start, 2, "calendar_days", "include", "UTC", nil, nil)
	if err != nil || inclusiveDay.Format("2006-01-02") != "2026-02-01" {
		t.Fatalf("inclusive start-day calculation incorrect: %s (%v)", inclusiveDay, err)
	}
	if _, err = ComputeDeadline(start, 1, "unknown", "exclude", "UTC", nil, nil); err == nil {
		t.Fatal("unknown deadline unit accepted")
	}
	if _, err = ComputeDeadline(start, 1, "business_days", "exclude", "UTC",
		[]int16{0, 6}, []string{"not-a-date"}); err == nil ||
		!strings.Contains(err.Error(), "holiday") {
		t.Fatalf("invalid holiday should fail explicitly, got %v", err)
	}
	if _, err = ComputeDeadline(start, 1, "business_days", "exclude", "UTC", nil, nil); err == nil {
		t.Fatal("business-day calculation without an explicit weekday calendar was accepted")
	}
	if _, err = ComputeDeadline(start, 1, "calendar_days", "exclude", "Unknown/Zone", nil, nil); err == nil {
		t.Fatal("deadline without a valid local timezone was accepted")
	}
	dstStart := time.Date(2026, time.March, 7, 17, 0, 0, 0, time.UTC)
	localDeadline, err := ComputeDeadline(dstStart, 1, "calendar_days", "exclude", "America/Los_Angeles", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if localDate := localDeadline.In(mustLoadLocation(t, "America/Los_Angeles")); localDate.Format("2006-01-02 15:04") != "2026-03-08 09:00" {
		t.Fatalf("calendar deadline did not preserve jurisdiction-local time over DST: %s", localDate)
	}
}

func mustLoadLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return location
}

func TestIndividualRightsMigrationHasTenantIsolationAndAppendOnlyEvidence(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000009_individual_rights_management.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"individual_rights_rules",
		"individual_rights_requests",
		"individual_rights_events",
		"individual_rights_evidence",
		"individual_rights_notifications",
		"official_source_url LIKE 'https://%'",
		"deadline_starts IN ('received','identity_verified')",
		"deadline_timezone",
		"reviewed individual rights rules are immutable",
		"append-only",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("rights migration missing expected control %q", fragment)
		}
	}
}
