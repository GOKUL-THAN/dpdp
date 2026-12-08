package main

import (
	"context"
	"log/slog"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"

	"github.com/global-privacy-os/backend/internal/assistant"
	"github.com/global-privacy-os/backend/internal/audit"
	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/change"
	"github.com/global-privacy-os/backend/internal/children"
	"github.com/global-privacy-os/backend/internal/compliance"
	"github.com/global-privacy-os/backend/internal/config"
	"github.com/global-privacy-os/backend/internal/consent"
	"github.com/global-privacy-os/backend/internal/dashboard"
	"github.com/global-privacy-os/backend/internal/deletion"
	"github.com/global-privacy-os/backend/internal/grievances"
	httpapi "github.com/global-privacy-os/backend/internal/http"
	"github.com/global-privacy-os/backend/internal/impact"
	"github.com/global-privacy-os/backend/internal/incidents"
	"github.com/global-privacy-os/backend/internal/integrations"
	"github.com/global-privacy-os/backend/internal/inventory"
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

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration validation failed", "error", err)
		os.Exit(1)
	}

	var pool *pgxpool.Pool
	pool, err = pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		slog.Warn("database pool could not be created; readiness will fail", "error", err)
	} else {
		defer pool.Close()
	}

	var tenancyStore tenancy.Store
	var regulatoryStore regulatory.Store
	var policyStore policy.Store
	var changeStore change.Store
	var inventoryStore inventory.Store
	var consentStore consent.Store
	var rightsStore rights.Store
	var grievanceStore grievances.Store
	var incidentStore incidents.Store
	var impactStore impact.Store
	var deletionStore deletion.Store
	var retentionStore retention.Store
	var transferStore transfers.Store
	var vendorStore vendors.Store
	var securityStore security.Store
	var assistantService *assistant.Service
	var integrationService *integrations.Service
	var workflowService *workflows.Service
	var childrenStore children.Store
	var complianceStore compliance.Store
	var auditStore audit.Store
	var auditDocuments audit.DocumentStorage
	var ageAssurer children.AgeAssurer
	var securityTokenizer security.Tokenizer
	var dashboardStore *dashboard.PostgresStore
	if pool != nil {
		tenancyStore = tenancy.NewPostgresStore(pool)
		regulatoryStore = regulatory.NewPostgresStore(pool)
		policyStore = policy.NewPostgresStore(pool)
		changeStore = change.NewPostgresStore(pool)
		inventoryStore = inventory.NewPostgresStore(pool)
		integrationService = integrations.NewService(integrations.NewPostgresStore(pool))
		workflowService = workflows.NewService(workflows.NewPostgresStore(pool))
		consentStore = consent.NewPostgresStore(pool)
		rightsStore = rights.NewPostgresStore(pool)
		grievanceStore = grievances.NewPostgresStore(pool)
		incidentStore = incidents.NewPostgresStore(pool)
		impactStore = impact.NewPostgresStore(pool)
		deletionStore = deletion.NewPostgresStore(pool)
		retentionStore = retention.NewPostgresStore(pool)
		transferStore = transfers.NewPostgresStore(pool)
		vendorStore = vendors.NewPostgresStore(pool)
		securityStore = security.NewPostgresStore(pool)
		childrenStore = children.NewPostgresStore(pool)
		complianceStore = compliance.NewPostgresStore(pool)
		auditStore = audit.NewPostgresStore(pool)
		dashboardStore = dashboard.NewPostgresStore(pool)
		if cfg.AssistantAIBaseURL != "" {
			assistantStore, storeErr := assistant.NewPostgresStore(pool, cfg.AssistantAIKey)
			if storeErr != nil {
				slog.Error("privacy assistant store initialization failed", "error", storeErr)
				os.Exit(1)
			}
			assistantProvider := assistant.NewOpenAICompatibleProvider(
				cfg.AssistantAIBaseURL, cfg.AssistantAIAPIKey,
				cfg.AssistantAIChatModel, cfg.AssistantAIEmbeddingModel,
			)
			var assistantSearch assistant.SearchIndex
			if cfg.OpenSearchURL != "" {
				configuredSearch, searchErr := assistant.NewOpenSearchClient(
					cfg.OpenSearchURL, cfg.OpenSearchUsername, cfg.OpenSearchPassword,
				)
				if searchErr != nil {
					slog.Error("privacy assistant OpenSearch configuration failed", "error", searchErr)
					os.Exit(1)
				}
				assistantSearch = configuredSearch
			}
			assistantService = assistant.NewService(
				assistantStore, assistantProvider, assistantSearch, cfg.AssistantDataApproved,
			)
		}
		if len(cfg.AuditDocumentKey) != 0 {
			configuredAuditDocuments, storageErr := audit.NewEncryptedFileStore(
				cfg.AuditDocumentRoot, cfg.AuditDocumentKey)
			if storageErr != nil {
				slog.Error("audit document storage initialization failed", "error", storageErr)
				os.Exit(1)
			}
			defer func() {
				if closeErr := configuredAuditDocuments.Close(); closeErr != nil {
					slog.Error("audit document storage close failed", "error", closeErr)
				}
			}()
			auditDocuments = configuredAuditDocuments
		}
		vault := security.NewVaultTransit(cfg.VaultAddress, cfg.VaultToken, cfg.VaultTransitKey)
		if vault.Enabled() {
			securityTokenizer = vault
		}
		if cfg.VaultAddress != "" {
			workflowSecrets, secretErr := workflows.NewVaultSecretResolver(cfg.VaultAddress, cfg.VaultToken)
			if secretErr != nil {
				slog.Error("workflow secret resolver initialization failed", "error", secretErr)
				os.Exit(1)
			}
			if cfg.WorkflowEmailEndpoint != "" {
				sender, senderErr := workflows.NewHTTPProviderSender(
					"email", cfg.WorkflowEmailEndpoint, workflowSecrets,
				)
				if senderErr != nil {
					slog.Error("workflow email sender initialization failed", "error", senderErr)
					os.Exit(1)
				}
				if registerErr := workflowService.RegisterSender("email", sender); registerErr != nil {
					slog.Error("workflow email sender registration failed", "error", registerErr)
					os.Exit(1)
				}
			}
			if cfg.WorkflowSMSEndpoint != "" {
				sender, senderErr := workflows.NewHTTPProviderSender(
					"sms", cfg.WorkflowSMSEndpoint, workflowSecrets,
				)
				if senderErr != nil {
					slog.Error("workflow SMS sender initialization failed", "error", senderErr)
					os.Exit(1)
				}
				if registerErr := workflowService.RegisterSender("sms", sender); registerErr != nil {
					slog.Error("workflow SMS sender registration failed", "error", registerErr)
					os.Exit(1)
				}
			}
			webhookSender, senderErr := workflows.NewWebhookDeliverySender(workflowSecrets)
			if senderErr != nil {
				slog.Error("workflow webhook sender initialization failed", "error", senderErr)
				os.Exit(1)
			}
			if registerErr := workflowService.RegisterSender("webhook", webhookSender); registerErr != nil {
				slog.Error("workflow webhook sender registration failed", "error", registerErr)
				os.Exit(1)
			}
		}
		configuredAgeAssurer := children.NewHTTPAgeAssurer(
			cfg.AgeAssuranceEndpoint,
			cfg.AgeAssuranceToken,
		)
		if configuredAgeAssurer.Enabled() {
			ageAssurer = configuredAgeAssurer
		}
	}

	var telemetryProvider *trace.TracerProvider
	if cfg.OTLPExporterEndpoint != "" {
		exporter, exportErr := otlptracehttp.New(context.Background(),
			otlptracehttp.WithEndpointURL(cfg.OTLPExporterEndpoint))
		if exportErr != nil {
			slog.Error("OpenTelemetry exporter initialization failed", "error", exportErr)
			os.Exit(1)
		}
		telemetryProvider = trace.NewTracerProvider(
			trace.WithBatcher(exporter),
			trace.WithResource(resource.NewSchemaless(attribute.String("service.name", "global-privacy-os"))),
		)
		otel.SetTracerProvider(telemetryProvider)
		otel.SetTextMapPropagator(propagation.TraceContext{})
	}

	handler := httpapi.Server{
		Pool: pool,
		Auth: &auth.Middleware{
			Verifier: auth.NewOIDCVerifier(cfg.OIDCIssuer, cfg.OIDCClientID),
		},
		Admin: auth.NewKeycloakAdmin(
			cfg.OIDCIssuer,
			cfg.KeycloakAdminClientID,
			cfg.KeycloakAdminClientSecret,
		),
		Tenancy:            tenancyStore,
		Regulatory:         regulatoryStore,
		Policy:             policyStore,
		Change:             changeStore,
		Inventory:          inventoryStore,
		Consent:            consentStore,
		Children:           childrenStore,
		Compliance:         complianceStore,
		Audit:              auditStore,
		AuditDocuments:     auditDocuments,
		AgeAssurer:         ageAssurer,
		Rights:             rightsStore,
		Grievances:         grievanceStore,
		GrievanceDocuments: auditDocuments,
		Incidents:          incidentStore,
		Impact:             impactStore,
		Deletion:           deletionStore,
		Dashboard:          dashboardStore,
		Retention:          retentionStore,
		Transfers:          transferStore,
		Vendors:            vendorStore,
		Security:           securityStore,
		Tokenizer:          securityTokenizer,
		MetricsToken:       cfg.PrometheusScrapeToken,
		NoticeDraft: func() consent.NoticeDraftGenerator {
			if cfg.NoticeAIBaseURL == "" {
				return nil
			}
			return consent.NewOpenAICompatibleNoticeDrafter(
				cfg.NoticeAIBaseURL, cfg.NoticeAIAPIKey, cfg.NoticeAIModel,
			)
		}(),
		Assistant:    assistantService,
		Integrations: integrationService,
		Workflows:    workflowService,
	}.Routes()
	if telemetryProvider != nil {
		handler = otelhttp.NewHandler(handler, "global-privacy-os")
	}

	server := &nethttp.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		slog.Info("starting API", "address", cfg.Address, "environment", cfg.Environment)
		if err := server.ListenAndServe(); err != nil && err != nethttp.ErrServerClosed {
			slog.Error("API server failed", "error", err)
			os.Exit(1)
		}
	}()

	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		slog.Error("graceful shutdown failed", "error", err)
	}
	if telemetryProvider != nil {
		if err := telemetryProvider.Shutdown(ctx); err != nil {
			slog.Error("OpenTelemetry shutdown failed", "error", err)
		}
	}
	slog.Info("API stopped")
}
