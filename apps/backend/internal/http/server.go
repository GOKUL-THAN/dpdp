package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/global-privacy-os/backend/internal/assistant"
	"github.com/global-privacy-os/backend/internal/audit"
	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/change"
	"github.com/global-privacy-os/backend/internal/children"
	"github.com/global-privacy-os/backend/internal/compliance"
	"github.com/global-privacy-os/backend/internal/consent"
	"github.com/global-privacy-os/backend/internal/dashboard"
	"github.com/global-privacy-os/backend/internal/deletion"
	"github.com/global-privacy-os/backend/internal/grievances"
	"github.com/global-privacy-os/backend/internal/impact"
	"github.com/global-privacy-os/backend/internal/incidents"
	"github.com/global-privacy-os/backend/internal/integrations"
	"github.com/global-privacy-os/backend/internal/inventory"
	"github.com/global-privacy-os/backend/internal/observability"
	"github.com/global-privacy-os/backend/internal/policy"
	"github.com/global-privacy-os/backend/internal/regulatory"
	"github.com/global-privacy-os/backend/internal/retention"
	"github.com/global-privacy-os/backend/internal/rights"
	"github.com/global-privacy-os/backend/internal/security"
	"github.com/global-privacy-os/backend/internal/tenancy"
	"github.com/global-privacy-os/backend/internal/transfers"
	"github.com/global-privacy-os/backend/internal/vendors"
	"github.com/global-privacy-os/backend/internal/workflows"
)

type Server struct {
	Pool               *pgxpool.Pool
	Auth               *auth.Middleware
	Admin              *auth.KeycloakAdmin
	Tenancy            tenancy.Store
	Regulatory         regulatory.Store
	Policy             policy.Store
	Change             change.Store
	Inventory          inventory.Store
	Consent            consent.Store
	Children           children.Store
	Compliance         compliance.Store
	Audit              audit.Store
	AuditDocuments     audit.DocumentStorage
	AgeAssurer         children.AgeAssurer
	Rights             rights.Store
	Grievances         grievances.Store
	GrievanceDocuments grievances.DocumentStorage
	Retention          retention.Store
	Deletion           deletion.Store
	Dashboard          *dashboard.PostgresStore
	Incidents          incidents.Store
	Impact             impact.Store
	Transfers          transfers.Store
	Vendors            vendors.Store
	Security           security.Store
	Tokenizer          security.Tokenizer
	Metrics            *observability.HTTPMetrics
	MetricsToken       string
	DeletionProviders  deletion.ProviderRegistry
	DeletionSigner     deletion.CertificateSigner
	NoticeDraft        consent.NoticeDraftGenerator
	Assistant          *assistant.Service
	Integrations       *integrations.Service
	Workflows          *workflows.Service
}

type response struct {
	Status    string `json:"status"`
	Timestamp string `json:"timestamp"`
}

