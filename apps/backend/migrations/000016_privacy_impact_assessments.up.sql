CREATE TABLE impact_assessments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 300),
    assessment_type TEXT NOT NULL CHECK (assessment_type IN ('pia','dpia')),
    processing_profile JSONB NOT NULL CHECK (jsonb_typeof(processing_profile)='object'),
    applicability_results JSONB NOT NULL CHECK (jsonb_typeof(applicability_results)='array'),
    applicability_decisions JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(applicability_decisions)='object'),
    applicability_status TEXT NOT NULL DEFAULT 'unreviewed' CHECK (applicability_status IN ('unreviewed','reviewed')),
    overall_risk_score INTEGER NOT NULL DEFAULT 0 CHECK (overall_risk_score BETWEEN 0 AND 100),
    residual_risk_score INTEGER NOT NULL DEFAULT 0 CHECK (residual_risk_score BETWEEN 0 AND 100),
    risk_level TEXT NOT NULL DEFAULT 'low' CHECK (risk_level IN ('low','moderate','high','critical')),
    reassessment_interval_days INTEGER NOT NULL CHECK (reassessment_interval_days BETWEEN 30 AND 730),
    next_reassessment_at TIMESTAMPTZ NOT NULL,
    previous_assessment_id UUID,
    asset_id UUID,
    notice_id UUID,
    transfer_id UUID,
    transfer_assessment_id UUID,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, previous_assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    CHECK (notice_id IS NULL OR asset_id IS NOT NULL),
    CHECK ((transfer_id IS NULL) = (transfer_assessment_id IS NULL)),
    CHECK (status NOT IN ('approved','rejected') OR reviewed_by IS NOT NULL),
    CHECK ((status='approved' AND applicability_status='reviewed') OR status<>'approved')
);
CREATE INDEX idx_impact_assessments_due
    ON impact_assessments(tenant_id, organisation_id, next_reassessment_at)
    WHERE status='approved';
CREATE INDEX idx_impact_assessments_status
    ON impact_assessments(tenant_id, organisation_id, status, updated_at DESC);
CREATE INDEX idx_impact_assessments_history
    ON impact_assessments(tenant_id, organisation_id, previous_assessment_id);

CREATE TABLE impact_risks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 300),
    category TEXT NOT NULL CHECK (category IN (
        'lawfulness','transparency','data_minimisation','security','retention',
        'data_subject_rights','discrimination','financial_loss','identity_theft',
        'physical_harm','confidentiality','other'
    )),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    likelihood INTEGER NOT NULL CHECK (likelihood BETWEEN 1 AND 5),
    impact INTEGER NOT NULL CHECK (impact BETWEEN 1 AND 5),
    inherent_score INTEGER NOT NULL CHECK (inherent_score BETWEEN 4 AND 100),
    residual_likelihood INTEGER NOT NULL CHECK (residual_likelihood BETWEEN 1 AND 5),
    residual_impact INTEGER NOT NULL CHECK (residual_impact BETWEEN 1 AND 5),
    residual_score INTEGER NOT NULL CHECK (residual_score BETWEEN 4 AND 100),
    mitigation_plan TEXT NOT NULL CHECK (length(trim(mitigation_plan)) BETWEEN 1 AND 4000),
    treatment TEXT NOT NULL CHECK (treatment IN ('mitigate','avoid','transfer','accept')),
    owner_subject TEXT NOT NULL CHECK (length(trim(owner_subject)) BETWEEN 1 AND 300),
    due_at TIMESTAMPTZ,
    last_action_id UUID,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','mitigating','accepted','closed')),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, assessment_id, id),
    CHECK (residual_likelihood <= likelihood AND residual_impact <= impact),
    CHECK (inherent_score=likelihood*impact*4 AND
        residual_score=residual_likelihood*residual_impact*4)
);
CREATE INDEX idx_impact_risks_register
    ON impact_risks(tenant_id, organisation_id, status, updated_at DESC);
CREATE INDEX idx_impact_risks_assessment
    ON impact_risks(tenant_id, organisation_id, assessment_id, created_at);

