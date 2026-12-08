package http

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/consent"
	"github.com/google/uuid"
)

func (s Server) privacyPurposes(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if organisationID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		purposes, err := s.Consent.ListPurposes(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "privacy_purpose_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"purposes": purposes})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var purpose consent.Purpose
	if err := decodePrivacyJSON(w, r, &purpose); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_privacy_purpose")
		return
	}
	if purpose.OrganisationID == "" || consent.ValidatePurpose(purpose) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_privacy_purpose_fields")
		return
	}
	claims, _ := auth.Principal(r.Context())
	created, err := s.Consent.CreatePurpose(r.Context(), tenantIDFromContext(r.Context()), withPurposeCreator(purpose, claims.Subject))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "privacy_purpose_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"purpose": created})
}

func withPurposeCreator(purpose consent.Purpose, creator string) consent.Purpose {
	purpose.CreatedBy = creator
	return purpose
}

func (s Server) privacyRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if organisationID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		rules, err := s.Consent.ListRules(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "jurisdiction_rule_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rules": rules})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var rule consent.JurisdictionRule
	if err := decodePrivacyJSON(w, r, &rule); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_jurisdiction_rule")
		return
	}
	if rule.OrganisationID == "" || consent.ValidateRule(rule) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_jurisdiction_rule_fields")
		return
	}
	claims, _ := auth.Principal(r.Context())
	rule.CreatedBy = claims.Subject
	created, err := s.Consent.CreateRule(r.Context(), tenantIDFromContext(r.Context()), rule)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "jurisdiction_rule_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": created})
}