func (s Server) Routes() nethttp.Handler {
	mux := nethttp.NewServeMux()
	metrics := s.Metrics
	if metrics == nil {
		metrics = observability.NewHTTPMetrics()
	}
	mux.Handle("/metrics", metrics.ServeHTTP(s.MetricsToken))
	mux.HandleFunc("/health/live", s.live)
	mux.HandleFunc("/health/ready", s.ready)
	mux.HandleFunc("/openapi.json", s.openAPI)
	mux.HandleFunc("/api/v1/status", s.status)
	mux.Handle("/api/v1/auth/me", s.authenticate(nethttp.HandlerFunc(s.me)))
	mux.Handle("/api/v1/auth/sessions", s.authenticate(nethttp.HandlerFunc(s.sessions)))
	mux.Handle("/api/v1/auth/sessions/", s.authenticate(nethttp.HandlerFunc(s.sessions)))
	mux.Handle("/api/v1/auth/history", s.authenticate(nethttp.HandlerFunc(s.history)))
	mux.Handle("/api/v1/auth/logout", s.authenticate(nethttp.HandlerFunc(s.logout)))
	mux.Handle("/api/v1/admin/users/invitations", s.requireAdmin(nethttp.HandlerFunc(s.invite)))
	mux.Handle("/api/v1/admin/users/", s.requireAdmin(nethttp.HandlerFunc(s.userLifecycle)))
	mux.Handle("/api/v1/tenants/register", s.authenticate(nethttp.HandlerFunc(s.registerTenant)))
	mux.Handle("/api/v1/tenants/switch", s.authenticate(nethttp.HandlerFunc(s.switchTenant)))
	mux.Handle("/api/v1/tenants", s.authenticate(nethttp.HandlerFunc(s.tenants)))
	mux.Handle("/api/v1/tenants/current", s.withTenant(nethttp.HandlerFunc(s.currentTenant)))
	mux.Handle("/api/v1/organisations", s.withTenant(nethttp.HandlerFunc(s.organisations)))
	mux.Handle("/api/v1/organisations/", s.withTenant(nethttp.HandlerFunc(s.organisationItem)))
	mux.Handle("/api/v1/branches", s.withTenant(nethttp.HandlerFunc(s.branches)))
	mux.Handle("/api/v1/departments", s.withTenant(nethttp.HandlerFunc(s.departments)))
	mux.Handle("/api/v1/employees", s.withTenant(nethttp.HandlerFunc(s.employees)))
	mux.Handle("/api/v1/plans", s.authenticate(nethttp.HandlerFunc(s.plans)))
	mux.Handle("/api/v1/entitlements", s.withTenant(nethttp.HandlerFunc(s.entitlements)))
	mux.Handle("/api/v1/dashboard/executive", s.withTenantFeatures([]string{"advanced_reporting"}, nethttp.HandlerFunc(s.executiveDashboard)))
	mux.Handle("/api/v1/dashboard/executive/export.csv", s.withTenantFeatures([]string{"advanced_reporting"}, nethttp.HandlerFunc(s.executiveDashboardExport)))
	mux.Handle("/api/v1/assistant/ask", s.withTenantFeatures([]string{"ai"}, nethttp.HandlerFunc(s.assistantAsk)))
	mux.Handle("/api/v1/assistant/documents", s.withTenantFeatures([]string{"ai"}, nethttp.HandlerFunc(s.assistantDocuments)))
	mux.Handle("/api/v1/assistant/documents/review", s.withTenantFeatures([]string{"ai"}, nethttp.HandlerFunc(s.assistantDocumentReview)))
	mux.Handle("/api/v1/assistant/answers", s.withTenantFeatures([]string{"ai"}, nethttp.HandlerFunc(s.assistantAnswers)))
	mux.Handle("/api/v1/assistant/answers/review", s.withTenantFeatures([]string{"ai"}, nethttp.HandlerFunc(s.assistantAnswerReview)))
	mux.Handle("/api/v1/regulatory/jurisdictions", s.authenticate(nethttp.HandlerFunc(s.regulatoryJurisdictions)))
	mux.Handle("/api/v1/regulatory/authorities", s.authenticate(nethttp.HandlerFunc(s.regulatoryAuthorities)))
	mux.Handle("/api/v1/regulatory/sources", s.authenticate(nethttp.HandlerFunc(s.regulatorySources)))
	mux.Handle("/api/v1/regulatory/regulations", s.authenticate(nethttp.HandlerFunc(s.regulatoryRegulations)))
	mux.Handle("/api/v1/regulatory/versions", s.requireAdmin(nethttp.HandlerFunc(s.regulatoryVersions)))
	mux.Handle("/api/v1/regulatory/provisions", s.requireAdmin(nethttp.HandlerFunc(s.regulatoryProvisions)))
	mux.Handle("/api/v1/regulatory/amendments", s.requireAdmin(nethttp.HandlerFunc(s.regulatoryAmendments)))
	mux.Handle("/api/v1/regulatory/rules", s.requireAdmin(nethttp.HandlerFunc(s.regulatoryRules)))
	mux.Handle("/api/v1/regulatory/reviews", s.requireAdmin(nethttp.HandlerFunc(s.regulatoryReviews)))
	mux.Handle("/api/v1/regulatory/assessments", s.withTenant(nethttp.HandlerFunc(s.regulatoryAssessments)))
	mux.Handle("/api/v1/regulatory/obligations", s.withTenant(nethttp.HandlerFunc(s.regulatoryObligations)))
	mux.Handle("/api/v1/regulatory/deadlines", s.withTenant(nethttp.HandlerFunc(s.regulatoryDeadlines)))
	mux.Handle("/api/v1/regulatory/changes", s.requireAdmin(nethttp.HandlerFunc(s.regulatoryChanges)))
	mux.Handle("/api/v1/regulatory/changes/notify", s.withTenant(nethttp.HandlerFunc(s.notifyRegulatoryChange)))
	mux.Handle("/api/v1/policy/rules", s.requireAdmin(nethttp.HandlerFunc(s.policyRules)))
	mux.Handle("/api/v1/policy/rules/approve", s.requireAdmin(nethttp.HandlerFunc(s.policyApprove)))
	mux.Handle("/api/v1/policy/rules/activate", s.requireAdmin(nethttp.HandlerFunc(s.policyActivate)))
	mux.Handle("/api/v1/policy/rules/rollback", s.requireAdmin(nethttp.HandlerFunc(s.policyRollback)))
	mux.Handle("/api/v1/policy/evaluate", s.withTenant(nethttp.HandlerFunc(s.policyEvaluate)))
	mux.Handle("/api/v1/policy/simulator", s.withTenant(nethttp.HandlerFunc(s.policySimulator)))
	mux.Handle("/api/v1/policy/tests", s.requireAdmin(nethttp.HandlerFunc(s.policyTests)))
	mux.Handle("/api/v1/policy/test-runs", s.withTenant(nethttp.HandlerFunc(s.policyTestRuns)))
	mux.Handle("/api/v1/change/monitors", s.requireAdmin(nethttp.HandlerFunc(s.changeMonitors)))
	mux.Handle("/api/v1/change/documents", s.requireAdmin(nethttp.HandlerFunc(s.changeDocuments)))
	mux.Handle("/api/v1/change/document-versions", s.requireAdmin(nethttp.HandlerFunc(s.changeDocumentVersions)))
	mux.Handle("/api/v1/change/ai-summaries", s.withTenantFeatures([]string{"ai"},
		s.requireAdmin(nethttp.HandlerFunc(s.changeAISummaries))))
	mux.Handle("/api/v1/change/impacts", s.withTenant(nethttp.HandlerFunc(s.changeImpacts)))
	mux.Handle("/api/v1/change/impacts/approve", s.requireAdmin(nethttp.HandlerFunc(s.changeImpactApprove)))
	mux.Handle("/api/v1/change/tasks", s.withTenant(nethttp.HandlerFunc(s.changeTasks)))
	mux.Handle("/api/v1/change/alerts", s.withTenant(nethttp.HandlerFunc(s.changeAlerts)))
	mux.Handle("/api/v1/change/history", s.authenticate(nethttp.HandlerFunc(s.changeHistory)))
	mux.Handle("/api/v1/inventory/assets", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryAssets)))
	mux.Handle("/api/v1/inventory/assets/", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryAssetItem)))
	mux.Handle("/api/v1/inventory/summary", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventorySummary)))
	mux.Handle("/api/v1/inventory/categories", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryCategories)))
	mux.Handle("/api/v1/inventory/classification-schemes", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryClassificationSchemes)))
	mux.Handle("/api/v1/inventory/lineage", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryLineage)))
	mux.Handle("/api/v1/inventory/export.csv", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryExport)))
	mux.Handle("/api/v1/inventory/discovery/import", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.inventoryDiscoveryImport)))
	mux.Handle("/api/v1/integrations/connector-types", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationConnectorTypes)))
	mux.Handle("/api/v1/integrations/connectors", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationConnectors)))
	mux.Handle("/api/v1/integrations/connectors/", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationConnectorItem)))
	mux.Handle("/api/v1/integrations/discovery/runs", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationRuns)))
	mux.Handle("/api/v1/integrations/audit", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationAudit)))
	mux.Handle("/api/v1/integrations/agent/runs/claim", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationAgentClaim)))
	mux.Handle("/api/v1/integrations/agent/runs/", s.withTenantFeatures([]string{"data_inventory"}, nethttp.HandlerFunc(s.integrationAgentRun)))
	mux.Handle("/api/v1/workflows/definitions", s.withTenant(nethttp.HandlerFunc(s.workflowDefinitions)))
	mux.Handle("/api/v1/workflows/definitions/", s.withTenant(nethttp.HandlerFunc(s.workflowDefinitionItem)))
	mux.Handle("/api/v1/workflows/notification-templates", s.withTenant(nethttp.HandlerFunc(s.workflowTemplates)))
	mux.Handle("/api/v1/workflows/events", s.withTenant(nethttp.HandlerFunc(s.workflowEvents)))
	mux.Handle("/api/v1/workflows/runs", s.withTenant(nethttp.HandlerFunc(s.workflowRuns)))
	mux.Handle("/api/v1/workflows/tasks", s.withTenant(nethttp.HandlerFunc(s.workflowTasks)))
	mux.Handle("/api/v1/workflows/tasks/", s.withTenant(nethttp.HandlerFunc(s.workflowTasks)))
	mux.Handle("/api/v1/workflows/history", s.withTenant(nethttp.HandlerFunc(s.workflowHistory)))
	mux.Handle("/api/v1/workflows/configuration-history", s.withTenant(nethttp.HandlerFunc(s.workflowConfigurationHistory)))
	mux.Handle("/api/v1/workflows/notifications", s.withTenant(nethttp.HandlerFunc(s.workflowNotifications)))
	mux.Handle("/api/v1/workflows/notifications/", s.withTenant(nethttp.HandlerFunc(s.workflowNotifications)))
	mux.Handle("/api/v1/workflows/worker/process", s.withTenant(nethttp.HandlerFunc(s.workflowWorkerProcess)))
	mux.Handle("/api/v1/privacy/purposes", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyPurposes)))
	mux.Handle("/api/v1/privacy/jurisdiction-rules", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyRules)))
	mux.Handle("/api/v1/privacy/jurisdiction-rules/review", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyRuleReview)))
	mux.Handle("/api/v1/privacy/jurisdiction-rules/activate", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyRuleActivate)))
	mux.Handle("/api/v1/privacy/notices", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNotices)))
	mux.Handle("/api/v1/privacy/notices/", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeSubroutes)))
	mux.Handle("/api/v1/privacy/notices/publish", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticePublish)))
	mux.Handle("/api/v1/privacy/notice-templates", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeTemplates)))
	mux.Handle("/api/v1/privacy/notice-templates/review", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeTemplateReview)))
	mux.Handle("/api/v1/privacy/notices/review", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeReview)))
	mux.Handle("/api/v1/privacy/notices/translations", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeTranslations)))
	mux.Handle("/api/v1/privacy/notices/history", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeHistory)))
	mux.Handle("/api/v1/privacy/notices/acknowledgements", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeAcknowledgements)))
	mux.Handle("/api/v1/privacy/notices/acknowledge", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeAcknowledge)))
	mux.Handle("/api/v1/privacy/notices/notifications", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeNotifications)))
	mux.Handle("/api/v1/privacy/notices/notifications/ack", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyNoticeNotificationAcknowledge)))
	mux.Handle("/api/v1/privacy/notices/ai-draft", s.withTenantFeatures([]string{"consent", "ai"}, nethttp.HandlerFunc(s.privacyNoticeAIDraft)))
	mux.Handle("/api/v1/public/privacy-notices/", nethttp.HandlerFunc(s.publicPrivacyNotice))
	mux.Handle("/api/v1/privacy/consents/collect", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyConsentCollect)))
	mux.Handle("/api/v1/privacy/consents/withdraw", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyConsentWithdraw)))
	mux.Handle("/api/v1/privacy/consents/current", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyConsentCurrent)))
	mux.Handle("/api/v1/privacy/consents/events", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyConsentEvents)))
	mux.Handle("/api/v1/privacy/preferences", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyPreferences)))
	mux.Handle("/api/v1/privacy/sync/destinations", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacySyncDestinations)))
	mux.Handle("/api/v1/privacy/sync/pending", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacySyncPending)))
	mux.Handle("/api/v1/privacy/sync/tasks/", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacySyncTask)))
	mux.Handle("/api/v1/privacy/sync/reconciliation/snapshot", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyReconciliationSnapshot)))
	mux.Handle("/api/v1/privacy/sync/reconciliation/report", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyReconciliationReport)))
	mux.Handle("/api/v1/privacy/consents/expiry/process", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyConsentExpiry)))
	mux.Handle("/api/v1/privacy/audit.csv", s.withTenantFeatures([]string{"consent"}, nethttp.HandlerFunc(s.privacyAuditExport)))
	mux.Handle("/api/v1/rights/rules", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsRules)))
	mux.Handle("/api/v1/rights/rules/review", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsRuleReview)))
	mux.Handle("/api/v1/rights/rules/activate", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsRuleActivate)))
	mux.Handle("/api/v1/rights/requests", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsRequests)))
	mux.Handle("/api/v1/rights/requests/action", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsAction)))
	mux.Handle("/api/v1/rights/requests/history", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsHistory)))
	mux.Handle("/api/v1/rights/requests/evidence", s.withTenantFeatures([]string{"rights"}, nethttp.HandlerFunc(s.individualRightsEvidence)))
	mux.Handle("/api/v1/public/individual-rights/", nethttp.HandlerFunc(s.publicIndividualRights))
	mux.Handle("/api/v1/grievances/rules", s.withTenant(nethttp.HandlerFunc(s.grievanceRules)))
	mux.Handle("/api/v1/grievances/rules/review", s.withTenant(nethttp.HandlerFunc(s.grievanceRuleReview)))
	mux.Handle("/api/v1/grievances/rules/activate", s.withTenant(nethttp.HandlerFunc(s.grievanceRuleActivate)))
	mux.Handle("/api/v1/grievances/complaints", s.withTenant(nethttp.HandlerFunc(s.grievanceComplaints)))
	mux.Handle("/api/v1/grievances/complaints/action", s.withTenant(nethttp.HandlerFunc(s.grievanceAction)))
	mux.Handle("/api/v1/grievances/complaints/review", s.withTenant(nethttp.HandlerFunc(s.grievanceResolutionReview)))
	mux.Handle("/api/v1/grievances/complaints/communications", s.withTenant(nethttp.HandlerFunc(s.grievanceCommunications)))
	mux.Handle("/api/v1/grievances/complaints/documents", s.withTenant(nethttp.HandlerFunc(s.grievanceDocuments)))
	mux.Handle("/api/v1/grievances/complaints/escalations", s.withTenant(nethttp.HandlerFunc(s.grievanceEscalations)))
	mux.Handle("/api/v1/grievances/escalations/review", s.withTenant(nethttp.HandlerFunc(s.grievanceEscalationReview)))
	mux.Handle("/api/v1/grievances/escalations/action", s.withTenant(nethttp.HandlerFunc(s.grievanceEscalationAction)))
	mux.Handle("/api/v1/grievances/complaints/history", s.withTenant(nethttp.HandlerFunc(s.grievanceHistory)))
	mux.Handle("/api/v1/grievances/documents", s.withTenant(nethttp.HandlerFunc(s.grievanceDocuments)))
	mux.Handle("/api/v1/grievances/documents/", s.withTenant(nethttp.HandlerFunc(s.grievanceDocument)))
	mux.Handle("/api/v1/grievances/report", s.withTenant(nethttp.HandlerFunc(s.grievanceReport)))
	mux.Handle("/api/v1/public/grievances/", nethttp.HandlerFunc(s.publicGrievances))
	mux.Handle("/api/v1/retention/policies", s.withTenant(nethttp.HandlerFunc(s.retentionPolicies)))
	mux.Handle("/api/v1/retention/policies/review", s.withTenant(nethttp.HandlerFunc(s.retentionPolicyReview)))
	mux.Handle("/api/v1/retention/policies/activate", s.withTenant(nethttp.HandlerFunc(s.retentionPolicyActivate)))
	mux.Handle("/api/v1/retention/holds", s.withTenant(nethttp.HandlerFunc(s.retentionHolds)))
	mux.Handle("/api/v1/retention/holds/review", s.withTenant(nethttp.HandlerFunc(s.retentionHoldReview)))
	mux.Handle("/api/v1/retention/holds/release", s.withTenant(nethttp.HandlerFunc(s.retentionHoldRelease)))
	mux.Handle("/api/v1/retention/schedules", s.withTenant(nethttp.HandlerFunc(s.retentionSchedules)))
	mux.Handle("/api/v1/retention/lifecycle/events", s.withTenant(nethttp.HandlerFunc(s.retentionLifecycleEvent)))
	mux.Handle("/api/v1/retention/exceptions", s.withTenant(nethttp.HandlerFunc(s.retentionExceptions)))
	mux.Handle("/api/v1/retention/exceptions/review", s.withTenant(nethttp.HandlerFunc(s.retentionExceptionReview)))
	mux.Handle("/api/v1/retention/evaluate", s.withTenant(nethttp.HandlerFunc(s.retentionEvaluate)))
	mux.Handle("/api/v1/retention/notifications", s.withTenant(nethttp.HandlerFunc(s.retentionNotifications)))
	mux.Handle("/api/v1/retention/notifications/process", s.withTenant(nethttp.HandlerFunc(s.retentionNotificationProcess)))
	mux.Handle("/api/v1/retention/history", s.withTenant(nethttp.HandlerFunc(s.retentionHistory)))
	mux.Handle("/api/v1/retention/report", s.withTenant(nethttp.HandlerFunc(s.retentionReport)))
	mux.Handle("/api/v1/deletion/connectors", s.withTenant(nethttp.HandlerFunc(s.deletionConnectors)))
	mux.Handle("/api/v1/deletion/connectors/active", s.withTenant(nethttp.HandlerFunc(s.deletionConnectorActive)))
	mux.Handle("/api/v1/deletion/requests", s.withTenant(nethttp.HandlerFunc(s.deletionRequests)))
	mux.Handle("/api/v1/deletion/requests/review", s.withTenant(nethttp.HandlerFunc(s.deletionRequestReview)))
	mux.Handle("/api/v1/deletion/jobs", s.withTenant(nethttp.HandlerFunc(s.deletionJobs)))
	mux.Handle("/api/v1/deletion/jobs/process", s.withTenant(nethttp.HandlerFunc(s.deletionProcess)))
	mux.Handle("/api/v1/deletion/attempts", s.withTenant(nethttp.HandlerFunc(s.deletionAttempts)))
	mux.Handle("/api/v1/deletion/backups", s.withTenant(nethttp.HandlerFunc(s.deletionBackups)))
	mux.Handle("/api/v1/deletion/backups/check", s.withTenant(nethttp.HandlerFunc(s.deletionBackupCheck)))
	mux.Handle("/api/v1/deletion/certificates", s.withTenant(nethttp.HandlerFunc(s.deletionCertificates)))
	mux.Handle("/api/v1/deletion/history", s.withTenant(nethttp.HandlerFunc(s.deletionHistory)))
	mux.Handle("/api/v1/incidents", s.withTenant(nethttp.HandlerFunc(s.incidents)))
	mux.Handle("/api/v1/incidents/actions", s.withTenant(nethttp.HandlerFunc(s.incidentActions)))
	mux.Handle("/api/v1/incidents/alerts", s.withTenant(nethttp.HandlerFunc(s.incidentAlerts)))
	mux.Handle("/api/v1/incidents/targets", s.withTenant(nethttp.HandlerFunc(s.incidentTargets)))
	mux.Handle("/api/v1/incidents/events", s.withTenant(nethttp.HandlerFunc(s.incidentEvents)))
	mux.Handle("/api/v1/incidents/evidence", s.withTenant(nethttp.HandlerFunc(s.incidentEvidence)))
	mux.Handle("/api/v1/incidents/rules/templates", s.withTenant(nethttp.HandlerFunc(s.incidentRuleTemplates)))
	mux.Handle("/api/v1/incidents/rules", s.withTenant(nethttp.HandlerFunc(s.incidentRules)))
	mux.Handle("/api/v1/incidents/rules/review", s.withTenant(nethttp.HandlerFunc(s.incidentRuleReview)))
	mux.Handle("/api/v1/incidents/rules/activate", s.withTenant(nethttp.HandlerFunc(s.incidentRuleActivate)))
	mux.Handle("/api/v1/incidents/obligations", s.withTenant(nethttp.HandlerFunc(s.incidentObligations)))
	mux.Handle("/api/v1/incidents/obligations/action", s.withTenant(nethttp.HandlerFunc(s.incidentObligationAction)))
	mux.Handle("/api/v1/transfers", s.withTenant(nethttp.HandlerFunc(s.transfers)))
	mux.Handle("/api/v1/transfers/", s.withTenant(nethttp.HandlerFunc(s.transferItem)))
	mux.Handle("/api/v1/transfers/evidence", s.withTenant(nethttp.HandlerFunc(s.transferEvidence)))
	mux.Handle("/api/v1/transfers/rules/templates", s.withTenant(nethttp.HandlerFunc(s.transferRuleTemplates)))
	mux.Handle("/api/v1/transfers/rules", s.withTenant(nethttp.HandlerFunc(s.transferRules)))
	mux.Handle("/api/v1/transfers/rules/review", s.withTenant(nethttp.HandlerFunc(s.transferRuleReview)))
	mux.Handle("/api/v1/transfers/rules/activate", s.withTenant(nethttp.HandlerFunc(s.transferRuleActivate)))
	mux.Handle("/api/v1/transfers/evaluate", s.withTenant(nethttp.HandlerFunc(s.transferEvaluate)))
	mux.Handle("/api/v1/transfers/review", s.withTenant(nethttp.HandlerFunc(s.transferReview)))
	mux.Handle("/api/v1/transfers/assessments", s.withTenant(nethttp.HandlerFunc(s.transferAssessments)))
	mux.Handle("/api/v1/transfers/history", s.withTenant(nethttp.HandlerFunc(s.transferHistory)))
	mux.Handle("/api/v1/transfers/rule-history", s.withTenant(nethttp.HandlerFunc(s.transferRuleHistory)))
	mux.Handle("/api/v1/vendors", s.withTenant(nethttp.HandlerFunc(s.vendors)))
	mux.Handle("/api/v1/vendors/", s.withTenant(nethttp.HandlerFunc(s.vendorItem)))
	mux.Handle("/api/v1/vendors/review", s.withTenant(nethttp.HandlerFunc(s.vendorReview)))
	mux.Handle("/api/v1/vendors/relationships", s.withTenant(nethttp.HandlerFunc(s.vendorRelationships)))
	mux.Handle("/api/v1/vendors/relationships/review", s.withTenant(nethttp.HandlerFunc(s.vendorRelationshipReview)))
	mux.Handle("/api/v1/vendors/contracts", s.withTenant(nethttp.HandlerFunc(s.vendorContracts)))
	mux.Handle("/api/v1/vendors/contracts/submit", s.withTenant(nethttp.HandlerFunc(s.vendorContractSubmit)))
	mux.Handle("/api/v1/vendors/contracts/review", s.withTenant(nethttp.HandlerFunc(s.vendorContractReview)))
	mux.Handle("/api/v1/vendors/contracts/expiring", s.withTenant(nethttp.HandlerFunc(s.vendorContractExpiry)))
	mux.Handle("/api/v1/vendors/questionnaire", s.withTenant(nethttp.HandlerFunc(s.vendorQuestionnaire)))
	mux.Handle("/api/v1/vendors/assessments", s.withTenant(nethttp.HandlerFunc(s.vendorAssessments)))
	mux.Handle("/api/v1/vendors/assessments/review", s.withTenant(nethttp.HandlerFunc(s.vendorAssessmentReview)))
	mux.Handle("/api/v1/vendors/assessments/due", s.withTenant(nethttp.HandlerFunc(s.vendorAssessmentDue)))
	mux.Handle("/api/v1/vendors/evidence", s.withTenant(nethttp.HandlerFunc(s.vendorEvidence)))
	mux.Handle("/api/v1/vendors/access", s.withTenant(nethttp.HandlerFunc(s.vendorAccess)))
	mux.Handle("/api/v1/vendors/access/review", s.withTenant(nethttp.HandlerFunc(s.vendorAccessReview)))
	mux.Handle("/api/v1/vendors/access/use", s.withTenant(nethttp.HandlerFunc(s.vendorAccessUse)))
	mux.Handle("/api/v1/vendors/remediations", s.withTenant(nethttp.HandlerFunc(s.vendorRemediations)))
	mux.Handle("/api/v1/vendors/remediations/action", s.withTenant(nethttp.HandlerFunc(s.vendorRemediationAction)))
	mux.Handle("/api/v1/vendors/mappings", s.withTenant(nethttp.HandlerFunc(s.vendorMappings)))
	mux.Handle("/api/v1/vendors/history", s.withTenant(nethttp.HandlerFunc(s.vendorHistory)))
	mux.Handle("/api/v1/impact-assessments", s.withTenant(nethttp.HandlerFunc(s.impactAssessments)))
	mux.Handle("/api/v1/impact-assessments/cases", s.withTenant(nethttp.HandlerFunc(s.impactAssessments)))
	mux.Handle("/api/v1/impact-assessments/", s.withTenant(nethttp.HandlerFunc(s.impactResource)))
	mux.Handle("/api/v1/children/policies", s.withTenant(nethttp.HandlerFunc(s.childPolicies)))
	mux.Handle("/api/v1/children/policies/submit", s.withTenant(nethttp.HandlerFunc(s.childPolicySubmit)))
	mux.Handle("/api/v1/children/policies/review", s.withTenant(nethttp.HandlerFunc(s.childPolicyReview)))
	mux.Handle("/api/v1/children/policies/activate", s.withTenant(nethttp.HandlerFunc(s.childPolicyActivate)))
	mux.Handle("/api/v1/children/age-assurance", s.withTenant(nethttp.HandlerFunc(s.childAgeAssurance)))
	mux.Handle("/api/v1/children/guardians/relationships", s.withTenant(nethttp.HandlerFunc(s.childGuardianRelationships)))
	mux.Handle("/api/v1/children/guardians/relationships/review", s.withTenant(nethttp.HandlerFunc(s.childGuardianRelationshipReview)))
	mux.Handle("/api/v1/children/guardians/consents", s.withTenant(nethttp.HandlerFunc(s.childGuardianConsents)))
	mux.Handle("/api/v1/children/evaluate", s.withTenant(nethttp.HandlerFunc(s.childEvaluate)))
	mux.Handle("/api/v1/children/audit", s.withTenant(nethttp.HandlerFunc(s.childAudit)))
	mux.Handle("/api/v1/compliance/frameworks", s.withTenant(nethttp.HandlerFunc(s.complianceFrameworks)))
	mux.Handle("/api/v1/compliance/obligations", s.withTenant(nethttp.HandlerFunc(s.complianceObligations)))
	mux.Handle("/api/v1/compliance/obligations/review", s.withTenant(nethttp.HandlerFunc(s.complianceObligationReview)))
	mux.Handle("/api/v1/compliance/controls", s.withTenant(nethttp.HandlerFunc(s.complianceControls)))
	mux.Handle("/api/v1/compliance/controls/status", s.withTenant(nethttp.HandlerFunc(s.complianceControlStatus)))
	mux.Handle("/api/v1/compliance/controls/owner", s.withTenant(nethttp.HandlerFunc(s.complianceControlOwner)))
	mux.Handle("/api/v1/compliance/mappings", s.withTenant(nethttp.HandlerFunc(s.complianceMappings)))
	mux.Handle("/api/v1/compliance/mappings/review", s.withTenant(nethttp.HandlerFunc(s.complianceMappingReview)))
	mux.Handle("/api/v1/compliance/evidence", s.withTenant(nethttp.HandlerFunc(s.complianceEvidence)))
	mux.Handle("/api/v1/compliance/evidence/review", s.withTenant(nethttp.HandlerFunc(s.complianceEvidenceReview)))
	mux.Handle("/api/v1/compliance/assessments", s.withTenant(nethttp.HandlerFunc(s.complianceAssessments)))
	mux.Handle("/api/v1/compliance/remediations/plans", s.withTenant(nethttp.HandlerFunc(s.complianceRemediationPlans)))
	mux.Handle("/api/v1/compliance/remediations/tasks", s.withTenant(nethttp.HandlerFunc(s.complianceRemediationTasks)))
	mux.Handle("/api/v1/compliance/remediations/tasks/action", s.withTenant(nethttp.HandlerFunc(s.complianceRemediationTasks)))
	mux.Handle("/api/v1/compliance/report", s.withTenant(nethttp.HandlerFunc(s.complianceReport)))
	mux.Handle("/api/v1/compliance/audit", s.withTenant(nethttp.HandlerFunc(s.complianceAudit)))
	mux.Handle("/api/v1/audits/projects", s.withTenant(nethttp.HandlerFunc(s.auditProjects)))
	mux.Handle("/api/v1/audits/projects/review", s.withTenant(nethttp.HandlerFunc(s.auditProjectReview)))
	mux.Handle("/api/v1/audits/project-closures", s.withTenant(nethttp.HandlerFunc(s.auditProjectClosures)))
	mux.Handle("/api/v1/audits/project-closures/review", s.withTenant(nethttp.HandlerFunc(s.auditProjectClosureReview)))
	mux.Handle("/api/v1/audits/scopes", s.withTenant(nethttp.HandlerFunc(s.auditScopes)))
	mux.Handle("/api/v1/audits/assignments", s.withTenant(nethttp.HandlerFunc(s.auditAssignments)))
	mux.Handle("/api/v1/audits/assignments/revoke", s.withTenant(nethttp.HandlerFunc(s.auditAssignmentRevoke)))
	mux.Handle("/api/v1/audits/control-tests", s.withTenant(nethttp.HandlerFunc(s.auditControlTests)))
	mux.Handle("/api/v1/audits/evidence", s.withTenant(nethttp.HandlerFunc(s.auditEvidence)))
	mux.Handle("/api/v1/audits/evidence/versions", s.withTenant(nethttp.HandlerFunc(s.auditEvidenceVersion)))
	mux.Handle("/api/v1/audits/evidence/review", s.withTenant(nethttp.HandlerFunc(s.auditEvidenceReview)))
	mux.Handle("/api/v1/audits/evidence/download", s.withTenant(nethttp.HandlerFunc(s.auditEvidenceDownload)))
	mux.Handle("/api/v1/audits/findings", s.withTenant(nethttp.HandlerFunc(s.auditFindings)))
	mux.Handle("/api/v1/audits/findings/review", s.withTenant(nethttp.HandlerFunc(s.auditFindingReview)))
	mux.Handle("/api/v1/audits/corrective-actions", s.withTenant(nethttp.HandlerFunc(s.auditCorrectiveActions)))
	mux.Handle("/api/v1/audits/corrective-actions/action", s.withTenant(nethttp.HandlerFunc(s.auditCorrectiveActionUpdate)))
	mux.Handle("/api/v1/audits/reports", s.withTenant(nethttp.HandlerFunc(s.auditReports)))
	mux.Handle("/api/v1/audits/reports/review", s.withTenant(nethttp.HandlerFunc(s.auditReportReview)))
	mux.Handle("/api/v1/audits/history", s.withTenant(nethttp.HandlerFunc(s.auditHistory)))
	mux.Handle("/api/v1/audits/integrity", s.withTenant(nethttp.HandlerFunc(s.auditIntegrity)))
	mux.Handle("/api/v1/security/resources", s.withTenant(nethttp.HandlerFunc(s.securityResources)))
	mux.Handle("/api/v1/security/resources/action", s.withTenant(nethttp.HandlerFunc(s.securityResourceAction)))
	mux.Handle("/api/v1/security/roles", s.withTenant(nethttp.HandlerFunc(s.securityRoles)))
	mux.Handle("/api/v1/security/access", s.withTenant(nethttp.HandlerFunc(s.securityAccess)))
	mux.Handle("/api/v1/security/access/review", s.withTenant(nethttp.HandlerFunc(s.securityAccessReview)))
	mux.Handle("/api/v1/security/access/revoke", s.withTenant(nethttp.HandlerFunc(s.securityAccessRevoke)))
	mux.Handle("/api/v1/security/events", s.withTenant(nethttp.HandlerFunc(s.securityEvents)))
	mux.Handle("/api/v1/security/events/ack", s.withTenant(nethttp.HandlerFunc(s.securityEventAck)))
	mux.Handle("/api/v1/security/audit", s.withTenant(nethttp.HandlerFunc(s.securityAudit)))
	mux.Handle("/api/v1/security/mask", s.withTenant(nethttp.HandlerFunc(s.securityMask)))
	mux.Handle("/api/v1/security/tokenize", s.withTenant(nethttp.HandlerFunc(s.securityTokenize)))
	mux.Handle("/api/v1/security/keys/status", s.withTenant(nethttp.HandlerFunc(s.securityKeyStatus)))
	return metrics.Wrap(mux)
}

