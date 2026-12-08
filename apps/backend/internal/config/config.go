package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Environment               string
	Address                   string
	DatabaseURL               string
	RedisURL                  string
	NATSURL                   string
	OIDCIssuer                string
	OIDCClientID              string
	KeycloakAdminClientID     string
	KeycloakAdminClientSecret string
	NoticeAIBaseURL           string
	NoticeAIAPIKey            string
	NoticeAIModel             string
	AssistantAIBaseURL        string
	AssistantAIAPIKey         string
	AssistantAIChatModel      string
	AssistantAIEmbeddingModel string
	AssistantAIKey            []byte
	AssistantDataApproved     bool
	OpenSearchURL             string
	OpenSearchUsername        string
	OpenSearchPassword        string
	AgeAssuranceEndpoint      string
	AgeAssuranceToken         string
	PrometheusScrapeToken     string
	OTLPExporterEndpoint      string
	VaultAddress              string
	VaultToken                string
	VaultTransitKey           string
	WorkflowEmailEndpoint     string
	WorkflowSMSEndpoint       string
	AuditDocumentRoot         string
	AuditDocumentKey          []byte
	LogLevel                  string
}

func Load() (Config, error) {
	documentRoot := env("AUDIT_DOCUMENT_ROOT", "")
	documentKey, err := decodeAuditDocumentKey(env("AUDIT_DOCUMENT_ENCRYPTION_KEY", ""))
	if err != nil {
		return Config{}, err
	}
	assistantKey, err := decodeAssistantDocumentKey(env("AI_DOCUMENT_ENCRYPTION_KEY", ""))
	if err != nil {
		return Config{}, err
	}
	assistantDataApproved, err := parseOptionalBool("AI_DATA_PROCESSING_APPROVED")
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		Environment:               env("APP_ENV", "development"),
		Address:                   ":" + env("BACKEND_PORT", "8080"),
		DatabaseURL:               env("DATABASE_URL", ""),
		RedisURL:                  env("REDIS_URL", ""),
		NATSURL:                   env("NATS_URL", ""),
		OIDCIssuer:                env("KEYCLOAK_ISSUER", ""),
		OIDCClientID:              env("KEYCLOAK_WEB_CLIENT_ID", "global-privacy-os-web"),
		KeycloakAdminClientID:     env("KEYCLOAK_ADMIN_CLIENT_ID", ""),
		KeycloakAdminClientSecret: env("KEYCLOAK_ADMIN_CLIENT_SECRET", ""),
		NoticeAIBaseURL:           env("NOTICE_AI_BASE_URL", ""),
		NoticeAIAPIKey:            env("NOTICE_AI_API_KEY", ""),
		NoticeAIModel:             env("NOTICE_AI_MODEL", ""),
		AssistantAIBaseURL:        env("AI_BASE_URL", ""),
		AssistantAIAPIKey:         env("AI_API_KEY", ""),
		AssistantAIChatModel:      env("AI_CHAT_MODEL", ""),
		AssistantAIEmbeddingModel: env("AI_EMBEDDING_MODEL", ""),
		AssistantAIKey:            assistantKey,
		AssistantDataApproved:     assistantDataApproved,
		OpenSearchURL:             env("OPENSEARCH_URL", ""),
		OpenSearchUsername:        env("OPENSEARCH_USERNAME", ""),
		OpenSearchPassword:        env("OPENSEARCH_PASSWORD", ""),
		AgeAssuranceEndpoint:      env("AGE_ASSURANCE_ENDPOINT", ""),
		AgeAssuranceToken:         env("AGE_ASSURANCE_TOKEN", ""),
		PrometheusScrapeToken:     env("PROMETHEUS_SCRAPE_TOKEN", ""),
		OTLPExporterEndpoint:      env("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		VaultAddress:              env("VAULT_ADDR", ""),
		VaultToken:                env("VAULT_TOKEN", ""),
		VaultTransitKey:           env("VAULT_TRANSIT_KEY", ""),
		WorkflowEmailEndpoint:     env("WORKFLOW_EMAIL_ENDPOINT", ""),
		WorkflowSMSEndpoint:       env("WORKFLOW_SMS_ENDPOINT", ""),
		AuditDocumentRoot:         documentRoot,
		AuditDocumentKey:          documentKey,
		LogLevel:                  env("LOG_LEVEL", "info"),
	}

	if cfg.Environment == "production" {
		required := map[string]string{
			"DATABASE_URL":                  cfg.DatabaseURL,
			"REDIS_URL":                     cfg.RedisURL,
			"NATS_URL":                      cfg.NATSURL,
			"KEYCLOAK_ISSUER":               cfg.OIDCIssuer,
			"KEYCLOAK_ADMIN_CLIENT_ID":      cfg.KeycloakAdminClientID,
			"KEYCLOAK_ADMIN_CLIENT_SECRET":  cfg.KeycloakAdminClientSecret,
			"PROMETHEUS_SCRAPE_TOKEN":       cfg.PrometheusScrapeToken,
			"AUDIT_DOCUMENT_ROOT":           cfg.AuditDocumentRoot,
			"AUDIT_DOCUMENT_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(cfg.AuditDocumentKey),
		}
		for name, value := range required {
			if value == "" {
				return Config{}, fmt.Errorf("required environment variable %s is not set", name)
			}
		}
		if err := validateOIDCIssuer(cfg.Environment, cfg.OIDCIssuer); err != nil {
			return Config{}, err
		}
	}

	if cfg.DatabaseURL == "" {
		cfg.DatabaseURL = "postgres://privacyos:change-me-local@localhost:5432/privacyos?sslmode=disable"
	}
	if err := validateNoticeAIConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateAssistantConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateOTLPConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateAgeAssuranceConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateVaultConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateWorkflowDeliveryConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateAuditDocumentConfig(cfg); err != nil {
		return Config{}, err
	}
	if err := validateMetricsToken(cfg.PrometheusScrapeToken); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func validateOIDCIssuer(environment, issuer string) error {
	if environment != "production" {
		return nil
	}
	parsed, err := url.Parse(issuer)
	if err != nil || !parsed.IsAbs() || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("KEYCLOAK_ISSUER must be an absolute HTTPS URL without credentials, query, or fragment in production")
	}
	return nil
}

