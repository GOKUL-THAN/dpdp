package deletion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

var safeBucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

type Registry struct {
	mu                 sync.RWMutex
	providers          map[ConnectorType]Provider
	connectorProviders map[string]Provider
}

func NewRegistry() *Registry {
	return &Registry{
		providers:          make(map[ConnectorType]Provider),
		connectorProviders: make(map[string]Provider),
	}
}

func (r *Registry) Register(connectorType ConnectorType, provider Provider) error {
	if connectorType == "" || provider == nil {
		return invalidInput("connector type and provider are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.providers == nil {
		r.providers = make(map[ConnectorType]Provider)
	}
	if _, exists := r.providers[connectorType]; exists {
		return fmt.Errorf("%w: provider already registered for %s", ErrConflict, connectorType)
	}
	r.providers[connectorType] = provider
	return nil
}

func (r *Registry) RegisterConnector(connectorID string, provider Provider) error {
	if strings.TrimSpace(connectorID) == "" || provider == nil {
		return invalidInput("connector ID and provider are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.connectorProviders == nil {
		r.connectorProviders = make(map[string]Provider)
	}
	if _, exists := r.connectorProviders[connectorID]; exists {
		return fmt.Errorf("%w: provider already registered for connector", ErrConflict)
	}
	r.connectorProviders[connectorID] = provider
	return nil
}

func (r *Registry) Provider(connector Connector) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if provider, ok := r.connectorProviders[connector.ID]; ok {
		return provider, true
	}
	provider, ok := r.providers[connector.Type]
	return provider, ok
}

type SQLAdapter struct {
	Database *sql.DB
	Dialect  ConnectorType
}

func NewPostgreSQLAdapter(database *sql.DB) *SQLAdapter {
	return &SQLAdapter{Database: database, Dialect: PostgreSQL}
}

func NewMySQLAdapter(database *sql.DB) *SQLAdapter {
	return &SQLAdapter{Database: database, Dialect: MySQL}
}

func (a *SQLAdapter) Delete(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, error) {
	if !connector.Active || a.Database == nil || (a.Dialect != PostgreSQL && a.Dialect != MySQL) ||
		connector.Type != a.Dialect {
		return Receipt{}, errors.New("SQL connector is not configured")
	}
	if err := ValidateResourceForType(a.Dialect, ref); err != nil {
		return Receipt{}, err
	}
	if err := validateSQLConnectorScope(connector, ref); err != nil {
		return Receipt{}, err
	}
	if err := a.assertSingleColumnPrimaryKey(ctx, ref); err != nil {
		return Receipt{}, err
	}
	if err := a.assertScopeColumn(ctx, ref, configString(connector.Configuration, "tenant_column")); err != nil {
		return Receipt{}, err
	}
	table, err := a.qualifiedTable(ref.Schema, ref.Table)
	if err != nil {
		return Receipt{}, err
	}
	scopeColumn := configString(connector.Configuration, "tenant_column")
	scopeValue := configString(connector.Configuration, "tenant_value")
	// #nosec G201 -- all identifiers are validated and quoted; values use bind parameters.
	query := fmt.Sprintf("DELETE FROM %s WHERE %s = %s AND %s = %s", table,
		a.quoteIdentifier(ref.PrimaryKey), a.placeholder(),
		a.quoteIdentifier(scopeColumn), a.secondPlaceholder())
	result, err := a.Database.ExecContext(ctx, query, ref.RecordID, scopeValue)
	if err != nil {
		return Receipt{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Receipt{}, err
	}
	if affected > 1 {
		return Receipt{}, errors.New("primary key delete affected multiple rows; connector reported an invariant violation")
	}
	return Receipt{Evidence: map[string]interface{}{"rows_affected": affected}}, nil
}

func (a *SQLAdapter) Verify(ctx context.Context, connector Connector, ref ResourceReference, _ Receipt) (Verification, error) {
	if !connector.Active || a.Database == nil || (a.Dialect != PostgreSQL && a.Dialect != MySQL) ||
		connector.Type != a.Dialect {
		return Verification{}, errors.New("SQL connector is not configured")
	}
	if err := ValidateResourceForType(a.Dialect, ref); err != nil {
		return Verification{}, err
	}
	if err := validateSQLConnectorScope(connector, ref); err != nil {
		return Verification{}, err
	}
	if err := a.assertSingleColumnPrimaryKey(ctx, ref); err != nil {
		return Verification{}, err
	}
	if err := a.assertScopeColumn(ctx, ref, configString(connector.Configuration, "tenant_column")); err != nil {
		return Verification{}, err
	}
	table, err := a.qualifiedTable(ref.Schema, ref.Table)
	if err != nil {
		return Verification{}, err
	}
	// #nosec G201 -- all identifiers are validated and quoted; values use bind parameters.
	query := fmt.Sprintf("SELECT 1 FROM %s WHERE %s = %s AND %s = %s LIMIT 1", table,
		a.quoteIdentifier(ref.PrimaryKey), a.placeholder(),
		a.quoteIdentifier(configString(connector.Configuration, "tenant_column")), a.secondPlaceholder())
	var found int
	err = a.Database.QueryRowContext(ctx, query, ref.RecordID,
		configString(connector.Configuration, "tenant_value")).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return Verification{Absent: true, Evidence: map[string]interface{}{"record_absent": true}}, nil
	}
	if err != nil {
		return Verification{}, err
	}
	return Verification{Absent: false, Evidence: map[string]interface{}{"record_absent": false}}, nil
}

func (a *SQLAdapter) assertSingleColumnPrimaryKey(ctx context.Context, ref ResourceReference) error {
	var columnCount int
	var primaryKeyColumn string
	query := `SELECT COUNT(*),COALESCE(MAX(kcu.column_name),'')
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON tc.constraint_catalog=kcu.constraint_catalog
		 AND tc.constraint_schema=kcu.constraint_schema
		 AND tc.constraint_name=kcu.constraint_name
		 AND tc.table_name=kcu.table_name
		WHERE tc.constraint_type='PRIMARY KEY' AND tc.table_schema=$1 AND tc.table_name=$2`
	if a.Dialect == MySQL {
		query = `SELECT COUNT(*),COALESCE(MAX(kcu.column_name),'')
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
			  ON tc.constraint_schema=kcu.constraint_schema
			 AND tc.constraint_name=kcu.constraint_name
			 AND tc.table_name=kcu.table_name
			WHERE tc.constraint_type='PRIMARY KEY' AND tc.table_schema=? AND tc.table_name=?`
	}
	if err := a.Database.QueryRowContext(ctx, query, ref.Schema, ref.Table).Scan(&columnCount, &primaryKeyColumn); err != nil {
		return err
	}
	if columnCount != 1 || primaryKeyColumn != ref.PrimaryKey {
		return errors.New("deletion requires an exact single-column primary key; no delete was issued")
	}
	return nil
}

func (a *SQLAdapter) assertScopeColumn(ctx context.Context, ref ResourceReference, scopeColumn string) error {
	query := `SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema=$1 AND table_name=$2 AND column_name=$3`
	if a.Dialect == MySQL {
		query = `SELECT COUNT(*) FROM information_schema.columns
			WHERE table_schema=? AND table_name=? AND column_name=?`
	}
	var count int
	if err := a.Database.QueryRowContext(ctx, query, ref.Schema, ref.Table, scopeColumn).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return errors.New("configured tenant scope column does not exist; no deletion was issued")
	}
	return nil
}

