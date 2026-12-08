CREATE TABLE grievance_timeline_rules (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    category TEXT NOT NULL CHECK (category IN (
        'data_access','data_correction','data_erasure','privacy_notice','consent',
        'marketing','data_sharing','security','children_privacy','other'
    )),
    source_type TEXT NOT NULL CHECK (source_type IN ('law','policy')),
    source_reference TEXT NOT NULL CHECK (length(trim(source_reference)) BETWEEN 1 AND 500),
    legal_citation TEXT NOT NULL DEFAULT '',
    official_source_url TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL CHECK (version > 0),
    deadline_amount INTEGER NOT NULL CHECK (deadline_amount BETWEEN 1 AND 10000),
    deadline_unit TEXT NOT NULL CHECK (deadline_unit IN ('calendar_days','calendar_months','business_days')),
    deadline_starts TEXT NOT NULL CHECK (deadline_starts IN ('received','triaged')),
    deadline_start_day TEXT NOT NULL CHECK (deadline_start_day IN ('include','exclude')),
    deadline_timezone TEXT NOT NULL CHECK (length(trim(deadline_timezone)) BETWEEN 1 AND 100),
    excluded_weekdays SMALLINT[] NOT NULL DEFAULT '{}',
    holiday_dates DATE[] NOT NULL DEFAULT '{}',
    escalation_lead_hours INTEGER NOT NULL DEFAULT 0 CHECK (escalation_lead_hours BETWEEN 0 AND 8760),
    escalation_target TEXT NOT NULL DEFAULT '' CHECK (length(trim(escalation_target)) <= 200),
    effective_from DATE NOT NULL,
    effective_to DATE,
    review_status TEXT NOT NULL DEFAULT 'draft' CHECK (review_status IN ('draft','approved','rejected')),
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT false,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,jurisdiction_code,category,version),
    UNIQUE (tenant_id,organisation_id,id,jurisdiction_code,category,version),
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    CHECK (source_type<>'law' OR (
        length(trim(legal_citation))>0 AND official_source_url LIKE 'https://%'
    )),
    CHECK (official_source_url='' OR official_source_url LIKE 'https://%'),
    CHECK (deadline_unit<>'business_days' OR cardinality(excluded_weekdays) BETWEEN 1 AND 6),
    CHECK (excluded_weekdays <@ ARRAY[0,1,2,3,4,5,6]::SMALLINT[]),
    CHECK ((escalation_lead_hours=0)=(length(trim(escalation_target))=0)),
    CHECK ((reviewed_by IS NULL)=(reviewed_at IS NULL)),
    CHECK ((review_status='draft')=(reviewed_by IS NULL)),
    CHECK (reviewed_by IS NULL OR reviewed_by<>created_by),
    CHECK (NOT active OR (review_status='approved' AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL))
);
CREATE INDEX idx_grievance_timeline_rules_effective
    ON grievance_timeline_rules(tenant_id,organisation_id,jurisdiction_code,category,active,effective_from DESC);

CREATE TABLE grievance_timeline_rule_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    rule_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 10 AND 2000),
    reviewer_subject TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,rule_id)
        REFERENCES grievance_timeline_rules(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);

CREATE TABLE privacy_complaints (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    reference UUID NOT NULL,
    source TEXT NOT NULL CHECK (source IN ('public_portal','staff')),
    tracking_token_hash TEXT CHECK (tracking_token_hash IS NULL OR tracking_token_hash ~ '^[a-f0-9]{64}$'),
    category TEXT NOT NULL CHECK (category IN (
        'data_access','data_correction','data_erasure','privacy_notice','consent',
        'marketing','data_sharing','security','children_privacy','other'
    )),
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    jurisdiction_basis TEXT NOT NULL CHECK (length(trim(jurisdiction_basis)) BETWEEN 1 AND 2000),
    timeline_rule_id UUID NOT NULL,
    timeline_rule_version INTEGER NOT NULL CHECK (timeline_rule_version > 0),
    reporter_name TEXT NOT NULL CHECK (length(trim(reporter_name)) BETWEEN 1 AND 200),
    reporter_email TEXT NOT NULL CHECK (length(trim(reporter_email)) BETWEEN 3 AND 254),
    subject_reference TEXT NOT NULL DEFAULT '' CHECK (length(subject_reference) <= 500),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 20000),
    status TEXT NOT NULL DEFAULT 'received' CHECK (status IN (
        'received','triaged','investigating','awaiting_complainant','escalated',
        'resolution_pending_review','resolved','withdrawn'
    )),
    assigned_department TEXT NOT NULL DEFAULT '',
    assigned_officer TEXT NOT NULL DEFAULT '',
    deadline_at TIMESTAMPTZ,
    escalation_due_at TIMESTAMPTZ,
    escalation_level INTEGER NOT NULL DEFAULT 0 CHECK (escalation_level BETWEEN 0 AND 5),
    escalation_target TEXT NOT NULL DEFAULT '',
    resolution TEXT NOT NULL DEFAULT '',
    resolution_proposed_by TEXT,
    resolved_by TEXT,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    triaged_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    FOREIGN KEY (tenant_id,organisation_id,timeline_rule_id,jurisdiction_code,category,timeline_rule_version)
        REFERENCES grievance_timeline_rules(tenant_id,organisation_id,id,jurisdiction_code,category,version),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,reference),
    CHECK ((source='public_portal')=(tracking_token_hash IS NOT NULL)),
    CHECK ((status='resolved')=(resolved_by IS NOT NULL AND resolved_at IS NOT NULL)),
    CHECK (status<>'resolution_pending_review' OR (
        length(trim(resolution))>=10 AND resolution_proposed_by IS NOT NULL
    )),
    CHECK (status<>'escalated' OR (escalation_level>0 AND length(trim(escalation_target))>0))
);
CREATE INDEX idx_privacy_complaints_queue
    ON privacy_complaints(tenant_id,organisation_id,status,deadline_at,received_at DESC);
