package impact

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestApplicabilityScreeningIsConditionBased(t *testing.T) {
	profile := ProcessingProfile{
		Jurisdictions:  []string{"EU", "IN", "CN", "BR"},
		DataCategories: []string{"account data"}, DataSensitivity: "personal",
		Scale: "medium", PersonalData: true, SDFDesignationKnown: true,
		ControllerRoleKnown: true, IsController: true, ApplicabilityScreeningComplete: true,
	}
	results := AssessApplicability(profile, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC))
	if len(results) != 4 {
		t.Fatalf("expected one applicability result per jurisdiction, got %d", len(results))
	}
	for _, result := range results {
		if result.Recommendation != "not_indicated" {
			t.Errorf("%s should not imply a mandatory assessment without a trigger: %+v", result.JurisdictionCode, result)
		}
	}

	profile.AutomatedSignificantDecisions = true
	profile.SignificantDataFiduciary = true
	profile.CrossBorderTransfer = true
	profile.ANPDDPIARequested = true
	results = AssessApplicability(profile, time.Now())
	for _, result := range results {
		if result.Recommendation != "legal_review_required" {
			t.Errorf("%s trigger should request legal review: %+v", result.JurisdictionCode, result)
		}
	}
}

func TestApplicabilityNeedsFactsInsteadOfAssumingNotRequired(t *testing.T) {
	results := AssessApplicability(ProcessingProfile{
		Jurisdictions:  []string{"EU", "IN", "CN", "BR"},
		DataCategories: []string{"unknown"}, DataSensitivity: "unknown", Scale: "unknown",
	}, time.Now())
	for _, result := range results {
		if result.Recommendation != "insufficient_facts" {
			t.Errorf("%s should require more facts, got %q", result.JurisdictionCode, result.Recommendation)
		}
	}
}

func TestRiskScoreAndTreatmentValidation(t *testing.T) {
	if got := RiskScore(4, 5); got != 80 || RiskLevel(got) != "critical" {
		t.Fatalf("unexpected risk score %d / %s", got, RiskLevel(got))
	}
	input := RiskInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		AssessmentID:   "00000000-0000-4000-8000-000000000002",
		Title:          "Unintended disclosure", Category: "confidentiality",
		Description: "Data may be disclosed to an unauthorised recipient.",
		Likelihood:  4, Impact: 5, ResidualLikelihood: 2, ResidualImpact: 3,
		MitigationPlan: "Restrict access and test exports.", Treatment: "mitigate",
		OwnerSubject: "privacy-owner",
	}
	if err := ValidateRisk(input); err != nil {
		t.Fatalf("valid risk rejected: %v", err)
	}
	input.ResidualLikelihood = 5
	if ValidateRisk(input) == nil {
		t.Fatal("residual likelihood must not exceed inherent likelihood")
	}
}

func TestTemplatesCarrySourcesAndConditionalApplicability(t *testing.T) {
	templates := Templates()
	found := map[string]bool{}
	for _, template := range templates {
		found[template.Code] = true
		if template.AssessmentType == "dpia" &&
			(template.JurisdictionCode == "" || !strings.HasPrefix(template.OfficialSourceURL, "https://") ||
				template.LegalCitation == "" || len(template.Applicability) == 0) {
			t.Errorf("jurisdiction DPIA template lacks legal scope and provenance: %+v", template)
		}
	}
	for _, code := range []string{"global-pia", "eu-gdpr-dpia", "india-dpdp-sdf", "china-pipl-pipia", "brazil-lgpd-impact-report"} {
		if !found[code] {
			t.Errorf("missing template %q", code)
		}
	}
}

func TestAssessmentInputRequiresPairedTransferReferences(t *testing.T) {
	input := AssessmentInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		Title:          "Customer processing review",
		AssessmentType: "pia",
		Profile: ProcessingProfile{
			Jurisdictions: []string{"US"}, DataCategories: []string{"account data"},
			DataSensitivity: "personal", Scale: "small", CrossBorderTransfer: true,
		},
		ReassessmentDays: 365, TransferID: "00000000-0000-4000-8000-000000000002",
	}
	if ValidateAssessment(input) == nil {
		t.Fatal("a transfer link must include its assessment snapshot")
	}
	input.TransferAssessmentID = "00000000-0000-4000-8000-000000000003"
	if err := ValidateAssessment(input); err != nil {
		t.Fatalf("paired transfer references rejected: %v", err)
	}
}

func TestImpactMigrationEnforcesTenantIsolationReviewAndAudit(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000016_privacy_impact_assessments.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"CREATE TABLE impact_assessments",
		"CREATE TABLE impact_risks",
		"CREATE TABLE impact_risk_actions",
		"CREATE TABLE impact_controls",
		"CREATE TABLE impact_evidence",
		"CREATE TABLE impact_reviews",
		"CREATE TABLE impact_events",
		"linked transfer impact assessment does not match the transfer",
		"independent review record",
		"approved impact risks require an audited treatment action",
		"NEW.title IS DISTINCT FROM OLD.title",
		"residual_score=residual_likelihood*residual_impact*4",
		"status<>'closed'",
		"impact evidence, reviews, and events are append-only",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("impact assessment migration missing required control %q", fragment)
		}
	}
}