func (s Server) authenticate(next nethttp.Handler) nethttp.Handler {
	if s.Auth == nil {
		return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
			writeProblem(w, nethttp.StatusUnauthorized, "authentication_not_configured")
		})
	}
	return s.Auth.Authenticate(next)
}

func (s Server) requireAdmin(next nethttp.Handler) nethttp.Handler {
	if s.Auth == nil {
		return nethttp.HandlerFunc(func(w nethttp.ResponseWriter, _ *nethttp.Request) {
			writeProblem(w, nethttp.StatusUnauthorized, "authentication_not_configured")
		})
	}
	return s.Auth.RequireRealmRole("privacy-admin", next)
}

func (s Server) withTenant(next nethttp.Handler) nethttp.Handler {
	authenticated := s.authenticate(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if s.Tenancy == nil {
			writeProblem(w, nethttp.StatusServiceUnavailable, "tenant_store_not_configured")
			return
		}
		claims, ok := auth.Principal(r.Context())
		if !ok {
			writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
			return
		}
		tenantID := strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
		if tenantID == "" {
			tenantID = claims.TenantID
		}
		if tenantID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "tenant_context_required")
			return
		}
		if _, err := s.Tenancy.SwitchTenant(r.Context(), claims.Subject, tenantID); err != nil {
			if errors.Is(err, tenancy.ErrTenantNotMember) {
				writeProblem(w, nethttp.StatusForbidden, "tenant_membership_required")
				return
			}
			writeProblem(w, nethttp.StatusForbidden, "tenant_access_denied")
			return
		}
		ctx := context.WithValue(r.Context(), tenantContextKey, tenantID)
		next.ServeHTTP(w, r.WithContext(ctx))
	}))
	return authenticated
}

func (s Server) withTenantFeatures(required []string, next nethttp.Handler) nethttp.Handler {
	return s.withTenant(nethttp.HandlerFunc(func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if !s.requireTenantFeatures(w, r, tenantIDFromContext(r.Context()), required) {
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (s Server) requireTenantFeatures(
	w nethttp.ResponseWriter,
	r *nethttp.Request,
	tenantID string,
	required []string,
) bool {
	if s.Tenancy == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "tenant_store_not_configured")
		return false
	}
	entitlements, err := s.Tenancy.ListEntitlements(r.Context(), tenantID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "entitlement_check_failed")
		return false
	}
	enabled := make(map[string]bool, len(entitlements))
	for _, entitlement := range entitlements {
		enabled[entitlement.FeatureCode] = entitlement.Enabled
	}
	for _, feature := range required {
		if !enabled[feature] {
			writeProblem(w, nethttp.StatusForbidden, "subscription_feature_not_entitled")
			return false
		}
	}
	return true
}

func (s Server) me(w nethttp.ResponseWriter, r *nethttp.Request) {
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"subject":         claims.Subject,
		"username":        claims.Username,
		"email":           claims.Email,
		"tenant_id":       claims.TenantID,
		"organisation_id": claims.OrganisationID,
		"roles":           claims.Roles,
	})
}

