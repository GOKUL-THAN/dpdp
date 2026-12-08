package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	Pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

func (s *PostgresStore) begin(ctx context.Context, tenantID, subject string) (pgx.Tx, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.user_subject', $1, true)", subject); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func marshalJSON(value map[string]interface{}) ([]byte, error) {
	if value == nil {
		value = map[string]interface{}{}
	}
	return json.Marshal(value)
}

func (s *PostgresStore) RegisterTenant(ctx context.Context, subject, tenantName, slug, country, region string) (Tenant, Organisation, error) {
	var tenant Tenant
	var organisation Organisation
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return tenant, organisation, err
	}
	defer tx.Rollback(ctx)

	tenantID := uuid.NewString()
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID); err != nil {
		return tenant, organisation, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.user_subject', $1, true)", subject); err != nil {
		return tenant, organisation, err
	}

	var planID string
	var planFeatures []byte
	err = tx.QueryRow(ctx, `SELECT id, features FROM subscription_plans WHERE code='starter'`).Scan(&planID, &planFeatures)
	if err != nil {
		return tenant, organisation, err
	}
	var features map[string]bool
	if err = json.Unmarshal(planFeatures, &features); err != nil || features == nil {
		if err == nil {
			err = errors.New("starter plan features must be a JSON object")
		}
		return tenant, organisation, fmt.Errorf("decode starter plan features: %w", err)
	}
	for code := range features {
		if code == "" {
			return tenant, organisation, errors.New("starter plan contains an empty feature code")
		}
	}

	configuration, _ := marshalJSON(map[string]interface{}{})
	err = tx.QueryRow(ctx, `
		INSERT INTO tenants (id, slug, name, status, subscription_plan_id, primary_country, primary_region, configuration)
		VALUES ($1,$2,$3,'trial',$4,$5,$6,$7)
		RETURNING id,slug,name,status,subscription_plan_id,COALESCE(primary_country,''),COALESCE(primary_region,''),configuration,created_at,updated_at`,
		tenantID, slug, tenantName, planID, country, region, configuration,
	).Scan(&tenant.ID, &tenant.Slug, &tenant.Name, &tenant.Status, &tenant.SubscriptionPlanID,
		&tenant.PrimaryCountry, &tenant.PrimaryRegion, &tenant.Configuration, &tenant.CreatedAt, &tenant.UpdatedAt)
	if err != nil {
		return tenant, organisation, err
	}

	organisationID := uuid.NewString()
	address, _ := marshalJSON(map[string]interface{}{})
	config, _ := marshalJSON(map[string]interface{}{})
	err = tx.QueryRow(ctx, `
		INSERT INTO organisations (id, tenant_id, legal_name, display_name, industry_code, industry_name, country, jurisdiction_codes, address, configuration)
		VALUES ($1,$2,$3,$4,'',$5,$6,'{}',$7,$8)
		RETURNING id,tenant_id,COALESCE(parent_organisation_id,''),legal_name,display_name,
		          COALESCE(industry_code,''),COALESCE(industry_name,''),COALESCE(country,''),jurisdiction_codes,
		          COALESCE(company_number,''),COALESCE(tax_id,''),COALESCE(website,''),address,configuration,created_at,updated_at`,
		organisationID, tenantID, tenantName, tenantName, country, country, address, config,
	).Scan(&organisation.ID, &organisation.TenantID, &organisation.ParentOrganisationID,
		&organisation.LegalName, &organisation.DisplayName, &organisation.IndustryCode,
		&organisation.IndustryName, &organisation.Country, &organisation.JurisdictionCodes,
		&organisation.CompanyNumber, &organisation.TaxID, &organisation.Website,
		&organisation.Address, &organisation.Configuration, &organisation.CreatedAt, &organisation.UpdatedAt)
	if err != nil {
		return tenant, organisation, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO tenant_memberships (tenant_id, organisation_id, user_subject, role, status)
		VALUES ($1,$2,$3,'tenant-owner','active')`,
		tenantID, organisationID, subject)
	if err != nil {
		return tenant, organisation, err
	}

	for code, enabled := range features {
		if _, err = tx.Exec(ctx, `
			INSERT INTO tenant_feature_entitlements (tenant_id, feature_code, enabled, source)
			VALUES ($1,$2,$3,'plan')`,
			tenantID, code, enabled); err != nil {
			return tenant, organisation, fmt.Errorf("create tenant feature entitlement %q: %w", code, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return tenant, organisation, err
	}
	return tenant, organisation, nil
}

func ensureWithinPlanLimit(ctx context.Context, tx pgx.Tx, tenantID, resource string) error {
	limits := map[string]struct {
		column string
		table  string
	}{
		"organisations": {column: "max_organisations", table: "organisations"},
		"branches":      {column: "max_branches", table: "branches"},
		"departments":   {column: "max_departments", table: "departments"},
		"employees":     {column: "max_employees", table: "employees"},
	}
	limit, ok := limits[resource]
	if !ok {
		return errors.New("unknown subscription resource")
	}
	var maximum int
	err := tx.QueryRow(ctx, fmt.Sprintf(`
		SELECT COALESCE(p.%s,-1)
		FROM tenants t JOIN subscription_plans p ON p.id=t.subscription_plan_id
		WHERE t.id=$1 FOR UPDATE OF t`, limit.column), tenantID).Scan(&maximum)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if maximum < 0 {
		return nil
	}
	var count int
	if err = tx.QueryRow(ctx, "SELECT COUNT(*) FROM "+limit.table+" WHERE tenant_id=$1", tenantID).Scan(&count); err != nil {
		return err
	}
	if count >= maximum {
		return ErrSubscriptionLimit
	}
	return nil
}

func ensureOrganisationInTenant(ctx context.Context, tx pgx.Tx, tenantID, organisationID string) error {
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM organisations WHERE tenant_id=$1 AND id=$2
	)`, tenantID, organisationID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func ensureBranchInOrganisation(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, branchID string,
) error {
	if branchID == "" {
		return nil
	}
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM branches
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
	)`, tenantID, organisationID, branchID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func ensureDepartmentInOrganisation(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, departmentID string,
) error {
	if departmentID == "" {
		return nil
	}
	var exists bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM departments
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
	)`, tenantID, organisationID, departmentID).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func ensureOrganisationParentDoesNotCreateCycle(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, parentOrganisationID string,
) error {
	if parentOrganisationID == "" {
		return nil
	}
	if parentOrganisationID == organisationID {
		return ErrInvalidRelationship
	}
	var createsCycle bool
	err := tx.QueryRow(ctx, `
		WITH RECURSIVE ancestors(id,parent_organisation_id) AS (
			SELECT id,parent_organisation_id
			FROM organisations
			WHERE tenant_id=$1 AND id=$2
			UNION
			SELECT parent.id,parent.parent_organisation_id
			FROM organisations parent
			JOIN ancestors child ON parent.id=child.parent_organisation_id
			WHERE parent.tenant_id=$1
		)
		SELECT EXISTS(SELECT 1 FROM ancestors WHERE id=$3)`,
		tenantID, parentOrganisationID, organisationID).Scan(&createsCycle)
	if err != nil {
		return err
	}
	if createsCycle {
		return ErrInvalidRelationship
	}
	return nil
}

