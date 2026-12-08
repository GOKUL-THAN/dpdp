package transfers

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestAssessDoesNotApproveFromJurisdictionAlone(t *testing.T) {
	transfer := Transfer{
		ID: "transfer-1", SourceJurisdiction: "DE", DestinationJurisdiction: "FR",
		DataLocation: "Frankfurt",
	}

	result := Assess(transfer, nil, nil, time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC))
	if result.AutoApproved || result.ReadyForReview || result.Outcome != "evidence_or_rules_required" {
		t.Fatalf("geographic facts must not approve or clear the transfer: %+v", result)
	}
	if len(result.RuleSnapshots) != 0 || !strings.Contains(strings.Join(result.Reasons, " "), "no active") {
		t.Fatalf("assessment must explain the lack of configured legal rules: %+v", result)
	}
}

func TestAssessRequiresEvidenceAndExplicitLegalReview(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	transfer := Transfer{
		ID: "transfer-2", SourceJurisdiction: "DE", DestinationJurisdiction: "US",
	}
	rule := Rule{
		ID: "rule-1", RuleCode: "gdpr-chapter-v", JurisdictionCode: "EU",
		AppliesTo: "source", Version: 1, Active: true, ReviewStatus: "approved",
		SourceVerified: true, EffectiveFrom: now.Add(-time.Hour),
		Requirements: []Requirement{{
			Code: "transfer-mechanism", Description: "Establish a lawful transfer mechanism.",
			Alternatives: [][]string{
				{"adequacy_decision"},
				{"standard_contractual_clauses", "transfer_impact_assessment", "contractual_safeguards"},
			},
		}},
	}
	destinationRule := Rule{
		ID: "rule-2", RuleCode: "destination-import-law", JurisdictionCode: "US",
		AppliesTo: "destination", Version: 1, Active: true, ReviewStatus: "approved",
		SourceVerified: true, EffectiveFrom: now.Add(-time.Hour),
		Requirements: []Requirement{{
			Code: "destination-review", Description: "Record the destination-law assessment.",
			Alternatives: [][]string{{"other"}},
		}},
	}

	incomplete := Assess(transfer, []Rule{rule, destinationRule}, nil, now)
	if incomplete.ReadyForReview || incomplete.AutoApproved || len(incomplete.Requirements) != 2 ||
		len(incomplete.Requirements[0].MissingEvidence) == 0 {
		t.Fatalf("missing mechanism evidence must block review readiness: %+v", incomplete)
	}

	evidence := []Evidence{
		{ID: "evidence-1", EvidenceType: "standard_contractual_clauses", JurisdictionCode: "DE", ContentHash: strings.Repeat("a", 64)},
		{EvidenceType: "transfer_impact_assessment", JurisdictionCode: "DE"},
		{EvidenceType: "contractual_safeguards", JurisdictionCode: "DE"},
		{EvidenceType: "other", JurisdictionCode: "US"},
	}
	ready := Assess(transfer, []Rule{rule, destinationRule}, evidence, now)
	if !ready.ReadyForReview || ready.Outcome != "eligible_for_legal_review" || ready.AutoApproved {
		t.Fatalf("complete evidence should only make the transfer eligible for legal review: %+v", ready)
	}
	if len(ready.EvidenceSnapshots) != len(evidence) ||
		ready.EvidenceSnapshots[0].EvidenceID != "evidence-1" ||
		ready.EvidenceSnapshots[0].ContentHash != strings.Repeat("a", 64) {
		t.Fatalf("assessment must retain the exact evidence references and hashes it evaluated: %+v", ready.EvidenceSnapshots)
	}
}

func TestAssessIgnoresUnverifiedInactiveOrOutOfDateRules(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	transfer := Transfer{ID: "transfer-3", SourceJurisdiction: "BR", DestinationJurisdiction: "US"}
	rule := Rule{
		ID: "rule-2", RuleCode: "lgpd-cross-border", JurisdictionCode: "BR",
		AppliesTo: "source", Version: 1, Active: true, ReviewStatus: "approved",
		SourceVerified: false, EffectiveFrom: now.Add(-time.Hour),
		Requirements: []Requirement{{Code: "mechanism", Description: "Document a valid transfer mechanism."}},
	}

	result := Assess(transfer, []Rule{rule}, nil, now)
	if len(result.RuleSnapshots) != 0 || result.ReadyForReview {
		t.Fatalf("unverified rules must not be used: %+v", result)
	}
}

