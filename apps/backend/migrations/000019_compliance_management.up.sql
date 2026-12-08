CREATE TABLE compliance_obligations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    framework_code TEXT NOT NULL CHECK (framework_code ~ '^[A-Z0-9][A-Z0-9_.-]{1,39}$'),
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    regulatory_obligation_id UUID REFERENCES regulatory_obligations(id),
    obligation_code TEXT NOT NULL CHECK (obligation_code ~ '^[A-Z0-9][A-Z0-9_.-]{1,39}$'),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    requirement TEXT NOT NULL CHECK (length(trim(requirement)) BETWEEN 10 AND 8000),
    source_citation TEXT NOT NULL CHECK (length(trim(source_citation)) BETWEEN 1 AND 500),
    source_url TEXT NOT NULL CHECK (source_url ~ '^https://[^[:space:]]+$'),
    effective_from TIMESTAMPTZ NOT NULL,
    effective_to TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN (
        'pending_review','approved','rejected'
    )),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,framework_code,obligation_code),
    CHECK (effective_to IS NULL OR effective_to > effective_from),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_compliance_obligations_framework
    ON compliance_obligations(tenant_id,organisation_id,framework_code,status,effective_from);

CREATE TABLE compliance_controls (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    control_code TEXT NOT NULL CHECK (control_code ~ '^[A-Z0-9][A-Z0-9_.-]{1,39}$'),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    control_type TEXT NOT NULL CHECK (control_type IN ('technical','organisational')),
    owner_subject TEXT NOT NULL CHECK (length(trim(owner_subject)) BETWEEN 1 AND 200),
    implementation_status TEXT NOT NULL CHECK (implementation_status IN (
        'not_implemented','planned','implemented','ineffective','not_applicable'
    )),
    required_evidence TEXT[] NOT NULL CHECK (cardinality(required_evidence) BETWEEN 1 AND 30),
    due_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,control_code)
);
CREATE INDEX idx_compliance_controls_owner
    ON compliance_controls(tenant_id,organisation_id,owner_subject,implementation_status);

CREATE TABLE compliance_control_mappings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    obligation_id UUID NOT NULL,
    control_id UUID NOT NULL,
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 10 AND 2000),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,obligation_id)
        REFERENCES compliance_obligations(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,control_id)
        REFERENCES compliance_controls(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,obligation_id,control_id),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_compliance_mappings_obligation
    ON compliance_control_mappings(tenant_id,organisation_id,obligation_id,status);

CREATE TABLE compliance_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    control_id UUID NOT NULL,
    requirement_code TEXT NOT NULL CHECK (requirement_code ~ '^[a-z0-9][a-z0-9_.:-]{1,79}$'),
    source_reference TEXT NOT NULL CHECK (length(trim(source_reference)) BETWEEN 1 AND 1000),
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    valid_until TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','verified','rejected','expired')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,control_id)
        REFERENCES compliance_controls(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_compliance_evidence_current
    ON compliance_evidence(tenant_id,organisation_id,control_id,requirement_code,status,valid_until);

CREATE TABLE compliance_assessments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    framework_code TEXT NOT NULL CHECK (framework_code ~ '^[A-Z0-9][A-Z0-9_.-]{1,39}$'),
    assessed_by TEXT NOT NULL,
    assessed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    supported_count INTEGER NOT NULL CHECK (supported_count >= 0),
    gap_count INTEGER NOT NULL CHECK (gap_count >= 0),
    insufficient_evidence_count INTEGER NOT NULL CHECK (insufficient_evidence_count >= 0),
    not_assessed_count INTEGER NOT NULL CHECK (not_assessed_count >= 0),
    results JSONB NOT NULL CHECK (jsonb_typeof(results)='array'),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_compliance_assessments_latest
    ON compliance_assessments(tenant_id,organisation_id,framework_code,assessed_at DESC,id);

CREATE TABLE compliance_remediation_plans (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    obligation_id UUID NOT NULL,
    control_id UUID,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 10 AND 4000),
    assigned_to TEXT NOT NULL CHECK (length(trim(assigned_to)) BETWEEN 1 AND 200),
    due_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','in_progress','completed','cancelled')),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,obligation_id)
        REFERENCES compliance_obligations(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,control_id)
        REFERENCES compliance_controls(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_compliance_remediation_due
    ON compliance_remediation_plans(tenant_id,organisation_id,status,due_at);

CREATE TABLE compliance_remediation_tasks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    plan_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    assigned_to TEXT NOT NULL CHECK (length(trim(assigned_to)) BETWEEN 1 AND 200),
    due_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','in_progress','blocked','completed','cancelled')),
    updated_by TEXT NOT NULL,
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 10 AND 2000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,plan_id)
        REFERENCES compliance_remediation_plans(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_compliance_tasks_due
    ON compliance_remediation_tasks(tenant_id,organisation_id,status,due_at);

CREATE TABLE compliance_audit_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    actor_subject TEXT NOT NULL,
    target_id UUID,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id)
);
CREATE INDEX idx_compliance_audit_timeline
    ON compliance_audit_events(tenant_id,organisation_id,occurred_at DESC,id);

