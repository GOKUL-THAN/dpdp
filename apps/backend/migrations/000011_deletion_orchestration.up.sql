CREATE TABLE deletion_connectors (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    asset_id UUID NOT NULL,
    connector_code TEXT NOT NULL CHECK (connector_code ~ '^[a-z][a-z0-9_.-]{0,63}$'),
    name TEXT NOT NULL,
    connector_type TEXT NOT NULL CHECK (connector_type IN (
        'postgresql','mysql','mongodb','aws_s3','azure_blob','custom'
    )),
    secret_reference TEXT NOT NULL CHECK (secret_reference ~ '^(secret|vault|aws-sm|azure-kv)://'),
    configuration JSONB NOT NULL DEFAULT '{}'::jsonb,
    active BOOLEAN NOT NULL DEFAULT true,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, connector_code),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id)
);

CREATE TABLE deletion_requests (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    lifecycle_id UUID NOT NULL,
    reason TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN (
        'pending_review','approved','rejected','scheduled','running','blocked','completed','failed'
    )),
    requested_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_decision TEXT CHECK (review_decision IN ('approved','rejected')),
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, lifecycle_id)
        REFERENCES retention_lifecycle(tenant_id, organisation_id, id),
    CHECK (
        (status='pending_review' AND reviewed_by IS NULL AND review_decision IS NULL AND reviewed_at IS NULL)
        OR (status<>'pending_review' AND reviewed_by IS NOT NULL AND review_decision IS NOT NULL AND reviewed_at IS NOT NULL)
    ),
    CHECK (reviewed_by IS NULL OR reviewed_by<>requested_by)
);

CREATE INDEX idx_deletion_request_queue
    ON deletion_requests(tenant_id, organisation_id, status, created_at);

CREATE TABLE deletion_request_targets (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    connector_id UUID NOT NULL,
    lifecycle_reference TEXT NOT NULL CHECK (length(lifecycle_reference) BETWEEN 1 AND 255),
    resource_reference JSONB NOT NULL,
    resource_hash CHAR(64) NOT NULL CHECK (resource_hash ~ '^[a-f0-9]{64}$'),
    backup_reference TEXT,
    backup_expires_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, request_id, connector_id),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES deletion_requests(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, connector_id)
        REFERENCES deletion_connectors(tenant_id, organisation_id, id),
    CHECK (backup_expires_at IS NULL OR (backup_reference IS NOT NULL AND length(backup_reference)>0))
);

CREATE TABLE deletion_approvals (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    reviewer_subject TEXT NOT NULL,
    comments TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES deletion_requests(tenant_id, organisation_id, id)
);

CREATE TABLE deletion_jobs (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    target_id UUID NOT NULL,
    idempotency_key CHAR(64) NOT NULL CHECK (idempotency_key ~ '^[a-f0-9]{64}$'),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending','running','retry_wait','blocked','failed','verified'
    )),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count>=0),
    max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 20),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_error_code TEXT NOT NULL DEFAULT '',
    retention_decision_id UUID,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, target_id),
    UNIQUE (tenant_id, idempotency_key),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES deletion_requests(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, target_id)
        REFERENCES deletion_request_targets(tenant_id, organisation_id, id)
);

CREATE INDEX idx_deletion_jobs_runnable
    ON deletion_jobs(tenant_id, status, next_attempt_at, created_at);

CREATE TABLE deletion_attempts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    job_id UUID NOT NULL,
    attempt_number INTEGER NOT NULL CHECK (attempt_number>0),
    outcome TEXT NOT NULL CHECK (outcome IN (
        'blocked','provider_unavailable','delete_requested','verified_absent','retryable_error','permanent_error'
    )),
    retention_decision_id UUID,
    evidence_hash CHAR(64) CHECK (evidence_hash IS NULL OR evidence_hash ~ '^[a-f0-9]{64}$'),
    verification JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_code TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, job_id)
        REFERENCES deletion_jobs(tenant_id, organisation_id, id)
);

CREATE INDEX idx_deletion_attempt_history
    ON deletion_attempts(tenant_id, organisation_id, job_id, attempt_number);

CREATE TABLE deletion_backup_expiry (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    target_id UUID NOT NULL,
    backup_reference TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'tracked' CHECK (status IN ('tracked','expired','verified_expired')),
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, target_id),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES deletion_requests(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, target_id)
        REFERENCES deletion_request_targets(tenant_id, organisation_id, id)
);

CREATE INDEX idx_deletion_backup_expiry
    ON deletion_backup_expiry(tenant_id, organisation_id, expires_at, status);

CREATE TABLE deletion_certificates (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    certificate JSONB NOT NULL,
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    signature TEXT NOT NULL DEFAULT '',
    signer_id TEXT NOT NULL DEFAULT '',
    issued_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, request_id),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES deletion_requests(tenant_id, organisation_id, id)
);

CREATE TABLE deletion_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID,
    job_id UUID,
    target_type TEXT NOT NULL CHECK (target_type IN ('connector','request','approval','job','backup','certificate')),
    target_id UUID NOT NULL,
    action TEXT NOT NULL,
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES deletion_requests(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, job_id)
        REFERENCES deletion_jobs(tenant_id, organisation_id, id)
);

CREATE INDEX idx_deletion_events_history
    ON deletion_events(tenant_id, organisation_id, target_type, target_id, created_at DESC);

CREATE OR REPLACE FUNCTION prevent_deletion_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'deletion audit evidence is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER deletion_approvals_append_only
    BEFORE UPDATE OR DELETE ON deletion_approvals
    FOR EACH ROW EXECUTE FUNCTION prevent_deletion_audit_mutation();
CREATE TRIGGER deletion_targets_immutable
    BEFORE UPDATE OR DELETE ON deletion_request_targets
    FOR EACH ROW EXECUTE FUNCTION prevent_deletion_audit_mutation();
CREATE TRIGGER deletion_attempts_append_only
    BEFORE UPDATE OR DELETE ON deletion_attempts
    FOR EACH ROW EXECUTE FUNCTION prevent_deletion_audit_mutation();
CREATE TRIGGER deletion_certificates_append_only
    BEFORE UPDATE OR DELETE ON deletion_certificates
    FOR EACH ROW EXECUTE FUNCTION prevent_deletion_audit_mutation();
CREATE TRIGGER deletion_events_append_only
    BEFORE UPDATE OR DELETE ON deletion_events
    FOR EACH ROW EXECUTE FUNCTION prevent_deletion_audit_mutation();

DO $$
DECLARE
    table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'deletion_connectors','deletion_requests','deletion_request_targets','deletion_approvals',
        'deletion_jobs','deletion_attempts','deletion_backup_expiry','deletion_certificates','deletion_events'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        EXECUTE format(
            'CREATE POLICY %I ON %I USING (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid)',
            'tenant_isolation_' || table_name, table_name
        );
    END LOOP;
END $$;
