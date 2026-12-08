package change

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAISummaryCannotBeApprovedWithoutHumanReviewer(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	summary, err := store.CreateAISummary(ctx, AIChangeSummary{
		ChangeID: "change-1", Summary: "AI-generated draft",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApproveAISummary(ctx, summary.ID, ""); !errors.Is(err, ErrHumanApprovalRequired) {
		t.Fatalf("expected human approval requirement, got %v", err)
	}
	approved, err := store.ApproveAISummary(ctx, summary.ID, "legal-reviewer@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !approved.HumanApproved {
		t.Fatal("human-approved AI summary was not marked approved")
	}
}

func TestCustomerImpactApprovalRequiresHumanReviewer(t *testing.T) {
	store := NewMemoryStore()
	ctx := context.Background()
	impact, err := store.CreateCustomerImpact(ctx, "tenant-a", CustomerImpact{
		ChangeID: "change-1", ImpactSummary: "Potentially affected",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ApproveCustomerImpact(ctx, "tenant-a", impact.ID, ""); !errors.Is(err, ErrHumanApprovalRequired) {
		t.Fatalf("expected human approval requirement, got %v", err)
	}
	approved, err := store.ApproveCustomerImpact(ctx, "tenant-a", impact.ID, "privacy-officer@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if approved.AssessmentStatus != "approved" || !approved.HumanApproved {
		t.Fatal("customer impact was not approved by a human")
	}
}

func TestDocumentIngestionPreservesHashMetadata(t *testing.T) {
	store := NewMemoryStore()
	document, err := store.IngestDocument(context.Background(), "official-source-1", "Official publication", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if document.DocumentHash == "" {
		t.Fatal("ingested document did not record a document hash")
	}
}

func TestChangeMigrationPreventsAIOnlyActivation(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000005_regulatory_monitoring.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, fragment := range []string{
		"document_hash CHAR(64)",
		"publication_date DATE",
		"effective_date DATE",
		"human_approved",
		"AI summary approval requires human reviewer identity",
		"customer impact approval requires a human reviewer",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("change monitoring migration missing %q", fragment)
		}
	}
}
