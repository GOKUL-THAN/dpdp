CREATE TABLE child_privacy_policies (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,3})?$'),
    version INTEGER NOT NULL CHECK (version > 0),
    minimum_digital_consent_age SMALLINT NOT NULL CHECK (minimum_digital_consent_age BETWEEN 1 AND 21),
    child_age_threshold SMALLINT NOT NULL CHECK (child_age_threshold BETWEEN 1 AND 21),
    age_assurance_required BOOLEAN NOT NULL DEFAULT true,
    guardian_consent_required BOOLEAN NOT NULL DEFAULT true,
    guardian_consent_direct_offer_only BOOLEAN NOT NULL DEFAULT false,
    guardian_consent_only_for_consent_basis BOOLEAN NOT NULL DEFAULT false,
    require_verified_guardian BOOLEAN NOT NULL DEFAULT true,
    prohibit_behavioral_tracking BOOLEAN NOT NULL DEFAULT false,
    prohibit_behavioral_monitoring BOOLEAN NOT NULL DEFAULT false,
    prohibit_targeted_advertising BOOLEAN NOT NULL DEFAULT false,
    effective_from TIMESTAMPTZ NOT NULL,
    effective_to TIMESTAMPTZ,
    official_source_url TEXT NOT NULL CHECK (official_source_url ~ '^https://[^[:space:]]+$'),
    legal_citation TEXT NOT NULL CHECK (length(trim(legal_citation)) BETWEEN 1 AND 500),
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN (
        'draft','pending_review','approved','rejected','active','retired'
    )),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,jurisdiction_code,version),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (effective_to IS NULL OR effective_to > effective_from),
    CHECK (minimum_digital_consent_age <= child_age_threshold),
    CHECK (NOT guardian_consent_direct_offer_only OR guardian_consent_required),
    CHECK (NOT guardian_consent_only_for_consent_basis OR guardian_consent_required),
    CHECK ((status IN ('pending_review','approved','rejected','active','retired')) OR reviewed_by IS NULL),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_child_privacy_policies
    ON child_privacy_policies(tenant_id,organisation_id,jurisdiction_code,status,version DESC);

CREATE TABLE child_age_assessments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    subject_ref TEXT NOT NULL CHECK (subject_ref ~* '^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$'),
    jurisdiction_code TEXT NOT NULL,
    policy_id UUID NOT NULL,
    minimum_digital_consent_age SMALLINT NOT NULL CHECK (minimum_digital_consent_age BETWEEN 1 AND 21),
    child_age_threshold SMALLINT NOT NULL CHECK (child_age_threshold BETWEEN 1 AND 21),
    age_band TEXT NOT NULL CHECK (age_band IN (
        'under_guardian_consent_age','child_above_guardian_consent_age','at_or_above_child_age'
    )),
    provider TEXT NOT NULL CHECK (provider ~ '^[a-z0-9][a-z0-9_.:-]{0,99}$'),
    method TEXT NOT NULL CHECK (method ~ '^[a-z0-9][a-z0-9_.:-]{0,99}$'),
    evidence_hash CHAR(64) NOT NULL CHECK (evidence_hash ~ '^[a-f0-9]{64}$'),
    assessed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,policy_id)
        REFERENCES child_privacy_policies(tenant_id,organisation_id,id),
    CHECK (minimum_digital_consent_age <= child_age_threshold),
    CHECK (age_band <> 'child_above_guardian_consent_age' OR
           minimum_digital_consent_age < child_age_threshold),
    CHECK (expires_at > assessed_at AND expires_at <= assessed_at + INTERVAL '1 year'),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_child_age_assessments_latest
    ON child_age_assessments(tenant_id,organisation_id,subject_ref,jurisdiction_code,assessed_at DESC);