CREATE OR REPLACE FUNCTION guard_compliance_review_transition() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'compliance review evidence is retained';
    END IF;
    IF TG_OP='INSERT' THEN
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'compliance review subject is immutable';
    END IF;
    IF TG_TABLE_NAME='compliance_obligations' THEN
        IF NEW.framework_code IS DISTINCT FROM OLD.framework_code OR
           NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
           NEW.regulatory_obligation_id IS DISTINCT FROM OLD.regulatory_obligation_id OR
           NEW.obligation_code IS DISTINCT FROM OLD.obligation_code OR
           NEW.title IS DISTINCT FROM OLD.title OR NEW.requirement IS DISTINCT FROM OLD.requirement OR
           NEW.source_citation IS DISTINCT FROM OLD.source_citation OR
           NEW.source_url IS DISTINCT FROM OLD.source_url OR
           NEW.effective_from IS DISTINCT FROM OLD.effective_from OR
           NEW.effective_to IS DISTINCT FROM OLD.effective_to OR
           OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') OR
           NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
           NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR
           NEW.reviewed_at IS NULL THEN
            RAISE EXCEPTION 'invalid or immutable obligation legal review';
        END IF;
    ELSIF TG_TABLE_NAME='compliance_control_mappings' THEN
        IF NEW.obligation_id IS DISTINCT FROM OLD.obligation_id OR
           NEW.control_id IS DISTINCT FROM OLD.control_id OR NEW.rationale IS DISTINCT FROM OLD.rationale OR
           OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') OR
           NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
           NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR
           NEW.reviewed_at IS NULL THEN
            RAISE EXCEPTION 'invalid or immutable control mapping review';
        END IF;
    ELSIF TG_TABLE_NAME='compliance_evidence' THEN
        IF NEW.control_id IS DISTINCT FROM OLD.control_id OR
           NEW.requirement_code IS DISTINCT FROM OLD.requirement_code OR
           NEW.source_reference IS DISTINCT FROM OLD.source_reference OR
           NEW.content_hash IS DISTINCT FROM OLD.content_hash OR
           NEW.valid_until IS DISTINCT FROM OLD.valid_until OR
           OLD.status<>'pending_review' OR NEW.status NOT IN ('verified','rejected') OR
           NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
           NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR
           NEW.reviewed_at IS NULL THEN
            RAISE EXCEPTION 'invalid or immutable evidence review';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_compliance_control() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'compliance controls are retained for audit';
    END IF;
    IF TG_OP='INSERT' THEN
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.control_code IS DISTINCT FROM OLD.control_code OR NEW.title IS DISTINCT FROM OLD.title OR
       NEW.description IS DISTINCT FROM OLD.description OR NEW.control_type IS DISTINCT FROM OLD.control_type OR
       NEW.required_evidence IS DISTINCT FROM OLD.required_evidence OR
       NEW.due_at IS DISTINCT FROM OLD.due_at OR NEW.created_by IS DISTINCT FROM OLD.created_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at OR
       NOT ((NEW.implementation_status=OLD.implementation_status AND NEW.owner_subject IS DISTINCT FROM OLD.owner_subject) OR
            (OLD.implementation_status='not_implemented' AND NEW.implementation_status IN ('planned','implemented','ineffective')) OR
            (OLD.implementation_status='planned' AND NEW.implementation_status IN ('not_implemented','implemented','ineffective','not_applicable')) OR
            (OLD.implementation_status='implemented' AND NEW.implementation_status IN ('planned','ineffective','not_applicable')) OR
            (OLD.implementation_status='ineffective' AND NEW.implementation_status IN ('planned','implemented','not_applicable')) OR
            (OLD.implementation_status='not_applicable' AND NEW.implementation_status IN ('planned','not_implemented'))) THEN
        RAISE EXCEPTION 'invalid or immutable compliance control change';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_compliance_evidence_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'compliance assessments and audit evidence are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER compliance_obligation_review_guard
    BEFORE UPDATE OR DELETE ON compliance_obligations
    FOR EACH ROW EXECUTE FUNCTION guard_compliance_review_transition();
CREATE TRIGGER compliance_control_guard
    BEFORE UPDATE OR DELETE ON compliance_controls
    FOR EACH ROW EXECUTE FUNCTION guard_compliance_control();
CREATE TRIGGER compliance_mapping_review_guard
    BEFORE UPDATE OR DELETE ON compliance_control_mappings
    FOR EACH ROW EXECUTE FUNCTION guard_compliance_review_transition();
CREATE TRIGGER compliance_evidence_review_guard
    BEFORE UPDATE OR DELETE ON compliance_evidence
    FOR EACH ROW EXECUTE FUNCTION guard_compliance_review_transition();
CREATE TRIGGER compliance_assessment_append_only
    BEFORE UPDATE OR DELETE ON compliance_assessments
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_evidence_mutation();
CREATE TRIGGER compliance_audit_append_only
    BEFORE UPDATE OR DELETE ON compliance_audit_events
    FOR EACH ROW EXECUTE FUNCTION reject_compliance_evidence_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'compliance_obligations','compliance_controls','compliance_control_mappings',
        'compliance_evidence','compliance_assessments','compliance_remediation_plans',
        'compliance_remediation_tasks','compliance_audit_events'
    ]
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',table_name);
        EXECUTE format(
            'CREATE POLICY tenant_isolation ON %I USING (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid)',
            table_name
        );
    END LOOP;
END;
$$;