func (s *PostgresStore) ListTenantMemberships(ctx context.Context, subject string) ([]Tenant, error) {
	tx, err := s.begin(ctx, "", subject)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT tenant_id FROM tenant_memberships
		WHERE user_subject=$1 AND status='active'`, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tenantIDs []string
	for rows.Next() {
		var tenantID string
		if err := rows.Scan(&tenantID); err != nil {
			return nil, err
		}
		tenantIDs = append(tenantIDs, tenantID)
	}
	rows.Close()

	tenants := make([]Tenant, 0, len(tenantIDs))
	for _, tenantID := range tenantIDs {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID); err != nil {
			return nil, err
		}
		var tenant Tenant
		err := tx.QueryRow(ctx, `
			SELECT id,slug,name,status,subscription_plan_id,COALESCE(primary_country,''),COALESCE(primary_region,''),
			       configuration,created_at,updated_at
			FROM tenants WHERE id=$1`, tenantID).Scan(&tenant.ID, &tenant.Slug, &tenant.Name, &tenant.Status,
			&tenant.SubscriptionPlanID, &tenant.PrimaryCountry, &tenant.PrimaryRegion,
			&tenant.Configuration, &tenant.CreatedAt, &tenant.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		tenants = append(tenants, tenant)
	}
	return tenants, nil
}

func (s *PostgresStore) SwitchTenant(ctx context.Context, subject, tenantID string) (Tenant, error) {
	tx, err := s.begin(ctx, tenantID, subject)
	if err != nil {
		return Tenant{}, err
	}
	defer tx.Rollback(ctx)
	var count int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM tenant_memberships
		WHERE tenant_id=$1 AND user_subject=$2 AND status='active'`, tenantID, subject).Scan(&count); err != nil {
		return Tenant{}, err
	}
	if count == 0 {
		return Tenant{}, ErrTenantNotMember
	}
	var tenant Tenant
	err = tx.QueryRow(ctx, `
		SELECT id,slug,name,status,subscription_plan_id,COALESCE(primary_country,''),COALESCE(primary_region,''),
		       configuration,created_at,updated_at FROM tenants WHERE id=$1`, tenantID).
		Scan(&tenant.ID, &tenant.Slug, &tenant.Name, &tenant.Status, &tenant.SubscriptionPlanID,
			&tenant.PrimaryCountry, &tenant.PrimaryRegion, &tenant.Configuration, &tenant.CreatedAt, &tenant.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	return tenant, err
}

