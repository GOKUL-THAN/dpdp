package regulatory

import (
	"context"
	"encoding/json"
	"errors"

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

func (s *PostgresStore) ListJurisdictions(ctx context.Context) ([]Jurisdiction, error) {
	rows, err := s.Pool.Query(ctx, `SELECT code,name,COALESCE(region,''),status FROM jurisdictions ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jurisdictions []Jurisdiction
	for rows.Next() {
		var jurisdiction Jurisdiction
		if err := rows.Scan(&jurisdiction.Code, &jurisdiction.Name, &jurisdiction.Region, &jurisdiction.Status); err != nil {
			return nil, err
		}
		jurisdictions = append(jurisdictions, jurisdiction)
	}
	return jurisdictions, rows.Err()
}

func (s *PostgresStore) ListAuthorities(ctx context.Context, jurisdictionCode string) ([]Authority, error) {
	query := `SELECT id, jurisdiction_code, name, COALESCE(official_url,''), active FROM regulatory_authorities WHERE active=true`
	args := []interface{}{}
	if jurisdictionCode != "" {
		query += ` AND jurisdiction_code=$1`
		args = append(args, jurisdictionCode)
	}
	query += ` ORDER BY name`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var authorities []Authority
	for rows.Next() {
		var authority Authority
		if err := rows.Scan(&authority.ID, &authority.JurisdictionCode, &authority.Name, &authority.OfficialURL, &authority.Active); err != nil {
			return nil, err
		}
		authorities = append(authorities, authority)
	}
	return authorities, rows.Err()
}

func (s *PostgresStore) ListSources(ctx context.Context, jurisdictionCode string) ([]OfficialSource, error) {
	query := `SELECT id,jurisdiction_code,COALESCE(authority_id,''),title,source_type,official_url,language_code,verified
	          FROM official_legal_sources WHERE 1=1`
	args := []interface{}{}
	if jurisdictionCode != "" {
		query += ` AND jurisdiction_code=$1`
		args = append(args, jurisdictionCode)
	}
	query += ` ORDER BY title`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sources []OfficialSource
	for rows.Next() {
		var source OfficialSource
		if err := rows.Scan(&source.ID, &source.JurisdictionCode, &source.AuthorityID, &source.Title,
			&source.SourceType, &source.OfficialURL, &source.LanguageCode, &source.Verified); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

func (s *PostgresStore) ListRegulations(ctx context.Context, jurisdictionCode string) ([]Regulation, error) {
	query := `SELECT id,jurisdiction_code,COALESCE(authority_id,''),COALESCE(official_source_id,''),name,
	                 COALESCE(short_name,''),regulation_type,status,review_status,
	                 publication_date,effective_date,expiry_date,repeal_date
	          FROM regulations WHERE 1=1`
	args := []interface{}{}
	if jurisdictionCode != "" {
		query += ` AND jurisdiction_code=$1`
		args = append(args, jurisdictionCode)
	}
	query += ` ORDER BY name`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var regulations []Regulation
	for rows.Next() {
		var regulation Regulation
		if err := rows.Scan(&regulation.ID, &regulation.JurisdictionCode, &regulation.AuthorityID,
			&regulation.OfficialSourceID, &regulation.Name, &regulation.ShortName,
			&regulation.RegulationType, &regulation.Status, &regulation.ReviewStatus,
			&regulation.PublicationDate, &regulation.EffectiveDate, &regulation.ExpiryDate,
			&regulation.RepealDate); err != nil {
			return nil, err
		}
		regulations = append(regulations, regulation)
	}
	return regulations, rows.Err()
}

func (s *PostgresStore) CreateVersion(ctx context.Context, version RegulationVersion) (RegulationVersion, error) {
	version.ID = uuid.NewString()
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO regulation_versions
		    (id,regulation_id,version_label,official_source_id,document_url,document_sha256,effective_date,review_status,status,amendment_of)
		VALUES ($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),$7,'draft','draft',NULLIF($8,''))
		RETURNING id,regulation_id,version_label,COALESCE(official_source_id,''),COALESCE(document_url,''),
		          COALESCE(document_sha256,''),effective_date,review_status,status,COALESCE(amendment_of,'')`,
		version.ID, version.RegulationID, version.VersionLabel, version.OfficialSourceID,
		version.DocumentURL, version.DocumentSHA256, version.EffectiveDate, version.AmendmentOf).
		Scan(&version.ID, &version.RegulationID, &version.VersionLabel, &version.OfficialSourceID,
			&version.DocumentURL, &version.DocumentSHA256, &version.EffectiveDate,
			&version.ReviewStatus, &version.Status, &version.AmendmentOf)
	return version, err
}

func (s *PostgresStore) ListVersions(ctx context.Context, regulationID string) ([]RegulationVersion, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id,regulation_id,version_label,COALESCE(official_source_id,''),COALESCE(document_url,''),
		       COALESCE(document_sha256,''),effective_date,review_status,status,COALESCE(amendment_of,'')
		FROM regulation_versions WHERE regulation_id=$1 ORDER BY effective_date DESC NULLS LAST,created_at DESC`, regulationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []RegulationVersion
	for rows.Next() {
		var version RegulationVersion
		if err := rows.Scan(&version.ID, &version.RegulationID, &version.VersionLabel,
			&version.OfficialSourceID, &version.DocumentURL, &version.DocumentSHA256,
			&version.EffectiveDate, &version.ReviewStatus, &version.Status,
			&version.AmendmentOf); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func (s *PostgresStore) CreateProvision(ctx context.Context, provision LegalProvision) (LegalProvision, error) {
	provision.ID = uuid.NewString()
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO legal_provisions
		    (id,regulation_version_id,provision_key,provision_label,official_url,source_text_excerpt,review_status,status)
		VALUES ($1,$2,$3,$4,$5,$6,'draft','draft')
		RETURNING id,regulation_version_id,provision_key,provision_label,official_url,source_text_excerpt,review_status,status`,
		provision.ID, provision.RegulationVersionID, provision.ProvisionKey, provision.ProvisionLabel,
		provision.OfficialURL, provision.SourceTextExcerpt).
		Scan(&provision.ID, &provision.RegulationVersionID, &provision.ProvisionKey,
			&provision.ProvisionLabel, &provision.OfficialURL, &provision.SourceTextExcerpt,
			&provision.ReviewStatus, &provision.Status)
	return provision, err
}

