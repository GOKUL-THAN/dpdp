package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	Pool *pgxpool.Pool
}

func validateJurisdictionClassifications(ctx context.Context, tx pgx.Tx, tenantID, organisationID string, classifications map[string]string) error {
	for jurisdiction, configuredValue := range classifications {
		schemeCode, level, found := strings.Cut(configuredValue, ":")
		if !found || schemeCode == "" || strings.TrimSpace(level) == "" {
			return fmt.Errorf("classification for %s must reference a configured scheme and level", jurisdiction)
		}
		var configured bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM tenant_classification_schemes
			WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3
			  AND scheme_code=$4 AND classification_levels @> ARRAY[$5]::text[])`,
			tenantID, organisationID, jurisdiction, schemeCode, level).Scan(&configured); err != nil {
			return err
		}
		if !configured {
			return fmt.Errorf("classification level is not configured for %s", jurisdiction)
		}
	}
	return nil
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

func (s *PostgresStore) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.Pool.Query(ctx, `SELECT code,name,COALESCE(description,''),sensitivity_default
		FROM personal_data_categories ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	categories := make([]Category, 0)
	for rows.Next() {
		var category Category
		if err = rows.Scan(&category.Code, &category.Name, &category.Description,
			&category.SensitivityDefault); err != nil {
			return nil, err
		}
		categories = append(categories, category)
	}
	return categories, rows.Err()
}

func (s *PostgresStore) ListClassificationSchemes(ctx context.Context, tenantID, organisationID string) ([]ClassificationScheme, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,jurisdiction_code,scheme_code,scheme_name,
		classification_levels,category_mappings,COALESCE(created_by,''),created_at,updated_at
		FROM tenant_classification_schemes WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY jurisdiction_code,scheme_name`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	schemes := make([]ClassificationScheme, 0)
	for rows.Next() {
		var scheme ClassificationScheme
		var mappings []byte
		if err = rows.Scan(&scheme.ID, &scheme.OrganisationID, &scheme.JurisdictionCode,
			&scheme.SchemeCode, &scheme.SchemeName, &scheme.ClassificationLevels, &mappings,
			&scheme.CreatedBy, &scheme.CreatedAt, &scheme.UpdatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(mappings, &scheme.CategoryMappings); err != nil {
			return nil, err
		}
		schemes = append(schemes, scheme)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return schemes, tx.Commit(ctx)
}

func (s *PostgresStore) CreateClassificationScheme(ctx context.Context, tenantID string, scheme ClassificationScheme) (ClassificationScheme, error) {
	if err := ValidateClassificationScheme(scheme); err != nil {
		return ClassificationScheme{}, err
	}
	if scheme.CategoryMappings == nil {
		scheme.CategoryMappings = map[string]string{}
	}
	scheme.ID = uuid.NewString()
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ClassificationScheme{}, err
	}
	defer tx.Rollback(ctx)
	categories := make([]string, 0, len(scheme.CategoryMappings))
	for category := range scheme.CategoryMappings {
		categories = append(categories, category)
	}
	if err = validateCategories(ctx, tx, categories); err != nil {
		return ClassificationScheme{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO tenant_classification_schemes
		(id,tenant_id,organisation_id,jurisdiction_code,scheme_code,scheme_name,classification_levels,
		 category_mappings,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''))
		RETURNING created_at,updated_at`, scheme.ID, tenantID, scheme.OrganisationID,
		scheme.JurisdictionCode, scheme.SchemeCode, scheme.SchemeName,
		scheme.ClassificationLevels, jsonValue(scheme.CategoryMappings), scheme.CreatedBy).
		Scan(&scheme.CreatedAt, &scheme.UpdatedAt)
	if err != nil {
		return ClassificationScheme{}, err
	}
	return scheme, tx.Commit(ctx)
}

