CREATE TABLE retention_policies (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    policy_code TEXT NOT NULL CHECK (policy_code ~ '^[a-z][a-z0-9_.-]{0,63}$'),
    version INTEGER NOT NULL CHECK (version > 0),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','approved','rejected')),
    active BOOLEAN NOT NULL DEFAULT false,
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, policy_code, version),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    CHECK (NOT active OR (status = 'approved' AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
    CHECK (status <> 'approved' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL AND reviewed_by <> created_by))
);

CREATE TABLE retention_policy_rules (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    policy_id UUID NOT NULL,
    purpose_id UUID NOT NULL,
    asset_id UUID,
    asset_type TEXT,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    retention_amount INTEGER NOT NULL CHECK (retention_amount BETWEEN 1 AND 100000),
    retention_unit TEXT NOT NULL CHECK (retention_unit IN ('days','months','years')),
    clock_start TEXT NOT NULL CHECK (clock_start IN ('record_created','purpose_ended','last_activity')),
    timezone TEXT NOT NULL CHECK (length(timezone) BETWEEN 1 AND 100),
    mandatory BOOLEAN NOT NULL DEFAULT false,
    legal_citation TEXT NOT NULL DEFAULT '',
    official_source_url TEXT NOT NULL DEFAULT '',
    effective_from DATE NOT NULL,
    effective_to DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, policy_id)
        REFERENCES retention_policies(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, purpose_id)
        REFERENCES privacy_purposes(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id),
    CHECK (asset_type IS NULL OR length(asset_type) BETWEEN 1 AND 100),
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    CHECK (NOT mandatory OR (length(trim(legal_citation)) > 0 AND official_source_url LIKE 'https://%'))
);

CREATE INDEX idx_retention_rules_applicable
    ON retention_policy_rules(tenant_id, organisation_id, purpose_id, jurisdiction_code, effective_from);
CREATE INDEX idx_retention_policy_active
    ON retention_policies(tenant_id, organisation_id, active, status);

CREATE TABLE retention_policy_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    policy_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('submitted','approved','rejected')),
    reviewer_subject TEXT NOT NULL,
    comments TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, policy_id)
        REFERENCES retention_policies(tenant_id, organisation_id, id)
);

CREATE TABLE retention_legal_holds (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    hold_code TEXT NOT NULL CHECK (hold_code ~ '^[a-z][a-z0-9_.-]{0,63}$'),
    name TEXT NOT NULL,
    scope TEXT NOT NULL CHECK (scope IN ('organisation','asset','record')),
    asset_id UUID,
    record_reference TEXT,
    jurisdiction_code TEXT CHECK (jurisdiction_code IS NULL OR jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    reason TEXT NOT NULL,
    legal_citation TEXT NOT NULL,
    official_source_url TEXT NOT NULL CHECK (official_source_url LIKE 'https://%'),
    effective_from TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','active','rejected','release_pending','released')),
    created_by TEXT NOT NULL,
    approved_by TEXT,
    release_requested_by TEXT,
    release_reason TEXT NOT NULL DEFAULT '',
    released_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, hold_code),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id),
    CHECK (
        (scope = 'organisation' AND asset_id IS NULL AND record_reference IS NULL)
        OR (scope = 'asset' AND asset_id IS NOT NULL AND record_reference IS NULL)
        OR (scope = 'record' AND asset_id IS NOT NULL AND record_reference IS NOT NULL
            AND length(record_reference) BETWEEN 1 AND 255)
    ),
    CHECK (status <> 'active' OR (approved_by IS NOT NULL AND approved_by <> created_by)),
    CHECK (status <> 'release_pending' OR (release_requested_by IS NOT NULL AND length(trim(release_reason)) > 0)),
    CHECK (status <> 'released' OR (released_by IS NOT NULL AND released_by <> release_requested_by))
);

