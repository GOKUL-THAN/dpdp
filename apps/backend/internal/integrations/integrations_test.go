package integrations

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func validConnectorInput() ConnectorInput {
	return ConnectorInput{
		OrganisationID: "org-1", Name: "Production database",
		Type: PostgreSQL, SourceSystem: "customer-data",
		Configuration: map[string]interface{}{
			"allowed_tables": []interface{}{"public.users"},
			"host":           "db.internal.example",
		},
		CredentialReference:     "vault://kv/data/customer/postgres",
		AgentSubjects:           []string{"agent-1"},
		Permissions:             []string{"read_metadata", "read_schema"},
		ScheduleIntervalSeconds: 3600,
		MaxAttempts:             3,
	}
}

func TestConnectorTypesAndSecretReferences(t *testing.T) {
	if got := len(ConnectorTypes()); got != 12 {
		t.Fatalf("connector catalogue should contain 12 built-in types, got %d", got)
	}
	if err := ValidateConnectorInput(validConnectorInput()); err != nil {
		t.Fatalf("valid least-privilege connector rejected: %v", err)
	}
	input := validConnectorInput()
	input.CredentialReference = "secret://username:password@database"
	if !errors.Is(ValidateConnectorInput(input), ErrInvalidInput) {
		t.Fatal("credential values must not be accepted as a secret reference")
	}
}

func TestConnectorRejectsCredentialMaterialAndUnscopedSQL(t *testing.T) {
	tests := []struct {
		name   string
		change func(*ConnectorInput)
	}{
		{
			name: "credential field",
			change: func(input *ConnectorInput) {
				input.Configuration["password"] = "not-a-secret-store-reference"
			},
		},
		{
			name: "secret embedded in endpoint",
			change: func(input *ConnectorInput) {
				input.Configuration["instance_url"] = "https://example.test/api?token=abc"
			},
		},
		{
			name: "SQL table injection",
			change: func(input *ConnectorInput) {
				input.Configuration["allowed_tables"] = []interface{}{"public.users;DROP TABLE users"}
			},
		},
		{
			name: "no read schema permission",
			change: func(input *ConnectorInput) {
				input.Permissions = []string{"read_metadata"}
			},
		},
		{
			name: "credential in source label",
			change: func(input *ConnectorInput) {
				input.SourceSystem = "postgres://user:password@db"
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := validConnectorInput()
			test.change(&input)
			if err := ValidateConnectorInput(input); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("unsafe connector accepted: %v", err)
			}
		})
	}
}

func TestDiscoveryReportRejectsUnpermittedShapeAndLineage(t *testing.T) {
	report := DiscoveryReport{
		IdempotencyKey: strings.Repeat("a", 32),
		Assets: []DiscoveredAsset{{
			ResourceKey: "public.users", Name: "public.users", AssetType: "table",
			Fields: []FieldMetadata{{Name: "email", DataType: "text"}},
		}},
	}
	if err := ValidateDiscoveryReport(report); err != nil {
		t.Fatalf("valid metadata report rejected: %v", err)
	}
	report.Lineage = []LineageInput{{FromResourceKey: "public.users", ToResourceKey: "missing", Relationship: "derived_from"}}
	if !errors.Is(ValidateDiscoveryReport(report), ErrInvalidInput) {
		t.Fatal("lineage outside the discovered report must be rejected")
	}
	report.Lineage = nil
	report.Assets[0].Fields[0].DetectedCategories = []string{"unlisted-category"}
	if !errors.Is(ValidateDiscoveryReport(report), ErrInvalidInput) {
		t.Fatal("unknown classifications must be rejected")
	}
	report.Assets[0].Fields[0].DetectedCategories = nil
	report.Assets[0].Fields[0].DataType = "text person@example.test"
	if !errors.Is(ValidateDiscoveryReport(report), ErrInvalidInput) {
		t.Fatal("arbitrary field values must not be accepted as data types")
	}
}