func (s *PostgresStore) CreateAmendment(ctx context.Context, amendment Amendment) (Amendment, error) {
	amendment.ID = uuid.NewString()
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO regulation_amendments
		    (id,regulation_id,from_version_id,to_version_id,amendment_source_id,title,publication_date,effective_date,repealed,review_status)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),$6,$7,$8,$9,'draft')
		RETURNING id,regulation_id,COALESCE(from_version_id,''),COALESCE(to_version_id,''),
		          COALESCE(amendment_source_id,''),title,publication_date,effective_date,repealed,review_status`,
		amendment.ID, amendment.RegulationID, amendment.FromVersionID, amendment.ToVersionID,
		amendment.AmendmentSourceID, amendment.Title, amendment.PublicationDate,
		amendment.EffectiveDate, amendment.Repealed).
		Scan(&amendment.ID, &amendment.RegulationID, &amendment.FromVersionID,
			&amendment.ToVersionID, &amendment.AmendmentSourceID, &amendment.Title,
			&amendment.PublicationDate, &amendment.EffectiveDate,
			&amendment.Repealed, &amendment.ReviewStatus)
	return amendment, err
}

func (s *PostgresStore) CreateRule(ctx context.Context, rule ApplicabilityRule) (ApplicabilityRule, error) {
	rule.ID = uuid.NewString()
	conditions, _ := json.Marshal(rule.Conditions)
	template, _ := json.Marshal(rule.ObligationTemplate)
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO applicability_rules
		    (id,jurisdiction_code,regulation_id,industry_code,rule_key,conditions,obligation_template,review_status,status)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,$7,'draft','draft')
		RETURNING id,jurisdiction_code,COALESCE(regulation_id,''),COALESCE(industry_code,''),
		          rule_key,conditions,obligation_template,review_status,status`,
		rule.ID, rule.JurisdictionCode, rule.RegulationID, rule.IndustryCode,
		rule.RuleKey, conditions, template).
		Scan(&rule.ID, &rule.JurisdictionCode, &rule.RegulationID, &rule.IndustryCode,
			&rule.RuleKey, &rule.Conditions, &rule.ObligationTemplate,
			&rule.ReviewStatus, &rule.Status)
	return rule, err
}

