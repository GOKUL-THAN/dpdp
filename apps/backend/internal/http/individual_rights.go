package http

import (
	"errors"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/rights"
	"github.com/google/uuid"
	nethttp "net/http"
)

func (s Server) requireRightsStore(w nethttp.ResponseWriter) bool {
	if s.Rights == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "individual_rights_store_not_configured")
		return false
	}
	return true
}

func (s Server) publicIndividualRights(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	if !s.requireRightsStore(w) {
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/public/individual-rights/"), "/"), "/")
	if len(parts) < 3 || !validUUID(parts[0]) || !validUUID(parts[1]) {
		writeProblem(w, nethttp.StatusNotFound, "individual_rights_resource_not_found")
		return
	}
	tenantID, organisationID := parts[0], parts[1]
	if !s.requireTenantFeatures(w, r, tenantID, []string{"rights"}) {
		return
	}
	switch {
	case len(parts) == 3 && parts[2] == "rules" && r.Method == nethttp.MethodGet:
		jurisdiction := r.URL.Query().Get("jurisdiction")
		if !rights.ValidJurisdictionCode(jurisdiction) {
			writeProblem(w, nethttp.StatusBadRequest, "jurisdiction_required")
			return
		}
		rules, err := s.Rights.ListRules(r.Context(), tenantID, organisationID, jurisdiction, true)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "individual_rights_catalog_failed")
			return
		}
		publicRules := make([]rights.PublicRule, 0, len(rules))
		for _, rule := range rules {
			publicRules = append(publicRules, rights.PublicRule{
				RightCode: rule.RightCode, DisplayName: rule.DisplayName,
				LegalCitation: rule.LegalCitation, OfficialSourceURL: rule.OfficialSourceURL,
				DeadlineAmount: rule.DeadlineAmount, DeadlineUnit: rule.DeadlineUnit,
				DeadlineStarts: rule.DeadlineStarts, DeadlineStartDay: rule.DeadlineStartDay,
				DeadlineTimezone: rule.DeadlineTimezone, Applicability: rule.Applicability,
				ExemptionsConfigured: len(rule.ExemptionCodes) > 0,
			})
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rights": publicRules})
	case len(parts) == 3 && parts[2] == "requests" && r.Method == nethttp.MethodPost:
		var input rights.SubmitInput
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_individual_rights_request")
			return
		}
		input.OrganisationID = organisationID
		receipt, err := s.Rights.SubmitRequest(r.Context(), tenantID, input)
		if errors.Is(err, rights.ErrNotFound) {
			writeProblem(w, nethttp.StatusUnprocessableEntity, "right_not_configured_for_jurisdiction")
			return
		}
		if err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "individual_rights_request_rejected")
			return
		}
		writeJSON(w, nethttp.StatusAccepted, map[string]any{"request": receipt})
	case len(parts) == 5 && parts[2] == "requests" && parts[4] == "status" &&
		r.Method == nethttp.MethodPost && validUUID(parts[3]):
		var input struct {
			AccessToken string `json:"access_token"`
		}
		if err := decodePrivacyJSON(w, r, &input); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_status_request")
			return
		}
		status, err := s.Rights.GetPublicStatus(r.Context(), tenantID, organisationID, parts[3], input.AccessToken)
		if errors.Is(err, rights.ErrNotFound) {
			writeProblem(w, nethttp.StatusNotFound, "individual_rights_request_not_found")
			return
		}
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "individual_rights_status_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"request": status})
	default:
		writeProblem(w, nethttp.StatusNotFound, "individual_rights_resource_not_found")
	}
}

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil
}

func (s Server) individualRightsRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		rules, err := s.Rights.ListRules(r.Context(), tenantID, organisationID,
			r.URL.Query().Get("jurisdiction_code"), false)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "individual_rights_rule_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rules": rules})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input rights.RuleInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_individual_rights_rule")
		return
	}
	claims, _ := auth.Principal(r.Context())
	rule, err := s.Rights.CreateRule(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "individual_rights_rule_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": rule})
}

func (s Server) individualRightsRuleReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input struct {
		ID       string `json:"id"`
		Approved bool   `json:"approved"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_individual_rights_rule_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	rule, err := s.Rights.ReviewRule(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Approved)
	if errors.Is(err, rights.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "individual_rights_rule_review_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "individual_rights_rule_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) individualRightsRuleActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_individual_rights_rule_activation")
		return
	}
	rule, err := s.Rights.ActivateRule(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, input.Active)
	if errors.Is(err, rights.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "individual_rights_rule_activation_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "individual_rights_rule_activation_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) individualRightsRequests(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	requests, err := s.Rights.ListRequests(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "individual_rights_request_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"requests": requests})
}

func (s Server) individualRightsAction(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		rights.WorkflowAction
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.RequestID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_individual_rights_action")
		return
	}
	claims, _ := auth.Principal(r.Context())
	request, err := s.Rights.ApplyAction(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject, input.WorkflowAction)
	if errors.Is(err, rights.ErrNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "individual_rights_request_not_found")
		return
	}
	if errors.Is(err, rights.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "individual_rights_workflow_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "individual_rights_action_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"request": request})
}

func (s Server) individualRightsHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID, requestID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("request_id")
	if !validUUID(organisationID) || !validUUID(requestID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_request_required")
		return
	}
	history, err := s.Rights.ListHistory(r.Context(), tenantIDFromContext(r.Context()), organisationID, requestID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "individual_rights_history_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"history": history})
}

func (s Server) individualRightsEvidence(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireRightsStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID, requestID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("request_id")
		if !validUUID(organisationID) || !validUUID(requestID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_request_required")
			return
		}
		evidence, err := s.Rights.ListEvidence(r.Context(), tenantID, organisationID, requestID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "individual_rights_evidence_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": evidence})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		rights.Evidence
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.RequestID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_individual_rights_evidence")
		return
	}
	claims, _ := auth.Principal(r.Context())
	evidence, err := s.Rights.AddEvidence(r.Context(), tenantID, claims.Subject,
		input.OrganisationID, input.RequestID, input.Evidence)
	if errors.Is(err, rights.ErrNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "individual_rights_request_not_found")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "individual_rights_evidence_add_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": evidence})
}
