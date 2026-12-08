package integrations

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type ConnectorType string

const (
	PostgreSQL   ConnectorType = "postgresql"
	MySQL        ConnectorType = "mysql"
	MongoDB      ConnectorType = "mongodb"
	AWS          ConnectorType = "aws"
	Azure        ConnectorType = "azure"
	GoogleCloud  ConnectorType = "google_cloud"
	Salesforce   ConnectorType = "salesforce"
	Microsoft365 ConnectorType = "microsoft_365"
	SAP          ConnectorType = "sap"
	Snowflake    ConnectorType = "snowflake"
	RESTAPI      ConnectorType = "rest_api"
	Webhook      ConnectorType = "webhook"
)

var (
	ErrInvalidInput       = errors.New("invalid integration input")
	ErrNotFound           = errors.New("integration resource not found")
	ErrConflict           = errors.New("integration workflow conflict")
	ErrAdapterUnavailable = errors.New("connector adapter is not registered")

	secretReferencePattern = regexp.MustCompile(`^(secret|vault|aws-sm|azure-kv|gcp-sm)://[A-Za-z0-9._:/-]{1,250}$`)
	resourceKeyPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,239}$`)
	dataTypePattern        = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_ ]{0,63}(?:\([0-9 ,]+\))?(?:\[\])?$`)
)

var supportedConnectorTypes = []ConnectorType{
	PostgreSQL, MySQL, MongoDB, AWS, Azure, GoogleCloud, Salesforce,
	Microsoft365, SAP, Snowflake, RESTAPI, Webhook,
}

func ConnectorTypes() []ConnectorType {
	return append([]ConnectorType(nil), supportedConnectorTypes...)
}

func (t ConnectorType) Valid() bool {
	for _, supported := range supportedConnectorTypes {
		if t == supported {
			return true
		}
	}
	return false
}

type ConnectorInput struct {
	OrganisationID          string                 `json:"organisation_id"`
	Name                    string                 `json:"name"`
	Type                    ConnectorType          `json:"connector_type"`
	SourceSystem            string                 `json:"source_system"`
	Configuration           map[string]interface{} `json:"configuration"`
	CredentialReference     string                 `json:"credential_reference"`
	AgentSubjects           []string               `json:"agent_subjects"`
	Permissions             []string               `json:"permissions"`
	ScheduleIntervalSeconds int                    `json:"schedule_interval_seconds"`
	MaxAttempts             int                    `json:"max_attempts"`
}

type Connector struct {
	ID                      string                 `json:"id"`
	OrganisationID          string                 `json:"organisation_id"`
	Name                    string                 `json:"name"`
	Type                    ConnectorType          `json:"connector_type"`
	SourceSystem            string                 `json:"source_system"`
	Configuration           map[string]interface{} `json:"configuration"`
	CredentialReference     string                 `json:"-"`
	AgentSubjects           []string               `json:"agent_subjects"`
	Permissions             []string               `json:"permissions"`
	ScheduleIntervalSeconds int                    `json:"schedule_interval_seconds"`
	MaxAttempts             int                    `json:"max_attempts"`
	Enabled                 bool                   `json:"enabled"`
	NextRunAt               time.Time              `json:"next_run_at"`
	LastRunAt               *time.Time             `json:"last_run_at,omitempty"`
	LastHealthStatus        string                 `json:"last_health_status"`
	LastErrorCode           string                 `json:"last_error_code,omitempty"`
	CreatedBy               string                 `json:"created_by,omitempty"`
	CreatedAt               time.Time              `json:"created_at"`
}

type ConnectorUpdate struct {
	OrganisationID          string `json:"organisation_id"`
	ConnectorID             string `json:"connector_id"`
	Enabled                 *bool  `json:"enabled,omitempty"`
	ScheduleIntervalSeconds *int   `json:"schedule_interval_seconds,omitempty"`
}

type ClaimedRun struct {
	ID                  string                 `json:"id"`
	ConnectorID         string                 `json:"connector_id"`
	OrganisationID      string                 `json:"organisation_id"`
	AttemptCount        int                    `json:"attempt_count"`
	MaxAttempts         int                    `json:"max_attempts"`
	LeaseExpiresAt      time.Time              `json:"lease_expires_at"`
	IdempotencyKey      string                 `json:"idempotency_key"`
	ConnectorType       ConnectorType          `json:"connector_type"`
	SourceSystem        string                 `json:"source_system"`
	Configuration       map[string]interface{} `json:"configuration"`
	CredentialReference string                 `json:"credential_reference"`
	Permissions         []string               `json:"permissions"`
}

type FieldMetadata struct {
	Name               string   `json:"name"`
	DataType           string   `json:"data_type"`
	Nullable           bool     `json:"nullable"`
	DetectedCategories []string `json:"detected_categories,omitempty"`
}

type DiscoveredAsset struct {
	ResourceKey   string          `json:"resource_key"`
	Name          string          `json:"name"`
	AssetType     string          `json:"asset_type"`
	StorageRegion string          `json:"storage_region,omitempty"`
	RecordCount   *int64          `json:"record_count,omitempty"`
	Fields        []FieldMetadata `json:"fields"`
}

