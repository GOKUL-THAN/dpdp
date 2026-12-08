package deletion

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/global-privacy-os/backend/internal/retention"
)

var (
	ErrNotFound     = errors.New("deletion record not found")
	ErrConflict     = errors.New("deletion workflow conflict")
	ErrInvalidInput = errors.New("invalid deletion input")

	connectorCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	identifierPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	secretRefPattern     = regexp.MustCompile(`^(secret|vault|aws-sm|azure-kv)://[A-Za-z0-9._:/-]{1,250}$`)
)

type ConnectorType string

const (
	PostgreSQL ConnectorType = "postgresql"
	MySQL      ConnectorType = "mysql"
	MongoDB    ConnectorType = "mongodb"
	AWSS3      ConnectorType = "aws_s3"
	AzureBlob  ConnectorType = "azure_blob"
	Custom     ConnectorType = "custom"
)

type Connector struct {
	ID              string                 `json:"id"`
	OrganisationID  string                 `json:"organisation_id"`
	AssetID         string                 `json:"asset_id"`
	ConnectorCode   string                 `json:"connector_code"`
	Name            string                 `json:"name"`
	Type            ConnectorType          `json:"connector_type"`
	SecretReference string                 `json:"secret_reference"`
	Configuration   map[string]interface{} `json:"configuration"`
	Active          bool                   `json:"active"`
	CreatedBy       string                 `json:"created_by,omitempty"`
	CreatedAt       time.Time              `json:"created_at"`
}

type ConnectorInput struct {
	OrganisationID  string                 `json:"organisation_id"`
	AssetID         string                 `json:"asset_id"`
	ConnectorCode   string                 `json:"connector_code"`
	Name            string                 `json:"name"`
	Type            ConnectorType          `json:"connector_type"`
	SecretReference string                 `json:"secret_reference"`
	Configuration   map[string]interface{} `json:"configuration"`
}

type ResourceReference struct {
	Schema       string                 `json:"schema,omitempty"`
	Table        string                 `json:"table,omitempty"`
	PrimaryKey   string                 `json:"primary_key,omitempty"`
	RecordID     string                 `json:"record_id,omitempty"`
	Database     string                 `json:"database,omitempty"`
	Collection   string                 `json:"collection,omitempty"`
	DocumentID   string                 `json:"document_id,omitempty"`
	Bucket       string                 `json:"bucket,omitempty"`
	Key          string                 `json:"key,omitempty"`
	VersionID    string                 `json:"version_id,omitempty"`
	Container    string                 `json:"container,omitempty"`
	BlobName     string                 `json:"blob_name,omitempty"`
	ProviderData map[string]interface{} `json:"provider_data,omitempty"`
}

type TargetInput struct {
	ConnectorID        string            `json:"connector_id"`
	LifecycleReference string            `json:"lifecycle_reference"`
	ResourceReference  ResourceReference `json:"resource_reference"`
	BackupReference    string            `json:"backup_reference,omitempty"`
	BackupExpiresAt    *time.Time        `json:"backup_expires_at,omitempty"`
}

type RequestInput struct {
	OrganisationID string        `json:"organisation_id"`
	LifecycleID    string        `json:"lifecycle_id"`
	Reason         string        `json:"reason"`
	Targets        []TargetInput `json:"targets"`
}

type Request struct {
	ID             string     `json:"id"`
	OrganisationID string     `json:"organisation_id"`
	LifecycleID    string     `json:"lifecycle_id"`
	Reason         string     `json:"reason"`
	Status         string     `json:"status"`
	RequestedBy    string     `json:"requested_by"`
	ReviewedBy     string     `json:"reviewed_by,omitempty"`
	ReviewDecision string     `json:"review_decision,omitempty"`
	ReviewedAt     *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	Targets        []Target   `json:"targets,omitempty"`
}

type Target struct {
	ID                 string            `json:"id"`
	ConnectorID        string            `json:"connector_id"`
	LifecycleReference string            `json:"lifecycle_reference"`
	ConnectorName      string            `json:"connector_name,omitempty"`
	ConnectorType      ConnectorType     `json:"connector_type,omitempty"`
	AssetID            string            `json:"asset_id,omitempty"`
	ResourceReference  ResourceReference `json:"resource_reference"`
	BackupReference    string            `json:"backup_reference,omitempty"`
	BackupExpiresAt    *time.Time        `json:"backup_expires_at,omitempty"`
}