func (a *SQLAdapter) Reconcile(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, bool, error) {
	verification, err := a.Verify(ctx, connector, ref, Receipt{})
	return Receipt{Evidence: verification.Evidence}, err == nil && verification.Absent, err
}

func (a *SQLAdapter) quoteIdentifier(identifier string) string {
	if a.Dialect == MySQL {
		return "`" + identifier + "`"
	}
	return `"` + identifier + `"`
}

func (a *SQLAdapter) placeholder() string {
	if a.Dialect == MySQL {
		return "?"
	}
	return "$1"
}

func (a *SQLAdapter) secondPlaceholder() string {
	if a.Dialect == MySQL {
		return "?"
	}
	return "$2"
}

func (a *SQLAdapter) qualifiedTable(schema, table string) (string, error) {
	if !identifierPattern.MatchString(schema) || !identifierPattern.MatchString(table) {
		return "", invalidInput("SQL schema and table identifiers must use a conservative identifier format")
	}
	return a.quoteIdentifier(schema) + "." + a.quoteIdentifier(table), nil
}

func validateSQLConnectorScope(connector Connector, ref ResourceReference) error {
	if !configListContains(connector.Configuration, "allowed_tables", ref.Schema+"."+ref.Table) ||
		!identifierPattern.MatchString(configString(connector.Configuration, "tenant_column")) ||
		strings.TrimSpace(configString(connector.Configuration, "tenant_value")) == "" {
		return invalidInput("SQL resource is not allowlisted or has no configured tenant partition")
	}
	return nil
}

