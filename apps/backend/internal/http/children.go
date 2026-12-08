package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/children"
)

func (s Server) requireChildrenStore(w nethttp.ResponseWriter) bool {
	if s.Children == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "children_privacy_store_not_configured")
		return false
	}
	return true
}

func (s Server) childPolicies(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		policies, err := s.Children.ListPolicies(r.Context(), tenantIDFromContext(r.Context()),
			organisationID, r.URL.Query().Get("jurisdiction_code"))
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"policies": policies})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input children.PolicyInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || children.ValidatePolicy(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_child_privacy_policy")
		return
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Children.CreatePolicy(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"policy": policy})
}

func (s Server) childPolicySubmit(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input struct {
		ID string `json:"id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_child_privacy_policy_submission")
		return
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Children.SubmitPolicy(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input.ID)
	if errors.Is(err, children.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "child_privacy_policy_submission_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_submit_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"policy": policy})
}

func (s Server) childPolicyReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input children.PolicyReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) ||
		len(strings.TrimSpace(input.Rationale)) < 10 || len(input.Rationale) > 2000 {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_child_privacy_policy_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Children.ReviewPolicy(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if errors.Is(err, children.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "child_privacy_policy_review_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"policy": policy})
}

func (s Server) childPolicyActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_child_privacy_policy_activation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	policy, err := s.Children.ActivatePolicy(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input.ID, input.Active)
	if errors.Is(err, children.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "child_privacy_policy_activation_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_activation_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"policy": policy})
}

func (s Server) childAgeAssurance(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	if s.AgeAssurer == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "age_assurance_connector_not_configured")
		return
	}
	var input children.AgeAssuranceInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || children.ValidateAgeAssuranceRequest(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_age_assurance_request")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	now := time.Now().UTC()
	policy, err := s.Children.ActivePolicy(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, input.JurisdictionCode, now)
	if errors.Is(err, children.ErrNotFound) {
		writeProblem(w, nethttp.StatusConflict, "active_child_privacy_policy_required")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_lookup_failed")
		return
	}
	claims, _ := auth.Principal(r.Context())
	result, err := s.AgeAssurer.Assess(r.Context(), children.AgeAssuranceRequest{
		OrganisationID: organisationID, SubjectRef: input.SubjectRef,
		JurisdictionCode: input.JurisdictionCode, Assertion: input.Assertion,
	}, policy.MinimumDigitalConsentAge, policy.ChildAgeThreshold)
	if err != nil {
		slog.Error("age assurance provider request failed")
		writeProblem(w, nethttp.StatusBadGateway, "age_assurance_provider_failed")
		return
	}
	if err := children.ValidateAgeAssuranceResult(result, policy.MinimumDigitalConsentAge,
		policy.ChildAgeThreshold, now); err != nil {
		slog.Error("age assurance provider returned an invalid result")
		writeProblem(w, nethttp.StatusBadGateway, "invalid_age_assurance_provider_result")
		return
	}
	assessment := children.AgeAssessment{
		OrganisationID: organisationID, SubjectRef: input.SubjectRef,
		JurisdictionCode: input.JurisdictionCode, PolicyID: policy.ID,
		MinimumDigitalConsentAge: policy.MinimumDigitalConsentAge,
		ChildAgeThreshold:        policy.ChildAgeThreshold, AgeBand: result.AgeBand,
		Provider: result.Provider, Method: result.Method, EvidenceHash: result.EvidenceHash, AssessedAt: now,
		ExpiresAt: result.ExpiresAt.UTC(),
	}
	assessment, err = s.Children.RecordAgeAssessment(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, assessment)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "age_assessment_record_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"assessment": assessment})
}

func (s Server) childGuardianRelationships(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireChildrenStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		if !s.requirePrivacyAdmin(w, r) {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		childRef := r.URL.Query().Get("child_subject_ref")
		if !validUUID(organisationID) || (childRef != "" && !children.ValidOpaqueReference(childRef)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_guardian_relationship_query")
			return
		}
		relationships, err := s.Children.ListGuardianRelationships(r.Context(),
			tenantIDFromContext(r.Context()), organisationID, childRef)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "guardian_relationship_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"relationships": relationships})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input children.GuardianRelationshipInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || children.ValidateGuardianRelationship(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_guardian_relationship")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if !children.ValidOpaqueReference(claims.Subject) {
		writeProblem(w, nethttp.StatusForbidden, "guardian_identity_must_be_pseudonymous")
		return
	}
	if !children.ValidOrganisationID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	relation, err := s.Children.CreateGuardianRelationship(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "guardian_relationship_request_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"relationship": relation})
}

func (s Server) childGuardianRelationshipReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input children.GuardianRelationshipReview
	if err := decodePrivacyJSON(w, r, &input); err != nil || !validUUID(input.ID) ||
		len(strings.TrimSpace(input.Rationale)) < 10 || len(input.Rationale) > 2000 {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_guardian_relationship_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	relation, err := s.Children.ReviewGuardianRelationship(r.Context(),
		tenantIDFromContext(r.Context()), claims.Subject, input)
	if errors.Is(err, children.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "guardian_relationship_review_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "guardian_relationship_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"relationship": relation})
}

func (s Server) childGuardianConsents(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) {
		return
	}
	var input children.GuardianConsentInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || children.ValidateGuardianConsent(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_guardian_consent")
		return
	}
	if !children.ValidOrganisationID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if !children.ValidOpaqueReference(claims.Subject) {
		writeProblem(w, nethttp.StatusForbidden, "guardian_identity_must_be_pseudonymous")
		return
	}
	policy, err := s.Children.ActivePolicy(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, input.JurisdictionCode, time.Now().UTC())
	if errors.Is(err, children.ErrNotFound) {
		writeProblem(w, nethttp.StatusConflict, "active_child_privacy_policy_required")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_policy_lookup_failed")
		return
	}
	event, err := s.Children.RecordGuardianConsent(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input, policy.ID)
	if errors.Is(err, children.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "guardian_consent_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "guardian_consent_record_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"consent_event": event})
}

func (s Server) childEvaluate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	var input children.EvaluationInput
	if err := decodePrivacyJSON(w, r, &input); err != nil || children.ValidateEvaluationInput(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_child_processing_evaluation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	result, err := s.Children.Evaluate(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, input, time.Now().UTC())
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_processing_evaluation_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"evaluation": result})
}

func (s Server) childAudit(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireChildrenStore(w) || !s.requirePrivacyAdmin(w, r) || !requireSecurityMFA(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	limit := 100
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 500 {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_audit_limit")
			return
		}
		limit = parsed
	}
	events, err := s.Children.ListAudit(r.Context(), tenantIDFromContext(r.Context()), organisationID, limit)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "child_privacy_audit_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": events})
}
