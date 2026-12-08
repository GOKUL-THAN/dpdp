CREATE TABLE privacy_purposes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    purpose_code TEXT NOT NULL,
    purpose_name TEXT NOT NULL,
    description TEXT,
    processing_authority TEXT NOT NULL CHECK (processing_authority IN (
        'consent',
        'contract',
        'legal_obligation',
        'vital_interests',
        'public_task',
        'legitimate_interests',
        'specified_use',
        'other'
    )),
    jurisdiction_codes TEXT[] NOT NULL DEFAULT '{}',
    consent_expiry_days INTEGER,
    active BOOLEAN NOT NULL DEFAULT true,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, purpose_code),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (consent_expiry_days IS NULL OR consent_expiry_days > 0),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id)
);

CREATE TABLE privacy_jurisdiction_rules (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code CHAR(2) NOT NULL,
    rule_code TEXT NOT NULL,
    mechanism_code TEXT NOT NULL,
    supported_authorities TEXT[] NOT NULL DEFAULT '{}',
    preference_codes TEXT[] NOT NULL DEFAULT '{}',
    supported_choices TEXT[] NOT NULL DEFAULT '{}',
    effective_from DATE,
    effective_to DATE,
    official_source_url TEXT,
    review_status TEXT NOT NULL DEFAULT 'draft' CHECK (review_status IN ('draft','approved','rejected')),
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT false,
    configuration JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, jurisdiction_code, rule_code),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    CHECK (effective_to IS NULL OR effective_from IS NULL OR effective_to >= effective_from),
    CHECK (NOT active OR (review_status = 'approved' AND reviewed_by IS NOT NULL AND official_source_url IS NOT NULL))
);

CREATE TABLE privacy_notices (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_code TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    title TEXT NOT NULL,
    notice_url TEXT,
    content_text TEXT NOT NULL,
    content_hash CHAR(64) NOT NULL,
    jurisdiction_codes TEXT[] NOT NULL DEFAULT '{}',
    effective_from TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','retired')),
    published_by TEXT,
    published_at TIMESTAMPTZ,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, notice_code, version),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    CHECK (status <> 'published' OR (published_by IS NOT NULL AND published_at IS NOT NULL))
);

CREATE TABLE privacy_consent_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    subject_ref TEXT NOT NULL,
    purpose_id UUID,
    preference_code TEXT,
    jurisdiction_code CHAR(2) NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN (
        'consent_granted',
        'consent_withdrawn',
        'consent_expired',
        'preference_changed'
    )),
    preference_choice TEXT,
    notice_id UUID,
    notice_version INTEGER,
    source_application TEXT NOT NULL,
    collection_channel TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ,
    evidence_hash CHAR(64),
    evidence JSONB NOT NULL DEFAULT '{}'::jsonb,
    idempotency_key TEXT,
    actor_subject TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, purpose_id) REFERENCES privacy_purposes(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, notice_id) REFERENCES privacy_notices(tenant_id, organisation_id, id),
    CHECK (
        (event_type IN ('consent_granted','consent_withdrawn','consent_expired') AND purpose_id IS NOT NULL AND preference_code IS NULL)
        OR (event_type = 'preference_changed' AND preference_code IS NOT NULL)
    ),
    CHECK (event_type <> 'consent_granted' OR notice_id IS NOT NULL),
    CHECK (event_type <> 'preference_changed' OR preference_choice IS NOT NULL)
);

CREATE UNIQUE INDEX uq_consent_event_idempotency
    ON privacy_consent_events(tenant_id, organisation_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
CREATE INDEX idx_consent_events_subject ON privacy_consent_events(tenant_id, organisation_id, subject_ref, occurred_at DESC);
CREATE INDEX idx_consent_events_purpose ON privacy_consent_events(tenant_id, purpose_id, occurred_at DESC);

CREATE TABLE privacy_consent_current (
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    subject_ref TEXT NOT NULL,
    purpose_id UUID NOT NULL,
    jurisdiction_code CHAR(2) NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('granted','withdrawn','expired')),
    latest_event_id UUID NOT NULL,
    granted_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, organisation_id, subject_ref, purpose_id, jurisdiction_code),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, purpose_id) REFERENCES privacy_purposes(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, latest_event_id) REFERENCES privacy_consent_events(tenant_id, id)
);