func (s *PostgresStore) begin(ctx context.Context, tenantID string) (pgx.Tx, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

const assetColumns = `id,tenant_id,organisation_id,COALESCE(asset_key,''),name,COALESCE(description,''),
	asset_type,COALESCE(data_owner_subject,''),source_system,source_type,COALESCE(storage_location,''),
	COALESCE(storage_region,''),COALESCE(processing_purpose,''),COALESCE(legal_basis,''),recipients,
	category_codes,sensitivity,jurisdiction_classifications,jurisdiction_codes,retention_period_days,
	COALESCE(retention_description,''),record_count,discovered_at,last_classified_at,status,metadata,
	COALESCE(created_by,''),COALESCE(updated_by,''),created_at,updated_at`

func scanAsset(row pgx.Row) (Asset, error) {
	var asset Asset
	var recipients, classifications, metadata []byte
	err := row.Scan(&asset.ID, &asset.TenantID, &asset.OrganisationID, &asset.AssetKey, &asset.Name,
		&asset.Description, &asset.AssetType, &asset.DataOwnerSubject, &asset.SourceSystem, &asset.SourceType,
		&asset.StorageLocation, &asset.StorageRegion, &asset.ProcessingPurpose, &asset.LegalBasis,
		&recipients, &asset.CategoryCodes, &asset.Sensitivity, &classifications, &asset.JurisdictionCodes,
		&asset.RetentionPeriodDays, &asset.RetentionDescription, &asset.RecordCount, &asset.DiscoveredAt,
		&asset.LastClassifiedAt, &asset.Status, &metadata, &asset.CreatedBy, &asset.UpdatedBy,
		&asset.CreatedAt, &asset.UpdatedAt)
	if err != nil {
		return Asset{}, err
	}
	if err = json.Unmarshal(recipients, &asset.Recipients); err != nil {
		return Asset{}, err
	}
	if err = json.Unmarshal(classifications, &asset.JurisdictionClassifications); err != nil {
		return Asset{}, err
	}
	if err = json.Unmarshal(metadata, &asset.Metadata); err != nil {
		return Asset{}, err
	}
	return asset, nil
}

func (s *PostgresStore) Create(ctx context.Context, asset Asset) (Asset, error) {
	if err := ValidateAsset(asset); err != nil {
		return Asset{}, err
	}
	if asset.Sensitivity == "" {
		asset.Sensitivity = "unclassified"
	}
	if asset.AssetType == "" {
		asset.AssetType = "dataset"
	}
	if asset.SourceType == "" {
		asset.SourceType = "manual"
	}
	if asset.Status == "" {
		asset.Status = "active"
	}
	if asset.Recipients == nil {
		asset.Recipients = []string{}
	}
	if asset.CategoryCodes == nil {
		asset.CategoryCodes = []string{}
	}
	if asset.JurisdictionCodes == nil {
		asset.JurisdictionCodes = []string{}
	}
	if asset.JurisdictionClassifications == nil {
		asset.JurisdictionClassifications = map[string]string{}
	}
	if asset.Metadata == nil {
		asset.Metadata = map[string]interface{}{}
	}
	asset.ID = uuid.NewString()
	tx, err := s.begin(ctx, asset.TenantID)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback(ctx)
	if err = validateCategories(ctx, tx, asset.CategoryCodes); err != nil {
		return Asset{}, err
	}
	if err = validateJurisdictionClassifications(ctx, tx, asset.TenantID, asset.OrganisationID, asset.JurisdictionClassifications); err != nil {
		return Asset{}, err
	}
	if asset.Sensitivity != "unclassified" || len(asset.JurisdictionClassifications) > 0 || len(asset.CategoryCodes) > 0 {
		asset.LastClassifiedAt = timePointer()
	}
	query := `INSERT INTO data_inventory_assets
		(id,tenant_id,organisation_id,asset_key,name,description,asset_type,data_owner_subject,source_system,
		 source_type,storage_location,storage_region,processing_purpose,legal_basis,recipients,category_codes,
		 sensitivity,jurisdiction_classifications,jurisdiction_codes,retention_period_days,retention_description,
		 record_count,discovered_at,last_classified_at,status,metadata,created_by,updated_by)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,NULLIF($6,''),$7,NULLIF($8,''),$9,$10,NULLIF($11,''),NULLIF($12,''),
		 NULLIF($13,''),NULLIF($14,''),$15,$16,$17,$18,$19,$20,NULLIF($21,''),$22,$23,$24,$25,$26,
		 NULLIF($27,''),NULLIF($28,'')) RETURNING ` + assetColumns
	created, err := scanAsset(tx.QueryRow(ctx, query, asset.ID, asset.TenantID, asset.OrganisationID,
		asset.AssetKey, asset.Name, asset.Description, asset.AssetType, asset.DataOwnerSubject, asset.SourceSystem,
		asset.SourceType, asset.StorageLocation, asset.StorageRegion, asset.ProcessingPurpose, asset.LegalBasis,
		jsonValue(asset.Recipients), asset.CategoryCodes, asset.Sensitivity, jsonValue(asset.JurisdictionClassifications),
		asset.JurisdictionCodes, asset.RetentionPeriodDays, asset.RetentionDescription, asset.RecordCount,
		asset.DiscoveredAt, asset.LastClassifiedAt, asset.Status, jsonValue(asset.Metadata), asset.CreatedBy, asset.UpdatedBy))
	if err != nil {
		return Asset{}, err
	}
	if asset.LastClassifiedAt != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO data_asset_classification_history
			(id,tenant_id,asset_id,new_sensitivity,new_jurisdiction_classifications,category_codes,
			 classification_source,actor_subject,rationale)
			VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9)`, uuid.NewString(), asset.TenantID, asset.ID,
			asset.Sensitivity, jsonValue(asset.JurisdictionClassifications), asset.CategoryCodes,
			"manual_registration", asset.CreatedBy, "Initial asset classification"); err != nil {
			return Asset{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return Asset{}, err
	}
	return created, nil
}

func (s *PostgresStore) List(ctx context.Context, tenantID string, filter AssetFilter) ([]Asset, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	query := `SELECT ` + assetColumns + ` FROM data_inventory_assets WHERE tenant_id=$1`
	args := []interface{}{tenantID}
	add := func(clause string, value interface{}) {
		args = append(args, value)
		query += fmt.Sprintf(" AND %s=$%d", clause, len(args))
	}
	if filter.OrganisationID != "" {
		add("organisation_id", filter.OrganisationID)
	}
	if filter.Sensitivity != "" {
		add("sensitivity", filter.Sensitivity)
	}
	if filter.Category != "" {
		args = append(args, filter.Category)
		query += fmt.Sprintf(" AND category_codes @> ARRAY[$%d]::text[]", len(args))
	}
	if filter.Jurisdiction != "" {
		args = append(args, filter.Jurisdiction)
		query += fmt.Sprintf(" AND jurisdiction_codes @> ARRAY[$%d]::text[]", len(args))
	}
	if filter.Status != "" {
		add("status", filter.Status)
	}
	if filter.Query != "" {
		args = append(args, "%"+filter.Query+"%")
		index := len(args)
		query += fmt.Sprintf(` AND (name ILIKE $%d OR COALESCE(description,'') ILIKE $%d
			OR COALESCE(source_system,'') ILIKE $%d OR COALESCE(processing_purpose,'') ILIKE $%d)`,
			index, index, index, index)
	}
	query += ` ORDER BY updated_at DESC,id`
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	assets := make([]Asset, 0)
	for rows.Next() {
		asset, scanErr := scanAsset(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		assets = append(assets, asset)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return assets, tx.Commit(ctx)
}

func (s *PostgresStore) Get(ctx context.Context, tenantID, organisationID, id string) (Asset, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback(ctx)
	asset, err := scanAsset(tx.QueryRow(ctx, `SELECT `+assetColumns+
		` FROM data_inventory_assets WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, err
	}
	return asset, tx.Commit(ctx)
}

