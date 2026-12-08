package consent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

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

func (s *PostgresStore) ListPurposes(ctx context.Context, tenantID, organisationID string) ([]Purpose, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,purpose_code,purpose_name,COALESCE(description,''),
		processing_authority,jurisdiction_codes,consent_expiry_days,active,created_at
		FROM privacy_purposes WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY purpose_name`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	purposes := make([]Purpose, 0)
	for rows.Next() {
		var purpose Purpose
		if err = rows.Scan(&purpose.ID, &purpose.OrganisationID, &purpose.PurposeCode, &purpose.PurposeName,
			&purpose.Description, &purpose.ProcessingAuthority, &purpose.JurisdictionCodes,
			&purpose.ConsentExpiryDays, &purpose.Active, &purpose.CreatedAt); err != nil {
			return nil, err
		}
		purposes = append(purposes, purpose)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return purposes, tx.Commit(ctx)
}

func (s *PostgresStore) CreatePurpose(ctx context.Context, tenantID string, purpose Purpose) (Purpose, error) {
	if err := ValidatePurpose(purpose); err != nil {
		return Purpose{}, err
	}
	if purpose.JurisdictionCodes == nil {
		purpose.JurisdictionCodes = []string{}
	}
	purpose.ID = uuid.NewString()
	purpose.Active = true
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Purpose{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO privacy_purposes
		(id,tenant_id,organisation_id,purpose_code,purpose_name,description,processing_authority,
		 jurisdiction_codes,consent_expiry_days,created_by)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9,NULLIF($10,''))
		RETURNING created_at`, purpose.ID, tenantID, purpose.OrganisationID, purpose.PurposeCode,
		purpose.PurposeName, purpose.Description, purpose.ProcessingAuthority,
		purpose.JurisdictionCodes, purpose.ConsentExpiryDays, purpose.CreatedBy).Scan(&purpose.CreatedAt)
	if err != nil {
		return Purpose{}, err
	}
	return purpose, tx.Commit(ctx)
}

func (s *PostgresStore) ListRules(ctx context.Context, tenantID, organisationID string) ([]JurisdictionRule, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,jurisdiction_code,rule_code,mechanism_code,
		supported_authorities,preference_codes,supported_choices,effective_from,effective_to,
		COALESCE(official_source_url,''),review_status,COALESCE(reviewed_by,''),active,configuration,created_at
		FROM privacy_jurisdiction_rules WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY jurisdiction_code,rule_code`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := make([]JurisdictionRule, 0)
	for rows.Next() {
		var rule JurisdictionRule
		var configuration []byte
		if err = rows.Scan(&rule.ID, &rule.OrganisationID, &rule.JurisdictionCode, &rule.RuleCode,
			&rule.MechanismCode, &rule.SupportedAuthorities, &rule.PreferenceCodes, &rule.SupportedChoices,
			&rule.EffectiveFrom, &rule.EffectiveTo, &rule.OfficialSourceURL, &rule.ReviewStatus,
			&rule.ReviewedBy, &rule.Active, &configuration, &rule.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(configuration, &rule.Configuration); err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return rules, tx.Commit(ctx)
}

func (s *PostgresStore) CreateRule(ctx context.Context, tenantID string, rule JurisdictionRule) (JurisdictionRule, error) {
	if err := ValidateRule(rule); err != nil {
		return JurisdictionRule{}, err
	}
	if rule.Configuration == nil {
		rule.Configuration = map[string]interface{}{}
	}
	rule.ID = uuid.NewString()
	rule.ReviewStatus = "draft"
	rule.Active = false
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return JurisdictionRule{}, err
	}
	defer tx.Rollback(ctx)
	configuration, err := json.Marshal(rule.Configuration)
	if err != nil {
		return JurisdictionRule{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO privacy_jurisdiction_rules
		(id,tenant_id,organisation_id,jurisdiction_code,rule_code,mechanism_code,supported_authorities,
		 preference_codes,supported_choices,effective_from,effective_to,official_source_url,
		 review_status,configuration,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,''),'draft',$13,NULLIF($14,''))
		RETURNING created_at`, rule.ID, tenantID, rule.OrganisationID, rule.JurisdictionCode,
		rule.RuleCode, rule.MechanismCode, rule.SupportedAuthorities, rule.PreferenceCodes,
		rule.SupportedChoices, rule.EffectiveFrom, rule.EffectiveTo, rule.OfficialSourceURL,
		configuration, rule.CreatedBy).Scan(&rule.CreatedAt)
	if err != nil {
		return JurisdictionRule{}, err
	}
	return rule, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewRule(ctx context.Context, tenantID, id, reviewer string, approved bool) (JurisdictionRule, error) {
	status := "rejected"
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return JurisdictionRule{}, err
	}
	defer tx.Rollback(ctx)
	if approved {
		status = "approved"
		var sourceURL string
		if err := tx.QueryRow(ctx, `SELECT official_source_url FROM privacy_jurisdiction_rules
			WHERE tenant_id=$1 AND id=$2`, tenantID, id).Scan(&sourceURL); err != nil {
			return JurisdictionRule{}, err
		}
		if err := validateSourceURL(sourceURL); err != nil {
			return JurisdictionRule{}, err
		}
	}
	var rule JurisdictionRule
	var configuration []byte
	err = tx.QueryRow(ctx, `UPDATE privacy_jurisdiction_rules SET review_status=$1,reviewed_by=$2,
		reviewed_at=NOW(),updated_at=NOW(),active=false
		WHERE tenant_id=$3 AND id=$4 AND ($1 <> 'approved' OR official_source_url LIKE 'https://%')
		RETURNING id,organisation_id,jurisdiction_code,rule_code,mechanism_code,supported_authorities,
		preference_codes,supported_choices,effective_from,effective_to,COALESCE(official_source_url,''),
		review_status,COALESCE(reviewed_by,''),active,configuration,created_at`,
		status, reviewer, tenantID, id).Scan(&rule.ID, &rule.OrganisationID, &rule.JurisdictionCode,
		&rule.RuleCode, &rule.MechanismCode, &rule.SupportedAuthorities, &rule.PreferenceCodes,
		&rule.SupportedChoices, &rule.EffectiveFrom, &rule.EffectiveTo, &rule.OfficialSourceURL,
		&rule.ReviewStatus, &rule.ReviewedBy, &rule.Active, &configuration, &rule.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return JurisdictionRule{}, ErrNotFound
	}
	if err != nil {
		return JurisdictionRule{}, err
	}
	if err = json.Unmarshal(configuration, &rule.Configuration); err != nil {
		return JurisdictionRule{}, err
	}
	return rule, tx.Commit(ctx)
}

func (s *PostgresStore) ActivateRule(ctx context.Context, tenantID, id string, active bool) (JurisdictionRule, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return JurisdictionRule{}, err
	}
	defer tx.Rollback(ctx)
	var rule JurisdictionRule
	var configuration []byte
	err = tx.QueryRow(ctx, `UPDATE privacy_jurisdiction_rules SET active=$1,updated_at=NOW()
		WHERE tenant_id=$2 AND id=$3 AND ($1=false OR review_status='approved')
		RETURNING id,organisation_id,jurisdiction_code,rule_code,mechanism_code,supported_authorities,
		preference_codes,supported_choices,effective_from,effective_to,COALESCE(official_source_url,''),
		review_status,COALESCE(reviewed_by,''),active,configuration,created_at`,
		active, tenantID, id).Scan(&rule.ID, &rule.OrganisationID, &rule.JurisdictionCode,
		&rule.RuleCode, &rule.MechanismCode, &rule.SupportedAuthorities, &rule.PreferenceCodes,
		&rule.SupportedChoices, &rule.EffectiveFrom, &rule.EffectiveTo, &rule.OfficialSourceURL,
		&rule.ReviewStatus, &rule.ReviewedBy, &rule.Active, &configuration, &rule.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return JurisdictionRule{}, ErrNotFound
	}
	if err != nil {
		return JurisdictionRule{}, err
	}
	if err = json.Unmarshal(configuration, &rule.Configuration); err != nil {
		return JurisdictionRule{}, err
	}
	return rule, tx.Commit(ctx)
}

