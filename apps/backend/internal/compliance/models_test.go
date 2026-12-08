package compliance

import (
	"strings"
	"testing"
	"time"
)

func TestFrameworkCatalogIncludesRequestedStandardsAndIsExtensible(t *testing.T) {
	frameworks := Frameworks()
	seen := make(map[string]bool, len(frameworks))
	for _, framework := range frameworks {
		seen[framework.Code] = true
	}
	for _, code := range []string{"GDPR", "DPDP", "CCPA_CPRA", "LGPD"} {
		if !seen[code] {
			t.Errorf("framework catalog is missing %q", code)
		}
	}
	if err := ValidateAssessment(AssessmentInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		FrameworkCode:  "NIST_PRIVACY",
	}); err != nil {
		t.Fatalf("additional framework code must be supported: %v", err)
	}
}

func TestObligationsRequireVerifiableSourcesAndEffectiveDates(t *testing.T) {
	input := ObligationInput{
		OrganisationID:   "00000000-0000-4000-8000-000000000001",
		FrameworkCode:    "GDPR",
		JurisdictionCode: "EU",
		Code:             "GDPR_5_1_F",
		Title:            "Integrity and confidentiality",
		Requirement:      "Implement appropriate technical and organisational security measures.",
		SourceCitation:   "GDPR Article 5(1)(f)",
		SourceURL:        "https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng",
		EffectiveFrom:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := ValidateObligation(input); err != nil {
		t.Fatalf("valid source-cited obligation rejected: %v", err)
	}
	input.SourceURL = "http://example.test/law"
	if err := ValidateObligation(input); err == nil {
		t.Fatal("obligation source must use HTTPS")
	}
}

func TestControlAssessmentRequiresVerifiedEvidenceAndDoesNotUsePercentages(t *testing.T) {
	item := ObligationResult{
		Code: "GDPR_5_1_F",
		Controls: []ControlEvidenceResult{{
			ControlID: "control-1", ControlCode: "SEC_01",
			ImplementationStatus: "implemented",
			EvidenceRequirements: []string{"access_review"},
		}},
	}
	result := classifyObligation(item)
	if result.Status != "insufficient_evidence" {
		t.Fatalf("self-reported implementation without evidence must not be supported: %q", result.Status)
	}

	item.Controls[0].VerifiedEvidence = []VerifiedEvidenceReference{{
		RequirementCode: "access_review", EvidenceID: "evidence-1",
	}}
	result = classifyObligation(item)
	if result.Status != "supported" {
		t.Fatalf("verified evidence for all requirements should support the control: %q", result.Status)
	}

	item.Controls[0].ImplementationStatus = "ineffective"
	item.Controls[0].VerifiedEvidence = nil
	result = classifyObligation(item)
	if result.Status != "gap" || len(result.Reasons) != 1 {
		t.Fatalf("known implementation gap should be reported without a false evidence-missing claim: %#v", result)
	}
	if strings.Contains(strings.Join(result.Reasons, " "), "percentage") {
		t.Fatal("assessment reasons must not imply percentage-based compliance")
	}
}

func TestEvidenceReferenceRejectsCredentialBearingURLs(t *testing.T) {
	input := EvidenceInput{
		OrganisationID:  "00000000-0000-4000-8000-000000000001",
		ControlID:       "00000000-0000-4000-8000-000000000002",
		RequirementCode: "access_review",
		SourceReference: "https://evidence.example.test/reviews/2026",
		ContentHash:     strings.Repeat("a", 64),
	}
	if err := ValidateEvidence(input); err != nil {
		t.Fatalf("valid evidence reference rejected: %v", err)
	}
	input.SourceReference = "https://user:password@evidence.example.test/reviews/2026"
	if err := ValidateEvidence(input); err == nil {
		t.Fatal("evidence references must not embed credentials")
	}
	input.SourceReference = "https://evidence.example.test/reviews?token=secret"
	if err := ValidateEvidence(input); err == nil {
		t.Fatal("evidence references must not embed query credentials")
	}
}
