package incidents

import (
	"testing"
	"time"
)

func TestComputeDeadlineSeparatesFixedAndWithoutDelayRules(t *testing.T) {
	trigger := time.Date(2026, 3, 10, 10, 15, 0, 0, time.FixedZone("UTC+5:30", 5*60*60+30*60))

	deadline, err := ComputeDeadline(trigger, "fixed", 72, "hours", "Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	want := trigger.Add(72 * time.Hour)
	if deadline == nil || !deadline.Equal(want) {
		t.Fatalf("fixed deadline = %v, want %v", deadline, want)
	}

	deadline, err = ComputeDeadline(trigger, "without_delay", 0, "", "Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	if deadline != nil {
		t.Fatalf("without-delay rule got numeric deadline %v", deadline)
	}
}

func TestComputeDeadlineRequiresExplicitTriggerAndValidRule(t *testing.T) {
	trigger := time.Date(2026, 3, 10, 10, 15, 0, 0, time.UTC)
	tests := []struct {
		name   string
		start  time.Time
		kind   string
		amount int
		unit   string
	}{
		{"missing trigger", time.Time{}, "fixed", 72, "hours"},
		{"missing duration", trigger, "fixed", 0, "hours"},
		{"unknown unit", trigger, "fixed", 1, "weeks"},
		{"invalid no-delay duration", trigger, "without_delay", 72, "hours"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ComputeDeadline(test.start, test.kind, test.amount, test.unit, "UTC"); err == nil {
				t.Fatal("expected invalid deadline rule to fail")
			}
		})
	}
}

func TestCalendarDayDeadlineUsesRuleTimezoneAcrossDST(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	trigger := time.Date(2026, time.March, 7, 12, 0, 0, 0, location)
	deadline, err := ComputeDeadline(trigger, "fixed", 1, "calendar_days", location.String())
	if err != nil {
		t.Fatal(err)
	}
	localDeadline := deadline.In(location)
	if localDeadline.Year() != 2026 || localDeadline.Month() != time.March ||
		localDeadline.Day() != 8 || localDeadline.Hour() != 12 {
		t.Fatalf("calendar-day deadline = %v, want 2026-03-08 12:00 America/New_York", localDeadline)
	}
	if elapsed := deadline.Sub(trigger); elapsed != 23*time.Hour {
		t.Fatalf("calendar-day deadline elapsed %s, want 23 hours across DST", elapsed)
	}
}

func TestValidateRuleRequiresSourceHashAndExactTrigger(t *testing.T) {
	effective := time.Date(2018, 5, 25, 0, 0, 0, 0, time.UTC)
	input := RuleInput{
		OrganisationID: "org", JurisdictionCode: "EU", RecipientClass: "supervisory_authority",
		LegalCitation: "Regulation (EU) 2016/679, Article 33", OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj",
		SourceHash: "eabc7d05e013144615d78ddc0e8b9c9aac1920e814f4fad38ce6560951f5aa08",
		Version:    1, TriggerEventType: "awareness_established", DeadlineKind: "fixed",
		DeadlineAmount: 72, DeadlineUnit: "hours", EffectiveTimezone: "UTC", Applicability: "risk",
		EffectiveFrom: &effective,
	}
	if err := ValidateRule(input); err != nil {
		t.Fatalf("valid source-backed rule rejected: %v", err)
	}

	input.SourceHash = ""
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule without a publication hash was accepted")
	}
	input.SourceHash = "eabc7d05e013144615d78ddc0e8b9c9aac1920e814f4fad38ce6560951f5aa08"
	input.TriggerEventType = "incident_created"
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule with unsupported trigger was accepted")
	}
	input.TriggerEventType = "awareness_established"
	input.EffectiveTimezone = "Invalid/Timezone"
	if err := ValidateRule(input); err == nil {
		t.Fatal("rule with an invalid IANA timezone was accepted")
	}
}

