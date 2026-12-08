package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/retention"
	"github.com/jackc/pgx/v5/pgconn"
)

func (s Server) requireRetentionStore(w nethttp.ResponseWriter) bool {
	if s.Retention == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "retention_store_not_configured")
		return false
	}
	return true
}

func writeRetentionError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, retention.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_input")
	case errors.Is(err, retention.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "retention_resource_not_found")
	case errors.Is(err, retention.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "retention_workflow_conflict")
	default:
		var databaseError *pgconn.PgError
		if errors.As(err, &databaseError) {
			switch databaseError.Code {
			case "23505":
				writeProblem(w, nethttp.StatusConflict, "retention_resource_conflict")
				return
			case "23503", "23514", "23502", "22P02":
				writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_reference_or_value")
				return
			}
		}
		slog.Error("retention operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "retention_operation_failed")
	}
}

func (s Server) retentionPolicies(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		policies, err := s.Retention.ListPolicies(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeRetentionError(w, err, "list_policies")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"policies": policies})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input retention.PolicyInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_policy")
		return
	}
	if !validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if err := retention.ValidatePolicy(input); err != nil {
		writeRetentionError(w, err, "validate_policy")
		return
	}
	for _, rule := range input.Rules {
		if !validUUID(rule.PurposeID) || (rule.AssetID != "" && !validUUID(rule.AssetID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_rule_reference")
			return
		}
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Retention.CreatePolicy(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeRetentionError(w, err, "create_policy")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"policy": policy})
}

func (s Server) retentionPolicyReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Comments string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || !validUUID(request.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_policy_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Retention.ReviewPolicy(r.Context(), tenantIDFromContext(r.Context()),
		request.ID, claims.Subject, request.Decision, request.Comments)
	if err != nil {
		writeRetentionError(w, err, "review_policy")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"policy": policy})
}

func (s Server) retentionPolicyActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || !validUUID(request.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_policy_activation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Retention.ActivatePolicy(r.Context(), tenantIDFromContext(r.Context()),
		request.ID, claims.Subject, request.Active)
	if err != nil {
		writeRetentionError(w, err, "activate_policy")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"policy": policy})
}

func (s Server) retentionHolds(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		holds, err := s.Retention.ListHolds(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeRetentionError(w, err, "list_holds")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"holds": holds})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input retention.HoldInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_legal_hold")
		return
	}
	if !validUUID(input.OrganisationID) || (input.AssetID != "" && !validUUID(input.AssetID)) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_legal_hold_reference")
		return
	}
	if err := retention.ValidateHold(input); err != nil {
		writeRetentionError(w, err, "validate_hold")
		return
	}
	claims, _ := auth.Principal(r.Context())
	hold, err := s.Retention.CreateHold(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeRetentionError(w, err, "create_hold")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"hold": hold})
}

func (s Server) retentionHoldReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Comments string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || !validUUID(request.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_legal_hold_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	hold, err := s.Retention.ReviewHold(r.Context(), tenantIDFromContext(r.Context()),
		request.ID, claims.Subject, request.Decision, request.Comments)
	if err != nil {
		writeRetentionError(w, err, "review_hold")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"hold": hold})
}

func (s Server) retentionHoldRelease(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID             string `json:"id"`
		OrganisationID string `json:"organisation_id"`
		Reason         string `json:"reason"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil ||
		!validUUID(request.ID) || !validUUID(request.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_legal_hold_release")
		return
	}
	claims, _ := auth.Principal(r.Context())
	hold, err := s.Retention.RequestHoldRelease(r.Context(), tenantIDFromContext(r.Context()),
		request.ID, request.OrganisationID, claims.Subject, request.Reason)
	if err != nil {
		writeRetentionError(w, err, "request_hold_release")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"hold": hold})
}

func (s Server) retentionSchedules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Retention.ListSchedules(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeRetentionError(w, err, "list_schedules")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"schedules": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input retention.LifecycleInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_schedule")
		return
	}
	if !validUUID(input.OrganisationID) || !validUUID(input.AssetID) || !validUUID(input.PurposeID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_schedule_reference")
		return
	}
	if err := retention.ValidateLifecycle(input); err != nil {
		writeRetentionError(w, err, "validate_schedule")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Retention.CreateSchedule(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeRetentionError(w, err, "create_schedule")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"schedule": item})
}

func (s Server) retentionLifecycleEvent(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input retention.LifecycleEventInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.LifecycleID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_lifecycle_event")
		return
	}
	claims, _ := auth.Principal(r.Context())
	lifecycle, err := s.Retention.RecordLifecycleEvent(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeRetentionError(w, err, "record_lifecycle_event")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"schedule": lifecycle})
}

func (s Server) retentionExceptions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Retention.ListExceptions(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeRetentionError(w, err, "list_exceptions")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"exceptions": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input retention.ExceptionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.LifecycleID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_exception")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Retention.CreateException(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeRetentionError(w, err, "create_exception")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"exception": item})
}

func (s Server) retentionExceptionReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID       string `json:"id"`
		Approved bool   `json:"approved"`
		Comments string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || !validUUID(request.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_exception_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Retention.ReviewException(r.Context(), tenantIDFromContext(r.Context()),
		request.ID, claims.Subject, request.Approved, request.Comments)
	if err != nil {
		writeRetentionError(w, err, "review_exception")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"exception": item})
}

func (s Server) retentionEvaluate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input retention.EvaluationInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.LifecycleID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_evaluation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	result, err := s.Retention.Evaluate(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeRetentionError(w, err, "evaluate_deletion")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"decision": result})
}

func (s Server) retentionNotifications(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	items, err := s.Retention.ListNotifications(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeRetentionError(w, err, "list_notifications")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"notifications": items})
}

func (s Server) retentionNotificationProcess(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		OrganisationID string `json:"organisation_id"`
		Days           int    `json:"days"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || !validUUID(request.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_retention_notification_request")
		return
	}
	if err := retention.ValidateNotificationWindow(request.Days); err != nil {
		writeRetentionError(w, err, "validate_notification_window")
		return
	}
	claims, _ := auth.Principal(r.Context())
	items, err := s.Retention.ProcessExpiryNotifications(r.Context(), tenantIDFromContext(r.Context()),
		request.OrganisationID, claims.Subject, request.Days)
	if err != nil {
		writeRetentionError(w, err, "process_notifications")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"notifications_created": items})
}

func (s Server) retentionHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID, targetID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("target_id")
	if !validUUID(organisationID) || !validUUID(targetID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_target_required")
		return
	}
	items, err := s.Retention.ListHistory(r.Context(), tenantIDFromContext(r.Context()), organisationID, targetID)
	if err != nil {
		writeRetentionError(w, err, "list_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}

func (s Server) retentionReport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRetentionStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	report, err := s.Retention.Report(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeRetentionError(w, err, "retention_report")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"report": report})
}