CREATE INDEX idx_retention_holds_scope
    ON retention_legal_holds(tenant_id, organisation_id, status, effective_from, scope, asset_id);

CREATE TABLE retention_hold_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    hold_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected','release_approved','release_rejected')),
    reviewer_subject TEXT NOT NULL,
    comments TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, hold_id)
        REFERENCES retention_legal_holds(tenant_id, organisation_id, id)
);

CREATE TABLE retention_lifecycle (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    asset_id UUID NOT NULL,
    asset_type TEXT NOT NULL,
    purpose_id UUID NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    record_reference TEXT NOT NULL CHECK (length(record_reference) BETWEEN 1 AND 255),
    record_created_at TIMESTAMPTZ,
    purpose_ended_at TIMESTAMPTZ,
    last_activity_at TIMESTAMPTZ,
    scheduled_expiry_at TIMESTAMPTZ,
    rule_snapshot JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','due','held','deletion_eligible')),
    latest_decision_id UUID,
    last_evaluated_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, asset_id, purpose_id, jurisdiction_code, record_reference),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, purpose_id)
        REFERENCES privacy_purposes(tenant_id, organisation_id, id)
);

CREATE INDEX idx_retention_lifecycle_expiry
    ON retention_lifecycle(tenant_id, organisation_id, scheduled_expiry_at, status);

CREATE TABLE retention_exceptions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    lifecycle_id UUID NOT NULL,
    requested_until TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL,
    legal_basis TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, lifecycle_id)
        REFERENCES retention_lifecycle(tenant_id, organisation_id, id),
    CHECK (status <> 'approved' OR (reviewed_by IS NOT NULL AND reviewed_by <> created_by AND reviewed_at IS NOT NULL))
);

CREATE INDEX idx_retention_exceptions_lifecycle
    ON retention_exceptions(tenant_id, organisation_id, lifecycle_id, status, requested_until);

CREATE TABLE retention_decisions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    lifecycle_id UUID NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN (
        'blocked','blocked_no_applicable_policy','blocked_invalid_rule','blocked_by_legal_hold',
        'blocked_by_pending_exception','blocked_by_mandatory_retention','retention_period_active',
        'deletion_eligible'
    )),
    deletion_eligible BOOLEAN NOT NULL,
    required_until TIMESTAMPTZ,
    policy_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    rule_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    mandatory_rule_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    blocking_hold_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    pending_exception_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    approved_exception_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    reasons JSONB NOT NULL DEFAULT '[]'::jsonb,
    evaluated_by TEXT NOT NULL,
    evaluated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, lifecycle_id)
        REFERENCES retention_lifecycle(tenant_id, organisation_id, id),
    CHECK ((outcome = 'deletion_eligible') = deletion_eligible)
);

ALTER TABLE retention_lifecycle
    ADD CONSTRAINT fk_retention_lifecycle_latest_decision
    FOREIGN KEY (tenant_id, organisation_id, latest_decision_id)
    REFERENCES retention_decisions(tenant_id, organisation_id, id)
    DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE retention_notifications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    lifecycle_id UUID NOT NULL,
    notification_type TEXT NOT NULL CHECK (notification_type IN ('expiry_approaching','retention_due')),
    message TEXT NOT NULL,
    expiry_date DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, lifecycle_id, notification_type, expiry_date),
    FOREIGN KEY (tenant_id, organisation_id, lifecycle_id)
        REFERENCES retention_lifecycle(tenant_id, organisation_id, id)
);

CREATE TABLE retention_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    lifecycle_id UUID,
    target_type TEXT NOT NULL CHECK (target_type IN ('policy','hold','exception','lifecycle','decision','notification')),
    target_id UUID NOT NULL,
    action TEXT NOT NULL,
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, lifecycle_id)
        REFERENCES retention_lifecycle(tenant_id, organisation_id, id)
);

CREATE INDEX idx_retention_events_history
    ON retention_events(tenant_id, organisation_id, target_type, target_id, created_at DESC);