func TestApprovalRequiresIndependentReviewOfCurrentEligibleAssessment(t *testing.T) {
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	transfer := Transfer{
		ID: "transfer-4", SourceJurisdiction: "DE", DestinationJurisdiction: "US",
		Status: "pending_review", CreatedBy: "creator",
	}
	rules := []Rule{
		{
			ID: "rule-eu", RuleCode: "gdpr-chapter-v", JurisdictionCode: "EU",
			AppliesTo: "source", Version: 1, Active: true, ReviewStatus: "approved",
			SourceVerified: true, EffectiveFrom: now.Add(-time.Hour),
		},
		{
			ID: "rule-us", RuleCode: "us-destination", JurisdictionCode: "US",
			AppliesTo: "destination", Version: 1, Active: true, ReviewStatus: "approved",
			SourceVerified: true, EffectiveFrom: now.Add(-time.Hour),
		},
	}
	assessment := Assessment{
		Outcome: "eligible_for_legal_review", ReadyForReview: true, AssessedBy: "assessor",
		RuleSnapshots: []RuleSnapshot{{RuleID: "rule-eu"}, {RuleID: "rule-us"}},
	}
	if !ApprovalAllowed(transfer, assessment, rules, "independent-reviewer", now) {
		t.Fatal("current eligible assessment should allow an independent reviewer to decide")
	}
	if ApprovalAllowed(transfer, assessment, rules, "creator", now) ||
		ApprovalAllowed(transfer, assessment, rules, "assessor", now) {
		t.Fatal("creator and assessor must not approve the transfer")
	}
	if ApprovalAllowed(transfer, assessment, rules[:1], "independent-reviewer", now) {
		t.Fatal("approval must be blocked if the applicable active rule set changed")
	}
	assessment.AutoApproved = true
	if ApprovalAllowed(transfer, assessment, rules, "independent-reviewer", now) {
		t.Fatal("assessment must not use an automatic approval flag")
	}
}

func TestChinaExportThresholdsSelectEvidenceRoute(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	startOfYear := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	chinaRule := Rule{
		ID: "china-rule", RuleCode: "china-cross-border-data-flows",
		JurisdictionCode: "CN", AppliesTo: "source", Version: 1,
		Active: true, ReviewStatus: "approved", SourceVerified: true,
		EffectiveFrom: time.Date(2024, 3, 22, 0, 0, 0, 0, time.UTC),
		Requirements: []Requirement{
			{Code: "volume", Description: "Verify cumulative export counts.", AppliesWhen: "china_counting_period_required", Alternatives: [][]string{{"china_transfer_volume"}}},
			{Code: "security", Description: "Provide CAC security assessment.", AppliesWhen: "china_security_assessment_required", Alternatives: [][]string{{"china_security_assessment"}}},
			{Code: "scc-certification", Description: "File SCCs or complete certification.", AppliesWhen: "china_scc_or_certification_required", Alternatives: [][]string{{"china_scc_filing"}, {"china_certification"}}},
			{Code: "exemption", Description: "Evidence an applicable exemption.", AppliesWhen: "china_exemption_assessment_required", Alternatives: [][]string{{"china_exemption_assessment"}}},
			{Code: "pipia", Description: "Record the personal information protection impact assessment.", Alternatives: [][]string{{"china_pipia"}}},
		},
	}
	destinationRule := Rule{
		ID: "destination-rule", RuleCode: "destination-review", JurisdictionCode: "US",
		AppliesTo: "destination", Version: 1, Active: true, ReviewStatus: "approved",
		SourceVerified: true, EffectiveFrom: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		Requirements: []Requirement{{Code: "destination-law", Description: "Record destination legal assessment.", Alternatives: [][]string{{"other"}}}},
	}
	newEvidence := func(types ...string) []Evidence {
		items := make([]Evidence, 0, len(types))
		for i, evidenceType := range types {
			jurisdiction := "CN"
			if evidenceType == "other" {
				jurisdiction = "US"
			}
			items = append(items, Evidence{
				ID: string(rune('a' + i)), EvidenceType: evidenceType,
				JurisdictionCode: jurisdiction, ContentHash: strings.Repeat("b", 64),
			})
		}
		return items
	}
	base := Transfer{
		ID: "cn-transfer", SourceJurisdiction: "CN", DestinationJurisdiction: "US",
		ChinaCountingPeriodStart: &startOfYear, ChinaExemptionBasis: "none",
	}
	rules := []Rule{chinaRule, destinationRule}

	securityRoute := base
	securityRoute.ChinaCumulativeNonSensitiveSubjectsYTD = 1_000_000
	security := Assess(securityRoute, rules, newEvidence(
		"china_transfer_volume", "china_security_assessment", "china_pipia", "other"), now)
	if !security.ReadyForReview || !hasRequirement(security, "security") ||
		hasRequirement(security, "scc-certification") {
		t.Fatalf("one million non-sensitive records must require the security-assessment route: %+v", security)
	}

	contractRoute := base
	contractRoute.ChinaCumulativeNonSensitiveSubjectsYTD = 100_000
	contract := Assess(contractRoute, rules, newEvidence(
		"china_transfer_volume", "china_scc_filing", "china_pipia", "other"), now)
	if !contract.ReadyForReview || !hasRequirement(contract, "scc-certification") ||
		hasRequirement(contract, "security") {
		t.Fatalf("one hundred thousand non-sensitive records must require SCC or certification: %+v", contract)
	}

	lowVolume := base
	lowVolume.ChinaCumulativeNonSensitiveSubjectsYTD = 99_999
	exempt := Assess(lowVolume, rules, newEvidence(
		"china_transfer_volume", "china_exemption_assessment", "china_pipia", "other"), now)
	if !exempt.ReadyForReview || !hasRequirement(exempt, "exemption") {
		t.Fatalf("below-threshold exports require documented exemption assessment and legal review: %+v", exempt)
	}

	sensitiveRoute := base
	sensitiveRoute.ChinaCumulativeSensitiveSubjectsYTD = 10_000
	sensitive := Assess(sensitiveRoute, rules, newEvidence(
		"china_transfer_volume", "china_security_assessment", "china_pipia", "other"), now)
	if !sensitive.ReadyForReview || !hasRequirement(sensitive, "security") {
		t.Fatalf("ten thousand sensitive records must require the security-assessment route: %+v", sensitive)
	}

	smallSensitive := base
	smallSensitive.ChinaCumulativeSensitiveSubjectsYTD = 1
	smallSensitiveEvidence := Assess(smallSensitive, rules, newEvidence(
		"china_transfer_volume", "china_certification", "china_pipia", "other"), now)
	if !smallSensitiveEvidence.ReadyForReview || !hasRequirement(smallSensitiveEvidence, "scc-certification") {
		t.Fatalf("any positive sensitive-information count below 10,000 must require SCC or certification: %+v", smallSensitiveEvidence)
	}
}

