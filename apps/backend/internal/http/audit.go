package http

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	nethttp "net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/audit"
	"github.com/global-privacy-os/backend/internal/auth"
)

func (s Server) requireAuditStore(w nethttp.ResponseWriter) bool {
	if s.Audit == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "audit_store_not_configured")
		return false
	}
	return true
}

func (s Server) requireAuditDocuments(w nethttp.ResponseWriter) bool {
	if s.AuditDocuments == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "audit_document_storage_not_configured")
		return false
	}
	return true
}

func writeAuditError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, audit.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_input")
	case errors.Is(err, audit.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "audit_record_not_found")
	case errors.Is(err, audit.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "audit_workflow_conflict")
	case errors.Is(err, audit.ErrStorage):
		writeProblem(w, nethttp.StatusServiceUnavailable, "audit_document_storage_failed")
	case errors.Is(err, audit.ErrIntegrity):
		writeProblem(w, nethttp.StatusConflict, "audit_integrity_verification_failed")
	default:
		slog.Error("audit operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "audit_operation_failed")
	}
}

func auditClaims(w nethttp.ResponseWriter, r *nethttp.Request) (auth.Claims, bool) {
	claims, ok := auth.Principal(r.Context())
	if !ok || strings.TrimSpace(claims.Subject) == "" {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return auth.Claims{}, false
	}
	return claims, true
}

func auditHasRole(claims auth.Claims, roles ...string) bool {
	for _, actual := range claims.Roles {
		for _, expected := range roles {
			if actual == expected {
				return true
			}
		}
	}
	return false
}

func requireAuditManager(w nethttp.ResponseWriter, claims auth.Claims) bool {
	if auditHasRole(claims, "audit-manager", "privacy-admin") {
		return true
	}
	writeProblem(w, nethttp.StatusForbidden, "audit_manager_role_required")
	return false
}

func requireAuditReader(w nethttp.ResponseWriter, claims auth.Claims) (bool, bool) {
	if !auditHasRole(claims, "audit-manager", "privacy-admin", "audit-reviewer",
		"audit-auditor", "privacy-auditor", "external-auditor", "audit-action-owner") {
		writeProblem(w, nethttp.StatusForbidden, "audit_reader_role_required")
		return false, false
	}
	restricted := !auditHasRole(claims, "audit-manager", "privacy-admin")
	return true, restricted
}

func requireAuditReviewer(w nethttp.ResponseWriter, r *nethttp.Request, claims auth.Claims) bool {
	if !auditHasRole(claims, "audit-reviewer", "audit-manager", "privacy-admin") {
		writeProblem(w, nethttp.StatusForbidden, "audit_reviewer_role_required")
		return false
	}
	return requireSecurityMFA(w, r)
}

func auditIDs(r *nethttp.Request, includeProject bool) (string, string, bool) {
	organisationID := r.URL.Query().Get("organisation_id")
	projectID := r.URL.Query().Get("project_id")
	valid := audit.ValidID(organisationID)
	if includeProject {
		valid = valid && audit.ValidID(projectID)
	}
	return organisationID, projectID, valid
}

func (s Server) auditProjects(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		if auditHasRole(claims, "audit-reviewer") &&
			!auditHasRole(claims, "audit-manager", "privacy-admin") {
			if !requireSecurityMFA(w, r) {
				return
			}
			restricted = false
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !audit.ValidID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Audit.ListProjects(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_projects")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"projects": items})
	case nethttp.MethodPost:
		if !requireAuditManager(w, claims) {
			return
		}
		var input audit.ProjectInput
		if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidProjectInput(input) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_project")
			return
		}
		item, err := s.Audit.CreateProject(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
		if err != nil {
			writeAuditError(w, err, "create_project")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"project": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) auditProjectReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditReviewer(w, r, claims) {
		return
	}
	var input audit.ProjectReview
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_project_review")
		return
	}
	item, err := s.Audit.ReviewProject(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "review_project")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"project": item})
}

func (s Server) auditProjectClosures(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		manager := auditHasRole(claims, "audit-manager", "privacy-admin")
		if !manager && !auditHasRole(claims, "audit-reviewer") {
			writeProblem(w, nethttp.StatusForbidden, "audit_reviewer_role_required")
			return
		}
		if !manager && !requireAuditReviewer(w, r, claims) {
			return
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListProjectClosures(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID)
		if err != nil {
			writeAuditError(w, err, "list_project_closures")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"closures": items})
	case nethttp.MethodPost:
		if !requireAuditManager(w, claims) {
			return
		}
		var input audit.ProjectClosureInput
		if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidProjectClosureInput(input) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_project_closure")
			return
		}
		item, err := s.Audit.RequestProjectClosure(r.Context(), tenantIDFromContext(r.Context()),
			claims.Subject, input)
		if err != nil {
			writeAuditError(w, err, "request_project_closure")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"closure": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) auditProjectClosureReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditReviewer(w, r, claims) {
		return
	}
	var input audit.ProjectClosureReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidProjectClosureReview(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_project_closure_review")
		return
	}
	item, err := s.Audit.ReviewProjectClosure(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "review_project_closure")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"closure": item})
}