type Approval struct {
	ID        string    `json:"id"`
	RequestID string    `json:"request_id"`
	Decision  string    `json:"decision"`
	Reviewer  string    `json:"reviewer"`
	Comments  string    `json:"comments,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Job struct {
	ID                  string    `json:"id"`
	RequestID           string    `json:"request_id"`
	TargetID            string    `json:"target_id"`
	Status              string    `json:"status"`
	AttemptCount        int       `json:"attempt_count"`
	MaxAttempts         int       `json:"max_attempts"`
	NextAttemptAt       time.Time `json:"next_attempt_at"`
	LastError           string    `json:"last_error,omitempty"`
	RetentionDecisionID string    `json:"retention_decision_id,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type Attempt struct {
	ID                  string                 `json:"id"`
	JobID               string                 `json:"job_id"`
	AttemptNumber       int                    `json:"attempt_number"`
	Outcome             string                 `json:"outcome"`
	RetentionDecisionID string                 `json:"retention_decision_id,omitempty"`
	EvidenceHash        string                 `json:"evidence_hash,omitempty"`
	Verification        map[string]interface{} `json:"verification,omitempty"`
	ErrorCode           string                 `json:"error_code,omitempty"`
	StartedAt           time.Time              `json:"started_at"`
	CompletedAt         *time.Time             `json:"completed_at,omitempty"`
}

type BackupExpiry struct {
	ID              string     `json:"id"`
	RequestID       string     `json:"request_id"`
	TargetID        string     `json:"target_id"`
	BackupReference string     `json:"backup_reference"`
	ExpiresAt       time.Time  `json:"expires_at"`
	Status          string     `json:"status"`
	LastCheckedAt   *time.Time `json:"last_checked_at,omitempty"`
}

type Certificate struct {
	ID          string                 `json:"id"`
	RequestID   string                 `json:"request_id"`
	Certificate map[string]interface{} `json:"certificate"`
	ContentHash string                 `json:"content_hash"`
	Signature   string                 `json:"signature,omitempty"`
	SignerID    string                 `json:"signer_id,omitempty"`
	IssuedAt    time.Time              `json:"issued_at"`
}

type Receipt struct {
	ProviderReference string                 `json:"provider_reference,omitempty"`
	Evidence          map[string]interface{} `json:"evidence,omitempty"`
}

type Verification struct {
	Absent   bool                   `json:"absent"`
	Evidence map[string]interface{} `json:"evidence,omitempty"`
}

type Provider interface {
	Delete(context.Context, Connector, ResourceReference, string) (Receipt, error)
	Verify(context.Context, Connector, ResourceReference, Receipt) (Verification, error)
	Reconcile(context.Context, Connector, ResourceReference, string) (Receipt, bool, error)
}

type ProviderRegistry interface {
	Provider(Connector) (Provider, bool)
}

type RetentionTransactionEvaluator interface {
	EvaluateTx(context.Context, pgx.Tx, string, string, retention.EvaluationInput) (retention.Evaluation, error)
}

type Store interface {
	CreateConnector(context.Context, string, string, ConnectorInput) (Connector, error)
	ListConnectors(context.Context, string, string) ([]Connector, error)
	SetConnectorActive(context.Context, string, string, string, bool) (Connector, error)
	CreateRequest(context.Context, string, string, RequestInput) (Request, error)
	ListRequests(context.Context, string, string) ([]Request, error)
	ReviewRequest(context.Context, string, string, string, string, string) (Request, error)
	ListJobs(context.Context, string, string) ([]Job, error)
	NextRunnableJob(context.Context, string, string) (Job, error)
	ListAttempts(context.Context, string, string) ([]Attempt, error)
	ListBackups(context.Context, string, string) ([]BackupExpiry, error)
	MarkBackupExpiries(context.Context, string, string, string) ([]BackupExpiry, error)
	GetCertificate(context.Context, string, string) (Certificate, error)
	ListHistory(context.Context, string, string, string) ([]map[string]interface{}, error)
	ProcessJob(context.Context, string, string, string, RetentionTransactionEvaluator, ProviderRegistry, CertificateSigner) (Job, error)
}

type CertificateSigner interface {
	Sign([]byte) (string, []byte, error)
}