func configListContains(configuration map[string]interface{}, key, value string) bool {
	values, ok := configuration[key].([]interface{})
	if !ok {
		return false
	}
	for _, item := range values {
		if text, ok := item.(string); ok && text == value {
			return true
		}
	}
	return false
}

type MongoClient interface {
	DeleteOne(context.Context, string, string, string, string, string) (bool, error)
	Exists(context.Context, string, string, string, string, string) (bool, error)
}

type MongoAdapter struct {
	Client MongoClient
}

func (a *MongoAdapter) Delete(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, error) {
	if !connector.Active || a.Client == nil || connector.Type != MongoDB {
		return Receipt{}, errors.New("MongoDB connector is not configured")
	}
	if err := ValidateResourceForType(MongoDB, ref); err != nil {
		return Receipt{}, err
	}
	if err := validateMongoConnectorScope(connector, ref); err != nil {
		return Receipt{}, err
	}
	deleted, err := a.Client.DeleteOne(ctx, ref.Database, ref.Collection, ref.DocumentID,
		configString(connector.Configuration, "tenant_field"), configString(connector.Configuration, "tenant_value"))
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{Evidence: map[string]interface{}{"document_deleted": deleted}}, nil
}

func (a *MongoAdapter) Verify(ctx context.Context, connector Connector, ref ResourceReference, _ Receipt) (Verification, error) {
	if !connector.Active || a.Client == nil || connector.Type != MongoDB {
		return Verification{}, errors.New("MongoDB connector is not configured")
	}
	if err := ValidateResourceForType(MongoDB, ref); err != nil {
		return Verification{}, err
	}
	if err := validateMongoConnectorScope(connector, ref); err != nil {
		return Verification{}, err
	}
	exists, err := a.Client.Exists(ctx, ref.Database, ref.Collection, ref.DocumentID,
		configString(connector.Configuration, "tenant_field"), configString(connector.Configuration, "tenant_value"))
	if err != nil {
		return Verification{}, err
	}
	return Verification{Absent: !exists, Evidence: map[string]interface{}{"document_absent": !exists}}, nil
}

func validateMongoConnectorScope(connector Connector, ref ResourceReference) error {
	if !configListContains(connector.Configuration, "allowed_collections", ref.Database+"."+ref.Collection) ||
		!identifierPattern.MatchString(configString(connector.Configuration, "tenant_field")) ||
		strings.TrimSpace(configString(connector.Configuration, "tenant_value")) == "" {
		return invalidInput("MongoDB resource is not allowlisted or has no configured tenant partition")
	}
	return nil
}

func (a *MongoAdapter) Reconcile(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, bool, error) {
	verification, err := a.Verify(ctx, connector, ref, Receipt{})
	return Receipt{Evidence: verification.Evidence}, err == nil && verification.Absent, err
}

type S3Client interface {
	DeleteObjectVersion(context.Context, string, string, string) error
	ObjectVersionExists(context.Context, string, string, string) (bool, error)
}

type S3Adapter struct {
	Client S3Client
}

func (a *S3Adapter) Delete(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, error) {
	if !connector.Active || a.Client == nil || connector.Type != AWSS3 {
		return Receipt{}, errors.New("AWS S3 connector is not configured")
	}
	if err := ValidateResourceForType(AWSS3, ref); err != nil {
		return Receipt{}, err
	}
	if !safeBucketName.MatchString(ref.Bucket) || strings.Contains(ref.Bucket, "..") {
		return Receipt{}, invalidInput("invalid S3 bucket identifier")
	}
	if configString(connector.Configuration, "bucket") != ref.Bucket ||
		!withinPrefix(ref.Key, configString(connector.Configuration, "key_prefix")) {
		return Receipt{}, invalidInput("S3 object is outside the configured bucket or prefix scope")
	}
	if err := a.Client.DeleteObjectVersion(ctx, ref.Bucket, ref.Key, ref.VersionID); err != nil {
		return Receipt{}, err
	}
	return Receipt{Evidence: map[string]interface{}{"version_delete_requested": true}}, nil
}

