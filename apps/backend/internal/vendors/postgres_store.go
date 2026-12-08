package vendors

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	Pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

func (s *PostgresStore) begin(ctx context.Context, tenantID string) (pgx.Tx, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func scanVendor(row interface{ Scan(...any) error }) (Vendor, error) {
	var vendor Vendor
	err := row.Scan(&vendor.ID, &vendor.OrganisationID, &vendor.Name, &vendor.LegalName,
		&vendor.CountryCode, &vendor.Region, &vendor.Website, &vendor.Role,
		&vendor.ServiceDescription, &vendor.PrivacyContact, &vendor.SecurityContact,
		&vendor.DataCategories, &vendor.ProcessingJurisdictions, &vendor.Status,
		&vendor.CreatedBy, &vendor.ReviewedBy, &vendor.CreatedAt, &vendor.UpdatedAt)
	if err != nil {
		return Vendor{}, err
	}
	return vendor, nil
}

const vendorColumns = `id,organisation_id,name,legal_name,BTRIM(country_code),region,website,
	role,service_description,privacy_contact,security_contact,data_categories,
	processing_jurisdictions,status,created_by,COALESCE(reviewed_by,''),created_at,updated_at`

func (s *PostgresStore) CreateVendor(ctx context.Context, tenantID, actor string, input VendorInput) (Vendor, error) {
	if ValidateVendor(input) != nil || strings.TrimSpace(actor) == "" {
		return Vendor{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Vendor{}, err
	}
	defer tx.Rollback(ctx)
	id := uuid.NewString()
	vendor, err := scanVendor(tx.QueryRow(ctx, `INSERT INTO vendors
		(id,tenant_id,organisation_id,name,legal_name,country_code,region,website,role,
		 service_description,privacy_contact,security_contact,data_categories,processing_jurisdictions,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING `+vendorColumns,
		id, tenantID, input.OrganisationID, strings.TrimSpace(input.Name), strings.TrimSpace(input.LegalName),
		input.CountryCode, strings.TrimSpace(input.Region), strings.TrimSpace(input.Website), input.Role,
		strings.TrimSpace(input.ServiceDescription), strings.TrimSpace(input.PrivacyContact),
		strings.TrimSpace(input.SecurityContact), nonNilStrings(input.DataCategories),
		nonNilStrings(input.ProcessingJurisdictions), actor))
	if err != nil {
		return Vendor{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, vendor.ID, "vendor", vendor.ID,
		"vendor_registered", actor, map[string]interface{}{"name": vendor.Name, "role": vendor.Role}); err != nil {
		return Vendor{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Vendor{}, translateVendorError(err)
	}
	return vendor, nil
}

func (s *PostgresStore) ListVendors(ctx context.Context, tenantID, organisationID string) ([]Vendor, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+vendorColumns+` FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY name,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Vendor, 0)
	for rows.Next() {
		vendor, scanErr := scanVendor(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, vendor)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) GetVendor(ctx context.Context, tenantID, organisationID, vendorID string) (Vendor, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Vendor{}, err
	}
	defer tx.Rollback(ctx)
	vendor, err := scanVendor(tx.QueryRow(ctx, `SELECT `+vendorColumns+` FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`, tenantID, organisationID, vendorID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Vendor{}, ErrNotFound
	}
	if err != nil {
		return Vendor{}, err
	}
	return vendor, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewVendor(ctx context.Context, tenantID, actor string, input VendorReviewInput) (Vendor, error) {
	if !validID(input.OrganisationID) || !validID(input.VendorID) ||
		!oneOf(input.Decision, "approved", "rejected") || !bounded(input.Rationale, 1, 4000) ||
		strings.TrimSpace(actor) == "" {
		return Vendor{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Vendor{}, err
	}
	defer tx.Rollback(ctx)
	var creator, status string
	err = tx.QueryRow(ctx, `SELECT created_by,status FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.VendorID).Scan(&creator, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Vendor{}, ErrNotFound
	}
	if err != nil {
		return Vendor{}, err
	}
	if status != "pending_review" || creator == actor {
		return Vendor{}, ErrConflict
	}
	if err = insertReview(ctx, tx, tenantID, input.OrganisationID, input.VendorID,
		"vendor", input.VendorID, input.Decision, actor, input.Rationale); err != nil {
		return Vendor{}, err
	}
	vendor, err := scanVendor(tx.QueryRow(ctx, `UPDATE vendors SET status=$4,reviewed_by=$5,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+vendorColumns, tenantID, input.OrganisationID, input.VendorID, input.Decision, actor))
	if err != nil {
		return Vendor{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, vendor.ID,
		"vendor", vendor.ID, "vendor_"+input.Decision, actor, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Vendor{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Vendor{}, translateVendorError(err)
	}
	return vendor, nil
}

func (s *PostgresStore) CreateRelationship(ctx context.Context, tenantID, actor string, input RelationshipInput) (Relationship, error) {
	if ValidateRelationship(input) != nil || strings.TrimSpace(actor) == "" {
		return Relationship{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Relationship{}, err
	}
	defer tx.Rollback(ctx)
	var parentStatus, childStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.ParentVendorID).Scan(&parentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Relationship{}, ErrNotFound
	}
	if err != nil {
		return Relationship{}, err
	}
	err = tx.QueryRow(ctx, `SELECT status FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.SubprocessorVendorID).Scan(&childStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Relationship{}, ErrNotFound
	}
	if err != nil {
		return Relationship{}, err
	}
	if parentStatus != "approved" || childStatus != "approved" {
		return Relationship{}, ErrConflict
	}
	var cycle bool
	err = tx.QueryRow(ctx, `WITH RECURSIVE descendants(id) AS (
		SELECT $3::uuid
		UNION
		SELECT r.subprocessor_vendor_id FROM vendor_relationships r
		JOIN descendants d ON d.id=r.parent_vendor_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.status<>'rejected'
	) SELECT EXISTS(SELECT 1 FROM descendants WHERE id=$4::uuid)`,
		tenantID, input.OrganisationID, input.SubprocessorVendorID, input.ParentVendorID).Scan(&cycle)
	if err != nil {
		return Relationship{}, err
	}
	if cycle {
		return Relationship{}, ErrConflict
	}
	id := uuid.NewString()
	relationship, err := scanRelationship(tx.QueryRow(ctx, `INSERT INTO vendor_relationships
		(id,tenant_id,organisation_id,parent_vendor_id,subprocessor_vendor_id,service_description,
		 data_categories,processing_jurisdictions,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id,organisation_id,parent_vendor_id,subprocessor_vendor_id,service_description,
		 data_categories,processing_jurisdictions,status,created_by,COALESCE(reviewed_by,''),created_at,updated_at`,
		id, tenantID, input.OrganisationID, input.ParentVendorID, input.SubprocessorVendorID,
		strings.TrimSpace(input.ServiceDescription), nonNilStrings(input.DataCategories),
		nonNilStrings(input.ProcessingJurisdictions), actor))
	if err != nil {
		return Relationship{}, translateVendorError(err)
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, input.ParentVendorID,
		"relationship", relationship.ID, "subprocessor_proposed", actor,
		map[string]interface{}{"subprocessor_vendor_id": relationship.SubprocessorVendorID}); err != nil {
		return Relationship{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Relationship{}, translateVendorError(err)
	}
	return relationship, nil
}

func (s *PostgresStore) ListRelationships(ctx context.Context, tenantID, organisationID, vendorID string) ([]Relationship, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,parent_vendor_id,subprocessor_vendor_id,
		service_description,data_categories,processing_jurisdictions,status,created_by,
		COALESCE(reviewed_by,''),created_at,updated_at
		FROM vendor_relationships WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR parent_vendor_id=NULLIF($3,'')::uuid OR subprocessor_vendor_id=NULLIF($3,'')::uuid)
		ORDER BY created_at DESC,id`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Relationship, 0)
	for rows.Next() {
		item, scanErr := scanRelationship(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewRelationship(ctx context.Context, tenantID, actor string, input RelationshipReviewInput) (Relationship, error) {
	if !validID(input.OrganisationID) || !validID(input.RelationshipID) ||
		!oneOf(input.Decision, "approved", "rejected") || !bounded(input.Rationale, 1, 4000) ||
		strings.TrimSpace(actor) == "" {
		return Relationship{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Relationship{}, err
	}
	defer tx.Rollback(ctx)
	var parentID, childID, creator, status string
	err = tx.QueryRow(ctx, `SELECT parent_vendor_id,subprocessor_vendor_id,created_by,status FROM vendor_relationships
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.RelationshipID).Scan(&parentID, &childID, &creator, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Relationship{}, ErrNotFound
	}
	if err != nil {
		return Relationship{}, err
	}
	if status != "pending_review" || actor == creator {
		return Relationship{}, ErrConflict
	}
	if input.Decision == "approved" {
		if err = requireCurrentDPA(ctx, tx, tenantID, input.OrganisationID, childID); err != nil {
			return Relationship{}, err
		}
	}
	if err = insertReview(ctx, tx, tenantID, input.OrganisationID, parentID,
		"relationship", input.RelationshipID, input.Decision, actor, input.Rationale); err != nil {
		return Relationship{}, err
	}
	item, err := scanRelationship(tx.QueryRow(ctx, `UPDATE vendor_relationships
		SET status=$4,reviewed_by=$5,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,organisation_id,parent_vendor_id,subprocessor_vendor_id,service_description,
		 data_categories,processing_jurisdictions,status,created_by,COALESCE(reviewed_by,''),created_at,updated_at`,
		tenantID, input.OrganisationID, input.RelationshipID, input.Decision, actor))
	if err != nil {
		return Relationship{}, err
	}
	if err = appendVendorEvent(ctx, tx, tenantID, input.OrganisationID, parentID,
		"relationship", item.ID, "subprocessor_"+input.Decision, actor,
		map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return Relationship{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Relationship{}, translateVendorError(err)
	}
	return item, nil
}

func scanRelationship(row interface{ Scan(...any) error }) (Relationship, error) {
	var item Relationship
	err := row.Scan(&item.ID, &item.OrganisationID, &item.ParentVendorID,
		&item.SubprocessorVendorID, &item.ServiceDescription, &item.DataCategories,
		&item.ProcessingJurisdictions, &item.Status, &item.CreatedBy, &item.ReviewedBy,
		&item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Relationship{}, err
	}
	return item, nil
}

func appendVendorEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, vendorID,
	resourceType, resourceID, eventType, actor string, details map[string]interface{}) error {
	if details == nil {
		details = map[string]interface{}{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO vendor_events
		(id,tenant_id,organisation_id,vendor_id,resource_type,resource_id,event_type,actor,details)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9::jsonb)`,
		uuid.NewString(), tenantID, organisationID, vendorID, resourceType, resourceID, eventType, actor, raw)
	return err
}

func insertReview(ctx context.Context, tx pgx.Tx, tenantID, organisationID, vendorID,
	resourceType, resourceID, decision, actor, rationale string) error {
	_, err := tx.Exec(ctx, `INSERT INTO vendor_reviews
		(id,tenant_id,organisation_id,vendor_id,resource_type,resource_id,decision,reviewer_subject,rationale)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		uuid.NewString(), tenantID, organisationID, vendorID, resourceType, resourceID, decision, actor, rationale)
	if err != nil {
		return translateVendorError(err)
	}
	return nil
}

func translateVendorError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgError *pgconn.PgError
	if errors.As(err, &pgError) {
		switch pgError.Code {
		case "23505", "23503", "23514":
			return ErrConflict
		}
	}
	return err
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func requireCurrentDPA(ctx context.Context, tx pgx.Tx, tenantID, organisationID, vendorID string) error {
	var role string
	if err := tx.QueryRow(ctx, `SELECT role FROM vendors
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, vendorID).Scan(&role); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if role != "processor" && role != "subprocessor" {
		return nil
	}
	var current bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM vendor_contracts
		WHERE tenant_id=$1 AND organisation_id=$2 AND vendor_id=$3
		  AND contract_type='data_processing_agreement' AND status='approved'
		  AND effective_at<=CURRENT_DATE
		  AND (expires_at IS NULL OR expires_at>=CURRENT_DATE)
	)`, tenantID, organisationID, vendorID).Scan(&current); err != nil {
		return err
	}
	if !current {
		return ErrConflict
	}
	return nil
}

func scanEvent(row interface{ Scan(...any) error }) (Event, error) {
	var event Event
	var details []byte
	err := row.Scan(&event.ID, &event.OrganisationID, &event.VendorID,
		&event.ResourceType, &event.ResourceID, &event.EventType, &event.Actor,
		&details, &event.OccurredAt)
	if err != nil {
		return Event{}, err
	}
	if err = json.Unmarshal(details, &event.Details); err != nil {
		return Event{}, err
	}
	return event, nil
}

func (s *PostgresStore) ListEvents(ctx context.Context, tenantID, organisationID, vendorID string) ([]Event, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,vendor_id,resource_type,
		COALESCE(resource_id::text,''),event_type,actor,details,occurred_at
		FROM vendor_events WHERE tenant_id=$1 AND organisation_id=$2 AND vendor_id=$3
		ORDER BY occurred_at,id`, tenantID, organisationID, vendorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		item, scanErr := scanEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

var _ Store = (*PostgresStore)(nil)
