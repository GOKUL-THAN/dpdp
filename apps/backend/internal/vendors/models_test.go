package vendors

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestRiskScoreUsesFixedProfileAndQuestionWeights(t *testing.T) {
	profile := RiskProfile{
		DataSensitivity: "special_category", DataVolume: "very_high",
		SystemCriticality: "critical", AccessLevel: "privileged",
		InternationalTransfer: true, SubprocessorCount: 6,
	}
	answers := make([]QuestionnaireAnswer, 0, len(Questionnaire()))
	for _, question := range Questionnaire() {
		answers = append(answers, QuestionnaireAnswer{Code: question.Code, Response: "yes"})
	}
	result, err := ValidateAssessment(AssessmentInput{
		OrganisationID: "00000000-0000-4000-8000-000000000002",
		VendorID:       "00000000-0000-4000-8000-000000000001",
		RiskProfile:    profile, Answers: answers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.InherentScore != 100 || result.ControlMaturity != 100 ||
		result.ResidualScore != 65 || result.RiskLevel != "high" ||
		result.ReassessmentIntervalDays != 365 {
		t.Fatalf("unexpected fixed risk score: %+v", result)
	}

	answers[0].Response = "no"
	reduced := profile
	reduced.DataSensitivity = "personal"
	lower, err := ValidateAssessment(AssessmentInput{
		OrganisationID: "00000000-0000-4000-8000-000000000002",
		VendorID:       "00000000-0000-4000-8000-000000000001",
		RiskProfile:    reduced, Answers: answers,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lower.ResidualScore >= result.ResidualScore {
		t.Fatalf("lower exposure should produce a lower residual score: high=%d lower=%d", result.ResidualScore, lower.ResidualScore)
	}
}

func TestAssessmentRequiresCompleteApplicableQuestionnaire(t *testing.T) {
	profile := RiskProfile{
		DataSensitivity: "personal", DataVolume: "medium",
		SystemCriticality: "medium", AccessLevel: "standard",
		InternationalTransfer: false,
	}
	answers := make([]QuestionnaireAnswer, 0, len(Questionnaire()))
	for _, question := range Questionnaire() {
		answers = append(answers, QuestionnaireAnswer{Code: question.Code, Response: "yes"})
	}
	input := AssessmentInput{
		OrganisationID: "00000000-0000-4000-8000-000000000002",
		VendorID:       "00000000-0000-4000-8000-000000000001",
		RiskProfile:    profile,
		Answers:        answers,
	}
	incomplete := input
	incomplete.Answers = answers[:len(answers)-1]
	if _, err := ValidateAssessment(incomplete); err == nil {
		t.Fatal("an incomplete questionnaire must not produce a score")
	}

	for i := range answers {
		if answers[i].Code == "transfer_safeguards" {
			answers[i].Response = "not_applicable"
		}
	}
	input.Answers = answers
	if _, err := ValidateAssessment(input); err != nil {
		t.Fatalf("transfer controls may be marked not applicable when no transfer occurs: %v", err)
	}

	profile.InternationalTransfer = true
	input.RiskProfile = profile
	if _, err := ValidateAssessment(input); err == nil {
		t.Fatal("transfer safeguards cannot be marked not applicable when international transfers occur")
	}
}

func TestVendorInputsRejectInvalidJurisdictionAndEvidenceReferences(t *testing.T) {
	vendor := VendorInput{
		OrganisationID: "00000000-0000-4000-8000-000000000001",
		Name:           "Example", LegalName: "Example Inc.", CountryCode: "US",
		Role: "processor", ServiceDescription: "Cloud processing",
		ProcessingJurisdictions: []string{"US", "US"},
	}
	if ValidateVendor(vendor) == nil {
		t.Fatal("duplicate processing jurisdictions must be rejected")
	}
	if ValidateEvidence(EvidenceInput{
		OrganisationID: "00000000-0000-4000-8000-000000000002",
		VendorID:       "00000000-0000-4000-8000-000000000001",
		EvidenceType:   "certification", Title: "ISO certificate",
		Reference: "evidence-store://iso", ContentHash: strings.Repeat("x", 64),
	}) == nil {
		t.Fatal("evidence must include a valid SHA-256 hash")
	}
}

func TestVendorAccessExpiryMustBeFutureDated(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	access := VendorAccessInput{
		OrganisationID: "00000000-0000-4000-8000-000000000002",
		VendorID:       "00000000-0000-4000-8000-000000000001",
		SystemName:     "production", Principal: "vendor-user",
		AccessScope: "read only", AccessLevel: "read_only",
		TicketReference: "SEC-123", ExpiresAt: now.Add(time.Hour),
	}
	if err := ValidateAccess(access, now); err != nil {
		t.Fatal(err)
	}
	access.ExpiresAt = now
	if ValidateAccess(access, now) == nil {
		t.Fatal("vendor access must expire in the future")
	}
	access.ExpiresAt = now.AddDate(2, 0, 1)
	if ValidateAccess(access, now) == nil {
		t.Fatal("vendor access must not be granted beyond the two-year review window")
	}
}

func TestVendorMappingRequiresTypedProcessingActivityReferences(t *testing.T) {
	mapping := MappingInput{
		OrganisationID: "00000000-0000-4000-8000-000000000002",
		VendorID:       "00000000-0000-4000-8000-000000000001",
		TargetType:     "processing_activity", TargetID: "00000000-0000-4000-8000-000000000003",
		Relationship: "processes",
	}
	if ValidateMapping(mapping) == nil {
		t.Fatal("processing-activity mapping must bind both its notice and data asset")
	}
	mapping.RelatedAssetID = "00000000-0000-4000-8000-000000000004"
	if err := ValidateMapping(mapping); err != nil {
		t.Fatalf("complete processing-activity mapping rejected: %v", err)
	}
}

func TestVendorMigrationEnforcesTenantScopeAndReviewAudit(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000015_third_party_privacy_risk.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"CREATE TABLE vendors",
		"CREATE TABLE vendor_relationships",
		"CREATE TABLE vendor_contracts",
		"CREATE TABLE vendor_assessments",
		"CREATE TABLE vendor_evidence",
		"CREATE TABLE vendor_access",
		"CREATE TABLE vendor_remediations",
		"privacy_notice_processing_activities",
		"REFERENCES transfer_cases",
		"vendor_review_guard",
		"vendor_initial_state_guard",
		"vendor_status_guard",
		"vendor_assessment_guard",
		"vendor_contract_terms_guard",
		"protect_vendor_contract_terms",
		"vendor_events_immutable",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("vendor migration missing expected control %q", fragment)
		}
	}
}
