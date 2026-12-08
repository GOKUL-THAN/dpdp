package http

import (
	"errors"
	"log/slog"
	nethttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/vendors"
)

func (s Server) requireVendorStore(w nethttp.ResponseWriter) bool {
	if s.Vendors == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "vendor_store_not_configured")
		return false
	}
	return true
}

func requireVendorRole(w nethttp.ResponseWriter, r *nethttp.Request, roles ...string) bool {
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
	writeProblem(w, nethttp.StatusForbidden, "vendor_governance_role_required")
	return false
}

func writeVendorError(w nethttp.ResponseWriter, err error, operation string) {
	switch {
	case errors.Is(err, vendors.ErrInvalidInput):
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_input")
	case errors.Is(err, vendors.ErrNotFound):
		writeProblem(w, nethttp.StatusNotFound, "vendor_resource_not_found")
	case errors.Is(err, vendors.ErrConflict):
		writeProblem(w, nethttp.StatusConflict, "vendor_workflow_conflict")
	default:
		slog.Error("vendor operation failed", "operation", operation, "error", err)
		writeProblem(w, nethttp.StatusInternalServerError, "vendor_operation_failed")
	}
}

func (s Server) vendors(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	switch r.Method {
	case nethttp.MethodGet:
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "privacy-admin", "legal-reviewer", "security-analyst") {
			return
		}
		organisationID := r.URL.Query().Get("organisation_id")
		if !validUUID(organisationID) {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		items, err := s.Vendors.ListVendors(r.Context(), tenantID, organisationID)
		if err != nil {
			writeVendorError(w, err, "list_vendors")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"vendors": items})
	case nethttp.MethodPost:
		if !requireVendorRole(w, r, "vendor-manager", "privacy-admin") {
			return
		}
		var input vendors.VendorInput
		if err := decodePrivacyJSON(w, r, &input); err != nil ||
			!validUUID(input.OrganisationID) || vendors.ValidateVendor(input) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor")
			return
		}
		claims, _ := auth.Principal(r.Context())
		item, err := s.Vendors.CreateVendor(r.Context(), tenantID, claims.Subject, input)
		if err != nil {
			writeVendorError(w, err, "create_vendor")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"vendor": item})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) vendorItem(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) ||
		!requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "privacy-admin", "legal-reviewer", "security-analyst") {
		return
	}
	vendorID := strings.TrimPrefix(r.URL.Path, "/api/v1/vendors/")
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(vendorID) || !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "vendor_and_organisation_required")
		return
	}
	item, err := s.Vendors.GetVendor(r.Context(), tenantIDFromContext(r.Context()), organisationID, vendorID)
	if err != nil {
		writeVendorError(w, err, "get_vendor")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"vendor": item})
}

func (s Server) vendorReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "vendor-reviewer", "privacy-admin") {
		return
	}
	var input vendors.VendorReviewInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.VendorID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.ReviewVendor(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "review_vendor")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"vendor": item})
}

func (s Server) vendorRelationships(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "privacy-admin", "legal-reviewer") {
			return
		}
		organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
		if !validUUID(organisationID) || (vendorID != "" && !validUUID(vendorID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_relationship_filter")
			return
		}
		items, err := s.Vendors.ListRelationships(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_relationships")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"relationships": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "privacy-admin") {
		return
	}
	var input vendors.RelationshipInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || vendors.ValidateRelationship(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_relationship")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.CreateRelationship(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "create_vendor_relationship")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"relationship": item})
}

func (s Server) vendorRelationshipReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "vendor-reviewer", "privacy-admin", "legal-reviewer") {
		return
	}
	var input vendors.RelationshipReviewInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.RelationshipID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_relationship_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.ReviewRelationship(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "review_vendor_relationship")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"relationship": item})
}

