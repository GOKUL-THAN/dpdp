CREATE TABLE workflow_definitions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 160),
    domain TEXT NOT NULL CHECK (domain IN (
        'consent','deletion','rights','incident','vendor','audit','custom'
    )),
    trigger_type TEXT NOT NULL CHECK (trigger_type IN ('event','manual','schedule')),
    trigger_event_type TEXT,
    schedule_interval_seconds INTEGER,
    definition JSONB NOT NULL CHECK (jsonb_typeof(definition)='object'),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version>0),
    enabled BOOLEAN NOT NULL DEFAULT false,
    next_run_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (
        (trigger_type='schedule' AND trigger_event_type IS NULL
            AND schedule_interval_seconds BETWEEN 60 AND 31536000)
        OR
        (trigger_type IN ('event','manual') AND trigger_event_type IS NOT NULL
            AND schedule_interval_seconds IS NULL)
    ),
    CHECK ((trigger_type='schedule' AND next_run_at IS NOT NULL) OR trigger_type<>'schedule')
);

CREATE INDEX workflow_definitions_event_idx
    ON workflow_definitions(tenant_id,organisation_id,trigger_event_type)
    WHERE enabled=true AND trigger_type IN ('event','manual');
CREATE INDEX workflow_definitions_schedule_idx
    ON workflow_definitions(tenant_id,organisation_id,next_run_at)
    WHERE enabled=true AND trigger_type='schedule';

CREATE TABLE workflow_notification_templates (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    code TEXT NOT NULL CHECK (code ~ '^[a-z][a-z0-9_.-]{0,79}$'),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 120),
    channel TEXT NOT NULL CHECK (channel IN ('in_app','email','sms','webhook')),
    recipient TEXT NOT NULL CHECK (length(trim(recipient)) BETWEEN 1 AND 500),
    subject TEXT NOT NULL DEFAULT '' CHECK (length(subject)<=200),
    body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
    credential_reference TEXT,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version>0),
    active BOOLEAN NOT NULL DEFAULT true,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,code,version),
    CHECK (
        (channel='in_app' AND credential_reference IS NULL)
        OR
        (channel<>'in_app' AND credential_reference ~
            '^(secret|vault|aws-sm|azure-kv|gcp-sm)://[A-Za-z0-9._:/-]{1,250}$')
    ),
    CHECK (channel<>'email' OR subject<>''),
    CHECK (channel<>'webhook' OR recipient LIKE 'https://%')
);

CREATE INDEX workflow_notification_templates_active_idx
    ON workflow_notification_templates(tenant_id,organisation_id,code,version DESC)
    WHERE active=true;

CREATE TABLE workflow_configuration_history (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    resource_type TEXT NOT NULL CHECK (resource_type IN ('definition','notification_template')),
    resource_id UUID NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('created','enabled','disabled')),
    version INTEGER NOT NULL CHECK (version>0),
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);

CREATE INDEX workflow_configuration_history_org_idx
    ON workflow_configuration_history(tenant_id,organisation_id,created_at DESC,id DESC);

CREATE TABLE workflow_event_outbox (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 120),
    source_table TEXT NOT NULL DEFAULT 'api',
    created_by TEXT NOT NULL DEFAULT 'workflow-engine',
    source_event_id UUID,
    target_workflow_id UUID,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload)='object'),
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 16 AND 200),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending','processing','retry_wait','completed','failed'
    )),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 10),
    max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 10),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,target_workflow_id)
        REFERENCES workflow_definitions(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,idempotency_key),
    UNIQUE (tenant_id,organisation_id,id)
);

CREATE INDEX workflow_event_outbox_due_idx
    ON workflow_event_outbox(tenant_id,organisation_id,status,next_attempt_at,created_at);

CREATE TABLE workflow_runs (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    workflow_id UUID NOT NULL,
    trigger_event_id UUID NOT NULL,
    workflow_version INTEGER NOT NULL CHECK (workflow_version>0),
    event_type TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN (
        'waiting','completed','rejected','skipped','failed'
    )),
    current_stage INTEGER NOT NULL DEFAULT 0 CHECK (current_stage>=0),
    idempotency_key TEXT NOT NULL,
    definition_snapshot JSONB NOT NULL CHECK (jsonb_typeof(definition_snapshot)='object'),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(payload)='object'),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id,workflow_id)
        REFERENCES workflow_definitions(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,trigger_event_id)
        REFERENCES workflow_event_outbox(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,idempotency_key)
);

CREATE INDEX workflow_runs_org_history_idx
    ON workflow_runs(tenant_id,organisation_id,workflow_id,started_at DESC);