CREATE INDEX idx_privacy_complaints_assignee
    ON privacy_complaints(tenant_id,organisation_id,assigned_officer,status,deadline_at);
CREATE INDEX idx_privacy_complaints_category
    ON privacy_complaints(tenant_id,organisation_id,jurisdiction_code,category,received_at DESC);

CREATE TABLE grievance_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    complaint_id UUID NOT NULL,
    action TEXT NOT NULL,
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,complaint_id)
        REFERENCES privacy_complaints(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_grievance_events_history
    ON grievance_events(tenant_id,organisation_id,complaint_id,created_at,id);

CREATE TABLE grievance_communications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    complaint_id UUID NOT NULL,
    direction TEXT NOT NULL CHECK (direction IN ('inbound','outbound')),
    channel TEXT NOT NULL CHECK (channel IN ('portal','email','phone','letter','other')),
    subject TEXT NOT NULL DEFAULT '' CHECK (length(subject)<=300),
    message TEXT NOT NULL CHECK (length(trim(message)) BETWEEN 1 AND 10000),
    visibility TEXT NOT NULL CHECK (visibility IN ('public','internal')),
    external_reference TEXT NOT NULL DEFAULT '' CHECK (length(external_reference)<=500),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,complaint_id)
        REFERENCES privacy_complaints(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (visibility<>'public' OR direction='outbound')
);
CREATE INDEX idx_grievance_communications_history
    ON grievance_communications(tenant_id,organisation_id,complaint_id,created_at,id);