func (s *PostgresStore) IsTenantOwner(ctx context.Context, tenantID, subject string) (bool, error) {
	tx, err := s.begin(ctx, tenantID, subject)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	var isOwner bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM tenant_memberships
			WHERE tenant_id=$1 AND user_subject=$2 AND role='tenant-owner' AND status='active'
		)`, tenantID, subject).Scan(&isOwner)
	return isOwner, err
}

func (s *PostgresStore) GetTenant(ctx context.Context, tenantID string) (Tenant, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Tenant{}, err
	}
	defer tx.Rollback(ctx)
	var tenant Tenant
	err = tx.QueryRow(ctx, `
		SELECT id,slug,name,status,subscription_plan_id,COALESCE(primary_country,''),COALESCE(primary_region,''),
		       configuration,created_at,updated_at FROM tenants WHERE id=$1`, tenantID).
		Scan(&tenant.ID, &tenant.Slug, &tenant.Name, &tenant.Status, &tenant.SubscriptionPlanID,
			&tenant.PrimaryCountry, &tenant.PrimaryRegion, &tenant.Configuration, &tenant.CreatedAt, &tenant.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	return tenant, err
}

func (s *PostgresStore) UpdateTenant(ctx context.Context, tenantID, name, country, region string, configuration map[string]interface{}) (Tenant, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Tenant{}, err
	}
	defer tx.Rollback(ctx)
	config, err := marshalJSON(configuration)
	if err != nil {
		return Tenant{}, err
	}
	var existingResidency string
	err = tx.QueryRow(ctx, `SELECT COALESCE(configuration->>'data_residency_region','')
		FROM tenants WHERE id=$1 FOR UPDATE`, tenantID).Scan(&existingResidency)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	if err != nil {
		return Tenant{}, err
	}
	requestedResidency, _ := configuration["data_residency_region"].(string)
	if strings.TrimSpace(requestedResidency) != strings.TrimSpace(existingResidency) &&
		strings.TrimSpace(requestedResidency) != "" {
		var enabled bool
		err = tx.QueryRow(ctx, `SELECT enabled FROM tenant_feature_entitlements
			WHERE tenant_id=$1 AND feature_code='regional_residency'`, tenantID).Scan(&enabled)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !enabled {
			return Tenant{}, ErrFeatureNotEntitled
		}
		if err != nil {
			return Tenant{}, err
		}
	}
	var tenant Tenant
	err = tx.QueryRow(ctx, `
		UPDATE tenants SET name=$2,primary_country=$3,primary_region=$4,configuration=$5,updated_at=NOW()
		WHERE id=$1
		RETURNING id,slug,name,status,subscription_plan_id,COALESCE(primary_country,''),COALESCE(primary_region,''),
		          configuration,created_at,updated_at`,
		tenantID, name, country, region, config).
		Scan(&tenant.ID, &tenant.Slug, &tenant.Name, &tenant.Status, &tenant.SubscriptionPlanID,
			&tenant.PrimaryCountry, &tenant.PrimaryRegion, &tenant.Configuration, &tenant.CreatedAt, &tenant.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	if err != nil {
		return Tenant{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Tenant{}, err
	}
	return tenant, nil
}

func (s *PostgresStore) ListOrganisations(ctx context.Context, tenantID string) ([]Organisation, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(parent_organisation_id,''),legal_name,display_name,
		       COALESCE(industry_code,''),COALESCE(industry_name,''),COALESCE(country,''),jurisdiction_codes,
		       COALESCE(company_number,''),COALESCE(tax_id,''),COALESCE(website,''),address,configuration,created_at,updated_at
		FROM organisations WHERE tenant_id=$1 ORDER BY display_name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var organisations []Organisation
	for rows.Next() {
		var organisation Organisation
		if err := rows.Scan(&organisation.ID, &organisation.TenantID, &organisation.ParentOrganisationID,
			&organisation.LegalName, &organisation.DisplayName, &organisation.IndustryCode,
			&organisation.IndustryName, &organisation.Country, &organisation.JurisdictionCodes,
			&organisation.CompanyNumber, &organisation.TaxID, &organisation.Website,
			&organisation.Address, &organisation.Configuration, &organisation.CreatedAt, &organisation.UpdatedAt); err != nil {
			return nil, err
		}
		organisations = append(organisations, organisation)
	}
	return organisations, rows.Err()
}

func (s *PostgresStore) CreateOrganisation(ctx context.Context, tenantID string, organisation Organisation) (Organisation, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Organisation{}, err
	}
	defer tx.Rollback(ctx)
	if err = ensureWithinPlanLimit(ctx, tx, tenantID, "organisations"); err != nil {
		return Organisation{}, err
	}
	if organisation.ParentOrganisationID != "" {
		if err = ensureOrganisationInTenant(ctx, tx, tenantID, organisation.ParentOrganisationID); err != nil {
			return Organisation{}, err
		}
	}
	address, err := marshalJSON(organisation.Address)
	if err != nil {
		return Organisation{}, err
	}
	config, err := marshalJSON(organisation.Configuration)
	if err != nil {
		return Organisation{}, err
	}
	organisation.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO organisations (id,tenant_id,parent_organisation_id,legal_name,display_name,industry_code,industry_name,country,jurisdiction_codes,company_number,tax_id,website,address,configuration)
		VALUES ($1,$2,NULLIF($3,''),$4,$5,$6,$7,NULLIF($8,''),$9,$10,$11,$12,$13,$14)
		RETURNING id,tenant_id,COALESCE(parent_organisation_id,''),legal_name,display_name,
		          COALESCE(industry_code,''),COALESCE(industry_name,''),COALESCE(country,''),jurisdiction_codes,
		          COALESCE(company_number,''),COALESCE(tax_id,''),COALESCE(website,''),address,configuration,created_at,updated_at`,
		organisation.ID, tenantID, organisation.ParentOrganisationID, organisation.LegalName, organisation.DisplayName,
		organisation.IndustryCode, organisation.IndustryName, organisation.Country, organisation.JurisdictionCodes,
		organisation.CompanyNumber, organisation.TaxID, organisation.Website, address, config).
		Scan(&organisation.ID, &organisation.TenantID, &organisation.ParentOrganisationID,
			&organisation.LegalName, &organisation.DisplayName, &organisation.IndustryCode,
			&organisation.IndustryName, &organisation.Country, &organisation.JurisdictionCodes,
			&organisation.CompanyNumber, &organisation.TaxID, &organisation.Website,
			&organisation.Address, &organisation.Configuration, &organisation.CreatedAt, &organisation.UpdatedAt)
	if err != nil {
		return Organisation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Organisation{}, err
	}
	return organisation, nil
}