func (s Server) sessions(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Admin == nil || !s.Admin.Enabled() {
		writeProblem(w, nethttp.StatusServiceUnavailable, "keycloak_admin_not_configured")
		return
	}
	claims, _ := auth.Principal(r.Context())
	if r.Method == nethttp.MethodDelete {
		sessionID := strings.TrimPrefix(r.URL.Path, "/api/v1/auth/sessions/")
		if sessionID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_session_id")
			return
		}
		sessions, err := s.Admin.ListUserSessions(r.Context(), claims.Subject)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "session_lookup_failed")
			return
		}
		owned := false
		for _, session := range sessions {
			if id, ok := session["id"].(string); ok && id == sessionID {
				owned = true
				break
			}
		}
		if !owned {
			writeProblem(w, nethttp.StatusNotFound, "session_not_found")
			return
		}
		if err := s.Admin.LogoutSession(r.Context(), sessionID); err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "session_logout_failed")
			return
		}
		w.WriteHeader(nethttp.StatusNoContent)
		return
	}
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	sessions, err := s.Admin.ListUserSessions(r.Context(), claims.Subject)
	if err != nil {
		slog.Error("failed to list Keycloak sessions", "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "session_lookup_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"sessions": sessions})
}

func (s Server) history(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Admin == nil || !s.Admin.Enabled() {
		writeProblem(w, nethttp.StatusServiceUnavailable, "keycloak_admin_not_configured")
		return
	}
	claims, _ := auth.Principal(r.Context())
	events, err := s.Admin.ListUserEvents(r.Context(), claims.Subject)
	if err != nil {
		slog.Error("failed to list Keycloak login history", "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "login_history_lookup_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"events": events})
}

func (s Server) logout(w nethttp.ResponseWriter, _ *nethttp.Request) {
	w.WriteHeader(nethttp.StatusNoContent)
}