func ValidateConnector(input ConnectorInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.AssetID) == "" ||
		!connectorCodePattern.MatchString(input.ConnectorCode) || strings.TrimSpace(input.Name) == "" ||
		len(input.Name) > 160 || !secretRefPattern.MatchString(input.SecretReference) {
		return invalidInput("organisation, asset, connector code, name, and a secret-manager reference are required")
	}
	switch input.Type {
	case PostgreSQL, MySQL:
		if !identifierPattern.MatchString(configString(input.Configuration, "tenant_column")) ||
			strings.TrimSpace(configString(input.Configuration, "tenant_value")) == "" ||
			!configListHas(input.Configuration, "allowed_tables", tablePattern) {
			return invalidInput("SQL connector requires a tenant scope column/value and explicit allowed schema.table list")
		}
	case MongoDB:
		if !identifierPattern.MatchString(configString(input.Configuration, "tenant_field")) ||
			strings.TrimSpace(configString(input.Configuration, "tenant_value")) == "" ||
			!configListHas(input.Configuration, "allowed_collections", collectionPattern) {
			return invalidInput("MongoDB connector requires a tenant scope field/value and explicit allowed database.collection list")
		}
	case AWSS3:
		if !safeBucketName.MatchString(configString(input.Configuration, "bucket")) ||
			strings.Contains(configString(input.Configuration, "bucket"), "..") ||
			len(configString(input.Configuration, "key_prefix")) > 1024 {
			return invalidInput("S3 connector requires an explicit bucket allowlist")
		}
	case AzureBlob:
		if !validAzureContainer(configString(input.Configuration, "container")) ||
			len(configString(input.Configuration, "blob_prefix")) > 1024 {
			return invalidInput("Azure Blob connector requires an explicit container allowlist")
		}
	case Custom:
	default:
		return invalidInput("unsupported connector type")
	}
	if len(input.Configuration) > 0 {
		if containsCredentialKey(input.Configuration) {
			return invalidInput("connector credentials must be stored in a secret manager, not configuration")
		}
	}
	return nil
}

func ValidateRequest(input RequestInput) error {
	if strings.TrimSpace(input.OrganisationID) == "" || strings.TrimSpace(input.LifecycleID) == "" ||
		strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 4000 ||
		len(input.Targets) == 0 || len(input.Targets) > 100 {
		return invalidInput("organisation, lifecycle, request reason, and between 1 and 100 deletion targets are required")
	}
	seen := map[string]struct{}{}
	for _, target := range input.Targets {
		if strings.TrimSpace(target.ConnectorID) == "" ||
			strings.TrimSpace(target.LifecycleReference) == "" ||
			len(target.LifecycleReference) > 255 {
			return invalidInput("each deletion target must identify a connector and match the lifecycle opaque reference")
		}
		if err := ValidateResource(target.ResourceReference); err != nil {
			return err
		}
		encoded, err := json.Marshal(target.ResourceReference)
		if err != nil {
			return invalidInput("resource reference must be valid JSON")
		}
		resourceHash := sha256.Sum256(encoded)
		targetKey := target.ConnectorID + ":" + target.LifecycleReference + ":" + hex.EncodeToString(resourceHash[:])
		if _, ok := seen[targetKey]; ok {
			return invalidInput("a deletion target may appear only once per connector and resource")
		}
		seen[targetKey] = struct{}{}
		if target.BackupExpiresAt != nil && target.BackupReference == "" {
			return invalidInput("backup expiry tracking requires an opaque backup reference")
		}
		if len(target.BackupReference) > 255 {
			return invalidInput("backup reference is too long")
		}
	}
	return nil
}

func ValidateResource(reference ResourceReference) error {
	require := func(values ...string) bool {
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return false
			}
		}
		return true
	}
	switch {
	case reference.Table != "" || reference.Schema != "" || reference.PrimaryKey != "" || reference.RecordID != "":
		if !require(reference.Schema, reference.Table, reference.PrimaryKey, reference.RecordID) ||
			!identifierPattern.MatchString(reference.Schema) || !identifierPattern.MatchString(reference.Table) ||
			!identifierPattern.MatchString(reference.PrimaryKey) || len(reference.RecordID) > 255 {
			return invalidInput("SQL deletion requires a schema, table, primary key, and one record ID")
		}
		if !onlyFields(reference, "schema", "table", "primary_key", "record_id") {
			return invalidInput("resource reference contains fields for multiple connector types")
		}
	case reference.Collection != "" || reference.DocumentID != "" || reference.Database != "":
		if !require(reference.Database, reference.Collection, reference.DocumentID) ||
			!identifierPattern.MatchString(reference.Database) || !identifierPattern.MatchString(reference.Collection) ||
			len(reference.DocumentID) > 255 || !onlyFields(reference, "database", "collection", "document_id") {
			return invalidInput("MongoDB deletion requires database, collection, and one document ID")
		}
	case reference.Bucket != "" || reference.Key != "":
		if !require(reference.Bucket, reference.Key, reference.VersionID) ||
			len(reference.Bucket) > 255 || len(reference.Key) > 1024 || len(reference.VersionID) > 1024 ||
			!onlyFields(reference, "bucket", "key", "version_id") {
			return invalidInput("S3 deletion requires an exact bucket, object key, and version ID")
		}
	case reference.Container != "" || reference.BlobName != "":
		if !require(reference.Container, reference.BlobName, reference.VersionID) ||
			len(reference.Container) > 255 || len(reference.BlobName) > 1024 || len(reference.VersionID) > 1024 ||
			!onlyFields(reference, "container", "blob_name", "version_id") {
			return invalidInput("Azure Blob deletion requires an exact container, blob name, and version ID")
		}
	case len(reference.ProviderData) > 0:
		if !onlyFields(reference, "provider_data") {
			return invalidInput("custom provider data cannot be combined with built-in resource fields")
		}
		encoded, err := json.Marshal(reference.ProviderData)
		if err != nil || len(encoded) > 16<<10 {
			return invalidInput("custom provider resource data must be valid JSON under 16 KiB")
		}
		if containsCredentialKey(reference.ProviderData) {
			return invalidInput("resource references cannot contain credentials")
		}
	default:
		return invalidInput("resource reference does not identify a supported exact resource")
	}
	return nil
}