CREATE TABLE child_guardian_relationships (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    child_subject_ref TEXT NOT NULL CHECK (child_subject_ref ~* '^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$'),
    guardian_subject_ref TEXT NOT NULL CHECK (guardian_subject_ref ~* '^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$'),
    relationship_type TEXT NOT NULL CHECK (relationship_type IN ('parent','legal_guardian')),
    verification_method TEXT NOT NULL CHECK (verification_method IN (
        'provider_attestation','document_review','existing_relationship'
    )),
    evidence_hash CHAR(64) NOT NULL CHECK (evidence_hash ~ '^[a-f0-9]{64}$'),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','verified','rejected','revoked')),
    requested_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (child_subject_ref <> guardian_subject_ref),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (reviewed_by IS NULL OR reviewed_by <> requested_by),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE UNIQUE INDEX idx_child_guardian_active_relationship
    ON child_guardian_relationships(tenant_id,organisation_id,child_subject_ref,guardian_subject_ref)
    WHERE status IN ('pending','verified');

CREATE TABLE child_guardian_consent_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    child_subject_ref TEXT NOT NULL CHECK (child_subject_ref ~* '^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$'),
    guardian_subject_ref TEXT NOT NULL CHECK (guardian_subject_ref ~* '^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$'),
    jurisdiction_code TEXT NOT NULL,
    purpose_code TEXT NOT NULL CHECK (purpose_code ~ '^[a-z0-9][a-z0-9_.:-]{0,99}$'),
    purpose_id UUID NOT NULL,
    policy_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    notice_code TEXT NOT NULL CHECK (notice_code ~ '^[a-z0-9][a-z0-9_.:-]{0,99}$'),
    notice_version INTEGER NOT NULL CHECK (notice_version > 0),
    notice_hash CHAR(64) NOT NULL CHECK (notice_hash ~ '^[a-f0-9]{64}$'),
    action TEXT NOT NULL CHECK (action IN ('grant','withdraw')),
    evidence_hash CHAR(64) NOT NULL CHECK (evidence_hash ~ '^[a-f0-9]{64}$'),
    idempotency_key TEXT,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,purpose_id)
        REFERENCES privacy_purposes(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,policy_id)
        REFERENCES child_privacy_policies(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,notice_id)
        REFERENCES privacy_notices(tenant_id,organisation_id,id),
    CHECK (child_subject_ref <> guardian_subject_ref),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE UNIQUE INDEX idx_child_consent_idempotency
    ON child_guardian_consent_events(tenant_id,organisation_id,idempotency_key)
    WHERE idempotency_key IS NOT NULL;
CREATE INDEX idx_child_consent_latest
    ON child_guardian_consent_events(
        tenant_id,organisation_id,child_subject_ref,jurisdiction_code,purpose_code,occurred_at DESC
    );

CREATE TABLE child_privacy_audit_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    actor_subject TEXT NOT NULL,
    subject_ref TEXT CHECK (subject_ref IS NULL OR subject_ref ~* '^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{64})$'),
    target_id UUID,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id)
);
CREATE INDEX idx_child_privacy_audit_timeline
    ON child_privacy_audit_events(tenant_id,organisation_id,occurred_at DESC,id);