type LineageInput struct {
	FromResourceKey string `json:"from_resource_key"`
	ToResourceKey   string `json:"to_resource_key"`
	Relationship    string `json:"relationship"`
}

type DiscoveryReport struct {
	IdempotencyKey string            `json:"idempotency_key"`
	Assets         []DiscoveredAsset `json:"assets"`
	Lineage        []LineageInput    `json:"lineage,omitempty"`
}

type Run struct {
	ID             string                 `json:"id"`
	ConnectorID    string                 `json:"connector_id"`
	OrganisationID string                 `json:"organisation_id"`
	Status         string                 `json:"status"`
	AttemptCount   int                    `json:"attempt_count"`
	MaxAttempts    int                    `json:"max_attempts"`
	Discovered     int                    `json:"discovered_count"`
	Created        int                    `json:"created_count"`
	Updated        int                    `json:"updated_count"`
	ErrorCode      string                 `json:"error_code,omitempty"`
	Summary        map[string]interface{} `json:"summary"`
	ScheduledFor   time.Time              `json:"scheduled_for"`
	StartedAt      *time.Time             `json:"started_at,omitempty"`
	CompletedAt    *time.Time             `json:"completed_at,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
}

type AuditEvent struct {
	ID             string                 `json:"id"`
	OrganisationID string                 `json:"organisation_id"`
	ConnectorID    string                 `json:"connector_id,omitempty"`
	EventType      string                 `json:"event_type"`
	ActorSubject   string                 `json:"actor_subject"`
	Details        map[string]interface{} `json:"details"`
	CreatedAt      time.Time              `json:"created_at"`
}

type HealthResult struct {
	Status    string `json:"status"`
	ErrorCode string `json:"error_code,omitempty"`
}

type Adapter interface {
	Type() ConnectorType
	Validate(context.Context, Connector, SecretResolver) error
	Discover(context.Context, Connector, SecretResolver) (DiscoveryReport, error)
}

type SecretResolver interface {
	Resolve(context.Context, string) ([]byte, error)
}

type Store interface {
	CreateConnector(context.Context, string, string, ConnectorInput) (Connector, error)
	ListConnectors(context.Context, string, string) ([]Connector, error)
	UpdateConnector(context.Context, string, string, ConnectorUpdate) (Connector, error)
	ClaimDueRuns(context.Context, string, string, string, int) ([]ClaimedRun, error)
	CompleteRun(context.Context, string, string, string, string, DiscoveryReport) (Run, error)
	FailRun(context.Context, string, string, string, string, string) (Run, error)
	ListRuns(context.Context, string, string, string, int) ([]Run, error)
	ListAudit(context.Context, string, string, string, int) ([]AuditEvent, error)
}

func ValidateConnectorInput(input ConnectorInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" ||
		strings.TrimSpace(input.Name) == "" || len([]rune(input.Name)) > 160 ||
		strings.TrimSpace(input.SourceSystem) == "" || len([]rune(input.SourceSystem)) > 120 ||
		containsControl(input.Name) || containsControl(input.SourceSystem) ||
		looksLikeSecret(input.Name) || looksLikeSecret(input.SourceSystem) ||
		!input.Type.Valid() || !secretReferencePattern.MatchString(input.CredentialReference) ||
		input.ScheduleIntervalSeconds < 300 || input.ScheduleIntervalSeconds > 2592000 ||
		input.MaxAttempts < 1 || input.MaxAttempts > 10 ||
		len(input.AgentSubjects) == 0 || len(input.AgentSubjects) > 20 {
		return ErrInvalidInput
	}
	seenSubjects := map[string]bool{}
	for _, subject := range input.AgentSubjects {
		if strings.TrimSpace(subject) == "" || len(subject) > 200 ||
			strings.TrimSpace(subject) != subject || containsControl(subject) || seenSubjects[subject] {
			return ErrInvalidInput
		}
		seenSubjects[subject] = true
	}
	if len(input.Permissions) == 0 || len(input.Permissions) > 10 {
		return ErrInvalidInput
	}
	seenPermissions := map[string]bool{}
	for _, permission := range input.Permissions {
		if permission != "read_metadata" && permission != "read_schema" && permission != "scan_locally" {
			return ErrInvalidInput
		}
		if seenPermissions[permission] {
			return ErrInvalidInput
		}
		seenPermissions[permission] = true
	}
	if !seenPermissions["read_metadata"] {
		return ErrInvalidInput
	}
	if input.Type == PostgreSQL || input.Type == MySQL || input.Type == Snowflake {
		if !seenPermissions["read_schema"] {
			return ErrInvalidInput
		}
		if _, err := configuredSQLTables(input.Configuration); err != nil {
			return err
		}
	}
	if err := validateSafeConfiguration(input.Configuration, 0); err != nil {
		return err
	}
	return nil
}

func looksLikeSecret(value string) bool {
	lower := strings.ToLower(value)
	if strings.Contains(lower, "://") {
		return true
	}
	for _, marker := range []string{"password=", "token=", "secret=", "bearer ", "basic "} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func validateSafeConfiguration(configuration map[string]interface{}, depth int) error {
	if depth > 4 || len(configuration) > 64 {
		return ErrInvalidInput
	}
	for key, value := range configuration {
		normalisedKey := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", ""), "_", ""))
		for _, forbidden := range []string{
			"password", "secret", "token", "apikey", "authorization", "credential",
			"dsn", "connectionstring", "privatekey", "authheader",
		} {
			if strings.Contains(normalisedKey, forbidden) {
				return ErrInvalidInput
			}
		}
		switch typed := value.(type) {
		case string:
			if len(typed) > 1000 || containsControl(typed) {
				return ErrInvalidInput
			}
			valueLower := strings.ToLower(typed)
			for _, secretMarker := range []string{"bearer ", "basic ", "password=", "token=", "secret="} {
				if strings.Contains(valueLower, secretMarker) {
					return ErrInvalidInput
				}
			}
			if strings.Contains(strings.ToLower(key), "url") {
				if err := validateEndpoint(typed); err != nil {
					return err
				}
			}
		case float64, bool, nil:
		case []interface{}:
			if len(typed) > 200 {
				return ErrInvalidInput
			}
			for _, item := range typed {
				switch nested := item.(type) {
				case string:
					if len(nested) > 240 || containsControl(nested) {
						return ErrInvalidInput
					}
				case map[string]interface{}:
					if err := validateSafeConfiguration(nested, depth+1); err != nil {
						return err
					}
				case float64, bool, nil:
				default:
					return ErrInvalidInput
				}
			}
		case map[string]interface{}:
			if err := validateSafeConfiguration(typed, depth+1); err != nil {
				return err
			}
		default:
			return ErrInvalidInput
		}
	}
	return nil
}

func validateEndpoint(value string) error {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" ||
		parsed.Scheme != "https" && parsed.Scheme != "http" {
		return ErrInvalidInput
	}
	if parsed.Scheme != "https" {
		host := strings.ToLower(parsed.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return ErrInvalidInput
		}
	}
	return nil
}

func ValidateDiscoveryReport(report DiscoveryReport) error {
	if len(report.IdempotencyKey) < 16 || len(report.IdempotencyKey) > 128 ||
		len(report.Assets) > 1000 || len(report.Lineage) > 5000 {
		return ErrInvalidInput
	}
	assetKeys := make(map[string]bool, len(report.Assets))
	for _, asset := range report.Assets {
		if !resourceKeyPattern.MatchString(asset.ResourceKey) ||
			strings.TrimSpace(asset.Name) == "" || len([]rune(asset.Name)) > 240 ||
			(asset.AssetType != "database" && asset.AssetType != "schema" &&
				asset.AssetType != "table" && asset.AssetType != "collection" &&
				asset.AssetType != "bucket" && asset.AssetType != "object" &&
				asset.AssetType != "dataset" && asset.AssetType != "api" &&
				asset.AssetType != "site" && asset.AssetType != "workspace" &&
				asset.AssetType != "application" && asset.AssetType != "webhook") ||
			len(asset.Fields) > 2000 || asset.RecordCount != nil && *asset.RecordCount < 0 ||
			len(asset.StorageRegion) > 100 || containsControl(asset.Name) ||
			containsControl(asset.StorageRegion) {
			return ErrInvalidInput
		}
		if assetKeys[asset.ResourceKey] {
			return ErrInvalidInput
		}
		assetKeys[asset.ResourceKey] = true
		fieldNames := make(map[string]bool, len(asset.Fields))
		for _, field := range asset.Fields {
			if strings.TrimSpace(field.Name) == "" || len([]rune(field.Name)) > 200 ||
				strings.TrimSpace(field.DataType) != field.DataType ||
				!dataTypePattern.MatchString(field.DataType) || len([]rune(field.DataType)) > 100 ||
				containsControl(field.Name) || containsControl(field.DataType) || fieldNames[field.Name] {
				return ErrInvalidInput
			}
			seenCategories := map[string]bool{}
			for _, category := range field.DetectedCategories {
				if !validCategories[category] || seenCategories[category] {
					return ErrInvalidInput
				}
				seenCategories[category] = true
			}
			fieldNames[field.Name] = true
		}
	}
	for _, edge := range report.Lineage {
		if !assetKeys[edge.FromResourceKey] || !assetKeys[edge.ToResourceKey] ||
			edge.FromResourceKey == edge.ToResourceKey ||
			edge.Relationship != "derived_from" && edge.Relationship != "replicated_to" &&
				edge.Relationship != "transformed_to" && edge.Relationship != "synchronized_to" {
			return ErrInvalidInput
		}
	}
	return nil
}

func containsControl(value string) bool {
	for _, character := range value {
		if unicode.IsControl(character) {
			return true
		}
	}
	return false
}
