package vendors

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *PostgresStore) AddMapping(ctx context.Context, tenantID, actor string, input MappingInput) (Mapping, error) {
	if ValidateMapping(input) != nil || strings.TrimSpace(actor) == "" {
		return Mapping{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Mapping{}, err
	}
	defer tx.Rollback(ctx)
	var vendorStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.VendorID).Scan(&vendorStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Mapping{}, ErrNotFound
	}
	if err != nil {
		return Mapping{}, err
	}
	if vendorStatus != "approved" {
		return Mapping{}, ErrConflict
	}
	if err = requireCurrentDPA(ctx, tx, tenantID, input.OrganisationID, input.VendorID); err != nil {
		return Mapping{}, err
	}
	id := uuid.NewString()
	item := Mapping{
		ID: id, OrganisationID: input.OrganisationID, VendorID: input.VendorID,
		TargetType: input.TargetType, TargetID: input.TargetID,
		RelatedAssetID: input.RelatedAssetID, Relationship: strings.TrimSpace(input.Relationship),
		CreatedBy: actor,
	}
	switch input.TargetType {
	case "data_asset":
		_, err = tx.Exec(ctx, `INSERT INTO vendor_data_asset_mappings
			(id,tenant_id,organisation_id,vendor_id,asset_id,relationship,created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, tenantID, input.OrganisationID,
			input.VendorID, input.TargetID, item.Relationship, actor)
	case "processing_activity":
		var activityExists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_notice_processing_activities
			WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3 AND activity_asset_id=$4)`,
			tenantID, input.OrganisationID, input.TargetID, input.RelatedAssetID).Scan(&activityExists)
		if err == nil && !activityExists {
			return Mapping{}, ErrNotFound
		}
		if err == nil {
			_, err = tx.Exec(ctx, `INSERT INTO vendor_processing_activity_mappings
				(id,tenant_id,organisation_id,vendor_id,notice_id,activity_asset_id,relationship,created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, id, tenantID, input.OrganisationID,
				input.VendorID, input.TargetID, input.RelatedAssetID, item.Relationship, actor)
		}
	case "international_transfer":
		_, err = tx.Exec(ctx, `INSERT INTO vendor_transfer_mappings
			(id,tenant_id,organisation_id,vendor_id,transfer_id,relationship,created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, id, tenantID, input.OrganisationID,
			input.VendorID, input.TargetID, item.Relationship, actor)
	}
	if err != nil {
		return Mapping{}, translateVendorError(err)
	}
	item.CreatedAt = time.Now().UTC()
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, input.VendorID,
		"mapping", item.ID, "vendor_mapping_added", actor,
		map[string]interface{}{
			"target_type": item.TargetType, "target_id": item.TargetID,
			"related_asset_id": item.RelatedAssetID, "relationship": item.Relationship,
		}); err != nil {
		return Mapping{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Mapping{}, translateVendorError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListMappings(ctx context.Context, tenantID, organisationID, vendorID string) ([]Mapping, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,vendor_id,target_type,target_id,
		related_asset_id,relationship,created_by,created_at FROM (
			SELECT id,organisation_id,vendor_id,'data_asset'::text AS target_type,
				asset_id::text AS target_id,''::text AS related_asset_id,relationship,created_by,created_at
			FROM vendor_data_asset_mappings WHERE tenant_id=$1 AND organisation_id=$2
			UNION ALL
			SELECT id,organisation_id,vendor_id,'processing_activity'::text,
				notice_id::text,activity_asset_id::text,relationship,created_by,created_at
			FROM vendor_processing_activity_mappings WHERE tenant_id=$1 AND organisation_id=$2
			UNION ALL
			SELECT id,organisation_id,vendor_id,'international_transfer'::text,
				transfer_id::text,''::text,relationship,created_by,created_at
			FROM vendor_transfer_mappings WHERE tenant_id=$1 AND organisation_id=$2
		) mappings WHERE ($3='' OR vendor_id=NULLIF($3,'')::uuid)
		ORDER BY created_at DESC,id`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Mapping, 0)
	for rows.Next() {
		var item Mapping
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.VendorID,
			&item.TargetType, &item.TargetID, &item.RelatedAssetID,
			&item.Relationship, &item.CreatedBy, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}
