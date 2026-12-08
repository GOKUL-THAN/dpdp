package regulatory

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestUnapprovedVersionCannotBeActivated(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	version, err := store.CreateVersion(ctx, RegulationVersion{
		RegulationID: "eu-gdpr",
		VersionLabel: "verified-draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ActivateVersion(ctx, version.ID); !errors.Is(err, ErrLegalReviewRequired) {
		t.Fatalf("expected legal review requirement, got %v", err)
	}
}

func TestApprovedVersionCanBeActivated(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	version, err := store.CreateVersion(ctx, RegulationVersion{
		RegulationID: "eu-gdpr",
		VersionLabel: "approved-draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ApproveReview(ctx, "version", version.ID, "legal-reviewer@example.com", "Official source verified"); err != nil {
		t.Fatal(err)
	}
	activated, err := store.ActivateVersion(ctx, version.ID)
	if err != nil {
		t.Fatal(err)
	}
	if activated.Status != "active" {
		t.Fatalf("expected active status, got %q", activated.Status)
	}
}

func TestCatalogContainsOfficialJurisdictionsWithoutProvisionText(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	regulations, err := store.ListRegulations(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, regulation := range regulations {
		found[regulation.JurisdictionCode] = true
	}
	for _, code := range []string{"IN", "EU", "GB", "US", "BR", "SG", "AU", "JP", "CN"} {
		if !found[code] {
			t.Fatalf("missing jurisdiction catalog entry %s", code)
		}
	}
	if len(store.Provisions) != 0 {
		t.Fatal("catalog must not contain invented provision text")
	}
}

func TestMigrationRequiresApprovedActivation(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000003_regulatory_intelligence.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	required := []string{
		"require_approved_activation",
		"NEW.review_status <> 'approved'",
		"regulation_version_activation_guard",
		"legal_provision_activation_guard",
		"tenant_applicability_assessments ENABLE ROW LEVEL SECURITY",
	}
	for _, fragment := range required {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("regulatory migration missing %q", fragment)
		}
	}
}