func (s *PostgresStore) approveTarget(ctx context.Context, targetType, targetID, reviewer, rationale string, approved bool) error {
	decision := "rejected"
	reviewStatus := "rejected"
	if approved {
		decision = "approved"
		reviewStatus = "approved"
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO regulatory_reviews (id,target_type,target_id,reviewer_subject,decision,rationale,decided_at)
		VALUES ($1,$2,$3,$4,$5,$6,NOW())`,
		uuid.NewString(), targetType, targetID, reviewer, decision, rationale)
	if err != nil {
		return err
	}
	switch targetType {
	case "regulation":
		_, err = s.Pool.Exec(ctx, `UPDATE regulations SET review_status=$2,reviewed_by=$3,reviewed_at=NOW() WHERE id=$1`,
			targetID, reviewStatus, reviewer)
	case "version":
		_, err = s.Pool.Exec(ctx, `UPDATE regulation_versions SET review_status=$2,reviewed_by=$3,reviewed_at=NOW() WHERE id=$1`,
			targetID, reviewStatus, reviewer)
	case "provision":
		_, err = s.Pool.Exec(ctx, `UPDATE legal_provisions SET review_status=$2,reviewed_by=$3,reviewed_at=NOW() WHERE id=$1`,
			targetID, reviewStatus, reviewer)
	case "rule":
		_, err = s.Pool.Exec(ctx, `UPDATE applicability_rules SET review_status=$2,reviewed_by=$3,reviewed_at=NOW() WHERE id=$1`,
			targetID, reviewStatus, reviewer)
	case "obligation":
		_, err = s.Pool.Exec(ctx, `UPDATE regulatory_obligations SET review_status=$2,reviewed_by=$3,reviewed_at=NOW() WHERE id=$1`,
			targetID, reviewStatus, reviewer)
	default:
		return ErrNotFound
	}
	return err
}

func (s *PostgresStore) ApproveReview(ctx context.Context, targetType, targetID, reviewer, rationale string) error {
	return s.approveTarget(ctx, targetType, targetID, reviewer, rationale, true)
}

func (s *PostgresStore) RejectReview(ctx context.Context, targetType, targetID, reviewer, rationale string) error {
	return s.approveTarget(ctx, targetType, targetID, reviewer, rationale, false)
}

func (s *PostgresStore) ActivateVersion(ctx context.Context, versionID string) (RegulationVersion, error) {
	var version RegulationVersion
	err := s.Pool.QueryRow(ctx, `
		UPDATE regulation_versions SET status='active',updated_at=NOW()
		WHERE id=$1
		RETURNING id,regulation_id,version_label,COALESCE(official_source_id,''),COALESCE(document_url,''),
		          COALESCE(document_sha256,''),effective_date,review_status,status,COALESCE(amendment_of,'')`,
		versionID).
		Scan(&version.ID, &version.RegulationID, &version.VersionLabel,
			&version.OfficialSourceID, &version.DocumentURL, &version.DocumentSHA256,
			&version.EffectiveDate, &version.ReviewStatus, &version.Status, &version.AmendmentOf)
	if errors.Is(err, pgx.ErrNoRows) {
		return RegulationVersion{}, ErrNotFound
	}
	return version, err
}

func (s *PostgresStore) CreateAssessment(ctx context.Context, tenantID string, assessment ApplicabilityAssessment) (ApplicabilityAssessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ApplicabilityAssessment{}, err
	}
	defer tx.Rollback(ctx)
	assessment.ID = uuid.NewString()
	assessment.TenantID = tenantID
	evidence, err := json.Marshal(assessment.Evidence)
	if err != nil {
		return ApplicabilityAssessment{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO tenant_applicability_assessments
		    (id,tenant_id,organisation_id,jurisdiction_code,industry_code,regulation_id,applicable,confidence,evidence,review_status)
		VALUES ($1,$2,NULLIF($3,''),$4,NULLIF($5,''),NULLIF($6,''),$7,NULLIF($8,''),$9,'draft')
		RETURNING id,tenant_id,COALESCE(organisation_id,''),jurisdiction_code,COALESCE(industry_code,''),
		          COALESCE(regulation_id,''),applicable,COALESCE(confidence,''),evidence,review_status,COALESCE(reviewed_by,'')`,
		assessment.ID, tenantID, assessment.OrganisationID, assessment.JurisdictionCode,
		assessment.IndustryCode, assessment.RegulationID, assessment.Applicable,
		assessment.Confidence, evidence).
		Scan(&assessment.ID, &assessment.TenantID, &assessment.OrganisationID,
			&assessment.JurisdictionCode, &assessment.IndustryCode, &assessment.RegulationID,
			&assessment.Applicable, &assessment.Confidence, &assessment.Evidence,
			&assessment.ReviewStatus, &assessment.ReviewedBy)
	if err != nil {
		return ApplicabilityAssessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ApplicabilityAssessment{}, err
	}
	return assessment, nil
}