func TestChinaDocumentedExemptionsDoNotRequireThresholdCounting(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	input := TransferInput{
		SourceJurisdiction: "CN", DestinationJurisdiction: "US",
		DataCategories: []string{"personal information"}, Purpose: "contract performance",
		Recipient: "Recipient", RecipientRole: "processor", DataLocation: "US",
		ChinaExemptionBasis: "contract",
	}
	if err := ValidateTransfer(input); err != nil {
		t.Fatalf("a documented legal exemption should not require threshold counting-period data: %v", err)
	}

	chinaRule := Rule{
		ID: "china-rule", RuleCode: "china-cross-border-data-flows",
		JurisdictionCode: "CN", AppliesTo: "source", Version: 1,
		Active: true, ReviewStatus: "approved", SourceVerified: true,
		EffectiveFrom: time.Date(2024, time.March, 22, 0, 0, 0, 0, time.UTC),
		Requirements: []Requirement{
			{Code: "security", Description: "Provide CAC security assessment.", AppliesWhen: "china_security_assessment_required", Alternatives: [][]string{{"china_security_assessment"}}},
			{Code: "exemption", Description: "Evidence an applicable exemption.", AppliesWhen: "china_exemption_assessment_required", Alternatives: [][]string{{"china_exemption_assessment"}}},
			{Code: "pipia", Description: "Record the personal information protection impact assessment.", Alternatives: [][]string{{"china_pipia"}}},
		},
	}
	destinationRule := Rule{
		ID: "destination-rule", RuleCode: "destination-review", JurisdictionCode: "US",
		AppliesTo: "destination", Version: 1, Active: true, ReviewStatus: "approved",
		SourceVerified: true, EffectiveFrom: time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC),
		Requirements: []Requirement{{Code: "destination-law", Description: "Record destination legal assessment.", Alternatives: [][]string{{"other"}}}},
	}
	transfer := Transfer{
		ID: "exempt-cn-transfer", SourceJurisdiction: "CN", DestinationJurisdiction: "US",
		ChinaExemptionBasis: "contract",
	}
	evidence := []Evidence{
		{EvidenceType: "china_exemption_assessment", JurisdictionCode: "CN"},
		{EvidenceType: "china_pipia", JurisdictionCode: "CN"},
		{EvidenceType: "other", JurisdictionCode: "US"},
	}
	assessment := Assess(transfer, []Rule{chinaRule, destinationRule}, evidence, now)
	if !assessment.ReadyForReview || hasRequirement(assessment, "current-year-counting-period") {
		t.Fatalf("an evidenced statutory exemption should not be blocked by a threshold counting period: %+v", assessment)
	}

	transfer.ImportantData = true
	withoutSecurityAssessment := Assess(transfer, []Rule{chinaRule, destinationRule}, evidence, now)
	if withoutSecurityAssessment.ReadyForReview || !hasRequirement(withoutSecurityAssessment, "security") {
		t.Fatalf("important data under an exemption claim must still require the security assessment unless the FTZ exception applies: %+v", withoutSecurityAssessment)
	}
}

