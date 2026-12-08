CREATE TABLE security_incidents (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    reference UUID NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL,
    source TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN (
        'open','investigating','contained','resolved','closed','false_positive'
    )),
    severity TEXT NOT NULL DEFAULT 'unassessed' CHECK (severity IN (
        'unassessed','low','moderate','high','critical'
    )),
    reportability TEXT NOT NULL DEFAULT 'unassessed' CHECK (reportability IN (
        'unassessed','reportable','not_reportable'
    )),
    risk_level TEXT NOT NULL DEFAULT 'unassessed' CHECK (risk_level IN (
        'unassessed','unlikely','risk','high_risk'
    )),
    awareness_at TIMESTAMPTZ,
    assigned_department TEXT NOT NULL DEFAULT '',
    assigned_to TEXT NOT NULL DEFAULT '',
    root_cause TEXT NOT NULL DEFAULT '',
    remediation TEXT NOT NULL DEFAULT '',
    lessons_learned TEXT NOT NULL DEFAULT '',
    closed_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, reference),
    CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);

CREATE INDEX idx_security_incidents_queue
    ON security_incidents(tenant_id, organisation_id, status, updated_at DESC);
CREATE INDEX idx_security_incidents_due_assessment
    ON security_incidents(tenant_id, organisation_id, reportability, risk_level, awareness_at);

