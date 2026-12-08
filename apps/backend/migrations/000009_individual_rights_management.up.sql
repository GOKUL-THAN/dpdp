CREATE TABLE individual_rights_rules (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    right_code TEXT NOT NULL CHECK (right_code IN (
        'access','correction','rectification','completion','erasure','portability',
        'restriction','objection','consent_withdrawal','grievance','nomination','opt_out'
    )),
    display_name TEXT NOT NULL,
    legal_citation TEXT NOT NULL,
    official_source_url TEXT NOT NULL CHECK (official_source_url LIKE 'https://%'),
    version INTEGER NOT NULL CHECK (version > 0),
    deadline_amount INTEGER NOT NULL CHECK (deadline_amount BETWEEN 1 AND 10000),
    deadline_unit TEXT NOT NULL CHECK (deadline_unit IN ('calendar_days','calendar_months','business_days')),
    deadline_starts TEXT NOT NULL CHECK (deadline_starts IN ('received','identity_verified')),
    deadline_start_day TEXT NOT NULL CHECK (deadline_start_day IN ('include','exclude')),
    deadline_timezone TEXT NOT NULL CHECK (length(deadline_timezone) BETWEEN 1 AND 100),
    excluded_weekdays SMALLINT[] NOT NULL DEFAULT '{}',
    holiday_dates DATE[] NOT NULL DEFAULT '{}',
    applicability TEXT NOT NULL DEFAULT '',
    exemption_codes TEXT[] NOT NULL DEFAULT '{}',
    effective_from DATE NOT NULL,
    effective_to DATE,
    review_status TEXT NOT NULL DEFAULT 'draft' CHECK (review_status IN ('draft','approved','rejected')),
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT false,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, jurisdiction_code, right_code, version),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    CHECK (deadline_unit <> 'business_days' OR cardinality(excluded_weekdays) BETWEEN 1 AND 6),
    CHECK (excluded_weekdays <@ ARRAY[0,1,2,3,4,5,6]::SMALLINT[]),
    CHECK (NOT active OR (review_status='approved' AND reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL)),
    CHECK (review_status <> 'approved' OR (reviewed_by IS NOT NULL AND reviewed_at IS NOT NULL AND reviewed_by <> created_by))
);

CREATE INDEX idx_individual_rights_rules_effective
    ON individual_rights_rules(tenant_id, organisation_id, jurisdiction_code, right_code, active, effective_from DESC);

CREATE TABLE individual_rights_rule_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    rule_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected')),
    reviewer_subject TEXT NOT NULL,
    comments TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, rule_id)
        REFERENCES individual_rights_rules(tenant_id, organisation_id, id)
);

CREATE TABLE individual_rights_requests (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    right_rule_id UUID NOT NULL,
    request_reference UUID NOT NULL,
    tracking_token_hash TEXT NOT NULL CHECK (tracking_token_hash ~ '^[a-f0-9]{64}$'),
    right_code TEXT NOT NULL,
    jurisdiction_code TEXT NOT NULL CHECK (jurisdiction_code ~ '^[A-Z]{2}(-[A-Z0-9]{2,12})?$'),
    jurisdiction_basis TEXT NOT NULL,
    requester_name TEXT NOT NULL,
    requester_email TEXT NOT NULL,
    subject_reference TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'submitted' CHECK (status IN (
        'submitted','verified','in_progress','awaiting_department','awaiting_individual',
        'awaiting_approval','escalated','resolved','rejected','withdrawn'
    )),
    identity_status TEXT NOT NULL DEFAULT 'pending' CHECK (identity_status IN ('pending','verified','failed')),
    identity_verified_at TIMESTAMPTZ,
    deadline_at TIMESTAMPTZ,
    deadline_starts TEXT NOT NULL CHECK (deadline_starts IN ('received','identity_verified')),
    deadline_timezone TEXT NOT NULL CHECK (length(deadline_timezone) BETWEEN 1 AND 100),
    assigned_department TEXT NOT NULL DEFAULT '',
    assigned_to TEXT NOT NULL DEFAULT '',
    approval_status TEXT NOT NULL DEFAULT 'not_requested' CHECK (approval_status IN ('not_requested','pending','approved','rejected')),
    resolution TEXT NOT NULL DEFAULT '',
    exemption_code TEXT NOT NULL DEFAULT '',
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, right_rule_id)
        REFERENCES individual_rights_rules(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, request_reference),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK ((identity_status='verified') = (identity_verified_at IS NOT NULL)),
    CHECK (deadline_starts <> 'received' OR deadline_at IS NOT NULL),
    CHECK (identity_status <> 'verified' OR deadline_at IS NOT NULL)
);

