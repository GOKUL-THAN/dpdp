CREATE TABLE security_resources (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN (
        'security_policy','control_assessment','encryption_posture','key_inventory',
        'vulnerability','api_monitor','siem_integration','masking_policy','tokenization_policy'
    )),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    status TEXT NOT NULL,
    severity TEXT CHECK (severity IS NULL OR severity IN ('informational','low','medium','high','critical')),
    external_ref TEXT,
    owner_subject TEXT,
    details JSONB NOT NULL CHECK (jsonb_typeof(details)='object'),
    evidence_reference TEXT,
    evidence_hash CHAR(64),
    due_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK ((evidence_reference IS NULL) = (evidence_hash IS NULL)),
    CHECK (evidence_hash IS NULL OR evidence_hash ~ '^[a-f0-9]{64}$'),
    CHECK (
        (kind='security_policy' AND status IN ('draft','pending_review','active','rejected','retired')) OR
        (kind='control_assessment' AND status IN ('draft','pending_review','effective','ineffective','not_applicable')) OR
        (kind='encryption_posture' AND status IN ('observed','compliant','non_compliant','unknown')) OR
        (kind='key_inventory' AND status IN ('observed','active','rotation_due','disabled','compromised')) OR
        (kind='vulnerability' AND status IN ('open','triaged','in_progress','accepted','remediated','closed')) OR
        (kind='api_monitor' AND status IN ('enabled','disabled','degraded')) OR
        (kind='siem_integration' AND status IN ('draft','pending_review','active','disabled')) OR
        (kind IN ('masking_policy','tokenization_policy') AND status IN ('draft','pending_review','active','rejected','disabled'))
    )
);
CREATE INDEX idx_security_resources_list
    ON security_resources(tenant_id,organisation_id,kind,status,updated_at DESC);
CREATE INDEX idx_security_resources_due
    ON security_resources(tenant_id,organisation_id,due_at)
    WHERE due_at IS NOT NULL AND status NOT IN ('closed','retired','disabled','remediated');

CREATE TABLE security_access_requests (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    subject TEXT NOT NULL,
    role_code TEXT NOT NULL CHECK (role_code IN (
        'security-reader','security-analyst','security-auditor','security-operator','security-admin','security-ingest'
    )),
    reason TEXT NOT NULL CHECK (length(trim(reason)) BETWEEN 10 AND 2000),
    privileged BOOLEAN NOT NULL DEFAULT false,
    expires_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','expired')),
    requested_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    mfa_enforced BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (expires_at > created_at AND expires_at <= created_at + INTERVAL '365 days'),
    CHECK (NOT privileged OR expires_at <= created_at + INTERVAL '30 days'),
    CHECK (requested_by <> subject),
    CHECK ((status='pending' AND reviewed_by IS NULL AND reviewed_at IS NULL) OR
           (status<>'pending' AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL))
);
CREATE INDEX idx_security_access_requests
    ON security_access_requests(tenant_id,organisation_id,status,created_at DESC);

CREATE TABLE security_access_assignments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    subject TEXT NOT NULL,
    role_code TEXT NOT NULL CHECK (role_code IN (
        'security-reader','security-analyst','security-auditor','security-operator','security-admin','security-ingest'
    )),
    request_id UUID NOT NULL,
    privileged BOOLEAN NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    granted_by TEXT NOT NULL,
    revoked_at TIMESTAMPTZ,
    revoked_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,request_id)
        REFERENCES security_access_requests(tenant_id,organisation_id,id),
    CHECK ((revoked_at IS NULL) = (revoked_by IS NULL)),
    CHECK (expires_at > created_at)
);
CREATE INDEX idx_security_access_effective
    ON security_access_assignments(tenant_id,organisation_id,subject,role_code,expires_at)
    WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX idx_security_access_one_effective_assignment
    ON security_access_assignments(tenant_id,organisation_id,subject,role_code)
    WHERE revoked_at IS NULL;

CREATE TABLE security_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    source TEXT NOT NULL CHECK (length(trim(source)) BETWEEN 1 AND 100),
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 200),
    severity TEXT NOT NULL CHECK (severity IN ('informational','low','medium','high','critical')),
    resource_ref TEXT,
    external_id TEXT,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    actor TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    acknowledged_at TIMESTAMPTZ,
    acknowledged_by TEXT,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK ((acknowledged_at IS NULL) = (acknowledged_by IS NULL))
);
CREATE UNIQUE INDEX idx_security_events_external_id
    ON security_events(tenant_id,organisation_id,source,external_id)
    WHERE external_id IS NOT NULL;
