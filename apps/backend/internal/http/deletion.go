package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/deletion"
	"github.com/global-privacy-os/backend/internal/retention"
)

func (s Server) requireDeletionStore(w nethttp.ResponseWriter) bool {
	if s.Deletion == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "deletion_store_not_configured")
		return false
	}
	return true
}

func (s Server) requireDeletionAdministrator(w nethttp.ResponseWriter, r *nethttp.Request) bool {
	if !s.requirePrivacyAdmin(w, r) {
		return false
	}
	return true
}

func (s Server) requireDeletionOperator(w nethttp.ResponseWriter, r *nethttp.Request) bool {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return false
	}
	if !auth.ContainsRole(claims.Roles, "deletion-operator") {
		writeProblem(w, nethttp.StatusForbidden, "deletion_operator_role_required")
		return false
	}
	return true
}

func writeDeletionError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, deletion.ErrInvalidInput), errors.Is(err, retention.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_deletion_input")
	case errors.Is(err, deletion.ErrNotFound), errors.Is(err, retention.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "deletion_resource_not_found")
	case errors.Is(err, deletion.ErrConflict), errors.Is(err, retention.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "deletion_policy_or_workflow_blocked")
	default:
		slog.Error("deletion operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "deletion_operation_failed")
	}
}

func (s Server) deletionConnectors(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Deletion.ListConnectors(r.Context(), tenantID, organisationID)
		if err != nil {
			writeDeletionError(w, err, "list_connectors")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"connectors": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input deletion.ConnectorInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.AssetID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_deletion_connector")
		return
	}
	if err := deletion.ValidateConnector(input); err != nil {
		writeDeletionError(w, err, "validate_connector")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Deletion.CreateConnector(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeDeletionError(w, err, "create_connector")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"connector": item})
}

func (s Server) deletionConnectorActive(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	var input struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_connector_status_update")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Deletion.SetConnectorActive(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Active)
	if err != nil {
		writeDeletionError(w, err, "set_connector_active")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"connector": item})
}

func (s Server) deletionRequests(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Deletion.ListRequests(r.Context(), tenantID, organisationID)
		if err != nil {
			writeDeletionError(w, err, "list_requests")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"requests": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input deletion.RequestInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.LifecycleID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_deletion_request")
		return
	}
	if err := deletion.ValidateRequest(input); err != nil {
		writeDeletionError(w, err, "validate_request")
		return
	}
	for _, target := range input.Targets {
		if !validUUID(target.ConnectorID) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_deletion_connector_reference")
			return
		}
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Deletion.CreateRequest(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeDeletionError(w, err, "create_request")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"request": item})
}

func (s Server) deletionRequestReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	if s.Retention == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "retention_store_not_configured")
		return
	}
	var input struct {
		ID             string `json:"id"`
		OrganisationID string `json:"organisation_id"`
		Decision       string `json:"decision"`
		Comments       string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.ID) || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_deletion_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if input.Decision == "approve" {
		requests, err := s.findDeletionRequest(r, input.OrganisationID, input.ID)
		if err != nil {
			writeDeletionError(w, err, "load_request_for_review")
			return
		}
		decision, err := s.Retention.Evaluate(r.Context(), tenantIDFromContext(r.Context()), claims.Subject,
			retention.EvaluationInput{
				OrganisationID: requests.OrganisationID,
				LifecycleID:    requests.LifecycleID,
			})
		if err != nil {
			writeDeletionError(w, err, "validate_deletion_retention")
			return
		}
		if !decision.DeletionEligible {
			writeJSON(w, nethttp.StatusConflict, map[string]any{
				"code": "deletion_not_policy_eligible", "decision": decision,
			})
			return
		}
	}
	item, err := s.Deletion.ReviewRequest(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Decision, input.Comments)
	if err != nil {
		writeDeletionError(w, err, "review_request")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"request": item})
}

func (s Server) findDeletionRequest(r *nethttp.Request, organisationID, requestID string) (deletion.Request, error) {
	items, err := s.Deletion.ListRequests(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		return deletion.Request{}, err
	}
	for _, item := range items {
		if item.ID == requestID {
			return item, nil
		}
	}
	return deletion.Request{}, deletion.ErrNotFound
}

func (s Server) deletionJobs(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	items, err := s.Deletion.ListJobs(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeDeletionError(w, err, "list_jobs")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"jobs": items})
}

func (s Server) deletionProcess(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionOperator(w, r) {
		return
	}
	evaluator, ok := s.Retention.(deletion.RetentionTransactionEvaluator)
	if !ok || s.Retention == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "transactional_retention_evaluator_not_configured")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	job, err := s.Deletion.NextRunnableJob(r.Context(), tenantIDFromContext(r.Context()), input.OrganisationID)
	if errors.Is(err, deletion.ErrNotFound) {
		writeJSON(w, nethttp.StatusOK, map[string]any{"status": "no_due_jobs"})
		return
	}
	if err != nil {
		writeDeletionError(w, err, "list_runnable_jobs")
		return
	}
	if job.NextAttemptAt.After(time.Now().UTC()) {
		writeJSON(w, nethttp.StatusOK, map[string]any{"status": "no_due_jobs"})
		return
	}
	claims, _ := auth.Principal(r.Context())
	result, processErr := s.Deletion.ProcessJob(r.Context(), tenantIDFromContext(r.Context()),
		job.ID, claims.Subject, evaluator, s.DeletionProviders, s.DeletionSigner)
	if processErr != nil {
		writeDeletionError(w, processErr, "process_job")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"job": result})
}

func (s Server) deletionAttempts(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	items, err := s.Deletion.ListAttempts(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeDeletionError(w, err, "list_attempts")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"attempts": items})
}

func (s Server) deletionBackups(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	items, err := s.Deletion.ListBackups(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeDeletionError(w, err, "list_backup_expiry")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"backup_expiry": items})
}

func (s Server) deletionBackupCheck(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionOperator(w, r) {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	claims, _ := auth.Principal(r.Context())
	items, err := s.Deletion.MarkBackupExpiries(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject)
	if err != nil {
		writeDeletionError(w, err, "mark_backup_expiries")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"updated":       len(items),
		"backup_expiry": items,
		"note":          "Elapsed expiry dates are tracked, not proof that backup contents were deleted.",
	})
}

func (s Server) deletionCertificates(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	requestID := r.URL.Query().Get("request_id")
	if !validUUID(requestID) {
		writeProblem(w, nethttp.StatusBadRequest, "request_id_required")
		return
	}
	item, err := s.Deletion.GetCertificate(r.Context(), tenantIDFromContext(r.Context()), requestID)
	if err != nil {
		writeDeletionError(w, err, "get_certificate")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"certificate": item})
}

func (s Server) deletionHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireDeletionStore(w) || !s.requireDeletionAdministrator(w, r) {
		return
	}
	organisationID, targetID := r.URL.Query().Get("organisation_id"), strings.TrimSpace(r.URL.Query().Get("target_id"))
	if !validUUID(organisationID) || (targetID != "" && !validUUID(targetID)) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_deletion_history_filter")
		return
	}
	items, err := s.Deletion.ListHistory(r.Context(), tenantIDFromContext(r.Context()), organisationID, targetID)
	if err != nil {
		writeDeletionError(w, err, "list_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}
