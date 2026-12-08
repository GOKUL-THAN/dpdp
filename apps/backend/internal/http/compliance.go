package http

import (
	"errors"
	nethttp "net/http"
	"strconv"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/compliance"
)

func (s Server) requireComplianceStore(w nethttp.ResponseWriter) bool {
	if s.Compliance == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "compliance_store_not_configured")
		return false
	}
	return true
}

func complianceError(w nethttp.ResponseWriter, err error, code string) {
	switch {
	case errors.Is(err, compliance.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_input")
	case errors.Is(err, compliance.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "compliance_record_not_found")
	case errors.Is(err, compliance.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "compliance_workflow_conflict")
	default:
		writeProblem(w, nethttp.StatusBadGateway, code)
	}
}

func (s Server) complianceFrameworks(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"frameworks": compliance.Frameworks(),
		"extensible": true,
		"note":       "Framework listing is a catalog only; obligations require source citation and independent review.",
	})
}

func (s Server) complianceObligations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !compliance.ValidOrganisationID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Compliance.ListObligations(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, r.URL.Query().Get("framework_code"))
		if err != nil {
			complianceError(w, err, "compliance_obligation_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"obligations": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.ObligationInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateObligation(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_obligation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.CreateObligation(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_obligation_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"obligation": item})
}

func (s Server) complianceObligationReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input compliance.ObligationReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateObligationReview(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_obligation_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.ReviewObligation(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_obligation_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"obligation": item})
}

func (s Server) complianceControls(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !compliance.ValidOrganisationID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Compliance.ListControls(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			complianceError(w, err, "compliance_control_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"controls": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.ControlInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateControl(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_control")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.CreateControl(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_control_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"control": item})
}

func (s Server) complianceControlStatus(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.ControlStatusInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateControlStatus(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_control_status")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.UpdateControlStatus(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_control_status_update_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"control": item})
}

func (s Server) complianceControlOwner(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.ControlOwnerInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateControlOwner(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_control_owner")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.UpdateControlOwner(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_control_owner_update_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"control": item})
}

func (s Server) complianceMappings(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !compliance.ValidOrganisationID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Compliance.ListMappings(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			complianceError(w, err, "compliance_mapping_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"mappings": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.MappingInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateMapping(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_mapping")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.CreateMapping(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_mapping_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"mapping": item})
}

func (s Server) complianceMappingReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input compliance.MappingReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateMappingReview(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_mapping_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.ReviewMapping(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_mapping_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"mapping": item})
}

func (s Server) complianceEvidence(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !compliance.ValidOrganisationID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		controlID := r.URL.Query().Get("control_id")
		if controlID != "" && !compliance.ValidOrganisationID(controlID) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_control_id")
			return
		}
		items, err := s.Compliance.ListEvidence(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, controlID)
		if err != nil {
			complianceError(w, err, "compliance_evidence_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.EvidenceInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateEvidence(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_evidence")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.CreateEvidence(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_evidence_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": item})
}

func (s Server) complianceEvidenceReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input compliance.EvidenceReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateEvidenceReview(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_evidence_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.ReviewEvidence(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_evidence_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": item})
}

func (s Server) complianceAssessments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !compliance.ValidOrganisationID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Compliance.ListAssessments(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, r.URL.Query().Get("framework_code"))
		if err != nil {
			complianceError(w, err, "compliance_assessment_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.AssessmentInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateAssessment(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_assessment")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.Assess(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_assessment_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"assessment": item})
}

func (s Server) complianceRemediationPlans(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !compliance.ValidOrganisationID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Compliance.ListRemediationPlans(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			complianceError(w, err, "compliance_remediation_plan_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"remediation_plans": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input compliance.RemediationPlanInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateRemediationPlan(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_remediation_plan")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Compliance.CreateRemediationPlan(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_remediation_plan_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"remediation_plan": item})
}

func (s Server) complianceRemediationTasks(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireComplianceStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		planID := r.URL.Query().Get("plan_id")
		if compliance.ValidateRemediationTaskQuery(organisationID, planID) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_remediation_task_query")
			return
		}
		items, err := s.Compliance.ListRemediationTasks(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, planID)
		if err != nil {
			complianceError(w, err, "compliance_remediation_task_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"tasks": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	claims, _ := auth.Principal(r.Context())
	if r.URL.Path == "/api/v1/compliance/remediations/tasks/action" {
		var input compliance.RemediationTaskAction
		if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateRemediationTaskAction(input) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_remediation_task_action")
			return
		}
		item, err := s.Compliance.UpdateRemediationTask(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
		if err != nil {
			complianceError(w, err, "compliance_remediation_task_update_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"task": item})
		return
	}
	var input compliance.RemediationTaskInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || compliance.ValidateRemediationTask(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_remediation_task")
		return
	}
	item, err := s.Compliance.CreateRemediationTask(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		complianceError(w, err, "compliance_remediation_task_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"task": item})
}

func (s Server) complianceReport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !compliance.ValidOrganisationID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	report, err := s.Compliance.Report(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, r.URL.Query().Get("framework_code"), time.Now().UTC())
	if err != nil {
		complianceError(w, err, "compliance_report_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"report": report})
}

func (s Server) complianceAudit(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireComplianceStore(w) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !compliance.ValidOrganisationID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_limit")
			return
		}
		limit = parsed
	}
	events, err := s.Compliance.ListAudit(r.Context(), tenantIDFromContext(r.Context()), organisationID, limit)
	if err != nil {
		complianceError(w, err, "compliance_audit_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": events})
}