CREATE INDEX idx_security_events_timeline
    ON security_events(tenant_id,organisation_id,occurred_at DESC,id);
CREATE INDEX idx_security_events_alerts
    ON security_events(tenant_id,organisation_id,severity,acknowledged_at,occurred_at DESC);

CREATE TABLE security_audit_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    actor TEXT NOT NULL,
    target_id UUID,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id)
);
CREATE INDEX idx_security_audit_timeline
    ON security_audit_events(tenant_id,organisation_id,occurred_at DESC,id);

CREATE OR REPLACE FUNCTION guard_security_resource_transition() RETURNS trigger AS $$
DECLARE
    valid_transition BOOLEAN := false;
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'security resources are retained for audit';
    END IF;
    IF TG_OP='INSERT' THEN
        IF (NEW.kind IN ('security_policy','control_assessment','siem_integration',
                         'masking_policy','tokenization_policy') AND NEW.status<>'draft') OR
           (NEW.kind='encryption_posture' AND NEW.status NOT IN ('observed','unknown')) OR
           (NEW.kind='key_inventory' AND NEW.status NOT IN ('observed','active')) OR
           (NEW.kind='vulnerability' AND NEW.status<>'open') OR
           (NEW.kind='api_monitor' AND NEW.status<>'enabled') THEN
            RAISE EXCEPTION 'security resource must start in a safe initial state';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.kind IS DISTINCT FROM OLD.kind OR
       NEW.name IS DISTINCT FROM OLD.name OR NEW.description IS DISTINCT FROM OLD.description OR
       NEW.external_ref IS DISTINCT FROM OLD.external_ref OR NEW.owner_subject IS DISTINCT FROM OLD.owner_subject OR
       NEW.details IS DISTINCT FROM OLD.details OR NEW.evidence_reference IS DISTINCT FROM OLD.evidence_reference OR
       NEW.evidence_hash IS DISTINCT FROM OLD.evidence_hash OR NEW.due_at IS DISTINCT FROM OLD.due_at OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'security resource definitions are immutable; create a new version';
    END IF;
    IF NEW.status IS NOT DISTINCT FROM OLD.status THEN
        IF NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by THEN
            RAISE EXCEPTION 'security review actor is immutable';
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.kind='security_policy' THEN
        valid_transition := (OLD.status='draft' AND NEW.status='pending_review') OR
            (OLD.status='pending_review' AND NEW.status IN ('active','rejected')) OR
            (OLD.status='active' AND NEW.status='retired');
    ELSIF OLD.kind='siem_integration' THEN
        valid_transition := (OLD.status='draft' AND NEW.status='pending_review') OR
            (OLD.status='pending_review' AND NEW.status IN ('active','disabled')) OR
            (OLD.status='active' AND NEW.status='disabled');
    ELSIF OLD.kind='control_assessment' THEN
        valid_transition := (OLD.status='draft' AND NEW.status='pending_review') OR
            (OLD.status='pending_review' AND NEW.status IN ('effective','ineffective','not_applicable'));
    ELSIF OLD.kind IN ('masking_policy','tokenization_policy') THEN
        valid_transition := (OLD.status='draft' AND NEW.status='pending_review') OR
            (OLD.status='pending_review' AND NEW.status IN ('active','rejected','disabled')) OR
            (OLD.status='active' AND NEW.status='disabled');
    ELSIF OLD.kind='vulnerability' THEN
        valid_transition := (OLD.status='open' AND NEW.status IN ('triaged','in_progress','accepted')) OR
            (OLD.status='triaged' AND NEW.status IN ('in_progress','accepted','remediated')) OR
            (OLD.status='in_progress' AND NEW.status IN ('accepted','remediated')) OR
            (OLD.status='accepted' AND NEW.status IN ('open','in_progress','remediated')) OR
            (OLD.status='remediated' AND NEW.status='closed');
    ELSIF OLD.kind='encryption_posture' THEN
        valid_transition := NEW.status IN ('compliant','non_compliant','unknown');
    ELSIF OLD.kind='key_inventory' THEN
        valid_transition := NEW.status IN ('active','rotation_due','disabled','compromised');
    ELSIF OLD.kind='api_monitor' THEN
        valid_transition := NEW.status IN ('enabled','disabled','degraded');
    END IF;
    IF NOT valid_transition OR
       NEW.status='pending_review' AND NEW.reviewed_by IS NOT NULL OR
       OLD.status='pending_review' AND OLD.kind IN ('security_policy','control_assessment','siem_integration',
         'masking_policy','tokenization_policy')
         AND (NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by) THEN
        RAISE EXCEPTION 'invalid security resource state transition or missing reviewer';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_security_access_request() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'security access requests are retained for audit';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.subject IS DISTINCT FROM OLD.subject OR
       NEW.role_code IS DISTINCT FROM OLD.role_code OR NEW.reason IS DISTINCT FROM OLD.reason OR
       NEW.privileged IS DISTINCT FROM OLD.privileged OR NEW.expires_at IS DISTINCT FROM OLD.expires_at OR
       NEW.requested_by IS DISTINCT FROM OLD.requested_by OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.status<>'pending' OR NEW.status NOT IN ('approved','rejected') OR
       NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.requested_by OR NEW.reviewed_at IS NULL OR
       NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR
       NEW.status='approved' AND NEW.privileged AND NOT NEW.mfa_enforced THEN
        RAISE EXCEPTION 'invalid or immutable security access review';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_security_assignment() RETURNS trigger AS $$