CREATE OR REPLACE FUNCTION guard_child_privacy_policy() RETURNS trigger AS $$
DECLARE
    policy_lock_key BIGINT;
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'child privacy policies are retained for audit';
    END IF;
    IF TG_OP='INSERT' THEN
        IF NEW.status<>'draft' THEN
            RAISE EXCEPTION 'child privacy policies must start in draft';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
       NEW.version IS DISTINCT FROM OLD.version OR
       NEW.minimum_digital_consent_age IS DISTINCT FROM OLD.minimum_digital_consent_age OR
       NEW.child_age_threshold IS DISTINCT FROM OLD.child_age_threshold OR
       NEW.age_assurance_required IS DISTINCT FROM OLD.age_assurance_required OR
       NEW.guardian_consent_required IS DISTINCT FROM OLD.guardian_consent_required OR
       NEW.guardian_consent_direct_offer_only IS DISTINCT FROM OLD.guardian_consent_direct_offer_only OR
       NEW.guardian_consent_only_for_consent_basis IS DISTINCT FROM OLD.guardian_consent_only_for_consent_basis OR
       NEW.require_verified_guardian IS DISTINCT FROM OLD.require_verified_guardian OR
       NEW.prohibit_behavioral_tracking IS DISTINCT FROM OLD.prohibit_behavioral_tracking OR
       NEW.prohibit_behavioral_monitoring IS DISTINCT FROM OLD.prohibit_behavioral_monitoring OR
       NEW.prohibit_targeted_advertising IS DISTINCT FROM OLD.prohibit_targeted_advertising OR
       NEW.effective_from IS DISTINCT FROM OLD.effective_from OR NEW.effective_to IS DISTINCT FROM OLD.effective_to OR
       NEW.official_source_url IS DISTINCT FROM OLD.official_source_url OR
       NEW.legal_citation IS DISTINCT FROM OLD.legal_citation OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'child privacy policy definitions are immutable; create a new version';
    END IF;
    IF NEW.status IS NOT DISTINCT FROM OLD.status THEN
        IF NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by OR
           NEW.review_rationale IS DISTINCT FROM OLD.review_rationale OR
           NEW.reviewed_at IS DISTINCT FROM OLD.reviewed_at THEN
            RAISE EXCEPTION 'child privacy policy review evidence is immutable';
        END IF;
        RETURN NEW;
    END IF;
    IF NOT (
        (OLD.status='draft' AND NEW.status='pending_review') OR
        (OLD.status='pending_review' AND NEW.status IN ('approved','rejected')) OR
        (OLD.status='approved' AND NEW.status='active') OR
        (OLD.status='active' AND NEW.status='retired')
    ) THEN
        RAISE EXCEPTION 'invalid child privacy policy state transition';
    END IF;
    IF OLD.status='pending_review' AND
       (NEW.reviewed_by IS NULL OR NEW.reviewed_at IS NULL OR NEW.review_rationale IS NULL OR
        NEW.reviewed_by=OLD.created_by) THEN
        RAISE EXCEPTION 'independent legal review with rationale is required';
    END IF;
    IF OLD.status<>'pending_review' AND
       (NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by OR
        NEW.review_rationale IS DISTINCT FROM OLD.review_rationale OR
        NEW.reviewed_at IS DISTINCT FROM OLD.reviewed_at) THEN
        RAISE EXCEPTION 'child privacy policy review evidence is immutable';
    END IF;
    IF NEW.status='active' THEN
        policy_lock_key := hashtextextended(
            NEW.tenant_id::text || ':' || NEW.organisation_id::text || ':' || NEW.jurisdiction_code, 0
        );
        PERFORM pg_advisory_xact_lock(policy_lock_key);
        IF EXISTS (
            SELECT 1 FROM child_privacy_policies p
            WHERE p.tenant_id=NEW.tenant_id AND p.organisation_id=NEW.organisation_id
              AND p.jurisdiction_code=NEW.jurisdiction_code AND p.status='active' AND p.id<>NEW.id
              AND tstzrange(p.effective_from,p.effective_to,'[)') &&
                  tstzrange(NEW.effective_from,NEW.effective_to,'[)')
        ) THEN
            RAISE EXCEPTION 'active child privacy policy dates may not overlap';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_child_guardian_relationship() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'guardian relationship evidence is retained for audit';
    END IF;
    IF TG_OP='INSERT' THEN
        IF NEW.status<>'pending' THEN
            RAISE EXCEPTION 'guardian relationships must start pending verification';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.child_subject_ref IS DISTINCT FROM OLD.child_subject_ref OR
       NEW.guardian_subject_ref IS DISTINCT FROM OLD.guardian_subject_ref OR
       NEW.relationship_type IS DISTINCT FROM OLD.relationship_type OR
       NEW.verification_method IS DISTINCT FROM OLD.verification_method OR
       NEW.evidence_hash IS DISTINCT FROM OLD.evidence_hash OR
       NEW.requested_by IS DISTINCT FROM OLD.requested_by OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.requested_by OR
       NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR NEW.reviewed_at IS NULL OR
       NOT ((OLD.status='pending' AND NEW.status IN ('verified','rejected')) OR
            (OLD.status='verified' AND NEW.status='revoked')) THEN
        RAISE EXCEPTION 'invalid guardian relationship review transition';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_child_consent_event() RETURNS trigger AS $$
DECLARE
    relationship_valid BOOLEAN;
    policy_valid BOOLEAN;
    notice_valid BOOLEAN;
    purpose_valid BOOLEAN;
    prior_grant BOOLEAN;
