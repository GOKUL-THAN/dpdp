package config

import (
	"bytes"
	"encoding/base64"
	"path/filepath"
	"testing"
)

func TestAuditDocumentStorageRequiresAbsoluteRootAnd32ByteKey(t *testing.T) {
	valid := Config{AuditDocumentRoot: filepath.Join(t.TempDir(), "audit-documents"),
		AuditDocumentKey: bytes.Repeat([]byte{7}, 32)}
	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{name: "disabled"},
		{name: "configured", config: valid},
		{name: "missing key", config: Config{AuditDocumentRoot: valid.AuditDocumentRoot}, wantErr: true},
		{name: "relative root", config: Config{AuditDocumentRoot: "documents", AuditDocumentKey: valid.AuditDocumentKey}, wantErr: true},
		{name: "weak key", config: Config{AuditDocumentRoot: valid.AuditDocumentRoot, AuditDocumentKey: []byte("short")}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateAuditDocumentConfig(test.config); (err != nil) != test.wantErr {
				t.Fatalf("validateAuditDocumentConfig() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestDecodeAuditDocumentKeyRequiresBase64EncodedAES256Key(t *testing.T) {
	if key, err := decodeAuditDocumentKey(""); err != nil || key != nil {
		t.Fatalf("empty document key should disable local storage: key length=%d, error=%v", len(key), err)
	}
	valid := bytes.Repeat([]byte{3}, 32)
	encoded := base64.StdEncoding.EncodeToString(valid)
	key, err := decodeAuditDocumentKey(encoded)
	if err != nil || !bytes.Equal(key, valid) {
		t.Fatalf("expected valid 32-byte key, got length=%d error=%v", len(key), err)
	}
	if _, err = decodeAuditDocumentKey("not-base64"); err == nil {
		t.Fatal("invalid base64 key must be rejected")
	}
}

func TestNoticeAIConfigurationRequiresCompleteSecureProvider(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{name: "disabled"},
		{
			name: "development loopback",
			config: Config{
				Environment: "development", NoticeAIBaseURL: "http://localhost:11434/v1",
				NoticeAIAPIKey: "local-key", NoticeAIModel: "local-model",
			},
		},
		{
			name: "production https",
			config: Config{
				Environment: "production", NoticeAIBaseURL: "https://ai.example.test/v1",
				NoticeAIAPIKey: "secret", NoticeAIModel: "model",
			},
		},
		{
			name: "partial configuration",
			config: Config{
				Environment: "development", NoticeAIBaseURL: "https://ai.example.test/v1",
			},
			wantErr: true,
		},
		{
			name: "production http",
			config: Config{
				Environment: "production", NoticeAIBaseURL: "http://localhost:11434/v1",
				NoticeAIAPIKey: "secret", NoticeAIModel: "model",
			},
			wantErr: true,
		},
		{
			name: "remote http",
			config: Config{
				Environment: "development", NoticeAIBaseURL: "http://ai.example.test/v1",
				NoticeAIAPIKey: "secret", NoticeAIModel: "model",
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateNoticeAIConfig(test.config)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateNoticeAIConfig() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestAssistantConfigurationRequiresApprovalEncryptionAndSecureEndpoints(t *testing.T) {
	valid := Config{
		Environment:               "development",
		AssistantAIBaseURL:        "http://localhost:11434/v1",
		AssistantAIAPIKey:         "local-key",
		AssistantAIChatModel:      "chat-model",
		AssistantAIEmbeddingModel: "embedding-model",
		AssistantAIKey:            bytes.Repeat([]byte{9}, 32),
		AssistantDataApproved:     true,
		OpenSearchURL:             "http://opensearch:9200",
	}
	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{name: "valid local providers", config: valid},
		{name: "provider consent missing", config: func() Config {
			cfg := valid
			cfg.AssistantDataApproved = false
			return cfg
		}(), wantErr: true},
		{name: "encryption key missing", config: func() Config {
			cfg := valid
			cfg.AssistantAIKey = nil
			return cfg
		}(), wantErr: true},
		{name: "partial provider", config: Config{
			Environment: "development", AssistantAIBaseURL: "https://ai.example.test",
			AssistantDataApproved: true,
		}, wantErr: true},
		{name: "remote http provider", config: func() Config {
			cfg := valid
			cfg.AssistantAIBaseURL = "http://ai.example.test/v1"
			return cfg
		}(), wantErr: true},
		{name: "remote http OpenSearch", config: func() Config {
			cfg := valid
			cfg.OpenSearchURL = "http://search.example.test:9200"
			return cfg
		}(), wantErr: true},
		{name: "incomplete OpenSearch credentials", config: func() Config {
			cfg := valid
			cfg.OpenSearchUsername = "assistant"
			return cfg
		}(), wantErr: true},
		{name: "production OpenSearch requires credentials", config: func() Config {
			cfg := valid
			cfg.Environment = "production"
			cfg.AssistantAIBaseURL = "https://ai.example.test/v1"
			cfg.OpenSearchURL = "https://search.example.test"
			return cfg
		}(), wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateAssistantConfig(test.config); (err != nil) != test.wantErr {
				t.Fatalf("validateAssistantConfig() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestDecodeAssistantDocumentKeyRequiresBase64EncodedAES256Key(t *testing.T) {
	valid := bytes.Repeat([]byte{4}, 32)
	key, err := decodeAssistantDocumentKey(base64.StdEncoding.EncodeToString(valid))
	if err != nil || !bytes.Equal(key, valid) {
		t.Fatalf("valid assistant key was not decoded: len=%d error=%v", len(key), err)
	}
	if _, err = decodeAssistantDocumentKey("short"); err == nil {
		t.Fatal("invalid assistant encryption key must be rejected")
	}
}

func TestTelemetryAndVaultEndpointsRequireSecureConfiguration(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		check   func(Config) error
		wantErr bool
	}{
		{
			name: "OTLP HTTPS",
			config: Config{
				Environment: "production", OTLPExporterEndpoint: "https://otel.example.test:4318",
			},
			check: validateOTLPConfig,
		},
		{
			name: "OTLP remote HTTP",
			config: Config{
				Environment: "development", OTLPExporterEndpoint: "http://otel.example.test:4318",
			},
			check:   validateOTLPConfig,
			wantErr: true,
		},
		{
			name: "OTLP development loopback",
			config: Config{
				Environment: "development", OTLPExporterEndpoint: "http://localhost:4318",
			},
			check: validateOTLPConfig,
		},
		{
			name: "Vault partial configuration",
			config: Config{
				Environment: "development", VaultAddress: "https://vault.example.test",
			},
			check:   validateVaultConfig,
			wantErr: true,
		},
		{
			name: "Vault production HTTP",
			config: Config{
				Environment: "production", VaultAddress: "http://localhost:8200",
				VaultToken: "token", VaultTransitKey: "privacy",
			},
			check:   validateVaultConfig,
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.check(test.config)
			if (err != nil) != test.wantErr {
				t.Fatalf("validation error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestWorkflowDeliveryRequiresHTTPSAndVaultCredentials(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{name: "disabled"},
		{
			name: "email endpoint without vault",
			config: Config{
				WorkflowEmailEndpoint: "https://mailer.example.test/send",
			},
			wantErr: true,
		},
		{
			name: "HTTP endpoint",
			config: Config{
				WorkflowEmailEndpoint: "http://mailer.example.test/send",
				VaultAddress:          "https://vault.example.test",
			},
			wantErr: true,
		},
		{
			name: "HTTPS email and SMS providers",
			config: Config{
				WorkflowEmailEndpoint: "https://mailer.example.test/send",
				WorkflowSMSEndpoint:   "https://sms.example.test/send",
				VaultAddress:          "https://vault.example.test",
			},
		},
		{
			name: "nonstandard provider port",
			config: Config{
				WorkflowSMSEndpoint: "https://sms.example.test:8443/send",
				VaultAddress:        "https://vault.example.test",
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateWorkflowDeliveryConfig(test.config); (err != nil) != test.wantErr {
				t.Fatalf("validateWorkflowDeliveryConfig() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestOIDCIssuerRequiresHTTPSInProduction(t *testing.T) {
	tests := []struct {
		name        string
		environment string
		issuer      string
		wantErr     bool
	}{
		{name: "production HTTPS", environment: "production", issuer: "https://identity.example.test/realms/privacy"},
		{name: "production HTTP", environment: "production", issuer: "http://identity.example.test/realms/privacy", wantErr: true},
		{name: "production relative URL", environment: "production", issuer: "/realms/privacy", wantErr: true},
		{name: "production credentials", environment: "production", issuer: "https://user:pass@identity.example.test/realm", wantErr: true},
		{name: "production query", environment: "production", issuer: "https://identity.example.test/realm?redirect=http://attacker.test", wantErr: true},
		{name: "development HTTP", environment: "development", issuer: "http://localhost:8080/realms/privacy"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateOIDCIssuer(test.environment, test.issuer); (err != nil) != test.wantErr {
				t.Fatalf("validateOIDCIssuer() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestPrometheusScrapeTokenMustBeLongAndWhitespaceFree(t *testing.T) {
	if validateMetricsToken("short") == nil {
		t.Fatal("weak scrape tokens must be rejected")
	}
	if validateMetricsToken("01234567890123456789012345678901") != nil {
		t.Fatal("32-character scrape token should be accepted")
	}
	if validateMetricsToken("0123456789012345678901234567890 ") == nil {
		t.Fatal("scrape tokens with whitespace must be rejected")
	}
}

func TestAgeAssuranceConnectorRequiresAnAuthenticatedHTTPSConfiguration(t *testing.T) {
	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{name: "disabled"},
		{
			name: "complete HTTPS configuration",
			config: Config{
				AgeAssuranceEndpoint: "https://assurance.example.test/verify",
				AgeAssuranceToken:    "01234567890123456789012345678901",
			},
		},
		{
			name: "partial configuration",
			config: Config{
				AgeAssuranceEndpoint: "https://assurance.example.test/verify",
			},
			wantErr: true,
		},
		{
			name: "HTTP provider",
			config: Config{
				AgeAssuranceEndpoint: "http://localhost:9000/verify",
				AgeAssuranceToken:    "01234567890123456789012345678901",
			},
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateAgeAssuranceConfig(test.config)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateAgeAssuranceConfig() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}