func (s Server) vendorContracts(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "legal-reviewer", "privacy-admin") {
			return
		}
		organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
		if !validUUID(organisationID) || (vendorID != "" && !validUUID(vendorID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_contract_filter")
			return
		}
		items, err := s.Vendors.ListContracts(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_contracts")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"contracts": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "legal-reviewer", "privacy-admin") {
		return
	}
	var input vendors.ContractInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || vendors.ValidateContract(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_contract")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.CreateContract(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "create_vendor_contract")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"contract": item})
}

func (s Server) vendorContractSubmit(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "vendor-manager", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		ContractID     string `json:"contract_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.ContractID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_contract_submission")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.SubmitContract(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject, input.ContractID)
	if err != nil {
		writeVendorError(w, err, "submit_vendor_contract")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"contract": item})
}

func (s Server) vendorContractReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "legal-reviewer", "privacy-admin") {
		return
	}
	var input vendors.ContractActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.ContractID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_contract_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.ReviewContract(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "review_vendor_contract")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"contract": item})
}

func (s Server) vendorContractExpiry(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) ||
		!requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "legal-reviewer", "privacy-admin") {
		return
	}
	query := r.URL.Query()
	organisationID := query.Get("organisation_id")
	days := 90
	if raw := query.Get("within_days"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_expiry_window")
			return
		}
		days = parsed
	}
	items, err := s.Vendors.ListExpiringContracts(r.Context(), tenantIDFromContext(r.Context()), organisationID, days)
	if err != nil {
		writeVendorError(w, err, "list_expiring_vendor_contracts")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"contracts": items, "within_days": days})
}

func (s Server) vendorQuestionnaire(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "security-analyst", "privacy-admin") {
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"questions": vendors.Questionnaire()})
}

func (s Server) vendorAssessments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		query := r.URL.Query()
		organisationID, vendorID := query.Get("organisation_id"), query.Get("vendor_id")
		if !validUUID(organisationID) || (vendorID != "" && !validUUID(vendorID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_assessment_filter")
			return
		}
		items, err := s.Vendors.ListAssessments(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_assessments")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "security-analyst", "privacy-admin") {
		return
	}
	var input vendors.AssessmentInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_assessment")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.CreateAssessment(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "create_vendor_assessment")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"assessment": item})
}

func (s Server) vendorAssessmentReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "vendor-reviewer", "privacy-admin") {
		return
	}
	var input vendors.AssessmentReviewInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.AssessmentID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_assessment_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.ReviewAssessment(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "review_vendor_assessment")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessment": item})
}

func (s Server) vendorAssessmentDue(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "privacy-admin") {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	items, err := s.Vendors.ListDueAssessments(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeVendorError(w, err, "list_due_vendor_assessments")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": items})
}

func (s Server) vendorEvidence(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "security-analyst", "legal-reviewer", "privacy-admin") {
			return
		}
		organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
		if !validUUID(organisationID) || !validUUID(vendorID) {
			writeProblem(w, nethttp.StatusBadRequest, "vendor_and_organisation_required")
			return
		}
		items, err := s.Vendors.ListEvidence(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_evidence")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"evidence": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "security-analyst", "privacy-admin") {
		return
	}
	var input vendors.EvidenceInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || vendors.ValidateEvidence(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_evidence")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.AddEvidence(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "add_vendor_evidence")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"evidence": item})
}

func (s Server) vendorAccess(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
		if !validUUID(organisationID) || (vendorID != "" && !validUUID(vendorID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_access_filter")
			return
		}
		items, err := s.Vendors.ListAccess(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_access")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"access": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "security-analyst", "privacy-admin") {
		return
	}
	var input vendors.VendorAccessInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || vendors.ValidateAccess(input, time.Now()) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_access")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.CreateAccess(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "create_vendor_access")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"access": item})
}

func (s Server) vendorAccessReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) ||
		!requireVendorRole(w, r, "vendor-reviewer", "security-analyst", "privacy-admin") {
		return
	}
	var input vendors.AccessActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.AccessID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_access_action")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.ReviewAccess(r.Context(), tenantIDFromContext(r.Context()), claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "review_vendor_access")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"access": item})
}

func (s Server) vendorAccessUse(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) || !requireVendorRole(w, r, "vendor-manager", "security-analyst", "privacy-admin") {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		AccessID       string `json:"access_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.AccessID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_access_use")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.RecordAccessUse(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, input.AccessID, claims.Subject)
	if err != nil {
		writeVendorError(w, err, "record_vendor_access_use")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"access": item})
}

func (s Server) vendorRemediations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "security-analyst", "privacy-admin") {
			return
		}
		organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
		if !validUUID(organisationID) || (vendorID != "" && !validUUID(vendorID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_remediation_filter")
			return
		}
		items, err := s.Vendors.ListRemediations(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_remediations")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"remediations": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "security-analyst", "privacy-admin") {
		return
	}
	var input vendors.RemediationInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || vendors.ValidateRemediation(input, time.Now()) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_remediation")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.CreateRemediation(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "create_vendor_remediation")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"remediation": item})
}

func (s Server) vendorRemediationAction(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) ||
		!requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "security-analyst", "privacy-admin") {
		return
	}
	var input vendors.RemediationActionInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || !validUUID(input.RemediationID) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_remediation_action")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.ActOnRemediation(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, claims.Roles, input)
	if err != nil {
		writeVendorError(w, err, "act_on_vendor_remediation")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"remediation": item})
}

func (s Server) vendorMappings(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireVendorStore(w) {
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		if !requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "legal-reviewer", "privacy-admin") {
			return
		}
		organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
		if !validUUID(organisationID) || (vendorID != "" && !validUUID(vendorID)) {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_mapping_filter")
			return
		}
		items, err := s.Vendors.ListMappings(r.Context(), tenantID, organisationID, vendorID)
		if err != nil {
			writeVendorError(w, err, "list_vendor_mappings")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"mappings": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !requireVendorRole(w, r, "vendor-manager", "privacy-admin") {
		return
	}
	var input vendors.MappingInput
	if err := decodePrivacyJSON(w, r, &input); err != nil ||
		!validUUID(input.OrganisationID) || vendors.ValidateMapping(input) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_vendor_mapping")
		return
	}
	claims, _ := auth.Principal(r.Context())
	item, err := s.Vendors.AddMapping(r.Context(), tenantID, claims.Subject, input)
	if err != nil {
		writeVendorError(w, err, "add_vendor_mapping")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"mapping": item})
}

func (s Server) vendorHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireVendorStore(w) ||
		!requireVendorRole(w, r, "vendor-manager", "vendor-reviewer", "legal-reviewer", "security-analyst", "privacy-admin") {
		return
	}
	organisationID, vendorID := r.URL.Query().Get("organisation_id"), r.URL.Query().Get("vendor_id")
	if !validUUID(organisationID) || !validUUID(vendorID) {
		writeProblem(w, nethttp.StatusBadRequest, "vendor_and_organisation_required")
		return
	}
	items, err := s.Vendors.ListEvents(r.Context(), tenantIDFromContext(r.Context()), organisationID, vendorID)
	if err != nil {
		writeVendorError(w, err, "list_vendor_history")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": items})
}