func (s *PostgresStore) GetOrganisation(ctx context.Context, tenantID, organisationID string) (Organisation, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Organisation{}, err
	}
	defer tx.Rollback(ctx)
	var organisation Organisation
	err = tx.QueryRow(ctx, `
		SELECT id,tenant_id,COALESCE(parent_organisation_id,''),legal_name,display_name,
		       COALESCE(industry_code,''),COALESCE(industry_name,''),COALESCE(country,''),jurisdiction_codes,
		       COALESCE(company_number,''),COALESCE(tax_id,''),COALESCE(website,''),address,configuration,created_at,updated_at
		FROM organisations WHERE tenant_id=$1 AND id=$2`, tenantID, organisationID).
		Scan(&organisation.ID, &organisation.TenantID, &organisation.ParentOrganisationID,
			&organisation.LegalName, &organisation.DisplayName, &organisation.IndustryCode,
			&organisation.IndustryName, &organisation.Country, &organisation.JurisdictionCodes,
			&organisation.CompanyNumber, &organisation.TaxID, &organisation.Website,
			&organisation.Address, &organisation.Configuration, &organisation.CreatedAt, &organisation.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Organisation{}, ErrNotFound
	}
	return organisation, err
}

func (s *PostgresStore) UpdateOrganisation(ctx context.Context, tenantID string, organisation Organisation) (Organisation, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Organisation{}, err
	}
	defer tx.Rollback(ctx)
	var lockedTenantID string
	err = tx.QueryRow(ctx, "SELECT id FROM tenants WHERE id=$1 FOR UPDATE", tenantID).Scan(&lockedTenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Organisation{}, ErrNotFound
	}
	if err != nil {
		return Organisation{}, err
	}
	if err = ensureOrganisationParentDoesNotCreateCycle(
		ctx, tx, tenantID, organisation.ID, organisation.ParentOrganisationID,
	); err != nil {
		return Organisation{}, err
	}
	address, err := marshalJSON(organisation.Address)
	if err != nil {
		return Organisation{}, err
	}
	config, err := marshalJSON(organisation.Configuration)
	if err != nil {
		return Organisation{}, err
	}
	err = tx.QueryRow(ctx, `
		UPDATE organisations SET parent_organisation_id=NULLIF($3,''),legal_name=$4,display_name=$5,
		  industry_code=$6,industry_name=$7,country=NULLIF($8,''),jurisdiction_codes=$9,
		  company_number=$10,tax_id=$11,website=$12,address=$13,configuration=$14,updated_at=NOW()
		WHERE tenant_id=$1 AND id=$2
		RETURNING id,tenant_id,COALESCE(parent_organisation_id,''),legal_name,display_name,
		          COALESCE(industry_code,''),COALESCE(industry_name,''),COALESCE(country,''),jurisdiction_codes,
		          COALESCE(company_number,''),COALESCE(tax_id,''),COALESCE(website,''),address,configuration,created_at,updated_at`,
		tenantID, organisation.ID, organisation.ParentOrganisationID, organisation.LegalName,
		organisation.DisplayName, organisation.IndustryCode, organisation.IndustryName, organisation.Country,
		organisation.JurisdictionCodes, organisation.CompanyNumber, organisation.TaxID,
		organisation.Website, address, config).
		Scan(&organisation.ID, &organisation.TenantID, &organisation.ParentOrganisationID,
			&organisation.LegalName, &organisation.DisplayName, &organisation.IndustryCode,
			&organisation.IndustryName, &organisation.Country, &organisation.JurisdictionCodes,
			&organisation.CompanyNumber, &organisation.TaxID, &organisation.Website,
			&organisation.Address, &organisation.Configuration, &organisation.CreatedAt, &organisation.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Organisation{}, ErrNotFound
	}
	if err != nil {
		return Organisation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Organisation{}, err
	}
	return organisation, nil
}