BEGIN
    IF TG_OP<>'INSERT' THEN
        RAISE EXCEPTION 'guardian consent evidence is append-only';
    END IF;
    SELECT EXISTS (
        SELECT 1 FROM child_guardian_relationships g
        WHERE g.tenant_id=NEW.tenant_id AND g.organisation_id=NEW.organisation_id
          AND g.child_subject_ref=NEW.child_subject_ref
          AND g.guardian_subject_ref=NEW.guardian_subject_ref
          AND (g.status='verified' OR (NEW.action='withdraw' AND g.status='revoked'))
    ) INTO relationship_valid;
    SELECT EXISTS (
        SELECT 1 FROM child_privacy_policies p
        WHERE p.tenant_id=NEW.tenant_id AND p.organisation_id=NEW.organisation_id
          AND p.id=NEW.policy_id AND p.jurisdiction_code=NEW.jurisdiction_code
          AND p.status='active' AND p.effective_from<=NEW.occurred_at
          AND (p.effective_to IS NULL OR p.effective_to>NEW.occurred_at)
    ) INTO policy_valid;
    SELECT EXISTS (
        SELECT 1 FROM privacy_notices n
        WHERE n.tenant_id=NEW.tenant_id AND n.organisation_id=NEW.organisation_id
          AND n.id=NEW.notice_id AND n.notice_code=NEW.notice_code
          AND n.version=NEW.notice_version AND n.content_hash=NEW.notice_hash
          AND n.status='published' AND NEW.jurisdiction_code=ANY(n.jurisdiction_codes)
          AND (n.effective_from IS NULL OR n.effective_from<=NEW.occurred_at)
          AND EXISTS (
              SELECT 1 FROM privacy_notice_purposes np
              WHERE np.tenant_id=n.tenant_id AND np.organisation_id=n.organisation_id
                AND np.notice_id=n.id AND np.purpose_id=NEW.purpose_id
          )
    ) INTO notice_valid;
    SELECT EXISTS (
        SELECT 1 FROM privacy_purposes p
        WHERE p.tenant_id=NEW.tenant_id AND p.organisation_id=NEW.organisation_id
          AND p.id=NEW.purpose_id AND p.purpose_code=NEW.purpose_code AND p.active
          AND NEW.jurisdiction_code=ANY(p.jurisdiction_codes)
    ) INTO purpose_valid;
    IF NEW.action='withdraw' THEN
        SELECT EXISTS (
            SELECT 1 FROM child_guardian_consent_events e
            WHERE e.tenant_id=NEW.tenant_id AND e.organisation_id=NEW.organisation_id
              AND e.child_subject_ref=NEW.child_subject_ref
              AND e.guardian_subject_ref=NEW.guardian_subject_ref
              AND e.jurisdiction_code=NEW.jurisdiction_code AND e.purpose_code=NEW.purpose_code
              AND e.action='grant'
              AND NOT EXISTS (
                SELECT 1 FROM child_guardian_consent_events later
                WHERE later.tenant_id=e.tenant_id AND later.organisation_id=e.organisation_id
                  AND later.child_subject_ref=e.child_subject_ref
                  AND later.guardian_subject_ref=e.guardian_subject_ref
                  AND later.jurisdiction_code=e.jurisdiction_code
                  AND later.purpose_code=e.purpose_code
                  AND (later.occurred_at,later.id)>(e.occurred_at,e.id)
              )
        ) INTO prior_grant;
    ELSE
        prior_grant := true;
    END IF;
    IF NOT relationship_valid OR NOT policy_valid OR NOT notice_valid OR
       NOT purpose_valid OR NOT prior_grant THEN
        RAISE EXCEPTION 'guardian consent requires a verified relationship, active policy and purpose, and published notice';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_child_privacy_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'child privacy evidence and audit events are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER child_privacy_policy_guard
    BEFORE INSERT OR UPDATE OR DELETE ON child_privacy_policies
    FOR EACH ROW EXECUTE FUNCTION guard_child_privacy_policy();
CREATE TRIGGER child_age_assessment_append_only
    BEFORE UPDATE OR DELETE ON child_age_assessments
    FOR EACH ROW EXECUTE FUNCTION reject_child_privacy_mutation();
CREATE TRIGGER child_guardian_relationship_guard
    BEFORE INSERT OR UPDATE OR DELETE ON child_guardian_relationships
    FOR EACH ROW EXECUTE FUNCTION guard_child_guardian_relationship();
CREATE TRIGGER child_guardian_consent_guard
    BEFORE INSERT OR UPDATE OR DELETE ON child_guardian_consent_events
    FOR EACH ROW EXECUTE FUNCTION guard_child_consent_event();
CREATE TRIGGER child_privacy_audit_append_only
    BEFORE UPDATE OR DELETE ON child_privacy_audit_events
    FOR EACH ROW EXECUTE FUNCTION reject_child_privacy_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'child_privacy_policies','child_age_assessments','child_guardian_relationships',
        'child_guardian_consent_events','child_privacy_audit_events'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I USING (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid)',
            table_name
        );
    END LOOP;
END;
$$;
