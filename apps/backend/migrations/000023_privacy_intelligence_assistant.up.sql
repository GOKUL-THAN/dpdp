CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE assistant_documents (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 240),
    source_type TEXT NOT NULL CHECK (
        source_type IN ('official_legal','privacy_notice','contract','assessment','incident','audit','other')
    ),
    status TEXT NOT NULL DEFAULT 'pending_review'
        CHECK (status IN ('pending_review','approved','rejected')),
    content_hash CHAR(64) NOT NULL,
    official_source_url TEXT,
    jurisdiction_code TEXT,
    regulation_name TEXT,
    legal_provision TEXT,
    effective_date DATE,
    verified_date DATE,
    issuing_authority TEXT,
    allowed_roles TEXT[] NOT NULL DEFAULT ARRAY['assistant-user']::TEXT[],
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    CHECK (cardinality(allowed_roles) BETWEEN 1 AND 20),
    CHECK (
        source_type <> 'official_legal'
        OR (
            official_source_url LIKE 'https://%'
            AND NULLIF(jurisdiction_code,'') IS NOT NULL
            AND NULLIF(regulation_name,'') IS NOT NULL
            AND NULLIF(legal_provision,'') IS NOT NULL
            AND effective_date IS NOT NULL
            AND verified_date IS NOT NULL
            AND NULLIF(issuing_authority,'') IS NOT NULL
        )
    )
);

CREATE INDEX assistant_documents_scope_status_idx
    ON assistant_documents (tenant_id, organisation_id, status, created_at DESC);
CREATE INDEX assistant_documents_roles_idx
    ON assistant_documents USING GIN (allowed_roles);

CREATE TABLE assistant_document_chunks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    document_id UUID NOT NULL,
    chunk_index INTEGER NOT NULL CHECK (chunk_index >= 0),
    content_ciphertext BYTEA NOT NULL,
    embedding VECTOR(1536) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, document_id, chunk_index),
    FOREIGN KEY (tenant_id, organisation_id, document_id)
        REFERENCES assistant_documents(tenant_id, organisation_id, id)
);

CREATE INDEX assistant_document_chunks_vector_idx
    ON assistant_document_chunks USING HNSW (embedding vector_cosine_ops);
CREATE INDEX assistant_document_chunks_document_idx
    ON assistant_document_chunks (tenant_id, organisation_id, document_id);

CREATE TABLE assistant_document_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    document_id UUID NOT NULL,
    reviewer_subject TEXT NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approve','reject')),
    rationale TEXT NOT NULL CHECK (length(rationale) BETWEEN 1 AND 2000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, document_id)
        REFERENCES assistant_documents(tenant_id, organisation_id, id)
);

CREATE INDEX assistant_document_reviews_document_idx
    ON assistant_document_reviews (tenant_id, organisation_id, document_id, created_at DESC);

CREATE TABLE assistant_drafts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    task TEXT NOT NULL CHECK (task IN (
        'regulatory_research','legal_document_search','privacy_notice_analysis',
        'contract_analysis','pii_classification','compliance_gap_analysis',
        'risk_summary','breach_report_assistance','audit_preparation',
        'regulatory_change_summary','inventory_search'
    )),
    status TEXT NOT NULL DEFAULT 'pending_review'
        CHECK (status IN ('pending_review','accepted_advisory','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    review_rationale TEXT,
    answer_hash CHAR(64) NOT NULL,
    answer_ciphertext BYTEA NOT NULL,
    model TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id)
);

CREATE INDEX assistant_drafts_scope_status_idx
    ON assistant_drafts (tenant_id, organisation_id, status, created_at DESC);

CREATE TABLE assistant_answer_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    draft_id UUID NOT NULL,
    reviewer_subject TEXT NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('accept_advisory','reject')),
    rationale TEXT NOT NULL CHECK (length(rationale) BETWEEN 1 AND 2000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, draft_id)
        REFERENCES assistant_drafts(tenant_id, organisation_id, id)
);

CREATE INDEX assistant_answer_reviews_draft_idx
    ON assistant_answer_reviews (tenant_id, organisation_id, draft_id, created_at DESC);

CREATE TABLE assistant_access_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    actor_subject TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN (
        'document_ingested','document_reviewed','query'
    )),
    document_id UUID,
    draft_id UUID,
    task TEXT,
    request_hash CHAR(64),
    output_hash CHAR(64) NOT NULL,
    source_ids TEXT[] NOT NULL DEFAULT '{}',
    model TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, document_id)
        REFERENCES assistant_documents(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, draft_id)
        REFERENCES assistant_drafts(tenant_id, organisation_id, id),
    CHECK (
        (event_type='query' AND task IS NOT NULL AND request_hash IS NOT NULL AND draft_id IS NOT NULL)
        OR
        (event_type<>'query' AND document_id IS NOT NULL)
    )
);

CREATE INDEX assistant_access_events_scope_idx
    ON assistant_access_events (tenant_id, organisation_id, created_at DESC);