func (s Server) auditScopes(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	if r.Method == nethttp.MethodGet {
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListScopes(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_scopes")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"scopes": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireAuditManager(w, claims) {
		return
	}
	var input audit.ScopeInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidScopeInput(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_scope")
		return
	}
	item, err := s.Audit.AddScope(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "add_scope")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"scope": item})
}

func (s Server) auditAssignments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditManager(w, claims) {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListAssignments(r.Context(), tenantIDFromContext(r.Context()), organisationID, projectID)
		if err != nil {
			writeAuditError(w, err, "list_assignments")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assignments": items})
	case nethttp.MethodPost:
		var input audit.AssignmentInput
		if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidAssignmentInput(input) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_assignment")
			return
		}
		item, err := s.Audit.AssignAuditor(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
		if err != nil {
			writeAuditError(w, err, "assign_auditor")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"assignment": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) auditAssignmentRevoke(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditManager(w, claims) {
		return
	}
	var input audit.AssignmentRevocation
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidAssignmentRevocation(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_assignment_revocation")
		return
	}
	item, err := s.Audit.RevokeAuditor(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "revoke_assignment")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assignment": item})
}

func (s Server) auditControlTests(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	if r.Method == nethttp.MethodGet {
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListControlTests(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_control_tests")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"control_tests": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireAuditManager(w, claims) {
		return
	}
	var input audit.ControlTestInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidControlTestInput(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_control_test")
		return
	}
	item, err := s.Audit.CreateControlTest(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "create_control_test")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"control_test": item})
}

func (s Server) auditEvidence(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		if auditHasRole(claims, "audit-reviewer") &&
			!auditHasRole(claims, "audit-manager", "privacy-admin") {
			if !requireSecurityMFA(w, r) {
				return
			}
			restricted = false
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListEvidence(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_evidence")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": items})
	case nethttp.MethodPost:
		if !requireAuditManager(w, claims) {
			return
		}
		var input audit.EvidenceInput
		if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidEvidenceInput(input) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_evidence")
			return
		}
		item, err := s.Audit.CreateEvidence(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
		if err != nil {
			writeAuditError(w, err, "create_evidence")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) auditEvidenceVersion(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) || !s.requireAuditDocuments(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditManager(w, claims) {
		return
	}
	evidenceID := r.Header.Get("X-Audit-Evidence-ID")
	fileName, err := url.PathUnescape(r.Header.Get("X-Audit-File-Name"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_file_name")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_file_type")
		return
	}
	if r.ContentLength > audit.MaxAttachmentSize {
		writeProblem(w, nethttp.StatusRequestEntityTooLarge, "audit_attachment_too_large")
		return
	}
	r.Body = nethttp.MaxBytesReader(w, r.Body, audit.MaxAttachmentSize)
	content, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *nethttp.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, nethttp.StatusRequestEntityTooLarge, "audit_attachment_too_large")
		} else {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_attachment")
		}
		return
	}
	input := audit.EvidenceVersionInput{FileName: fileName, ContentType: contentType, Content: content}
	if !audit.ValidEvidenceVersionInput(input) || !audit.ValidID(evidenceID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_attachment")
		return
	}
	item, err := s.Audit.AddEvidenceVersion(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, evidenceID, input, s.AuditDocuments)
	if err != nil {
		writeAuditError(w, err, "upload_evidence_version")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"version": item})
}

func (s Server) auditEvidenceReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditReviewer(w, r, claims) {
		return
	}
	var input audit.EvidenceVersionReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidEvidenceReview(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_evidence_review")
		return
	}
	item, err := s.Audit.ReviewEvidenceVersion(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "review_evidence_version")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"version": item})
}