func (s *PostgresStore) ListBranches(ctx context.Context, tenantID, organisationID string) ([]Branch, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,organisation_id,name,COALESCE(code,''),COALESCE(country,''),
		       jurisdiction_codes,address,active,created_at,updated_at
		FROM branches WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY name`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var branches []Branch
	for rows.Next() {
		var branch Branch
		if err := rows.Scan(&branch.ID, &branch.TenantID, &branch.OrganisationID, &branch.Name,
			&branch.Code, &branch.Country, &branch.JurisdictionCodes, &branch.Address,
			&branch.Active, &branch.CreatedAt, &branch.UpdatedAt); err != nil {
			return nil, err
		}
		branches = append(branches, branch)
	}
	return branches, rows.Err()
}

func (s *PostgresStore) CreateBranch(ctx context.Context, tenantID string, branch Branch) (Branch, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Branch{}, err
	}
	defer tx.Rollback(ctx)
	if err = ensureWithinPlanLimit(ctx, tx, tenantID, "branches"); err != nil {
		return Branch{}, err
	}
	if err = ensureOrganisationInTenant(ctx, tx, tenantID, branch.OrganisationID); err != nil {
		return Branch{}, err
	}
	address, err := marshalJSON(branch.Address)
	if err != nil {
		return Branch{}, err
	}
	branch.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO branches (id,tenant_id,organisation_id,name,code,country,jurisdiction_codes,address,active)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9)
		RETURNING id,tenant_id,organisation_id,name,COALESCE(code,''),COALESCE(country,''),
		          jurisdiction_codes,address,active,created_at,updated_at`,
		branch.ID, tenantID, branch.OrganisationID, branch.Name, branch.Code, branch.Country,
		branch.JurisdictionCodes, address, branch.Active).
		Scan(&branch.ID, &branch.TenantID, &branch.OrganisationID, &branch.Name, &branch.Code,
			&branch.Country, &branch.JurisdictionCodes, &branch.Address, &branch.Active,
			&branch.CreatedAt, &branch.UpdatedAt)
	if err != nil {
		return Branch{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Branch{}, err
	}
	return branch, nil
}