CREATE INDEX idx_individual_rights_queue
    ON individual_rights_requests(tenant_id, organisation_id, status, deadline_at);
CREATE INDEX idx_individual_rights_subject
    ON individual_rights_requests(tenant_id, organisation_id, subject_reference, received_at DESC);

CREATE TABLE individual_rights_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    action TEXT NOT NULL,
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES individual_rights_requests(tenant_id, organisation_id, id)
);

CREATE INDEX idx_individual_rights_events_history
    ON individual_rights_events(tenant_id, organisation_id, request_id, created_at, id);

CREATE TABLE individual_rights_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    evidence_type TEXT NOT NULL,
    description TEXT NOT NULL,
    external_reference TEXT NOT NULL,
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES individual_rights_requests(tenant_id, organisation_id, id)
);

CREATE TABLE individual_rights_notifications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    request_id UUID NOT NULL,
    message TEXT NOT NULL,
    channel TEXT NOT NULL DEFAULT 'portal' CHECK (channel='portal'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, request_id)
        REFERENCES individual_rights_requests(tenant_id, organisation_id, id)
);

CREATE OR REPLACE FUNCTION protect_individual_rights_rule() RETURNS trigger AS $$
BEGIN
    IF OLD.review_status <> 'draft' AND (
        NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
        NEW.jurisdiction_code IS DISTINCT FROM OLD.jurisdiction_code OR
        NEW.right_code IS DISTINCT FROM OLD.right_code OR
        NEW.display_name IS DISTINCT FROM OLD.display_name OR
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
        NEW.applicability IS DISTINCT FROM OLD.applicability OR
        NEW.exemption_codes IS DISTINCT FROM OLD.exemption_codes OR
        NEW.effective_from IS DISTINCT FROM OLD.effective_from OR
        NEW.effective_to IS DISTINCT FROM OLD.effective_to
    ) THEN
        RAISE EXCEPTION 'reviewed individual rights rules are immutable; create a new version';
    END IF;
    IF OLD.review_status <> 'draft' AND NEW.review_status IS DISTINCT FROM OLD.review_status THEN
        RAISE EXCEPTION 'reviewed individual rights rules cannot be re-reviewed';
    END IF;
    IF NEW.active AND (NEW.review_status <> 'approved' OR NEW.reviewed_by IS NULL) THEN
        RAISE EXCEPTION 'only independently approved individual rights rules may be activated';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_individual_rights_evidence_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'individual rights evidence and audit records are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER individual_rights_rule_guard
    BEFORE UPDATE ON individual_rights_rules
    FOR EACH ROW EXECUTE FUNCTION protect_individual_rights_rule();
CREATE TRIGGER individual_rights_rule_reviews_immutable
    BEFORE UPDATE OR DELETE ON individual_rights_rule_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_individual_rights_evidence_mutation();
CREATE TRIGGER individual_rights_events_immutable
    BEFORE UPDATE OR DELETE ON individual_rights_events
    FOR EACH ROW EXECUTE FUNCTION reject_individual_rights_evidence_mutation();
CREATE TRIGGER individual_rights_evidence_immutable
    BEFORE UPDATE OR DELETE ON individual_rights_evidence
    FOR EACH ROW EXECUTE FUNCTION reject_individual_rights_evidence_mutation();
CREATE TRIGGER individual_rights_notifications_immutable
    BEFORE UPDATE OR DELETE ON individual_rights_notifications
    FOR EACH ROW EXECUTE FUNCTION reject_individual_rights_evidence_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'individual_rights_rules',
        'individual_rights_rule_reviews',
        'individual_rights_requests',
        'individual_rights_events',
        'individual_rights_evidence',
        'individual_rights_notifications'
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
