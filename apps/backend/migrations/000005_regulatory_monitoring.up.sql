CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE official_source_monitors (
    id UUID PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES official_legal_sources(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT true,
    polling_interval_minutes INTEGER NOT NULL DEFAULT 1440,
    last_checked_at TIMESTAMPTZ,
    next_run_at TIMESTAMPTZ,
    last_document_hash CHAR(64),
    last_http_status INTEGER,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id)
);

INSERT INTO official_source_monitors (id, source_id, enabled, polling_interval_minutes, next_run_at)
SELECT gen_random_uuid(), id, true, 1440, NOW()
FROM official_legal_sources;

CREATE TABLE ingested_regulatory_documents (
    id UUID PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES official_legal_sources(id),
    source_url TEXT NOT NULL,
    title TEXT,
    document_hash CHAR(64) NOT NULL,
    previous_document_hash CHAR(64),
    http_status INTEGER,
    content_type TEXT,
    publication_date DATE,
    effective_date DATE,
    ingestion_status TEXT NOT NULL DEFAULT 'pending',
    extraction_status TEXT NOT NULL DEFAULT 'pending',
    extraction_summary TEXT,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX uq_document_source_hash
    ON ingested_regulatory_documents(source_id, document_hash);

CREATE TABLE regulatory_document_versions (
    id UUID PRIMARY KEY,
    document_id UUID NOT NULL REFERENCES ingested_regulatory_documents(id) ON DELETE CASCADE,
    source_id UUID NOT NULL REFERENCES official_legal_sources(id),
    document_hash CHAR(64) NOT NULL,
    previous_document_hash CHAR(64),
    publication_date DATE,
    effective_date DATE,
    change_summary TEXT,
    diff_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_url TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_publications (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    regulation_id UUID REFERENCES regulations(id),
    source_id UUID NOT NULL REFERENCES official_legal_sources(id),
    document_id UUID REFERENCES ingested_regulatory_documents(id),
    publication_date DATE,
    effective_date DATE,
    expiry_date DATE,
    repeal_date DATE,
    source_url TEXT NOT NULL,
    document_hash CHAR(64),
    status TEXT NOT NULL DEFAULT 'detected',
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE amendment_detections (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    regulation_id UUID REFERENCES regulations(id),
    old_document_id UUID REFERENCES ingested_regulatory_documents(id),
    new_document_id UUID REFERENCES ingested_regulatory_documents(id),
    old_hash CHAR(64),
    new_hash CHAR(64),
    detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    change_summary TEXT,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'open'
);

CREATE TABLE ai_change_summaries (
    id UUID PRIMARY KEY,
    change_id UUID NOT NULL,
    model_provider TEXT,
    model_name TEXT,
    prompt_version TEXT,
    summary TEXT,
    citations JSONB NOT NULL DEFAULT '[]'::jsonb,
    uncertainty TEXT,
    document_hashes TEXT[] NOT NULL DEFAULT '{}',
    human_approved BOOLEAN NOT NULL DEFAULT false,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_customer_impacts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    change_id UUID NOT NULL,
    processing_activity_id UUID,
    assessment_status TEXT NOT NULL DEFAULT 'draft',
    affected BOOLEAN,
    impact_summary TEXT,
    recommended_actions JSONB NOT NULL DEFAULT '[]'::jsonb,
    ai_summary_id UUID REFERENCES ai_change_summaries(id),
    human_approved BOOLEAN NOT NULL DEFAULT false,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_compliance_tasks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    customer_impact_id UUID REFERENCES regulatory_customer_impacts(id),
    change_id UUID,
    title TEXT NOT NULL,
    description TEXT,
    assignee_subject TEXT,
    due_date DATE,
    priority TEXT NOT NULL DEFAULT 'normal',
    status TEXT NOT NULL DEFAULT 'open',
    source_url TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_change_alerts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    change_id UUID NOT NULL,
    severity TEXT NOT NULL DEFAULT 'normal',
    title TEXT NOT NULL,
    message TEXT,
    channel TEXT NOT NULL DEFAULT 'in_app',
    status TEXT NOT NULL DEFAULT 'pending',
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_change_history (
    id UUID PRIMARY KEY,
    change_id UUID NOT NULL,
    actor_subject TEXT,
    action TEXT NOT NULL,
    previous_state JSONB NOT NULL DEFAULT '{}'::jsonb,
    new_state JSONB NOT NULL DEFAULT '{}'::jsonb,
    source_url TEXT,
    document_hash CHAR(64),
    evidence_url TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_monitors_next_run ON official_source_monitors(next_run_at) WHERE enabled=true;
CREATE INDEX idx_documents_source ON ingested_regulatory_documents(source_id);
CREATE INDEX idx_publications_jurisdiction ON regulatory_publications(jurisdiction_code);
CREATE INDEX idx_impacts_tenant ON regulatory_customer_impacts(tenant_id);
CREATE INDEX idx_tasks_tenant ON regulatory_compliance_tasks(tenant_id);
CREATE INDEX idx_alerts_tenant ON regulatory_change_alerts(tenant_id);
CREATE INDEX idx_history_change ON regulatory_change_history(change_id);

ALTER TABLE regulatory_customer_impacts ENABLE ROW LEVEL SECURITY;
ALTER TABLE regulatory_compliance_tasks ENABLE ROW LEVEL SECURITY;
ALTER TABLE regulatory_change_alerts ENABLE ROW LEVEL SECURITY;

ALTER TABLE regulatory_customer_impacts FORCE ROW LEVEL SECURITY;
ALTER TABLE regulatory_compliance_tasks FORCE ROW LEVEL SECURITY;
ALTER TABLE regulatory_change_alerts FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_customer_impacts ON regulatory_customer_impacts
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_compliance_tasks ON regulatory_compliance_tasks
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_change_alerts ON regulatory_change_alerts
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE OR REPLACE FUNCTION require_human_change_approval()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.assessment_status = 'approved' AND NEW.human_approved <> true THEN
        RAISE EXCEPTION 'customer impact approval requires explicit human approval';
    END IF;
    IF NEW.assessment_status = 'approved' AND COALESCE(NEW.reviewed_by,'') = '' THEN
        RAISE EXCEPTION 'customer impact approval requires a human reviewer';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER customer_impact_human_approval_guard
BEFORE INSERT OR UPDATE OF assessment_status, human_approved, reviewed_by
ON regulatory_customer_impacts
FOR EACH ROW EXECUTE FUNCTION require_human_change_approval();

CREATE OR REPLACE FUNCTION ai_summary_cannot_self_approve()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.human_approved = true AND COALESCE(NEW.reviewed_by,'') = '' THEN
        RAISE EXCEPTION 'AI summary approval requires human reviewer identity';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER ai_summary_human_approval_guard
BEFORE INSERT OR UPDATE OF human_approved, reviewed_by
ON ai_change_summaries
FOR EACH ROW EXECUTE FUNCTION ai_summary_cannot_self_approve();