func (s *PostgresStore) ListDepartments(ctx context.Context, tenantID, organisationID string) ([]Department, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,organisation_id,COALESCE(parent_department_id,''),name,COALESCE(code,''),
		       COALESCE(branch_id,''),active,created_at,updated_at
		FROM departments WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY name`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var departments []Department
	for rows.Next() {
		var department Department
		if err := rows.Scan(&department.ID, &department.TenantID, &department.OrganisationID,
			&department.ParentDepartmentID, &department.Name, &department.Code,
			&department.BranchID, &department.Active, &department.CreatedAt, &department.UpdatedAt); err != nil {
			return nil, err
		}
		departments = append(departments, department)
	}
	return departments, rows.Err()
}

func (s *PostgresStore) CreateDepartment(ctx context.Context, tenantID string, department Department) (Department, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Department{}, err
	}
	defer tx.Rollback(ctx)
	if err = ensureWithinPlanLimit(ctx, tx, tenantID, "departments"); err != nil {
		return Department{}, err
	}
	if err = ensureOrganisationInTenant(ctx, tx, tenantID, department.OrganisationID); err != nil {
		return Department{}, err
	}
	if err = ensureBranchInOrganisation(ctx, tx, tenantID, department.OrganisationID, department.BranchID); err != nil {
		return Department{}, err
	}
	if err = ensureDepartmentInOrganisation(
		ctx, tx, tenantID, department.OrganisationID, department.ParentDepartmentID,
	); err != nil {
		return Department{}, err
	}
	department.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO departments (id,tenant_id,organisation_id,parent_department_id,name,code,branch_id,active)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6,NULLIF($7,''),$8)
		RETURNING id,tenant_id,organisation_id,COALESCE(parent_department_id,''),name,COALESCE(code,''),
		          COALESCE(branch_id,''),active,created_at,updated_at`,
		department.ID, tenantID, department.OrganisationID, department.ParentDepartmentID,
		department.Name, department.Code, department.BranchID, department.Active).
		Scan(&department.ID, &department.TenantID, &department.OrganisationID,
			&department.ParentDepartmentID, &department.Name, &department.Code,
			&department.BranchID, &department.Active, &department.CreatedAt, &department.UpdatedAt)
	if err != nil {
		return Department{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Department{}, err
	}
	return department, nil
}