func (s *PostgresStore) ListNotices(ctx context.Context, tenantID, organisationID string) ([]Notice, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT n.id,n.organisation_id,n.notice_code,n.version,n.title,COALESCE(n.notice_url,''),
		n.content_text,n.content_hash,n.jurisdiction_codes,n.language_code,COALESCE(n.template_id::text,''),
		ARRAY(SELECT p.purpose_id::text FROM privacy_notice_purposes p
			WHERE p.tenant_id=n.tenant_id AND p.notice_id=n.id),
		ARRAY(SELECT a.activity_asset_id::text FROM privacy_notice_processing_activities a
			WHERE a.tenant_id=n.tenant_id AND a.notice_id=n.id),
		ARRAY(SELECT t.language_code FROM privacy_notice_translations t
			WHERE t.tenant_id=n.tenant_id AND t.notice_id=n.id
			UNION SELECT n.language_code),
		n.effective_from,n.status,n.review_status,COALESCE(n.reviewed_by,''),COALESCE(n.review_notes,''),
		COALESCE(n.published_by,''),n.published_at,n.created_at
		FROM privacy_notices n WHERE n.tenant_id=$1 AND n.organisation_id=$2 ORDER BY n.notice_code,n.version DESC`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notices := make([]Notice, 0)
	for rows.Next() {
		var notice Notice
		if err = rows.Scan(&notice.ID, &notice.OrganisationID, &notice.NoticeCode, &notice.Version,
			&notice.Title, &notice.NoticeURL, &notice.Content, &notice.ContentHash, &notice.JurisdictionCodes,
			&notice.LanguageCode, &notice.TemplateID, &notice.PurposeIDs, &notice.ActivityAssetIDs,
			&notice.Locales, &notice.EffectiveFrom, &notice.Status, &notice.ReviewStatus,
			&notice.ReviewedBy, &notice.ReviewNotes, &notice.PublishedBy, &notice.PublishedAt,
			&notice.CreatedAt); err != nil {
			return nil, err
		}
		notices = append(notices, notice)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return notices, tx.Commit(ctx)
}

func (s *PostgresStore) CreateNotice(ctx context.Context, tenantID string, notice Notice) (Notice, error) {
	if notice.LanguageCode == "" {
		notice.LanguageCode = "en"
	}
	if notice.JurisdictionCodes == nil {
		notice.JurisdictionCodes = []string{}
	}
	if notice.PurposeIDs == nil {
		notice.PurposeIDs = []string{}
	}
	if notice.ActivityAssetIDs == nil {
		notice.ActivityAssetIDs = []string{}
	}
	notice.ID = uuid.NewString()
	notice.Status = "draft"
	notice.ReviewStatus = "draft"
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Notice{}, err
	}
	defer tx.Rollback(ctx)
	if notice.TemplateID != "" {
		var templateContent string
		err = tx.QueryRow(ctx, `SELECT content_text FROM privacy_notice_templates
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND language_code=$4
			  AND jurisdiction_code=ANY($5) AND review_status='approved'`,
			tenantID, notice.OrganisationID, notice.TemplateID, notice.LanguageCode,
			notice.JurisdictionCodes).Scan(&templateContent)
		if errors.Is(err, pgx.ErrNoRows) {
			return Notice{}, errors.New("approved template not found for notice language and jurisdiction")
		}
		if err != nil {
			return Notice{}, err
		}
		if notice.Content == "" {
			notice.Content = templateContent
			hash := sha256.Sum256([]byte(notice.Content))
			notice.ContentHash = hex.EncodeToString(hash[:])
		}
	}
	if err := ValidateNotice(notice); err != nil {
		return Notice{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO privacy_notices
		(id,tenant_id,organisation_id,notice_code,version,title,notice_url,content_text,content_hash,
		 jurisdiction_codes,effective_from,created_by,language_code,template_id)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9,$10,$11,NULLIF($12,''),$13,NULLIF($14,''))
		RETURNING created_at`, notice.ID, tenantID, notice.OrganisationID, notice.NoticeCode,
		notice.Version, notice.Title, notice.NoticeURL, notice.Content, notice.ContentHash,
		notice.JurisdictionCodes, notice.EffectiveFrom, notice.CreatedBy, notice.LanguageCode,
		notice.TemplateID).Scan(&notice.CreatedAt)
	if err != nil {
		return Notice{}, err
	}
	for _, purposeID := range notice.PurposeIDs {
		if _, err = tx.Exec(ctx, `INSERT INTO privacy_notice_purposes
			(tenant_id,organisation_id,notice_id,purpose_id) VALUES ($1,$2,$3,$4)`,
			tenantID, notice.OrganisationID, notice.ID, purposeID); err != nil {
			return Notice{}, err
		}
	}
	for _, assetID := range notice.ActivityAssetIDs {
		if _, err = tx.Exec(ctx, `INSERT INTO privacy_notice_processing_activities
			(tenant_id,organisation_id,notice_id,activity_asset_id) VALUES ($1,$2,$3,$4)`,
			tenantID, notice.OrganisationID, notice.ID, assetID); err != nil {
			return Notice{}, err
		}
	}
	notice.Locales = []string{notice.LanguageCode}
	return notice, tx.Commit(ctx)
}

