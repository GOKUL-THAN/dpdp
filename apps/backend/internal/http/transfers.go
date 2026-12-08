package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/transfers"
)

func (s Server) requireTransferStore(w nethttp.ResponseWriter) bool {
	if s.Transfers == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "transfer_store_not_configured")
		return false
	}
	return true
}

func requireTransferRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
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
	writeProblem(w, nethttp.StatusForbidden, "transfer_governance_role_required")
	return false
}

func writeTransferError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, transfers.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_input")
	case errors.Is(err, transfers.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "transfer_resource_not_found")
	case errors.Is(err, transfers.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "transfer_workflow_conflict")
	default:
		slog.Error("transfer operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "transfer_operation_failed")
	}
}

func (s Server) transfers(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Transfers.ListTransfers(r.Context(), tenantID, organisationID)
		if err != nil {
			writeTransferError(w, err, "list_transfers")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"transfers": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input transfers.TransferInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) ||
		(input.ParentTransferID != "" && !validUUID(input.ParentTransferID)) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer")
		return
	}
	if err := transfers.ValidateTransfer(input); err != nil {
		writeTransferError(w, err, "validate_transfer")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.CreateTransfer(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeTransferError(w, err, "create_transfer")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"transfer": item})
}

func (s Server) transferItem(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	transferID := strings.TrimPrefix(r.URL.Path, "/api/v1/transfers/")
	if !validUUID(transferID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_id")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	item, err := s.Transfers.GetTransfer(r.Context(), tenantIDFromContext(r.Context()), organisationID, transferID)
	if err != nil {
		writeTransferError(w, err, "get_transfer")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"transfer": item})
}

func (s Server) transferEvidence(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID, transferID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("transfer_id")
		if !validUUID(organisationID) || !validUUID(transferID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_transfer_required")
			return
		}
		items, err := s.Transfers.ListEvidence(r.Context(), tenantID, organisationID, transferID)
		if err != nil {
			writeTransferError(w, err, "list_transfer_evidence")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input transfers.EvidenceInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.TransferID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_evidence")
		return
	}
	if err := transfers.ValidateEvidence(input); err != nil {
		writeTransferError(w, err, "validate_transfer_evidence")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.AddEvidence(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeTransferError(w, err, "add_transfer_evidence")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": item})
}

func (s Server) transferRuleTemplates(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"templates": transfers.RuleTemplates()})
}

func (s Server) transferRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "legal-reviewer", "privacy-admin") {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Transfers.ListRules(r.Context(), tenantID, organisationID)
		if err != nil {
			writeTransferError(w, err, "list_transfer_rules")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rules": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input transfers.RuleInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_rule")
		return
	}
	if err := transfers.ValidateRule(input); err != nil {
		writeTransferError(w, err, "validate_transfer_rule")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.CreateRule(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeTransferError(w, err, "create_transfer_rule")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": item})
}

func (s Server) transferRuleReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) || !requireTransferRole(w, r, "legal-reviewer", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		RuleID         string `json:"rule_id"`
		Decision       string `json:"decision"`
		SourceVerified bool   `json:"source_verified"`
		Comments       string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.RuleID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_rule_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.ReviewRule(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, input.RuleID, claims.Subject, input.Decision, input.Comments, input.SourceVerified)
	if err != nil {
		writeTransferError(w, err, "review_transfer_rule")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": item})
}

func (s Server) transferRuleActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) || !requireTransferRole(w, r, "legal-reviewer", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		RuleID         string `json:"rule_id"`
		Active         *bool  `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.RuleID) || input.Active == nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_rule_activation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.ActivateRule(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, input.RuleID, claims.Subject, *input.Active)
	if err != nil {
		writeTransferError(w, err, "activate_transfer_rule")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": item})
}

func (s Server) transferEvaluate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		TransferID     string `json:"transfer_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.TransferID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_assessment")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.Evaluate(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject, input.TransferID)
	if err != nil {
		writeTransferError(w, err, "evaluate_transfer")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessment": item})
}

func (s Server) transferReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) || !requireTransferRole(w, r, "legal-reviewer", "privacy-admin") {
		return
	}
	var input transfers.ReviewInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.TransferID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_transfer_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Transfers.ReviewTransfer(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input)
	if err != nil {
		writeTransferError(w, err, "review_transfer")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"transfer": item})
}

func (s Server) transferAssessments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	organisationID, transferID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("transfer_id")
	if !validUUID(organisationID) || !validUUID(transferID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_transfer_required")
		return
	}
	items, err := s.Transfers.ListAssessments(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, transferID)
	if err != nil {
		writeTransferError(w, err, "list_transfer_assessments")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
}

func (s Server) transferHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) ||
		!requireTransferRole(w, r, "transfer-manager", "transfer-analyst", "legal-reviewer", "privacy-admin") {
		return
	}
	organisationID, transferID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("transfer_id")
	if !validUUID(organisationID) || !validUUID(transferID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_transfer_required")
		return
	}
	items, err := s.Transfers.ListEvents(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, transferID)
	if err != nil {
		writeTransferError(w, err, "list_transfer_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}

func (s Server) transferRuleHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireTransferStore(w) || !requireTransferRole(w, r, "legal-reviewer", "privacy-admin") {
		return
	}
	organisationID, ruleID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("rule_id")
	if !validUUID(organisationID) || !validUUID(ruleID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_rule_required")
		return
	}
	items, err := s.Transfers.ListRuleEvents(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, ruleID)
	if err != nil {
		writeTransferError(w, err, "list_transfer_rule_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}