func (s *PostgresStore) ListEmployees(ctx context.Context, tenantID, organisationID string) ([]Employee, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,organisation_id,COALESCE(department_id,''),COALESCE(branch_id,''),
		       COALESCE(external_identity_subject,''),email,COALESCE(first_name,''),COALESCE(last_name,''),
		       COALESCE(job_title,''),status,created_at,updated_at
		FROM employees WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY last_name,email`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var employees []Employee
	for rows.Next() {
		var employee Employee
		if err := rows.Scan(&employee.ID, &employee.TenantID, &employee.OrganisationID,
			&employee.DepartmentID, &employee.BranchID, &employee.ExternalIdentitySubject,
			&employee.Email, &employee.FirstName, &employee.LastName, &employee.JobTitle,
			&employee.Status, &employee.CreatedAt, &employee.UpdatedAt); err != nil {
			return nil, err
		}
		employees = append(employees, employee)
	}
	return employees, rows.Err()
}

func (s *PostgresStore) CreateEmployee(ctx context.Context, tenantID string, employee Employee) (Employee, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return Employee{}, err
	}
	defer tx.Rollback(ctx)
	if err = ensureWithinPlanLimit(ctx, tx, tenantID, "employees"); err != nil {
		return Employee{}, err
	}
	if err = ensureOrganisationInTenant(ctx, tx, tenantID, employee.OrganisationID); err != nil {
		return Employee{}, err
	}
	if err = ensureBranchInOrganisation(ctx, tx, tenantID, employee.OrganisationID, employee.BranchID); err != nil {
		return Employee{}, err
	}
	if err = ensureDepartmentInOrganisation(
		ctx, tx, tenantID, employee.OrganisationID, employee.DepartmentID,
	); err != nil {
		return Employee{}, err
	}
	employee.ID = uuid.NewString()
	if employee.Status == "" {
		employee.Status = "invited"
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO employees (id,tenant_id,organisation_id,department_id,branch_id,external_identity_subject,email,first_name,last_name,job_title,status)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,$8,$9,$10,$11)
		RETURNING id,tenant_id,organisation_id,COALESCE(department_id,''),COALESCE(branch_id,''),
		          COALESCE(external_identity_subject,''),email,COALESCE(first_name,''),COALESCE(last_name,''),
		          COALESCE(job_title,''),status,created_at,updated_at`,
		employee.ID, tenantID, employee.OrganisationID, employee.DepartmentID, employee.BranchID,
		employee.ExternalIdentitySubject, employee.Email, employee.FirstName, employee.LastName,
		employee.JobTitle, employee.Status).
		Scan(&employee.ID, &employee.TenantID, &employee.OrganisationID, &employee.DepartmentID,
			&employee.BranchID, &employee.ExternalIdentitySubject, &employee.Email,
			&employee.FirstName, &employee.LastName, &employee.JobTitle, &employee.Status,
			&employee.CreatedAt, &employee.UpdatedAt)
	if err != nil {
		return Employee{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Employee{}, err
	}
	return employee, nil
}

func (s *PostgresStore) ListPlans(ctx context.Context) ([]SubscriptionPlan, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id,code,name,max_organisations,max_branches,max_departments,max_employees,features
		FROM subscription_plans ORDER BY code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []SubscriptionPlan
	for rows.Next() {
		var plan SubscriptionPlan
		if err := rows.Scan(&plan.ID, &plan.Code, &plan.Name, &plan.MaxOrganisations,
			&plan.MaxBranches, &plan.MaxDepartments, &plan.MaxEmployees, &plan.Features); err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, rows.Err()
}

func (s *PostgresStore) ListEntitlements(ctx context.Context, tenantID string) ([]FeatureEntitlement, error) {
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT tenant_id,feature_code,enabled,source,configuration
		FROM tenant_feature_entitlements WHERE tenant_id=$1 ORDER BY feature_code`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entitlements []FeatureEntitlement
	for rows.Next() {
		var entitlement FeatureEntitlement
		if err := rows.Scan(&entitlement.TenantID, &entitlement.FeatureCode,
			&entitlement.Enabled, &entitlement.Source, &entitlement.Configuration); err != nil {
			return nil, err
		}
		entitlements = append(entitlements, entitlement)
	}
	return entitlements, rows.Err()
}