func validateWorkflowDeliveryConfig(cfg Config) error {
	configured := false
	for name, value := range map[string]string{
		"WORKFLOW_EMAIL_ENDPOINT": cfg.WorkflowEmailEndpoint,
		"WORKFLOW_SMS_ENDPOINT":   cfg.WorkflowSMSEndpoint,
	} {
		if strings.TrimSpace(value) == "" {
			continue
		}
		configured = true
		parsed, err := url.Parse(strings.TrimSpace(value))
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
			parsed.Port() != "" && parsed.Port() != "443" {
			return fmt.Errorf("%s must be an absolute HTTPS URL without credentials, query, or a non-standard port", name)
		}
	}
	if configured && cfg.VaultAddress == "" {
		return fmt.Errorf("VAULT_ADDR, VAULT_TOKEN, and VAULT_TRANSIT_KEY are required for workflow channel credentials")
	}
	return nil
}

func decodeAssistantDocumentKey(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("AI_DOCUMENT_ENCRYPTION_KEY must be a base64-encoded 32-byte key")
	}
	return key, nil
}

func parseOptionalBool(name string) (bool, error) {
	value := strings.TrimSpace(env(name, "false"))
	if value == "" || strings.EqualFold(value, "false") {
		return false, nil
	}
	if strings.EqualFold(value, "true") {
		return true, nil
	}
	return false, fmt.Errorf("%s must be true or false", name)
}

