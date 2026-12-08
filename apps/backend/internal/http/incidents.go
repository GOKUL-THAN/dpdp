package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/incidents"
)

func (s Server) requireIncidentStore(w nethttp.ResponseWriter) bool {
	if s.Incidents == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "incident_store_not_configured")
		return false
	}
	return true
}

func requireIncidentRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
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
	writeProblem(w, nethttp.StatusForbidden, "incident_role_required")
	return false
}

func writeIncidentError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, incidents.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_incident_input")
	case errors.Is(err, incidents.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "incident_resource_not_found")
	case errors.Is(err, incidents.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "incident_workflow_conflict")
	default:
		slog.Error("incident operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "incident_operation_failed")
	}
}

func (s Server) incidents(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Incidents.ListIncidents(r.Context(), tenantID, organisationID)
		if err != nil {
			writeIncidentError(w, err, "list_incidents")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"incidents": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input incidents.IncidentInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) ||
		(input.AlertID != "" && !validUUID(input.AlertID)) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_incident")
		return
	}
	if err := incidents.ValidateIncident(input); err != nil {
		writeIncidentError(w, err, "validate_incident")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.CreateIncident(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeIncidentError(w, err, "create_incident")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"incident": item})
}

func (s Server) incidentActions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		incidents.WorkflowAction
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.IncidentID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_incident_action")
		return
	}
	if err := incidents.ValidateWorkflowAction(input.WorkflowAction); err != nil {
		writeIncidentError(w, err, "validate_incident_action")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.ApplyAction(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject, input.WorkflowAction)
	if err != nil {
		writeIncidentError(w, err, "apply_incident_action")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"incident": item})
}

func (s Server) incidentAlerts(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIncidentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		if !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Incidents.ListAlerts(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeIncidentError(w, err, "list_alerts")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"alerts": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireIncidentRole(w, r, "incident-ingest", "incident-responder", "privacy-admin") {
		return
	}
	var input incidents.AlertInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) ||
		(input.IncidentID != "" && !validUUID(input.IncidentID)) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_incident_alert")
		return
	}
	if err := incidents.ValidateAlert(input); err != nil {
		writeIncidentError(w, err, "validate_alert")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.IngestAlert(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeIncidentError(w, err, "ingest_alert")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"alert": item})
}

func (s Server) incidentTargets(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
		return
	}
	tenantID, organisationID := tenantIDFromContext(r.Context()), r.URL.Query().Get("organisation_id")
	if r.Method == nethttp.MethodGet {
		incidentID := r.URL.Query().Get("incident_id")
		if !validUUID(organisationID) || !validUUID(incidentID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_incident_required")
			return
		}
		items, err := s.Incidents.ListTargets(r.Context(), tenantID, organisationID, incidentID)
		if err != nil {
			writeIncidentError(w, err, "list_targets")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"targets": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		incidents.TargetInput
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.IncidentID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_incident_target")
		return
	}
	if err := incidents.ValidateTarget(input.TargetInput); err != nil {
		writeIncidentError(w, err, "validate_target")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.AddTarget(r.Context(), tenantID, claims.Subject, input.OrganisationID, input.TargetInput)
	if err != nil {
		writeIncidentError(w, err, "add_target")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"target": item})
}

func (s Server) incidentEvents(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
		return
	}
	organisationID, incidentID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("incident_id")
	if !validUUID(organisationID) || !validUUID(incidentID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_incident_required")
		return
	}
	items, err := s.Incidents.ListEvents(r.Context(), tenantIDFromContext(r.Context()), organisationID, incidentID)
	if err != nil {
		writeIncidentError(w, err, "list_events")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}

func (s Server) incidentEvidence(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID, incidentID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("incident_id")
		if !validUUID(organisationID) || !validUUID(incidentID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_incident_required")
			return
		}
		items, err := s.Incidents.ListEvidence(r.Context(), tenantID, organisationID, incidentID)
		if err != nil {
			writeIncidentError(w, err, "list_evidence")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		incidents.EvidenceInput
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.IncidentID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_incident_evidence")
		return
	}
	if err := incidents.ValidateEvidence(input.EvidenceInput); err != nil {
		writeIncidentError(w, err, "validate_evidence")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.AddEvidence(r.Context(), tenantID, claims.Subject, input.OrganisationID, input.EvidenceInput)
	if err != nil {
		writeIncidentError(w, err, "add_evidence")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": item})
}

func (s Server) incidentRuleTemplates(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireIncidentRole(w, r, "incident-responder", "privacy-admin", "legal-reviewer") {
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"templates": incidents.NotificationRuleTemplates(),
	})
}

func (s Server) incidentRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIncidentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		if !requireIncidentRole(w, r, "incident-responder", "privacy-admin", "legal-reviewer") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Incidents.ListRules(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, r.URL.Query().Get("jurisdiction_code"))
		if err != nil {
			writeIncidentError(w, err, "list_notification_rules")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rules": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireIncidentRole(w, r, "privacy-admin") {
		return
	}
	var input incidents.RuleInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notification_rule")
		return
	}
	if err := incidents.ValidateRule(input); err != nil {
		writeIncidentError(w, err, "validate_notification_rule")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.CreateRule(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeIncidentError(w, err, "create_notification_rule")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": item})
}

func (s Server) incidentRuleReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "legal-reviewer") {
		return
	}
	var input struct {
		ID             string `json:"id"`
		Approved       bool   `json:"approved"`
		SourceVerified bool   `json:"source_verified"`
		Comments       string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notification_rule_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.ReviewRule(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Approved, input.SourceVerified, input.Comments)
	if err != nil {
		writeIncidentError(w, err, "review_notification_rule")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": item})
}

func (s Server) incidentRuleActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIncidentStore(w) || !requireIncidentRole(w, r, "legal-reviewer") {
		return
	}
	var input struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notification_rule_activation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.ActivateRule(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Active)
	if err != nil {
		writeIncidentError(w, err, "activate_notification_rule")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": item})
}

func (s Server) incidentObligations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIncidentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		if !requireIncidentRole(w, r, "incident-responder", "privacy-admin", "legal-reviewer") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		incidentID := r.URL.Query().Get("incident_id")
		if !validUUID(organisationID) || (incidentID != "" && !validUUID(incidentID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_incident_obligation_filter")
			return
		}
		items, err := s.Incidents.ListObligations(r.Context(), tenantIDFromContext(r.Context()), organisationID, incidentID)
		if err != nil {
			writeIncidentError(w, err, "list_notification_obligations")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"obligations": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
		return
	}
	var input incidents.ObligationInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.IncidentID) || !validUUID(input.RuleID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notification_obligation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.CreateObligation(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeIncidentError(w, err, "create_notification_obligation")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"obligation": item})
}

func (s Server) incidentObligationAction(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIncidentStore(w) {
		return
	}
	var input incidents.ObligationAction
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notification_action")
		return
	}
	switch input.Action {
	case "approve", "not_required":
		if !requireIncidentRole(w, r, "legal-reviewer") {
			return
		}
	case "request_extension":
		if !requireIncidentRole(w, r, "incident-responder", "privacy-admin") {
			return
		}
	case "record_extension_granted":
		if !requireIncidentRole(w, r, "legal-reviewer") {
			return
		}
	case "record_sent":
		if !requireIncidentRole(w, r, "incident-notifier", "privacy-admin") {
			return
		}
	default:
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notification_action")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Incidents.ApplyObligationAction(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeIncidentError(w, err, "apply_notification_action")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"obligation": item})
}