CREATE INDEX workflow_runs_status_idx
    ON workflow_runs(tenant_id,organisation_id,status,started_at DESC);

CREATE TABLE workflow_tasks (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    run_id UUID NOT NULL,
    stage_index INTEGER NOT NULL CHECK (stage_index>=0),
    stage_name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('task','approval')),
    assigned_subject TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending','completed','approved','rejected','escalated','cancelled'
    )),
    due_at TIMESTAMPTZ,
    escalation_at TIMESTAMPTZ,
    escalation_of UUID,
    action_by TEXT,
    action_at TIMESTAMPTZ,
    comment TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,run_id)
        REFERENCES workflow_runs(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,escalation_of)
        REFERENCES workflow_tasks(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,escalation_of,assigned_subject),
    CHECK (length(trim(assigned_subject)) BETWEEN 1 AND 200),
    CHECK ((status IN ('completed','approved','rejected','escalated','cancelled')
        AND action_at IS NOT NULL) OR status='pending')
);

CREATE INDEX workflow_tasks_assignee_idx
    ON workflow_tasks(tenant_id,organisation_id,assigned_subject,status,due_at);
CREATE INDEX workflow_tasks_escalation_idx
    ON workflow_tasks(tenant_id,organisation_id,escalation_at)
    WHERE status='pending' AND escalation_at IS NOT NULL AND escalation_of IS NULL;

CREATE TABLE workflow_history (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    run_id UUID NOT NULL,
    event_type TEXT NOT NULL,
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,run_id)
        REFERENCES workflow_runs(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);

CREATE INDEX workflow_history_run_idx
    ON workflow_history(tenant_id,organisation_id,run_id,created_at,id);

CREATE TABLE workflow_notifications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    run_id UUID,
    task_id UUID,
    template_id UUID,
    channel TEXT NOT NULL CHECK (channel IN ('in_app','email','sms','webhook')),
    recipient TEXT NOT NULL,
    subject TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL,
    credential_reference TEXT,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN (
        'queued','sending','retry_wait','sent','failed'
    )),
    idempotency_key TEXT NOT NULL,
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count BETWEEN 0 AND 10),
    max_attempts INTEGER NOT NULL DEFAULT 8 CHECK (max_attempts BETWEEN 1 AND 10),
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_owner TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    delivered_at TIMESTAMPTZ,
    read_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,run_id)
        REFERENCES workflow_runs(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,task_id)
        REFERENCES workflow_tasks(tenant_id,organisation_id,id),
    FOREIGN KEY (tenant_id,organisation_id,template_id)
        REFERENCES workflow_notification_templates(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,idempotency_key),
    UNIQUE (tenant_id,organisation_id,id)
);

CREATE INDEX workflow_notifications_due_idx
    ON workflow_notifications(tenant_id,organisation_id,status,next_attempt_at,created_at);
CREATE INDEX workflow_notifications_inbox_idx
    ON workflow_notifications(tenant_id,organisation_id,recipient,created_at DESC)
    WHERE channel='in_app';

CREATE OR REPLACE FUNCTION prevent_workflow_history_mutation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'workflow history is append-only';
END;
$$;

CREATE TRIGGER workflow_history_append_only
    BEFORE UPDATE OR DELETE ON workflow_history
    FOR EACH ROW EXECUTE FUNCTION prevent_workflow_history_mutation();

CREATE TRIGGER workflow_configuration_history_append_only
    BEFORE UPDATE OR DELETE ON workflow_configuration_history
    FOR EACH ROW EXECUTE FUNCTION prevent_workflow_history_mutation();

CREATE OR REPLACE FUNCTION enqueue_privacy_workflow_domain_event()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    new_row JSONB := to_jsonb(NEW);
    old_row JSONB := '{}'::jsonb;
    event_name TEXT := TG_ARGV[0];
    entity_type TEXT := TG_ARGV[1];
    value_field TEXT := TG_ARGV[2];
    entity_id UUID;
    payload JSONB;
    key_suffix TEXT;
    actor_subject TEXT;