DECLARE
    request_valid BOOLEAN;
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'security access assignments are retained for audit';
    END IF;
    IF TG_OP='INSERT' THEN
        SELECT EXISTS (
            SELECT 1 FROM security_access_requests r
            WHERE r.tenant_id=NEW.tenant_id AND r.organisation_id=NEW.organisation_id
              AND r.id=NEW.request_id AND r.subject=NEW.subject AND r.role_code=NEW.role_code
              AND r.status='approved' AND r.privileged=NEW.privileged
              AND r.expires_at=NEW.expires_at AND r.reviewed_by=NEW.granted_by
        ) INTO request_valid;
        IF NOT request_valid THEN
            RAISE EXCEPTION 'security assignment requires a matching approved access request';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.subject IS DISTINCT FROM OLD.subject OR
       NEW.role_code IS DISTINCT FROM OLD.role_code OR NEW.request_id IS DISTINCT FROM OLD.request_id OR
       NEW.privileged IS DISTINCT FROM OLD.privileged OR NEW.expires_at IS DISTINCT FROM OLD.expires_at OR
       NEW.granted_by IS DISTINCT FROM OLD.granted_by OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.revoked_at IS NOT NULL OR NEW.revoked_at IS NULL OR NEW.revoked_by IS NULL THEN
        RAISE EXCEPTION 'security access assignments may only be revoked';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_security_event_acknowledgement() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'security events are retained for audit';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.source IS DISTINCT FROM OLD.source OR
       NEW.event_type IS DISTINCT FROM OLD.event_type OR NEW.severity IS DISTINCT FROM OLD.severity OR
       NEW.resource_ref IS DISTINCT FROM OLD.resource_ref OR NEW.external_id IS DISTINCT FROM OLD.external_id OR
       NEW.details IS DISTINCT FROM OLD.details OR NEW.actor IS DISTINCT FROM OLD.actor OR
       NEW.occurred_at IS DISTINCT FROM OLD.occurred_at OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.acknowledged_at IS NOT NULL OR NEW.acknowledged_at IS NULL OR NEW.acknowledged_by IS NULL THEN
        RAISE EXCEPTION 'security events are immutable and may only be acknowledged once';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_security_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'security audit events are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER security_resource_transition
    BEFORE INSERT OR UPDATE OR DELETE ON security_resources
    FOR EACH ROW EXECUTE FUNCTION guard_security_resource_transition();
CREATE TRIGGER security_access_request_transition
    BEFORE UPDATE OR DELETE ON security_access_requests
    FOR EACH ROW EXECUTE FUNCTION guard_security_access_request();
CREATE TRIGGER security_assignment_guard
    BEFORE INSERT OR UPDATE OR DELETE ON security_access_assignments
    FOR EACH ROW EXECUTE FUNCTION guard_security_assignment();
CREATE TRIGGER security_event_ack_guard
    BEFORE UPDATE OR DELETE ON security_events
    FOR EACH ROW EXECUTE FUNCTION guard_security_event_acknowledgement();
CREATE TRIGGER security_audit_append_only
    BEFORE UPDATE OR DELETE ON security_audit_events
    FOR EACH ROW EXECUTE FUNCTION reject_security_audit_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'security_resources','security_access_requests','security_access_assignments',
        'security_events','security_audit_events'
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