func (s *PostgresStore) UpdateClassification(ctx context.Context, tenantID, organisationID, assetID, actor string, change ClassificationChange) (Asset, error) {
	if err := ValidateClassification(change); err != nil {
		return Asset{}, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Asset{}, err
	}
	defer tx.Rollback(ctx)
	var currentAssetID, previousSensitivity string
	var previousClassifications []byte
	var jurisdictionCodes []string
	err = tx.QueryRow(ctx, `SELECT id,sensitivity,jurisdiction_classifications,jurisdiction_codes FROM data_inventory_assets
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, assetID).Scan(&currentAssetID, &previousSensitivity,
		&previousClassifications, &jurisdictionCodes)
	if errors.Is(err, pgx.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, err
	}
	if err = validateCategories(ctx, tx, change.CategoryCodes); err != nil {
		return Asset{}, err
	}
	if err = validateJurisdictionClassifications(ctx, tx, tenantID, organisationID, change.JurisdictionClassifications); err != nil {
		return Asset{}, err
	}
	for jurisdiction := range change.JurisdictionClassifications {
		found := false
		for _, existing := range jurisdictionCodes {
			if existing == jurisdiction {
				found = true
				break
			}
		}
		if !found {
			jurisdictionCodes = append(jurisdictionCodes, jurisdiction)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE data_inventory_assets SET sensitivity=$1,jurisdiction_classifications=$2,
		category_codes=$3,jurisdiction_codes=$4,last_classified_at=NOW(),
		updated_by=NULLIF($5,''),updated_at=NOW()
		WHERE tenant_id=$6 AND organisation_id=$7 AND id=$8`,
		change.Sensitivity, jsonValue(change.JurisdictionClassifications), change.CategoryCodes,
		jurisdictionCodes, actor, tenantID, organisationID, currentAssetID)
	if err != nil {
		return Asset{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO data_asset_classification_history
		(id,tenant_id,asset_id,previous_sensitivity,new_sensitivity,previous_jurisdiction_classifications,
		 new_jurisdiction_classifications,category_codes,classification_source,actor_subject,rationale)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),NULLIF($11,''))`,
		uuid.NewString(), tenantID, currentAssetID, previousSensitivity, change.Sensitivity,
		previousClassifications, jsonValue(change.JurisdictionClassifications), change.CategoryCodes,
		change.Source, actor, change.Rationale)
	if err != nil {
		return Asset{}, err
	}
	asset, err := scanAsset(tx.QueryRow(ctx, `SELECT `+assetColumns+
		` FROM data_inventory_assets WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, currentAssetID))
	if err != nil {
		return Asset{}, err
	}
	return asset, tx.Commit(ctx)
}