func (s Server) privacyRuleReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID       string `json:"id"`
		Approved bool   `json:"approved"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || request.ID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_jurisdiction_rule_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	rule, err := s.Consent.ReviewRule(r.Context(), tenantIDFromContext(r.Context()), request.ID, claims.Subject, request.Approved)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "jurisdiction_rule_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) privacyRuleActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || request.ID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_jurisdiction_rule_activation")
		return
	}
	rule, err := s.Consent.ActivateRule(r.Context(), tenantIDFromContext(r.Context()), request.ID, request.Active)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "jurisdiction_rule_activation_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) privacyNotices(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if organisationID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		notices, err := s.Consent.ListNotices(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "privacy_notice_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"notices": notices})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var notice consent.Notice
	if err := decodePrivacyJSON(w, r, &notice); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_privacy_notice")
		return
	}
	if notice.OrganisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if !safeNoticeURL(notice.NoticeURL) {
		writeProblem(w, nethttp.StatusBadRequest, "notice_url_must_use_https")
		return
	}
	hash := sha256.Sum256([]byte(notice.Content))
	notice.ContentHash = hex.EncodeToString(hash[:])
	claims, _ := auth.Principal(r.Context())
	notice.CreatedBy = claims.Subject
	created, err := s.Consent.CreateNotice(r.Context(), tenantIDFromContext(r.Context()), notice)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "privacy_notice_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"notice": created})
}

func (s Server) privacyNoticePublish(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var request struct {
		ID string `json:"id"`
	}
	if err := decodePrivacyJSON(w, r, &request); err != nil || request.ID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_publish")
		return
	}
	claims, _ := auth.Principal(r.Context())
	notice, err := s.Consent.PublishNotice(r.Context(), tenantIDFromContext(r.Context()), request.ID, claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "notice_publish_failed")
		return
	}
	notice.PublicURL = fmt.Sprintf("/public-notice/%s/%s/%s",
		tenantIDFromContext(r.Context()), notice.ID, notice.LanguageCode)
	writeJSON(w, nethttp.StatusOK, map[string]any{"notice": notice})
}

func (s Server) privacyNoticeSubroutes(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPut {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/privacy/notices/"), "/")
	if id == "" || strings.Contains(id, "/") {
		writeProblem(w, nethttp.StatusNotFound, "notice_not_found")
		return
	}
	var notice consent.Notice
	if err := decodePrivacyJSON(w, r, &notice); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_update")
		return
	}
	if notice.OrganisationID == "" || !safeNoticeURL(notice.NoticeURL) {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_fields")
		return
	}
	notice.ID = id
	claims, _ := auth.Principal(r.Context())
	updated, err := s.Consent.UpdateNoticeDraft(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, notice)
	if errors.Is(err, consent.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "notice_is_locked_for_review")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "notice_update_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"notice": updated})
}

func (s Server) privacyNoticeTemplates(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if organisationID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		templates, err := s.Consent.ListNoticeTemplates(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "privacy_notice_template_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"templates": templates})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var template consent.NoticeTemplate
	if err := decodePrivacyJSON(w, r, &template); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_template")
		return
	}
	if template.OrganisationID == "" || consent.ValidateNoticeTemplate(template) != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_template_fields")
		return
	}
	claims, _ := auth.Principal(r.Context())
	template.CreatedBy = claims.Subject
	created, err := s.Consent.CreateNoticeTemplate(r.Context(), tenantIDFromContext(r.Context()), template)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "notice_template_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"template": created})
}

func (s Server) privacyNoticeTemplateReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input struct {
		ID       string `json:"id"`
		Approved bool   `json:"approved"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || input.ID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_template_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	template, err := s.Consent.ReviewNoticeTemplate(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Approved)
	if err != nil {
		writeProblem(w, nethttp.StatusConflict, "notice_template_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"template": template})
}

func (s Server) privacyNoticeReview(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	var input struct {
		ID       string `json:"id"`
		Decision string `json:"decision"`
		Comments string `json:"comments"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || input.ID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_review")
		return
	}
	claims, _ := auth.Principal(r.Context())
	notice, err := s.Consent.ReviewNotice(r.Context(), tenantIDFromContext(r.Context()),
		input.ID, claims.Subject, input.Decision, input.Comments)
	if errors.Is(err, consent.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "notice_review_transition_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "notice_review_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"notice": notice})
}

func (s Server) privacyNoticeTranslations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		noticeID := r.URL.Query().Get("notice_id")
		if organisationID == "" || noticeID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_and_notice_required")
			return
		}
		translations, err := s.Consent.ListNoticeTranslations(r.Context(),
			tenantIDFromContext(r.Context()), organisationID, noticeID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "notice_translation_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"translations": translations})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var translation consent.NoticeTranslation
	if err := decodePrivacyJSON(w, r, &translation); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_translation")
		return
	}
	translation.NoticeID = r.URL.Query().Get("notice_id")
	translation.OrganisationID = r.URL.Query().Get("organisation_id")
	if translation.NoticeID == "" || translation.OrganisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_notice_required")
		return
	}
	claims, _ := auth.Principal(r.Context())
	created, err := s.Consent.UpsertNoticeTranslation(r.Context(), tenantIDFromContext(r.Context()),
		claims.Subject, translation)
	if errors.Is(err, consent.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "notice_translation_locked")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "notice_translation_save_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"translation": created})
}

func (s Server) privacyNoticeHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	noticeID := r.URL.Query().Get("notice_id")
	if organisationID == "" || noticeID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_notice_required")
		return
	}
	history, err := s.Consent.ListNoticeHistory(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, noticeID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "notice_history_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"history": history})
}

func (s Server) privacyNoticeAcknowledgements(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	noticeID := r.URL.Query().Get("notice_id")
	if organisationID == "" || noticeID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_notice_required")
		return
	}
	acknowledgements, err := s.Consent.ListNoticeAcknowledgements(r.Context(),
		tenantIDFromContext(r.Context()), organisationID, noticeID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "notice_acknowledgements_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"acknowledgements": acknowledgements})
}

func (s Server) privacyNoticeAcknowledge(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		NoticeID       string `json:"notice_id"`
		LanguageCode   string `json:"language_code"`
		Channel        string `json:"channel"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_acknowledgement")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	ack, err := s.Consent.AcknowledgeNotice(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, input.NoticeID, claims.Subject, input.LanguageCode, claims.ClientID, input.Channel)
	if errors.Is(err, consent.ErrNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "published_notice_or_translation_not_found")
		return
	}
	if errors.Is(err, consent.ErrUnauthorized) {
		writeProblem(w, nethttp.StatusForbidden, "organisation_membership_required")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "notice_acknowledgement_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"acknowledgement": ack})
}

func (s Server) privacyNoticeNotifications(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	notifications, err := s.Consent.ListNoticeNotifications(r.Context(),
		tenantIDFromContext(r.Context()), organisationID, claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "notice_notifications_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"notifications": notifications})
}

func (s Server) privacyNoticeNotificationAcknowledge(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	var input struct {
		OrganisationID string `json:"organisation_id"`
		NotificationID string `json:"notification_id"`
	}
	if err := decodePrivacyJSON(w, r, &input); err != nil || input.OrganisationID == "" || input.NotificationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_notification_acknowledgement")
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	err := s.Consent.AcknowledgeNoticeNotification(r.Context(), tenantIDFromContext(r.Context()),
		input.OrganisationID, claims.Subject, input.NotificationID)
	if errors.Is(err, consent.ErrNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "notice_notification_not_found")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "notice_notification_acknowledgement_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]string{"status": "read"})
}

func (s Server) privacyNoticeAIDraft(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	if s.NoticeDraft == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "notice_ai_drafting_not_configured")
		return
	}
	var input consent.NoticeDraftRequest
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_notice_ai_draft_request")
		return
	}
	draft, err := s.NoticeDraft.Generate(r.Context(), input)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "notice_ai_drafting_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"draft": draft})
}

