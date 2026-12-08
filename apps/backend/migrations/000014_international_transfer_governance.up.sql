CREATE TABLE transfer_cases (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    parent_transfer_id UUID,
    source_jurisdiction TEXT NOT NULL CHECK (source_jurisdiction ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    destination_jurisdiction TEXT NOT NULL CHECK (destination_jurisdiction ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    data_categories JSONB NOT NULL CHECK (jsonb_typeof(data_categories) = 'array'),
    purpose TEXT NOT NULL CHECK (length(trim(purpose)) BETWEEN 1 AND 2000),
    recipient TEXT NOT NULL CHECK (length(trim(recipient)) BETWEEN 1 AND 500),
    recipient_role TEXT NOT NULL CHECK (recipient_role IN ('controller','processor','joint_controller','other')),
    data_location TEXT NOT NULL CHECK (length(trim(data_location)) BETWEEN 1 AND 255),
    estimated_data_subjects BIGINT NOT NULL DEFAULT 0 CHECK (estimated_data_subjects >= 0),
    sensitive_data_subjects BIGINT NOT NULL DEFAULT 0 CHECK (
        sensitive_data_subjects >= 0 AND sensitive_data_subjects <= estimated_data_subjects
    ),
    china_cumulative_non_sensitive_subjects_ytd BIGINT NOT NULL DEFAULT 0 CHECK (china_cumulative_non_sensitive_subjects_ytd >= 0),
    china_cumulative_sensitive_subjects_ytd BIGINT NOT NULL DEFAULT 0 CHECK (china_cumulative_sensitive_subjects_ytd >= 0),
    china_counting_period_start DATE,
    china_exemption_basis TEXT NOT NULL DEFAULT '' CHECK (china_exemption_basis IN (
        '','none','contract','hr_management','emergency','foreign_data_return','free_trade_zone','other'
    )),
    important_data BOOLEAN NOT NULL DEFAULT false,
    critical_infrastructure_operator BOOLEAN NOT NULL DEFAULT false,
    status TEXT NOT NULL DEFAULT 'pending_assessment' CHECK (status IN (
        'pending_assessment','pending_review','approved','rejected','suspended'
    )),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, parent_transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    CHECK (source_jurisdiction <> destination_jurisdiction),
    CHECK (
        (source_jurisdiction='CN' AND china_counting_period_start IS NOT NULL
            AND china_exemption_basis='none'
            AND EXTRACT(MONTH FROM china_counting_period_start)=1
            AND EXTRACT(DAY FROM china_counting_period_start)=1)
        OR (source_jurisdiction='CN' AND china_exemption_basis IN (
            'contract','hr_management','emergency','foreign_data_return','free_trade_zone','other'
        ) AND (china_counting_period_start IS NULL OR (
            EXTRACT(MONTH FROM china_counting_period_start)=1
            AND EXTRACT(DAY FROM china_counting_period_start)=1
        )))
        OR (source_jurisdiction<>'CN' AND china_counting_period_start IS NULL AND china_exemption_basis='')
    )
);

CREATE INDEX idx_transfer_cases_org_status
    ON transfer_cases(tenant_id, organisation_id, status, updated_at DESC);
CREATE INDEX idx_transfer_cases_parent
    ON transfer_cases(tenant_id, organisation_id, parent_transfer_id);

CREATE TABLE transfer_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    transfer_id UUID NOT NULL,
    evidence_type TEXT NOT NULL CHECK (evidence_type IN (
        'adequacy_assessment','adequacy_decision','standard_contractual_clauses','transfer_impact_assessment',
        'contractual_safeguards','china_security_assessment','china_scc_filing',
        'china_certification','china_pipia','china_transfer_volume','china_exemption_assessment',
        'brazil_transfer_mechanism','onward_transfer_authorization','other'
    )),
    jurisdiction_code TEXT CHECK (
        jurisdiction_code IS NULL OR jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'
    ),
    reference TEXT NOT NULL CHECK (length(trim(reference)) BETWEEN 1 AND 1000),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 2000),
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_transfer_evidence_transfer
    ON transfer_evidence(tenant_id, organisation_id, transfer_id, created_at);

CREATE TABLE transfer_rules (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    rule_code TEXT NOT NULL CHECK (length(trim(rule_code)) BETWEEN 1 AND 100),
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    applies_to TEXT NOT NULL CHECK (applies_to IN ('source','destination')),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 300),
    version INTEGER NOT NULL CHECK (version > 0),
    legal_citation TEXT NOT NULL CHECK (length(trim(legal_citation)) BETWEEN 1 AND 1000),
    official_source_url TEXT NOT NULL CHECK (official_source_url LIKE 'https://%'),
    source_hash CHAR(64) NOT NULL CHECK (source_hash ~ '^[a-f0-9]{64}$'),
    effective_from DATE NOT NULL,
    effective_to DATE,
    requirements JSONB NOT NULL CHECK (jsonb_typeof(requirements) = 'array' AND jsonb_array_length(requirements) > 0),
    review_status TEXT NOT NULL DEFAULT 'pending' CHECK (review_status IN ('pending','approved','rejected')),
    source_verified BOOLEAN NOT NULL DEFAULT false,
    active BOOLEAN NOT NULL DEFAULT false,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, rule_code, jurisdiction_code, applies_to, version),
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    CHECK (NOT active OR (
        review_status = 'approved' AND source_verified AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL
    )),
    CHECK (review_status <> 'approved' OR (
        source_verified AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL AND reviewed_by <> created_by
    ))
);
CREATE INDEX idx_transfer_rules_effective
    ON transfer_rules(tenant_id, organisation_id, jurisdiction_code, applies_to, active, effective_from);

