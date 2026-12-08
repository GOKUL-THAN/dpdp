package retention

import (
	"errors"
	"testing"
	"time"
)

func retentionFixture() (LifecycleInput, Rule, time.Time) {
	start := time.Date(2020, time.January, 31, 12, 0, 0, 0, time.UTC)
	asOf := time.Date(2022, time.March, 1, 0, 0, 0, 0, time.UTC)
	input := LifecycleInput{
		OrganisationID: "org", AssetID: "asset", AssetType: "dataset",
		PurposeID: "purpose", JurisdictionCode: "IN", RecordReference: "record-opaque",
		RecordCreatedAt: &start,
	}
	rule := Rule{
		ID: "rule", PolicyID: "policy", PurposeID: input.PurposeID,
		AssetID: input.AssetID, JurisdictionCode: input.JurisdictionCode,
		RetentionAmount: 1, RetentionUnit: "years", ClockStart: "record_created",
		Timezone: "UTC", EffectiveFrom: time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC),
		ReviewStatus: "approved", Active: true,
	}
	return input, rule, asOf
}

func TestEvaluateRequiresAllApprovedRetentionPeriodsToExpire(t *testing.T) {
	input, rule, asOf := retentionFixture()
	result := EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule}, AsOf: asOf})
	if !result.DeletionEligible || result.Outcome != "deletion_eligible" {
		t.Fatalf("expected eligible after configured period, got %#v", result)
	}
	if result.RequiredUntil == nil || !result.RequiredUntil.Equal(time.Date(2021, time.January, 31, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected expiry: %v", result.RequiredUntil)
	}

	longer := rule
	longer.ID = "longer"
	longer.RetentionAmount = 10
	result = EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule, longer}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "retention_period_active" {
		t.Fatalf("shorter rule bypassed an overlapping longer retention period: %#v", result)
	}
}

func TestEvaluateFailsClosedForMissingOrInvalidApplicableRule(t *testing.T) {
	input, rule, asOf := retentionFixture()
	result := EvaluatePolicy(EvaluationContext{Input: input, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_no_applicable_policy" {
		t.Fatalf("missing policy did not block deletion: %#v", result)
	}

	input.RecordCreatedAt = nil
	result = EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_invalid_rule" {
		t.Fatalf("missing configured clock start did not block deletion: %#v", result)
	}

	input.RecordCreatedAt = ptrTime(time.Date(2020, time.January, 31, 12, 0, 0, 0, time.UTC))
	invalidZone := rule
	invalidZone.Timezone = "Not/A_Timezone"
	result = EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule, invalidZone}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_invalid_rule" {
		t.Fatalf("invalid matching rule timezone did not fail closed: %#v", result)
	}
}

func TestEvaluateBlocksPendingActiveAndReleasePendingHolds(t *testing.T) {
	input, rule, asOf := retentionFixture()
	for _, status := range []string{"pending_review", "active", "release_pending"} {
		t.Run(status, func(t *testing.T) {
			hold := Hold{ID: "hold-" + status, Scope: "record", AssetID: input.AssetID,
				RecordReference: input.RecordReference, JurisdictionCode: input.JurisdictionCode,
				Status: status, EffectiveFrom: asOf.Add(-time.Hour)}
			result := EvaluatePolicy(EvaluationContext{
				Input: input, Rules: []Rule{rule}, Holds: []Hold{hold}, AsOf: asOf,
			})
			if result.DeletionEligible || result.Outcome != "blocked_by_legal_hold" ||
				len(result.BlockingHoldIDs) != 1 {
				t.Fatalf("hold with status %q failed to block deletion: %#v", status, result)
			}
		})
	}
}

func TestEvaluateIgnoresNonMatchingOrNotYetEffectiveHold(t *testing.T) {
	input, rule, asOf := retentionFixture()
	holds := []Hold{
		{ID: "other-asset", Scope: "asset", AssetID: "different", Status: "active",
			EffectiveFrom: asOf.Add(-time.Hour)},
		{ID: "future", Scope: "organisation", Status: "active", EffectiveFrom: asOf.Add(time.Hour)},
	}
	result := EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule}, Holds: holds, AsOf: asOf})
	if !result.DeletionEligible {
		t.Fatalf("non-matching or future hold unexpectedly blocked deletion: %#v", result)
	}
}

func TestLifecycleRuleSnapshotPreservesUnexpiredMinimumAfterRuleEndDate(t *testing.T) {
	input, rule, _ := retentionFixture()
	start := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	input.RecordCreatedAt = &start
	rule.RetentionAmount = 10
	rule.Mandatory = true
	rule.EffectiveFrom = time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	rule.EffectiveTo = ptrTime(time.Date(2025, time.December, 31, 0, 0, 0, 0, time.UTC))
	asOf := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

	result := EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_no_applicable_policy" {
		t.Fatalf("expired current rule should not apply without lifecycle snapshot: %#v", result)
	}

	rule.Snapshot = true
	result = EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_by_mandatory_retention" {
		t.Fatalf("lifecycle snapshot did not preserve unexpired mandatory minimum: %#v", result)
	}
}

