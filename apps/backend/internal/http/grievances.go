package http

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	nethttp "net/http"
	"strconv"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/grievances"
)

func (s Server) requireGrievanceStore(w nethttp.ResponseWriter) bool {
	if s.Grievances == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "grievance_store_not_configured")
		return false
	}
	return true
}

func grievanceHasRole(claims auth.Claims, roles ...string) bool {
	for _, actual := range claims.Roles {
		for _, expected := range roles {
			if actual == expected {
				return true
			}
		}
	}
	return false
}

func grievanceClaims(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) (auth.Claims, bool) {
	claims, ok := auth.Principal(r.Context())
	if !ok || strings.TrimSpace(claims.Subject) == "" {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return auth.Claims{}, false
	}
	if !grievanceHasRole(claims, roles...) {
		writeProblem(w, nethttp.StatusForbidden, "grievance_role_required")
		return auth.Claims{}, false
	}
	return claims, true
}

func writeGrievanceError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, grievances.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_input")
	case errors.Is(err, grievances.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "grievance_record_not_found")
	case errors.Is(err, grievances.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "grievance_workflow_conflict")
	case errors.Is(err, grievances.ErrStorage):
		writeProblem(w, nethttp.StatusServiceUnavailable, "grievance_document_storage_failed")
	case errors.Is(err, grievances.ErrIntegrity):
		writeProblem(w, nethttp.StatusConflict, "grievance_document_integrity_failed")
	default:
		slog.Error("grievance operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "grievance_operation_failed")
	}
}

func (s Server) publicGrievances(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	if !s.requireGrievanceStore(w) {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(
		r.URL.Path, "/api/v1/public/grievances/"), "/"), "/")
	if len(parts) < 3 || !validUUID(parts[0]) || !validUUID(parts[1]) || parts[2] != "complaints" {
		writeProblem(w, nethttp.StatusNotFound, "grievance_resource_not_found")
		return
	}
	tenantID, organisationID := parts[0], parts[1]
	switch {
	case len(parts) == 3 && r.Method == nethttp.MethodPost:
		var input grievances.ComplaintInput
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_submission")
			return
		}
		input.OrganisationID = organisationID
		receipt, err := s.Grievances.SubmitPublicComplaint(r.Context(), tenantID, input)
		if errors.Is(err, grievances.ErrNotFound) {
			writeProblem(w, nethttp.StatusUnprocessableEntity, "grievance_timeline_not_configured")
			return
		}
		if err != nil {
			writeGrievanceError(w, err, "public_complaint_submission")
			return
		}
		writeJSON(w, nethttp.StatusAccepted, map[string]any{"receipt": receipt})
	case len(parts) == 5 && parts[3] != "" && parts[4] == "status" &&
		r.Method == nethttp.MethodPost && validUUID(parts[3]):
		var input struct {
			TrackingToken string `json:"tracking_token"`
		}
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_status_request")
			return
		}
		status, err := s.Grievances.GetPublicStatus(r.Context(), tenantID, organisationID,
			parts[3], input.TrackingToken)
		if err != nil {
			writeGrievanceError(w, err, "public_complaint_status")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"complaint": status})
	default:
		writeProblem(w, nethttp.StatusNotFound, "grievance_resource_not_found")
	}
}

func (s Server) grievanceRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r, "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		rules, err := s.Grievances.ListRules(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, r.URL.Query().Get("jurisdiction_code"), r.URL.Query().Get("category"), false)
		if err != nil {
			writeGrievanceError(w, err, "timeline_rule_list")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rules": rules})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input grievances.TimelineRuleInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_timeline_rule")
		return
	}
	rule, err := s.Grievances.CreateRule(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeGrievanceError(w, err, "timeline_rule_create")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": rule})
}