CREATE TABLE transfer_rule_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    rule_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected','activated','deactivated')),
    reviewer_subject TEXT NOT NULL,
    source_verified BOOLEAN NOT NULL,
    comments TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, rule_id)
        REFERENCES transfer_rules(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE TABLE transfer_assessments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    transfer_id UUID NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('unassessed','evidence_or_rules_required','eligible_for_legal_review')),
    ready_for_review BOOLEAN NOT NULL DEFAULT false,
    auto_approved BOOLEAN NOT NULL DEFAULT false CHECK (NOT auto_approved),
    rule_snapshots JSONB NOT NULL CHECK (jsonb_typeof(rule_snapshots) = 'array'),
    evidence_snapshot JSONB NOT NULL CHECK (jsonb_typeof(evidence_snapshot) = 'array'),
    requirement_results JSONB NOT NULL CHECK (jsonb_typeof(requirement_results) = 'array'),
    reasons JSONB NOT NULL CHECK (jsonb_typeof(reasons) = 'array'),
    assessed_by TEXT NOT NULL,
    assessed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_transfer_assessments_latest
    ON transfer_assessments(tenant_id, organisation_id, transfer_id, assessed_at DESC);

CREATE TABLE transfer_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    transfer_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    reviewer_subject TEXT NOT NULL,
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 1 AND 4000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES transfer_assessments(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE TABLE transfer_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    transfer_id UUID,
    rule_id UUID,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    actor TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details) = 'object'),
    FOREIGN KEY (tenant_id, organisation_id, transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, rule_id)
        REFERENCES transfer_rules(tenant_id, organisation_id, id),
    CHECK ((transfer_id IS NOT NULL AND rule_id IS NULL) OR (transfer_id IS NULL AND rule_id IS NOT NULL)),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_transfer_events_history
    ON transfer_events(tenant_id, organisation_id, transfer_id, occurred_at, id);
CREATE INDEX idx_transfer_rule_events_history
    ON transfer_events(tenant_id, organisation_id, rule_id, occurred_at, id);

CREATE OR REPLACE FUNCTION protect_transfer_rule() RETURNS trigger AS $$
BEGIN
    IF
        NEW.id IS DISTINCT FROM OLD.id OR
        NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
        NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
        NEW.rule_code IS DISTINCT FROM OLD.rule_code OR
        NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
        NEW.applies_to IS DISTINCT FROM OLD.applies_to OR
        NEW.name IS DISTINCT FROM OLD.name OR
        NEW.version IS DISTINCT FROM OLD.version OR
        NEW.legal_citation IS DISTINCT FROM OLD.legal_citation OR
        NEW.official_source_url IS DISTINCT FROM OLD.official_source_url OR
        NEW.source_hash IS DISTINCT FROM OLD.source_hash OR
        NEW.effective_from IS DISTINCT FROM OLD.effective_from OR
        NEW.effective_to IS DISTINCT FROM OLD.effective_to OR
        NEW.requirements IS DISTINCT FROM OLD.requirements OR
        NEW.created_by IS DISTINCT FROM OLD.created_by OR
        NEW.created_at IS DISTINCT FROM OLD.created_at
    THEN
        RAISE EXCEPTION 'transfer rules are immutable; create a new version';
    END IF;
    IF OLD.review_status <> 'pending' AND NEW.review_status IS DISTINCT FROM OLD.review_status THEN
        RAISE EXCEPTION 'reviewed transfer rules cannot be re-reviewed';
    END IF;
    IF OLD.review_status <> 'pending' AND (
        NEW.source_verified IS DISTINCT FROM OLD.source_verified OR
        NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by OR
        NEW.reviewed_at IS DISTINCT FROM OLD.reviewed_at
    ) THEN
        RAISE EXCEPTION 'reviewed transfer rule verification is immutable';
    END IF;
    IF NEW.active AND (NEW.review_status <> 'approved' OR NOT NEW.source_verified OR
        NEW.reviewed_by IS NULL OR NEW.effective_from IS NULL) THEN
        RAISE EXCEPTION 'only source-verified, approved, effective-dated transfer rules may be activated';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_transfer_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'transfer evidence, assessments, reviews, and audit records are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION validate_transfer_review() RETURNS trigger AS $$