CREATE OR REPLACE FUNCTION prevent_retention_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'retention audit evidence is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_policy_reviews_append_only
    BEFORE UPDATE OR DELETE ON retention_policy_reviews
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_audit_mutation();
CREATE TRIGGER retention_hold_reviews_append_only
    BEFORE UPDATE OR DELETE ON retention_hold_reviews
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_audit_mutation();
CREATE TRIGGER retention_decisions_append_only
    BEFORE UPDATE OR DELETE ON retention_decisions
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_audit_mutation();
CREATE TRIGGER retention_events_append_only
    BEFORE UPDATE OR DELETE ON retention_events
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_audit_mutation();

CREATE OR REPLACE FUNCTION prevent_retention_rule_mutation_after_review() RETURNS trigger AS $$
DECLARE
    policy_status TEXT;
BEGIN
    SELECT status INTO policy_status
      FROM retention_policies
     WHERE tenant_id = OLD.tenant_id
       AND organisation_id = OLD.organisation_id
       AND id = OLD.policy_id;
    IF policy_status IS DISTINCT FROM 'draft' THEN
        RAISE EXCEPTION 'retention rules are immutable after policy submission';
    END IF;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_rules_immutable_after_review
    BEFORE UPDATE OR DELETE ON retention_policy_rules
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_rule_mutation_after_review();

CREATE OR REPLACE FUNCTION protect_retention_policy() RETURNS trigger AS $$
BEGIN
    IF OLD.status <> 'draft' AND (
        NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
        NEW.policy_code IS DISTINCT FROM OLD.policy_code OR
        NEW.version IS DISTINCT FROM OLD.version OR
        NEW.name IS DISTINCT FROM OLD.name OR
        NEW.description IS DISTINCT FROM OLD.description OR
        NEW.created_by IS DISTINCT FROM OLD.created_by
    ) THEN
        RAISE EXCEPTION 'submitted retention policies are immutable';
    END IF;
    IF NEW.status IS DISTINCT FROM OLD.status AND NOT (
        (OLD.status = 'draft' AND NEW.status = 'submitted') OR
        (OLD.status = 'submitted' AND NEW.status IN ('approved','rejected'))
    ) THEN
        RAISE EXCEPTION 'invalid retention policy state transition';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_policy_state_and_immutability
    BEFORE UPDATE ON retention_policies
    FOR EACH ROW EXECUTE FUNCTION protect_retention_policy();

CREATE OR REPLACE FUNCTION protect_retention_hold() RETURNS trigger AS $$
BEGIN
    IF NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.hold_code IS DISTINCT FROM OLD.hold_code OR
       NEW.name IS DISTINCT FROM OLD.name OR
       NEW.scope IS DISTINCT FROM OLD.scope OR
       NEW.asset_id IS DISTINCT FROM OLD.asset_id OR
       NEW.record_reference IS DISTINCT FROM OLD.record_reference OR
       NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
       NEW.reason IS DISTINCT FROM OLD.reason OR
       NEW.legal_citation IS DISTINCT FROM OLD.legal_citation OR
       NEW.official_source_url IS DISTINCT FROM OLD.official_source_url OR
       NEW.effective_from IS DISTINCT FROM OLD.effective_from OR
       NEW.created_by IS DISTINCT FROM OLD.created_by THEN
        RAISE EXCEPTION 'legal hold scope and evidence are immutable';
    END IF;
    IF NEW.status IS DISTINCT FROM OLD.status AND NOT (
        (OLD.status = 'pending_review' AND NEW.status IN ('active','rejected')) OR
        (OLD.status = 'active' AND NEW.status = 'release_pending') OR
        (OLD.status = 'release_pending' AND NEW.status IN ('active','released'))
    ) THEN
        RAISE EXCEPTION 'invalid legal hold state transition';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_hold_state_and_immutability
    BEFORE UPDATE ON retention_legal_holds
    FOR EACH ROW EXECUTE FUNCTION protect_retention_hold();

