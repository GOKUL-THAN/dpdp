package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/security"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func (s Server) requireSecurityStore(w nethttp.ResponseWriter) bool {
	if s.Security == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "security_store_not_configured")
		return false
	}
	return true
}

func (s Server) requireSecurityRole(w nethttp.ResponseWriter, r *nethttp.Request, organisationID string, roles ...string) bool {
	if !s.requireSecurityStore(w) {
		return false
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return false
	}
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return false
	}
	if auth.ContainsRole(claims.Roles, "privacy-admin") {
		return true
	}
	tenantID := tenantIDFromContext(r.Context())
	owner, err := s.Security.IsTenantOwner(r.Context(), tenantID, organisationID, claims.Subject)
	if err != nil {
		writeSecurityError(w, err, "check_security_tenant_owner")
		return false
	}
	if owner {
		return true
	}
	for _, role := range roles {
		allowed, roleErr := s.Security.HasRole(r.Context(), tenantID, organisationID, claims.Subject, role)
		if roleErr != nil {
			writeSecurityError(w, roleErr, "check_security_role")
			return false
		}
		if allowed {
			return true
		}
	}
	writeProblem(w, nethttp.StatusForbidden, "security_role_required")
	return false
}

func requireSecurityMFA(w nethttp.ResponseWriter, r *nethttp.Request) bool {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return false
	}
	if !claims.MFA {
		writeProblem(w, nethttp.StatusForbidden, "mfa_required")
		return false
	}
	return true
}

func writeSecurityError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, security.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_input")
	case errors.Is(err, security.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "security_resource_not_found")
	case errors.Is(err, security.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "security_workflow_conflict")
	default:
		slog.Error("security management operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "security_operation_failed")
	}
}

func (s Server) securityResources(w nethttp.ResponseWriter, r *nethttp.Request) {
	organisationID := r.URL.Query().Get("organisation_id")
	switch r.Method {
	case nethttp.MethodGet:
		if !s.requireSecurityRole(w, r, organisationID,
			"security-reader", "security-analyst", "security-auditor", "security-operator", "security-admin") {
			return
		}
		items, err := s.Security.ListResources(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, r.URL.Query().Get("kind"))
		if err != nil {
			writeSecurityError(w, err, "list_security_resources")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"resources": items})
	case nethttp.MethodPost:
		var input security.ResourceInput
		if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateResource(input) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_security_resource")
			return
		}
		roles := []string{"security-analyst", "security-operator", "security-admin"}
		if isPrivilegedResourceKind(input.Kind) {
			roles = []string{"security-admin"}
		}
		if !s.requireSecurityRole(w, r, input.OrganisationID, roles...) {
			return
		}
		claims, _ := auth.Principal(r.Context())
		item, err := s.Security.CreateResource(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
		if err != nil {
			writeSecurityError(w, err, "create_security_resource")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"resource": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func isPrivilegedResourceKind(kind string) bool {
	switch kind {
	case "security_policy", "control_assessment", "siem_integration", "masking_policy", "tokenization_policy":
		return true
	default:
		return false
	}
}

func (s Server) securityResourceAction(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.ResourceActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateResourceAction(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_resource_action")
		return
	}
	if !s.requireSecurityRole(w, r, input.OrganisationID,
		"security-analyst", "security-operator", "security-admin") {
		return
	}
	item, err := s.Security.GetResource(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, input.ResourceID)
	if err != nil {
		writeSecurityError(w, err, "get_security_resource")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if item.Status == "pending_review" {
		if !requireSecurityMFA(w, r) ||
			!s.requireSecurityRole(w, r, input.OrganisationID, "security-admin") {
			return
		}
	}
	updated, err := s.Security.TransitionResource(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeSecurityError(w, err, "transition_security_resource")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"resource": updated})
}

func (s Server) securityAccess(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !s.requireSecurityRole(w, r, organisationID, "security-admin", "security-auditor") {
			return
		}
		items, err := s.Security.ListAccessRequests(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeSecurityError(w, err, "list_security_access_requests")
			return
		}
		assignments, err := s.Security.ListAccessAssignments(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeSecurityError(w, err, "list_security_access_assignments")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{
			"access_requests": items, "assignments": assignments,
		})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.AccessRequestInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateAccessRequest(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_access_request")
		return
	}
	roles := []string{"security-admin"}
	if input.Privileged {
		if !requireSecurityMFA(w, r) {
			return
		}
	}
	if !s.requireSecurityRole(w, r, input.OrganisationID, roles...) {
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Security.RequestAccess(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeSecurityError(w, err, "request_security_access")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"access_request": item})
}

func (s Server) securityRoles(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireSecurityRole(w, r, r.URL.Query().Get("organisation_id"),
		"security-reader", "security-admin", "security-auditor") {
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"roles": security.Roles()})
}

func (s Server) securityAccessReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.AccessReviewInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateAccessReview(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_access_review")
		return
	}
	if !requireSecurityMFA(w, r) ||
		!s.requireSecurityRole(w, r, input.OrganisationID, "security-admin") {
		return
	}
	if input.Decision == "approved" {
		requests, err := s.Security.ListAccessRequests(r.Context(), tenantIDFromContext(r.Context()), input.OrganisationID)
		if err != nil {
			writeSecurityError(w, err, "lookup_security_access_request")
			return
		}
		for _, request := range requests {
			if request.ID == input.RequestID && request.Privileged {
				if s.Admin == nil || !s.Admin.Enabled() {
					writeProblem(w, nethttp.StatusServiceUnavailable, "keycloak_admin_not_configured")
					return
				}
				mfaReady, mfaErr := s.Admin.RequireUserMFA(r.Context(), request.Subject)
				if mfaErr != nil {
					slog.Error("failed to require MFA before privileged access grant", "error", mfaErr)
					writeProblem(w, nethttp.StatusBadGateway, "mfa_enforcement_failed")
					return
				}
				if !mfaReady {
					writeProblem(w, nethttp.StatusConflict, "target_mfa_setup_required")
					return
				}
				input.MFAEnforced = true
				break
			}
		}
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Security.ReviewAccess(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeSecurityError(w, err, "review_security_access")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"access_request": item})
}