func (s *PostgresStore) ListAssessments(ctx context.Context, tenantID string) ([]ApplicabilityAssessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(organisation_id,''),jurisdiction_code,COALESCE(industry_code,''),
		       COALESCE(regulation_id,''),applicable,COALESCE(confidence,''),evidence,review_status,COALESCE(reviewed_by,'')
		FROM tenant_applicability_assessments WHERE tenant_id=$1 ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var assessments []ApplicabilityAssessment
	for rows.Next() {
		var assessment ApplicabilityAssessment
		if err := rows.Scan(&assessment.ID, &assessment.TenantID, &assessment.OrganisationID,
			&assessment.JurisdictionCode, &assessment.IndustryCode, &assessment.RegulationID,
			&assessment.Applicable, &assessment.Confidence, &assessment.Evidence,
			&assessment.ReviewStatus, &assessment.ReviewedBy); err != nil {
			return nil, err
		}
		assessments = append(assessments, assessment)
	}
	return assessments, rows.Err()
}

func (s *PostgresStore) CreateObligation(ctx context.Context, tenantID string, obligation RegulatoryObligation) (RegulatoryObligation, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RegulatoryObligation{}, err
	}
	defer tx.Rollback(ctx)
	obligation.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO regulatory_obligations
		    (id,tenant_id,organisation_id,jurisdiction_code,regulation_id,provision_id,obligation_key,title,description,source_url,review_status,status)
		VALUES ($1,$2,NULLIF($3,''),$4,NULLIF($5,''),NULLIF($6,''),$7,$8,$9,$10,'draft','draft')
		RETURNING id,tenant_id,COALESCE(organisation_id,''),jurisdiction_code,COALESCE(regulation_id,''),
		          COALESCE(provision_id,''),obligation_key,title,COALESCE(description,''),COALESCE(source_url,''),
		          review_status,COALESCE(reviewed_by,''),status`,
		obligation.ID, tenantID, obligation.OrganisationID, obligation.JurisdictionCode,
		obligation.RegulationID, obligation.ProvisionID, obligation.ObligationKey,
		obligation.Title, obligation.Description, obligation.SourceURL).
		Scan(&obligation.ID, &obligation.TenantID, &obligation.OrganisationID,
			&obligation.JurisdictionCode, &obligation.RegulationID, &obligation.ProvisionID,
			&obligation.ObligationKey, &obligation.Title, &obligation.Description,
			&obligation.SourceURL, &obligation.ReviewStatus, &obligation.ReviewedBy, &obligation.Status)
	if err != nil {
		return RegulatoryObligation{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return RegulatoryObligation{}, err
	}
	return obligation, nil
}

func (s *PostgresStore) ListObligations(ctx context.Context, tenantID string) ([]RegulatoryObligation, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(organisation_id,''),jurisdiction_code,COALESCE(regulation_id,''),
		       COALESCE(provision_id,''),obligation_key,title,COALESCE(description,''),COALESCE(source_url,''),
		       review_status,COALESCE(reviewed_by,''),status
		FROM regulatory_obligations WHERE tenant_id=$1 ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var obligations []RegulatoryObligation
	for rows.Next() {
		var obligation RegulatoryObligation
		if err := rows.Scan(&obligation.ID, &obligation.TenantID, &obligation.OrganisationID,
			&obligation.JurisdictionCode, &obligation.RegulationID, &obligation.ProvisionID,
			&obligation.ObligationKey, &obligation.Title, &obligation.Description,
			&obligation.SourceURL, &obligation.ReviewStatus, &obligation.ReviewedBy,
			&obligation.Status); err != nil {
			return nil, err
		}
		obligations = append(obligations, obligation)
	}
	return obligations, rows.Err()
}

func (s *PostgresStore) CreateDeadline(ctx context.Context, tenantID string, deadline RegulatoryDeadline) (RegulatoryDeadline, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RegulatoryDeadline{}, err
	}
	defer tx.Rollback(ctx)
	deadline.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO regulatory_deadlines
		    (id,tenant_id,organisation_id,obligation_id,jurisdiction_code,title,due_date,recurring_rule,status,source_url)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,$7,NULLIF($8,''),'open',$9)
		RETURNING id,tenant_id,COALESCE(organisation_id,''),COALESCE(obligation_id,''),
		          jurisdiction_code,title,due_date,COALESCE(recurring_rule,''),status,COALESCE(source_url,'')`,
		deadline.ID, tenantID, deadline.OrganisationID, deadline.ObligationID,
		deadline.JurisdictionCode, deadline.Title, deadline.DueDate,
		deadline.RecurringRule, deadline.SourceURL).
		Scan(&deadline.ID, &deadline.TenantID, &deadline.OrganisationID, &deadline.ObligationID,
			&deadline.JurisdictionCode, &deadline.Title, &deadline.DueDate,
			&deadline.RecurringRule, &deadline.Status, &deadline.SourceURL)
	if err != nil {
		return RegulatoryDeadline{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return RegulatoryDeadline{}, err
	}
	return deadline, nil
}