func (s *PostgresStore) UpdateNoticeDraft(ctx context.Context, tenantID, actor string, notice Notice) (Notice, error) {
	if notice.LanguageCode == "" {
		notice.LanguageCode = "en"
	}
	hash := sha256.Sum256([]byte(notice.Content))
	notice.ContentHash = hex.EncodeToString(hash[:])
	if err := ValidateNotice(notice); err != nil {
		return Notice{}, err
	}
	if notice.JurisdictionCodes == nil {
		notice.JurisdictionCodes = []string{}
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Notice{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `UPDATE privacy_notices SET title=$1,notice_url=NULLIF($2,''),
		content_text=$3,content_hash=$4,jurisdiction_codes=$5,language_code=$6,
		template_id=NULLIF($7,''),review_status='draft',reviewed_by=NULL,reviewed_at=NULL,
		review_notes=NULL,created_by=COALESCE(created_by,NULLIF($8,''))
		WHERE tenant_id=$9 AND organisation_id=$10 AND id=$11
		  AND status='draft' AND review_status IN ('draft','rejected')
		RETURNING id,organisation_id,notice_code,version,title,COALESCE(notice_url,''),content_text,
		content_hash,jurisdiction_codes,language_code,COALESCE(template_id::text,''),effective_from,
		status,review_status,COALESCE(created_at,NOW())`,
		notice.Title, notice.NoticeURL, notice.Content, notice.ContentHash, notice.JurisdictionCodes,
		notice.LanguageCode, notice.TemplateID, actor, tenantID, notice.OrganisationID, notice.ID).
		Scan(&notice.ID, &notice.OrganisationID, &notice.NoticeCode, &notice.Version, &notice.Title,
			&notice.NoticeURL, &notice.Content, &notice.ContentHash, &notice.JurisdictionCodes,
			&notice.LanguageCode, &notice.TemplateID, &notice.EffectiveFrom, &notice.Status,
			&notice.ReviewStatus, &notice.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notice{}, ErrConflict
	}
	if err != nil {
		return Notice{}, err
	}
	if notice.TemplateID != "" {
		var templateExists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_notice_templates
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND language_code=$4
			  AND jurisdiction_code=ANY($5) AND review_status='approved')`,
			tenantID, notice.OrganisationID, notice.TemplateID, notice.LanguageCode,
			notice.JurisdictionCodes).Scan(&templateExists)
		if err != nil {
			return Notice{}, err
		}
		if !templateExists {
			return Notice{}, errors.New("approved template not found for notice language and jurisdiction")
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM privacy_notice_purposes
		WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3`,
		tenantID, notice.OrganisationID, notice.ID); err != nil {
		return Notice{}, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM privacy_notice_processing_activities
		WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3`,
		tenantID, notice.OrganisationID, notice.ID); err != nil {
		return Notice{}, err
	}
	for _, purposeID := range notice.PurposeIDs {
		if _, err = tx.Exec(ctx, `INSERT INTO privacy_notice_purposes
			(tenant_id,organisation_id,notice_id,purpose_id) VALUES ($1,$2,$3,$4)`,
			tenantID, notice.OrganisationID, notice.ID, purposeID); err != nil {
			return Notice{}, err
		}
	}
	for _, assetID := range notice.ActivityAssetIDs {
		if _, err = tx.Exec(ctx, `INSERT INTO privacy_notice_processing_activities
			(tenant_id,organisation_id,notice_id,activity_asset_id) VALUES ($1,$2,$3,$4)`,
			tenantID, notice.OrganisationID, notice.ID, assetID); err != nil {
			return Notice{}, err
		}
	}
	return notice, tx.Commit(ctx)
}

func (s *PostgresStore) ListNoticeTemplates(ctx context.Context, tenantID, organisationID string) ([]NoticeTemplate, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,jurisdiction_code,language_code,template_code,
		version,template_name,content_text,COALESCE(source_url,''),review_status,COALESCE(reviewed_by,''),created_at
		FROM privacy_notice_templates WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY jurisdiction_code,language_code,template_code,version DESC`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	templates := make([]NoticeTemplate, 0)
	for rows.Next() {
		var template NoticeTemplate
		if err = rows.Scan(&template.ID, &template.OrganisationID, &template.JurisdictionCode,
			&template.LanguageCode, &template.TemplateCode, &template.Version, &template.TemplateName,
			&template.Content, &template.SourceURL, &template.ReviewStatus, &template.ReviewedBy,
			&template.CreatedAt); err != nil {
			return nil, err
		}
		templates = append(templates, template)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return templates, tx.Commit(ctx)
}

func (s *PostgresStore) CreateNoticeTemplate(ctx context.Context, tenantID string, template NoticeTemplate) (NoticeTemplate, error) {
	if err := ValidateNoticeTemplate(template); err != nil {
		return NoticeTemplate{}, err
	}
	template.ID = uuid.NewString()
	template.ReviewStatus = "draft"
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NoticeTemplate{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO privacy_notice_templates
		(id,tenant_id,organisation_id,jurisdiction_code,language_code,template_code,version,
		 template_name,content_text,source_url,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),NULLIF($11,''))
		RETURNING created_at`, template.ID, tenantID, template.OrganisationID,
		template.JurisdictionCode, template.LanguageCode, template.TemplateCode, template.Version,
		template.TemplateName, template.Content, template.SourceURL, template.CreatedBy).
		Scan(&template.CreatedAt)
	if err != nil {
		return NoticeTemplate{}, err
	}
	return template, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewNoticeTemplate(ctx context.Context, tenantID, id, reviewer string, approved bool) (NoticeTemplate, error) {
	if strings.TrimSpace(reviewer) == "" {
		return NoticeTemplate{}, errors.New("reviewer identity is required")
	}
	status := "rejected"
	if approved {
		status = "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NoticeTemplate{}, err
	}
	defer tx.Rollback(ctx)
	var template NoticeTemplate
	err = tx.QueryRow(ctx, `UPDATE privacy_notice_templates SET review_status=$1,reviewed_by=$2,
		reviewed_at=NOW() WHERE tenant_id=$3 AND id=$4
		AND review_status IN ('draft','rejected')
		AND (created_by IS NULL OR created_by<>$2)
		AND ($1<>'approved' OR source_url LIKE 'https://%')
		RETURNING id,organisation_id,jurisdiction_code,language_code,template_code,version,
		template_name,content_text,COALESCE(source_url,''),review_status,COALESCE(reviewed_by,''),created_at`,
		status, reviewer, tenantID, id).Scan(&template.ID, &template.OrganisationID,
		&template.JurisdictionCode, &template.LanguageCode, &template.TemplateCode, &template.Version,
		&template.TemplateName, &template.Content, &template.SourceURL, &template.ReviewStatus,
		&template.ReviewedBy, &template.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return NoticeTemplate{}, ErrConflict
	}
	if err != nil {
		return NoticeTemplate{}, err
	}
	decision := status
	_, err = tx.Exec(ctx, `INSERT INTO privacy_notice_reviews
		(id,tenant_id,organisation_id,template_id,decision,reviewer_subject)
		VALUES ($1,$2,$3,$4,$5,$6)`, uuid.NewString(), tenantID, template.OrganisationID,
		template.ID, decision, reviewer)
	if err != nil {
		return NoticeTemplate{}, err
	}
	return template, tx.Commit(ctx)
}

func (s *PostgresStore) ListNoticeTranslations(ctx context.Context, tenantID, organisationID, noticeID string) ([]NoticeTranslation, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT notice_id,language_code,title,content_text,content_hash,updated_at
		FROM privacy_notice_translations WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3
		ORDER BY language_code`, tenantID, organisationID, noticeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	translations := make([]NoticeTranslation, 0)
	for rows.Next() {
		var translation NoticeTranslation
		if err = rows.Scan(&translation.NoticeID, &translation.LanguageCode, &translation.Title,
			&translation.Content, &translation.ContentHash, &translation.UpdatedAt); err != nil {
			return nil, err
		}
		translations = append(translations, translation)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return translations, tx.Commit(ctx)
}

func (s *PostgresStore) UpsertNoticeTranslation(ctx context.Context, tenantID, actor string, translation NoticeTranslation) (NoticeTranslation, error) {
	if !languageCode.MatchString(translation.LanguageCode) || strings.TrimSpace(translation.Title) == "" ||
		strings.TrimSpace(translation.Content) == "" || len(translation.Content) > 65536 {
		return NoticeTranslation{}, errors.New("valid language, title, and bounded translation content are required")
	}
	hash := sha256.Sum256([]byte(translation.Content))
	translation.ContentHash = hex.EncodeToString(hash[:])
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NoticeTranslation{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO privacy_notice_translations
		(id,tenant_id,organisation_id,notice_id,language_code,title,content_text,content_hash,created_by,updated_by)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),NULLIF($9,'')
		WHERE EXISTS(SELECT 1 FROM privacy_notices WHERE tenant_id=$2 AND organisation_id=$3
			AND id=$4 AND language_code<>$5 AND status='draft'
			AND review_status IN ('draft','rejected'))
		ON CONFLICT (tenant_id,organisation_id,notice_id,language_code)
		DO UPDATE SET title=EXCLUDED.title,content_text=EXCLUDED.content_text,
			content_hash=EXCLUDED.content_hash,updated_by=EXCLUDED.updated_by,updated_at=NOW()
		RETURNING updated_at`, uuid.NewString(), tenantID, translation.OrganisationID,
		translation.NoticeID, translation.LanguageCode, translation.Title, translation.Content,
		translation.ContentHash, actor).Scan(&translation.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return NoticeTranslation{}, ErrConflict
	}
	if err != nil {
		return NoticeTranslation{}, err
	}
	return translation, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewNotice(ctx context.Context, tenantID, id, reviewer, decision, comments string) (Notice, error) {
	if strings.TrimSpace(reviewer) == "" || len(comments) > 4000 ||
		(decision != "submit" && decision != "approve" && decision != "reject") {
		return Notice{}, errors.New("invalid notice review decision")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Notice{}, err
	}
	defer tx.Rollback(ctx)
	var nextStatus string
	switch decision {
	case "submit":
		nextStatus = "submitted"
	case "approve":
		nextStatus = "approved"
	case "reject":
		nextStatus = "rejected"
	}
	where := `status='draft' AND review_status IN ('draft','rejected')`
	if decision != "submit" {
		where = `status='draft' AND review_status='submitted'`
	}
	if decision == "approve" {
		where += ` AND created_by IS DISTINCT FROM $2`
	}
	var notice Notice
	err = tx.QueryRow(ctx, `UPDATE privacy_notices SET review_status=$1,
		reviewed_by=CASE WHEN $1='submitted' THEN NULL ELSE $2 END,
		reviewed_at=CASE WHEN $1='submitted' THEN NULL ELSE NOW() END,
		review_notes=NULLIF($3,'')
		WHERE tenant_id=$4 AND id=$5 AND `+where+`
		RETURNING id,organisation_id,notice_code,version,title,COALESCE(notice_url,''),content_text,
		content_hash,jurisdiction_codes,language_code,COALESCE(template_id::text,''),effective_from,
		status,review_status,COALESCE(reviewed_by,''),COALESCE(review_notes,''),created_at`,
		nextStatus, reviewer, comments, tenantID, id).Scan(&notice.ID, &notice.OrganisationID,
		&notice.NoticeCode, &notice.Version, &notice.Title, &notice.NoticeURL, &notice.Content,
		&notice.ContentHash, &notice.JurisdictionCodes, &notice.LanguageCode, &notice.TemplateID,
		&notice.EffectiveFrom, &notice.Status, &notice.ReviewStatus, &notice.ReviewedBy,
		&notice.ReviewNotes, &notice.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notice{}, ErrConflict
	}
	if err != nil {
		return Notice{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_notice_reviews
		(id,tenant_id,organisation_id,notice_id,decision,reviewer_subject,comments)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''))`,
		uuid.NewString(), tenantID, notice.OrganisationID, notice.ID, nextStatus, reviewer, comments)
	if err != nil {
		return Notice{}, err
	}
	return notice, tx.Commit(ctx)
}

func (s *PostgresStore) ListNoticeHistory(ctx context.Context, tenantID, organisationID, noticeID string) ([]NoticeReview, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,COALESCE(notice_id::text,''),COALESCE(template_id::text,''),
		decision,reviewer_subject,COALESCE(comments,''),created_at FROM privacy_notice_reviews
		WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3 ORDER BY created_at,id`,
		tenantID, organisationID, noticeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make([]NoticeReview, 0)
	for rows.Next() {
		var item NoticeReview
		if err = rows.Scan(&item.ID, &item.NoticeID, &item.TemplateID, &item.Decision,
			&item.Reviewer, &item.Comments, &item.CreatedAt); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return history, tx.Commit(ctx)
}

func (s *PostgresStore) PublishNotice(ctx context.Context, tenantID, id, publisher string) (Notice, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Notice{}, err
	}
	defer tx.Rollback(ctx)
	var notice Notice
	err = tx.QueryRow(ctx, `UPDATE privacy_notices SET status='published',published_by=$1,published_at=NOW()
		WHERE tenant_id=$2 AND id=$3 AND status='draft' AND review_status='approved'
		RETURNING id,organisation_id,notice_code,version,title,COALESCE(notice_url,''),content_hash,
		jurisdiction_codes,language_code,effective_from,status,review_status,published_by,published_at,created_at`,
		publisher, tenantID, id).Scan(&notice.ID, &notice.OrganisationID, &notice.NoticeCode,
		&notice.Version, &notice.Title, &notice.NoticeURL, &notice.ContentHash, &notice.JurisdictionCodes,
		&notice.LanguageCode, &notice.EffectiveFrom, &notice.Status, &notice.ReviewStatus,
		&notice.PublishedBy, &notice.PublishedAt, &notice.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notice{}, ErrNotFound
	}
	if err != nil {
		return Notice{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO privacy_notice_notifications
		(id,tenant_id,organisation_id,notice_id,user_subject)
		SELECT gen_random_uuid(),$1,$2,$3,user_subject FROM tenant_memberships
		WHERE tenant_id=$1 AND organisation_id=$2 AND status='active'
		ON CONFLICT (tenant_id,organisation_id,notice_id,user_subject) DO NOTHING`,
		tenantID, notice.OrganisationID, id); err != nil {
		return Notice{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_notice_reviews
		(id,tenant_id,organisation_id,notice_id,decision,reviewer_subject)
		VALUES ($1,$2,$3,$4,'published',$5)`,
		uuid.NewString(), tenantID, notice.OrganisationID, id, publisher)
	if err != nil {
		return Notice{}, err
	}
	return notice, tx.Commit(ctx)
}

func (s *PostgresStore) GetPublicNotice(ctx context.Context, tenantID, id, locale string) (PublicNotice, error) {
	if !languageCode.MatchString(locale) {
		return PublicNotice{}, ErrNotFound
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return PublicNotice{}, err
	}
	defer tx.Rollback(ctx)
	var notice PublicNotice
	err = tx.QueryRow(ctx, `SELECT n.organisation_id,n.id,n.notice_code,n.version,
		CASE WHEN n.language_code=$3 THEN n.title ELSE t.title END,
		$3,
		CASE WHEN n.language_code=$3 THEN n.content_text ELSE t.content_text END,
		CASE WHEN n.language_code=$3 THEN n.content_hash ELSE t.content_hash END,
		n.published_at
		FROM privacy_notices n
		LEFT JOIN privacy_notice_translations t ON t.tenant_id=n.tenant_id
			AND t.organisation_id=n.organisation_id AND t.notice_id=n.id AND t.language_code=$3
		WHERE n.tenant_id=$1 AND n.id=$2 AND n.status='published' AND n.published_at<=NOW()
		  AND (n.effective_from IS NULL OR n.effective_from<=NOW())
		  AND (n.language_code=$3 OR t.language_code=$3)`,
		tenantID, id, locale).Scan(&notice.OrganisationID, &notice.NoticeID, &notice.NoticeCode,
		&notice.Version, &notice.Title, &notice.LanguageCode, &notice.Content, &notice.ContentHash,
		&notice.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicNotice{}, ErrNotFound
	}
	if err != nil {
		return PublicNotice{}, err
	}
	return notice, tx.Commit(ctx)
}

func (s *PostgresStore) AcknowledgeNotice(ctx context.Context, tenantID, organisationID, noticeID, subjectRef, locale, clientID, channel string) (NoticeAcknowledgement, error) {
	if strings.TrimSpace(subjectRef) == "" || len(subjectRef) > 256 ||
		!languageCode.MatchString(locale) || strings.TrimSpace(clientID) == "" ||
		strings.TrimSpace(channel) == "" || len(channel) > 80 {
		return NoticeAcknowledgement{}, errors.New("subject, locale, authenticated client, and acknowledgement channel are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NoticeAcknowledgement{}, err
	}
	defer tx.Rollback(ctx)
	var member bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenant_memberships
		WHERE tenant_id=$1 AND organisation_id=$2 AND user_subject=$3 AND status='active')`,
		tenantID, organisationID, subjectRef).Scan(&member); err != nil {
		return NoticeAcknowledgement{}, err
	}
	if !member {
		return NoticeAcknowledgement{}, ErrUnauthorized
	}
	var available bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_notices n
		WHERE n.tenant_id=$1 AND n.organisation_id=$2 AND n.id=$3 AND n.status='published'
		  AND (n.effective_from IS NULL OR n.effective_from<=NOW())
		  AND (n.language_code=$4 OR EXISTS(SELECT 1 FROM privacy_notice_translations t
			WHERE t.tenant_id=n.tenant_id AND t.organisation_id=n.organisation_id
			  AND t.notice_id=n.id AND t.language_code=$4)))`,
		tenantID, organisationID, noticeID, locale).Scan(&available)
	if err != nil {
		return NoticeAcknowledgement{}, err
	}
	if !available {
		return NoticeAcknowledgement{}, ErrNotFound
	}
	ack := NoticeAcknowledgement{
		NoticeID: noticeID, SubjectRef: subjectRef, LanguageCode: locale,
		SourceApplication: clientID, AcknowledgementChannel: channel,
	}
	err = tx.QueryRow(ctx, `INSERT INTO privacy_notice_acknowledgements
		(id,tenant_id,organisation_id,notice_id,subject_ref,language_code,source_application,acknowledgement_channel)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (tenant_id,organisation_id,notice_id,subject_ref,language_code) DO NOTHING
		RETURNING source_application,acknowledgement_channel,acknowledged_at`,
		uuid.NewString(), tenantID, organisationID, noticeID, subjectRef, locale, clientID, channel).
		Scan(&ack.SourceApplication, &ack.AcknowledgementChannel, &ack.AcknowledgedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT source_application,acknowledgement_channel,acknowledged_at FROM privacy_notice_acknowledgements
			WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3 AND subject_ref=$4 AND language_code=$5`,
			tenantID, organisationID, noticeID, subjectRef, locale).
			Scan(&ack.SourceApplication, &ack.AcknowledgementChannel, &ack.AcknowledgedAt)
	}
	if err != nil {
		return NoticeAcknowledgement{}, err
	}
	return ack, tx.Commit(ctx)
}