CREATE TABLE incident_alerts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    incident_id UUID,
    source TEXT NOT NULL,
    external_id TEXT NOT NULL,
    title TEXT NOT NULL,
    details TEXT NOT NULL DEFAULT '',
    payload_hash CHAR(64) NOT NULL CHECK (payload_hash ~ '^[a-f0-9]{64}$'),
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by TEXT NOT NULL,
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, incident_id)
        REFERENCES security_incidents(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, source, external_id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE INDEX idx_incident_alerts_unlinked
    ON incident_alerts(tenant_id, organisation_id, received_at DESC)
    WHERE incident_id IS NULL;

CREATE TABLE incident_targets (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    incident_id UUID NOT NULL,
    target_type TEXT NOT NULL CHECK (target_type IN ('system','data')),
    reference TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    data_categories TEXT[] NOT NULL DEFAULT '{}',
    estimated_count BIGINT CHECK (estimated_count IS NULL OR estimated_count >= 0),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, incident_id)
        REFERENCES security_incidents(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE INDEX idx_incident_targets_incident
    ON incident_targets(tenant_id, organisation_id, incident_id, target_type);

CREATE TABLE incident_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    incident_id UUID NOT NULL,
    event_type TEXT NOT NULL,
    actor_subject TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    FOREIGN KEY (tenant_id, organisation_id, incident_id)
        REFERENCES security_incidents(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE INDEX idx_incident_events_history
    ON incident_events(tenant_id, organisation_id, incident_id, occurred_at, recorded_at);

CREATE TABLE incident_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    incident_id UUID NOT NULL,
    evidence_type TEXT NOT NULL,
    description TEXT NOT NULL,
    external_reference TEXT NOT NULL,
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, incident_id)
        REFERENCES security_incidents(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE TABLE incident_notification_rules (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    recipient_class TEXT NOT NULL CHECK (recipient_class IN (
        'supervisory_authority','affected_individuals','controller','other_required_party'
    )),
    legal_citation TEXT NOT NULL,
    official_source_url TEXT NOT NULL CHECK (official_source_url LIKE 'https://%'),
    source_hash CHAR(64) NOT NULL CHECK (source_hash ~ '^[a-f0-9]{64}$'),
    version INTEGER NOT NULL CHECK (version > 0),
    trigger_event_type TEXT NOT NULL CHECK (trigger_event_type IN (
        'awareness_established','processor_awareness_established','breach_confirmed','initial_notification_sent'
    )),
    deadline_kind TEXT NOT NULL CHECK (deadline_kind IN ('without_delay','fixed')),
    deadline_amount INTEGER NOT NULL DEFAULT 0,
    deadline_unit TEXT NOT NULL DEFAULT '',
    effective_timezone TEXT NOT NULL CHECK (length(effective_timezone) BETWEEN 1 AND 100),
    applicability TEXT NOT NULL CHECK (applicability IN ('confirmed_breach','risk','high_risk')),
    exception_conditions TEXT NOT NULL DEFAULT '',
    extension_allowed BOOLEAN NOT NULL DEFAULT false,
    extension_terms TEXT NOT NULL DEFAULT '',
    effective_from DATE,
    effective_to DATE,
    review_status TEXT NOT NULL DEFAULT 'pending' CHECK (review_status IN ('pending','approved','rejected')),
    source_verified BOOLEAN NOT NULL DEFAULT false,
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT false,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    UNIQUE (tenant_id, organisation_id, jurisdiction_code, recipient_class, version),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (
        (deadline_kind = 'without_delay' AND deadline_amount = 0 AND deadline_unit = '') OR
        (deadline_kind = 'fixed' AND deadline_amount BETWEEN 1 AND 10000
            AND deadline_unit IN ('hours','calendar_days'))
    ),
    CHECK (extension_allowed = (length(extension_terms) > 0)),
    CHECK (NOT extension_allowed OR deadline_kind = 'fixed'),
    CHECK (effective_to IS NULL OR effective_from IS NULL OR effective_to >= effective_from),
    CHECK (NOT active OR (
        review_status = 'approved' AND source_verified AND reviewed_by IS NOT NULL
        AND reviewed_at IS NOT NULL AND effective_from IS NOT NULL
    )),
    CHECK (review_status <> 'approved' OR (
        source_verified AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL AND reviewed_by <> created_by
    ))
);

CREATE INDEX idx_incident_notification_rules_effective
    ON incident_notification_rules(tenant_id, organisation_id, jurisdiction_code, active, effective_from);

CREATE TABLE incident_notification_rule_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    rule_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected','activated','deactivated')),
    reviewer_subject TEXT NOT NULL,
    source_verified BOOLEAN NOT NULL,
    comments TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, rule_id)
        REFERENCES incident_notification_rules(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE TABLE incident_notification_obligations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    incident_id UUID NOT NULL,
    rule_id UUID NOT NULL,
    trigger_event_id UUID NOT NULL,
    trigger_at TIMESTAMPTZ NOT NULL,
    deadline_at TIMESTAMPTZ,
    extended_deadline_at TIMESTAMPTZ,
    extension_reference TEXT NOT NULL DEFAULT '',
    extension_evidence_hash CHAR(64),
    extension_approved_by TEXT,
    deadline_kind TEXT NOT NULL CHECK (deadline_kind IN ('without_delay','fixed')),
    extension_allowed BOOLEAN NOT NULL DEFAULT false,
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN (
        'pending_review','approved','sent','not_required'
    )),
    notification_draft TEXT NOT NULL,
    created_by TEXT NOT NULL,
    approved_by TEXT,
    sent_at TIMESTAMPTZ,
    sent_reference TEXT NOT NULL DEFAULT '',
    sent_evidence_hash CHAR(64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, incident_id)
        REFERENCES security_incidents(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, rule_id)
        REFERENCES incident_notification_rules(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, trigger_event_id)
        REFERENCES incident_events(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, incident_id, rule_id),
    CHECK ((status IN ('approved','sent') AND approved_by IS NOT NULL) OR status NOT IN ('approved','sent')),
    CHECK (status <> 'sent' OR (
        sent_at IS NOT NULL AND length(sent_reference) > 0 AND sent_evidence_hash IS NOT NULL
    )),
    CHECK (status <> 'not_required' OR (approved_by IS NOT NULL AND length(sent_reference) > 0)),
    CHECK (approved_by IS NULL OR approved_by <> created_by),
    CHECK ((extended_deadline_at IS NULL AND extension_reference = '' AND
        extension_evidence_hash IS NULL AND extension_approved_by IS NULL) OR
        (extended_deadline_at IS NOT NULL AND deadline_at IS NOT NULL AND
        extended_deadline_at > deadline_at AND length(extension_reference) > 0 AND
        extension_evidence_hash ~ '^[a-f0-9]{64}$' AND extension_approved_by IS NOT NULL))
);

CREATE INDEX idx_incident_obligations_due
    ON incident_notification_obligations(tenant_id, organisation_id, status, deadline_at);
CREATE INDEX idx_incident_obligations_incident
    ON incident_notification_obligations(tenant_id, organisation_id, incident_id, created_at);

CREATE OR REPLACE FUNCTION protect_incident_rule() RETURNS trigger AS $$
BEGIN
    IF OLD.review_status <> 'pending' AND (
        NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
        NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
        NEW.recipient_class IS DISTINCT FROM OLD.recipient_class OR
        NEW.legal_citation IS DISTINCT FROM OLD.legal_citation OR
        NEW.official_source_url IS DISTINCT FROM OLD.official_source_url OR
        NEW.source_hash IS DISTINCT FROM OLD.source_hash OR
        NEW.version IS DISTINCT FROM OLD.version OR
        NEW.trigger_event_type IS DISTINCT FROM OLD.trigger_event_type OR
        NEW.deadline_kind IS DISTINCT FROM OLD.deadline_kind OR
        NEW.deadline_amount IS DISTINCT FROM OLD.deadline_amount OR
        NEW.deadline_unit IS DISTINCT FROM OLD.deadline_unit OR
        NEW.effective_timezone IS DISTINCT FROM OLD.effective_timezone OR
        NEW.applicability IS DISTINCT FROM OLD.applicability OR
        NEW.exception_conditions IS DISTINCT FROM OLD.exception_conditions OR
        NEW.extension_allowed IS DISTINCT FROM OLD.extension_allowed OR
        NEW.extension_terms IS DISTINCT FROM OLD.extension_terms OR
        NEW.effective_from IS DISTINCT FROM OLD.effective_from OR
        NEW.effective_to IS DISTINCT FROM OLD.effective_to
    ) THEN
        RAISE EXCEPTION 'reviewed incident notification rules are immutable; create a new version';
    END IF;
    IF OLD.review_status <> 'pending' AND NEW.review_status IS DISTINCT FROM OLD.review_status THEN
        RAISE EXCEPTION 'reviewed incident notification rules cannot be re-reviewed';
    END IF;
    IF NEW.active AND (NEW.review_status <> 'approved' OR NOT NEW.source_verified OR
        NEW.reviewed_by IS NULL OR NEW.effective_from IS NULL) THEN
        RAISE EXCEPTION 'only source-verified, approved, effective-dated incident rules may be activated';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_incident_evidence_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'incident evidence and audit records are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER incident_notification_rule_guard
    BEFORE UPDATE ON incident_notification_rules
    FOR EACH ROW EXECUTE FUNCTION protect_incident_rule();
CREATE TRIGGER incident_notification_rule_reviews_immutable
    BEFORE UPDATE OR DELETE ON incident_notification_rule_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_incident_evidence_mutation();
CREATE TRIGGER incident_events_immutable
    BEFORE UPDATE OR DELETE ON incident_events
    FOR EACH ROW EXECUTE FUNCTION reject_incident_evidence_mutation();
CREATE TRIGGER incident_evidence_immutable
    BEFORE UPDATE OR DELETE ON incident_evidence
    FOR EACH ROW EXECUTE FUNCTION reject_incident_evidence_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'security_incidents',
        'incident_alerts',
        'incident_targets',
        'incident_events',
        'incident_evidence',
        'incident_notification_rules',
        'incident_notification_rule_reviews',
        'incident_notification_obligations'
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