BEGIN
    IF TG_OP='UPDATE' THEN
        old_row := to_jsonb(OLD);
        IF value_field='status' AND new_row->>'status' IS NOT DISTINCT FROM old_row->>'status' THEN
            RETURN NEW;
        END IF;
    END IF;

    entity_id := (new_row->>'id')::UUID;
    IF value_field='event_type' THEN
        event_name := event_name || '.' || (new_row->>'event_type');
    END IF;
    payload := jsonb_build_object(
        'entity_id',entity_id::TEXT,
        'entity_type',entity_type
    );
    IF new_row ? 'status' THEN
        payload := payload || jsonb_build_object('status',new_row->>'status');
    END IF;
    IF new_row ? 'event_type' THEN
        payload := payload || jsonb_build_object('event_type',new_row->>'event_type');
    END IF;
    IF new_row ? 'severity' THEN
        payload := payload || jsonb_build_object('severity',new_row->>'severity');
    END IF;
    IF new_row ? 'risk_level' THEN
        payload := payload || jsonb_build_object('risk_level',new_row->>'risk_level');
    END IF;
    key_suffix := COALESCE(old_row->>'status','') || ':' ||
        COALESCE(new_row->>'status',new_row->>value_field,'') || ':' || txid_current()::TEXT;
    actor_subject := COALESCE(NULLIF(new_row->>'updated_by',''),
        NULLIF(new_row->>'actor_subject',''),NULLIF(new_row->>'reviewed_by',''),
        NULLIF(new_row->>'created_by',''),'workflow-engine');

    INSERT INTO workflow_event_outbox
        (id,tenant_id,organisation_id,event_type,source_table,created_by,source_event_id,
         payload,idempotency_key)
    VALUES
        (gen_random_uuid(),(new_row->>'tenant_id')::UUID,(new_row->>'organisation_id')::UUID,
         event_name,TG_TABLE_NAME,actor_subject,entity_id,payload,
         'db:' || TG_TABLE_NAME || ':' || entity_id::TEXT || ':' || key_suffix)
    ON CONFLICT (tenant_id,idempotency_key) DO NOTHING;
    RETURN NEW;
END;
$$;

CREATE TRIGGER workflow_consent_event_insert
    AFTER INSERT ON privacy_consent_events
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('consent','consent','event_type');

CREATE TRIGGER workflow_deletion_request_insert
    AFTER INSERT ON deletion_requests
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('deletion.request_status_changed','deletion_request','status');
CREATE TRIGGER workflow_deletion_request_status
    AFTER UPDATE OF status ON deletion_requests
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('deletion.request_status_changed','deletion_request','status');

CREATE TRIGGER workflow_rights_request_insert
    AFTER INSERT ON individual_rights_requests
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('rights.request_status_changed','rights_request','status');
CREATE TRIGGER workflow_rights_request_status
    AFTER UPDATE OF status ON individual_rights_requests
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('rights.request_status_changed','rights_request','status');

CREATE TRIGGER workflow_incident_insert
    AFTER INSERT ON security_incidents
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('incident.status_changed','incident','status');
CREATE TRIGGER workflow_incident_status
    AFTER UPDATE OF status ON security_incidents
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('incident.status_changed','incident','status');

CREATE TRIGGER workflow_vendor_insert
    AFTER INSERT ON vendors
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('vendor.status_changed','vendor','status');
CREATE TRIGGER workflow_vendor_status
    AFTER UPDATE OF status ON vendors
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('vendor.status_changed','vendor','status');

CREATE TRIGGER workflow_vendor_assessment_insert
    AFTER INSERT ON vendor_assessments
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('vendor.assessment_status_changed','vendor_assessment','status');
CREATE TRIGGER workflow_vendor_assessment_status
    AFTER UPDATE OF status ON vendor_assessments
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('vendor.assessment_status_changed','vendor_assessment','status');

CREATE TRIGGER workflow_audit_project_insert
    AFTER INSERT ON audit_projects
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('audit.project_status_changed','audit_project','status');
CREATE TRIGGER workflow_audit_project_status
    AFTER UPDATE OF status ON audit_projects
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('audit.project_status_changed','audit_project','status');

CREATE TRIGGER workflow_audit_finding_insert
    AFTER INSERT ON audit_findings
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('audit.finding_status_changed','audit_finding','status');
CREATE TRIGGER workflow_audit_finding_status
    AFTER UPDATE OF status ON audit_findings
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('audit.finding_status_changed','audit_finding','status');

CREATE TRIGGER workflow_audit_action_insert
    AFTER INSERT ON audit_corrective_actions
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('audit.corrective_action_status_changed','audit_corrective_action','status');
CREATE TRIGGER workflow_audit_action_status
    AFTER UPDATE OF status ON audit_corrective_actions
    FOR EACH ROW EXECUTE FUNCTION enqueue_privacy_workflow_domain_event('audit.corrective_action_status_changed','audit_corrective_action','status');

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'workflow_definitions','workflow_notification_templates','workflow_event_outbox',
        'workflow_configuration_history','workflow_runs','workflow_tasks',
        'workflow_history','workflow_notifications'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',table_name);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',table_name);
        EXECUTE format(
            'CREATE POLICY %I ON %I USING (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting(''app.tenant_id'',true),'''')::uuid)',
            'tenant_isolation_' || table_name,table_name
        );
    END LOOP;
END $$;
