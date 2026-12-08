package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strconv"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/workflows"
)

func requireWorkflowRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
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
	writeProblem(w, nethttp.StatusForbidden, "workflow_role_required")
	return false
}

func (s Server) requireWorkflowService(w nethttp.ResponseWriter) bool {
	if s.Workflows == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "workflow_service_not_configured")
		return false
	}
	return true
}

func writeWorkflowError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, workflows.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_input")
	case errors.Is(err, workflows.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "workflow_resource_not_found")
	case errors.Is(err, workflows.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "workflow_state_conflict")
	default:
		slog.Error("workflow operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "workflow_operation_failed")
	}
}

func (s Server) workflowDefinitions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireWorkflowService(w) {
		return
	}
	claims, _ := auth.Principal(r.Context())
	tenantID := tenantIDFromContext(r.Context())
	switch r.Method {
	case nethttp.MethodGet:
		if !requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Workflows.ListDefinitions(r.Context(), tenantID, organisationID)
		if err != nil {
			writeWorkflowError(w, err, "list_definitions")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"workflows": items})
	case nethttp.MethodPost:
		if !requireWorkflowRole(w, r, "workflow-admin", "privacy-admin") {
			return
		}
		var input workflows.WorkflowDefinitionInput
		if err := decodeIntegrationJSON(w, r, &input); err != nil ||
			!validUUID(input.OrganisationID) || workflows.ValidateDefinition(input) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_definition")
			return
		}
		item, err := s.Workflows.CreateDefinition(r.Context(), tenantID, claims.Subject, input)
		if err != nil {
			writeWorkflowError(w, err, "create_definition")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"workflow": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) workflowDefinitionItem(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireWorkflowService(w) ||
		!requireWorkflowRole(w, r, "workflow-admin", "privacy-admin") {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/workflows/definitions/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[1] != "enabled" || !validUUID(parts[0]) ||
		r.Method != nethttp.MethodPatch {
		writeProblem(w, nethttp.StatusNotFound, "workflow_route_not_found")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		Enabled        bool   `json:"enabled"`
	}
	if err := decodeIntegrationJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_status")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Workflows.SetDefinitionEnabled(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject, input.OrganisationID,
		parts[0], input.Enabled)
	if err != nil {
		writeWorkflowError(w, err, "set_definition_enabled")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"workflow": item})
}

func (s Server) workflowTemplates(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireWorkflowService(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	switch r.Method {
	case nethttp.MethodGet:
		if !requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Workflows.ListNotificationTemplates(r.Context(), tenantID, organisationID)
		if err != nil {
			writeWorkflowError(w, err, "list_notification_templates")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"templates": items})
	case nethttp.MethodPost:
		claims, _ := auth.Principal(r.Context())
		if !requireWorkflowRole(w, r, "workflow-admin", "privacy-admin") {
			return
		}
		var input workflows.NotificationTemplateInput
		if err := decodeIntegrationJSON(w, r, &input); err != nil ||
			!validUUID(input.OrganisationID) || workflows.ValidateNotificationTemplate(input) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_notification_template")
			return
		}
		item, err := s.Workflows.CreateNotificationTemplate(r.Context(), tenantID, claims.Subject, input)
		if err != nil {
			writeWorkflowError(w, err, "create_notification_template")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"template": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) workflowEvents(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireWorkflowService(w) ||
		!requireWorkflowRole(w, r, "workflow-operator", "workflow-worker", "privacy-admin") {
		return
	}
	var input workflows.EventInput
	if err := decodeIntegrationJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || workflows.ValidateEvent(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_event")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if err := s.Workflows.EmitEvent(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input); err != nil {
		writeWorkflowError(w, err, "emit_event")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"status": "queued"})
}

func (s Server) workflowRuns(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireWorkflowService(w) ||
		!requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	workflowID := r.URL.Query().Get("workflow_id")
	if !validUUID(organisationID) || workflowID != "" && !validUUID(workflowID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_scope")
		return
	}
	limit, ok := queryLimit(r, 50, 100)
	if !ok {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_limit")
		return
	}
	items, err := s.Workflows.ListRuns(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, workflowID, limit)
	if err != nil {
		writeWorkflowError(w, err, "list_runs")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"runs": items})
}

