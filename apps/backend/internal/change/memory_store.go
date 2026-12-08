package change

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

type MemoryStore struct {
	Monitors  map[string]SourceMonitor
	Documents []IngestedDocument
	Versions  map[string][]DocumentVersion
	Summaries map[string]AIChangeSummary
	Impacts   map[string][]CustomerImpact
	Tasks     map[string][]ComplianceTask
	Alerts    map[string][]ChangeAlert
	History   map[string][]ChangeHistory
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		Monitors:  map[string]SourceMonitor{},
		Versions:  map[string][]DocumentVersion{},
		Summaries: map[string]AIChangeSummary{},
		Impacts:   map[string][]CustomerImpact{},
		Tasks:     map[string][]ComplianceTask{},
		Alerts:    map[string][]ChangeAlert{},
		History:   map[string][]ChangeHistory{},
	}
}

func (m *MemoryStore) ListMonitors(ctx context.Context) ([]SourceMonitor, error) {
	var result []SourceMonitor
	for _, monitor := range m.Monitors {
		result = append(result, monitor)
	}
	return result, nil
}

func (m *MemoryStore) RunMonitor(ctx context.Context, monitorID string) (IngestedDocument, error) {
	monitor, ok := m.Monitors[monitorID]
	if !ok {
		return IngestedDocument{}, ErrNotFound
	}
	if !strings.HasPrefix(monitor.SourceID, "official-") {
		return IngestedDocument{}, ErrUnsafeSource
	}
	document := IngestedDocument{
		ID: uuid.NewString(), SourceID: monitor.SourceID,
		DocumentHash:    "sha256-placeholder",
		IngestionStatus: "ingested", ExtractionStatus: "pending",
	}
	m.Documents = append(m.Documents, document)
	return document, nil
}

func (m *MemoryStore) IngestDocument(ctx context.Context, sourceID, title string, publicationDate, effectiveDate *time.Time) (IngestedDocument, error) {
	document := IngestedDocument{
		ID: uuid.NewString(), SourceID: sourceID, Title: title,
		PublicationDate: publicationDate, EffectiveDate: effectiveDate,
		DocumentHash: "sha256-placeholder", IngestionStatus: "ingested",
		ExtractionStatus: "pending",
	}
	m.Documents = append(m.Documents, document)
	return document, nil
}

func (m *MemoryStore) ListDocuments(ctx context.Context, sourceID string) ([]IngestedDocument, error) {
	var result []IngestedDocument
	for _, document := range m.Documents {
		if sourceID == "" || document.SourceID == sourceID {
			result = append(result, document)
		}
	}
	return result, nil
}

func (m *MemoryStore) ListVersions(ctx context.Context, documentID string) ([]DocumentVersion, error) {
	return m.Versions[documentID], nil
}

func (m *MemoryStore) CreateAISummary(ctx context.Context, summary AIChangeSummary) (AIChangeSummary, error) {
	summary.ID = uuid.NewString()
	summary.HumanApproved = false
	m.Summaries[summary.ID] = summary
	return summary, nil
}

func (m *MemoryStore) ApproveAISummary(ctx context.Context, summaryID, reviewer string) (AIChangeSummary, error) {
	summary, ok := m.Summaries[summaryID]
	if !ok {
		return AIChangeSummary{}, ErrNotFound
	}
	if strings.TrimSpace(reviewer) == "" {
		return AIChangeSummary{}, ErrHumanApprovalRequired
	}
	summary.HumanApproved = true
	summary.ReviewedBy = reviewer
	m.Summaries[summaryID] = summary
	return summary, nil
}

func (m *MemoryStore) CreateCustomerImpact(ctx context.Context, tenantID string, impact CustomerImpact) (CustomerImpact, error) {
	impact.ID = uuid.NewString()
	impact.TenantID = tenantID
	impact.AssessmentStatus = "draft"
	impact.HumanApproved = false
	m.Impacts[tenantID] = append(m.Impacts[tenantID], impact)
	return impact, nil
}

func (m *MemoryStore) ApproveCustomerImpact(ctx context.Context, tenantID, impactID, reviewer string) (CustomerImpact, error) {
	for index, impact := range m.Impacts[tenantID] {
		if impact.ID == impactID {
			if strings.TrimSpace(reviewer) == "" {
				return CustomerImpact{}, ErrHumanApprovalRequired
			}
			impact.AssessmentStatus = "approved"
			impact.HumanApproved = true
			impact.ReviewedBy = reviewer
			m.Impacts[tenantID][index] = impact
			return impact, nil
		}
	}
	return CustomerImpact{}, ErrNotFound
}

func (m *MemoryStore) ListCustomerImpacts(ctx context.Context, tenantID string) ([]CustomerImpact, error) {
	return m.Impacts[tenantID], nil
}

func (m *MemoryStore) CreateTask(ctx context.Context, tenantID string, task ComplianceTask) (ComplianceTask, error) {
	task.ID = uuid.NewString()
	task.TenantID = tenantID
	if task.Status == "" {
		task.Status = "open"
	}
	m.Tasks[tenantID] = append(m.Tasks[tenantID], task)
	return task, nil
}

func (m *MemoryStore) ListTasks(ctx context.Context, tenantID string) ([]ComplianceTask, error) {
	return m.Tasks[tenantID], nil
}

func (m *MemoryStore) CreateAlert(ctx context.Context, tenantID string, alert ChangeAlert) (ChangeAlert, error) {
	alert.ID = uuid.NewString()
	alert.TenantID = tenantID
	if alert.Status == "" {
		alert.Status = "pending"
	}
	m.Alerts[tenantID] = append(m.Alerts[tenantID], alert)
	return alert, nil
}

func (m *MemoryStore) ListAlerts(ctx context.Context, tenantID string) ([]ChangeAlert, error) {
	return m.Alerts[tenantID], nil
}

func (m *MemoryStore) ListHistory(ctx context.Context, changeID string) ([]ChangeHistory, error) {
	return m.History[changeID], nil
}

func (m *MemoryStore) RecordHistory(ctx context.Context, tenantID string, history ChangeHistory) (ChangeHistory, error) {
	history.ID = uuid.NewString()
	m.History[history.ChangeID] = append(m.History[history.ChangeID], history)
	return history, nil
}