CREATE TABLE grievance_documents (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    complaint_id UUID NOT NULL,
    storage_key UUID NOT NULL UNIQUE,
    file_name TEXT NOT NULL CHECK (length(trim(file_name)) BETWEEN 1 AND 255),
    content_type TEXT NOT NULL CHECK (content_type IN ('application/pdf','text/plain','image/png','image/jpeg')),
    content_hash TEXT NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    size_bytes BIGINT NOT NULL CHECK (size_bytes BETWEEN 1 AND 10485760),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,complaint_id)
        REFERENCES privacy_complaints(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_grievance_documents_case
    ON grievance_documents(tenant_id,organisation_id,complaint_id,created_at,id);

CREATE TABLE grievance_regulatory_escalations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    complaint_id UUID NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    authority_name TEXT NOT NULL CHECK (length(trim(authority_name)) BETWEEN 1 AND 300),
    source_type TEXT NOT NULL CHECK (source_type IN ('law','policy')),
    source_reference TEXT NOT NULL CHECK (length(trim(source_reference)) BETWEEN 1 AND 500),
    legal_citation TEXT NOT NULL DEFAULT '',
    official_source_url TEXT NOT NULL DEFAULT '',
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 10 AND 4000),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN (
        'pending_review','approved','rejected','sent','acknowledged','closed'
    )),
    external_reference TEXT NOT NULL DEFAULT '' CHECK (length(external_reference)<=500),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    sent_by TEXT,
    sent_at TIMESTAMPTZ,
    acknowledged_at TIMESTAMPTZ,
    close_rationale TEXT,
    closed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,complaint_id)
        REFERENCES privacy_complaints(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (source_type<>'law' OR (
        length(trim(legal_citation))>0 AND official_source_url LIKE 'https://%'
    )),
    CHECK (official_source_url='' OR official_source_url LIKE 'https://%'),
    CHECK ((reviewed_by IS NULL) = (review_rationale IS NULL)),
    CHECK ((reviewed_by IS NULL) = (status='pending_review')),
    CHECK (reviewed_by IS NULL OR reviewed_by<>created_by),
    CHECK ((sent_by IS NULL) = (sent_at IS NULL)),
    CHECK ((status IN ('sent','acknowledged','closed') AND sent_at IS NOT NULL) OR
        (status NOT IN ('sent','acknowledged','closed'))),
    CHECK ((status IN ('acknowledged','closed') AND acknowledged_at IS NOT NULL) OR
        (status NOT IN ('acknowledged','closed'))),
    CHECK ((status='closed') = (closed_at IS NOT NULL AND close_rationale IS NOT NULL)),
    CHECK (close_rationale IS NULL OR length(trim(close_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_grievance_regulatory_escalations
    ON grievance_regulatory_escalations(tenant_id,organisation_id,complaint_id,status,created_at DESC);

CREATE OR REPLACE FUNCTION reject_grievance_append_only_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'grievance timeline reviews, communications, documents and events are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_grievance_timeline_rule() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'grievance timeline rules are retained';
    END IF;
    IF OLD.review_status<>'draft' AND (
        NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
        NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
        NEW.category IS DISTINCT FROM OLD.category OR NEW.source_type IS DISTINCT FROM OLD.source_type OR
        NEW.source_reference IS DISTINCT FROM OLD.source_reference OR
        NEW.legal_citation IS DISTINCT FROM OLD.legal_citation OR
        NEW.official_source_url IS DISTINCT FROM OLD.official_source_url OR
        NEW.version IS DISTINCT FROM OLD.version OR
        NEW.deadline_amount IS DISTINCT FROM OLD.deadline_amount OR
        NEW.deadline_unit IS DISTINCT FROM OLD.deadline_unit OR
        NEW.deadline_starts IS DISTINCT FROM OLD.deadline_starts OR
        NEW.deadline_start_day IS DISTINCT FROM OLD.deadline_start_day OR
        NEW.deadline_timezone IS DISTINCT FROM OLD.deadline_timezone OR
        NEW.excluded_weekdays IS DISTINCT FROM OLD.excluded_weekdays OR
        NEW.holiday_dates IS DISTINCT FROM OLD.holiday_dates OR
        NEW.escalation_lead_hours IS DISTINCT FROM OLD.escalation_lead_hours OR
        NEW.escalation_target IS DISTINCT FROM OLD.escalation_target OR
        NEW.effective_from IS DISTINCT FROM OLD.effective_from OR
        NEW.effective_to IS DISTINCT FROM OLD.effective_to OR
        NEW.review_status IS DISTINCT FROM OLD.review_status OR
        NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by OR
        NEW.reviewed_at IS DISTINCT FROM OLD.reviewed_at
    ) THEN
        RAISE EXCEPTION 'reviewed grievance timeline rules are immutable; create a new version';
    END IF;
    IF OLD.review_status='draft' AND NEW.review_status='draft' AND
       (NEW.reviewed_by IS NOT NULL OR NEW.reviewed_at IS NOT NULL) THEN
        RAISE EXCEPTION 'grievance rule review metadata is set only by an independent review';
    END IF;
    IF OLD.review_status='draft' AND NEW.review_status<>'draft' AND (
       NEW.review_status NOT IN ('approved','rejected') OR NEW.reviewed_by IS NULL OR
       NEW.reviewed_by=OLD.created_by OR NEW.reviewed_at IS NULL
    ) THEN
        RAISE EXCEPTION 'grievance rule review requires an independent decision';
    END IF;
    IF NEW.active AND (NEW.review_status<>'approved' OR NEW.reviewed_by IS NULL) THEN
        RAISE EXCEPTION 'only independently approved grievance rules may be activated';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_privacy_complaint() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'privacy complaints are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.reference IS DISTINCT FROM OLD.reference OR NEW.source IS DISTINCT FROM OLD.source OR
       NEW.tracking_token_hash IS DISTINCT FROM OLD.tracking_token_hash OR
       NEW.reporter_name IS DISTINCT FROM OLD.reporter_name OR
       NEW.reporter_email IS DISTINCT FROM OLD.reporter_email OR
       NEW.subject_reference IS DISTINCT FROM OLD.subject_reference OR
       NEW.description IS DISTINCT FROM OLD.description OR
       NEW.received_at IS DISTINCT FROM OLD.received_at OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'complaint identity and intake details are immutable';
    END IF;
    IF OLD.status='withdrawn' OR (OLD.status='resolved' AND NEW.status<>'investigating') THEN
        RAISE EXCEPTION 'terminal complaint cannot be changed';
    END IF;
    IF NEW.status IS DISTINCT FROM OLD.status AND NOT (
        (OLD.status='received' AND NEW.status IN ('triaged','withdrawn')) OR
        (OLD.status='triaged' AND NEW.status IN ('investigating','escalated','withdrawn')) OR
        (OLD.status='investigating' AND NEW.status IN (
            'awaiting_complainant','escalated','resolution_pending_review','withdrawn'
        )) OR
        (OLD.status='awaiting_complainant' AND NEW.status IN ('investigating','escalated','withdrawn')) OR
        (OLD.status='escalated' AND NEW.status IN (
            'investigating','awaiting_complainant','resolution_pending_review','withdrawn'
        )) OR
        (OLD.status='resolution_pending_review' AND NEW.status IN ('investigating','resolved','withdrawn')) OR
        (OLD.status='resolved' AND NEW.status='investigating')
    ) THEN
        RAISE EXCEPTION 'invalid privacy complaint state transition';
    END IF;
    IF NEW.status='resolved' AND (
        NEW.resolution_proposed_by IS NULL OR NEW.resolved_by IS NULL OR
        NEW.resolved_by=NEW.resolution_proposed_by OR NEW.resolved_at IS NULL
    ) THEN
        RAISE EXCEPTION 'complaint resolution requires an independent reviewer';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_grievance_regulatory_escalation() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'regulatory escalation records are retained';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.complaint_id IS DISTINCT FROM OLD.complaint_id OR
       NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
       NEW.authority_name IS DISTINCT FROM OLD.authority_name OR
       NEW.source_type IS DISTINCT FROM OLD.source_type OR
       NEW.source_reference IS DISTINCT FROM OLD.source_reference OR
       NEW.legal_citation IS DISTINCT FROM OLD.legal_citation OR
       NEW.official_source_url IS DISTINCT FROM OLD.official_source_url OR
       NEW.rationale IS DISTINCT FROM OLD.rationale OR NEW.created_by IS DISTINCT FROM OLD.created_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'regulatory escalation details are immutable';
    END IF;
    IF NOT (
        (OLD.status='pending_review' AND NEW.status IN ('approved','rejected')) OR
        (OLD.status='approved' AND NEW.status='sent') OR
        (OLD.status='sent' AND NEW.status='acknowledged') OR
        (OLD.status='acknowledged' AND NEW.status='closed')
    ) THEN
        RAISE EXCEPTION 'invalid regulatory escalation transition';
    END IF;
    IF OLD.status='pending_review' AND (
        NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
        NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10
    ) THEN
        RAISE EXCEPTION 'regulatory escalation review requires an independent decision and rationale';
    END IF;
    IF OLD.status='approved' AND (
        NEW.sent_by IS NULL OR NEW.sent_at IS NULL OR length(trim(NEW.external_reference))=0
    ) THEN
        RAISE EXCEPTION 'regulatory escalation sent status requires delivery evidence';
    END IF;
    IF OLD.status='sent' AND NEW.acknowledged_at IS NULL THEN
        RAISE EXCEPTION 'regulatory escalation acknowledgment requires a timestamp';
    END IF;
    IF NEW.status='closed' AND (NEW.close_rationale IS NULL OR length(trim(NEW.close_rationale))<10) THEN
        RAISE EXCEPTION 'regulatory escalation closure requires a rationale';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER grievance_timeline_rule_guard
    BEFORE UPDATE OR DELETE ON grievance_timeline_rules
    FOR EACH ROW EXECUTE FUNCTION protect_grievance_timeline_rule();
CREATE TRIGGER grievance_timeline_rule_reviews_immutable
    BEFORE UPDATE OR DELETE ON grievance_timeline_rule_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_grievance_append_only_mutation();
CREATE TRIGGER privacy_complaint_guard
    BEFORE UPDATE OR DELETE ON privacy_complaints
    FOR EACH ROW EXECUTE FUNCTION protect_privacy_complaint();
CREATE TRIGGER grievance_events_immutable
    BEFORE UPDATE OR DELETE ON grievance_events
    FOR EACH ROW EXECUTE FUNCTION reject_grievance_append_only_mutation();
CREATE TRIGGER grievance_communications_immutable
    BEFORE UPDATE OR DELETE ON grievance_communications
    FOR EACH ROW EXECUTE FUNCTION reject_grievance_append_only_mutation();
CREATE TRIGGER grievance_documents_immutable
    BEFORE UPDATE OR DELETE ON grievance_documents
    FOR EACH ROW EXECUTE FUNCTION reject_grievance_append_only_mutation();
CREATE TRIGGER grievance_regulatory_escalation_guard
    BEFORE UPDATE OR DELETE ON grievance_regulatory_escalations
    FOR EACH ROW EXECUTE FUNCTION protect_grievance_regulatory_escalation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'grievance_timeline_rules','grievance_timeline_rule_reviews','privacy_complaints',
        'grievance_events','grievance_communications','grievance_documents',
        'grievance_regulatory_escalations'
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