func (s *PostgresStore) ListNoticeNotifications(ctx context.Context, tenantID, organisationID, userSubject string) ([]NoticeNotification, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT n.id,n.notice_id,p.notice_code,p.version,p.title,n.status,n.created_at
		FROM privacy_notice_notifications n JOIN privacy_notices p
		  ON p.tenant_id=n.tenant_id AND p.organisation_id=n.organisation_id AND p.id=n.notice_id
		WHERE n.tenant_id=$1 AND n.organisation_id=$2 AND n.user_subject=$3
		ORDER BY n.created_at DESC LIMIT 100`, tenantID, organisationID, userSubject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notifications := make([]NoticeNotification, 0)
	for rows.Next() {
		var notification NoticeNotification
		if err = rows.Scan(&notification.ID, &notification.NoticeID, &notification.NoticeCode,
			&notification.Version, &notification.Title, &notification.Status, &notification.CreatedAt); err != nil {
			return nil, err
		}
		notifications = append(notifications, notification)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return notifications, tx.Commit(ctx)
}

func (s *PostgresStore) ListNoticeAcknowledgements(ctx context.Context, tenantID, organisationID, noticeID string) ([]NoticeAcknowledgement, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT notice_id,subject_ref,language_code,source_application,
		acknowledgement_channel,acknowledged_at FROM privacy_notice_acknowledgements
		WHERE tenant_id=$1 AND organisation_id=$2 AND notice_id=$3
		ORDER BY acknowledged_at DESC LIMIT 10000`, tenantID, organisationID, noticeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	acknowledgements := make([]NoticeAcknowledgement, 0)
	for rows.Next() {
		var acknowledgement NoticeAcknowledgement
		if err = rows.Scan(&acknowledgement.NoticeID, &acknowledgement.SubjectRef,
			&acknowledgement.LanguageCode, &acknowledgement.SourceApplication,
			&acknowledgement.AcknowledgementChannel, &acknowledgement.AcknowledgedAt); err != nil {
			return nil, err
		}
		acknowledgements = append(acknowledgements, acknowledgement)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return acknowledgements, tx.Commit(ctx)
}

func (s *PostgresStore) AcknowledgeNoticeNotification(ctx context.Context, tenantID, organisationID, userSubject, notificationID string) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE privacy_notice_notifications SET status='read',
		read_at=COALESCE(read_at,NOW()),updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND user_subject=$3 AND id=$4`,
		tenantID, organisationID, userSubject, notificationID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) CollectConsent(ctx context.Context, tenantID, clientID, actor string, request ConsentRequest) (Event, error) {
	if err := ValidateSubjectAndJurisdiction(request.SubjectRef, request.JurisdictionCode, request.CollectionChannel); err != nil {
		return Event{}, err
	}
	if request.OrganisationID == "" || !codePattern.MatchString(request.PurposeCode) ||
		!codePattern.MatchString(request.NoticeCode) || request.NoticeVersion < 1 ||
		strings.TrimSpace(clientID) == "" {
		return Event{}, errors.New("organisation, purpose, notice version, and authenticated client are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Event{}, err
	}
	defer tx.Rollback(ctx)
	if duplicate, found, duplicateErr := findIdempotentEvent(ctx, tx, tenantID, request.OrganisationID,
		request.IdempotencyKey, "consent_granted", request.SubjectRef, request.PurposeCode,
		request.JurisdictionCode, "", "", request.NoticeCode, request.NoticeVersion,
		clientID, request.CollectionChannel, request.Evidence); duplicateErr != nil {
		return Event{}, duplicateErr
	} else if found {
		return duplicate, tx.Commit(ctx)
	}
	purposeID, authority, expiryDays, err := getPurpose(ctx, tx, tenantID, request.OrganisationID, request.PurposeCode)
	if err != nil {
		return Event{}, err
	}
	if !ConsentAllowed(authority) {
		return Event{}, errors.New("purpose is not configured with consent as its processing authority")
	}
	var allowedJurisdictions []string
	if err := tx.QueryRow(ctx, `SELECT jurisdiction_codes FROM privacy_purposes
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, request.OrganisationID, purposeID).Scan(&allowedJurisdictions); err != nil {
		return Event{}, err
	}
	if len(allowedJurisdictions) > 0 && !hasJurisdiction(allowedJurisdictions, request.JurisdictionCode) {
		return Event{}, errors.New("purpose is not configured for the supplied jurisdiction")
	}
	var ruleExists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_jurisdiction_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3 AND mechanism_code='consent'
		AND 'consent'=ANY(supported_authorities) AND active=true AND review_status='approved'
		AND (effective_from IS NULL OR effective_from<=CURRENT_DATE)
		AND (effective_to IS NULL OR effective_to>=CURRENT_DATE))`,
		tenantID, request.OrganisationID, request.JurisdictionCode).Scan(&ruleExists); err != nil {
		return Event{}, err
	}
	if !ruleExists {
		return Event{}, errors.New("no active approved consent rule is configured for this jurisdiction")
	}
	noticeID, err := getPublishedNotice(ctx, tx, tenantID, request.OrganisationID,
		request.NoticeCode, request.NoticeVersion, request.JurisdictionCode)
	if err != nil {
		return Event{}, err
	}
	now := time.Now().UTC()
	expiresAt := request.ExpiresAt
	if expiryDays != nil {
		policyExpiry := now.Add(time.Duration(*expiryDays) * 24 * time.Hour)
		if expiresAt == nil || expiresAt.After(policyExpiry) {
			expiresAt = &policyExpiry
		}
	}
	if expiresAt != nil && !expiresAt.After(now) {
		return Event{}, errors.New("consent expiry must be in the future")
	}
	event := Event{
		OrganisationID: request.OrganisationID, SubjectRef: request.SubjectRef,
		PurposeCode: request.PurposeCode, JurisdictionCode: request.JurisdictionCode,
		EventType: "consent_granted", NoticeCode: request.NoticeCode, NoticeVersion: request.NoticeVersion,
		SourceApplication: clientID, CollectionChannel: request.CollectionChannel,
		OccurredAt: now, ExpiresAt: expiresAt, Evidence: request.Evidence, ActorSubject: actor,
	}
	event.ID, event.EvidenceHash, err = insertEvent(ctx, tx, tenantID, event, purposeID, noticeID, "", request.IdempotencyKey)
	if err != nil {
		return Event{}, err
	}
	if _, err = enqueueSyncTasks(ctx, tx, tenantID, request.OrganisationID, event.ID,
		request.SubjectRef, "grant"); err != nil {
		return Event{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_consent_current
		(tenant_id,organisation_id,subject_ref,purpose_id,jurisdiction_code,state,latest_event_id,granted_at,expires_at,updated_at)
		VALUES ($1,$2,$3,$4,$5,'granted',$6,$7,$8,NOW())
		ON CONFLICT (tenant_id,organisation_id,subject_ref,purpose_id,jurisdiction_code)
		DO UPDATE SET state='granted',latest_event_id=EXCLUDED.latest_event_id,
			granted_at=EXCLUDED.granted_at,expires_at=EXCLUDED.expires_at,updated_at=NOW()`,
		tenantID, request.OrganisationID, request.SubjectRef, purposeID, request.JurisdictionCode,
		event.ID, now, expiresAt)
	if err != nil {
		return Event{}, err
	}
	return event, tx.Commit(ctx)
}