func (s *PostgresStore) History(ctx context.Context, tenantID, assetID string) ([]ClassificationHistory, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,asset_id,COALESCE(previous_sensitivity,''),new_sensitivity,
		previous_jurisdiction_classifications,new_jurisdiction_classifications,category_codes,
		classification_source,COALESCE(actor_subject,''),COALESCE(rationale,''),created_at
		FROM data_asset_classification_history WHERE tenant_id=$1 AND asset_id=$2 ORDER BY created_at DESC`,
		tenantID, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make([]ClassificationHistory, 0)
	for rows.Next() {
		var item ClassificationHistory
		var previous, current []byte
		if err = rows.Scan(&item.ID, &item.AssetID, &item.PreviousSensitivity, &item.NewSensitivity,
			&previous, &current, &item.CategoryCodes, &item.ClassificationSource, &item.ActorSubject,
			&item.Rationale, &item.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(previous, &item.PreviousJurisdictionClassifications); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(current, &item.NewJurisdictionClassifications); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return history, tx.Commit(ctx)
}

func (s *PostgresStore) AddLineage(ctx context.Context, tenantID, organisationID, fromID, toID, relationship, description, actor string) (Lineage, error) {
	if relationship == "" {
		relationship = "derived_from"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Lineage{}, err
	}
	defer tx.Rollback(ctx)
	item := Lineage{ID: uuid.NewString(), FromAssetID: fromID, ToAssetID: toID, Relationship: relationship,
		Description: description, CreatedBy: actor}
	err = tx.QueryRow(ctx, `INSERT INTO data_asset_lineage
		(id,tenant_id,organisation_id,from_asset_id,to_asset_id,relationship,description,created_by)
		SELECT $1,$2,$3,$4,$5,$6,NULLIF($7,''),NULLIF($8,'')
		WHERE EXISTS(SELECT 1 FROM data_inventory_assets WHERE id=$4 AND tenant_id=$2 AND organisation_id=$3)
		  AND EXISTS(SELECT 1 FROM data_inventory_assets WHERE id=$5 AND tenant_id=$2 AND organisation_id=$3)
		RETURNING created_at`, item.ID, tenantID, organisationID, fromID, toID, relationship, description, actor).
		Scan(&item.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lineage{}, ErrNotFound
	}
	if err != nil {
		return Lineage{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListLineage(ctx context.Context, tenantID, organisationID, assetID string) ([]Lineage, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,from_asset_id,to_asset_id,relationship,COALESCE(description,''),
		COALESCE(created_by,''),created_at FROM data_asset_lineage WHERE tenant_id=$1 AND organisation_id=$2
		AND ($3='' OR from_asset_id=$3 OR to_asset_id=$3) ORDER BY created_at DESC`, tenantID, organisationID, assetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Lineage, 0)
	for rows.Next() {
		var item Lineage
		if err = rows.Scan(&item.ID, &item.FromAssetID, &item.ToAssetID, &item.Relationship,
			&item.Description, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) Summary(ctx context.Context, tenantID, organisationID string) (Summary, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Summary{}, err
	}
	defer tx.Rollback(ctx)
	result := Summary{SensitivityCounts: map[string]int64{}, CategoryCounts: map[string]int64{}, JurisdictionCounts: map[string]int64{}}
	err = tx.QueryRow(ctx, `SELECT COUNT(*),COUNT(*) FILTER (WHERE sensitivity='unclassified')
		FROM data_inventory_assets WHERE tenant_id=$1 AND organisation_id=$2`, tenantID, organisationID).
		Scan(&result.AssetCount, &result.UnclassifiedCount)
	if err != nil {
		return Summary{}, err
	}
	if err = loadCountMap(ctx, tx, &result.SensitivityCounts,
		`SELECT sensitivity,COUNT(*) FROM data_inventory_assets WHERE tenant_id=$1 AND organisation_id=$2 GROUP BY sensitivity`,
		tenantID, organisationID); err != nil {
		return Summary{}, err
	}
	if err = loadCountMap(ctx, tx, &result.CategoryCounts,
		`SELECT category,COUNT(DISTINCT a.id) FROM data_inventory_assets a
		CROSS JOIN LATERAL UNNEST(a.category_codes) AS categories(category)
		WHERE tenant_id=$1 AND organisation_id=$2 GROUP BY category`, tenantID, organisationID); err != nil {
		return Summary{}, err
	}
	if err = loadCountMap(ctx, tx, &result.JurisdictionCounts,
		`SELECT jurisdiction,COUNT(DISTINCT a.id) FROM data_inventory_assets a
		CROSS JOIN LATERAL UNNEST(a.jurisdiction_codes) AS jurisdictions(jurisdiction)
		WHERE tenant_id=$1 AND organisation_id=$2 GROUP BY jurisdiction`, tenantID, organisationID); err != nil {
		return Summary{}, err
	}
	return result, tx.Commit(ctx)
}

func loadCountMap(ctx context.Context, tx pgx.Tx, target *map[string]int64, query string, args ...interface{}) error {
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var count int64
		if err = rows.Scan(&key, &count); err != nil {
			return err
		}
		(*target)[key] = count
	}
	return rows.Err()
}

func validateCategories(ctx context.Context, tx pgx.Tx, categories []string) error {
	for _, category := range categories {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM personal_data_categories WHERE code=$1)`, category).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("unknown personal data category %q", category)
		}
	}
	return nil
}

func jsonValue(value interface{}) []byte {
	data, _ := json.Marshal(value)
	return data
}

func timePointer() *time.Time {
	now := time.Now().UTC()
	return &now
}
