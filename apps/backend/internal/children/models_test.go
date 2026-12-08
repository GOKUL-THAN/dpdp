package children

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testPolicy() Policy {
	return Policy{
		ID: "policy-1", JurisdictionCode: "DE", Version: 1,
		MinimumDigitalConsentAge: 16, ChildAgeThreshold: 18,
		AgeAssuranceRequired: true, GuardianConsentRequired: true,
		RequireVerifiedGuardian: true, ProhibitBehavioralTracking: true,
		ProhibitBehavioralMonitoring: true, ProhibitTargetedAdvertising: true,
		EffectiveFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Status:        "active",
	}
}

func testEvaluationInput() EvaluationInput {
	return EvaluationInput{
		OrganisationID:   "00000000-0000-4000-8000-000000000001",
		SubjectRef:       "00000000-0000-4000-8000-000000000002",
		JurisdictionCode: "DE", PurposeCode: "service_access",
	}
}

func testAgeAssessment(band string) AgeAssessment {
	return AgeAssessment{
		ID: "assessment-1", PolicyID: "policy-1",
		MinimumDigitalConsentAge: 16, ChildAgeThreshold: 18,
		AgeBand: band, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestEvaluateRequiresAgeAssuranceAndVerifiedGuardianConsent(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	profile := testPolicy()
	input := testEvaluationInput()

	result := Evaluate(profile, input, AgeAssessment{}, false, false, now)
	if result.Decision != "age_assurance_required" {
		t.Fatalf("unknown age decision = %q", result.Decision)
	}

	age := testAgeAssessment("under_guardian_consent_age")
	result = Evaluate(profile, input, age, false, false, now)
	if result.Decision != "guardian_verification_required" {
		t.Fatalf("unverified guardian decision = %q", result.Decision)
	}

	result = Evaluate(profile, input, age, true, false, now)
	if result.Decision != "guardian_consent_required" {
		t.Fatalf("missing guardian consent decision = %q", result.Decision)
	}

	result = Evaluate(profile, input, age, true, true, now)
	if result.Decision != "allow" || !result.GuardianConsent {
		t.Fatalf("verified consent decision = %#v", result)
	}
}

func TestEvaluateAppliesJurisdictionSpecificAdvertisingAndTrackingRestrictions(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	profile := testPolicy()
	input := testEvaluationInput()
	age := testAgeAssessment("under_guardian_consent_age")
	activities := []struct {
		name string
		set  func(*EvaluationInput)
	}{
		{"behavioral tracking", func(input *EvaluationInput) { input.BehavioralTracking = true }},
		{"behavioral monitoring", func(input *EvaluationInput) { input.BehavioralMonitoring = true }},
		{"targeted advertising", func(input *EvaluationInput) { input.TargetedAdvertising = true }},
	}
	for _, activity := range activities {
		t.Run(activity.name, func(t *testing.T) {
			evaluation := input
			activity.set(&evaluation)
			result := Evaluate(profile, evaluation, age, true, true, now)
			if result.Decision != "prohibited" {
				t.Fatalf("restricted processing decision = %q", result.Decision)
			}
		})
	}
	midTeen := testAgeAssessment("child_above_guardian_consent_age")
	input.TargetedAdvertising = true
	result := Evaluate(profile, input, midTeen, true, false, now)
	if result.Decision != "prohibited" {
		t.Fatalf("adolescent child should remain protected from targeted ads: %q", result.Decision)
	}
}

func TestEvaluateScopesConsentRuleAndRequiresActivePolicy(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	profile := testPolicy()
	profile.GuardianConsentDirectOfferOnly = true
	profile.GuardianConsentOnlyForConsentBasis = true
	input := testEvaluationInput()
	age := testAgeAssessment("under_guardian_consent_age")
	result := Evaluate(profile, input, age, false, false, now)
	if result.Decision != "allow" {
		t.Fatalf("consent rule applied outside its scope: %q", result.Decision)
	}
	input.DirectOfferToChild = true
	result = Evaluate(profile, input, age, false, false, now)
	if result.Decision != "allow" {
		t.Fatalf("consent-basis restriction applied to non-consent processing: %q", result.Decision)
	}
	input.ConsentIsLegalBasis = true
	result = Evaluate(profile, input, age, false, false, now)
	if result.Decision != "guardian_verification_required" {
		t.Fatalf("consent legal basis decision = %q", result.Decision)
	}

	profile.Status = "draft"
	result = Evaluate(profile, input, age, true, true, now)
	if result.Decision != "legal_review_required" {
		t.Fatalf("unapproved policy decision = %q", result.Decision)
	}
}

func TestPolicyAndReferenceValidationMinimizeIdentityData(t *testing.T) {
	now := time.Now().UTC()
	input := PolicyInput{
		OrganisationID:   "00000000-0000-4000-8000-000000000001",
		JurisdictionCode: "DE", MinimumDigitalConsentAge: 16, ChildAgeThreshold: 18,
		AgeAssuranceRequired:    true,
		GuardianConsentRequired: true, GuardianConsentDirectOfferOnly: true,
		GuardianConsentOnlyForConsentBasis: true, RequireVerifiedGuardian: true,
		EffectiveFrom: now, OfficialSourceURL: "https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng",
		LegalCitation: "GDPR Article 8, as amended by national law",
	}
	if err := ValidatePolicy(input); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
	if err := ValidateAgeAssuranceRequest(AgeAssuranceInput{
		SubjectRef: "parent@example.test", JurisdictionCode: "DE", Assertion: "opaque-token",
	}); err == nil {
		t.Fatal("email addresses must not be accepted as subject references")
	}
	if err := ValidateAgeAssuranceResult(AgeAssuranceResult{
		AgeBand: "18", Provider: "provider", Method: "document",
		EvidenceHash: strings.Repeat("a", 64), ExpiresAt: now.Add(time.Hour),
	}, 18, 18, now); err == nil {
		t.Fatal("provider must return threshold-relative band, not an exact age")
	}
}

func TestAgeBandsRespectSeparateConsentAndChildThresholds(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	base := AgeAssuranceResult{
		Provider: "provider", Method: "privacy_token",
		EvidenceHash: strings.Repeat("a", 64), ExpiresAt: now.Add(time.Hour),
	}
	for _, band := range []string{
		"under_guardian_consent_age",
		"child_above_guardian_consent_age",
		"at_or_above_child_age",
	} {
		result := base
		result.AgeBand = band
		if err := ValidateAgeAssuranceResult(result, 16, 18, now); err != nil {
			t.Errorf("valid band %q rejected for distinct thresholds: %v", band, err)
		}
	}
	base.AgeBand = "child_above_guardian_consent_age"
	if err := ValidateAgeAssuranceResult(base, 18, 18, now); err == nil {
		t.Fatal("age band above the consent threshold must be rejected when thresholds are equal")
	}
	impossibleBand := testAgeAssessment("child_above_guardian_consent_age")
	impossibleBand.ChildAgeThreshold = impossibleBand.MinimumDigitalConsentAge
	if result := Evaluate(testPolicy(), testEvaluationInput(),
		impossibleBand, false, false, now); result.Decision != "age_assurance_required" {
		t.Fatalf("impossible age band must fail closed, got %q", result.Decision)
	}
}

func TestHTTPAgeAssurerSendsOnlyEphemeralAssertionAndThreshold(t *testing.T) {
	requestBody := make(map[string]any)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer 01234567890123456789012345678901" {
			t.Errorf("missing connector authorization")
		}
		if r.Method != http.MethodPost || r.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("unexpected request controls: %s %s", r.Method, r.Header.Get("Cache-Control"))
		}
		if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(AgeAssuranceResult{
			AgeBand: "under_guardian_consent_age", Provider: "age_gateway", Method: "privacy_token",
			EvidenceHash: strings.Repeat("a", 64), ExpiresAt: time.Now().Add(time.Hour),
		})
	}))
	defer server.Close()

	assurer := NewHTTPAgeAssurer(server.URL, "01234567890123456789012345678901")
	assurer.Client = server.Client()
	result, err := assurer.Assess(context.Background(), AgeAssuranceRequest{
		OrganisationID: "org-secret", SubjectRef: "subject-secret",
		JurisdictionCode: "IN", Assertion: "opaque-provider-token",
	}, 16, 18)
	if err != nil {
		t.Fatalf("age assurance request failed: %v", err)
	}
	if result.AgeBand != "under_guardian_consent_age" {
		t.Fatalf("age band = %q", result.AgeBand)
	}
	if _, ok := requestBody["organisation_id"]; ok {
		t.Fatal("tenant organisation identifiers must not be sent to the age provider")
	}
	if _, ok := requestBody["subject_ref"]; ok {
		t.Fatal("application subject identifiers must not be sent to the age provider")
	}
	if requestBody["minimum_digital_consent_age"] != float64(16) ||
		requestBody["child_age_threshold"] != float64(18) ||
		requestBody["assertion"] != "opaque-provider-token" ||
		requestBody["jurisdiction_code"] != "IN" {
		t.Fatalf("provider request did not contain only expected verification data: %#v", requestBody)
	}
	assertionHash := sha256.Sum256([]byte("opaque-provider-token"))
	if hex.EncodeToString(assertionHash[:]) == result.EvidenceHash {
		t.Fatal("provider evidence hash must be independent of the raw assertion token")
	}
}

func TestEvaluationResultJSONContainsNoExactAgeOrBirthDate(t *testing.T) {
	result := Evaluate(testPolicy(), testEvaluationInput(),
		testAgeAssessment("under_guardian_consent_age"), true, true, time.Now().UTC())
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "birth_date") || strings.Contains(string(encoded), `"age":`) {
		t.Fatalf("evaluation result exposed exact age data: %s", encoded)
	}
	if !reflect.DeepEqual(result.Reasons, []string{
		"active jurisdiction policy permits the evaluated child-specific processing",
	}) {
		t.Fatalf("unexpected evaluation trace: %#v", result.Reasons)
	}
}