func (s Server) workflowTasks(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireWorkflowService(w) {
		return
	}
	claims, _ := auth.Principal(r.Context())
	tenantID := tenantIDFromContext(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	if r.Method == nethttp.MethodGet {
		if !requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
			return
		}
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		includeAll := r.URL.Query().Get("all") == "true"
		if includeAll && !requireWorkflowRole(w, r, "workflow-admin", "workflow-operator", "privacy-admin") {
			return
		}
		limit, ok := queryLimit(r, 100, 200)
		if !ok {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_limit")
			return
		}
		items, err := s.Workflows.ListTasks(r.Context(), tenantID, organisationID,
			claims.Subject, includeAll, limit)
		if err != nil {
			writeWorkflowError(w, err, "list_tasks")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"tasks": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireWorkflowRole(w, r, "workflow-user", "workflow-approver",
		"workflow-admin", "privacy-admin") {
		return
	}
	taskID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/workflows/tasks/"), "/")
	if !validUUID(taskID) || !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_task_scope")
		return
	}
	var action workflows.TaskAction
	if err := decodeIntegrationJSON(w, r, &action); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_task_action")
		return
	}
	item, err := s.Workflows.ApplyTaskAction(r.Context(), tenantID, organisationID,
		claims.Subject, taskID, action)
	if err != nil {
		writeWorkflowError(w, err, "apply_task_action")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"task": item})
}

func (s Server) workflowHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireWorkflowService(w) ||
		!requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	runID := r.URL.Query().Get("run_id")
	if !validUUID(organisationID) || runID != "" && !validUUID(runID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_history_scope")
		return
	}
	limit, ok := queryLimit(r, 100, 200)
	if !ok {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_limit")
		return
	}
	items, err := s.Workflows.ListHistory(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, runID, limit)
	if err != nil {
		writeWorkflowError(w, err, "list_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"history": items})
}

func (s Server) workflowConfigurationHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireWorkflowService(w) ||
		!requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	limit, ok := queryLimit(r, 100, 200)
	if !ok {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_limit")
		return
	}
	items, err := s.Workflows.ListConfigurationHistory(r.Context(),
		tenantIDFromContext(r.Context()), organisationID, limit)
	if err != nil {
		writeWorkflowError(w, err, "list_configuration_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"history": items})
}

func (s Server) workflowNotifications(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireWorkflowService(w) {
		return
	}
	claims, _ := auth.Principal(r.Context())
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireWorkflowRole(w, r, "workflow-admin", "workflow-operator",
			"workflow-user", "workflow-approver", "privacy-admin") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		limit, ok := queryLimit(r, 50, 100)
		if !ok {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_limit")
			return
		}
		items, err := s.Workflows.ListNotifications(r.Context(), tenantID, organisationID,
			claims.Subject, limit)
		if err != nil {
			writeWorkflowError(w, err, "list_notifications")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"notifications": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireWorkflowRole(w, r, "workflow-user", "workflow-approver",
		"workflow-admin", "privacy-admin") {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/workflows/notifications/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[1] != "read" || !validUUID(parts[0]) {
		writeProblem(w, nethttp.StatusNotFound, "workflow_notification_route_not_found")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
	}
	if err := decodeIntegrationJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_notification_scope")
		return
	}
	err := s.Workflows.MarkNotificationRead(r.Context(), tenantID, input.OrganisationID,
		claims.Subject, parts[0])
	if err != nil {
		writeWorkflowError(w, err, "mark_notification_read")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"status": "read"})
}

func (s Server) workflowWorkerProcess(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireWorkflowService(w) ||
		!requireWorkflowRole(w, r, "workflow-worker", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		Limit          int    `json:"limit"`
	}
	if err := decodeIntegrationJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_workflow_worker_scope")
		return
	}
	if input.Limit == 0 {
		input.Limit = 50
	}
	claims, _ := auth.Principal(r.Context())
	summary, err := s.Workflows.ProcessTenant(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject, input.Limit)
	if err != nil {
		writeWorkflowError(w, err, "process_tenant")
		return
	}
	writeJSON(w, nethttp.StatusOK, summary)
}

func queryLimit(r *nethttp.Request, fallback, maximum int) (int, bool) {
	value := r.URL.Query().Get("limit")
	if value == "" {
		return fallback, true
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > maximum {
		return 0, false
	}
	return limit, true
}
