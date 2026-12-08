package children

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func (s *PostgresStore) ListPolicies(ctx context.Context, tenantID, organisationID, jurisdiction string) ([]Policy, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,jurisdiction_code,version,
		minimum_digital_consent_age,child_age_threshold,
		age_assurance_required,guardian_consent_required,guardian_consent_direct_offer_only,
		guardian_consent_only_for_consent_basis,require_verified_guardian,
		prohibit_behavioral_tracking,prohibit_behavioral_monitoring,prohibit_targeted_advertising,
		effective_from,effective_to,official_source_url,legal_citation,status,
		COALESCE(reviewed_by,''),created_at
		FROM child_privacy_policies
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR jurisdiction_code=$3)
		ORDER BY jurisdiction_code,version DESC`, tenantID, organisationID, jurisdiction)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	policies := make([]Policy, 0)
	for rows.Next() {
		var policy Policy
		if err = scanPolicy(rows, &policy); err != nil {
			return nil, err
		}
		policies = append(policies, policy)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return policies, tx.Commit(ctx)
}

func scanPolicy(row pgx.Row, policy *Policy) error {
	return row.Scan(&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
		&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
		&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
		&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
		&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
		&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
		&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
		&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
}

const policyColumns = `id,organisation_id,jurisdiction_code,version,
	minimum_digital_consent_age,child_age_threshold,
	age_assurance_required,guardian_consent_required,guardian_consent_direct_offer_only,
	guardian_consent_only_for_consent_basis,require_verified_guardian,
	prohibit_behavioral_tracking,prohibit_behavioral_monitoring,prohibit_targeted_advertising,
	effective_from,effective_to,official_source_url,legal_citation,status,
	COALESCE(reviewed_by,''),created_at`

func (s *PostgresStore) CreatePolicy(ctx context.Context, tenantID, actor string, input PolicyInput) (Policy, error) {
	if err := ValidatePolicy(input); err != nil {
		return Policy{}, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
		tenantID+":"+input.OrganisationID+":"+input.JurisdictionCode); err != nil {
		return Policy{}, err
	}
	var version int
	if err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(version),0)+1 FROM child_privacy_policies
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3`,
		tenantID, input.OrganisationID, input.JurisdictionCode).Scan(&version); err != nil {
		return Policy{}, err
	}
	policy := Policy{
		ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		JurisdictionCode: input.JurisdictionCode, Version: version,
		MinimumDigitalConsentAge:           input.MinimumDigitalConsentAge,
		ChildAgeThreshold:                  input.ChildAgeThreshold,
		AgeAssuranceRequired:               input.AgeAssuranceRequired,
		GuardianConsentRequired:            input.GuardianConsentRequired,
		GuardianConsentDirectOfferOnly:     input.GuardianConsentDirectOfferOnly,
		GuardianConsentOnlyForConsentBasis: input.GuardianConsentOnlyForConsentBasis,
		RequireVerifiedGuardian:            input.RequireVerifiedGuardian,
		ProhibitBehavioralTracking:         input.ProhibitBehavioralTracking,
		ProhibitBehavioralMonitoring:       input.ProhibitBehavioralMonitoring,
		ProhibitTargetedAdvertising:        input.ProhibitTargetedAdvertising,
		EffectiveFrom:                      input.EffectiveFrom.UTC(), EffectiveTo: input.EffectiveTo,
		OfficialSourceURL: input.OfficialSourceURL, LegalCitation: input.LegalCitation,
		Status: "draft", CreatedBy: actor,
	}
	err = tx.QueryRow(ctx, `INSERT INTO child_privacy_policies
		(id,tenant_id,organisation_id,jurisdiction_code,version,minimum_digital_consent_age,
		 child_age_threshold,age_assurance_required,
		 guardian_consent_required,guardian_consent_direct_offer_only,
		 guardian_consent_only_for_consent_basis,require_verified_guardian,
		 prohibit_behavioral_tracking,prohibit_behavioral_monitoring,prohibit_targeted_advertising,
		 effective_from,effective_to,official_source_url,legal_citation,status,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,'draft',$20)
		RETURNING created_at`, policy.ID, tenantID, policy.OrganisationID, policy.JurisdictionCode,
		policy.Version, policy.MinimumDigitalConsentAge, policy.ChildAgeThreshold,
		policy.AgeAssuranceRequired, policy.GuardianConsentRequired,
		policy.GuardianConsentDirectOfferOnly, policy.GuardianConsentOnlyForConsentBasis,
		policy.RequireVerifiedGuardian, policy.ProhibitBehavioralTracking,
		policy.ProhibitBehavioralMonitoring, policy.ProhibitTargetedAdvertising,
		policy.EffectiveFrom, policy.EffectiveTo, policy.OfficialSourceURL, policy.LegalCitation,
		actor).Scan(&policy.CreatedAt)
	if err != nil {
		return Policy{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, policy.OrganisationID, "policy_created",
		actor, "", policy.ID, map[string]interface{}{
			"jurisdiction_code": policy.JurisdictionCode, "version": policy.Version,
		}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) SubmitPolicy(ctx context.Context, tenantID, actor, id string) (Policy, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	var policy Policy
	err = tx.QueryRow(ctx, `UPDATE child_privacy_policies SET status='pending_review',updated_at=NOW()
		WHERE tenant_id=$1 AND id=$2 AND status='draft'
		RETURNING `+policyColumns, tenantID, id).Scan(
		&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
		&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
		&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
		&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
		&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
		&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
		&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
		&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrConflict
	}
	if err != nil {
		return Policy{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, policy.OrganisationID, "policy_submitted",
		actor, "", policy.ID, map[string]interface{}{"version": policy.Version}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewPolicy(ctx context.Context, tenantID, reviewer string, input PolicyReview) (Policy, error) {
	if len(input.Rationale) < 10 || len(input.Rationale) > 2000 {
		return Policy{}, errors.New("review rationale must be between 10 and 2000 characters")
	}
	status := "rejected"
	if input.Approved {
		status = "approved"
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	var policy Policy
	err = tx.QueryRow(ctx, `UPDATE child_privacy_policies SET status=$1,reviewed_by=$2,
		review_rationale=$3,reviewed_at=NOW(),updated_at=NOW()
		WHERE tenant_id=$4 AND id=$5 AND status='pending_review' AND created_by<>$2
		RETURNING `+policyColumns, status, reviewer, input.Rationale, tenantID, input.ID).Scan(
		&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
		&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
		&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
		&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
		&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
		&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
		&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
		&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrConflict
	}
	if err != nil {
		return Policy{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, policy.OrganisationID, "policy_reviewed",
		reviewer, "", policy.ID, map[string]interface{}{
			"approved": input.Approved, "rationale": input.Rationale, "version": policy.Version,
		}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) ActivatePolicy(ctx context.Context, tenantID, actor, id string, active bool) (Policy, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	var policy Policy
	if active {
		err = tx.QueryRow(ctx, `SELECT `+policyColumns+` FROM child_privacy_policies
			WHERE tenant_id=$1 AND id=$2 AND status='approved' FOR UPDATE`, tenantID, id).Scan(
			&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
			&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
			&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
			&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
			&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
			&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
			&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
			&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return Policy{}, ErrConflict
		}
		if err != nil {
			return Policy{}, err
		}
		var overlap bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM child_privacy_policies p
			WHERE p.tenant_id=$1 AND p.organisation_id=$2 AND p.jurisdiction_code=$3
			  AND p.status='active' AND p.id<>$4
			  AND tstzrange(p.effective_from,p.effective_to,'[)') &&
			      tstzrange($5,$6,'[)')
		)`, tenantID, policy.OrganisationID, policy.JurisdictionCode, id,
			policy.EffectiveFrom, policy.EffectiveTo).Scan(&overlap); err != nil {
			return Policy{}, err
		}
		if overlap {
			return Policy{}, ErrConflict
		}
		err = tx.QueryRow(ctx, `UPDATE child_privacy_policies SET status='active',updated_at=NOW()
			WHERE tenant_id=$1 AND id=$2 AND status='approved' RETURNING `+policyColumns,
			tenantID, id).Scan(
			&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
			&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
			&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
			&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
			&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
			&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
			&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
			&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
	} else {
		err = tx.QueryRow(ctx, `UPDATE child_privacy_policies SET status='retired',updated_at=NOW()
			WHERE tenant_id=$1 AND id=$2 AND status='active'
			RETURNING `+policyColumns, tenantID, id).Scan(
			&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
			&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
			&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
			&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
			&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
			&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
			&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
			&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrConflict
	}
	if err != nil {
		return Policy{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, policy.OrganisationID, "policy_activation_changed",
		actor, "", policy.ID, map[string]interface{}{"active": active}); err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) ActivePolicy(ctx context.Context, tenantID, organisationID, jurisdiction string, at time.Time) (Policy, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Policy{}, err
	}
	defer tx.Rollback(ctx)
	var policy Policy
	err = tx.QueryRow(ctx, `SELECT `+policyColumns+` FROM child_privacy_policies
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3 AND status='active'
		  AND effective_from<=$4 AND (effective_to IS NULL OR effective_to>$4)
		ORDER BY version DESC LIMIT 1`, tenantID, organisationID, jurisdiction, at).Scan(
		&policy.ID, &policy.OrganisationID, &policy.JurisdictionCode, &policy.Version,
		&policy.MinimumDigitalConsentAge, &policy.ChildAgeThreshold,
		&policy.AgeAssuranceRequired, &policy.GuardianConsentRequired,
		&policy.GuardianConsentDirectOfferOnly, &policy.GuardianConsentOnlyForConsentBasis,
		&policy.RequireVerifiedGuardian, &policy.ProhibitBehavioralTracking,
		&policy.ProhibitBehavioralMonitoring, &policy.ProhibitTargetedAdvertising,
		&policy.EffectiveFrom, &policy.EffectiveTo, &policy.OfficialSourceURL,
		&policy.LegalCitation, &policy.Status, &policy.ReviewedBy, &policy.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Policy{}, ErrNotFound
	}
	if err != nil {
		return Policy{}, err
	}
	return policy, tx.Commit(ctx)
}

func (s *PostgresStore) RecordAgeAssessment(ctx context.Context, tenantID, actor string, assessment AgeAssessment) (AgeAssessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return AgeAssessment{}, err
	}
	defer tx.Rollback(ctx)
	var policyOrganisation string
	if err = tx.QueryRow(ctx, `SELECT organisation_id FROM child_privacy_policies
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND jurisdiction_code=$4
		  AND minimum_digital_consent_age=$5 AND child_age_threshold=$6 AND status='active'`,
		tenantID, assessment.OrganisationID, assessment.PolicyID, assessment.JurisdictionCode,
		assessment.MinimumDigitalConsentAge, assessment.ChildAgeThreshold).Scan(&policyOrganisation); errors.Is(err, pgx.ErrNoRows) {
		return AgeAssessment{}, ErrConflict
	} else if err != nil {
		return AgeAssessment{}, err
	}
	assessment.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `INSERT INTO child_age_assessments
		(id,tenant_id,organisation_id,subject_ref,jurisdiction_code,policy_id,
		 minimum_digital_consent_age,child_age_threshold,
		 age_band,provider,method,evidence_hash,assessed_at,expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING assessed_at`, assessment.ID, tenantID, assessment.OrganisationID,
		assessment.SubjectRef, assessment.JurisdictionCode, assessment.PolicyID,
		assessment.MinimumDigitalConsentAge, assessment.ChildAgeThreshold,
		assessment.AgeBand, assessment.Provider, assessment.Method,
		assessment.EvidenceHash, assessment.AssessedAt, assessment.ExpiresAt).Scan(&assessment.AssessedAt)
	if err != nil {
		return AgeAssessment{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, assessment.OrganisationID, "age_assessed",
		actor, assessment.SubjectRef, assessment.ID, map[string]interface{}{
			"jurisdiction_code": assessment.JurisdictionCode, "age_band": assessment.AgeBand,
			"policy_id": assessment.PolicyID, "provider": assessment.Provider, "method": assessment.Method,
		}); err != nil {
		return AgeAssessment{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return AgeAssessment{}, err
	}
	return assessment, nil
}

func (s *PostgresStore) AgeAssessment(ctx context.Context, tenantID, organisationID, subjectRef, jurisdiction string, at time.Time) (AgeAssessment, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return AgeAssessment{}, err
	}
	defer tx.Rollback(ctx)
	var assessment AgeAssessment
	err = tx.QueryRow(ctx, `SELECT id,organisation_id,subject_ref,jurisdiction_code,policy_id,
		minimum_digital_consent_age,child_age_threshold,age_band,provider,method,evidence_hash,assessed_at,expires_at
		FROM child_age_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND subject_ref=$3 AND jurisdiction_code=$4
		  AND assessed_at<=$5
		ORDER BY assessed_at DESC LIMIT 1`, tenantID, organisationID, subjectRef, jurisdiction, at).Scan(
		&assessment.ID, &assessment.OrganisationID, &assessment.SubjectRef, &assessment.JurisdictionCode,
		&assessment.PolicyID, &assessment.MinimumDigitalConsentAge, &assessment.ChildAgeThreshold,
		&assessment.AgeBand, &assessment.Provider,
		&assessment.Method, &assessment.EvidenceHash, &assessment.AssessedAt, &assessment.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgeAssessment{}, ErrNotFound
	}
	if err != nil {
		return AgeAssessment{}, err
	}
	return assessment, tx.Commit(ctx)
}

func (s *PostgresStore) CreateGuardianRelationship(ctx context.Context, tenantID, guardian string, input GuardianRelationshipInput) (GuardianRelationship, error) {
	if err := ValidateGuardianRelationship(input); err != nil {
		return GuardianRelationship{}, err
	}
	if !ValidOpaqueReference(guardian) || input.ChildSubjectRef == guardian {
		return GuardianRelationship{}, errors.New("guardian and child references must be distinct UUIDs")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return GuardianRelationship{}, err
	}
	defer tx.Rollback(ctx)
	relation := GuardianRelationship{
		ID: uuid.NewString(), OrganisationID: input.OrganisationID,
		ChildSubjectRef: input.ChildSubjectRef, GuardianSubject: guardian,
		RelationshipType: input.RelationshipType, VerificationMethod: input.VerificationMethod,
		EvidenceHash: input.EvidenceHash, Status: "pending", RequestedBy: guardian,
	}
	err = tx.QueryRow(ctx, `INSERT INTO child_guardian_relationships
		(id,tenant_id,organisation_id,child_subject_ref,guardian_subject_ref,relationship_type,
		 verification_method,evidence_hash,status,requested_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'pending',$5) RETURNING created_at`,
		relation.ID, tenantID, relation.OrganisationID, relation.ChildSubjectRef, relation.GuardianSubject,
		relation.RelationshipType, relation.VerificationMethod, relation.EvidenceHash).Scan(&relation.CreatedAt)
	if err != nil {
		return GuardianRelationship{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, relation.OrganisationID, "guardian_relationship_requested",
		guardian, relation.ChildSubjectRef, relation.ID, map[string]interface{}{
			"relationship_type": relation.RelationshipType, "verification_method": relation.VerificationMethod,
		}); err != nil {
		return GuardianRelationship{}, err
	}
	return relation, tx.Commit(ctx)
}

func (s *PostgresStore) ListGuardianRelationships(ctx context.Context, tenantID, organisationID, childRef string) ([]GuardianRelationship, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,child_subject_ref,guardian_subject_ref,
		relationship_type,verification_method,evidence_hash,status,requested_by,
		COALESCE(reviewed_by,''),COALESCE(review_rationale,''),created_at,reviewed_at
		FROM child_guardian_relationships
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR child_subject_ref=$3)
		ORDER BY created_at DESC`, tenantID, organisationID, childRef)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	relationships := make([]GuardianRelationship, 0)
	for rows.Next() {
		var relation GuardianRelationship
		if err = rows.Scan(&relation.ID, &relation.OrganisationID, &relation.ChildSubjectRef,
			&relation.GuardianSubject, &relation.RelationshipType, &relation.VerificationMethod,
			&relation.EvidenceHash, &relation.Status, &relation.RequestedBy, &relation.ReviewedBy,
			&relation.ReviewRationale, &relation.CreatedAt, &relation.ReviewedAt); err != nil {
			return nil, err
		}
		relationships = append(relationships, relation)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return relationships, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewGuardianRelationship(ctx context.Context, tenantID, reviewer string, input GuardianRelationshipReview) (GuardianRelationship, error) {
	if input.Decision != "verified" && input.Decision != "rejected" && input.Decision != "revoked" {
		return GuardianRelationship{}, errors.New("relationship decision must be verified, rejected, or revoked")
	}
	if len(input.Rationale) < 10 || len(input.Rationale) > 2000 {
		return GuardianRelationship{}, errors.New("review rationale must be between 10 and 2000 characters")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return GuardianRelationship{}, err
	}
	defer tx.Rollback(ctx)
	var relation GuardianRelationship
	err = tx.QueryRow(ctx, `UPDATE child_guardian_relationships SET status=$1,reviewed_by=$2,
		review_rationale=$3,reviewed_at=NOW(),updated_at=NOW()
		WHERE tenant_id=$4 AND id=$5 AND requested_by<>$2
		  AND ((status='pending' AND $1 IN ('verified','rejected')) OR (status='verified' AND $1='revoked'))
		RETURNING id,organisation_id,child_subject_ref,guardian_subject_ref,relationship_type,
		verification_method,evidence_hash,status,requested_by,COALESCE(reviewed_by,''),
		COALESCE(review_rationale,''),created_at,reviewed_at`,
		input.Decision, reviewer, input.Rationale, tenantID, input.ID).Scan(
		&relation.ID, &relation.OrganisationID, &relation.ChildSubjectRef, &relation.GuardianSubject,
		&relation.RelationshipType, &relation.VerificationMethod, &relation.EvidenceHash,
		&relation.Status, &relation.RequestedBy, &relation.ReviewedBy, &relation.ReviewRationale,
		&relation.CreatedAt, &relation.ReviewedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return GuardianRelationship{}, ErrConflict
	}
	if err != nil {
		return GuardianRelationship{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, relation.OrganisationID, "guardian_relationship_"+input.Decision,
		reviewer, relation.ChildSubjectRef, relation.ID, map[string]interface{}{"rationale": input.Rationale}); err != nil {
		return GuardianRelationship{}, err
	}
	return relation, tx.Commit(ctx)
}

func (s *PostgresStore) RecordGuardianConsent(ctx context.Context, tenantID, guardian string, input GuardianConsentInput, policyID string) (GuardianConsentEvent, error) {
	if err := ValidateGuardianConsent(input); err != nil {
		return GuardianConsentEvent{}, err
	}
	noticeID, err := uuid.Parse(input.NoticeID)
	if err != nil {
		return GuardianConsentEvent{}, err
	}
	action := input.Action
	if action != "grant" && action != "withdraw" {
		return GuardianConsentEvent{}, errors.New("consent action must be grant or withdraw")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return GuardianConsentEvent{}, err
	}
	defer tx.Rollback(ctx)
	var existing GuardianConsentEvent
	err = tx.QueryRow(ctx, `SELECT id,organisation_id,child_subject_ref,guardian_subject_ref,
		jurisdiction_code,purpose_code,policy_id::text,notice_id::text,notice_code,notice_version,
		notice_hash,action,evidence_hash,occurred_at
		FROM child_guardian_consent_events
		WHERE tenant_id=$1 AND organisation_id=$2 AND idempotency_key=$3`,
		tenantID, input.OrganisationID, input.IdempotencyKey).Scan(
		&existing.ID, &existing.OrganisationID, &existing.ChildSubjectRef, &existing.GuardianSubject,
		&existing.JurisdictionCode, &existing.PurposeCode, &existing.PolicyID, &existing.NoticeID,
		&existing.NoticeCode, &existing.NoticeVersion, &existing.NoticeHash,
		&existing.Action, &existing.EvidenceHash, &existing.OccurredAt)
	if err == nil {
		if existing.GuardianSubject != guardian || existing.ChildSubjectRef != input.ChildSubjectRef ||
			existing.JurisdictionCode != input.JurisdictionCode || existing.PurposeCode != input.PurposeCode ||
			existing.NoticeID != noticeID.String() || existing.Action != action ||
			existing.EvidenceHash != input.EvidenceHash {
			return GuardianConsentEvent{}, ErrConflict
		}
		return existing, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return GuardianConsentEvent{}, err
	}
	var relationshipExists bool
	relationshipStatus := "verified"
	if action == "withdraw" {
		relationshipStatus = "revoked"
	}
	if err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM child_guardian_relationships
		WHERE tenant_id=$1 AND organisation_id=$2 AND child_subject_ref=$3
		  AND guardian_subject_ref=$4 AND status IN ('verified',$5)
	)`, tenantID, input.OrganisationID, input.ChildSubjectRef, guardian, relationshipStatus).Scan(&relationshipExists); err != nil {
		return GuardianConsentEvent{}, err
	}
	if !relationshipExists {
		return GuardianConsentEvent{}, ErrConflict
	}
	var policyStatus string
	if err = tx.QueryRow(ctx, `SELECT status FROM child_privacy_policies
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND jurisdiction_code=$4 AND status='active' AND effective_from<=NOW()
		  AND (effective_to IS NULL OR effective_to>NOW())`,
		tenantID, input.OrganisationID, policyID, input.JurisdictionCode).Scan(&policyStatus); errors.Is(err, pgx.ErrNoRows) {
		return GuardianConsentEvent{}, ErrConflict
	} else if err != nil {
		return GuardianConsentEvent{}, err
	}
	var purposeID string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM privacy_purposes
		WHERE tenant_id=$1 AND organisation_id=$2 AND purpose_code=$3 AND active
		  AND jurisdiction_codes @> ARRAY[$4]::text[]`,
		tenantID, input.OrganisationID, input.PurposeCode, input.JurisdictionCode).Scan(&purposeID); errors.Is(err, pgx.ErrNoRows) {
		return GuardianConsentEvent{}, ErrConflict
	} else if err != nil {
		return GuardianConsentEvent{}, err
	}
	var noticeCode string
	var noticeVersion int
	var noticeHash string
	if err = tx.QueryRow(ctx, `SELECT notice_code,version,content_hash FROM privacy_notices
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND status='published'
		  AND jurisdiction_codes @> ARRAY[$4]::text[]
		  AND (effective_from IS NULL OR effective_from<=NOW())
		  AND EXISTS (
			SELECT 1 FROM privacy_notice_purposes np
			WHERE np.tenant_id=privacy_notices.tenant_id
			  AND np.organisation_id=privacy_notices.organisation_id
			  AND np.notice_id=privacy_notices.id AND np.purpose_id=$5
		  )`,
		tenantID, input.OrganisationID, noticeID.String(), input.JurisdictionCode, purposeID).Scan(
		&noticeCode, &noticeVersion, &noticeHash); errors.Is(err, pgx.ErrNoRows) {
		return GuardianConsentEvent{}, ErrConflict
	} else if err != nil {
		return GuardianConsentEvent{}, err
	}
	if action == "withdraw" {
		var hasGrant bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM child_guardian_consent_events e
			WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.child_subject_ref=$3
			  AND e.guardian_subject_ref=$4 AND e.jurisdiction_code=$5 AND e.purpose_code=$6
			  AND e.action='grant'
			  AND NOT EXISTS (
				SELECT 1 FROM child_guardian_consent_events later
				WHERE later.tenant_id=e.tenant_id AND later.organisation_id=e.organisation_id
				  AND later.child_subject_ref=e.child_subject_ref
				  AND later.guardian_subject_ref=e.guardian_subject_ref
				  AND later.jurisdiction_code=e.jurisdiction_code AND later.purpose_code=e.purpose_code
				  AND (later.occurred_at,later.id)>(e.occurred_at,e.id)
			  )
		)`, tenantID, input.OrganisationID, input.ChildSubjectRef, guardian,
			input.JurisdictionCode, input.PurposeCode).Scan(&hasGrant); err != nil {
			return GuardianConsentEvent{}, err
		}
		if !hasGrant {
			return GuardianConsentEvent{}, ErrConflict
		}
	}
	event := GuardianConsentEvent{
		ID: uuid.NewString(), OrganisationID: input.OrganisationID, ChildSubjectRef: input.ChildSubjectRef,
		GuardianSubject: guardian, JurisdictionCode: input.JurisdictionCode,
		PurposeCode: input.PurposeCode, PolicyID: policyID, NoticeID: noticeID.String(), NoticeCode: noticeCode,
		NoticeVersion: noticeVersion, NoticeHash: noticeHash, Action: action,
		EvidenceHash: input.EvidenceHash,
	}
	err = tx.QueryRow(ctx, `INSERT INTO child_guardian_consent_events
		(id,tenant_id,organisation_id,child_subject_ref,guardian_subject_ref,jurisdiction_code,
		 purpose_code,purpose_id,policy_id,notice_id,notice_code,notice_version,notice_hash,
		 action,evidence_hash,idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING occurred_at`,
		event.ID, tenantID, event.OrganisationID, event.ChildSubjectRef, event.GuardianSubject,
		event.JurisdictionCode, event.PurposeCode, purposeID, policyID, event.NoticeID,
		event.NoticeCode, event.NoticeVersion, event.NoticeHash, event.Action, event.EvidenceHash,
		input.IdempotencyKey).Scan(&event.OccurredAt)
	if err != nil {
		return GuardianConsentEvent{}, err
	}
	if err = appendAudit(ctx, tx, tenantID, event.OrganisationID, "guardian_consent_"+action,
		guardian, event.ChildSubjectRef, event.ID, map[string]interface{}{
			"jurisdiction_code": event.JurisdictionCode, "purpose_code": event.PurposeCode,
			"policy_id": policyID, "notice_code": event.NoticeCode, "notice_version": event.NoticeVersion,
		}); err != nil {
		return GuardianConsentEvent{}, err
	}
	return event, tx.Commit(ctx)
}

func (s *PostgresStore) HasGuardianConsent(ctx context.Context, tenantID, organisationID, subjectRef, jurisdiction, purpose, policyID string, at time.Time) (bool, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var granted bool
	err = tx.QueryRow(ctx, `SELECT COALESCE((
		SELECT e.action='grant'
		FROM child_guardian_consent_events e
		JOIN child_guardian_relationships g
		  ON g.tenant_id=e.tenant_id AND g.organisation_id=e.organisation_id
		 AND g.child_subject_ref=e.child_subject_ref
		 AND g.guardian_subject_ref=e.guardian_subject_ref AND g.status='verified'
		WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.child_subject_ref=$3
		  AND e.jurisdiction_code=$4 AND e.purpose_code=$5 AND e.policy_id=$6
		  AND e.occurred_at<=$7
		ORDER BY e.occurred_at DESC,e.id DESC LIMIT 1
	),false)`, tenantID, organisationID, subjectRef, jurisdiction, purpose, policyID, at).Scan(&granted)
	if err != nil {
		return false, err
	}
	return granted, tx.Commit(ctx)
}

func (s *PostgresStore) Evaluate(ctx context.Context, tenantID, actor string, input EvaluationInput, at time.Time) (EvaluationResult, error) {
	if err := ValidateEvaluationInput(input); err != nil {
		return EvaluationResult{}, err
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return EvaluationResult{}, err
	}
	defer tx.Rollback(ctx)
	var profile Policy
	err = tx.QueryRow(ctx, `SELECT `+policyColumns+` FROM child_privacy_policies
		WHERE tenant_id=$1 AND organisation_id=$2 AND jurisdiction_code=$3 AND status='active'
		  AND effective_from<=$4 AND (effective_to IS NULL OR effective_to>$4)
		ORDER BY version DESC LIMIT 1`, tenantID, input.OrganisationID, input.JurisdictionCode, at).Scan(
		&profile.ID, &profile.OrganisationID, &profile.JurisdictionCode, &profile.Version,
		&profile.MinimumDigitalConsentAge, &profile.ChildAgeThreshold,
		&profile.AgeAssuranceRequired, &profile.GuardianConsentRequired,
		&profile.GuardianConsentDirectOfferOnly, &profile.GuardianConsentOnlyForConsentBasis,
		&profile.RequireVerifiedGuardian, &profile.ProhibitBehavioralTracking,
		&profile.ProhibitBehavioralMonitoring, &profile.ProhibitTargetedAdvertising,
		&profile.EffectiveFrom, &profile.EffectiveTo, &profile.OfficialSourceURL,
		&profile.LegalCitation, &profile.Status, &profile.ReviewedBy, &profile.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		result := Evaluate(Policy{}, input, AgeAssessment{}, false, false, at)
		if err = appendAudit(ctx, tx, tenantID, input.OrganisationID, "processing_evaluated",
			actor, input.SubjectRef, "", evaluationDetails(input, result)); err != nil {
			return EvaluationResult{}, err
		}
		return result, tx.Commit(ctx)
	}
	if err != nil {
		return EvaluationResult{}, err
	}
	var age AgeAssessment
	ageErr := tx.QueryRow(ctx, `SELECT id,organisation_id,subject_ref,jurisdiction_code,policy_id,
		minimum_digital_consent_age,child_age_threshold,age_band,provider,method,evidence_hash,assessed_at,expires_at
		FROM child_age_assessments
		WHERE tenant_id=$1 AND organisation_id=$2 AND subject_ref=$3 AND jurisdiction_code=$4
		  AND assessed_at<=$5
		ORDER BY assessed_at DESC LIMIT 1`,
		tenantID, input.OrganisationID, input.SubjectRef, input.JurisdictionCode, at).Scan(
		&age.ID, &age.OrganisationID, &age.SubjectRef, &age.JurisdictionCode, &age.PolicyID,
		&age.MinimumDigitalConsentAge, &age.ChildAgeThreshold, &age.AgeBand, &age.Provider,
		&age.Method, &age.EvidenceHash,
		&age.AssessedAt, &age.ExpiresAt)
	if ageErr != nil && !errors.Is(ageErr, pgx.ErrNoRows) {
		return EvaluationResult{}, ageErr
	}
	var relationship bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM child_guardian_relationships
		WHERE tenant_id=$1 AND organisation_id=$2 AND child_subject_ref=$3
		  AND status='verified'
	)`, tenantID, input.OrganisationID, input.SubjectRef).Scan(&relationship); err != nil {
		return EvaluationResult{}, err
	}
	var consentGranted bool
	if err = tx.QueryRow(ctx, `SELECT COALESCE((
		SELECT e.action='grant'
		FROM child_guardian_consent_events e
		JOIN child_guardian_relationships g
		  ON g.tenant_id=e.tenant_id AND g.organisation_id=e.organisation_id
		 AND g.child_subject_ref=e.child_subject_ref
		 AND g.guardian_subject_ref=e.guardian_subject_ref AND g.status='verified'
		WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.child_subject_ref=$3
		  AND e.jurisdiction_code=$4 AND e.purpose_code=$5 AND e.policy_id=$6
		  AND e.occurred_at<=$7
		ORDER BY e.occurred_at DESC,e.id DESC LIMIT 1
	),false)`, tenantID, input.OrganisationID, input.SubjectRef,
		input.JurisdictionCode, input.PurposeCode, profile.ID, at).Scan(&consentGranted); err != nil {
		return EvaluationResult{}, err
	}
	result := Evaluate(profile, input, age, relationship, consentGranted, at)
	if err = appendAudit(ctx, tx, tenantID, input.OrganisationID, "processing_evaluated",
		actor, input.SubjectRef, profile.ID, evaluationDetails(input, result)); err != nil {
		return EvaluationResult{}, err
	}
	return result, tx.Commit(ctx)
}

func evaluationDetails(input EvaluationInput, result EvaluationResult) map[string]interface{} {
	return map[string]interface{}{
		"decision": result.Decision, "jurisdiction_code": input.JurisdictionCode,
		"purpose_code": input.PurposeCode, "policy_id": result.PolicyID,
		"policy_version": result.PolicyVersion, "age_band": result.AgeBand,
		"guardian_consent":       result.GuardianConsent,
		"direct_offer_to_child":  input.DirectOfferToChild,
		"consent_is_legal_basis": input.ConsentIsLegalBasis,
		"behavioral_tracking":    input.BehavioralTracking,
		"behavioral_monitoring":  input.BehavioralMonitoring,
		"targeted_advertising":   input.TargetedAdvertising,
	}
}

func (s *PostgresStore) ListAudit(ctx context.Context, tenantID, organisationID string, limit int) ([]AuditEvent, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,event_type,actor_subject,
		COALESCE(subject_ref,''),COALESCE(target_id::text,''),details,occurred_at
		FROM child_privacy_audit_events
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY occurred_at DESC LIMIT $3`, tenantID, organisationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]AuditEvent, 0)
	for rows.Next() {
		var event AuditEvent
		var raw []byte
		if err = rows.Scan(&event.ID, &event.OrganisationID, &event.EventType,
			&event.ActorSubject, &event.SubjectRef, &event.TargetID, &raw, &event.OccurredAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &event.Details); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return events, tx.Commit(ctx)
}

func appendAudit(ctx context.Context, tx pgx.Tx, tenantID, organisationID, eventType, actor, subjectRef, targetID string, details map[string]interface{}) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode child privacy audit details: %w", err)
	}
	_, err = tx.Exec(ctx, `INSERT INTO child_privacy_audit_events
		(id,tenant_id,organisation_id,event_type,actor_subject,subject_ref,target_id,details)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,'')::uuid,$8)`,
		uuid.NewString(), tenantID, organisationID, eventType, actor, subjectRef, targetID, encoded)
	return err
}