func (s Server) auditEvidenceDownload(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) || !s.requireAuditDocuments(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	allowed, restricted := requireAuditReader(w, claims)
	if !allowed {
		return
	}
	if auditHasRole(claims, "audit-reviewer") &&
		!auditHasRole(claims, "audit-manager", "privacy-admin") {
		if !requireSecurityMFA(w, r) {
			return
		}
		restricted = false
	}
	versionID := r.URL.Query().Get("version_id")
	if !audit.ValidID(versionID) {
		writeProblem(w, nethttp.StatusBadRequest, "version_id_required")
		return
	}
	document, err := s.Audit.GetEvidenceDocument(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, versionID, restricted, s.AuditDocuments)
	if err != nil {
		writeAuditError(w, err, "download_evidence")
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": document.Version.FileName})
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.Itoa(len(document.Content)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(nethttp.StatusOK)
	if _, err = w.Write(document.Content); err != nil {
		slog.Warn("audit evidence download response was interrupted",
			"version_id", document.Version.ID, "error", err)
	}
}

func (s Server) auditFindings(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	if r.Method == nethttp.MethodGet {
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListFindings(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_findings")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"findings": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireAuditManager(w, claims) {
		return
	}
	var input audit.FindingInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidFindingInput(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_finding")
		return
	}
	item, err := s.Audit.CreateFinding(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "create_finding")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"finding": item})
}

func (s Server) auditFindingReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditReviewer(w, r, claims) {
		return
	}
	var input audit.FindingReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidFindingReview(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_finding_review")
		return
	}
	item, err := s.Audit.ReviewFinding(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "review_finding")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"finding": item})
}

func (s Server) auditCorrectiveActions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	if r.Method == nethttp.MethodGet {
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListCorrectiveActions(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_corrective_actions")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"corrective_actions": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireAuditManager(w, claims) {
		return
	}
	var input audit.CorrectiveActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidCorrectiveActionInput(input, time.Now()) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_corrective_action")
		return
	}
	item, err := s.Audit.CreateCorrectiveAction(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "create_corrective_action")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"corrective_action": item})
}

func (s Server) auditCorrectiveActionUpdate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	var input audit.CorrectiveActionUpdate
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidCorrectiveActionUpdate(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_corrective_action_update")
		return
	}
	if input.Decision == "verify" {
		if !requireAuditReviewer(w, r, claims) {
			return
		}
	} else if !auditHasRole(claims, "audit-manager", "privacy-admin", "audit-action-owner") {
		writeProblem(w, nethttp.StatusForbidden, "audit_action_owner_or_manager_required")
		return
	}
	item, err := s.Audit.UpdateCorrectiveAction(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, claims.Roles, input)
	if err != nil {
		writeAuditError(w, err, "update_corrective_action")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"corrective_action": item})
}

func (s Server) auditReports(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	if r.Method == nethttp.MethodGet {
		allowed, restricted := requireAuditReader(w, claims)
		if !allowed {
			return
		}
		if auditHasRole(claims, "audit-reviewer") &&
			!auditHasRole(claims, "audit-manager", "privacy-admin") &&
			!requireSecurityMFA(w, r) {
			return
		}
		organisationID, projectID, valid := auditIDs(r, true)
		if !valid {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
			return
		}
		items, err := s.Audit.ListReports(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, projectID, claims.Subject, restricted)
		if err != nil {
			writeAuditError(w, err, "list_reports")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"reports": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireAuditManager(w, claims) {
		return
	}
	organisationID, projectID, valid := auditIDs(r, true)
	if !valid {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
		return
	}
	item, err := s.Audit.CreateReport(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, organisationID, projectID)
	if err != nil {
		writeAuditError(w, err, "create_report")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"report": item})
}

func (s Server) auditReportReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditReviewer(w, r, claims) {
		return
	}
	var input audit.ReportReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || !audit.ValidReportReview(input) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_report_review")
		return
	}
	item, err := s.Audit.ReviewReport(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAuditError(w, err, "review_report")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"report": item})
}

func (s Server) auditHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok {
		return
	}
	allowed, restricted := requireAuditReader(w, claims)
	if !allowed {
		return
	}
	organisationID, projectID, valid := auditIDs(r, true)
	if !valid {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
		return
	}
	var err error
	beforeSequence := int64(0)
	if value := r.URL.Query().Get("before_sequence"); value != "" {
		beforeSequence, err = strconv.ParseInt(value, 10, 64)
		if err != nil || beforeSequence < 0 {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_history_cursor")
			return
		}
	}
	limit := 100
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 1000 {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_history_limit")
			return
		}
	}
	items, err := s.Audit.ListHistory(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, projectID, claims.Subject, restricted, beforeSequence, limit)
	if err != nil {
		writeAuditError(w, err, "list_history")
		return
	}
	response := map[string]any{"events": items, "has_more": len(items) == limit}
	if len(items) == limit {
		response["next_before_sequence"] = items[len(items)-1].Sequence
	}
	writeJSON(w, nethttp.StatusOK, response)
}

func (s Server) auditIntegrity(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAuditStore(w) {
		return
	}
	claims, ok := auditClaims(w, r)
	if !ok || !requireAuditManager(w, claims) {
		return
	}
	organisationID, projectID, valid := auditIDs(r, true)
	if !valid {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_project_required")
		return
	}
	result, err := s.Audit.VerifyIntegrity(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, projectID, claims.Subject, false)
	if err != nil {
		writeAuditError(w, err, "verify_integrity")
		return
	}
	writeJSON(w, nethttp.StatusOK, result)
}