func (s *PostgresStore) WithdrawConsent(ctx context.Context, tenantID, clientID, actor string, request WithdrawalRequest) (Event, int, error) {
	if err := ValidateSubjectAndJurisdiction(request.SubjectRef, request.JurisdictionCode, request.CollectionChannel); err != nil {
		return Event{}, 0, err
	}
	if request.OrganisationID == "" || !codePattern.MatchString(request.PurposeCode) || strings.TrimSpace(clientID) == "" {
		return Event{}, 0, errors.New("organisation, purpose, and authenticated client are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Event{}, 0, err
	}
	defer tx.Rollback(ctx)
	if duplicate, found, duplicateErr := findIdempotentEvent(ctx, tx, tenantID, request.OrganisationID,
		request.IdempotencyKey, "consent_withdrawn", request.SubjectRef, request.PurposeCode,
		request.JurisdictionCode, "", "", "", 0, clientID, request.CollectionChannel, request.Evidence); duplicateErr != nil {
		return Event{}, 0, duplicateErr
	} else if found {
		return duplicate, 0, tx.Commit(ctx)
	}
	purposeID, authority, _, err := getPurpose(ctx, tx, tenantID, request.OrganisationID, request.PurposeCode)
	if err != nil {
		return Event{}, 0, err
	}
	if !ConsentAllowed(authority) {
		return Event{}, 0, errors.New("withdrawal applies only to a consent-based purpose")
	}
	var currentState string
	err = tx.QueryRow(ctx, `SELECT state FROM privacy_consent_current
		WHERE tenant_id=$1 AND organisation_id=$2 AND subject_ref=$3 AND purpose_id=$4
		  AND jurisdiction_code=$5 FOR UPDATE`,
		tenantID, request.OrganisationID, request.SubjectRef, purposeID, request.JurisdictionCode).Scan(&currentState)
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, 0, ErrConflict
	}
	if err != nil {
		return Event{}, 0, err
	}
	if currentState != "granted" {
		return Event{}, 0, ErrConflict
	}
	now := time.Now().UTC()
	event := Event{
		OrganisationID: request.OrganisationID, SubjectRef: request.SubjectRef,
		PurposeCode: request.PurposeCode, JurisdictionCode: request.JurisdictionCode,
		EventType: "consent_withdrawn", SourceApplication: clientID,
		CollectionChannel: request.CollectionChannel, OccurredAt: now,
		Evidence: request.Evidence, ActorSubject: actor,
	}
	event.ID, event.EvidenceHash, err = insertEvent(ctx, tx, tenantID, event, purposeID, "", "", request.IdempotencyKey)
	if err != nil {
		return Event{}, 0, err
	}
	_, err = tx.Exec(ctx, `UPDATE privacy_consent_current SET state='withdrawn',latest_event_id=$1,
		updated_at=NOW() WHERE tenant_id=$2 AND organisation_id=$3 AND subject_ref=$4
		AND purpose_id=$5 AND jurisdiction_code=$6`,
		event.ID, tenantID, request.OrganisationID, request.SubjectRef, purposeID, request.JurisdictionCode)
	if err != nil {
		return Event{}, 0, err
	}
	taskCount, err := enqueueSyncTasks(ctx, tx, tenantID, request.OrganisationID,
		event.ID, request.SubjectRef, "withdrawal")
	if err != nil {
		return Event{}, 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Event{}, 0, err
	}
	return event, taskCount, nil
}