CREATE TABLE impact_risk_actions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    risk_id UUID NOT NULL,
    residual_likelihood INTEGER NOT NULL CHECK (residual_likelihood BETWEEN 1 AND 5),
    residual_impact INTEGER NOT NULL CHECK (residual_impact BETWEEN 1 AND 5),
    mitigation_plan TEXT NOT NULL CHECK (length(trim(mitigation_plan)) BETWEEN 1 AND 4000),
    treatment TEXT NOT NULL CHECK (treatment IN ('mitigate','avoid','transfer','accept')),
    next_status TEXT NOT NULL CHECK (next_status IN ('open','mitigating','accepted','closed')),
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 1 AND 4000),
    actor TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id, risk_id)
        REFERENCES impact_risks(tenant_id, organisation_id, assessment_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, assessment_id, id)
);
ALTER TABLE impact_risks ADD CONSTRAINT impact_risks_last_action_fk
    FOREIGN KEY (tenant_id, organisation_id, assessment_id, last_action_id)
    REFERENCES impact_risk_actions(tenant_id, organisation_id, assessment_id, id);

CREATE TABLE impact_controls (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    risk_id UUID,
    control_code TEXT NOT NULL CHECK (control_code IN (
        'data_minimisation','purpose_limitation','transparency','access_control',
        'encryption','retention_deletion','rights_handling','human_review',
        'vendor_oversight','transfer_safeguards','security_testing','other'
    )),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 300),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 2000),
    status TEXT NOT NULL CHECK (status IN ('planned','implemented','verified')),
    owner_subject TEXT NOT NULL CHECK (length(trim(owner_subject)) BETWEEN 1 AND 300),
    evidence_reference TEXT NOT NULL DEFAULT '',
    evidence_hash CHAR(64),
    due_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id, risk_id)
        REFERENCES impact_risks(tenant_id, organisation_id, assessment_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK ((evidence_reference='') = (evidence_hash IS NULL)),
    CHECK (evidence_hash IS NULL OR evidence_hash ~ '^[a-f0-9]{64}$')
);
CREATE INDEX idx_impact_controls_assessment
    ON impact_controls(tenant_id, organisation_id, assessment_id, created_at);

CREATE TABLE impact_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    evidence_type TEXT NOT NULL CHECK (evidence_type IN (
        'processing_description','necessity_proportionality','consultation','security',
        'control_test','legal_review','transfer_assessment','other'
    )),
    reference TEXT NOT NULL CHECK (length(trim(reference)) BETWEEN 1 AND 1000),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 2000),
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_impact_evidence_assessment
    ON impact_evidence(tenant_id, organisation_id, assessment_id, created_at);

CREATE TABLE impact_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    applicability_decisions JSONB NOT NULL CHECK (jsonb_typeof(applicability_decisions)='object'),
    reviewer_subject TEXT NOT NULL,
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 1 AND 4000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, assessment_id)
);

CREATE TABLE impact_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    actor TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES impact_assessments(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_impact_events_history
    ON impact_events(tenant_id, organisation_id, assessment_id, occurred_at, id);

CREATE OR REPLACE FUNCTION validate_impact_assessment_initial_state() RETURNS trigger AS $$
DECLARE
    transfer_matches BOOLEAN;
BEGIN
    IF NEW.status <> 'draft' OR NEW.reviewed_by IS NOT NULL OR
       NEW.applicability_status <> 'unreviewed' OR NEW.applicability_decisions <> '{}'::jsonb THEN
        RAISE EXCEPTION 'impact assessments must start as an unreviewed draft';
    END IF;
    IF NEW.notice_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM privacy_notice_processing_activities p
        WHERE p.tenant_id=NEW.tenant_id AND p.organisation_id=NEW.organisation_id
          AND p.notice_id=NEW.notice_id AND p.activity_asset_id=NEW.asset_id
    ) THEN
        RAISE EXCEPTION 'impact assessment processing activity reference does not exist';
    END IF;
    IF NEW.transfer_id IS NOT NULL THEN
        SELECT EXISTS (
            SELECT 1 FROM transfer_assessments ta
            JOIN transfer_cases tc ON tc.tenant_id=ta.tenant_id
              AND tc.organisation_id=ta.organisation_id AND tc.id=ta.transfer_id
            WHERE ta.tenant_id=NEW.tenant_id AND ta.organisation_id=NEW.organisation_id
              AND ta.transfer_id=NEW.transfer_id AND ta.id=NEW.transfer_assessment_id
              AND ta.id=(
                SELECT latest.id FROM transfer_assessments latest
                WHERE latest.tenant_id=ta.tenant_id AND latest.organisation_id=ta.organisation_id
                  AND latest.transfer_id=ta.transfer_id
                ORDER BY latest.assessed_at DESC,latest.id DESC LIMIT 1
              )
              AND tc.status IN ('pending_assessment','pending_review','approved','suspended')
        ) INTO transfer_matches;
        IF NOT transfer_matches THEN
            RAISE EXCEPTION 'linked transfer impact assessment does not match the transfer';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_impact_assessment() RETURNS trigger AS $$