func TestMetadataAndLocalSampleClassification(t *testing.T) {
	categories, sensitivity := ClassifyField(FieldMetadata{Name: "email_address", DataType: "varchar"})
	if len(categories) != 1 || categories[0] != "contact" || sensitivity != "personal" {
		t.Fatalf("email metadata classified unexpectedly: %v %s", categories, sensitivity)
	}
	categories, sensitivity = ClassifyField(FieldMetadata{Name: "face_template", DataType: "binary"})
	if len(categories) != 1 || categories[0] != "biometric" || sensitivity != "highly_sensitive" {
		t.Fatalf("biometric metadata classified unexpectedly: %v %s", categories, sensitivity)
	}
	categories = scanValueCategories("person@example.test")
	if len(categories) != 1 || categories[0] != "contact" {
		t.Fatalf("local email scan failed: %v", categories)
	}
	categories = scanValueCategories("202-55-0123")
	if len(categories) != 1 || categories[0] != "identity" {
		t.Fatalf("local identity scan failed: %v", categories)
	}
	if HighestSensitivity("sensitive", "personal") != "sensitive" {
		t.Fatal("asset sensitivity should never be lowered by an incremental scan")
	}
}

type testAdapter struct {
	connectorType ConnectorType
}

func (a testAdapter) Type() ConnectorType { return a.connectorType }
func (a testAdapter) Validate(context.Context, Connector, SecretResolver) error {
	return nil
}
func (a testAdapter) Discover(context.Context, Connector, SecretResolver) (DiscoveryReport, error) {
	return DiscoveryReport{Assets: []DiscoveredAsset{}}, nil
}

func TestAdapterRegistryRejectsDuplicatesAndUnknownTypes(t *testing.T) {
	registry := NewAdapterRegistry()
	if err := registry.Register(testAdapter{connectorType: PostgreSQL}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(registry.Register(testAdapter{connectorType: PostgreSQL}), ErrConflict) {
		t.Fatal("duplicate connector adapters must be rejected")
	}
	if !errors.Is(registry.Register(testAdapter{connectorType: "unsupported"}), ErrInvalidInput) {
		t.Fatal("unlisted connector types must not be registered")
	}
}

func TestDefaultSQLAdaptersAndIdentifierQuoting(t *testing.T) {
	registry := NewAdapterRegistry()
	if err := RegisterDefaultSQLAdapters(registry); err != nil {
		t.Fatal(err)
	}
	for _, connectorType := range []ConnectorType{PostgreSQL, MySQL} {
		if _, ok := registry.Lookup(connectorType); !ok {
			t.Errorf("default SQL adapter for %s is not registered", connectorType)
		}
	}
	postgres, err := NewSQLMetadataAdapter(PostgreSQL, &testSQLFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if got := postgres.quoteIdentifier(`column"name`); got != `"column""name"` {
		t.Fatalf("PostgreSQL identifier was not escaped: %s", got)
	}
	mysql, err := NewSQLMetadataAdapter(MySQL, &testSQLFactory{})
	if err != nil {
		t.Fatal(err)
	}
	if got := mysql.quoteIdentifier("column`name"); got != "`column``name`" {
		t.Fatalf("MySQL identifier was not escaped: %s", got)
	}
}

type testSQLFactory struct{}

func (*testSQLFactory) Open(context.Context, Connector, []byte) (*sql.DB, error) {
	return nil, errors.New("not used")
}

func TestAgentClientBlocksRedirectsThatCouldLeakItsBearerToken(t *testing.T) {
	redirectHits := 0
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirectHits++
	}))
	defer redirectTarget.Close()
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer agent-token" {
			t.Fatal("agent bearer token was not sent to its configured API")
		}
		http.Redirect(w, r, redirectTarget.URL, http.StatusFound)
	}))
	defer apiServer.Close()
	client, err := NewHTTPAgentClient(apiServer.URL, func(context.Context) (string, error) {
		return "agent-token", nil
	}, apiServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.ClaimDueRuns(context.Background(), "tenant-1", "org-1"); err == nil {
		t.Fatal("agent API redirects should not be followed")
	}
	if redirectHits != 0 {
		t.Fatal("agent bearer token must not be forwarded to a redirect target")
	}
	if _, err = NewHTTPAgentClient("http://api.example.test", func(context.Context) (string, error) {
		return "agent-token", nil
	}, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("non-loopback agent endpoints must use HTTPS")
	}
}

func TestDiscoveryMigrationHasRLSAndAppendOnlyAudit(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000024_enterprise_integrations.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, required := range []string{
		"data_discovery_integrations_due_idx",
		"data_discovery_runs_schedule_idempotency_idx",
		"data_discovery_audit_events",
		"FORCE ROW LEVEL SECURITY",
		"tenant_isolation_data_discovery_audit",
		"data_discovery_audit_append_only",
		"next_attempt_at",
		"lease_expires_at",
	} {
		if !strings.Contains(sql, required) {
			t.Errorf("integration migration missing %q", required)
		}
	}
}
