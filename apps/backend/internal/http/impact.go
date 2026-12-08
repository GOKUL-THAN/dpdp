package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/impact"
)

func (s Server) requireImpactStore(w nethttp.ResponseWriter) bool {
	if s.Impact == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "impact_assessment_store_not_configured")
		return false
	}
	return true
}

func requireImpactRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return false
	}
	for _, role := range roles {
		if auth.ContainsRole(claims.Roles, role) {
			return true
		}
	}
	writeProblem(w, nethttp.StatusForbidden, "impact_assessment_role_required")
	return false
}

func writeImpactError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, impact.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_assessment_input")
	case errors.Is(err, impact.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "impact_assessment_resource_not_found")
	case errors.Is(err, impact.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "impact_assessment_workflow_conflict")
	default:
		slog.Error("impact assessment operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "impact_assessment_operation_failed")
	}
}

func (s Server) impactAssessments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireImpactStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Impact.ListAssessments(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeImpactError(w, err, "list_impact_assessments")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "privacy-admin") {
		return
	}
	var input impact.AssessmentInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_assessment")
		return
	}
	if input.ReassessmentDays == 0 {
		input.ReassessmentDays = 365
	}
	if err := impact.ValidateAssessment(input); err != nil {
		writeImpactError(w, err, "validate_impact_assessment")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.CreateAssessment(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeImpactError(w, err, "create_impact_assessment")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"assessment": item})
}

func (s Server) impactResource(w nethttp.ResponseWriter, r *nethttp.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/impact-assessments/")
	if path == "templates" {
		if r.Method != nethttp.MethodGet {
			writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"templates": impact.Templates()})
		return
	}
	if !s.requireImpactStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	switch path {
	case "cases":
		if r.Method != nethttp.MethodGet {
			writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") || !validUUID(organisationID) {
			if !validUUID(organisationID) {
				writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			}
			return
		}
		items, err := s.Impact.ListAssessments(r.Context(), tenantID, organisationID)
		if err != nil {
			writeImpactError(w, err, "list_impact_assessments")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
	case "due":
		if r.Method != nethttp.MethodGet {
			writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"privacy-admin") {
			return
		}
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Impact.ListDueAssessments(r.Context(), tenantID, organisationID)
		if err != nil {
			writeImpactError(w, err, "list_due_impact_assessments")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
	case "risk-register":
		if r.Method != nethttp.MethodGet {
			writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Impact.ListRiskRegister(r.Context(), tenantID, organisationID)
		if err != nil {
			writeImpactError(w, err, "list_impact_risk_register")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"risks": items})
	case "risks":
		s.impactRisks(w, r, tenantID)
	case "risks/action":
		s.impactRiskAction(w, r, tenantID)
	case "controls":
		s.impactControls(w, r, tenantID)
	case "evidence":
		s.impactEvidence(w, r, tenantID)
	case "submit":
		s.impactSubmit(w, r, tenantID)
	case "review":
		s.impactReview(w, r, tenantID)
	case "transfer-link":
		s.impactTransferLink(w, r, tenantID)
	case "history":
		s.impactHistory(w, r, tenantID)
	default:
		if strings.HasPrefix(path, "cases/") {
			s.impactCaseItem(w, r, tenantID, organisationID, strings.TrimPrefix(path, "cases/"))
			return
		}
		writeProblem(w, nethttp.StatusNotFound, "impact_assessment_resource_not_found")
	}
}

func (s Server) impactCaseItem(w nethttp.ResponseWriter, r *nethttp.Request, tenantID, organisationID, assessmentID string) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireImpactStore(w) ||
		!requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") {
		return
	}
	if !validUUID(organisationID) || !validUUID(assessmentID) {
		writeProblem(w, nethttp.StatusBadRequest, "assessment_and_organisation_required")
		return
	}
	item, err := s.Impact.GetAssessment(r.Context(), tenantID, organisationID, assessmentID)
	if err != nil {
		writeImpactError(w, err, "get_impact_assessment")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessment": item})
}