DECLARE
    review_found BOOLEAN;
    score_snapshot_valid BOOLEAN;
BEGIN
    IF NEW.id IS DISTINCT FROM OLD.id OR
       NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.title IS DISTINCT FROM OLD.title OR
       NEW.assessment_type IS DISTINCT FROM OLD.assessment_type OR
       NEW.processing_profile IS DISTINCT FROM OLD.processing_profile OR
       NEW.applicability_results IS DISTINCT FROM OLD.applicability_results OR
       NEW.reassessment_interval_days IS DISTINCT FROM OLD.reassessment_interval_days OR
       NEW.next_reassessment_at IS DISTINCT FROM OLD.next_reassessment_at OR
       NEW.previous_assessment_id IS DISTINCT FROM OLD.previous_assessment_id OR
       NEW.asset_id IS DISTINCT FROM OLD.asset_id OR NEW.notice_id IS DISTINCT FROM OLD.notice_id OR
       NEW.transfer_id IS DISTINCT FROM OLD.transfer_id OR
       NEW.transfer_assessment_id IS DISTINCT FROM OLD.transfer_assessment_id OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'impact assessment contents are immutable; create a reassessment';
    END IF;
    IF NEW.status IS NOT DISTINCT FROM OLD.status THEN
        IF NEW.applicability_decisions IS DISTINCT FROM OLD.applicability_decisions OR
           NEW.applicability_status IS DISTINCT FROM OLD.applicability_status OR
           NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by THEN
            RAISE EXCEPTION 'impact review decisions are immutable';
        END IF;
        IF NEW.overall_risk_score IS DISTINCT FROM OLD.overall_risk_score OR
           NEW.residual_risk_score IS DISTINCT FROM OLD.residual_risk_score OR
           NEW.risk_level IS DISTINCT FROM OLD.risk_level THEN
            IF OLD.status='draft' THEN
                RETURN NEW;
            END IF;
            SELECT (OLD.status='draft' OR EXISTS (
                SELECT 1 FROM impact_risk_actions ra
                JOIN impact_risks r ON r.tenant_id=ra.tenant_id
                  AND r.organisation_id=ra.organisation_id AND r.id=ra.risk_id
                  AND r.last_action_id=ra.id
                WHERE ra.tenant_id=NEW.tenant_id AND ra.organisation_id=NEW.organisation_id
                  AND ra.assessment_id=NEW.id
            )) AND NEW.overall_risk_score=COALESCE((
                SELECT MAX(inherent_score) FROM impact_risks
                WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id
                  AND assessment_id=NEW.id AND status<>'closed'
            ),0) AND NEW.residual_risk_score=COALESCE((
                SELECT MAX(residual_score) FROM impact_risks
                WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id
                  AND assessment_id=NEW.id AND status<>'closed'
            ),0) AND NEW.risk_level=CASE
                WHEN NEW.residual_risk_score<25 THEN 'low'
                WHEN NEW.residual_risk_score<50 THEN 'moderate'
                WHEN NEW.residual_risk_score<75 THEN 'high'
                ELSE 'critical' END INTO score_snapshot_valid;
            IF OLD.status NOT IN ('draft','approved') OR NOT score_snapshot_valid THEN
                RAISE EXCEPTION 'impact risk scores require a recorded risk action and matching register values';
            END IF;
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.status='draft' AND NEW.status='pending_review' THEN
        IF NEW.reviewed_by IS NOT NULL OR NEW.applicability_decisions <> '{}'::jsonb THEN
            RAISE EXCEPTION 'submission cannot record a review decision';
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') OR
       NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
       NEW.applicability_status<>'reviewed' THEN
        RAISE EXCEPTION 'invalid impact assessment approval transition';
    END IF;
    SELECT EXISTS (
        SELECT 1 FROM impact_reviews r
        WHERE r.tenant_id=NEW.tenant_id AND r.organisation_id=NEW.organisation_id
          AND r.assessment_id=NEW.id AND r.decision=NEW.status
          AND r.reviewer_subject=NEW.reviewed_by
          AND r.applicability_decisions=NEW.applicability_decisions
    ) INTO review_found;
    IF NOT review_found THEN
        RAISE EXCEPTION 'impact assessment state requires an independent review record';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_impact_child_mutation() RETURNS trigger AS $$
DECLARE
    assessment_status TEXT;