type invitationRequest struct {
	Email     string `json:"email"`
	Username  string `json:"username"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
}

func (s Server) invite(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Admin == nil || !s.Admin.Enabled() {
		writeProblem(w, nethttp.StatusServiceUnavailable, "keycloak_admin_not_configured")
		return
	}
	var request invitationRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || strings.TrimSpace(request.Email) == "" || strings.TrimSpace(request.Username) == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_invitation")
		return
	}
	userID, err := s.Admin.InviteUser(r.Context(), request.Email, request.Username, request.FirstName, request.LastName)
	if err != nil {
		slog.Error("failed to invite Keycloak user", "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "invitation_failed")
		return
	}
	if err := s.Admin.SendRequiredActions(r.Context(), userID, []string{
		"VERIFY_EMAIL", "UPDATE_PASSWORD", "CONFIGURE_TOTP",
	}); err != nil {
		slog.Error("failed to send Keycloak invitation actions", "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "invitation_delivery_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"user_id": userID, "status": "invited"})
}

func (s Server) userLifecycle(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Admin == nil || !s.Admin.Enabled() {
		writeProblem(w, nethttp.StatusServiceUnavailable, "keycloak_admin_not_configured")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin/users/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_user_id")
		return
	}
	userID := parts[0]

	if r.Method == nethttp.MethodPatch {
		var payload struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Enabled == nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_lifecycle_request")
			return
		}
		if err := s.Admin.SetUserEnabled(r.Context(), userID, *payload.Enabled); err != nil {
			slog.Error("failed to update Keycloak user lifecycle", "error", err)
			writeProblem(w, nethttp.StatusBadGateway, "lifecycle_update_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"user_id": userID, "enabled": *payload.Enabled})
		return
	}

	if r.Method == nethttp.MethodPost && len(parts) == 2 && parts[1] == "reset-password" {
		if err := s.Admin.SendRequiredActions(r.Context(), userID, []string{"UPDATE_PASSWORD"}); err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "password_reset_failed")
			return
		}
		writeJSON(w, nethttp.StatusAccepted, map[string]any{"status": "password_reset_sent"})
		return
	}

	if r.Method == nethttp.MethodPost && len(parts) == 2 && parts[1] == "verify-email" {
		if err := s.Admin.SendRequiredActions(r.Context(), userID, []string{"VERIFY_EMAIL"}); err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "email_verification_failed")
			return
		}
		writeJSON(w, nethttp.StatusAccepted, map[string]any{"status": "email_verification_sent"})
		return
	}
	writeProblem(w, nethttp.StatusNotFound, "unsupported_user_operation")
}

func (s Server) live(w nethttp.ResponseWriter, _ *nethttp.Request) {
	writeJSON(w, nethttp.StatusOK, response{Status: "ok", Timestamp: time.Now().UTC().Format(time.RFC3339)})
}

func (s Server) ready(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Pool == nil {
		writeJSON(w, nethttp.StatusServiceUnavailable, response{Status: "not_ready", Timestamp: time.Now().UTC().Format(time.RFC3339)})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.Pool.Ping(ctx); err != nil {
		slog.Error("readiness check failed", "error", err)
		writeJSON(w, nethttp.StatusServiceUnavailable, response{Status: "not_ready", Timestamp: time.Now().UTC().Format(time.RFC3339)})
		return
	}
	writeJSON(w, nethttp.StatusOK, response{Status: "ready", Timestamp: time.Now().UTC().Format(time.RFC3339)})
}

func (s Server) status(w nethttp.ResponseWriter, _ *nethttp.Request) {
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"name":    "Global Privacy OS",
		"status":  "operational",
		"version": "0.1.0",
	})
}

func (s Server) openAPI(w nethttp.ResponseWriter, _ *nethttp.Request) {
	writeJSON(w, nethttp.StatusOK, map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "GLOBAL PRIVACY OS API",
			"version": "0.1.0",
		},
		"paths": map[string]any{
			"/health/live": map[string]any{
				"get": map[string]any{"operationId": "getLiveness", "responses": map[string]any{"200": map[string]any{"description": "Service is alive"}}},
			},
			"/health/ready": map[string]any{
				"get": map[string]any{"operationId": "getReadiness", "responses": map[string]any{"200": map[string]any{"description": "Service is ready"}}},
			},
			"/metrics": map[string]any{
				"get": map[string]any{"operationId": "scrapePrometheusMetrics", "description": "Prometheus metrics; requires the configured scrape bearer token and emits no tenant labels.", "responses": map[string]any{"200": map[string]any{"description": "Prometheus text exposition"}}},
			},
			"/api/v1/status": map[string]any{
				"get": map[string]any{"operationId": "getStatus", "responses": map[string]any{"200": map[string]any{"description": "Service status"}}},
			},
			"/api/v1/dashboard/executive": map[string]any{
				"get": map[string]any{
					"operationId": "getExecutiveDashboard",
					"description": "Tenant- and organisation-scoped aggregate metrics with methodology, comparisons, and trends. Requires executive-reader or privacy-admin.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Evidence-backed dashboard snapshot"}},
				},
			},
			"/api/v1/dashboard/executive/export.csv": map[string]any{
				"get": map[string]any{
					"operationId": "exportExecutiveDashboard",
					"description": "Aggregate CSV report; excludes case, evidence, and personal data.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Aggregate dashboard report"}},
				},
			},
			"/api/v1/assistant/ask": map[string]any{
				"post": map[string]any{
					"operationId": "askPrivacyIntelligenceAssistant",
					"description": "Permission-aware RAG analysis. Requires MFA, explicit provider-processing confirmation, and human review; no actions are executed.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Advisory answer with verified retrieval citations"}},
				},
			},
			"/api/v1/assistant/documents": map[string]any{
				"get": map[string]any{
					"operationId": "listAssistantDocuments",
					"description": "Lists organisation-scoped document metadata for assistant curators and reviewers.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Document metadata and review status"}},
				},
				"post": map[string]any{
					"operationId": "ingestAssistantDocument",
					"description": "Ingests and encrypts document chunks; sources remain unavailable to RAG until a separate human reviewer approves them.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"201": map[string]any{"description": "Pending-review document"}},
				},
			},
			"/api/v1/assistant/documents/review": map[string]any{
				"post": map[string]any{
					"operationId": "reviewAssistantDocument",
					"description": "Independently approves or rejects a pending source; approval requires MFA and an audit rationale.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Reviewed source"}},
				},
			},
			"/api/v1/assistant/answers": map[string]any{
				"get": map[string]any{
					"operationId": "listAssistantDrafts",
					"description": "Lists encrypted assistant drafts for independent human review. Review decisions accept only advisory use; they do not approve legal decisions or execute operations.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Pending and previously reviewed assistant drafts"}},
				},
			},
			"/api/v1/assistant/answers/review": map[string]any{
				"post": map[string]any{
					"operationId": "reviewAssistantDraft",
					"description": "Independently accepts an answer as advisory or rejects it. Requires MFA and a rationale; no operational action is triggered.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Draft review recorded"}},
				},
			},
			"/api/v1/integrations/connector-types": map[string]any{
				"get": map[string]any{
					"operationId": "listIntegrationConnectorTypes",
					"description": "Lists built-in provider types and metadata-only permissions.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Connector catalogue"}},
				},
			},
			"/api/v1/integrations/connectors": map[string]any{
				"get": map[string]any{
					"operationId": "listIntegrationConnectors",
					"description": "Lists tenant-scoped connectors without disclosing credential values or secret references.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Connector configurations and health"}},
				},
				"post": map[string]any{
					"operationId": "registerIntegrationConnector",
					"description": "Registers a connector with a secret-manager reference, explicit permissions, agent subjects, and a schedule. Raw credentials are rejected.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"201": map[string]any{"description": "Registered connector"}},
				},
			},
			"/api/v1/integrations/connectors/{connectorId}": map[string]any{
				"patch": map[string]any{
					"operationId": "updateIntegrationConnector",
					"description": "Changes connector enablement or sync interval; records an audit event.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Updated connector"}},
				},
			},
			"/api/v1/integrations/discovery/runs": map[string]any{
				"get": map[string]any{
					"operationId": "listIntegrationDiscoveryRuns",
					"description": "Lists scheduled runs, retry state, metadata counts, and health summaries.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Discovery runs"}},
				},
			},
			"/api/v1/integrations/audit": map[string]any{
				"get": map[string]any{
					"operationId": "listIntegrationAuditEvents",
					"description": "Lists append-only, tenant-scoped connector and discovery audit events.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Connector audit history"}},
				},
			},
			"/api/v1/integrations/agent/runs/claim": map[string]any{
				"post": map[string]any{
					"operationId": "claimDueDiscoveryRuns",
					"description": "Customer-side agent claims due runs only for explicitly assigned agent subjects; returns secret references but never secret material.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Claimed discovery jobs"}},
				},
			},
			"/api/v1/integrations/agent/runs/{runId}/report": map[string]any{
				"post": map[string]any{
					"operationId": "submitSanitisedDiscoveryReport",
					"description": "Accepts schema and classification metadata only; unknown fields and raw sample values are rejected. Imports inventory assets and lineage transactionally.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Completed discovery run"}},
				},
			},
			"/api/v1/integrations/agent/runs/{runId}/fail": map[string]any{
				"post": map[string]any{
					"operationId": "reportDiscoveryFailure",
					"description": "Reports a bounded error code; applies exponential retry and connector health tracking without storing raw provider errors.",
					"security":    []map[string]any{{"bearerAuth": []any{}}},
					"responses":   map[string]any{"200": map[string]any{"description": "Retry or final failure state"}},
				},
			},
			"/api/v1/workflows/definitions": map[string]any{
				"get":  map[string]any{"operationId": "listWorkflowDefinitions", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant- and organisation-scoped workflow definitions"}}},
				"post": map[string]any{"operationId": "createWorkflowDefinition", "description": "Creates a versioned workflow definition with bounded events, conditions, stages, assignments, SLAs, and escalation rules.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Workflow definition created"}}},
			},
			"/api/v1/workflows/definitions/{workflowId}/enabled": map[string]any{
				"patch": map[string]any{"operationId": "setWorkflowEnabled", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow enabled or disabled"}}},
			},
			"/api/v1/workflows/notification-templates": map[string]any{
				"get":  map[string]any{"operationId": "listWorkflowNotificationTemplates", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Versioned, secret-reference-only notification templates"}}},
				"post": map[string]any{"operationId": "createWorkflowNotificationTemplate", "description": "Creates an in-app, email, SMS, or HTTPS webhook template. External delivery requires a registered sender.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Notification template created"}}},
			},
			"/api/v1/workflows/events": map[string]any{
				"post": map[string]any{"operationId": "enqueueCustomWorkflowEvent", "description": "Queues an idempotent custom event containing only allowlisted metadata; the worker evaluates definitions asynchronously.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Event queued"}}},
			},
			"/api/v1/workflows/runs": map[string]any{
				"get": map[string]any{"operationId": "listWorkflowRuns", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow runs and current status"}}},
			},
			"/api/v1/workflows/tasks": map[string]any{
				"get": map[string]any{"operationId": "listWorkflowTasks", "description": "Lists assigned tasks; managers may request all tasks in the organisation.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow task inbox"}}},
			},
			"/api/v1/workflows/tasks/{taskId}": map[string]any{
				"post": map[string]any{"operationId": "actOnWorkflowTask", "description": "Completes an assigned task or accepts/rejects an assigned approval. No domain operation is executed by task completion.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Recorded task action"}}},
			},
			"/api/v1/workflows/history": map[string]any{
				"get": map[string]any{"operationId": "listWorkflowHistory", "description": "Lists append-only task, approval, escalation, notification, and workflow audit events.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow history"}}},
			},
			"/api/v1/workflows/configuration-history": map[string]any{
				"get": map[string]any{"operationId": "listWorkflowConfigurationHistory", "description": "Lists append-only definition and notification-template creation and enablement audit events.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow configuration history"}}},
			},
			"/api/v1/workflows/notifications": map[string]any{
				"get": map[string]any{"operationId": "listWorkflowNotifications", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Authenticated user's in-app notification inbox"}}},
			},
			"/api/v1/workflows/notifications/{notificationId}/read": map[string]any{
				"post": map[string]any{"operationId": "markWorkflowNotificationRead", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Notification marked read"}}},
			},
			"/api/v1/workflows/worker/process": map[string]any{
				"post": map[string]any{"operationId": "processWorkflowTenantQueue", "description": "Runs schedule enqueueing, leased outbox processing, SLA escalation, and registered notification senders for one tenant and organisation.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Worker processing summary"}}},
			},
			"/api/v1/auth/me": map[string]any{
				"get": map[string]any{"operationId": "getAuthenticatedUser", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Authenticated principal"}}},
			},
			"/api/v1/auth/sessions": map[string]any{
				"get": map[string]any{"operationId": "listSessions", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Active sessions"}}},
			},
			"/api/v1/auth/history": map[string]any{
				"get": map[string]any{"operationId": "getLoginHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Login history"}}},
			},
			"/api/v1/deletion/connectors": map[string]any{
				"get":  map[string]any{"operationId": "listDeletionConnectors", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped deletion connectors"}}},
				"post": map[string]any{"operationId": "createDeletionConnector", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Connector created with a secret-manager reference"}}},
			},
			"/api/v1/deletion/connectors/active": map[string]any{
				"post": map[string]any{"operationId": "setDeletionConnectorActive", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Connector activated or deactivated"}}},
			},
			"/api/v1/deletion/requests": map[string]any{
				"get":  map[string]any{"operationId": "listDeletionRequests", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Deletion requests and exact targets"}}},
				"post": map[string]any{"operationId": "createDeletionRequest", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Request submitted for independent review"}}},
			},
			"/api/v1/deletion/requests/review": map[string]any{
				"post": map[string]any{"operationId": "reviewDeletionRequest", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Independently reviewed request; approval schedules jobs only"}}},
			},
			"/api/v1/deletion/jobs": map[string]any{
				"get": map[string]any{"operationId": "listDeletionJobs", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Deletion job statuses"}}},
			},
			"/api/v1/deletion/jobs/process": map[string]any{
				"post": map[string]any{"operationId": "processOneDeletionJob", "description": "Requires deletion-operator. Processes at most one due job after transactional retention and hold checks.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "One job processed or no due job found"}}},
			},
			"/api/v1/deletion/attempts": map[string]any{
				"get": map[string]any{"operationId": "listDeletionAttempts", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only attempt and verification records"}}},
			},
			"/api/v1/deletion/backups": map[string]any{
				"get": map[string]any{"operationId": "listDeletionBackupExpiry", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tracked backup expiry records"}}},
			},
			"/api/v1/deletion/backups/check": map[string]any{
				"post": map[string]any{"operationId": "updateElapsedBackupExpiryTracking", "description": "Requires deletion-operator; marks elapsed dates, not proof of backup deletion.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Elapsed backup expiry tracking updated"}}},
			},
			"/api/v1/deletion/certificates": map[string]any{
				"get": map[string]any{"operationId": "getDeletionCertificate", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Signed evidence certificate for a completed request"}}},
			},
			"/api/v1/deletion/history": map[string]any{
				"get": map[string]any{"operationId": "getDeletionHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only deletion workflow history"}}},
			},
			"/api/v1/incidents": map[string]any{
				"get":  map[string]any{"operationId": "listSecurityIncidents", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped security incidents"}}},
				"post": map[string]any{"operationId": "registerSecurityIncident", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Incident registered without assuming it is a reportable breach"}}},
			},
			"/api/v1/incidents/actions": map[string]any{
				"post": map[string]any{"operationId": "applyIncidentWorkflowAction", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Incident assessment or lifecycle action recorded in append-only history"}}},
			},
			"/api/v1/incidents/alerts": map[string]any{
				"get":  map[string]any{"operationId": "listIncidentAlerts", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Ingested monitoring alerts"}}},
				"post": map[string]any{"operationId": "ingestIncidentAlert", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Idempotent alert intake; alert does not itself assert a breach"}}},
			},
			"/api/v1/incidents/targets": map[string]any{
				"get":  map[string]any{"operationId": "listIncidentAffectedTargets", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Affected systems and personal-data categories"}}},
				"post": map[string]any{"operationId": "recordIncidentAffectedTarget", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Affected target recorded"}}},
			},
			"/api/v1/incidents/events": map[string]any{
				"get": map[string]any{"operationId": "getIncidentTimeline", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only incident timeline"}}},
			},
			"/api/v1/incidents/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listIncidentEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Evidence references and content hashes"}}},
				"post": map[string]any{"operationId": "addIncidentEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Append-only evidence reference added"}}},
			},
			"/api/v1/incidents/rules/templates": map[string]any{
				"get": map[string]any{"operationId": "listBreachNotificationRuleTemplates", "description": "Returns inactive legal-rule templates. Source hashes and independent legal review are required before activation.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "GDPR and India DPDP Rule 7 notification templates"}}},
			},
			"/api/v1/incidents/rules": map[string]any{
				"get":  map[string]any{"operationId": "listBreachNotificationRules", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Versioned rules with legal sources and approval state"}}},
				"post": map[string]any{"operationId": "createBreachNotificationRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Inactive legal-review-pending notification rule created"}}},
			},
			"/api/v1/incidents/rules/review": map[string]any{
				"post": map[string]any{"operationId": "reviewBreachNotificationRule", "description": "Requires legal-reviewer; creator cannot approve. Source verification and effective date are required.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Rule approved or rejected with immutable reviewer history"}}},
			},
			"/api/v1/incidents/rules/activate": map[string]any{
				"post": map[string]any{"operationId": "activateBreachNotificationRule", "description": "Requires legal-reviewer; only approved, source-verified rules within their effective dates can activate.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Rule activation updated"}}},
			},
			"/api/v1/incidents/obligations": map[string]any{
				"get":  map[string]any{"operationId": "listBreachNotificationObligations", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Distinct recipient obligations and due times"}}},
				"post": map[string]any{"operationId": "createBreachNotificationObligation", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Obligation uses an approved effective rule and recorded trigger event"}}},
			},
			"/api/v1/incidents/obligations/action": map[string]any{
				"post": map[string]any{"operationId": "reviewOrRecordBreachNotification", "description": "Legal reviewer approves, records not-required, or records a regulator-granted extension after a documented request; responders can request permitted extensions; notifier records external dispatch evidence. No message is sent by this API.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Notification workflow action recorded"}}},
			},
			"/api/v1/transfers": map[string]any{
				"get":  map[string]any{"operationId": "listInternationalTransfers", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped international transfer cases"}}},
				"post": map[string]any{"operationId": "registerInternationalTransfer", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Transfer registered as pending legal assessment; no approval inferred"}}},
			},
			"/api/v1/transfers/{transferId}": map[string]any{
				"get": map[string]any{"operationId": "getInternationalTransfer", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Transfer record and onward-transfer relationship"}}},
			},
			"/api/v1/transfers/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listTransferEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Traceable transfer evidence references and content hashes"}}},
				"post": map[string]any{"operationId": "addTransferEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Append-only evidence reference added"}}},
			},
			"/api/v1/transfers/rules/templates": map[string]any{
				"get": map[string]any{"operationId": "listInternationalTransferRuleTemplates", "description": "Inactive jurisdiction-specific templates; source verification and independent legal review are required before activation.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Legal-source-backed templates for supported jurisdictions"}}},
			},
			"/api/v1/transfers/rules": map[string]any{
				"get":  map[string]any{"operationId": "listInternationalTransferRules", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Versioned jurisdiction rules with source trace and review state"}}},
				"post": map[string]any{"operationId": "createInternationalTransferRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Inactive rule created for legal review"}}},
			},
			"/api/v1/transfers/rules/review": map[string]any{
				"post": map[string]any{"operationId": "reviewInternationalTransferRule", "description": "Independent legal review and source verification required.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Rule approved or rejected with immutable review record"}}},
			},
			"/api/v1/transfers/rules/activate": map[string]any{
				"post": map[string]any{"operationId": "activateInternationalTransferRule", "description": "Only independently approved, source-verified rules can be activated.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Rule activation updated"}}},
			},
			"/api/v1/transfers/evaluate": map[string]any{
				"post": map[string]any{"operationId": "evaluateInternationalTransfer", "description": "Evaluates the active source-verified jurisdiction rules and evidence; result can never approve a transfer.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Versioned assessment with applied rules, missing evidence, and review readiness"}}},
			},
			"/api/v1/transfers/review": map[string]any{
				"post": map[string]any{"operationId": "reviewInternationalTransfer", "description": "Only an independent legal reviewer can explicitly approve or reject a transfer.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Explicit legal decision recorded with rationale"}}},
			},
			"/api/v1/transfers/assessments": map[string]any{
				"get": map[string]any{"operationId": "listInternationalTransferAssessments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Immutable assessment history with rule and evidence trace"}}},
			},
			"/api/v1/transfers/history": map[string]any{
				"get": map[string]any{"operationId": "getInternationalTransferHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only transfer workflow audit history"}}},
			},
			"/api/v1/transfers/rule-history": map[string]any{
				"get": map[string]any{"operationId": "getInternationalTransferRuleHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only legal rule creation, review, and activation history"}}},
			},
			"/api/v1/vendors": map[string]any{
				"get":  map[string]any{"operationId": "listThirdPartyVendors", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant- and organisation-scoped vendor inventory"}}},
				"post": map[string]any{"operationId": "registerThirdPartyVendor", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Vendor registered pending independent approval"}}},
			},
			"/api/v1/vendors/{vendorId}": map[string]any{
				"get": map[string]any{"operationId": "getThirdPartyVendor", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Vendor and processor inventory record"}}},
			},
			"/api/v1/vendors/review": map[string]any{
				"post": map[string]any{"operationId": "reviewThirdPartyVendor", "description": "Independent vendor-reviewer or privacy-admin decision.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Vendor approval decision recorded"}}},
			},
			"/api/v1/vendors/relationships": map[string]any{
				"get":  map[string]any{"operationId": "listVendorSubprocessors", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Subprocessor relationships and processing scope"}}},
				"post": map[string]any{"operationId": "registerVendorSubprocessor", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Subprocessor proposed for independent review"}}},
			},
			"/api/v1/vendors/relationships/review": map[string]any{
				"post": map[string]any{"operationId": "reviewVendorSubprocessor", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Subprocessor relationship approved or rejected"}}},
			},
			"/api/v1/vendors/contracts": map[string]any{
				"get":  map[string]any{"operationId": "listVendorContracts", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Vendor MSA, DPA, security and transfer agreements"}}},
				"post": map[string]any{"operationId": "createVendorContract", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Contract recorded as draft with document hash and dates"}}},
			},
			"/api/v1/vendors/contracts/submit": map[string]any{
				"post": map[string]any{"operationId": "submitVendorContract", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Contract submitted for independent review"}}},
			},
			"/api/v1/vendors/contracts/review": map[string]any{
				"post": map[string]any{"operationId": "reviewVendorContract", "description": "Independent legal-reviewer or privacy-admin approval.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Contract approval decision recorded"}}},
			},
			"/api/v1/vendors/contracts/expiring": map[string]any{
				"get": map[string]any{"operationId": "listExpiringVendorContracts", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Approved contracts expiring within the selected window, including overdue contracts"}}},
			},
			"/api/v1/vendors/questionnaire": map[string]any{
				"get": map[string]any{"operationId": "getVendorSecurityQuestionnaire", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Versioned fixed-weight due-diligence questionnaire"}}},
			},
			"/api/v1/vendors/assessments": map[string]any{
				"get":  map[string]any{"operationId": "listVendorRiskAssessments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Immutable vendor risk assessment history"}}},
				"post": map[string]any{"operationId": "assessVendorRisk", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Server-scored assessment pending independent review"}}},
			},
			"/api/v1/vendors/assessments/review": map[string]any{
				"post": map[string]any{"operationId": "reviewVendorRiskAssessment", "description": "Independent reviewer decision on the latest assessment.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assessment review recorded"}}},
			},
			"/api/v1/vendors/assessments/due": map[string]any{
				"get": map[string]any{"operationId": "listDueVendorReassessments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Latest approved assessments due for periodic reassessment"}}},
			},
			"/api/v1/vendors/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listVendorEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Certification, audit, questionnaire, and DPA evidence references"}}},
				"post": map[string]any{"operationId": "addVendorEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Evidence reference and content hash recorded append-only"}}},
			},
			"/api/v1/vendors/access": map[string]any{
				"get":  map[string]any{"operationId": "listVendorAccess", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Vendor system access grants and usage history"}}},
				"post": map[string]any{"operationId": "requestVendorAccess", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Time-bounded vendor access request pending approval"}}},
			},
			"/api/v1/vendors/access/review": map[string]any{
				"post": map[string]any{"operationId": "reviewVendorAccess", "description": "Approve, reject, or revoke vendor access; requester cannot review their own request.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Access decision recorded"}}},
			},
			"/api/v1/vendors/access/use": map[string]any{
				"post": map[string]any{"operationId": "recordVendorAccessUse", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Access use logged only while access is approved and unexpired"}}},
			},
			"/api/v1/vendors/remediations": map[string]any{
				"get":  map[string]any{"operationId": "listVendorRemediations", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Open and completed vendor remediation actions"}}},
				"post": map[string]any{"operationId": "createVendorRemediation", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Remediation created from an approved risk assessment"}}},
			},
			"/api/v1/vendors/remediations/action": map[string]any{
				"post": map[string]any{"operationId": "actOnVendorRemediation", "description": "Resolve with evidence and require independent verification before closure.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Remediation lifecycle action recorded"}}},
			},
			"/api/v1/vendors/mappings": map[string]any{
				"get":  map[string]any{"operationId": "listVendorDataMappings", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Vendor mappings to data assets, processing activities, and international transfers"}}},
				"post": map[string]any{"operationId": "mapVendorDataProcessing", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Vendor-to-data relationship recorded"}}},
			},
			"/api/v1/vendors/history": map[string]any{
				"get": map[string]any{"operationId": "getVendorGovernanceHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only vendor workflow audit timeline"}}},
			},
			"/api/v1/impact-assessments/templates": map[string]any{
				"get": map[string]any{"operationId": "getPrivacyImpactAssessmentTemplates", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Jurisdiction-specific, conditional applicability templates"}}},
			},
			"/api/v1/impact-assessments": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacyImpactAssessments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant- and organisation-scoped DPIA and PIA records"}}},
				"post": map[string]any{"operationId": "createPrivacyImpactAssessment", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft assessment with conditional legal-applicability screening"}}},
			},
			"/api/v1/impact-assessments/cases": map[string]any{
				"get":  map[string]any{"operationId": "listImpactAssessmentCases", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assessment case list"}}},
				"post": map[string]any{"operationId": "createImpactAssessmentCase", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft PIA or DPIA case created"}}},
			},
			"/api/v1/impact-assessments/cases/{assessmentId}": map[string]any{
				"get": map[string]any{"operationId": "getImpactAssessmentCase", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assessment details and applicability determinations"}}},
			},
			"/api/v1/impact-assessments/risks": map[string]any{
				"get":  map[string]any{"operationId": "listImpactAssessmentRisks", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Risk register entries for an assessment"}}},
				"post": map[string]any{"operationId": "createImpactAssessmentRisk", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Risk scored and linked to its mitigation plan"}}},
			},
			"/api/v1/impact-assessments/risks/action": map[string]any{
				"post": map[string]any{"operationId": "updateImpactRiskTreatment", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Residual risk and treatment updated with audit history"}}},
			},
			"/api/v1/impact-assessments/controls": map[string]any{
				"get":  map[string]any{"operationId": "listImpactAssessmentControls", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Controls mapped to risks and evidence"}}},
				"post": map[string]any{"operationId": "mapImpactAssessmentControl", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Control mapped to an assessment risk"}}},
			},
			"/api/v1/impact-assessments/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listImpactAssessmentEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assessment evidence references and hashes"}}},
				"post": map[string]any{"operationId": "addImpactAssessmentEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Append-only assessment evidence record"}}},
			},
			"/api/v1/impact-assessments/submit": map[string]any{
				"post": map[string]any{"operationId": "submitImpactAssessment", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assessment submitted for independent review"}}},
			},
			"/api/v1/impact-assessments/review": map[string]any{
				"post": map[string]any{"operationId": "reviewImpactAssessment", "description": "Independent reviewer records applicability determinations for every jurisdiction and approves or rejects the assessment.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assessment decision and rationale recorded"}}},
			},
			"/api/v1/impact-assessments/due": map[string]any{
				"get": map[string]any{"operationId": "listDueImpactReassessments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Latest approved assessments due for reassessment"}}},
			},
			"/api/v1/impact-assessments/risk-register": map[string]any{
				"get": map[string]any{"operationId": "listPrivacyRiskRegister", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "All non-closed privacy risks across assessments"}}},
			},
			"/api/v1/impact-assessments/transfer-link": map[string]any{
				"get": map[string]any{"operationId": "getLinkedTransferImpactAssessment", "description": "Returns the exact immutable assessment from the international transfer governance engine; does not create or approve a transfer.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Linked TIA outcome and review readiness"}}},
			},
			"/api/v1/impact-assessments/history": map[string]any{
				"get": map[string]any{"operationId": "getImpactAssessmentHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only assessment audit history"}}},
			},
			"/api/v1/compliance/frameworks": map[string]any{
				"get": map[string]any{"operationId": "listComplianceFrameworks", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "GDPR, DPDP, CCPA/CPRA, LGPD and extensible framework codes; not legal determinations"}}},
			},
			"/api/v1/compliance/obligations": map[string]any{
				"get":  map[string]any{"operationId": "listComplianceObligations", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant- and organisation-scoped legal obligations with source citations and review status"}}},
				"post": map[string]any{"operationId": "createComplianceObligation", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a source-cited obligation pending independent legal review"}}},
			},
			"/api/v1/compliance/obligations/review": map[string]any{
				"post": map[string]any{"operationId": "reviewComplianceObligation", "description": "Requires a different privacy administrator, trusted MFA, and review rationale.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Obligation approved or rejected with audit evidence"}}},
			},
			"/api/v1/compliance/controls": map[string]any{
				"get":  map[string]any{"operationId": "listComplianceControls", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Technical and organisational controls, owners, implementation state, and evidence requirements"}}},
				"post": map[string]any{"operationId": "createComplianceControl", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a control with an owner and required evidence types"}}},
			},
			"/api/v1/compliance/controls/status": map[string]any{
				"post": map[string]any{"operationId": "updateComplianceControlStatus", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Transition control implementation status with rationale and audit record"}}},
			},
			"/api/v1/compliance/controls/owner": map[string]any{
				"post": map[string]any{"operationId": "updateComplianceControlOwner", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Reassign control ownership with rationale and audit record"}}},
			},
			"/api/v1/compliance/mappings": map[string]any{
				"get":  map[string]any{"operationId": "listComplianceControlMappings", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Obligation-to-control mappings and independent review state"}}},
				"post": map[string]any{"operationId": "createComplianceControlMapping", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Submit a mapping of an approved obligation to a control for independent review"}}},
			},
			"/api/v1/compliance/mappings/review": map[string]any{
				"post": map[string]any{"operationId": "reviewComplianceControlMapping", "description": "Requires a different privacy administrator, trusted MFA, and rationale.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Control mapping approved or rejected"}}},
			},
			"/api/v1/compliance/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listComplianceEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Evidence references, hashes, validity, and verification state"}}},
				"post": map[string]any{"operationId": "submitComplianceEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Submit evidence reference and content hash for independent verification"}}},
			},
			"/api/v1/compliance/evidence/review": map[string]any{
				"post": map[string]any{"operationId": "reviewComplianceEvidence", "description": "Only independently verified, current evidence can support an obligation assessment.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Evidence verified or rejected with audit rationale"}}},
			},
			"/api/v1/compliance/assessments": map[string]any{
				"get":  map[string]any{"operationId": "listEvidenceBackedComplianceAssessments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Immutable assessment snapshots with evidence references; no percentage-based compliance score"}}},
				"post": map[string]any{"operationId": "assessComplianceFramework", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Assess approved obligations using reviewed mappings, implementation state, and verified current evidence"}}},
			},
			"/api/v1/compliance/remediations/plans": map[string]any{
				"get":  map[string]any{"operationId": "listComplianceRemediationPlans", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assigned remediation plans and deadlines"}}},
				"post": map[string]any{"operationId": "createComplianceRemediationPlan", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Assign a remediation owner and due date for an approved obligation"}}},
			},
			"/api/v1/compliance/remediations/tasks": map[string]any{
				"get":  map[string]any{"operationId": "listComplianceRemediationTasks", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assigned remediation tasks, statuses, and due dates"}}},
				"post": map[string]any{"operationId": "createComplianceRemediationTask", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Assign a deadline-bound remediation task"}}},
			},
			"/api/v1/compliance/remediations/tasks/action": map[string]any{
				"post": map[string]any{"operationId": "updateComplianceRemediationTask", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Advance a task through guarded states with rationale and audit record"}}},
			},
			"/api/v1/compliance/report": map[string]any{
				"get": map[string]any{"operationId": "getEvidenceBackedComplianceReport", "description": "Reports supported, gap, insufficient-evidence and not-assessed counts plus open and overdue remediation. Does not calculate legal compliance from self-reported percentages.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Framework report with latest evidence-backed assessment"}}},
			},
			"/api/v1/compliance/audit": map[string]any{
				"get": map[string]any{"operationId": "listComplianceAuditEvents", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only compliance workflow audit events"}}},
			},
			"/api/v1/audits/projects": map[string]any{
				"get":  map[string]any{"operationId": "listAuditProjects", "description": "Auditors see only projects containing scopes explicitly assigned to their authenticated subject.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped audit projects"}}},
				"post": map[string]any{"operationId": "createAuditProject", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a project pending independent approval"}}},
			},
			"/api/v1/audits/projects/review": map[string]any{
				"post": map[string]any{"operationId": "reviewAuditProject", "description": "Requires an independent reviewer, trusted MFA, and at least one scoped audit area.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Approve or reject an audit project"}}},
			},
			"/api/v1/audits/project-closures": map[string]any{
				"get":  map[string]any{"operationId": "listAuditProjectClosures", "description": "Managers and MFA-backed reviewers can inspect versioned closure requests and decisions.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Project closure request history"}}},
				"post": map[string]any{"operationId": "requestAuditProjectClosure", "description": "Managers can request closure only when the latest report is approved, review queues are empty, corrective actions are verified or cancelled, and the report has no subsequent substantive audit changes.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Closure request pending independent review; project writes are suspended"}}},
			},
			"/api/v1/audits/project-closures/review": map[string]any{
				"post": map[string]any{"operationId": "reviewAuditProjectClosure", "description": "Requires trusted MFA and a reviewer different from the requester; rejection reopens the project.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Approve closure or return the project to active status"}}},
			},
			"/api/v1/audits/scopes": map[string]any{
				"get":  map[string]any{"operationId": "listAuditScopes", "description": "Auditors receive only scopes assigned to their authenticated subject.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Audit project scope"}}},
				"post": map[string]any{"operationId": "addAuditScope", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Add a control, system, process, business unit, or vendor to a pending audit project"}}},
			},
			"/api/v1/audits/assignments": map[string]any{
				"get":  map[string]any{"operationId": "listAuditAssignments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Auditor assignments by project scope"}}},
				"post": map[string]any{"operationId": "assignAuditScope", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Assign an auditor read-only access to one project scope"}}},
			},
			"/api/v1/audits/assignments/revoke": map[string]any{
				"post": map[string]any{"operationId": "revokeAuditAssignment", "description": "Revoke a scope assignment immediately while retaining append-only history.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Assignment revoked with rationale and history event"}}},
			},
			"/api/v1/audits/control-tests": map[string]any{
				"get":  map[string]any{"operationId": "listAuditControlTests", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Control testing history, scoped for assigned auditors"}}},
				"post": map[string]any{"operationId": "recordAuditControlTest", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Append a control-test result; corrections require a superseding test"}}},
			},
			"/api/v1/audits/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listAuditEvidence", "description": "Assigned auditors see approved versions only.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Audit evidence metadata and immutable version history"}}},
				"post": map[string]any{"operationId": "createAuditEvidenceRecord", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a scoped evidence record"}}},
			},
			"/api/v1/audits/evidence/versions": map[string]any{
				"post": map[string]any{"operationId": "uploadAuditEvidenceVersion", "description": "Uploads a bounded raw document body; encrypted at rest with AES-256-GCM and pending independent review.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Encrypted attachment version and SHA-256 integrity metadata"}}},
			},
			"/api/v1/audits/evidence/review": map[string]any{
				"post": map[string]any{"operationId": "reviewAuditEvidenceVersion", "description": "Requires trusted MFA and a reviewer different from the uploader.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Approve or reject an immutable evidence version"}}},
			},
			"/api/v1/audits/evidence/download": map[string]any{
				"get": map[string]any{"operationId": "downloadAuditEvidence", "description": "Checks project-scope assignment on every request, logs access, verifies the plaintext SHA-256, and forces attachment download.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Authorized evidence attachment"}}},
			},
			"/api/v1/audits/findings": map[string]any{
				"get":  map[string]any{"operationId": "listAuditFindings", "description": "Findings are limited to assigned scopes for auditors.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Audit findings and approval states"}}},
				"post": map[string]any{"operationId": "createAuditFinding", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a finding pending independent review"}}},
			},
			"/api/v1/audits/findings/review": map[string]any{
				"post": map[string]any{"operationId": "reviewAuditFinding", "description": "Requires trusted MFA and an independent reviewer.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Accept or reject an audit finding"}}},
			},
			"/api/v1/audits/corrective-actions": map[string]any{
				"get":  map[string]any{"operationId": "listAuditCorrectiveActions", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Corrective actions, owners, deadlines, and verification state"}}},
				"post": map[string]any{"operationId": "createAuditCorrectiveAction", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Assign a due-dated action to an accepted finding"}}},
			},
			"/api/v1/audits/corrective-actions/action": map[string]any{
				"post": map[string]any{"operationId": "updateAuditCorrectiveAction", "description": "Guarded start, resolve, independent verify, reopen, or cancel transitions.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Corrective-action transition recorded in audit history"}}},
			},
			"/api/v1/audits/reports": map[string]any{
				"get":  map[string]any{"operationId": "listAuditReports", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Immutable versioned report snapshots with hashes and review status"}}},
				"post": map[string]any{"operationId": "generateAuditReport", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Generate an immutable report snapshot pending independent approval"}}},
			},
			"/api/v1/audits/reports/review": map[string]any{
				"post": map[string]any{"operationId": "reviewAuditReport", "description": "Requires trusted MFA and a reviewer different from the report author.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Approve or reject a versioned audit report"}}},
			},
			"/api/v1/audits/history": map[string]any{
				"get": map[string]any{"operationId": "listAuditHistory", "description": "Returns a paginated append-only event trail; auditor results are scoped to assigned areas. Supports before_sequence and limit (1-1000).", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tamper-evident audit history and next cursor"}}},
			},
			"/api/v1/audits/integrity": map[string]any{
				"get": map[string]any{"operationId": "verifyAuditIntegrity", "description": "Recomputes the per-project SHA-256 event chain.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Event count, head hash, and integrity result"}}},
			},
			"/api/v1/children/policies": map[string]any{
				"get":  map[string]any{"operationId": "listChildPrivacyPolicies", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Reviewed policy profiles, versioned separately by jurisdiction"}}},
				"post": map[string]any{"operationId": "createChildPrivacyPolicy", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a draft age and guardian-processing policy with legal source citations"}}},
			},
			"/api/v1/children/policies/submit": map[string]any{
				"post": map[string]any{"operationId": "submitChildPrivacyPolicy", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Submit a policy for independent legal review"}}},
			},
			"/api/v1/children/policies/review": map[string]any{
				"post": map[string]any{"operationId": "reviewChildPrivacyPolicy", "description": "Requires an independent reviewer and rationale.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Policy review recorded"}}},
			},
			"/api/v1/children/policies/activate": map[string]any{
				"post": map[string]any{"operationId": "activateChildPrivacyPolicy", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Activate a reviewed policy with a non-overlapping effective period"}}},
			},
			"/api/v1/children/age-assurance": map[string]any{
				"post": map[string]any{"operationId": "assessChildAge", "description": "Pass an opaque provider assertion to the configured HTTPS connector; only a threshold-relative age band and evidence hash are retained.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Age assurance recorded without retaining date of birth or identity documents"}}},
			},
			"/api/v1/children/guardians/relationships": map[string]any{
				"get":  map[string]any{"operationId": "listGuardianRelationships", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Guardian verification status and evidence hashes"}}},
				"post": map[string]any{"operationId": "requestGuardianVerification", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Submit a pseudonymous parent or guardian relationship for verification"}}},
			},
			"/api/v1/children/guardians/relationships/review": map[string]any{
				"post": map[string]any{"operationId": "reviewGuardianRelationship", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Independently verify, reject, or revoke a guardian relationship"}}},
			},
			"/api/v1/children/guardians/consents": map[string]any{
				"post": map[string]any{"operationId": "recordGuardianConsent", "description": "The authenticated verified guardian can grant or withdraw purpose-specific consent; only hashes and pseudonymous references are stored.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Append-only guardian consent evidence"}}},
			},
			"/api/v1/children/evaluate": map[string]any{
				"post": map[string]any{"operationId": "evaluateChildProcessing", "description": "Evaluate age-based policy, guardian consent, and configured tracking/advertising restrictions for one jurisdiction.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Audited allow/deny decision with reasons and policy version"}}},
			},
			"/api/v1/children/audit": map[string]any{
				"get": map[string]any{"operationId": "listChildPrivacyAuditEvents", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant- and organisation-scoped append-only audit history"}}},
			},
			"/api/v1/security/resources": map[string]any{
				"get":  map[string]any{"operationId": "listTenantSecurityResources", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped policies, control assessments, vulnerabilities, encryption/key posture and integrations"}}},
				"post": map[string]any{"operationId": "createTenantSecurityResource", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Create a validated security resource in its safe initial state"}}},
			},
			"/api/v1/security/resources/action": map[string]any{
				"post": map[string]any{"operationId": "transitionTenantSecurityResource", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Advance a policy, control, integration or finding through guarded states"}}},
			},
			"/api/v1/security/roles": map[string]any{
				"get": map[string]any{"operationId": "listTenantSecurityRoles", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Fixed least-privilege security role catalog"}}},
			},
			"/api/v1/security/access": map[string]any{
				"get":  map[string]any{"operationId": "listTenantSecurityAccess", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Access requests and privileged access expiry"}}},
				"post": map[string]any{"operationId": "requestTenantSecurityAccess", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Request least-privilege, time-bounded security access"}}},
			},
			"/api/v1/security/access/review": map[string]any{
				"post": map[string]any{"operationId": "reviewTenantSecurityAccess", "description": "Requires trusted MFA evidence; privileged approval first enforces Keycloak TOTP.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Independent access approval or rejection"}}},
			},
			"/api/v1/security/access/revoke": map[string]any{
				"post": map[string]any{"operationId": "revokeTenantSecurityAccess", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"204": map[string]any{"description": "Access assignment revoked with audit record"}}},
			},
			"/api/v1/security/events": map[string]any{
				"get":  map[string]any{"operationId": "listTenantSecurityEvents", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Security event feed for monitoring and SIEM collection"}}},
				"post": map[string]any{"operationId": "ingestTenantSecurityEvent", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Append-only, idempotent event ingestion"}}},
			},
			"/api/v1/security/events/ack": map[string]any{
				"post": map[string]any{"operationId": "acknowledgeTenantSecurityEvent", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Security event acknowledged once and audited"}}},
			},
			"/api/v1/security/audit": map[string]any{
				"get": map[string]any{"operationId": "listTenantSecurityAudit", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only security change history"}}},
			},
			"/api/v1/security/mask": map[string]any{
				"post": map[string]any{"operationId": "maskSecurityData", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Return masked data; no input is persisted or logged"}}},
			},
			"/api/v1/security/tokenize": map[string]any{
				"post": map[string]any{"operationId": "tokenizeSecurityData", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-domain-separated HMAC token from configured Vault Transit key"}}},
			},
			"/api/v1/security/keys/status": map[string]any{
				"get": map[string]any{"operationId": "getSecurityKeyStatus", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Key status metadata only; never returns key material"}}},
			},
			"/api/v1/admin/users/invitations": map[string]any{
				"post": map[string]any{"operationId": "inviteUser", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Invitation created"}}},
			},
			"/api/v1/inventory/assets": map[string]any{
				"get":  map[string]any{"operationId": "searchInventoryAssets", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped inventory search"}}},
				"post": map[string]any{"operationId": "registerInventoryAsset", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Asset registered"}}},
			},
			"/api/v1/inventory/assets/{assetId}/classification": map[string]any{
				"patch": map[string]any{"operationId": "updateAssetClassification", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Classification updated with history"}}},
			},
			"/api/v1/inventory/assets/{assetId}/history": map[string]any{
				"get": map[string]any{"operationId": "getAssetClassificationHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Classification history"}}},
			},
			"/api/v1/inventory/classification-schemes": map[string]any{
				"get":  map[string]any{"operationId": "listClassificationSchemes", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Organisation classification levels by jurisdiction"}}},
				"post": map[string]any{"operationId": "createClassificationScheme", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Organisation-defined scheme created"}}},
			},
			"/api/v1/inventory/lineage": map[string]any{
				"get":  map[string]any{"operationId": "listDataLineage", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Data flow and lineage relationships"}}},
				"post": map[string]any{"operationId": "createDataLineage", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Lineage relationship created"}}},
			},
			"/api/v1/inventory/summary": map[string]any{
				"get": map[string]any{"operationId": "getInventorySummary", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Inventory dashboard counts"}}},
			},
			"/api/v1/inventory/export.csv": map[string]any{
				"get": map[string]any{"operationId": "exportInventoryCSV", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Filtered inventory report in CSV format"}}},
			},
			"/api/v1/inventory/discovery/import": map[string]any{
				"post": map[string]any{"operationId": "importDiscoveredAssets", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Connector discovery records imported"}}},
			},
			"/api/v1/privacy/purposes": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacyPurposes", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant processing purposes and authorities"}}},
				"post": map[string]any{"operationId": "createPrivacyPurpose", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Purpose created"}}},
			},
			"/api/v1/privacy/jurisdiction-rules": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacyJurisdictionRules", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Configured jurisdiction rules"}}},
				"post": map[string]any{"operationId": "createPrivacyJurisdictionRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft jurisdiction rule created"}}},
			},
			"/api/v1/privacy/jurisdiction-rules/review": map[string]any{
				"post": map[string]any{"operationId": "reviewPrivacyJurisdictionRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Rule review recorded"}}},
			},
			"/api/v1/privacy/jurisdiction-rules/activate": map[string]any{
				"post": map[string]any{"operationId": "activatePrivacyJurisdictionRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Reviewed rule activation changed"}}},
			},
			"/api/v1/privacy/notices": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacyNotices", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Versioned notice records"}}},
				"post": map[string]any{"operationId": "createPrivacyNoticeVersion", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Immutable notice content snapshot"}}},
			},
			"/api/v1/rights/rules": map[string]any{
				"get":  map[string]any{"operationId": "listIndividualRightsRules", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Configured, jurisdiction-specific rights and deadlines"}}},
				"post": map[string]any{"operationId": "createIndividualRightsRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft legal rights rule created"}}},
			},
			"/api/v1/rights/rules/review": map[string]any{
				"post": map[string]any{"operationId": "reviewIndividualRightsRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Independent legal rule review recorded"}}},
			},
			"/api/v1/rights/rules/activate": map[string]any{
				"post": map[string]any{"operationId": "activateIndividualRightsRule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Effective approved rule activated"}}},
			},
			"/api/v1/rights/requests": map[string]any{
				"get": map[string]any{"operationId": "listIndividualRightsRequests", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant- and organisation-scoped request queue"}}},
			},
			"/api/v1/rights/requests/action": map[string]any{
				"post": map[string]any{"operationId": "applyIndividualRightsWorkflowAction", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow transition recorded with audit history"}}},
			},
			"/api/v1/rights/requests/history": map[string]any{
				"get": map[string]any{"operationId": "getIndividualRightsAuditHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only request audit history"}}},
			},
			"/api/v1/rights/requests/evidence": map[string]any{
				"get":  map[string]any{"operationId": "listIndividualRightsEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Evidence references and integrity hashes"}}},
				"post": map[string]any{"operationId": "addIndividualRightsEvidence", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Evidence metadata and audit event recorded"}}},
			},
			"/api/v1/public/individual-rights/{tenantId}/{organisationId}/rules": map[string]any{
				"get": map[string]any{"operationId": "listPublicApplicableIndividualRights", "responses": map[string]any{"200": map[string]any{"description": "Only currently active, legally reviewed rights for the selected jurisdiction"}}},
			},
			"/api/v1/public/individual-rights/{tenantId}/{organisationId}/requests": map[string]any{
				"post": map[string]any{"operationId": "submitPublicIndividualRightsRequest", "responses": map[string]any{"202": map[string]any{"description": "Request accepted; one-time access token returned"}}},
			},
			"/api/v1/public/individual-rights/{tenantId}/{organisationId}/requests/{reference}/status": map[string]any{
				"post": map[string]any{"operationId": "getPublicIndividualRightsRequestStatus", "responses": map[string]any{"200": map[string]any{"description": "Status and portal notifications authenticated by one-time access token"}}},
			},
			"/api/v1/public/grievances/{tenantId}/{organisationId}/complaints": map[string]any{
				"parameters": []map[string]any{
					{"name": "tenantId", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
					{"name": "organisationId", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
				},
				"post": map[string]any{"operationId": "submitPublicGrievance", "description": "Public complaint intake; requires a reviewed, activated jurisdiction/category timeline rule.", "responses": map[string]any{"202": map[string]any{"description": "One-time tracking token returned; its hash alone is retained"}}},
			},
			"/api/v1/public/grievances/{tenantId}/{organisationId}/complaints/{reference}/status": map[string]any{
				"parameters": []map[string]any{
					{"name": "tenantId", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
					{"name": "organisationId", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
					{"name": "reference", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
				},
				"post": map[string]any{"operationId": "getPublicGrievanceStatus", "description": "Requires the one-time tracking token; returns only public outbound messages.", "responses": map[string]any{"200": map[string]any{"description": "Public complaint status"}}},
			},
			"/api/v1/grievances/rules": map[string]any{
				"get":  map[string]any{"operationId": "listGrievanceTimelineRules", "description": "Requires grievance-manager; legal/policy rules are not seeded and must be reviewed.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Configured timeline rules"}}},
				"post": map[string]any{"operationId": "createGrievanceTimelineRule", "description": "Requires grievance-manager.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft timeline rule created"}}},
			},
			"/api/v1/grievances/rules/review": map[string]any{
				"post": map[string]any{"operationId": "reviewGrievanceTimelineRule", "description": "Requires independent grievance-reviewer or manager with trusted MFA.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Rule review recorded"}}},
			},
			"/api/v1/grievances/rules/activate": map[string]any{
				"post": map[string]any{"operationId": "activateGrievanceTimelineRule", "description": "Requires grievance-manager and trusted MFA; rule must be reviewed and effective.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Reviewed rule activated"}}},
			},
			"/api/v1/grievances/complaints": map[string]any{
				"get":  map[string]any{"operationId": "listGrievances", "description": "Requires grievance role; officers see assigned cases, managers/reviewers see organisation cases.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Complaint queue"}}},
				"post": map[string]any{"operationId": "registerStaffGrievance", "description": "Requires grievance-officer or manager.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Complaint registered"}}},
			},
			"/api/v1/grievances/complaints/action": map[string]any{
				"post": map[string]any{"operationId": "applyGrievanceAction", "description": "Role-checked assignment, triage, investigation, escalation, withdrawal, and resolution proposal.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Workflow action recorded"}}},
			},
			"/api/v1/grievances/complaints/review": map[string]any{
				"post": map[string]any{"operationId": "reviewGrievanceResolution", "description": "Requires an independent reviewer with trusted MFA; no notice is sent automatically.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Resolution approved or returned for work"}}},
			},
			"/api/v1/grievances/complaints/communications": map[string]any{
				"get":  map[string]any{"operationId": "listGrievanceCommunications", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Communication history"}}},
				"post": map[string]any{"operationId": "recordGrievanceCommunication", "description": "Records a communication only; does not send email or other notices.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Communication recorded"}}},
			},
			"/api/v1/grievances/complaints/documents": map[string]any{
				"get":  map[string]any{"operationId": "listGrievanceDocuments", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Document metadata and integrity hashes"}}},
				"post": map[string]any{"operationId": "uploadGrievanceDocument", "description": "Encrypted document storage; restricted file types and 10 MiB size limit.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Document metadata recorded"}}},
			},
			"/api/v1/grievances/documents/{documentId}": map[string]any{
				"parameters": []map[string]any{
					{"name": "documentId", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}},
				},
				"get": map[string]any{"operationId": "downloadGrievanceDocument", "description": "Assigned officers or MFA-backed reviewers/managers only; verifies content integrity.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Verified encrypted document content"}}},
			},
			"/api/v1/grievances/complaints/escalations": map[string]any{
				"get":  map[string]any{"operationId": "listGrievanceRegulatoryEscalations", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Regulatory escalation records"}}},
				"post": map[string]any{"operationId": "requestGrievanceRegulatoryEscalation", "description": "Creates an approval request; delivery is always manual.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Escalation submitted for independent review"}}},
			},
			"/api/v1/grievances/escalations/review": map[string]any{
				"post": map[string]any{"operationId": "reviewGrievanceRegulatoryEscalation", "description": "Requires independent reviewer with trusted MFA.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Escalation approved or rejected"}}},
			},
			"/api/v1/grievances/escalations/action": map[string]any{
				"post": map[string]any{"operationId": "recordGrievanceRegulatoryDelivery", "description": "Manually records sent, acknowledged, or closed status with external evidence.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Escalation delivery status updated"}}},
			},
			"/api/v1/grievances/complaints/history": map[string]any{
				"get": map[string]any{"operationId": "getGrievanceHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only complaint history"}}},
			},
			"/api/v1/grievances/report": map[string]any{
				"get": map[string]any{"operationId": "getGrievanceReport", "description": "Requires grievance-manager; aggregated counts only.", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Complaint, overdue, escalation, and assignment metrics"}}},
			},
			"/api/v1/privacy/notices/publish": map[string]any{
				"post": map[string]any{"operationId": "publishPrivacyNotice", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Notice published"}}},
			},
			"/api/v1/privacy/notices/{noticeId}": map[string]any{
				"put": map[string]any{"operationId": "updatePrivacyNoticeDraft", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Draft or rejected notice updated"}}},
			},
			"/api/v1/privacy/notices/review": map[string]any{
				"post": map[string]any{"operationId": "reviewPrivacyNotice", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Notice submitted, approved, or rejected"}}},
			},
			"/api/v1/privacy/notices/translations": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacyNoticeTranslations", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Notice localizations"}}},
				"post": map[string]any{"operationId": "savePrivacyNoticeTranslation", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft localization saved"}}},
			},
			"/api/v1/privacy/notices/history": map[string]any{
				"get": map[string]any{"operationId": "getPrivacyNoticeHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only review and publication history"}}},
			},
			"/api/v1/privacy/notices/acknowledgements": map[string]any{
				"get": map[string]any{"operationId": "listPrivacyNoticeAcknowledgements", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Authenticated notice receipt evidence"}}},
			},
			"/api/v1/privacy/notices/acknowledge": map[string]any{
				"post": map[string]any{"operationId": "acknowledgePublishedPrivacyNotice", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Authenticated user acknowledgement recorded"}}},
			},
			"/api/v1/privacy/notices/notifications": map[string]any{
				"get": map[string]any{"operationId": "listPrivacyNoticeNotifications", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "User-specific notice change notifications"}}},
			},
			"/api/v1/privacy/notices/notifications/ack": map[string]any{
				"post": map[string]any{"operationId": "markPrivacyNoticeNotificationRead", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Notification marked read"}}},
			},
			"/api/v1/privacy/notice-templates": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacyNoticeTemplates", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Jurisdiction-specific and localized templates"}}},
				"post": map[string]any{"operationId": "createPrivacyNoticeTemplate", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Template draft created"}}},
			},
			"/api/v1/privacy/notice-templates/review": map[string]any{
				"post": map[string]any{"operationId": "reviewPrivacyNoticeTemplate", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Template approved or rejected"}}},
			},
			"/api/v1/privacy/notices/ai-draft": map[string]any{
				"post": map[string]any{"operationId": "generatePrivacyNoticeDraft", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Unapproved AI-assisted draft suggestion"}}},
			},
			"/api/v1/public/privacy-notices/{tenantId}/{noticeId}/{locale}": map[string]any{
				"get": map[string]any{"operationId": "getPublishedPublicPrivacyNotice", "responses": map[string]any{"200": map[string]any{"description": "Published public notice in requested locale"}}},
			},
			"/api/v1/privacy/consents/collect": map[string]any{
				"post": map[string]any{"operationId": "recordConsentGrant", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Consent event and evidence recorded"}}},
			},
			"/api/v1/privacy/consents/withdraw": map[string]any{
				"post": map[string]any{"operationId": "withdrawConsent", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Withdrawal recorded and propagation queued"}}},
			},
			"/api/v1/privacy/consents/current": map[string]any{
				"get": map[string]any{"operationId": "getCurrentConsentState", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Effective consent state"}}},
			},
			"/api/v1/privacy/consents/events": map[string]any{
				"get": map[string]any{"operationId": "getConsentEventHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only consent and preference history"}}},
			},
			"/api/v1/privacy/preferences": map[string]any{
				"get":  map[string]any{"operationId": "getPrivacyPreferences", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Current subject preferences"}}},
				"post": map[string]any{"operationId": "setPrivacyPreference", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Preference event recorded"}}},
			},
			"/api/v1/privacy/sync/destinations": map[string]any{
				"get":  map[string]any{"operationId": "listPrivacySyncDestinations", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Configured sync destinations"}}},
				"post": map[string]any{"operationId": "createPrivacySyncDestination", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Destination client binding created"}}},
			},
			"/api/v1/privacy/sync/pending": map[string]any{
				"get": map[string]any{"operationId": "leasePrivacySyncTasks", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tasks leased to the authorized destination client"}}},
			},
			"/api/v1/privacy/sync/tasks/{taskId}/ack": map[string]any{
				"post": map[string]any{"operationId": "acknowledgePrivacySyncTask", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only sync attempt recorded"}}},
			},
			"/api/v1/privacy/sync/reconciliation/snapshot": map[string]any{
				"get": map[string]any{"operationId": "getPrivacyReconciliationSnapshot", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Canonical changed consent and preference states"}}},
			},
			"/api/v1/privacy/sync/reconciliation/report": map[string]any{
				"post": map[string]any{"operationId": "submitPrivacyReconciliationReport", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"202": map[string]any{"description": "Reconciliation report recorded and mismatch tasks queued"}}},
			},
			"/api/v1/privacy/consents/expiry/process": map[string]any{
				"post": map[string]any{"operationId": "processExpiredConsents", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Expired consent events recorded"}}},
			},
			"/api/v1/privacy/audit.csv": map[string]any{
				"get": map[string]any{"operationId": "exportPrivacyAuditCSV", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Filtered privacy event audit CSV"}}},
			},
			"/api/v1/retention/policies": map[string]any{
				"get":  map[string]any{"operationId": "listRetentionPolicies", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Tenant-scoped retention policy versions and rules"}}},
				"post": map[string]any{"operationId": "createRetentionPolicy", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Draft retention policy created"}}},
			},
			"/api/v1/retention/policies/review": map[string]any{
				"post": map[string]any{"operationId": "reviewRetentionPolicy", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Policy submitted, independently approved, or rejected"}}},
			},
			"/api/v1/retention/policies/activate": map[string]any{
				"post": map[string]any{"operationId": "activateRetentionPolicy", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Approved policy activated or deactivated"}}},
			},
			"/api/v1/retention/holds": map[string]any{
				"get":  map[string]any{"operationId": "listRetentionHolds", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Organisation, asset, and record legal holds"}}},
				"post": map[string]any{"operationId": "createRetentionHold", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Pending legal hold created; it blocks deletion immediately"}}},
			},
			"/api/v1/retention/holds/review": map[string]any{
				"post": map[string]any{"operationId": "reviewRetentionHold", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Hold approval, rejection, or independent release decision"}}},
			},
			"/api/v1/retention/holds/release": map[string]any{
				"post": map[string]any{"operationId": "requestRetentionHoldRelease", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Release requested; the hold continues blocking deletion pending independent review"}}},
			},
			"/api/v1/retention/schedules": map[string]any{
				"get":  map[string]any{"operationId": "listRetentionSchedules", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Retention lifecycle schedules and expiry state"}}},
				"post": map[string]any{"operationId": "createRetentionSchedule", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Schedule created from applicable, approved rules"}}},
			},
			"/api/v1/retention/lifecycle/events": map[string]any{
				"post": map[string]any{"operationId": "recordRetentionLifecycleEvent", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Record-created, purpose-ended, or last-activity event recorded append-only"}}},
			},
			"/api/v1/retention/exceptions": map[string]any{
				"get":  map[string]any{"operationId": "listRetentionExceptions", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Pending and decided exception requests"}}},
				"post": map[string]any{"operationId": "requestRetentionException", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"201": map[string]any{"description": "Exception request created pending independent review"}}},
			},
			"/api/v1/retention/exceptions/review": map[string]any{
				"post": map[string]any{"operationId": "reviewRetentionException", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Retention extension approved or rejected"}}},
			},
			"/api/v1/retention/evaluate": map[string]any{
				"post": map[string]any{"operationId": "evaluateRetentionDeletion", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Auditable fail-closed eligibility decision; does not execute deletion"}}},
			},
			"/api/v1/retention/notifications": map[string]any{
				"get": map[string]any{"operationId": "listRetentionNotifications", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Expiry notification records"}}},
			},
			"/api/v1/retention/notifications/process": map[string]any{
				"post": map[string]any{"operationId": "processRetentionNotifications", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Idempotently create expiry notifications"}}},
			},
			"/api/v1/retention/history": map[string]any{
				"get": map[string]any{"operationId": "getRetentionHistory", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Append-only retention decision and workflow audit history"}}},
			},
			"/api/v1/retention/report": map[string]any{
				"get": map[string]any{"operationId": "getRetentionReport", "security": []map[string]any{{"bearerAuth": []any{}}}, "responses": map[string]any{"200": map[string]any{"description": "Organisation retention lifecycle and evaluation report"}}},
			},
		},
	})
}

func writeJSON(w nethttp.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("failed to encode HTTP response", "error", err)
	}
}

func writeProblem(w nethttp.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "about:blank",
		"status": status,
		"code":   code,
	})
}