func (s Server) impactRisks(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method == nethttp.MethodGet {
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		if !validUUID(r.URL.Query().Get("organisation_id")) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		assessmentID := r.URL.Query().Get("assessment_id")
		if !validUUID(assessmentID) {
			writeProblem(w, nethttp.StatusBadRequest, "assessment_id_required")
			return
		}
		items, err := s.Impact.ListRisks(r.Context(), tenantID, r.URL.Query().Get("organisation_id"), assessmentID)
		if err != nil {
			writeImpactError(w, err, "list_impact_risks")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"risks": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "risk-owner", "privacy-admin") {
		return
	}
	var input impact.RiskInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || impact.ValidateRisk(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_risk")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.AddRisk(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeImpactError(w, err, "add_impact_risk")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"risk": item})
}

func (s Server) impactRiskAction(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "risk-owner", "privacy-admin") {
		return
	}
	var input impact.RiskActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || impact.ValidateRiskAction(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_risk_action")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.ActOnRisk(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeImpactError(w, err, "act_on_impact_risk")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"risk": item})
}

func (s Server) impactControls(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method == nethttp.MethodGet {
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"security-analyst", "privacy-admin") {
			return
		}
		organisationID, assessmentID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("assessment_id")
		if !validUUID(organisationID) || !validUUID(assessmentID) {
			writeProblem(w, nethttp.StatusBadRequest, "assessment_and_organisation_required")
			return
		}
		items, err := s.Impact.ListControls(r.Context(), tenantID, organisationID, assessmentID)
		if err != nil {
			writeImpactError(w, err, "list_impact_controls")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"controls": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "risk-owner", "security-analyst", "privacy-admin") {
		return
	}
	var input impact.ControlInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || impact.ValidateControl(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_control")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.AddControl(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeImpactError(w, err, "add_impact_control")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"control": item})
}

func (s Server) impactEvidence(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method == nethttp.MethodGet {
		if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
			"legal-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		organisationID, assessmentID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("assessment_id")
		if !validUUID(organisationID) || !validUUID(assessmentID) {
			writeProblem(w, nethttp.StatusBadRequest, "assessment_and_organisation_required")
			return
		}
		items, err := s.Impact.ListEvidence(r.Context(), tenantID, organisationID, assessmentID)
		if err != nil {
			writeImpactError(w, err, "list_impact_evidence")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "risk-owner", "legal-reviewer",
		"security-analyst", "privacy-admin") {
		return
	}
	var input impact.EvidenceInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || impact.ValidateEvidence(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_evidence")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.AddEvidence(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeImpactError(w, err, "add_impact_evidence")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": item})
}

func (s Server) impactSubmit(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		AssessmentID   string `json:"assessment_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.AssessmentID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_assessment_submission")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.SubmitAssessment(r.Context(), tenantID, input.OrganisationID, claims.Subject, input.AssessmentID)
	if err != nil {
		writeImpactError(w, err, "submit_impact_assessment")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessment": item})
}

func (s Server) impactReview(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-reviewer", "legal-reviewer", "privacy-admin") {
		return
	}
	var input impact.ReviewInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || impact.ValidateReview(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_impact_assessment_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Impact.ReviewAssessment(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeImpactError(w, err, "review_impact_assessment")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessment": item})
}

func (s Server) impactTransferLink(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
		"legal-reviewer", "privacy-admin") {
		return
	}
	organisationID, assessmentID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("assessment_id")
	if !validUUID(organisationID) || !validUUID(assessmentID) {
		writeProblem(w, nethttp.StatusBadRequest, "assessment_and_organisation_required")
		return
	}
	item, err := s.Impact.GetTransferLink(r.Context(), tenantID, organisationID, assessmentID)
	if err != nil {
		writeImpactError(w, err, "get_impact_transfer_link")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"transfer_assessment": item})
}

func (s Server) impactHistory(w nethttp.ResponseWriter, r *nethttp.Request, tenantID string) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireImpactRole(w, r, "impact-manager", "impact-reviewer", "risk-owner",
		"legal-reviewer", "security-analyst", "privacy-admin") {
		return
	}
	organisationID, assessmentID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("assessment_id")
	if !validUUID(organisationID) || !validUUID(assessmentID) {
		writeProblem(w, nethttp.StatusBadRequest, "assessment_and_organisation_required")
		return
	}
	items, err := s.Impact.ListEvents(r.Context(), tenantID, organisationID, assessmentID)
	if err != nil {
		writeImpactError(w, err, "list_impact_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}