func (s *PostgresStore) SetPreference(ctx context.Context, tenantID, clientID, actor string, request PreferenceRequest) (Event, error) {
	if err := ValidateSubjectAndJurisdiction(request.SubjectRef, request.JurisdictionCode, request.CollectionChannel); err != nil {
		return Event{}, err
	}
	if request.OrganisationID == "" || !codePattern.MatchString(request.PreferenceCode) ||
		!codePattern.MatchString(request.Choice) || strings.TrimSpace(clientID) == "" {
		return Event{}, errors.New("organisation, preference choice, and authenticated client are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Event{}, err
	}
	defer tx.Rollback(ctx)
	if duplicate, found, duplicateErr := findIdempotentEvent(ctx, tx, tenantID, request.OrganisationID,
		request.IdempotencyKey, "preference_changed", request.SubjectRef, "", request.JurisdictionCode,
		request.PreferenceCode, request.Choice, request.NoticeCode, request.NoticeVersion,
		clientID, request.CollectionChannel, request.Evidence); duplicateErr != nil {
		return Event{}, duplicateErr
	} else if found {
		return duplicate, tx.Commit(ctx)
	}
	var choiceAllowed bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_jurisdiction_rules
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3
		  AND $4=ANY(preference_codes) AND $5=ANY(supported_choices)
		  AND active=true AND review_status='approved'
		  AND (effective_from IS NULL OR effective_from<=CURRENT_DATE)
		  AND (effective_to IS NULL OR effective_to>=CURRENT_DATE))`,
		tenantID, request.OrganisationID, request.JurisdictionCode,
		request.PreferenceCode, request.Choice).Scan(&choiceAllowed)
	if err != nil {
		return Event{}, err
	}
	if !choiceAllowed {
		return Event{}, errors.New("preference code and choice are not configured by an active approved jurisdiction rule")
	}
	var noticeID interface{}
	if request.NoticeCode != "" {
		if request.NoticeVersion < 1 {
			return Event{}, errors.New("notice version is required when a notice code is supplied")
		}
		id, err := getPublishedNotice(ctx, tx, tenantID, request.OrganisationID,
			request.NoticeCode, request.NoticeVersion, request.JurisdictionCode)
		if err != nil {
			return Event{}, err
		}
		noticeID = id
	}
	event := Event{
		OrganisationID: request.OrganisationID, SubjectRef: request.SubjectRef,
		PreferenceCode: request.PreferenceCode, JurisdictionCode: request.JurisdictionCode,
		EventType: "preference_changed", PreferenceChoice: request.Choice,
		NoticeCode: request.NoticeCode, NoticeVersion: request.NoticeVersion,
		SourceApplication: clientID, CollectionChannel: request.CollectionChannel,
		OccurredAt: time.Now().UTC(), Evidence: request.Evidence, ActorSubject: actor,
	}
	var noticeIDString string
	if noticeID != nil {
		noticeIDString = noticeID.(string)
	}
	event.ID, event.EvidenceHash, err = insertEvent(ctx, tx, tenantID, event, "", noticeIDString, request.PreferenceCode, request.IdempotencyKey)
	if err != nil {
		return Event{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_preferences
		(tenant_id,organisation_id,subject_ref,preference_code,jurisdiction_code,choice,latest_event_id,updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())
		ON CONFLICT (tenant_id,organisation_id,subject_ref,preference_code,jurisdiction_code)
		DO UPDATE SET choice=EXCLUDED.choice,latest_event_id=EXCLUDED.latest_event_id,updated_at=NOW()`,
		tenantID, request.OrganisationID, request.SubjectRef, request.PreferenceCode,
		request.JurisdictionCode, request.Choice, event.ID)
	if err != nil {
		return Event{}, err
	}
	if _, err = enqueueSyncTasks(ctx, tx, tenantID, request.OrganisationID, event.ID,
		request.SubjectRef, "preference"); err != nil {
		return Event{}, err
	}
	return event, tx.Commit(ctx)
}

func (s *PostgresStore) ListConsentStates(ctx context.Context, tenantID, organisationID, subjectRef string) ([]ConsentState, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT c.subject_ref,p.purpose_code,c.jurisdiction_code,
		CASE WHEN c.state='granted' AND c.expires_at IS NOT NULL AND c.expires_at<=NOW()
			THEN 'expired' ELSE c.state END,c.granted_at,c.expires_at,c.updated_at
		FROM privacy_consent_current c JOIN privacy_purposes p
		  ON p.tenant_id=c.tenant_id AND p.organisation_id=c.organisation_id AND p.id=c.purpose_id
		WHERE c.tenant_id=$1 AND c.organisation_id=$2 AND ($3='' OR c.subject_ref=$3)
		ORDER BY c.subject_ref,p.purpose_code,c.jurisdiction_code`,
		tenantID, organisationID, subjectRef)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make([]ConsentState, 0)
	for rows.Next() {
		var state ConsentState
		if err = rows.Scan(&state.SubjectRef, &state.PurposeCode, &state.JurisdictionCode,
			&state.State, &state.GrantedAt, &state.ExpiresAt, &state.UpdatedAt); err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return states, tx.Commit(ctx)
}

func (s *PostgresStore) ListPreferences(ctx context.Context, tenantID, organisationID, subjectRef string) ([]PreferenceState, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT subject_ref,preference_code,jurisdiction_code,choice,updated_at
		FROM privacy_preferences WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR subject_ref=$3)
		ORDER BY subject_ref,preference_code,jurisdiction_code`, tenantID, organisationID, subjectRef)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make([]PreferenceState, 0)
	for rows.Next() {
		var state PreferenceState
		if err = rows.Scan(&state.SubjectRef, &state.PreferenceCode, &state.JurisdictionCode,
			&state.Choice, &state.UpdatedAt); err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return states, tx.Commit(ctx)
}

func (s *PostgresStore) ListEvents(ctx context.Context, tenantID, organisationID, subjectRef string, from, to time.Time, limit int) ([]Event, error) {
	if limit < 1 || limit > 10000 {
		limit = 1000
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, eventSelect+` WHERE e.tenant_id=$1 AND e.organisation_id=$2
		AND ($3='' OR e.subject_ref=$3) AND e.occurred_at>=COALESCE($4::timestamptz,'-infinity')
		AND e.occurred_at<=COALESCE($5::timestamptz,'infinity')
		ORDER BY e.occurred_at DESC,e.id LIMIT $6`,
		tenantID, organisationID, subjectRef, nullableTime(from), nullableTime(to), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		event, scanErr := scanEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return events, tx.Commit(ctx)
}

const eventSelect = `SELECT e.id,e.organisation_id,e.subject_ref,COALESCE(p.purpose_code,''),
	COALESCE(e.preference_code,''),e.jurisdiction_code,e.event_type,COALESCE(e.preference_choice,''),
	COALESCE(n.notice_code,''),COALESCE(e.notice_version,0),e.source_application,e.collection_channel,
	e.occurred_at,e.expires_at,COALESCE(e.evidence_hash,''),e.evidence,COALESCE(e.actor_subject,'')
	FROM privacy_consent_events e
	LEFT JOIN privacy_purposes p ON p.tenant_id=e.tenant_id AND p.organisation_id=e.organisation_id AND p.id=e.purpose_id
	LEFT JOIN privacy_notices n ON n.tenant_id=e.tenant_id AND n.organisation_id=e.organisation_id AND n.id=e.notice_id`

func scanEvent(row pgx.Row) (Event, error) {
	var event Event
	var evidence []byte
	err := row.Scan(&event.ID, &event.OrganisationID, &event.SubjectRef, &event.PurposeCode,
		&event.PreferenceCode, &event.JurisdictionCode, &event.EventType, &event.PreferenceChoice,
		&event.NoticeCode, &event.NoticeVersion, &event.SourceApplication, &event.CollectionChannel,
		&event.OccurredAt, &event.ExpiresAt, &event.EvidenceHash, &evidence, &event.ActorSubject)
	if err != nil {
		return Event{}, err
	}
	if err = json.Unmarshal(evidence, &event.Evidence); err != nil {
		return Event{}, err
	}
	return event, nil
}

func (s *PostgresStore) ListDestinations(ctx context.Context, tenantID, organisationID string) ([]SyncDestination, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,destination_code,destination_name,
		authorized_client_id,enabled,created_at FROM privacy_sync_destinations
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY destination_name`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	destinations := make([]SyncDestination, 0)
	for rows.Next() {
		var destination SyncDestination
		if err = rows.Scan(&destination.ID, &destination.OrganisationID, &destination.DestinationCode,
			&destination.DestinationName, &destination.AuthorizedClientID, &destination.Enabled,
			&destination.CreatedAt); err != nil {
			return nil, err
		}
		destinations = append(destinations, destination)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return destinations, tx.Commit(ctx)
}

func (s *PostgresStore) CreateDestination(ctx context.Context, tenantID string, destination SyncDestination) (SyncDestination, error) {
	if destination.OrganisationID == "" || !codePattern.MatchString(destination.DestinationCode) ||
		strings.TrimSpace(destination.DestinationName) == "" || strings.TrimSpace(destination.AuthorizedClientID) == "" {
		return SyncDestination{}, errors.New("destination code, name, and authorized client id are required")
	}
	destination.ID = uuid.NewString()
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return SyncDestination{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO privacy_sync_destinations
		(id,tenant_id,organisation_id,destination_code,destination_name,authorized_client_id,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')) RETURNING enabled,created_at`,
		destination.ID, tenantID, destination.OrganisationID, destination.DestinationCode,
		destination.DestinationName, destination.AuthorizedClientID, destination.CreatedBy).
		Scan(&destination.Enabled, &destination.CreatedAt)
	if err != nil {
		return SyncDestination{}, err
	}
	return destination, tx.Commit(ctx)
}