BEGIN
    SELECT status INTO assessment_status FROM impact_assessments
    WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id
      AND id=NEW.assessment_id;
    IF assessment_status IS DISTINCT FROM 'draft' THEN
        RAISE EXCEPTION 'impact controls can only be changed on a draft assessment';
    END IF;
    IF NEW.risk_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM impact_risks r
        WHERE r.tenant_id=NEW.tenant_id AND r.organisation_id=NEW.organisation_id
          AND r.assessment_id=NEW.assessment_id AND r.id=NEW.risk_id
    ) THEN
        RAISE EXCEPTION 'impact control risk must belong to its assessment';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_impact_risk_mutation() RETURNS trigger AS $$
DECLARE
    assessment_status TEXT;
    action_found BOOLEAN;
BEGIN
    SELECT status INTO assessment_status FROM impact_assessments
    WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id
      AND id=NEW.assessment_id;
    IF TG_OP='INSERT' THEN
        IF assessment_status IS DISTINCT FROM 'draft' THEN
            RAISE EXCEPTION 'impact risks can only be created on a draft assessment';
        END IF;
        RETURN NEW;
    END IF;
    IF assessment_status='draft' THEN
        RETURN NEW;
    END IF;
    IF assessment_status<>'approved' OR NEW.last_action_id IS NULL OR
       NEW.last_action_id IS NOT DISTINCT FROM OLD.last_action_id OR
       NEW.title IS DISTINCT FROM OLD.title OR NEW.category IS DISTINCT FROM OLD.category OR
       NEW.description IS DISTINCT FROM OLD.description OR
       NEW.likelihood IS DISTINCT FROM OLD.likelihood OR NEW.impact IS DISTINCT FROM OLD.impact OR
       NEW.inherent_score IS DISTINCT FROM OLD.inherent_score OR
       NEW.owner_subject IS DISTINCT FROM OLD.owner_subject OR NEW.due_at IS DISTINCT FROM OLD.due_at OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'approved impact risks require an audited treatment action';
    END IF;
    SELECT EXISTS (
        SELECT 1 FROM impact_risk_actions ra
        WHERE ra.id=NEW.last_action_id AND ra.tenant_id=NEW.tenant_id
          AND ra.organisation_id=NEW.organisation_id AND ra.assessment_id=NEW.assessment_id
          AND ra.risk_id=NEW.id AND ra.residual_likelihood=NEW.residual_likelihood
          AND ra.residual_impact=NEW.residual_impact AND ra.mitigation_plan=NEW.mitigation_plan
          AND ra.treatment=NEW.treatment AND ra.next_status=NEW.status
    ) INTO action_found;
    IF NOT action_found THEN
        RAISE EXCEPTION 'impact risk treatment update has no matching audit action';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_impact_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'impact evidence, reviews, and events are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER impact_assessment_initial_guard
    BEFORE INSERT ON impact_assessments
    FOR EACH ROW EXECUTE FUNCTION validate_impact_assessment_initial_state();
CREATE TRIGGER impact_assessment_status_guard
    BEFORE UPDATE ON impact_assessments
    FOR EACH ROW EXECUTE FUNCTION protect_impact_assessment();
CREATE TRIGGER impact_risk_insert_guard
    BEFORE INSERT ON impact_risks
    FOR EACH ROW EXECUTE FUNCTION guard_impact_risk_mutation();
CREATE TRIGGER impact_risk_update_guard
    BEFORE UPDATE ON impact_risks
    FOR EACH ROW EXECUTE FUNCTION guard_impact_risk_mutation();
CREATE TRIGGER impact_risk_action_immutable
    BEFORE UPDATE OR DELETE ON impact_risk_actions
    FOR EACH ROW EXECUTE FUNCTION reject_impact_audit_mutation();
CREATE TRIGGER impact_control_draft_guard
    BEFORE INSERT OR UPDATE ON impact_controls
    FOR EACH ROW EXECUTE FUNCTION guard_impact_child_mutation();
CREATE TRIGGER impact_evidence_immutable
    BEFORE UPDATE OR DELETE ON impact_evidence
    FOR EACH ROW EXECUTE FUNCTION reject_impact_audit_mutation();
CREATE TRIGGER impact_reviews_immutable
    BEFORE UPDATE OR DELETE ON impact_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_impact_audit_mutation();
CREATE TRIGGER impact_events_immutable
    BEFORE UPDATE OR DELETE ON impact_events
    FOR EACH ROW EXECUTE FUNCTION reject_impact_audit_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'impact_assessments','impact_risks','impact_risk_actions','impact_controls',
        'impact_evidence','impact_reviews','impact_events'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id=current_setting(''app.tenant_id'',true)::uuid) WITH CHECK (tenant_id=current_setting(''app.tenant_id'',true)::uuid)', table_name);
    END LOOP;
END;
$$;