func (s Server) securityAccessRevoke(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		Subject        string `json:"subject"`
		RoleCode       string `json:"role_code"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || strings.TrimSpace(input.Subject) == "" ||
		len(input.Subject) > 200 || !security.IsRoleCode(input.RoleCode) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_access_revocation")
		return
	}
	if !requireSecurityMFA(w, r) ||
		!s.requireSecurityRole(w, r, input.OrganisationID, "security-admin") {
		return
	}
	claims, _ := auth.Principal(r.Context())
	if err := s.Security.RevokeAccess(r.Context(), tenantIDFromContext(r.Context()), claims.Subject,
		input.OrganisationID, input.Subject, input.RoleCode); err != nil {
		writeSecurityError(w, err, "revoke_security_access")
		return
	}
	w.WriteHeader(nethttp.StatusNoContent)
}

func (s Server) securityEvents(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !s.requireSecurityRole(w, r, organisationID,
			"security-reader", "security-analyst", "security-auditor", "security-operator", "security-admin", "security-ingest") {
			return
		}
		var after time.Time
		if raw := r.URL.Query().Get("after"); raw != "" {
			parsed, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				writeProblem(w, nethttp.StatusBadRequest, "invalid_event_cursor")
				return
			}
			after = parsed
		}
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 500 {
				writeProblem(w, nethttp.StatusBadRequest, "invalid_event_limit")
				return
			}
			limit = parsed
		}
		items, err := s.Security.ListEvents(r.Context(), tenantIDFromContext(r.Context()),
			security.EventFilter{OrganisationID: organisationID, After: after, Limit: limit})
		if err != nil {
			writeSecurityError(w, err, "list_security_events")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.SecurityEventInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateSecurityEvent(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_event")
		return
	}
	if !s.requireSecurityRole(w, r, input.OrganisationID,
		"security-analyst", "security-operator", "security-admin", "security-ingest") {
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Security.CreateEvent(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeSecurityError(w, err, "ingest_security_event")
		return
	}
	trace.SpanFromContext(r.Context()).AddEvent("security.event.ingested",
		trace.WithAttributes(attribute.String("security.event.source", item.Source),
			attribute.String("security.event.type", item.EventType),
			attribute.String("security.event.severity", item.Severity)))
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"event": item})
}

func (s Server) securityEventAck(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.EventAckInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateEventAck(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_security_event_acknowledgement")
		return
	}
	if !s.requireSecurityRole(w, r, input.OrganisationID, "security-analyst", "security-operator", "security-admin") {
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Security.AcknowledgeEvent(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeSecurityError(w, err, "acknowledge_security_event")
		return
	}
	trace.SpanFromContext(r.Context()).AddEvent("security.event.acknowledged",
		trace.WithAttributes(attribute.String("security.event.id", item.ID),
			attribute.String("security.event.severity", item.Severity)))
	writeJSON(w, nethttp.StatusOK, map[string]any{"event": item})
}

func (s Server) securityAudit(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !s.requireSecurityRole(w, r, organisationID, "security-auditor", "security-admin") {
		return
	}
	items, err := s.Security.ListAudit(r.Context(), tenantIDFromContext(r.Context()), organisationID, 100)
	if err != nil {
		writeSecurityError(w, err, "list_security_audit")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}

func (s Server) securityMask(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.MaskInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateMaskInput(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_masking_request")
		return
	}
	if !s.requireSecurityRole(w, r, r.URL.Query().Get("organisation_id"), "security-analyst", "security-admin") {
		return
	}
	if !requireSecurityMFA(w, r) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, nethttp.StatusOK, security.MaskOutput{Masked: security.Mask(input.Value, input.VisibleEnd)})
}

func (s Server) securityTokenize(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input security.TokenizeInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || security.ValidateTokenizeInput(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_tokenization_request")
		return
	}
	if s.Tokenizer == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "key_management_not_configured")
		return
	}
	if !s.requireSecurityRole(w, r, r.URL.Query().Get("organisation_id"), "security-analyst", "security-admin") {
		return
	}
	if !requireSecurityMFA(w, r) {
		return
	}
	output, err := s.Tokenizer.Tokenize(r.Context(), tenantIDFromContext(r.Context()), input.Value)
	if err != nil {
		writeSecurityError(w, err, "tokenize_security_value")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, nethttp.StatusOK, output)
}

func (s Server) securityKeyStatus(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if s.Tokenizer == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "key_management_not_configured")
		return
	}
	if !s.requireSecurityRole(w, r, r.URL.Query().Get("organisation_id"), "security-admin", "security-auditor") {
		return
	}
	if !requireSecurityMFA(w, r) {
		return
	}
	metadata, err := s.Tokenizer.KeyStatus(r.Context())
	if err != nil {
		writeSecurityError(w, err, "read_security_key_status")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"key": metadata})
}