func (a *S3Adapter) Verify(ctx context.Context, connector Connector, ref ResourceReference, _ Receipt) (Verification, error) {
	if !connector.Active || a.Client == nil || connector.Type != AWSS3 {
		return Verification{}, errors.New("AWS S3 connector is not configured")
	}
	if err := ValidateResourceForType(AWSS3, ref); err != nil {
		return Verification{}, err
	}
	if configString(connector.Configuration, "bucket") != ref.Bucket ||
		!withinPrefix(ref.Key, configString(connector.Configuration, "key_prefix")) {
		return Verification{}, invalidInput("S3 object is outside the configured bucket or prefix scope")
	}
	exists, err := a.Client.ObjectVersionExists(ctx, ref.Bucket, ref.Key, ref.VersionID)
	if err != nil {
		return Verification{}, err
	}
	return Verification{Absent: !exists, Evidence: map[string]interface{}{"object_version_absent": !exists}}, nil
}

func (a *S3Adapter) Reconcile(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, bool, error) {
	verification, err := a.Verify(ctx, connector, ref, Receipt{})
	return Receipt{Evidence: verification.Evidence}, err == nil && verification.Absent, err
}

type AzureBlobClient interface {
	DeleteBlobVersion(context.Context, string, string, string) error
	BlobVersionExists(context.Context, string, string, string) (bool, error)
}

type AzureBlobAdapter struct {
	Client AzureBlobClient
}

func (a *AzureBlobAdapter) Delete(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, error) {
	if !connector.Active || a.Client == nil || connector.Type != AzureBlob {
		return Receipt{}, errors.New("Azure Blob connector is not configured")
	}
	if err := ValidateResourceForType(AzureBlob, ref); err != nil {
		return Receipt{}, err
	}
	if !validAzureContainer(ref.Container) ||
		configString(connector.Configuration, "container") != ref.Container ||
		!withinPrefix(ref.BlobName, configString(connector.Configuration, "blob_prefix")) {
		return Receipt{}, invalidInput("Azure Blob is outside the configured container or prefix scope")
	}
	if err := a.Client.DeleteBlobVersion(ctx, ref.Container, ref.BlobName, ref.VersionID); err != nil {
		return Receipt{}, err
	}
	return Receipt{Evidence: map[string]interface{}{"version_delete_requested": true}}, nil
}

func (a *AzureBlobAdapter) Verify(ctx context.Context, connector Connector, ref ResourceReference, _ Receipt) (Verification, error) {
	if !connector.Active || a.Client == nil || connector.Type != AzureBlob {
		return Verification{}, errors.New("Azure Blob connector is not configured")
	}
	if err := ValidateResourceForType(AzureBlob, ref); err != nil {
		return Verification{}, err
	}
	if !validAzureContainer(ref.Container) ||
		configString(connector.Configuration, "container") != ref.Container ||
		!withinPrefix(ref.BlobName, configString(connector.Configuration, "blob_prefix")) {
		return Verification{}, invalidInput("Azure Blob is outside the configured container or prefix scope")
	}
	exists, err := a.Client.BlobVersionExists(ctx, ref.Container, ref.BlobName, ref.VersionID)
	if err != nil {
		return Verification{}, err
	}
	return Verification{Absent: !exists, Evidence: map[string]interface{}{"blob_version_absent": !exists}}, nil
}

func (a *AzureBlobAdapter) Reconcile(ctx context.Context, connector Connector, ref ResourceReference, _ string) (Receipt, bool, error) {
	verification, err := a.Verify(ctx, connector, ref, Receipt{})
	return Receipt{Evidence: verification.Evidence}, err == nil && verification.Absent, err
}

var _ Provider = (*SQLAdapter)(nil)
var _ Provider = (*MongoAdapter)(nil)
var _ Provider = (*S3Adapter)(nil)
var _ Provider = (*AzureBlobAdapter)(nil)

func withinPrefix(key, prefix string) bool {
	if prefix == "" {
		return true
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return strings.HasPrefix(key, prefix)
}
