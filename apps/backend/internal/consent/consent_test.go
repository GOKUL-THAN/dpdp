package consent

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestProcessingAuthoritiesRemainSeparateFromConsent(t *testing.T) {
	for _, authority := range []string{
		"contract", "legal_obligation", "vital_interests", "public_task",
		"legitimate_interests", "specified_use", "other",
	} {
		if ConsentAllowed(authority) {
			t.Errorf("%q must not be interpreted as consent", authority)
		}
	}
	if !ConsentAllowed("consent") {
		t.Fatal("consent authority should be accepted by the consent collection flow")
	}
}

func TestValidatePurposeSupportsConfiguredNonConsentAuthorities(t *testing.T) {
	for _, authority := range []string{"consent", "contract", "legitimate_interests", "specified_use"} {
		err := ValidatePurpose(Purpose{
			PurposeCode:         "service_delivery",
			PurposeName:         "Service delivery",
			ProcessingAuthority: authority,
			JurisdictionCodes:   []string{"IN", "GB"},
		})
		if err != nil {
			t.Errorf("ValidatePurpose(%q) error = %v", authority, err)
		}
	}
	if err := ValidatePurpose(Purpose{
		PurposeCode:         "service_delivery",
		PurposeName:         "Service delivery",
		ProcessingAuthority: "legitimate_interests",
		ConsentExpiryDays:   intPointer(30),
	}); err == nil {
		t.Fatal("expiry configuration must not imply consent for a non-consent authority")
	}
}

func TestValidateNoticeRequiresExactContentHash(t *testing.T) {
	content := "Privacy notice v1"
	hash := sha256.Sum256([]byte(content))
	notice := Notice{
		NoticeCode: "customer_notice", Version: 1, Title: "Customer notice",
		Content: content, ContentHash: hex.EncodeToString(hash[:]), LanguageCode: "en",
		JurisdictionCodes: []string{"IN"},
	}
	if err := ValidateNotice(notice); err != nil {
		t.Fatalf("valid notice rejected: %v", err)
	}
	notice.Content += " changed"
	if err := ValidateNotice(notice); err == nil {
		t.Fatal("modified notice content must not retain an old content hash")
	}
}

func TestValidateNoticeTemplateRequiresAValidJurisdictionAndSourceURL(t *testing.T) {
	template := NoticeTemplate{
		JurisdictionCode: "IN", LanguageCode: "en", TemplateCode: "consumer_notice",
		Version: 1, TemplateName: "Consumer notice", Content: "Verified customer content",
		SourceURL: "https://authority.example.test/privacy",
	}
	if err := ValidateNoticeTemplate(template); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	template.SourceURL = "http://authority.example.test/privacy"
	if err := ValidateNoticeTemplate(template); err == nil {
		t.Fatal("template sources must use HTTPS")
	}
}

func TestValidateJurisdictionRules(t *testing.T) {
	valid := JurisdictionRule{
		JurisdictionCode: "US", RuleCode: "state_opt_out",
		MechanismCode:        "sale_share_opt_out",
		SupportedAuthorities: []string{"legitimate_interests", "other"},
		PreferenceCodes:      []string{"sale_share"},
		SupportedChoices:     []string{"opt_in", "opt_out"},
	}
	if err := ValidateRule(valid); err != nil {
		t.Fatalf("valid configurable rule rejected: %v", err)
	}
	valid.SupportedAuthorities = []string{"invented_legal_basis"}
	if err := ValidateRule(valid); err == nil {
		t.Fatal("unknown processing authorities must not be accepted")
	}
}

func TestConsentMigrationHasAppendOnlyEventsAndTenantPolicies(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000007_consent_preferences.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"privacy_consent_events_immutable",
		"privacy_sync_attempts_immutable",
		"privacy_reconciliation_reports_immutable",
		"privacy_notice_version_immutable",
		"uq_privacy_sync_source_event",
		"'grant','withdrawal','expiry','preference','reconcile'",
		"FORCE ROW LEVEL SECURITY",
		"privacy_consent_current",
		"privacy_preferences",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("migration missing required consent control %q", fragment)
		}
	}
}

func TestNoticeMigrationRequiresReviewAndLinksProcessingContext(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000008_privacy_notice_management.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"privacy_notice_templates",
		"privacy_notice_translations",
		"privacy_notice_purposes",
		"privacy_notice_processing_activities",
		"privacy_notice_reviews",
		"privacy_notice_acknowledgements",
		"privacy_notice_notifications",
		"privacy_notice_published_requires_approval",
		"approved privacy notice templates are immutable",
		"FORCE ROW LEVEL SECURITY",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("notice migration missing required workflow control %q", fragment)
		}
	}
}

func intPointer(value int) *int {
	return &value
}
