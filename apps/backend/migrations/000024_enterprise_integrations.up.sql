ALTER TABLE data_discovery_integrations
    ADD COLUMN agent_subjects TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN permissions TEXT[] NOT NULL DEFAULT ARRAY['read_metadata']::TEXT[],
    ADD COLUMN schedule_interval_seconds INTEGER NOT NULL DEFAULT 3600,
    ADD COLUMN max_attempts INTEGER NOT NULL DEFAULT 3,
    ADD COLUMN next_run_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN last_health_status TEXT NOT NULL DEFAULT 'unknown',
    ADD COLUMN last_error_code TEXT,
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

ALTER TABLE data_discovery_integrations
    ADD CONSTRAINT data_discovery_integrations_schedule_check
        CHECK (schedule_interval_seconds BETWEEN 300 AND 2592000),
    ADD CONSTRAINT data_discovery_integrations_attempts_check
        CHECK (max_attempts BETWEEN 1 AND 10),
    ADD CONSTRAINT data_discovery_integrations_health_check
        CHECK (last_health_status IN ('unknown','healthy','degraded','unhealthy'));

ALTER TABLE data_discovery_runs
    ADD COLUMN scheduled_for TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN idempotency_key TEXT,
    ADD COLUMN attempt_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN max_attempts INTEGER NOT NULL DEFAULT 3,
    ADD COLUMN next_attempt_at TIMESTAMPTZ,
    ADD COLUMN lease_owner TEXT,
    ADD COLUMN lease_expires_at TIMESTAMPTZ,
    ADD COLUMN report_hash CHAR(64),
    ADD COLUMN last_error_code TEXT;

ALTER TABLE data_discovery_runs
    ADD CONSTRAINT data_discovery_runs_attempt_count_check
        CHECK (attempt_count BETWEEN 0 AND 10),
    ADD CONSTRAINT data_discovery_runs_max_attempts_check
        CHECK (max_attempts BETWEEN 1 AND 10),
    ADD CONSTRAINT data_discovery_runs_status_check
        CHECK (status IN ('pending','in_progress','retry_wait','succeeded','failed'));

CREATE UNIQUE INDEX data_discovery_runs_schedule_idempotency_idx
    ON data_discovery_runs (tenant_id,idempotency_key);
CREATE INDEX data_discovery_runs_due_idx
    ON data_discovery_runs (tenant_id,organisation_id,status,next_attempt_at,scheduled_for);
CREATE INDEX data_discovery_integrations_due_idx
    ON data_discovery_integrations (tenant_id,organisation_id,next_run_at)
    WHERE enabled=true;

CREATE TABLE data_discovery_audit_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    connector_id UUID,
    event_type TEXT NOT NULL CHECK (event_type IN (
        'connector_registered','connector_updated','discovery_claimed',
        'discovery_completed','discovery_failed'
    )),
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,connector_id)
        REFERENCES data_discovery_integrations(tenant_id,organisation_id,id)
);

CREATE INDEX data_discovery_audit_scope_idx
    ON data_discovery_audit_events (tenant_id,organisation_id,created_at DESC);

CREATE OR REPLACE FUNCTION prevent_data_discovery_audit_mutation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'data discovery audit records are append-only';
END;
$$;

CREATE TRIGGER data_discovery_audit_append_only
    BEFORE UPDATE OR DELETE ON data_discovery_audit_events
    FOR EACH ROW EXECUTE FUNCTION prevent_data_discovery_audit_mutation();

ALTER TABLE data_discovery_audit_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_discovery_audit_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_data_discovery_audit ON data_discovery_audit_events
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