CREATE OR REPLACE FUNCTION guard_assistant_document_review()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'assistant documents are retained as audit evidence';
    END IF;
    IF OLD.status <> 'pending_review'
       OR NEW.status NOT IN ('approved','rejected')
       OR NEW.reviewed_by IS NULL
       OR NEW.reviewed_at IS NULL
       OR NEW.review_rationale IS NULL
       OR length(NEW.review_rationale) NOT BETWEEN 1 AND 2000
       OR NEW.reviewed_by = OLD.created_by THEN
        RAISE EXCEPTION 'assistant document transition requires an independent human review';
    END IF;
    IF ROW(
        NEW.id, NEW.tenant_id, NEW.organisation_id, NEW.title, NEW.source_type,
        NEW.content_hash, NEW.official_source_url, NEW.jurisdiction_code,
        NEW.regulation_name, NEW.legal_provision, NEW.effective_date,
        NEW.verified_date, NEW.issuing_authority, NEW.allowed_roles, NEW.created_by,
        NEW.created_at
    ) IS DISTINCT FROM ROW(
        OLD.id, OLD.tenant_id, OLD.organisation_id, OLD.title, OLD.source_type,
        OLD.content_hash, OLD.official_source_url, OLD.jurisdiction_code,
        OLD.regulation_name, OLD.legal_provision, OLD.effective_date,
        OLD.verified_date, OLD.issuing_authority, OLD.allowed_roles, OLD.created_by,
        OLD.created_at
    ) THEN
        RAISE EXCEPTION 'assistant document source metadata is immutable';
    END IF;
    IF NEW.source_type='official_legal' AND NEW.status='approved'
       AND (NEW.official_source_url NOT LIKE 'https://%'
            OR NULLIF(NEW.jurisdiction_code,'') IS NULL
            OR NULLIF(NEW.regulation_name,'') IS NULL
            OR NULLIF(NEW.legal_provision,'') IS NULL
            OR NEW.effective_date IS NULL OR NEW.verified_date IS NULL
            OR NULLIF(NEW.issuing_authority,'') IS NULL) THEN
        RAISE EXCEPTION 'approved legal source is missing required citation metadata';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER assistant_document_review_guard
    BEFORE UPDATE OR DELETE ON assistant_documents
    FOR EACH ROW EXECUTE FUNCTION guard_assistant_document_review();

CREATE OR REPLACE FUNCTION guard_assistant_draft_review()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'assistant drafts are retained as audit evidence';
    END IF;
    IF OLD.status <> 'pending_review'
       OR NEW.status NOT IN ('accepted_advisory','rejected')
       OR NEW.reviewed_by IS NULL
       OR NEW.reviewed_at IS NULL
       OR NEW.review_rationale IS NULL
       OR length(NEW.review_rationale) NOT BETWEEN 1 AND 2000
       OR NEW.reviewed_by = OLD.created_by THEN
        RAISE EXCEPTION 'assistant draft review requires an independent human reviewer';
    END IF;
    IF ROW(
        NEW.id, NEW.tenant_id, NEW.organisation_id, NEW.task, NEW.created_by,
        NEW.answer_hash, NEW.answer_ciphertext, NEW.model, NEW.created_at
    ) IS DISTINCT FROM ROW(
        OLD.id, OLD.tenant_id, OLD.organisation_id, OLD.task, OLD.created_by,
        OLD.answer_hash, OLD.answer_ciphertext, OLD.model, OLD.created_at
    ) THEN
        RAISE EXCEPTION 'assistant draft content is immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER assistant_draft_review_guard
    BEFORE UPDATE OR DELETE ON assistant_drafts
    FOR EACH ROW EXECUTE FUNCTION guard_assistant_draft_review();

CREATE OR REPLACE FUNCTION prevent_assistant_audit_mutation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'assistant audit records are append-only';
END;
$$;

CREATE TRIGGER assistant_document_chunks_append_only
    BEFORE UPDATE OR DELETE ON assistant_document_chunks
    FOR EACH ROW EXECUTE FUNCTION prevent_assistant_audit_mutation();
CREATE TRIGGER assistant_document_reviews_append_only
    BEFORE UPDATE OR DELETE ON assistant_document_reviews
    FOR EACH ROW EXECUTE FUNCTION prevent_assistant_audit_mutation();
CREATE TRIGGER assistant_answer_reviews_append_only
    BEFORE UPDATE OR DELETE ON assistant_answer_reviews
    FOR EACH ROW EXECUTE FUNCTION prevent_assistant_audit_mutation();
CREATE TRIGGER assistant_access_events_append_only
    BEFORE UPDATE OR DELETE ON assistant_access_events
    FOR EACH ROW EXECUTE FUNCTION prevent_assistant_audit_mutation();

ALTER TABLE assistant_documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE assistant_documents FORCE ROW LEVEL SECURITY;
CREATE POLICY assistant_documents_tenant_isolation ON assistant_documents
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

ALTER TABLE assistant_document_chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE assistant_document_chunks FORCE ROW LEVEL SECURITY;
CREATE POLICY assistant_chunks_tenant_isolation ON assistant_document_chunks
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

ALTER TABLE assistant_document_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE assistant_document_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY assistant_reviews_tenant_isolation ON assistant_document_reviews
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

ALTER TABLE assistant_drafts ENABLE ROW LEVEL SECURITY;
ALTER TABLE assistant_drafts FORCE ROW LEVEL SECURITY;
CREATE POLICY assistant_drafts_tenant_isolation ON assistant_drafts
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

ALTER TABLE assistant_answer_reviews ENABLE ROW LEVEL SECURITY;
ALTER TABLE assistant_answer_reviews FORCE ROW LEVEL SECURITY;
CREATE POLICY assistant_answer_reviews_tenant_isolation ON assistant_answer_reviews
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

ALTER TABLE assistant_access_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE assistant_access_events FORCE ROW LEVEL SECURITY;
CREATE POLICY assistant_access_events_tenant_isolation ON assistant_access_events
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