func (s *PostgresStore) ListDeadlines(ctx context.Context, tenantID string) ([]RegulatoryDeadline, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(organisation_id,''),COALESCE(obligation_id,''),jurisdiction_code,
		       title,due_date,COALESCE(recurring_rule,''),status,COALESCE(source_url,'')
		FROM regulatory_deadlines WHERE tenant_id=$1 ORDER BY due_date NULLS LAST,created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var deadlines []RegulatoryDeadline
	for rows.Next() {
		var deadline RegulatoryDeadline
		if err := rows.Scan(&deadline.ID, &deadline.TenantID, &deadline.OrganisationID,
			&deadline.ObligationID, &deadline.JurisdictionCode, &deadline.Title,
			&deadline.DueDate, &deadline.RecurringRule, &deadline.Status,
			&deadline.SourceURL); err != nil {
			return nil, err
		}
		deadlines = append(deadlines, deadline)
	}
	return deadlines, rows.Err()
}

func (s *PostgresStore) CreateChange(ctx context.Context, change RegulatoryChange) (RegulatoryChange, error) {
	change.ID = uuid.NewString()
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO regulatory_changes
		    (id,jurisdiction_code,regulation_id,source_id,change_type,summary,review_status,status)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5,$6,'draft','open')
		RETURNING id,jurisdiction_code,COALESCE(regulation_id,''),COALESCE(source_id,''),
		          change_type,COALESCE(summary,''),review_status,status`,
		change.ID, change.JurisdictionCode, change.RegulationID, change.SourceID,
		change.ChangeType, change.Summary).
		Scan(&change.ID, &change.JurisdictionCode, &change.RegulationID, &change.SourceID,
			&change.ChangeType, &change.Summary, &change.ReviewStatus, &change.Status)
	return change, err
}

func (s *PostgresStore) ListChanges(ctx context.Context, jurisdictionCode string) ([]RegulatoryChange, error) {
	query := `SELECT id,jurisdiction_code,COALESCE(regulation_id,''),COALESCE(source_id,''),
	                 change_type,COALESCE(summary,''),review_status,status
	          FROM regulatory_changes WHERE 1=1`
	args := []interface{}{}
	if jurisdictionCode != "" {
		query += ` AND jurisdiction_code=$1`
		args = append(args, jurisdictionCode)
	}
	query += ` ORDER BY detected_at DESC`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []RegulatoryChange
	for rows.Next() {
		var change RegulatoryChange
		if err := rows.Scan(&change.ID, &change.JurisdictionCode, &change.RegulationID,
			&change.SourceID, &change.ChangeType, &change.Summary,
			&change.ReviewStatus, &change.Status); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

func (s *PostgresStore) NotifyChange(ctx context.Context, tenantID, organisationID, recipientSubject, changeID string) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO regulatory_change_notifications
		    (id,tenant_id,organisation_id,change_id,recipient_subject,channel,status)
		VALUES ($1,$2,NULLIF($3,''),$4,NULLIF($5,''),'in_app','pending')`,
		uuid.NewString(), tenantID, organisationID, changeID, recipientSubject)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