func (s *PostgresStore) ListPendingTasks(ctx context.Context, tenantID, organisationID, destinationCode, clientID string, limit int) ([]SyncTask, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT t.id,d.destination_code,t.subject_ref,t.action,t.status,t.attempt_count,t.created_at
		FROM privacy_sync_tasks t JOIN privacy_sync_destinations d
		  ON d.tenant_id=t.tenant_id AND d.organisation_id=t.organisation_id AND d.id=t.destination_id
		WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND d.destination_code=$3
		  AND d.authorized_client_id=$4 AND d.enabled=true
		  AND ((t.status IN ('pending','failed') AND t.next_attempt_at<=NOW())
		    OR (t.status='in_progress' AND t.lease_until<=NOW()))
		ORDER BY t.next_attempt_at,t.created_at LIMIT $5 FOR UPDATE OF t SKIP LOCKED`,
		tenantID, organisationID, destinationCode, clientID, limit)
	if err != nil {
		return nil, err
	}
	tasks := make([]SyncTask, 0)
	for rows.Next() {
		var task SyncTask
		if err = rows.Scan(&task.ID, &task.DestinationCode, &task.SubjectRef, &task.Action,
			&task.Status, &task.AttemptCount, &task.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		tasks = append(tasks, task)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for i := range tasks {
		_, err = tx.Exec(ctx, `UPDATE privacy_sync_tasks SET status='in_progress',attempt_count=attempt_count+1,
			lease_until=NOW()+interval '5 minutes',updated_at=NOW() WHERE tenant_id=$1 AND id=$2`,
			tenantID, tasks[i].ID)
		if err != nil {
			return nil, err
		}
		tasks[i].Status = "in_progress"
		tasks[i].AttemptCount++
	}
	return tasks, tx.Commit(ctx)
}

func (s *PostgresStore) AcknowledgeTask(ctx context.Context, tenantID, organisationID, clientID, taskID string, acknowledgement SyncAcknowledgement) error {
	outcome := "failed"
	if acknowledgement.Success {
		outcome = "succeeded"
	}
	if len(acknowledgement.ResponseSummary) > 20000 || len(acknowledgement.ErrorCode) > 120 {
		return errors.New("sync acknowledgement fields exceed allowed length")
	}
	responseHash := sha256.Sum256([]byte(acknowledgement.ResponseSummary))
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var destinationID string
	err = tx.QueryRow(ctx, `SELECT t.destination_id FROM privacy_sync_tasks t
		JOIN privacy_sync_destinations d ON d.tenant_id=t.tenant_id
		  AND d.organisation_id=t.organisation_id AND d.id=t.destination_id
		WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND t.id=$3
		  AND d.authorized_client_id=$4 AND d.enabled=true FOR UPDATE OF t`,
		tenantID, organisationID, taskID, clientID).Scan(&destinationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnauthorizedConnector
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE privacy_sync_tasks SET status=$1,last_error=NULLIF($2,''),
		lease_until=NULL,next_attempt_at=CASE WHEN $1='failed'
		THEN NOW()+LEAST(3600,30*power(2,LEAST(attempt_count,7)))::int*interval '1 second'
		ELSE next_attempt_at END,updated_at=NOW()
		WHERE tenant_id=$3 AND organisation_id=$4 AND id=$5`,
		outcome, acknowledgement.ErrorCode, tenantID, organisationID, taskID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_sync_attempts
		(id,tenant_id,organisation_id,task_id,outcome,external_reference,response_hash,error_code)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,NULLIF($8,''))`,
		uuid.NewString(), tenantID, organisationID, taskID, outcome,
		acknowledgement.ExternalReference, hex.EncodeToString(responseHash[:]), acknowledgement.ErrorCode)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PostgresStore) ReconciliationSnapshot(ctx context.Context, tenantID, organisationID, destinationCode, clientID string, since time.Time) ([]ConsentState, []PreferenceState, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	if err = verifyDestination(ctx, tx, tenantID, organisationID, destinationCode, clientID); err != nil {
		return nil, nil, err
	}
	consents, err := listConsentStatesTx(ctx, tx, tenantID, organisationID, "", since)
	if err != nil {
		return nil, nil, err
	}
	preferences, err := listPreferenceStatesTx(ctx, tx, tenantID, organisationID, "", since)
	if err != nil {
		return nil, nil, err
	}
	return consents, preferences, tx.Commit(ctx)
}

func (s *PostgresStore) SubmitReconciliation(ctx context.Context, tenantID, organisationID, clientID, actor string, input ReconciliationInput) (ReconciliationReport, error) {
	if !codePattern.MatchString(input.DestinationCode) || input.RecordsChecked < 0 ||
		len(input.Mismatches) > 1000 || input.RecordsChecked < len(input.Mismatches) {
		return ReconciliationReport{}, errors.New("invalid reconciliation totals")
	}
	for _, mismatch := range input.Mismatches {
		if strings.TrimSpace(mismatch["subject_ref"]) == "" || len(mismatch["subject_ref"]) > 256 {
			return ReconciliationReport{}, errors.New("each mismatch must contain a bounded subject_ref")
		}
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ReconciliationReport{}, err
	}
	defer tx.Rollback(ctx)
	destination, err := getDestination(ctx, tx, tenantID, organisationID, input.DestinationCode, clientID)
	if err != nil {
		return ReconciliationReport{}, err
	}
	mismatches, err := json.Marshal(input.Mismatches)
	if err != nil {
		return ReconciliationReport{}, err
	}
	report := ReconciliationReport{
		ID: uuid.NewString(), DestinationCode: input.DestinationCode,
		RecordsChecked: input.RecordsChecked, MismatchCount: len(input.Mismatches),
		Mismatches: input.Mismatches, CompletedAt: time.Now().UTC(),
	}
	_, err = tx.Exec(ctx, `INSERT INTO privacy_reconciliation_reports
		(id,tenant_id,organisation_id,destination_id,records_checked,mismatch_count,mismatches,initiated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''))`,
		report.ID, tenantID, organisationID, destination.ID, report.RecordsChecked,
		report.MismatchCount, mismatches, actor)
	if err != nil {
		return ReconciliationReport{}, err
	}
	for _, mismatch := range input.Mismatches {
		_, err = tx.Exec(ctx, `INSERT INTO privacy_sync_tasks
			(id,tenant_id,organisation_id,destination_id,subject_ref,action)
			VALUES ($1,$2,$3,$4,$5,'reconcile')`,
			uuid.NewString(), tenantID, organisationID, destination.ID, mismatch["subject_ref"])
		if err != nil {
			return ReconciliationReport{}, err
		}
	}
	return report, tx.Commit(ctx)
}

func (s *PostgresStore) ProcessExpiries(ctx context.Context, tenantID, organisationID string, limit int) (int, error) {
	if limit < 1 || limit > 1000 {
		limit = 250
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT c.organisation_id,c.subject_ref,c.purpose_id,p.purpose_code,
		c.jurisdiction_code,c.expires_at FROM privacy_consent_current c
		JOIN privacy_purposes p ON p.tenant_id=c.tenant_id AND p.organisation_id=c.organisation_id AND p.id=c.purpose_id
		WHERE c.tenant_id=$1 AND c.organisation_id=$2 AND c.state='granted'
		  AND c.expires_at IS NOT NULL AND c.expires_at<=NOW()
		ORDER BY c.expires_at LIMIT $3 FOR UPDATE OF c SKIP LOCKED`,
		tenantID, organisationID, limit)
	if err != nil {
		return 0, err
	}
	type expiredConsent struct {
		organisationID, subjectRef, purposeID, purposeCode, jurisdiction string
		expiresAt                                                        time.Time
	}
	expired := make([]expiredConsent, 0)
	for rows.Next() {
		var item expiredConsent
		if err = rows.Scan(&item.organisationID, &item.subjectRef, &item.purposeID,
			&item.purposeCode, &item.jurisdiction, &item.expiresAt); err != nil {
			rows.Close()
			return 0, err
		}
		expired = append(expired, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, item := range expired {
		event := Event{
			OrganisationID: item.organisationID, SubjectRef: item.subjectRef,
			PurposeCode: item.purposeCode, JurisdictionCode: item.jurisdiction,
			EventType: "consent_expired", SourceApplication: "privacy-os-expiry-worker",
			CollectionChannel: "system", OccurredAt: time.Now().UTC(),
			Evidence: map[string]interface{}{"expiry_timestamp": item.expiresAt.UTC().Format(time.RFC3339)},
		}
		event.ID, event.EvidenceHash, err = insertEvent(ctx, tx, tenantID, event, item.purposeID, "", "", "")
		if err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, `UPDATE privacy_consent_current SET state='expired',latest_event_id=$1,
			updated_at=NOW() WHERE tenant_id=$2 AND organisation_id=$3 AND subject_ref=$4
			AND purpose_id=$5 AND jurisdiction_code=$6 AND state='granted'`,
			event.ID, tenantID, item.organisationID, item.subjectRef, item.purposeID, item.jurisdiction)
		if err != nil {
			return 0, err
		}
		_, err = enqueueSyncTasks(ctx, tx, tenantID, item.organisationID,
			event.ID, item.subjectRef, "expiry")
		if err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(expired), nil
}

func listConsentStatesTx(ctx context.Context, tx pgx.Tx, tenantID, organisationID, subjectRef string, since time.Time) ([]ConsentState, error) {
	rows, err := tx.Query(ctx, `SELECT c.subject_ref,p.purpose_code,c.jurisdiction_code,
		CASE WHEN c.state='granted' AND c.expires_at IS NOT NULL AND c.expires_at<=NOW()
			THEN 'expired' ELSE c.state END,c.granted_at,c.expires_at,c.updated_at
		FROM privacy_consent_current c JOIN privacy_purposes p
		  ON p.tenant_id=c.tenant_id AND p.organisation_id=c.organisation_id AND p.id=c.purpose_id
		WHERE c.tenant_id=$1 AND c.organisation_id=$2 AND c.updated_at >= $3
		ORDER BY c.subject_ref,p.purpose_code,c.jurisdiction_code`, tenantID, organisationID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make([]ConsentState, 0)
	for rows.Next() {
		var state ConsentState
		if err = rows.Scan(&state.SubjectRef, &state.PurposeCode, &state.JurisdictionCode,
			&state.State, &state.GrantedAt, &state.ExpiresAt, &state.UpdatedAt); err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	return states, rows.Err()
}

func listPreferenceStatesTx(ctx context.Context, tx pgx.Tx, tenantID, organisationID, subjectRef string, since time.Time) ([]PreferenceState, error) {
	rows, err := tx.Query(ctx, `SELECT subject_ref,preference_code,jurisdiction_code,choice,updated_at
		FROM privacy_preferences WHERE tenant_id=$1 AND organisation_id=$2 AND updated_at >= $3
		ORDER BY subject_ref,preference_code,jurisdiction_code`, tenantID, organisationID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := make([]PreferenceState, 0)
	for rows.Next() {
		var state PreferenceState
		if err = rows.Scan(&state.SubjectRef, &state.PreferenceCode, &state.JurisdictionCode,
			&state.Choice, &state.UpdatedAt); err != nil {
			return nil, err
		}
		states = append(states, state)
	}
	return states, rows.Err()
}

func findIdempotentEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, key, eventType, subject, purposeCode, jurisdiction, preference, choice, noticeCode string, noticeVersion int, clientID, channel string, evidence map[string]interface{}) (Event, bool, error) {
	if key == "" {
		return Event{}, false, nil
	}
	event, err := scanEvent(tx.QueryRow(ctx, eventSelect+` WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.idempotency_key=$3`,
		tenantID, organisationID, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, false, nil
	}
	if err != nil {
		return Event{}, false, err
	}
	if evidence == nil {
		evidence = map[string]interface{}{}
	}
	evidenceBytes, err := json.Marshal(evidence)
	if err != nil {
		return Event{}, false, err
	}
	hash := sha256.Sum256(evidenceBytes)
	evidenceHash := hex.EncodeToString(hash[:])
	if event.EventType != eventType || event.SubjectRef != subject || event.PurposeCode != purposeCode ||
		event.JurisdictionCode != jurisdiction || event.PreferenceCode != preference ||
		event.PreferenceChoice != choice || event.NoticeCode != noticeCode ||
		event.NoticeVersion != noticeVersion || event.EvidenceHash != evidenceHash ||
		event.SourceApplication != clientID || event.CollectionChannel != channel {
		return Event{}, false, ErrIdempotencyConflict
	}
	return event, true, nil
}

func insertEvent(ctx context.Context, tx pgx.Tx, tenantID string, event Event, purposeID, noticeID, preferenceCode, idempotencyKey string) (string, string, error) {
	if event.Evidence == nil {
		event.Evidence = map[string]interface{}{}
	}
	evidence, err := json.Marshal(event.Evidence)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256(evidence)
	eventHash := hex.EncodeToString(hash[:])
	var purpose any
	if purposeID != "" {
		purpose = purposeID
	}
	var notice any
	if noticeID != "" {
		notice = noticeID
	}
	var preference any
	if preferenceCode != "" {
		preference = preferenceCode
	}
	eventID := uuid.NewString()
	err = tx.QueryRow(ctx, `INSERT INTO privacy_consent_events
		(id,tenant_id,organisation_id,subject_ref,purpose_id,preference_code,jurisdiction_code,event_type,
		 preference_choice,notice_id,notice_version,source_application,collection_channel,occurred_at,
		 expires_at,evidence_hash,evidence,idempotency_key,actor_subject)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,NULLIF($11,0),$12,$13,$14,$15,$16,$17,
		 NULLIF($18,''),NULLIF($19,'')) RETURNING id`,
		eventID, tenantID, event.OrganisationID, event.SubjectRef, purpose, preference,
		event.JurisdictionCode, event.EventType, event.PreferenceChoice, notice,
		event.NoticeVersion, event.SourceApplication, event.CollectionChannel, event.OccurredAt,
		event.ExpiresAt, eventHash, evidence, idempotencyKey, event.ActorSubject).Scan(&eventID)
	return eventID, eventHash, err
}

func enqueueSyncTasks(ctx context.Context, tx pgx.Tx, tenantID, organisationID, eventID, subjectRef, action string) (int, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO privacy_sync_tasks
		(id,tenant_id,organisation_id,destination_id,source_event_id,subject_ref,action)
		SELECT gen_random_uuid(),tenant_id,organisation_id,id,$1,$2,$3
		FROM privacy_sync_destinations WHERE tenant_id=$4 AND organisation_id=$5 AND enabled=true
		ON CONFLICT (tenant_id,destination_id,source_event_id) WHERE source_event_id IS NOT NULL DO NOTHING`,
		eventID, subjectRef, action, tenantID, organisationID)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func getPurpose(ctx context.Context, tx pgx.Tx, tenantID, organisationID, code string) (string, string, *int, error) {
	var id, authority string
	var expiryDays *int
	err := tx.QueryRow(ctx, `SELECT id,processing_authority,consent_expiry_days FROM privacy_purposes
		WHERE tenant_id=$1 AND organisation_id=$2 AND purpose_code=$3 AND active=true`,
		tenantID, organisationID, code).Scan(&id, &authority, &expiryDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil, ErrNotFound
	}
	return id, authority, expiryDays, err
}

func getPublishedNotice(ctx context.Context, tx pgx.Tx, tenantID, organisationID, code string, version int, jurisdiction string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM privacy_notices
		WHERE tenant_id=$1 AND organisation_id=$2 AND notice_code=$3 AND version=$4 AND status='published'
		  AND (cardinality(jurisdiction_codes)=0 OR $5=ANY(jurisdiction_codes))
		  AND (effective_from IS NULL OR effective_from<=NOW())`,
		tenantID, organisationID, code, version, jurisdiction).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errors.New("published notice version not found for jurisdiction")
	}
	return id, err
}

func getDestination(ctx context.Context, tx pgx.Tx, tenantID, organisationID, code, clientID string) (SyncDestination, error) {
	var destination SyncDestination
	err := tx.QueryRow(ctx, `SELECT id,organisation_id,destination_code,destination_name,
		authorized_client_id,enabled,created_at FROM privacy_sync_destinations
		WHERE tenant_id=$1 AND organisation_id=$2 AND destination_code=$3
		  AND authorized_client_id=$4 AND enabled=true`,
		tenantID, organisationID, code, clientID).Scan(&destination.ID, &destination.OrganisationID,
		&destination.DestinationCode, &destination.DestinationName, &destination.AuthorizedClientID,
		&destination.Enabled, &destination.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncDestination{}, ErrUnauthorizedConnector
	}
	return destination, err
}

func verifyDestination(ctx context.Context, tx pgx.Tx, tenantID, organisationID, code, clientID string) error {
	_, err := getDestination(ctx, tx, tenantID, organisationID, code, clientID)
	return err
}

func hasJurisdiction(codes []string, code string) bool {
	for _, candidate := range codes {
		if candidate == code {
			return true
		}
	}
	return false
}

func nullableTime(value time.Time) interface{} {
	if value.IsZero() {
		return nil
	}
	return value
}

func evidenceHash(value map[string]interface{}) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

func validateSourceURL(source string) error {
	parsed, err := url.Parse(source)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return fmt.Errorf("official source URL must use HTTPS")
	}
	return nil
}