func validateAssistantConfig(cfg Config) error {
	providerValues := []string{
		cfg.AssistantAIBaseURL, cfg.AssistantAIAPIKey,
		cfg.AssistantAIChatModel, cfg.AssistantAIEmbeddingModel,
	}
	configured := 0
	for _, value := range providerValues {
		if strings.TrimSpace(value) != "" {
			configured++
		}
	}
	searchConfigured := strings.TrimSpace(cfg.OpenSearchURL) != "" ||
		strings.TrimSpace(cfg.OpenSearchUsername) != "" ||
		strings.TrimSpace(cfg.OpenSearchPassword) != ""
	if configured == 0 {
		if len(cfg.AssistantAIKey) != 0 || cfg.AssistantDataApproved || searchConfigured {
			return fmt.Errorf("AI provider, encryption key, processing approval, and OpenSearch settings must be configured together")
		}
		return nil
	}
	if configured != len(providerValues) {
		return fmt.Errorf("AI_BASE_URL, AI_API_KEY, AI_CHAT_MODEL, and AI_EMBEDDING_MODEL must be configured together")
	}
	if !cfg.AssistantDataApproved {
		return fmt.Errorf("AI_DATA_PROCESSING_APPROVED=true is required before enabling the privacy assistant")
	}
	if len(cfg.AssistantAIKey) != 32 {
		return fmt.Errorf("AI_DOCUMENT_ENCRYPTION_KEY must decode to exactly 32 bytes when the privacy assistant is enabled")
	}
	if err := validateProviderURL(cfg.Environment, cfg.AssistantAIBaseURL, "AI_BASE_URL"); err != nil {
		return err
	}
	if searchConfigured {
		if strings.TrimSpace(cfg.OpenSearchURL) == "" {
			return fmt.Errorf("OPENSEARCH_URL is required when OpenSearch credentials are configured")
		}
		if (cfg.OpenSearchUsername == "") != (cfg.OpenSearchPassword == "") {
			return fmt.Errorf("OPENSEARCH_USERNAME and OPENSEARCH_PASSWORD must be configured together")
		}
		if err := validateProviderURL(cfg.Environment, cfg.OpenSearchURL, "OPENSEARCH_URL"); err != nil {
			return err
		}
	}
	if cfg.Environment == "production" && cfg.OpenSearchURL != "" && cfg.OpenSearchUsername == "" {
		return fmt.Errorf("OpenSearch credentials are required in production")
	}
	return nil
}

func validateProviderURL(environment, value, name string) error {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%s must be an absolute provider URL without credentials, query, or fragment", name)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	isLoopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	isDevelopmentService := environment == "development" &&
		name == "OPENSEARCH_URL" && strings.EqualFold(host, "opensearch")
	if environment != "production" && parsed.Scheme == "http" && (isLoopback || isDevelopmentService) {
		return nil
	}
	return fmt.Errorf("%s must use HTTPS except for loopback development providers", name)
}

func decodeAuditDocumentKey(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("AUDIT_DOCUMENT_ENCRYPTION_KEY must be a base64-encoded 32-byte key")
	}
	return key, nil
}

func validateAuditDocumentConfig(cfg Config) error {
	rootConfigured, keyConfigured := strings.TrimSpace(cfg.AuditDocumentRoot) != "", len(cfg.AuditDocumentKey) != 0
	if !rootConfigured && !keyConfigured {
		return nil
	}
	if !rootConfigured || !keyConfigured {
		return fmt.Errorf("AUDIT_DOCUMENT_ROOT and AUDIT_DOCUMENT_ENCRYPTION_KEY must be configured together")
	}
	if !filepath.IsAbs(cfg.AuditDocumentRoot) {
		return fmt.Errorf("AUDIT_DOCUMENT_ROOT must be an absolute path")
	}
	if len(cfg.AuditDocumentKey) != 32 {
		return fmt.Errorf("AUDIT_DOCUMENT_ENCRYPTION_KEY must decode to exactly 32 bytes")
	}
	return nil
}

