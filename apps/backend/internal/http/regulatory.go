package http

import (
	"encoding/json"
	nethttp "net/http"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/regulatory"
)

func (s Server) regulatoryJurisdictions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	jurisdictions, err := s.Regulatory.ListJurisdictions(r.Context())
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "jurisdiction_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"jurisdictions": jurisdictions})
}

func (s Server) regulatoryAuthorities(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	authorities, err := s.Regulatory.ListAuthorities(r.Context(), r.URL.Query().Get("jurisdiction"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "authority_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"authorities": authorities})
}

func (s Server) regulatorySources(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	sources, err := s.Regulatory.ListSources(r.Context(), r.URL.Query().Get("jurisdiction"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "source_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"sources": sources})
}

func (s Server) regulatoryRegulations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	regulations, err := s.Regulatory.ListRegulations(r.Context(), r.URL.Query().Get("jurisdiction"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "regulation_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"regulations": regulations})
}

func (s Server) regulatoryVersions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		regulationID := r.URL.Query().Get("regulation_id")
		versions, err := s.Regulatory.ListVersions(r.Context(), regulationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "version_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"versions": versions})
		return
	}
	if r.Method == nethttp.MethodPost {
		var version regulatory.RegulationVersion
		if err := json.NewDecoder(r.Body).Decode(&version); err != nil || version.RegulationID == "" || version.VersionLabel == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_regulation_version")
			return
		}
		created, err := s.Regulatory.CreateVersion(r.Context(), version)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "version_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"version": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) regulatoryProvisions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var provision regulatory.LegalProvision
	if err := json.NewDecoder(r.Body).Decode(&provision); err != nil || provision.RegulationVersionID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_legal_provision")
		return
	}
	created, err := s.Regulatory.CreateProvision(r.Context(), provision)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "provision_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"provision": created})
}

func (s Server) regulatoryAmendments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var amendment regulatory.Amendment
	if err := json.NewDecoder(r.Body).Decode(&amendment); err != nil || amendment.RegulationID == "" || strings.TrimSpace(amendment.Title) == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_amendment")
		return
	}
	created, err := s.Regulatory.CreateAmendment(r.Context(), amendment)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "amendment_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"amendment": created})
}

func (s Server) regulatoryRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var rule regulatory.ApplicabilityRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil || rule.JurisdictionCode == "" || rule.RuleKey == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_applicability_rule")
		return
	}
	created, err := s.Regulatory.CreateRule(r.Context(), rule)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "applicability_rule_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": created})
}

func (s Server) regulatoryReviews(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		Action     string `json:"action"`
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Rationale  string `json:"rationale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
		request.TargetType == "" || request.TargetID == "" ||
		(request.Action != "approve" && request.Action != "reject" && request.Action != "activate") {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_review_request")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if request.Action == "approve" {
		if err := s.Regulatory.ApproveReview(r.Context(), request.TargetType, request.TargetID, claims.Subject, request.Rationale); err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "review_approval_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"status": "approved"})
		return
	}
	if request.Action == "reject" {
		if err := s.Regulatory.RejectReview(r.Context(), request.TargetType, request.TargetID, claims.Subject, request.Rationale); err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "review_rejection_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"status": "rejected"})
		return
	}
	if request.TargetType != "version" {
		writeProblem(w, nethttp.StatusBadRequest, "only_versions_can_be_activated")
		return
	}
	version, err := s.Regulatory.ActivateVersion(r.Context(), request.TargetID)
	if err == regulatory.ErrLegalReviewRequired {
		writeProblem(w, nethttp.StatusConflict, "approved_legal_review_required")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "activation_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"version": version})
}

func (s Server) regulatoryAssessments(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		assessments, err := s.Regulatory.ListAssessments(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "assessment_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assessments": assessments})
		return
	}
	if r.Method == nethttp.MethodPost {
		var assessment regulatory.ApplicabilityAssessment
		if err := json.NewDecoder(r.Body).Decode(&assessment); err != nil || assessment.JurisdictionCode == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_applicability_assessment")
			return
		}
		created, err := s.Regulatory.CreateAssessment(r.Context(), tenantID, assessment)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "assessment_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"assessment": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) regulatoryObligations(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		obligations, err := s.Regulatory.ListObligations(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "obligation_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"obligations": obligations})
		return
	}
	if r.Method == nethttp.MethodPost {
		var obligation regulatory.RegulatoryObligation
		if err := json.NewDecoder(r.Body).Decode(&obligation); err != nil ||
			obligation.JurisdictionCode == "" || strings.TrimSpace(obligation.Title) == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_regulatory_obligation")
			return
		}
		created, err := s.Regulatory.CreateObligation(r.Context(), tenantID, obligation)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "obligation_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"obligation": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) regulatoryDeadlines(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		deadlines, err := s.Regulatory.ListDeadlines(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "deadline_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"deadlines": deadlines})
		return
	}
	if r.Method == nethttp.MethodPost {
		var deadline regulatory.RegulatoryDeadline
		if err := json.NewDecoder(r.Body).Decode(&deadline); err != nil ||
			deadline.JurisdictionCode == "" || strings.TrimSpace(deadline.Title) == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_regulatory_deadline")
			return
		}
		created, err := s.Regulatory.CreateDeadline(r.Context(), tenantID, deadline)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "deadline_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"deadline": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) regulatoryChanges(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		changes, err := s.Regulatory.ListChanges(r.Context(), r.URL.Query().Get("jurisdiction"))
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "change_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"changes": changes})
		return
	}
	if r.Method == nethttp.MethodPost {
		var change regulatory.RegulatoryChange
		if err := json.NewDecoder(r.Body).Decode(&change); err != nil ||
			change.JurisdictionCode == "" || strings.TrimSpace(change.ChangeType) == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_regulatory_change")
			return
		}
		created, err := s.Regulatory.CreateChange(r.Context(), change)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "change_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"change": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) notifyRegulatoryChange(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		ChangeID         string `json:"change_id"`
		OrganisationID   string `json:"organisation_id"`
		RecipientSubject string `json:"recipient_subject"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.ChangeID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_change_notification")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if err := s.Regulatory.NotifyChange(r.Context(), tenantID, request.OrganisationID,
		request.RecipientSubject, request.ChangeID); err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "change_notification_failed")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"status": "pending"})
}