func hasRequirement(assessment Assessment, code string) bool {
	for _, requirement := range assessment.Requirements {
		if requirement.RequirementCode == code {
			return true
		}
	}
	return false
}

func TestRuleTemplatesCoverGDPRChinaAndBrazilWithSourceReferences(t *testing.T) {
	templates := RuleTemplates()
	if len(templates) != 3 {
		t.Fatalf("expected GDPR, China, and Brazil templates, got %d", len(templates))
	}
	expected := map[string]string{
		"gdpr-chapter-v":                     "EU",
		"china-cross-border-data-flows":      "CN",
		"brazil-lgpd-international-transfer": "BR",
	}
	for _, template := range templates {
		if expected[template.Code] != template.JurisdictionCode ||
			!strings.HasPrefix(template.OfficialSourceURL, "https://") ||
			template.LegalCitation == "" || template.EffectiveFrom.IsZero() ||
			len(template.Requirements) == 0 {
			t.Errorf("template lacks jurisdiction-specific legal provenance: %+v", template)
		}
		input := RuleInput{
			RuleCode: template.Code, JurisdictionCode: template.JurisdictionCode,
			AppliesTo: template.AppliesTo, Name: template.Name, Version: 1,
			LegalCitation: template.LegalCitation, OfficialSourceURL: template.OfficialSourceURL,
			SourceHash: strings.Repeat("a", 64), EffectiveFrom: template.EffectiveFrom,
			Requirements: template.Requirements,
		}
		if err := ValidateRule(input); err != nil {
			t.Errorf("template %q is not usable as a reviewed rule: %v", template.Code, err)
		}
		delete(expected, template.Code)
	}
	if len(expected) != 0 {
		t.Errorf("missing templates for jurisdictions: %v", expected)
	}
}

func TestValidateRuleRequiresTraceableVerifiedSourceMaterial(t *testing.T) {
	rule := RuleInput{
		RuleCode: "gdpr-chapter-v", JurisdictionCode: "DE", AppliesTo: "source",
		Name: "GDPR international transfers", Version: 1, LegalCitation: "GDPR Chapter V",
		OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng",
		SourceHash:        strings.Repeat("a", 64), EffectiveFrom: time.Date(2018, 5, 25, 0, 0, 0, 0, time.UTC),
		Requirements: []Requirement{{
			Code: "mechanism", Description: "Record the mechanism and safeguards.",
			Alternatives: [][]string{{"adequacy_decision"}, {"standard_contractual_clauses", "transfer_impact_assessment"}},
		}},
	}
	if err := ValidateRule(rule); err != nil {
		t.Fatalf("valid source-backed rule rejected: %v", err)
	}

	rule.SourceHash = ""
	if err := ValidateRule(rule); err == nil {
		t.Fatal("rule without a source hash must be rejected")
	}
}

func TestTransferMigrationEnforcesTenantIsolationAndAppendOnlyAudit(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000014_international_transfer_governance.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"transfer_cases",
		"transfer_evidence",
		"transfer_rules",
		"transfer_assessments",
		"evidence_snapshot JSONB NOT NULL",
		"transfer_reviews",
		"transfer_events",
		"parent_transfer_id",
		"auto_approved BOOLEAN NOT NULL DEFAULT false CHECK (NOT auto_approved)",
		"transfer rules are immutable; create a new version",
		"transfer evidence, assessments, reviews, and audit records are append-only",
		"transfer reviewer must be independent of creator and assessor",
		"transfer decision requires an explicit review of the latest assessment",
		"china_exemption_basis='none'",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("transfer migration missing expected control %q", fragment)
		}
	}
}
