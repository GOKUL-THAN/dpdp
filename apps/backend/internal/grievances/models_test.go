package grievances

import (
	"errors"
	"testing"
	"time"
)

func TestValidateTimelineRuleRequiresExplicitAndSourceBackedRules(t *testing.T) {
	input := TimelineRuleInput{
		OrganisationID:   "00000000-0000-4000-8000-000000000001",
		JurisdictionCode: "IN", Category: "security", SourceType: "policy",
		SourceReference: "Privacy policy v3", Version: 1, DeadlineAmount: 30,
		DeadlineUnit: "calendar_days", DeadlineStarts: "received", DeadlineStartDay: "exclude",
		DeadlineTimezone: "Asia/Kolkata", EffectiveFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := ValidateTimelineRule(input); err != nil {
		t.Fatalf("valid policy timeline rule rejected: %v", err)
	}

	input.SourceType = "law"
	if err := ValidateTimelineRule(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("law rule without an official citation and URL should be rejected, got %v", err)
	}
}

func TestDeadlineForRuleWaitsForConfiguredTriageTrigger(t *testing.T) {
	rule := TimelineRule{
		DeadlineAmount: 10, DeadlineUnit: "calendar_days", DeadlineStarts: "triaged",
		DeadlineStartDay: "exclude", DeadlineTimezone: "UTC", EscalationLeadHours: 24,
		EscalationTarget: "grievance manager",
	}
	received := time.Date(2025, 2, 1, 12, 0, 0, 0, time.UTC)
	deadline, escalation, err := deadlineForRule(rule, received, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if deadline != nil || escalation != nil {
		t.Fatalf("triage-triggered rule must not start at receipt: deadline=%v escalation=%v", deadline, escalation)
	}

	triaged := received.Add(48 * time.Hour)
	deadline, escalation, err = deadlineForRule(rule, received, triaged)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := ComputeDeadline(triaged, rule)
	if err != nil {
		t.Fatal(err)
	}
	if deadline == nil || !deadline.Equal(expected) {
		t.Fatalf("deadline should be based on triage time %v, got %v", expected, deadline)
	}
	if escalation == nil || !escalation.Equal(expected.Add(-24*time.Hour)) {
		t.Fatalf("escalation lead time should be applied to computed deadline, got %v", escalation)
	}
}

func TestValidateDocumentRejectsPathTraversal(t *testing.T) {
	input := DocumentInput{FileName: "evidence.txt", ContentType: "text/plain", Content: []byte("evidence")}
	if err := ValidateDocument(input); err != nil {
		t.Fatalf("valid plain-text evidence rejected: %v", err)
	}
	input.FileName = "../evidence.txt"
	if err := ValidateDocument(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("path-traversal filename should be rejected, got %v", err)
	}
}
