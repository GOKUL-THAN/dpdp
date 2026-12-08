package change

import (
	"context"
	"errors"
	"time"
)

var ErrNotFound = errors.New("change management record not found")
var ErrHumanApprovalRequired = errors.New("human approval is required")
var ErrUnsafeSource = errors.New("document source is not an approved official source")

type Store interface {
	ListMonitors(ctx context.Context) ([]SourceMonitor, error)
	RunMonitor(ctx context.Context, monitorID string) (IngestedDocument, error)
	IngestDocument(ctx context.Context, sourceID, title string, publicationDate, effectiveDate *time.Time) (IngestedDocument, error)
	ListDocuments(ctx context.Context, sourceID string) ([]IngestedDocument, error)
	ListVersions(ctx context.Context, documentID string) ([]DocumentVersion, error)
	CreateAISummary(ctx context.Context, summary AIChangeSummary) (AIChangeSummary, error)
	ApproveAISummary(ctx context.Context, summaryID, reviewer string) (AIChangeSummary, error)
	CreateCustomerImpact(ctx context.Context, tenantID string, impact CustomerImpact) (CustomerImpact, error)
	ApproveCustomerImpact(ctx context.Context, tenantID, impactID, reviewer string) (CustomerImpact, error)
	ListCustomerImpacts(ctx context.Context, tenantID string) ([]CustomerImpact, error)
	CreateTask(ctx context.Context, tenantID string, task ComplianceTask) (ComplianceTask, error)
	ListTasks(ctx context.Context, tenantID string) ([]ComplianceTask, error)
	CreateAlert(ctx context.Context, tenantID string, alert ChangeAlert) (ChangeAlert, error)
	ListAlerts(ctx context.Context, tenantID string) ([]ChangeAlert, error)
	ListHistory(ctx context.Context, changeID string) ([]ChangeHistory, error)
	RecordHistory(ctx context.Context, tenantID string, history ChangeHistory) (ChangeHistory, error)
}