func ValidateResourceForType(connectorType ConnectorType, reference ResourceReference) error {
	if err := ValidateResource(reference); err != nil {
		return err
	}
	switch connectorType {
	case PostgreSQL, MySQL:
		if reference.Table == "" {
			return invalidInput("SQL connector requires a SQL table resource reference")
		}
	case MongoDB:
		if reference.Collection == "" {
			return invalidInput("MongoDB connector requires a collection resource reference")
		}
	case AWSS3:
		if reference.Bucket == "" {
			return invalidInput("AWS S3 connector requires an exact bucket and object version")
		}
	case AzureBlob:
		if reference.Container == "" {
			return invalidInput("Azure Blob connector requires an exact container and blob version")
		}
	case Custom:
		if len(reference.ProviderData) == 0 {
			return invalidInput("custom connector requires provider-specific resource data")
		}
	default:
		return invalidInput("unsupported connector type")
	}
	return nil
}

func ValidateResourceForLifecycle(connectorType ConnectorType, reference ResourceReference, lifecycleReference string) error {
	if err := ValidateResourceForType(connectorType, reference); err != nil {
		return err
	}
	if strings.TrimSpace(lifecycleReference) == "" {
		return invalidInput("deletion target must be associated with a retention lifecycle record")
	}
	if connectorType == Custom {
		value, ok := reference.ProviderData["record_reference"].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return invalidInput("custom provider resource data must include its exact connector-specific record_reference")
		}
	}
	return nil
}

func onlyFields(reference ResourceReference, allowed ...string) bool {
	encoded, err := json.Marshal(reference)
	if err != nil {
		return false
	}
	var fields map[string]interface{}
	if err = json.Unmarshal(encoded, &fields); err != nil {
		return false
	}
	allowedFields := make(map[string]struct{}, len(allowed))
	for _, field := range allowed {
		allowedFields[field] = struct{}{}
	}
	for field, value := range fields {
		if _, ok := allowedFields[field]; !ok && value != nil && value != "" {
			return false
		}
	}
	return true
}

func DecodeResourceReference(raw json.RawMessage) (ResourceReference, error) {
	var reference ResourceReference
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&reference); err != nil {
		return ResourceReference{}, invalidInput("invalid connector resource reference")
	}
	if err := ValidateResource(reference); err != nil {
		return ResourceReference{}, err
	}
	return reference, nil
}

func ValidateSecretReference(reference string) error {
	parsed, err := url.Parse(reference)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || !secretRefPattern.MatchString(reference) {
		return fmt.Errorf("%w: invalid secret manager reference", ErrInvalidInput)
	}
	return nil
}

func invalidInput(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, message)
}

var (
	tablePattern      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}\.[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	collectionPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}\.[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	containerPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
)

func configString(configuration map[string]interface{}, key string) string {
	value, _ := configuration[key].(string)
	return value
}

func validAzureContainer(container string) bool {
	return containerPattern.MatchString(container) && !strings.Contains(container, "--")
}

func configListHas(configuration map[string]interface{}, key string, pattern *regexp.Regexp) bool {
	values, ok := configuration[key].([]interface{})
	if !ok {
		return false
	}
	for _, value := range values {
		item, ok := value.(string)
		if ok && pattern.MatchString(item) {
			return true
		}
	}
	return false
}

func containsCredentialKey(value interface{}) bool {
	secretWords := []string{"password", "secret", "token", "credential", "private_key", "access_key"}
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, nested := range typed {
			lower := strings.ToLower(key)
			for _, word := range secretWords {
				if strings.Contains(lower, word) {
					return true
				}
			}
			if containsCredentialKey(nested) {
				return true
			}
		}
	case []interface{}:
		for _, nested := range typed {
			if containsCredentialKey(nested) {
				return true
			}
		}
	}
	return false
}
