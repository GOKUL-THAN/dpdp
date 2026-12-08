package integrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type SQLConnectionFactory interface {
	Open(context.Context, Connector, []byte) (*sql.DB, error)
}

type SQLDriverConnectionFactory struct {
	drivers map[ConnectorType]string
}

func NewSQLDriverConnectionFactory(drivers map[ConnectorType]string) (*SQLDriverConnectionFactory, error) {
	if len(drivers) == 0 {
		return nil, ErrInvalidInput
	}
	registeredDrivers := make(map[string]bool)
	for _, driver := range sql.Drivers() {
		registeredDrivers[driver] = true
	}
	copyOfDrivers := make(map[ConnectorType]string, len(drivers))
	for connectorType, driver := range drivers {
		if connectorType != PostgreSQL && connectorType != MySQL && connectorType != Snowflake {
			return nil, ErrInvalidInput
		}
		if strings.TrimSpace(driver) == "" || !registeredDrivers[driver] {
			return nil, fmt.Errorf("%w: SQL driver %q is not registered", ErrInvalidInput, driver)
		}
		copyOfDrivers[connectorType] = driver
	}
	return &SQLDriverConnectionFactory{drivers: copyOfDrivers}, nil
}

func NewDefaultSQLDriverConnectionFactory() (*SQLDriverConnectionFactory, error) {
	return NewSQLDriverConnectionFactory(map[ConnectorType]string{
		PostgreSQL: "pgx",
		MySQL:      "mysql",
	})
}

func RegisterDefaultSQLAdapters(registry *AdapterRegistry) error {
	if registry == nil {
		return ErrInvalidInput
	}
	factory, err := NewDefaultSQLDriverConnectionFactory()
	if err != nil {
		return err
	}
	for _, connectorType := range []ConnectorType{PostgreSQL, MySQL} {
		adapter, adapterErr := NewSQLMetadataAdapter(connectorType, factory)
		if adapterErr != nil {
			return adapterErr
		}
		if err = registry.Register(adapter); err != nil {
			return err
		}
	}
	return nil
}