func (s Server) publicPrivacyNotice(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/public/privacy-notices/"), "/"), "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		writeProblem(w, nethttp.StatusNotFound, "public_notice_not_found")
		return
	}
	if _, err := uuid.Parse(parts[0]); err != nil {
		writeProblem(w, nethttp.StatusNotFound, "public_notice_not_found")
		return
	}
	if _, err := uuid.Parse(parts[1]); err != nil {
		writeProblem(w, nethttp.StatusNotFound, "public_notice_not_found")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	notice, err := s.Consent.GetPublicNotice(r.Context(), parts[0], parts[1], parts[2])
	if errors.Is(err, consent.ErrNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "public_notice_not_found")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "public_notice_fetch_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"notice": notice})
}

func (s Server) privacyConsentCollect(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	var request consent.ConsentRequest
	if err := decodePrivacyJSON(w, r, &request); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_consent_collection")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	if request.IdempotencyKey == "" {
		request.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	event, err := s.Consent.CollectConsent(r.Context(), tenantIDFromContext(r.Context()),
		claims.ClientID, claims.Subject, request)
	if err != nil {
		if errors.Is(err, consent.ErrIdempotencyConflict) {
			writeProblem(w, nethttp.StatusConflict, "idempotency_key_conflict")
			return
		}
		writeProblem(w, nethttp.StatusBadRequest, "consent_collection_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"event": event})
}

func (s Server) privacyConsentWithdraw(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	var request consent.WithdrawalRequest
	if err := decodePrivacyJSON(w, r, &request); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_consent_withdrawal")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	if request.IdempotencyKey == "" {
		request.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	event, queued, err := s.Consent.WithdrawConsent(r.Context(), tenantIDFromContext(r.Context()),
		claims.ClientID, claims.Subject, request)
	if errors.Is(err, consent.ErrConflict) {
		writeProblem(w, nethttp.StatusConflict, "consent_not_currently_granted")
		return
	}
	if errors.Is(err, consent.ErrIdempotencyConflict) {
		writeProblem(w, nethttp.StatusConflict, "idempotency_key_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "consent_withdrawal_failed")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"event": event, "propagation_tasks_queued": queued})
}

func (s Server) privacyConsentCurrent(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	organisationID, subjectRef, ok := privacySubjectQuery(w, r)
	if !ok {
		return
	}
	states, err := s.Consent.ListConsentStates(r.Context(), tenantIDFromContext(r.Context()), organisationID, subjectRef)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "consent_state_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"consents": states})
}

func (s Server) privacyConsentEvents(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	organisationID, subjectRef, ok := privacySubjectQuery(w, r)
	if !ok {
		return
	}
	from, err := parseOptionalTime(r.URL.Query().Get("from"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_from_timestamp")
		return
	}
	to, err := parseOptionalTime(r.URL.Query().Get("to"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_to_timestamp")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := s.Consent.ListEvents(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, subjectRef, from, to, limit)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "consent_event_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": events})
}

func (s Server) privacyPreferences(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	if r.Method == nethttp.MethodGet {
		organisationID, subjectRef, ok := privacySubjectQuery(w, r)
		if !ok {
			return
		}
		preferences, err := s.Consent.ListPreferences(r.Context(), tenantIDFromContext(r.Context()), organisationID, subjectRef)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "privacy_preference_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"preferences": preferences})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request consent.PreferenceRequest
	if err := decodePrivacyJSON(w, r, &request); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_privacy_preference")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	if request.IdempotencyKey == "" {
		request.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	}
	event, err := s.Consent.SetPreference(r.Context(), tenantIDFromContext(r.Context()),
		claims.ClientID, claims.Subject, request)
	if errors.Is(err, consent.ErrIdempotencyConflict) {
		writeProblem(w, nethttp.StatusConflict, "idempotency_key_conflict")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "privacy_preference_update_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"event": event})
}

func (s Server) privacySyncDestinations(w nethttp.ResponseWriter, r *nethttp.Request) {
	if !s.requireConsentStore(w) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if r.Method == nethttp.MethodGet {
		if organisationID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		destinations, err := s.Consent.ListDestinations(r.Context(), tenantIDFromContext(r.Context()), organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "sync_destination_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"destinations": destinations})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requirePrivacyAdmin(w, r) {
		return
	}
	var destination consent.SyncDestination
	if err := decodePrivacyJSON(w, r, &destination); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_sync_destination")
		return
	}
	if destination.OrganisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	claims, _ := auth.Principal(r.Context())
	destination.CreatedBy = claims.Subject
	created, err := s.Consent.CreateDestination(r.Context(), tenantIDFromContext(r.Context()), destination)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "sync_destination_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"destination": created})
}

func (s Server) privacySyncPending(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	destinationCode := r.URL.Query().Get("destination_code")
	if organisationID == "" || destinationCode == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_destination_required")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	tasks, err := s.Consent.ListPendingTasks(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, destinationCode, claims.ClientID, limit)
	if errors.Is(err, consent.ErrUnauthorizedConnector) {
		writeProblem(w, nethttp.StatusForbidden, "sync_connector_not_authorized")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "sync_task_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"tasks": tasks})
}

func (s Server) privacySyncTask(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost || !strings.HasSuffix(r.URL.Path, "/ack") {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	taskID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/privacy/sync/tasks/"), "/ack")
	organisationID := r.URL.Query().Get("organisation_id")
	if taskID == "" || strings.Contains(taskID, "/") || organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_sync_task")
		return
	}
	var acknowledgement consent.SyncAcknowledgement
	if err := decodePrivacyJSON(w, r, &acknowledgement); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_sync_acknowledgement")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	err := s.Consent.AcknowledgeTask(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, claims.ClientID, taskID, acknowledgement)
	if errors.Is(err, consent.ErrUnauthorizedConnector) {
		writeProblem(w, nethttp.StatusForbidden, "sync_connector_not_authorized")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "sync_task_acknowledgement_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]string{"status": "recorded"})
}

func (s Server) privacyReconciliationSnapshot(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	destinationCode := r.URL.Query().Get("destination_code")
	if organisationID == "" || destinationCode == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_destination_required")
		return
	}
	since, err := parseOptionalTime(r.URL.Query().Get("since"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_reconciliation_timestamp")
		return
	}
	if since.IsZero() {
		since = time.Unix(0, 0).UTC()
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	consents, preferences, err := s.Consent.ReconciliationSnapshot(r.Context(),
		tenantIDFromContext(r.Context()), organisationID, destinationCode, claims.ClientID, since)
	if errors.Is(err, consent.ErrUnauthorizedConnector) {
		writeProblem(w, nethttp.StatusForbidden, "sync_connector_not_authorized")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "reconciliation_snapshot_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"consents": consents, "preferences": preferences})
}

func (s Server) privacyReconciliationReport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) {
		return
	}
	var input consent.ReconciliationInput
	if err := decodePrivacyJSON(w, r, &input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_reconciliation_report")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	claims, ok := authenticatedClient(w, r)
	if !ok {
		return
	}
	report, err := s.Consent.SubmitReconciliation(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, claims.ClientID, claims.Subject, input)
	if errors.Is(err, consent.ErrUnauthorizedConnector) {
		writeProblem(w, nethttp.StatusForbidden, "sync_connector_not_authorized")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "reconciliation_report_failed")
		return
	}
	writeJSON(w, nethttp.StatusAccepted, map[string]any{"report": report, "reconciliation_tasks_queued": report.MismatchCount})
}

func (s Server) privacyConsentExpiry(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	count, err := s.Consent.ProcessExpiries(r.Context(), tenantIDFromContext(r.Context()), organisationID, 250)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "consent_expiry_processing_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]int{"expired": count})
}

func (s Server) privacyAuditExport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if !s.requireConsentStore(w) || !s.requirePrivacyAdmin(w, r) {
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	from, err := parseOptionalTime(r.URL.Query().Get("from"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_from_timestamp")
		return
	}
	to, err := parseOptionalTime(r.URL.Query().Get("to"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_to_timestamp")
		return
	}
	events, err := s.Consent.ListEvents(r.Context(), tenantIDFromContext(r.Context()),
		organisationID, r.URL.Query().Get("subject_ref"), from, to, 10000)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "consent_audit_export_failed")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="privacy-consent-audit.csv"`)
	writer := csv.NewWriter(w)
	_ = writer.Write([]string{"event_id", "subject_ref", "purpose", "preference", "jurisdiction",
		"event_type", "choice", "notice_code", "notice_version", "source_application",
		"channel", "occurred_at", "expires_at", "evidence_hash"})
	for _, event := range events {
		expires := ""
		if event.ExpiresAt != nil {
			expires = event.ExpiresAt.UTC().Format(time.RFC3339)
		}
		row := []string{event.ID, event.SubjectRef, event.PurposeCode, event.PreferenceCode,
			event.JurisdictionCode, event.EventType, event.PreferenceChoice, event.NoticeCode,
			strconv.Itoa(event.NoticeVersion), event.SourceApplication, event.CollectionChannel,
			event.OccurredAt.UTC().Format(time.RFC3339), expires, event.EvidenceHash}
		for i := range row {
			row[i] = safeCSVCell(row[i])
		}
		if err = writer.Write(row); err != nil {
			return
		}
	}
	writer.Flush()
	if err = writer.Error(); err != nil {
		return
	}
}

func (s Server) requireConsentStore(w nethttp.ResponseWriter) bool {
	if s.Consent == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "privacy_consent_store_not_configured")
		return false
	}
	return true
}

func (s Server) requirePrivacyAdmin(w nethttp.ResponseWriter, r *nethttp.Request) bool {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return false
	}
	if !auth.ContainsRole(claims.Roles, "privacy-admin") {
		writeProblem(w, nethttp.StatusForbidden, "insufficient_privileges")
		return false
	}
	return true
}

func authenticatedClient(w nethttp.ResponseWriter, r *nethttp.Request) (auth.Claims, bool) {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return auth.Claims{}, false
	}
	if strings.TrimSpace(claims.ClientID) == "" {
		writeProblem(w, nethttp.StatusUnauthorized, "authorized_client_missing")
		return auth.Claims{}, false
	}
	return claims, true
}

func privacySubjectQuery(w nethttp.ResponseWriter, r *nethttp.Request) (string, string, bool) {
	organisationID := r.URL.Query().Get("organisation_id")
	subjectRef := r.URL.Query().Get("subject_ref")
	if organisationID == "" || subjectRef == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_and_subject_required")
		return "", "", false
	}
	if len(subjectRef) > 256 {
		writeProblem(w, nethttp.StatusBadRequest, "subject_reference_too_long")
		return "", "", false
	}
	return organisationID, subjectRef, true
}

func decodePrivacyJSON(w nethttp.ResponseWriter, r *nethttp.Request, target any) error {
	decoder := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 256<<10))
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

func parseOptionalTime(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

func safeNoticeURL(value string) bool {
	if value == "" {
		return true
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil
}