func TestExceptionsCannotBypassHoldsOrMandatoryMinimumRetention(t *testing.T) {
	input, rule, asOf := retentionFixture()
	rule.Mandatory = true
	rule.RetentionAmount = 10

	pending := RetentionException{ID: "pending", Status: "pending_review",
		RequestedUntil: asOf.AddDate(2, 0, 0)}
	result := EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule},
		Exceptions: []RetentionException{pending}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_by_pending_exception" {
		t.Fatalf("pending exception did not block deletion for review: %#v", result)
	}

	approved := RetentionException{ID: "approved", Status: "approved",
		RequestedUntil: asOf.AddDate(20, 0, 0)}
	result = EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule},
		Exceptions: []RetentionException{approved}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_by_mandatory_retention" {
		t.Fatalf("approved exception bypassed mandatory minimum: %#v", result)
	}

	hold := Hold{ID: "active-hold", Scope: "organisation", Status: "active",
		EffectiveFrom: asOf.Add(-time.Hour)}
	result = EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule},
		Holds: []Hold{hold}, Exceptions: []RetentionException{approved}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "blocked_by_legal_hold" {
		t.Fatalf("approved exception bypassed a legal hold: %#v", result)
	}
}

func TestApprovedExceptionExtendsPurposeRetention(t *testing.T) {
	input, rule, asOf := retentionFixture()
	exception := RetentionException{ID: "approved", Status: "approved",
		RequestedUntil: asOf.AddDate(1, 0, 0)}
	result := EvaluatePolicy(EvaluationContext{Input: input, Rules: []Rule{rule},
		Exceptions: []RetentionException{exception}, AsOf: asOf})
	if result.DeletionEligible || result.Outcome != "retention_period_active" ||
		result.RequiredUntil == nil || !result.RequiredUntil.Equal(exception.RequestedUntil) {
		t.Fatalf("approved exception did not extend the configured period: %#v", result)
	}
}

func TestComputeExpiryClampsCalendarMonthEnd(t *testing.T) {
	start := time.Date(2024, time.January, 31, 12, 30, 0, 0, time.UTC)
	expiry, err := ComputeExpiry(start, 1, "months", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	expected := time.Date(2024, time.February, 29, 12, 30, 0, 0, time.UTC)
	if !expiry.Equal(expected) {
		t.Fatalf("calendar month did not clamp to leap-month end: got %s want %s", expiry, expected)
	}
}

func TestEffectiveDateUsesConfiguredJurisdictionTimezone(t *testing.T) {
	_, rule, _ := retentionFixture()
	rule.Timezone = "America/Los_Angeles"
	rule.EffectiveFrom = time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, time.December, 9, 1, 0, 0, 0, time.UTC)
	effective, valid := ruleEffective(rule, at)
	if !valid || effective {
		t.Fatalf("rule should not be effective until local midnight: effective=%t valid=%t", effective, valid)
	}
	at = time.Date(2026, time.December, 9, 8, 0, 0, 0, time.UTC)
	effective, valid = ruleEffective(rule, at)
	if !valid || !effective {
		t.Fatalf("rule should be effective at local midnight: effective=%t valid=%t", effective, valid)
	}
}

func TestLifecycleEventValidationIsMonotonicAndSingleUseWhereRequired(t *testing.T) {
	created := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	activity := created.Add(24 * time.Hour)
	lifecycle := Lifecycle{RecordCreatedAt: &created, LastActivityAt: &activity}
	now := activity.Add(24 * time.Hour)

	input := LifecycleEventInput{
		OrganisationID: "org", LifecycleID: "lifecycle",
		Action: "last_activity", OccurredAt: activity.Add(time.Hour),
	}
	if err := ValidateLifecycleEvent(input, lifecycle, now); err != nil {
		t.Fatalf("later activity rejected: %v", err)
	}
	input.OccurredAt = activity
	if err := ValidateLifecycleEvent(input, lifecycle, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("non-monotonic activity accepted: %v", err)
	}

	input.Action = "purpose_ended"
	input.OccurredAt = activity.Add(time.Hour)
	if err := ValidateLifecycleEvent(input, lifecycle, now); err != nil {
		t.Fatalf("purpose end after last activity rejected: %v", err)
	}
	input.OccurredAt = activity.Add(-time.Hour)
	if err := ValidateLifecycleEvent(input, lifecycle, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("purpose end before last activity accepted: %v", err)
	}

	lifecycle.PurposeEndedAt = ptrTime(activity.Add(time.Hour))
	input.Action = "last_activity"
	input.OccurredAt = activity.Add(2 * time.Hour)
	if err := ValidateLifecycleEvent(input, lifecycle, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("activity after purpose end accepted: %v", err)
	}
	input.Action = "record_created"
	if err := ValidateLifecycleEvent(input, lifecycle, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("record creation was allowed to be overwritten: %v", err)
	}
}

func TestValidationRequiresSourceForMandatoryRetention(t *testing.T) {
	_, rule, _ := retentionFixture()
	err := ValidateRule(RuleInput{
		PurposeID: rule.PurposeID, JurisdictionCode: rule.JurisdictionCode,
		RetentionAmount: rule.RetentionAmount, RetentionUnit: rule.RetentionUnit,
		ClockStart: rule.ClockStart, Timezone: rule.Timezone, Mandatory: true,
		EffectiveFrom: rule.EffectiveFrom,
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("mandatory rule without source should fail as invalid input, got %v", err)
	}
}

func ptrTime(value time.Time) *time.Time {
	return &value
}
