package http

import (
	"encoding/json"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	changePkg "github.com/global-privacy-os/backend/internal/change"
)

func (s Server) changeMonitors(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		monitors, err := s.Change.ListMonitors(r.Context())
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "monitor_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"monitors": monitors})
		return
	}
	if r.Method == nethttp.MethodPost {
		var request struct {
			MonitorID string `json:"monitor_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.MonitorID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_monitor_run")
			return
		}
		document, err := s.Change.RunMonitor(r.Context(), request.MonitorID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "monitor_run_failed")
			return
		}
		writeJSON(w, nethttp.StatusAccepted, map[string]any{"document": document})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) changeDocuments(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodGet {
		documents, err := s.Change.ListDocuments(r.Context(), r.URL.Query().Get("source_id"))
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "document_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"documents": documents})
		return
	}
	if r.Method == nethttp.MethodPost {
		var request struct {
			SourceID        string     `json:"source_id"`
			Title           string     `json:"title"`
			PublicationDate *time.Time `json:"publication_date"`
			EffectiveDate   *time.Time `json:"effective_date"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.SourceID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_document_ingestion")
			return
		}
		document, err := s.Change.IngestDocument(r.Context(), request.SourceID, request.Title,
			request.PublicationDate, request.EffectiveDate)
		if err == changePkg.ErrUnsafeSource {
			writeProblem(w, nethttp.StatusBadRequest, "source_is_not_verified_official")
			return
		}
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "document_ingestion_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"document": document})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) changeDocumentVersions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	versions, err := s.Change.ListVersions(r.Context(), r.URL.Query().Get("document_id"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "document_version_list_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"versions": versions})
}

func (s Server) changeAISummaries(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method == nethttp.MethodPost {
		var summary changePkg.AIChangeSummary
		if err := json.NewDecoder(r.Body).Decode(&summary); err != nil ||
			summary.ChangeID == "" || strings.TrimSpace(summary.Summary) == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_ai_change_summary")
			return
		}
		created, err := s.Change.CreateAISummary(r.Context(), summary)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "ai_summary_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"summary": created})
		return
	}
	var request struct {
		Action    string `json:"action"`
		SummaryID string `json:"summary_id"`
	}
	if r.Method != nethttp.MethodPatch {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
		request.Action != "approve" || request.SummaryID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_ai_summary_approval")
		return
	}
	claims, _ := auth.Principal(r.Context())
	summary, err := s.Change.ApproveAISummary(r.Context(), request.SummaryID, claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "ai_summary_approval_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"summary": summary})
}

func (s Server) changeImpacts(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		impacts, err := s.Change.ListCustomerImpacts(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "impact_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"impacts": impacts})
		return
	}
	if r.Method == nethttp.MethodPost {
		var impact changePkg.CustomerImpact
		if err := json.NewDecoder(r.Body).Decode(&impact); err != nil ||
			impact.ChangeID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_customer_impact")
			return
		}
		created, err := s.Change.CreateCustomerImpact(r.Context(), tenantID, impact)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "impact_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"impact": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) changeImpactApprove(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		TenantID string `json:"tenant_id"`
		ImpactID string `json:"impact_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
		request.TenantID == "" || request.ImpactID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_customer_impact_approval")
		return
	}
	claims, _ := auth.Principal(r.Context())
	impact, err := s.Change.ApproveCustomerImpact(r.Context(), request.TenantID,
		request.ImpactID, claims.Subject)
	if err == changePkg.ErrHumanApprovalRequired {
		writeProblem(w, nethttp.StatusConflict, "human_approval_required")
		return
	}
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "impact_approval_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"impact": impact})
}

func (s Server) changeTasks(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		tasks, err := s.Change.ListTasks(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "task_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"tasks": tasks})
		return
	}
	if r.Method == nethttp.MethodPost {
		var task changePkg.ComplianceTask
		if err := json.NewDecoder(r.Body).Decode(&task); err != nil || task.Title == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_compliance_task")
			return
		}
		created, err := s.Change.CreateTask(r.Context(), tenantID, task)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "task_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"task": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) changeAlerts(w nethttp.ResponseWriter, r *nethttp.Request) {
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		alerts, err := s.Change.ListAlerts(r.Context(), tenantID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "alert_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"alerts": alerts})
		return
	}
	if r.Method == nethttp.MethodPost {
		var alert changePkg.ChangeAlert
		if err := json.NewDecoder(r.Body).Decode(&alert); err != nil ||
			alert.ChangeID == "" || alert.Title == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_change_alert")
			return
		}
		created, err := s.Change.CreateAlert(r.Context(), tenantID, alert)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "alert_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"alert": created})
		return
	}
	writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
}

func (s Server) changeHistory(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	history, err := s.Change.ListHistory(r.Context(), r.URL.Query().Get("change_id"))
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "change_history_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"history": history})
}
