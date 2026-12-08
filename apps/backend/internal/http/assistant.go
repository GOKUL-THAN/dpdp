package http

import (
	"encoding/json"
	"errors"
	"io"
	nethttp "net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/global-privacy-os/backend/internal/assistant"
	"github.com/global-privacy-os/backend/internal/auth"
)

const maxAssistantRequestBytes = 1 << 20

func (s Server) assistantAsk(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAssistantService(w) || !s.requireAssistantRole(w, r, "assistant-user", "assistant-curator", "assistant-reviewer", "privacy-admin") {
		return
	}
	if !requireSecurityMFA(w, r) {
		return
	}
	var request assistant.SearchRequest
	if err := decodeAssistantJSON(w, r, &request); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_assistant_request")
		return
	}
	if _, err := uuid.Parse(request.OrganisationID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	roles := assistantEffectiveRoles(claims)
	answer, err := s.Assistant.Ask(r.Context(), assistant.SearchScope{
		TenantID: tenantIDFromContext(r.Context()), OrganisationID: request.OrganisationID,
		Subject: claims.Subject, Roles: roles,
	}, request)
	if err != nil {
		writeAssistantError(w, err, "assistant_request_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"answer": answer})
}

func (s Server) assistantDocuments(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodGet && r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAssistantService(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		if !s.requireAssistantRole(w, r, "assistant-curator", "assistant-reviewer", "privacy-admin") {
			return
		}
		organisationID := strings.TrimSpace(r.URL.Query().Get("organisation_id"))
		if _, err := uuid.Parse(organisationID); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		documents, err := s.Assistant.ListDocuments(r.Context(),
			tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeAssistantError(w, err, "assistant_document_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"documents": documents})
		return
	}
	if !s.requireAssistantRole(w, r, "assistant-curator", "privacy-admin") ||
		!requireSecurityMFA(w, r) {
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	var input assistant.DocumentInput
	if err := decodeAssistantJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_assistant_document")
		return
	}
	if _, err := uuid.Parse(input.OrganisationID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	document, err := s.Assistant.Ingest(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeAssistantError(w, err, "assistant_document_ingestion_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"document": document})
}

func (s Server) assistantDocumentReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAssistantService(w) ||
		!s.requireAssistantRole(w, r, "assistant-reviewer", "privacy-admin") ||
		!requireSecurityMFA(w, r) {
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	var review assistant.DocumentReview
	if err := decodeAssistantJSON(w, r, &review); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_assistant_document_review")
		return
	}
	if _, err := uuid.Parse(review.OrganisationID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if _, err := uuid.Parse(review.DocumentID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "assistant_document_id_required")
		return
	}
	document, err := s.Assistant.ReviewDocument(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject, review)
	if err != nil {
		writeAssistantError(w, err, "assistant_document_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"document": document})
}

func (s Server) assistantAnswers(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAssistantService(w) ||
		!s.requireAssistantRole(w, r, "assistant-reviewer", "privacy-admin") ||
		!requireSecurityMFA(w, r) {
		return
	}
	organisationID := strings.TrimSpace(r.URL.Query().Get("organisation_id"))
	if _, err := uuid.Parse(organisationID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	drafts, err := s.Assistant.ListDrafts(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeAssistantError(w, err, "assistant_draft_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"drafts": drafts})
}

func (s Server) assistantAnswerReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireAssistantService(w) ||
		!s.requireAssistantRole(w, r, "assistant-reviewer", "privacy-admin") ||
		!requireSecurityMFA(w, r) {
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	var review assistant.DraftReview
	if err := decodeAssistantJSON(w, r, &review); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_assistant_draft_review")
		return
	}
	if _, err := uuid.Parse(review.OrganisationID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if _, err := uuid.Parse(review.DraftID); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "assistant_draft_id_required")
		return
	}
	draft, err := s.Assistant.ReviewDraft(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject, review)
	if err != nil {
		writeAssistantError(w, err, "assistant_draft_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"draft": draft})
}

func (s Server) requireAssistantService(w nethttp.ResponseWriter) bool {
	if s.Assistant == nil || !s.Assistant.Enabled() {
		writeProblem(w, nethttp.StatusServiceUnavailable, "privacy_assistant_not_configured")
		return false
	}
	return true
}

func (s Server) requireAssistantRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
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
	writeProblem(w, nethttp.StatusForbidden, "assistant_role_required")
	return false
}

func assistantEffectiveRoles(claims auth.Claims) []string {
	roles := append([]string(nil), claims.Roles...)
	if auth.ContainsRole(claims.Roles, "assistant-curator") ||
		auth.ContainsRole(claims.Roles, "assistant-reviewer") ||
		auth.ContainsRole(claims.Roles, "privacy-admin") {
		if !auth.ContainsRole(roles, "assistant-user") {
			roles = append(roles, "assistant-user")
		}
	}
	return roles
}

func decodeAssistantJSON(w nethttp.ResponseWriter, r *nethttp.Request, destination any) error {
	r.Body = nethttp.MaxBytesReader(w, r.Body, maxAssistantRequestBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		var maxBytesError *nethttp.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return errors.New("assistant request body exceeds configured limit")
		}
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return errors.New("multiple JSON values are not allowed")
	}
	return nil
}

func writeAssistantError(w nethttp.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, assistant.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_assistant_input")
	case errors.Is(err, assistant.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "assistant_resource_not_found")
	case errors.Is(err, assistant.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "assistant_workflow_conflict")
	case errors.Is(err, assistant.ErrUnavailable):
		writeProblem(w, nethttp.StatusServiceUnavailable, "privacy_assistant_not_configured")
	default:
		writeProblem(w, nethttp.StatusBadGateway, fallback)
	}
}
