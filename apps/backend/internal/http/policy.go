package http

import (
	"encoding/json"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/policy"
)

func (s Server) policyRules(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		rules, err := s.Policy.ListRules(r.Context(), r.URL.Query().Get("jurisdiction"), r.URL.Query().Get("industry"))
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "policy_rule_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"rules": rules})
		return
	}
	if r.Method == nethttp.MethodPost {
		var rule policy.RuleVersion
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil || strings.TrimSpace(rule.RuleKey) == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_rule")
			return
		}
		if len(rule.ApplicabilityConditions) == 0 && len(rule.TechnicalExpression) > 0 {
			rule.ApplicabilityConditions = rule.TechnicalExpression
		}
		created, err := s.Policy.CreateRule(r.Context(), rule)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "policy_rule_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"rule": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) policyApprove(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		RuleID    string `json:"rule_id"`
		Rationale string `json:"rationale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.RuleID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_approval")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if err := s.Policy.ApproveRule(r.Context(), request.RuleID, claims.Subject, request.Rationale); err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "policy_rule_approval_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"status": "approved"})
}

func (s Server) policyActivate(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		RuleID string `json:"rule_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.RuleID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_activation")
		return
	}
	rule, err := s.Policy.ActivateRule(r.Context(), request.RuleID)
	if err == policy.ErrApprovalRequired {
		writeProblem(w, nethttp.StatusConflict, "approved_legal_review_required")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "policy_rule_activation_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) policyRollback(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		RuleKey     string `json:"rule_key"`
		FromVersion string `json:"from_version_id"`
		ToVersion   string `json:"to_version_id"`
		Reason      string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
		request.RuleKey == "" || request.FromVersion == "" || request.ToVersion == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_rollback")
		return
	}
	claims, _ := auth.Principal(r.Context())
	rule, err := s.Policy.RollbackRule(r.Context(), request.RuleKey, request.FromVersion,
		request.ToVersion, request.Reason, claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "policy_rule_rollback_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"rule": rule})
}

func (s Server) policyEvaluate(w nethttp.ResponseWriter, r *nethttp.Request) {
	s.evaluatePolicy(w, r, false)
}

func (s Server) policySimulator(w nethttp.ResponseWriter, r *nethttp.Request) {
	s.evaluatePolicy(w, r, true)
}

func (s Server) evaluatePolicy(w nethttp.ResponseWriter, r *nethttp.Request, simulator bool) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input policy.EvaluationInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_evaluation")
		return
	}
	if input.AsOf.IsZero() {
		input.AsOf = time.Now().UTC()
	}
	tenantID := tenantIDFromContext(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	activityID := r.URL.Query().Get("processing_activity_id")
	result, err := s.Policy.Evaluate(r.Context(), tenantID, organisationID, activityID, input)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "policy_evaluation_failed")
		return
	}
	status := "evaluated"
	if simulator {
		status = "simulated"
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"status": status, "result": result})
}

func (s Server) policyTests(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		tests, err := s.Policy.ListTests(r.Context(), r.URL.Query().Get("rule_id"))
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "policy_test_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"tests": tests})
		return
	}
	if r.Method == nethttp.MethodPost {
		var test policy.RuleTest
		if err := json.NewDecoder(r.Body).Decode(&test); err != nil ||
			test.RuleID == "" || test.Name == "" || test.ExpectedOutcome == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_test")
			return
		}
		created, err := s.Policy.CreateTest(r.Context(), test)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "policy_test_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"test": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) policyTestRuns(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		RuleID string `json:"rule_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.RuleID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_policy_test_run")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	claims, _ := auth.Principal(r.Context())
	runs, err := s.Policy.RunTests(r.Context(), tenantID, request.RuleID, claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "policy_test_run_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"runs": runs})
}