func (s Server) grievanceRuleReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r, "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok || !requireSecurityMFA(w, r) {
		return
	}
	var input struct {
		ID        string `json:"id"`
		Approved  bool   `json:"approved"`
		Rationale string `json:"rationale"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_rule_review")
		return
	}
	rule, err := s.Grievances.ReviewRule(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Approved, input.Rationale)
	if err != nil {
		writeGrievanceError(w, err, "timeline_rule_review")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) grievanceRuleActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	_, ok := grievanceClaims(w, r, "grievance-manager", "privacy-admin")
	if !ok || !requireSecurityMFA(w, r) {
		return
	}
	var input struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_rule_activation")
		return
	}
	rule, err := s.Grievances.ActivateRule(r.Context(), tenantIDFromContext(r.Context()), input.ID, input.Active)
	if err != nil {
		writeGrievanceError(w, err, "timeline_rule_activation")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) grievanceComplaints(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r,
		"grievance-officer", "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	manager := grievanceHasRole(claims, "grievance-manager", "privacy-admin")
	reviewer := grievanceHasRole(claims, "grievance-reviewer")
	if reviewer && !manager && !requireSecurityMFA(w, r) {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		organisationID := r.URL.Query().Get("organisation_id")
		limit := 100
		if value := r.URL.Query().Get("limit"); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil {
				writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_limit")
				return
			}
			limit = parsed
		}
		items, err := s.Grievances.ListComplaints(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, claims.Subject, manager || reviewer, r.URL.Query().Get("status"), limit)
		if err != nil {
			writeGrievanceError(w, err, "complaint_list")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"complaints": items})
	case nethttp.MethodPost:
		if !grievanceHasRole(claims, "grievance-officer", "grievance-manager", "privacy-admin") {
			writeProblem(w, nethttp.StatusForbidden, "grievance_officer_role_required")
			return
		}
		var input grievances.ComplaintInput
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_complaint")
			return
		}
		item, err := s.Grievances.CreateComplaint(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
		if err != nil {
			writeGrievanceError(w, err, "complaint_create")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"complaint": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) grievanceAction(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r, "grievance-officer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	var input grievances.ActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_action")
		return
	}
	item, err := s.Grievances.ApplyAction(r.Context(), tenantIDFromContext(r.Context()), input.OrganisationID,
		claims.Subject, grievanceHasRole(claims, "grievance-manager", "privacy-admin"), input)
	if err != nil {
		writeGrievanceError(w, err, "complaint_action")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"complaint": item})
}

func (s Server) grievanceResolutionReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r, "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok || !requireSecurityMFA(w, r) {
		return
	}
	var input grievances.ResolutionReview
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_resolution_review")
		return
	}
	item, err := s.Grievances.ReviewResolution(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeGrievanceError(w, err, "complaint_resolution_review")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"complaint": item})
}

func (s Server) grievanceCommunications(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r,
		"grievance-officer", "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	manager := grievanceHasRole(claims, "grievance-manager", "privacy-admin")
	reviewer := grievanceHasRole(claims, "grievance-reviewer")
	if reviewer && !manager && !requireSecurityMFA(w, r) {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		items, err := s.Grievances.ListCommunications(r.Context(), tenantIDFromContext(r.Context()),
			r.URL.Query().Get("organisation_id"), r.URL.Query().Get("complaint_id"), claims.Subject, manager || reviewer)
		if err != nil {
			writeGrievanceError(w, err, "communication_list")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"communications": items})
	case nethttp.MethodPost:
		var input grievances.CommunicationInput
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_communication")
			return
		}
		item, err := s.Grievances.AddCommunication(r.Context(), tenantIDFromContext(r.Context()),
			claims.Subject, manager, input)
		if err != nil {
			writeGrievanceError(w, err, "communication_create")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"communication": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) grievanceDocuments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r,
		"grievance-officer", "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	manager := grievanceHasRole(claims, "grievance-manager", "privacy-admin")
	reviewer := grievanceHasRole(claims, "grievance-reviewer")
	if reviewer && !manager && !requireSecurityMFA(w, r) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		items, err := s.Grievances.ListDocuments(r.Context(), tenantID,
			r.URL.Query().Get("organisation_id"), r.URL.Query().Get("complaint_id"),
			claims.Subject, manager, reviewer)
		if err != nil {
			writeGrievanceError(w, err, "document_list")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"documents": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if s.GrievanceDocuments == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "grievance_document_storage_not_configured")
		return
	}
	content, err := io.ReadAll(io.LimitReader(r.Body, grievances.MaxDocumentSize+1))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "grievance_document_read_failed")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_document_type")
		return
	}
	input := grievances.DocumentInput{
		FileName: r.Header.Get("X-File-Name"), ContentType: contentType, Content: content,
	}
	item, err := s.Grievances.AddDocument(r.Context(), tenantID, claims.Subject,
		r.URL.Query().Get("organisation_id"), manager, r.URL.Query().Get("complaint_id"),
		input, s.GrievanceDocuments)
	if err != nil {
		writeGrievanceError(w, err, "document_create")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"document": item})
}

func (s Server) grievanceDocument(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r,
		"grievance-officer", "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	manager := grievanceHasRole(claims, "grievance-manager", "privacy-admin")
	reviewer := grievanceHasRole(claims, "grievance-reviewer")
	if reviewer && !manager && !requireSecurityMFA(w, r) {
		return
	}
	if s.GrievanceDocuments == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "grievance_document_storage_not_configured")
		return
	}
	documentID := strings.TrimPrefix(r.URL.Path, "/api/v1/grievances/documents/")
	result, err := s.Grievances.GetDocument(r.Context(), tenantIDFromContext(r.Context()),
		r.URL.Query().Get("organisation_id"), claims.Subject, manager, reviewer, documentID,
		s.GrievanceDocuments)
	if err != nil {
		writeGrievanceError(w, err, "document_download")
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": result.Document.FileName})
	if disposition == "" {
		writeProblem(w, nethttp.StatusInternalServerError, "grievance_document_header_failed")
		return
	}
	w.Header().Set("Content-Type", result.Document.ContentType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.Itoa(len(result.Content)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(nethttp.StatusOK)
	_, _ = w.Write(result.Content)
}

func (s Server) grievanceEscalations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r,
		"grievance-officer", "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	manager := grievanceHasRole(claims, "grievance-manager", "privacy-admin")
	reviewer := grievanceHasRole(claims, "grievance-reviewer")
	if reviewer && !manager && !requireSecurityMFA(w, r) {
		return
	}
	switch r.Method {
	case nethttp.MethodGet:
		items, err := s.Grievances.ListRegulatoryEscalations(r.Context(), tenantIDFromContext(r.Context()),
			r.URL.Query().Get("organisation_id"), r.URL.Query().Get("complaint_id"),
			claims.Subject, manager || reviewer)
		if err != nil {
			writeGrievanceError(w, err, "regulatory_escalation_list")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"escalations": items})
	case nethttp.MethodPost:
		var input grievances.RegulatoryEscalationInput
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_regulatory_escalation")
			return
		}
		item, err := s.Grievances.CreateRegulatoryEscalation(r.Context(), tenantIDFromContext(r.Context()),
			claims.Subject, manager, input)
		if err != nil {
			writeGrievanceError(w, err, "regulatory_escalation_create")
			return
		}
		writeJSON(w, nethttp.StatusAccepted, map[string]any{"escalation": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) grievanceEscalationReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r, "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok || !requireSecurityMFA(w, r) {
		return
	}
	var input grievances.RegulatoryEscalationReview
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_escalation_review")
		return
	}
	item, err := s.Grievances.ReviewRegulatoryEscalation(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input)
	if err != nil {
		writeGrievanceError(w, err, "regulatory_escalation_review")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"escalation": item})
}

func (s Server) grievanceEscalationAction(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r, "grievance-officer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	var input grievances.RegulatoryEscalationAction
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_grievance_escalation_action")
		return
	}
	item, err := s.Grievances.ApplyRegulatoryEscalationAction(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject,
		grievanceHasRole(claims, "grievance-manager", "privacy-admin"), input)
	if err != nil {
		writeGrievanceError(w, err, "regulatory_escalation_action")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"escalation": item})
}

func (s Server) grievanceHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	claims, ok := grievanceClaims(w, r,
		"grievance-officer", "grievance-reviewer", "grievance-manager", "privacy-admin")
	if !ok {
		return
	}
	manager := grievanceHasRole(claims, "grievance-manager", "privacy-admin", "grievance-reviewer")
	if grievanceHasRole(claims, "grievance-reviewer") && !requireSecurityMFA(w, r) {
		return
	}
	items, err := s.Grievances.ListHistory(r.Context(), tenantIDFromContext(r.Context()),
		r.URL.Query().Get("organisation_id"), r.URL.Query().Get("complaint_id"), claims.Subject, manager)
	if err != nil {
		writeGrievanceError(w, err, "complaint_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}

func (s Server) grievanceReport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireGrievanceStore(w) {
		return
	}
	if _, ok := grievanceClaims(w, r, "grievance-manager", "privacy-admin"); !ok {
		return
	}
	report, err := s.Grievances.BuildReport(r.Context(), tenantIDFromContext(r.Context()),
		r.URL.Query().Get("organisation_id"))
	if err != nil {
		writeGrievanceError(w, err, "complaint_report")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"report": report})
}