func TestWithoutDelayRuleCannotClaimNumericDeadline(t *testing.T) {
	input := RuleInput{
		OrganisationID: "org", JurisdictionCode: "IN", RecipientClass: "affected_individuals",
		LegalCitation:     "Digital Personal Data Protection Rules, 2025, Rule 7",
		OfficialSourceURL: "https://egazette.gov.in/WriteReadData/2025/267650.pdf",
		SourceHash:        "eabc7d05e013144615d78ddc0e8b9c9aac1920e814f4fad38ce6560951f5aa08",
		Version:           1, TriggerEventType: "awareness_established", DeadlineKind: "without_delay",
		EffectiveTimezone: "Asia/Kolkata",
		Applicability:     "confirmed_breach", ExtensionAllowed: false,
	}
	if err := ValidateRule(input); err != nil {
		t.Fatalf("valid non-numeric rule rejected: %v", err)
	}
	input.DeadlineAmount, input.DeadlineUnit = 72, "hours"
	if err := ValidateRule(input); err == nil {
		t.Fatal("without-delay rule was allowed to claim a numeric deadline")
	}
}

func TestValidateWorkflowActionRequiresEventTimeAndAssessmentBasis(t *testing.T) {
	action := WorkflowAction{IncidentID: "incident", Action: "establish_awareness", Note: "SOC confirmed"}
	if err := ValidateWorkflowAction(action); err == nil {
		t.Fatal("awareness event without an explicit occurrence time was accepted")
	}
	action.OccurredAt = time.Now().UTC()
	if err := ValidateWorkflowAction(action); err != nil {
		t.Fatalf("valid awareness event rejected: %v", err)
	}
}

func TestNotificationRuleTemplatesUseJurisdictionSpecificTriggersAndDeadlines(t *testing.T) {
	templates := NotificationRuleTemplates()
	byCode := make(map[string]RuleTemplate, len(templates))
	for _, template := range templates {
		byCode[template.Code] = template
		if !template.ReviewRequired || template.ActivationAllowed {
			t.Errorf("template %q must require review and remain inactive", template.Code)
		}
	}

	gdprAuthority := byCode["gdpr_supervisory_authority"]
	if gdprAuthority.TriggerEventType != "awareness_established" ||
		gdprAuthority.DeadlineKind != "fixed" ||
		gdprAuthority.DeadlineAmount != 72 || gdprAuthority.DeadlineUnit != "hours" ||
		gdprAuthority.Applicability != "risk" {
		t.Fatalf("GDPR supervisory-authority rule does not reflect Article 33: %+v", gdprAuthority)
	}
	gdprIndividuals := byCode["gdpr_affected_individuals"]
	if gdprIndividuals.TriggerEventType != "awareness_established" ||
		gdprIndividuals.DeadlineKind != "without_delay" ||
		gdprIndividuals.Applicability != "high_risk" {
		t.Fatalf("GDPR affected-individual rule does not reflect Article 34: %+v", gdprIndividuals)
	}

	indiaEffective := time.Date(2027, time.May, 14, 0, 0, 0, 0, time.UTC)
	for _, code := range []string{
		"india_rule_7_affected_principals",
		"india_rule_7_board_initial",
		"india_rule_7_board_details",
	} {
		template, ok := byCode[code]
		if !ok {
			t.Fatalf("India DPDP Rule 7 template %q is missing", code)
		}
		if template.EffectiveFrom == nil || !template.EffectiveFrom.Equal(indiaEffective) {
			t.Errorf("India template %q effective date = %v, want %v", code, template.EffectiveFrom, indiaEffective)
		}
		if template.SourceHash != "" {
			t.Errorf("India template %q must not claim an unverified source hash", code)
		}
	}
	if got := byCode["india_rule_7_affected_principals"]; got.DeadlineKind != "without_delay" ||
		got.TriggerEventType != "awareness_established" {
		t.Errorf("India affected-principal rule must be without delay from awareness: %+v", got)
	}
	if got := byCode["india_rule_7_board_initial"]; got.DeadlineKind != "without_delay" ||
		got.TriggerEventType != "awareness_established" {
		t.Errorf("India Board initial notice must be without delay from awareness: %+v", got)
	}
	if got := byCode["india_rule_7_board_details"]; got.DeadlineKind != "fixed" ||
		got.DeadlineAmount != 72 || got.DeadlineUnit != "hours" ||
		!got.ExtensionAllowed || got.TriggerEventType != "awareness_established" {
		t.Errorf("India Board detailed notice rule is incorrect: %+v", got)
	}
}