CREATE TABLE privacy_preferences (
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    subject_ref TEXT NOT NULL,
    preference_code TEXT NOT NULL,
    jurisdiction_code CHAR(2) NOT NULL,
    choice TEXT NOT NULL,
    latest_event_id UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, organisation_id, subject_ref, preference_code, jurisdiction_code),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, latest_event_id) REFERENCES privacy_consent_events(tenant_id, id)
);

CREATE TABLE privacy_sync_destinations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    destination_code TEXT NOT NULL,
    destination_name TEXT NOT NULL,
    authorized_client_id TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, destination_code),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id)
);

CREATE TABLE privacy_sync_tasks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    destination_id UUID NOT NULL,
    source_event_id UUID,
    subject_ref TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('grant','withdrawal','expiry','preference','reconcile')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','in_progress','succeeded','failed')),
    attempt_count INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_until TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, destination_id) REFERENCES privacy_sync_destinations(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, source_event_id) REFERENCES privacy_consent_events(tenant_id, id)
);

CREATE UNIQUE INDEX uq_privacy_sync_source_event
    ON privacy_sync_tasks(tenant_id, destination_id, source_event_id)
    WHERE source_event_id IS NOT NULL;
CREATE INDEX idx_privacy_sync_pending ON privacy_sync_tasks(tenant_id, destination_id, status, next_attempt_at);

CREATE TABLE privacy_sync_attempts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    task_id UUID NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('succeeded','failed')),
    external_reference TEXT,
    response_hash CHAR(64),
    error_code TEXT,
    attempted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, task_id) REFERENCES privacy_sync_tasks(tenant_id, organisation_id, id)
);

CREATE TABLE privacy_reconciliation_reports (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    destination_id UUID NOT NULL,
    records_checked INTEGER NOT NULL CHECK (records_checked >= 0),
    mismatch_count INTEGER NOT NULL CHECK (mismatch_count >= 0),
    mismatches JSONB NOT NULL DEFAULT '[]'::jsonb,
    initiated_by TEXT,
    completed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, destination_id) REFERENCES privacy_sync_destinations(tenant_id, organisation_id, id)
);

CREATE OR REPLACE FUNCTION reject_immutable_privacy_record_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'privacy evidence records are append-only';
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER privacy_consent_events_immutable
    BEFORE UPDATE OR DELETE ON privacy_consent_events
    FOR EACH ROW EXECUTE FUNCTION reject_immutable_privacy_record_mutation();
CREATE TRIGGER privacy_sync_attempts_immutable
    BEFORE UPDATE OR DELETE ON privacy_sync_attempts
    FOR EACH ROW EXECUTE FUNCTION reject_immutable_privacy_record_mutation();
CREATE TRIGGER privacy_reconciliation_reports_immutable
    BEFORE UPDATE OR DELETE ON privacy_reconciliation_reports
    FOR EACH ROW EXECUTE FUNCTION reject_immutable_privacy_record_mutation();

CREATE OR REPLACE FUNCTION protect_published_privacy_notice_version() RETURNS trigger AS $$
BEGIN
    IF OLD.status <> 'draft' AND (
        NEW.notice_code IS DISTINCT FROM OLD.notice_code
        OR NEW.version IS DISTINCT FROM OLD.version
        OR NEW.title IS DISTINCT FROM OLD.title
        OR NEW.notice_url IS DISTINCT FROM OLD.notice_url
        OR NEW.content_text IS DISTINCT FROM OLD.content_text
        OR NEW.content_hash IS DISTINCT FROM OLD.content_hash
        OR NEW.jurisdiction_codes IS DISTINCT FROM OLD.jurisdiction_codes
        OR NEW.effective_from IS DISTINCT FROM OLD.effective_from
    ) THEN
        RAISE EXCEPTION 'published privacy notice versions are immutable';
    END IF;
    IF OLD.status <> 'draft' AND NEW.status = 'draft' THEN
        RAISE EXCEPTION 'published privacy notice versions cannot return to draft';
    END IF;
    IF OLD.status = 'retired' AND NEW.status <> 'retired' THEN
        RAISE EXCEPTION 'retired privacy notice versions cannot be republished';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER privacy_notice_version_immutable
    BEFORE UPDATE ON privacy_notices
    FOR EACH ROW EXECUTE FUNCTION protect_published_privacy_notice_version();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'privacy_purposes',
        'privacy_jurisdiction_rules',
        'privacy_notices',
        'privacy_consent_events',
        'privacy_consent_current',
        'privacy_preferences',
        'privacy_sync_destinations',
        'privacy_sync_tasks',
        'privacy_sync_attempts',
        'privacy_reconciliation_reports'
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