DECLARE
    transfer_creator TEXT;
    transfer_status TEXT;
    latest_assessment UUID;
    assessment_ready BOOLEAN;
    assessment_outcome TEXT;
    assessment_actor TEXT;
BEGIN
    SELECT created_by,status INTO transfer_creator,transfer_status
    FROM transfer_cases
    WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.transfer_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'review transfer does not exist';
    END IF;
    IF transfer_status IN ('approved','rejected','suspended') THEN
        RAISE EXCEPTION 'terminal transfer cannot be reviewed again';
    END IF;
    SELECT id,ready_for_review,outcome,assessed_by
    INTO latest_assessment,assessment_ready,assessment_outcome,assessment_actor
    FROM transfer_assessments
    WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND transfer_id=NEW.transfer_id
    ORDER BY assessed_at DESC,id DESC LIMIT 1;
    IF NOT FOUND OR latest_assessment IS DISTINCT FROM NEW.assessment_id THEN
        RAISE EXCEPTION 'transfer review must reference the latest assessment';
    END IF;
    IF NEW.reviewer_subject=transfer_creator OR NEW.reviewer_subject=assessment_actor THEN
        RAISE EXCEPTION 'transfer reviewer must be independent of creator and assessor';
    END IF;
    IF NEW.decision='approved' AND (NOT assessment_ready OR assessment_outcome<>'eligible_for_legal_review') THEN
        RAISE EXCEPTION 'transfer is not eligible for legal approval';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_transfer_case_decision() RETURNS trigger AS $$
BEGIN
    IF NEW.status IN ('approved','rejected') AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
        SELECT 1 FROM transfer_reviews r
        JOIN transfer_assessments a ON a.tenant_id=r.tenant_id
            AND a.organisation_id=r.organisation_id AND a.id=r.assessment_id
        WHERE r.tenant_id=NEW.tenant_id AND r.organisation_id=NEW.organisation_id
            AND r.transfer_id=NEW.id AND r.decision=NEW.status
            AND a.id=(
                SELECT id FROM transfer_assessments
                WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id
                    AND transfer_id=NEW.id
                ORDER BY assessed_at DESC,id DESC LIMIT 1
            )
    ) THEN
        RAISE EXCEPTION 'transfer decision requires an explicit review of the latest assessment';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER transfer_rule_guard
    BEFORE UPDATE ON transfer_rules
    FOR EACH ROW EXECUTE FUNCTION protect_transfer_rule();
CREATE TRIGGER transfer_rule_reviews_immutable
    BEFORE UPDATE OR DELETE ON transfer_rule_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_transfer_audit_mutation();
CREATE TRIGGER transfer_evidence_immutable
    BEFORE UPDATE OR DELETE ON transfer_evidence
    FOR EACH ROW EXECUTE FUNCTION reject_transfer_audit_mutation();
CREATE TRIGGER transfer_assessments_immutable
    BEFORE UPDATE OR DELETE ON transfer_assessments
    FOR EACH ROW EXECUTE FUNCTION reject_transfer_audit_mutation();
CREATE TRIGGER transfer_reviews_immutable
    BEFORE UPDATE OR DELETE ON transfer_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_transfer_audit_mutation();
CREATE TRIGGER transfer_events_immutable
    BEFORE UPDATE OR DELETE ON transfer_events
    FOR EACH ROW EXECUTE FUNCTION reject_transfer_audit_mutation();
CREATE TRIGGER transfer_reviews_validate
    BEFORE INSERT ON transfer_reviews
    FOR EACH ROW EXECUTE FUNCTION validate_transfer_review();
CREATE TRIGGER transfer_case_decision_guard
    BEFORE UPDATE ON transfer_cases
    FOR EACH ROW EXECUTE FUNCTION protect_transfer_case_decision();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'transfer_cases',
        'transfer_evidence',
        'transfer_rules',
        'transfer_rule_reviews',
        'transfer_assessments',
        'transfer_reviews',
        'transfer_events'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        EXECUTE format(
            'CREATE POLICY %I ON %I USING (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid)',
            'tenant_isolation_' || table_name, table_name
        );
    END LOOP;
END $$;