func validateAgeAssuranceConfig(cfg Config) error {
	endpoint := strings.TrimSpace(cfg.AgeAssuranceEndpoint)
	token := strings.TrimSpace(cfg.AgeAssuranceToken)
	if endpoint == "" && token == "" {
		return nil
	}
	if endpoint == "" || token == "" {
		return fmt.Errorf("AGE_ASSURANCE_ENDPOINT and AGE_ASSURANCE_TOKEN must be configured together")
	}
	if len(token) < 32 || strings.ContainsAny(token, " \t\r\n") {
		return fmt.Errorf("AGE_ASSURANCE_TOKEN must be at least 32 characters without whitespace")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("AGE_ASSURANCE_ENDPOINT must be an absolute HTTPS URL without credentials, query, or fragment")
	}
	return nil
}

func validateNoticeAIConfig(cfg Config) error {
	values := []string{cfg.NoticeAIBaseURL, cfg.NoticeAIAPIKey, cfg.NoticeAIModel}
	configured := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			configured++
		}
	}
	if configured == 0 {
		return nil
	}
	if configured != len(values) {
		return fmt.Errorf("NOTICE_AI_BASE_URL, NOTICE_AI_API_KEY, and NOTICE_AI_MODEL must be configured together")
	}
	parsed, err := url.Parse(cfg.NoticeAIBaseURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("NOTICE_AI_BASE_URL must be an absolute provider URL without credentials, query, or fragment")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	isLoopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	if cfg.Environment != "production" && parsed.Scheme == "http" && isLoopback {
		return nil
	}
	return fmt.Errorf("NOTICE_AI_BASE_URL must use HTTPS except for loopback development providers")
}

func validateOTLPConfig(cfg Config) error {
	if strings.TrimSpace(cfg.OTLPExporterEndpoint) == "" {
		return nil
	}
	parsed, err := url.Parse(cfg.OTLPExporterEndpoint)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT must be an absolute endpoint without credentials, query, or fragment")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	isLoopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	if cfg.Environment != "production" && parsed.Scheme == "http" && isLoopback {
		return nil
	}
	return fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT must use HTTPS except for loopback development")
}

func validateVaultConfig(cfg Config) error {
	values := []string{cfg.VaultAddress, cfg.VaultToken, cfg.VaultTransitKey}
	configured := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			configured++
		}
	}
	if configured == 0 {
		return nil
	}
	if configured != len(values) {
		return fmt.Errorf("VAULT_ADDR, VAULT_TOKEN, and VAULT_TRANSIT_KEY must be configured together")
	}
	parsed, err := url.Parse(cfg.VaultAddress)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("VAULT_ADDR must be an absolute URL without credentials, query, or fragment")
	}
	if parsed.Scheme == "https" {
		return validateVaultKeyName(cfg.VaultTransitKey)
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	isLoopback := strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
	if cfg.Environment != "production" && parsed.Scheme == "http" && isLoopback {
		return validateVaultKeyName(cfg.VaultTransitKey)
	}
	return fmt.Errorf("VAULT_ADDR must use HTTPS except for loopback development")
}

func validateVaultKeyName(value string) error {
	if value == "" || len(value) > 128 {
		return fmt.Errorf("VAULT_TRANSIT_KEY must be a valid Vault key name")
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') &&
			!(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') &&
			character != '-' && character != '_' && character != '.' {
			return fmt.Errorf("VAULT_TRANSIT_KEY must be a valid Vault key name")
		}
	}
	return nil
}

func validateMetricsToken(value string) error {
	if value == "" {
		return nil
	}
	if len(value) < 32 || len(value) > 1024 || strings.ContainsAny(value, " \t\r\n") {
		return fmt.Errorf("PROMETHEUS_SCRAPE_TOKEN must be 32-1024 characters without whitespace")
	}
	return nil
}

func env(name, fallback string) string {
	if value, ok := os.LookupEnv(name); ok && value != "" {
		return value
	}
	return fallback
}
