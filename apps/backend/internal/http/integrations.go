package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	nethttp "net/http"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/integrations"
)

func requireIntegrationRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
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
	writeProblem(w, nethttp.StatusForbidden, "integration_role_required")
	return false
}

func (s Server) requireIntegrationService(w nethttp.ResponseWriter) bool {
	if s.Integrations == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "integration_service_not_configured")
		return false
	}
	return true
}

func writeIntegrationError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, integrations.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_integration_input")
	case errors.Is(err, integrations.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "integration_resource_not_found")
	case errors.Is(err, integrations.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "integration_workflow_conflict")
	default:
		slog.Error("integration operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "integration_operation_failed")
	}
}

func (s Server) integrationConnectorTypes(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIntegrationService(w) ||
		!requireIntegrationRole(w, r, "integration-admin", "integration-operator", "privacy-admin") {
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"connector_types": integrations.ConnectorTypes(),
		"built_in_adapter_types": []integrations.ConnectorType{
			integrations.PostgreSQL, integrations.MySQL,
		},
		"permissions": []string{"read_metadata", "read_schema", "scan_locally"},
		"credential_reference_schemes": []string{
			"secret://", "vault://", "aws-sm://", "azure-kv://", "gcp-sm://",
		},
	})
}

func (s Server) integrationConnectors(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIntegrationService(w) {
		return
	}
	claims, _ := auth.Principal(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireIntegrationRole(w, r, "integration-admin", "integration-operator", "privacy-admin") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Integrations.ListConnectors(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeIntegrationError(w, err, "list_connectors")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"connectors": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireIntegrationRole(w, r, "integration-admin", "privacy-admin") {
		return
	}
	var input integrations.ConnectorInput
	if err := decodeIntegrationJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || integrations.ValidateConnectorInput(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_connector_registration")
		return
	}
	item, err := s.Integrations.CreateConnector(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeIntegrationError(w, err, "create_connector")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"connector": item})
}

func (s Server) integrationConnectorItem(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIntegrationService(w) ||
		!requireIntegrationRole(w, r, "integration-admin", "privacy-admin") {
		return
	}
	connectorID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/integrations/connectors/"), "/")
	if !validUUID(connectorID) || r.Method != nethttp.MethodPatch {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_connector_update")
		return
	}
	var input integrations.ConnectorUpdate
	if err := decodeIntegrationJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_connector_update")
		return
	}
	input.ConnectorID = connectorID
	claims, _ := auth.Principal(r.Context())
	item, err := s.Integrations.UpdateConnector(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeIntegrationError(w, err, "update_connector")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"connector": item})
}

func (s Server) integrationRuns(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIntegrationService(w) ||
		!requireIntegrationRole(w, r, "integration-admin", "integration-operator", "privacy-admin") {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	connectorID := r.URL.Query().Get("connector_id")
	if !validUUID(organisationID) || connectorID != "" && !validUUID(connectorID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_discovery_run_scope")
		return
	}
	items, err := s.Integrations.ListRuns(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, connectorID, 50)
	if err != nil {
		writeIntegrationError(w, err, "list_discovery_runs")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"runs": items})
}

func (s Server) integrationAudit(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIntegrationService(w) ||
		!requireIntegrationRole(w, r, "integration-admin", "integration-auditor", "privacy-admin") {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	connectorID := r.URL.Query().Get("connector_id")
	if !validUUID(organisationID) || connectorID != "" && !validUUID(connectorID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_integration_audit_scope")
		return
	}
	items, err := s.Integrations.ListAudit(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, connectorID, 100)
	if err != nil {
		writeIntegrationError(w, err, "list_integration_audit")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}

func (s Server) integrationAgentClaim(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireIntegrationService(w) || !requireIntegrationRole(w, r, "integration-agent") {
		return
	}
	var request struct {
		OrganisationID string `json:"organisation_id"`
	}
	if err := decodeIntegrationJSON(w, r, &request); err != nil || !validUUID(request.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_agent_scope")
		return
	}
	claims, _ := auth.Principal(r.Context())
	items, err := s.Integrations.ClaimDueRuns(r.Context(), tenantIDFromContext(r.Context()),
		request.OrganisationID, claims.Subject)
	if err != nil {
		writeIntegrationError(w, err, "claim_discovery_runs")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"runs": items})
}

func (s Server) integrationAgentRun(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireIntegrationService(w) || !requireIntegrationRole(w, r, "integration-agent") {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/integrations/agent/runs/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !validUUID(parts[0]) {
		writeProblem(w, nethttp.StatusNotFound, "integration_agent_route_not_found")
		return
	}
	var organisationID string
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	claims, _ := auth.Principal(r.Context())
	switch parts[1] {
	case "report":
		var report integrations.DiscoveryReport
		if err := decodeIntegrationJSON(w, r, &report); err != nil ||
			integrations.ValidateDiscoveryReport(report) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_discovery_report")
			return
		}
		organisationID = r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		run, err := s.Integrations.CompleteRun(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, claims.Subject, parts[0], report)
		if err != nil {
			writeIntegrationError(w, err, "complete_discovery_run")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"run": run})
	case "fail":
		var request struct {
			OrganisationID string `json:"organisation_id"`
			ErrorCode      string `json:"error_code"`
		}
		if err := decodeIntegrationJSON(w, r, &request); err != nil ||
			!validUUID(request.OrganisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_discovery_failure")
			return
		}
		run, err := s.Integrations.FailRun(r.Context(), tenantIDFromContext(r.Context()),
			request.OrganisationID, claims.Subject, parts[0], request.ErrorCode)
		if err != nil {
			writeIntegrationError(w, err, "fail_discovery_run")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"run": run})
	default:
		writeProblem(w, nethttp.StatusNotFound, "integration_agent_route_not_found")
	}
}

func decodeIntegrationJSON(w nethttp.ResponseWriter, r *nethttp.Request, target any) error {
	decoder := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return fmt.Errorf("multiple JSON values are not allowed")
	}
	return nil
}