func (f *SQLDriverConnectionFactory) Open(
	ctx context.Context,
	connector Connector,
	credentials []byte,
) (*sql.DB, error) {
	if f == nil || ctx == nil || len(credentials) == 0 {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	driver, ok := f.drivers[connector.Type]
	if !ok {
		return nil, fmt.Errorf("%w: no SQL driver for %s", ErrAdapterUnavailable, connector.Type)
	}
	db, err := sql.Open(driver, string(credentials))
	if err != nil {
		return nil, fmt.Errorf("open configured SQL driver: %w", err)
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(0)
	db.SetConnMaxLifetime(2 * time.Minute)
	return db, nil
}

type SQLMetadataAdapter struct {
	connectorType ConnectorType
	factory       SQLConnectionFactory
}

func NewSQLMetadataAdapter(connectorType ConnectorType, factory SQLConnectionFactory) (*SQLMetadataAdapter, error) {
	if (connectorType != PostgreSQL && connectorType != MySQL && connectorType != Snowflake) ||
		factory == nil {
		return nil, ErrInvalidInput
	}
	return &SQLMetadataAdapter{connectorType: connectorType, factory: factory}, nil
}

func (a *SQLMetadataAdapter) Type() ConnectorType {
	return a.connectorType
}

func (a *SQLMetadataAdapter) Validate(ctx context.Context, connector Connector, secrets SecretResolver) error {
	if connector.Type != a.connectorType || secrets == nil {
		return ErrInvalidInput
	}
	credentials, err := secrets.Resolve(ctx, connector.CredentialReference)
	if err != nil {
		return fmt.Errorf("resolve connector credentials locally: %w", err)
	}
	defer clear(credentials)
	db, err := a.factory.Open(ctx, connector, credentials)
	if err != nil {
		return fmt.Errorf("open read-only SQL connection: %w", err)
	}
	defer db.Close()
	if err = db.PingContext(ctx); err != nil {
		return fmt.Errorf("validate SQL connection: %w", err)
	}
	return nil
}

func (a *SQLMetadataAdapter) Discover(
	ctx context.Context,
	connector Connector,
	secrets SecretResolver,
) (DiscoveryReport, error) {
	if connector.Type != a.connectorType || secrets == nil {
		return DiscoveryReport{}, ErrInvalidInput
	}
	allowedTables, err := configuredSQLTables(connector.Configuration)
	if err != nil {
		return DiscoveryReport{}, err
	}
	credentials, err := secrets.Resolve(ctx, connector.CredentialReference)
	if err != nil {
		return DiscoveryReport{}, fmt.Errorf("resolve connector credentials locally: %w", err)
	}
	defer clear(credentials)
	db, err := a.factory.Open(ctx, connector, credentials)
	if err != nil {
		return DiscoveryReport{}, fmt.Errorf("open read-only SQL connection: %w", err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return DiscoveryReport{}, fmt.Errorf("begin read-only metadata transaction: %w", err)
	}
	defer tx.Rollback()

	report := DiscoveryReport{Assets: make([]DiscoveredAsset, 0, len(allowedTables))}
	permissions := make(map[string]bool, len(connector.Permissions))
	for _, permission := range connector.Permissions {
		permissions[permission] = true
	}
	sampledCells := 0
	for _, table := range allowedTables {
		rows, queryErr := tx.QueryContext(ctx, a.columnsQuery(), table.schema, table.name)
		if queryErr != nil {
			return DiscoveryReport{}, fmt.Errorf("read allowlisted SQL column metadata: %w", queryErr)
		}
		asset := DiscoveredAsset{
			ResourceKey: table.schema + "." + table.name,
			Name:        table.schema + "." + table.name,
			AssetType:   "table",
			Fields:      make([]FieldMetadata, 0),
		}
		for rows.Next() {
			var field FieldMetadata
			var nullable string
			if queryErr = rows.Scan(&field.Name, &field.DataType, &nullable); queryErr != nil {
				if closeErr := rows.Close(); closeErr != nil {
					queryErr = errors.Join(queryErr, closeErr)
				}
				return DiscoveryReport{}, fmt.Errorf("read SQL column metadata: %w", queryErr)
			}
			field.Nullable = strings.EqualFold(nullable, "YES") || strings.EqualFold(nullable, "Y")
			asset.Fields = append(asset.Fields, field)
		}
		if queryErr = rows.Err(); queryErr != nil {
			if closeErr := rows.Close(); closeErr != nil {
				queryErr = errors.Join(queryErr, closeErr)
			}
			return DiscoveryReport{}, fmt.Errorf("read SQL column metadata: %w", queryErr)
		}
		if queryErr = rows.Close(); queryErr != nil {
			return DiscoveryReport{}, fmt.Errorf("close SQL column metadata rows: %w", queryErr)
		}
		if len(asset.Fields) == 0 {
			continue
		}
		if permissions["scan_locally"] {
			remaining := 10000 - sampledCells
			if remaining > 0 {
				sampled, sampleErr := a.scanLocalSamples(ctx, tx, table, &asset, remaining)
				if sampleErr != nil {
					return DiscoveryReport{}, fmt.Errorf("scan approved SQL sample locally: %w", sampleErr)
				}
				sampledCells += sampled
			}
		}
		report.Assets = append(report.Assets, asset)
	}
	return report, nil
}

func (a *SQLMetadataAdapter) columnsQuery() string {
	if a.connectorType == PostgreSQL {
		return `SELECT column_name,data_type,is_nullable FROM information_schema.columns
			WHERE table_schema=$1 AND table_name=$2 ORDER BY ordinal_position`
	}
	return `SELECT column_name,data_type,is_nullable FROM information_schema.columns
		WHERE table_schema=? AND table_name=? ORDER BY ordinal_position`
}

type sqlTable struct {
	schema string
	name   string
}

var safeSQLIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

func configuredSQLTables(configuration map[string]interface{}) ([]sqlTable, error) {
	values, ok := configuration["allowed_tables"].([]interface{})
	if !ok || len(values) == 0 || len(values) > 200 {
		return nil, ErrInvalidInput
	}
	tables := make([]sqlTable, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		text, ok := value.(string)
		parts := strings.Split(text, ".")
		if !ok || len(parts) != 2 || !safeSQLIdentifier.MatchString(parts[0]) ||
			!safeSQLIdentifier.MatchString(parts[1]) || seen[text] {
			return nil, ErrInvalidInput
		}
		seen[text] = true
		tables = append(tables, sqlTable{schema: parts[0], name: parts[1]})
	}
	return tables, nil
}

func (a *SQLMetadataAdapter) scanLocalSamples(
	ctx context.Context,
	tx *sql.Tx,
	table sqlTable,
	asset *DiscoveredAsset,
	limit int,
) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	quotedTable := a.quoteIdentifier(table.schema) + "." + a.quoteIdentifier(table.name)
	sampled := 0
	for index := range asset.Fields {
		if sampled >= limit {
			break
		}
		// #nosec G201 -- identifiers are escaped; row limits are internal integers.
		query := fmt.Sprintf("SELECT %s FROM %s LIMIT %d",
			a.quoteIdentifier(asset.Fields[index].Name), quotedTable, min(25, limit-sampled))
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return sampled, err
		}
		for rows.Next() {
			var value interface{}
			if err = rows.Scan(&value); err != nil {
				if closeErr := rows.Close(); closeErr != nil {
					err = errors.Join(err, closeErr)
				}
				return sampled, err
			}
			sampled++
			for _, category := range scanValueCategories(value) {
				asset.Fields[index].DetectedCategories = appendUnique(asset.Fields[index].DetectedCategories, category)
			}
			if sampled >= limit {
				break
			}
		}
		if err = rows.Err(); err != nil {
			if closeErr := rows.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
			return sampled, err
		}
		if err = rows.Close(); err != nil {
			return sampled, err
		}
	}
	return sampled, nil
}

func (a *SQLMetadataAdapter) quoteIdentifier(value string) string {
	if a.connectorType == MySQL {
		return "`" + strings.ReplaceAll(value, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func appendUnique(values []string, value string) []string {
	for _, item := range values {
		if item == value {
			return values
		}
	}
	return append(values, value)
}