CREATE OR REPLACE FUNCTION prevent_retention_record_delete() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'retention evidence records cannot be deleted';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_holds_no_delete
    BEFORE DELETE ON retention_legal_holds
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_record_delete();

CREATE OR REPLACE FUNCTION protect_retention_exception() RETURNS trigger AS $$
BEGIN
    IF NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.lifecycle_id IS DISTINCT FROM OLD.lifecycle_id OR
       NEW.requested_until IS DISTINCT FROM OLD.requested_until OR
       NEW.reason IS DISTINCT FROM OLD.reason OR
       NEW.legal_basis IS DISTINCT FROM OLD.legal_basis OR
       NEW.created_by IS DISTINCT FROM OLD.created_by THEN
        RAISE EXCEPTION 'retention exception request evidence is immutable';
    END IF;
    IF NEW.status IS DISTINCT FROM OLD.status AND
       NOT (OLD.status = 'pending_review' AND NEW.status IN ('approved','rejected')) THEN
        RAISE EXCEPTION 'invalid retention exception state transition';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_exception_state_and_immutability
    BEFORE UPDATE ON retention_exceptions
    FOR EACH ROW EXECUTE FUNCTION protect_retention_exception();

CREATE TRIGGER retention_exceptions_no_delete
    BEFORE DELETE ON retention_exceptions
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_record_delete();

CREATE TRIGGER retention_notifications_append_only
    BEFORE UPDATE OR DELETE ON retention_notifications
    FOR EACH ROW EXECUTE FUNCTION prevent_retention_audit_mutation();

CREATE OR REPLACE FUNCTION protect_retention_lifecycle_scope() RETURNS trigger AS $$
BEGIN
    IF NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.asset_id IS DISTINCT FROM OLD.asset_id OR
       NEW.asset_type IS DISTINCT FROM OLD.asset_type OR
       NEW.purpose_id IS DISTINCT FROM OLD.purpose_id OR
       NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
       NEW.record_reference IS DISTINCT FROM OLD.record_reference OR
       NEW.rule_snapshot IS DISTINCT FROM OLD.rule_snapshot OR
       NEW.created_by IS DISTINCT FROM OLD.created_by THEN
        RAISE EXCEPTION 'retention lifecycle scope and applied rule snapshot are immutable';
    END IF;
    IF NEW.record_created_at IS DISTINCT FROM OLD.record_created_at AND
       NOT (OLD.record_created_at IS NULL AND NEW.record_created_at IS NOT NULL) THEN
        RAISE EXCEPTION 'record-created timestamp can only be recorded once';
    END IF;
    IF NEW.purpose_ended_at IS DISTINCT FROM OLD.purpose_ended_at AND
       NOT (OLD.purpose_ended_at IS NULL AND NEW.purpose_ended_at IS NOT NULL) THEN
        RAISE EXCEPTION 'purpose-ended timestamp can only be recorded once';
    END IF;
    IF OLD.last_activity_at IS NOT NULL AND
       (NEW.last_activity_at IS NULL OR NEW.last_activity_at < OLD.last_activity_at) THEN
        RAISE EXCEPTION 'last-activity timestamp must be monotonic';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER retention_lifecycle_scope_immutable
    BEFORE UPDATE ON retention_lifecycle
    FOR EACH ROW EXECUTE FUNCTION protect_retention_lifecycle_scope();

DO $$
DECLARE
    table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'retention_policies','retention_policy_rules','retention_policy_reviews',
        'retention_legal_holds','retention_hold_reviews','retention_lifecycle',
        'retention_exceptions','retention_decisions','retention_notifications','retention_events'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', table_name);
        EXECUTE format(
            'CREATE POLICY %I ON %I USING (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid)',
            'tenant_isolation_' || table_name, table_name
        );
    END LOOP;
END $$;
