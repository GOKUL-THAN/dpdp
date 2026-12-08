package audit

import (
	"strings"
	"testing"
	"time"
)

const (
	testOrganisationID = "00000000-0000-4000-8000-000000000101"
	testProjectID      = "00000000-0000-4000-8000-000000000102"
	testScopeID        = "00000000-0000-4000-8000-000000000103"
	testEvidenceID     = "00000000-0000-4000-8000-000000000104"
)

func TestAuditInputsRequireScopedIdentifiersAndConstrainedWorkflows(t *testing.T) {
	now := time.Now().UTC()
	tests := []struct {
		name       string
		ok         bool
		inputValid bool
	}{
		{name: "project valid", ok: true, inputValid: ValidProjectInput(ProjectInput{
			OrganisationID: testOrganisationID, Code: "AUD-1", Title: "Annual review",
			Description: "Annual independent controls audit", AuditType: "internal",
		})},
		{name: "project invalid window", ok: false, inputValid: ValidProjectInput(ProjectInput{
			OrganisationID: testOrganisationID, Code: "AUD-2", Title: "Annual review",
			Description: "Annual independent controls audit", AuditType: "internal",
			StartsAt: ptrTime(now), DueAt: ptrTime(now.Add(-time.Hour)),
		})},
		{name: "project closure valid", ok: true, inputValid: ValidProjectClosureInput(ProjectClosureInput{
			OrganisationID: testOrganisationID, ProjectID: testProjectID,
			Rationale: "All audit work and approved reporting are complete",
		})},
		{name: "project closure rationale required", ok: false, inputValid: ValidProjectClosureInput(ProjectClosureInput{
			OrganisationID: testOrganisationID, ProjectID: testProjectID, Rationale: "done",
		})},
		{name: "project closure review valid", ok: true, inputValid: ValidProjectClosureReview(ProjectClosureReview{
			OrganisationID: testOrganisationID, ProjectID: testProjectID, ClosureID: testEvidenceID,
			Decision: "approve", Rationale: "The final audit record is complete and verified",
		})},
		{name: "project closure review decision invalid", ok: false, inputValid: ValidProjectClosureReview(ProjectClosureReview{
			OrganisationID: testOrganisationID, ProjectID: testProjectID, ClosureID: testEvidenceID,
			Decision: "close", Rationale: "The final audit record is complete and verified",
		})},
		{name: "scope invalid type", ok: false, inputValid: ValidScopeInput(ScopeInput{
			OrganisationID: testOrganisationID, ProjectID: testProjectID,
			ScopeType: "unknown", Title: "Application", Description: "Application scope",
		})},
		{name: "finding valid severity", ok: true, inputValid: ValidFindingInput(FindingInput{
			OrganisationID: testOrganisationID, ProjectID: testProjectID, ScopeID: testScopeID,
			Title: "Control gap", Description: "Control evidence does not support operation",
			Severity: "high",
		})},
		{name: "finding invalid severity", ok: false, inputValid: ValidFindingInput(FindingInput{
			OrganisationID: testOrganisationID, ProjectID: testProjectID, ScopeID: testScopeID,
			Title: "Control gap", Description: "Control evidence does not support operation",
			Severity: "urgent",
		})},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.ok != test.inputValid {
				t.Fatalf("validation result = %v, want %v", test.inputValid, test.ok)
			}
		})
	}
}

func TestEvidenceAttachmentValidationMatchesFilenameAndContent(t *testing.T) {
	validPDF := EvidenceVersionInput{FileName: "report.pdf", ContentType: "application/pdf",
		Content: []byte("%PDF-1.7\npage")}
	if !ValidEvidenceVersionInput(validPDF) {
		t.Fatal("valid PDF should be accepted")
	}
	tests := []EvidenceVersionInput{
		{FileName: "../report.pdf", ContentType: "application/pdf", Content: validPDF.Content},
		{FileName: "report.txt", ContentType: "application/pdf", Content: validPDF.Content},
		{FileName: "report.pdf", ContentType: "application/pdf", Content: []byte("not a PDF")},
		{FileName: "report.html", ContentType: "text/plain", Content: []byte("<html>unsafe</html>")},
		{FileName: "archive.zip", ContentType: "application/zip", Content: []byte("PK\x03\x04")},
		{FileName: "large.pdf", ContentType: "application/pdf",
			Content: []byte(strings.Repeat("x", MaxAttachmentSize+1))},
	}
	for _, input := range tests {
		if ValidEvidenceVersionInput(input) {
			t.Errorf("unsafe or mismatched attachment %q was accepted", input.FileName)
		}
	}
}

func ptrTime(value time.Time) *time.Time { return &value }
