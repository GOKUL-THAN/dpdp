CREATE TABLE vendors (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 200),
    legal_name TEXT NOT NULL CHECK (length(trim(legal_name)) BETWEEN 1 AND 300),
    country_code CHAR(2) NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    region TEXT NOT NULL DEFAULT '',
    website TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL CHECK (role IN ('controller','processor','joint_controller','subprocessor')),
    service_description TEXT NOT NULL CHECK (length(trim(service_description)) BETWEEN 1 AND 4000),
    privacy_contact TEXT NOT NULL DEFAULT '',
    security_contact TEXT NOT NULL DEFAULT '',
    data_categories TEXT[] NOT NULL DEFAULT '{}',
    processing_jurisdictions TEXT[] NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (status NOT IN ('approved','rejected') OR reviewed_by IS NOT NULL)
);
CREATE INDEX idx_vendors_org_status ON vendors(tenant_id, organisation_id, status, name);

CREATE TABLE vendor_relationships (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    parent_vendor_id UUID NOT NULL,
    subprocessor_vendor_id UUID NOT NULL,
    service_description TEXT NOT NULL CHECK (length(trim(service_description)) BETWEEN 1 AND 4000),
    data_categories TEXT[] NOT NULL DEFAULT '{}',
    processing_jurisdictions TEXT[] NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, parent_vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, subprocessor_vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, parent_vendor_id, subprocessor_vendor_id),
    CHECK (parent_vendor_id <> subprocessor_vendor_id),
    CHECK (status NOT IN ('approved','rejected') OR reviewed_by IS NOT NULL)
);
CREATE INDEX idx_vendor_relationship_parent
    ON vendor_relationships(tenant_id, organisation_id, parent_vendor_id, status);

CREATE TABLE vendor_contracts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    contract_type TEXT NOT NULL CHECK (contract_type IN (
        'master_services','data_processing_agreement','security_addendum','transfer_addendum','other'
    )),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 300),
    contract_reference TEXT NOT NULL CHECK (length(trim(contract_reference)) BETWEEN 1 AND 500),
    document_reference TEXT NOT NULL CHECK (length(trim(document_reference)) BETWEEN 1 AND 1000),
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    effective_at DATE NOT NULL,
    expires_at DATE,
    auto_renewal BOOLEAN NOT NULL DEFAULT false,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (expires_at IS NULL OR expires_at >= effective_at),
    CHECK (status NOT IN ('approved','rejected') OR reviewed_by IS NOT NULL)
);
CREATE INDEX idx_vendor_contract_expiry
    ON vendor_contracts(tenant_id, organisation_id, expires_at)
    WHERE status='approved' AND expires_at IS NOT NULL;

CREATE TABLE vendor_assessments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    questionnaire_version TEXT NOT NULL DEFAULT '1',
    risk_profile JSONB NOT NULL CHECK (jsonb_typeof(risk_profile)='object'),
    questionnaire_answers JSONB NOT NULL CHECK (jsonb_typeof(questionnaire_answers)='array'),
    inherent_score INTEGER NOT NULL CHECK (inherent_score BETWEEN 0 AND 100),
    control_maturity INTEGER NOT NULL CHECK (control_maturity BETWEEN 0 AND 100),
    residual_score INTEGER NOT NULL CHECK (residual_score BETWEEN 0 AND 100),
    risk_level TEXT NOT NULL CHECK (risk_level IN ('low','moderate','high','critical')),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    reassessment_interval_days INTEGER NOT NULL CHECK (reassessment_interval_days BETWEEN 30 AND 365),
    next_reassessment_at TIMESTAMPTZ NOT NULL,
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (status NOT IN ('approved','rejected') OR reviewed_by IS NOT NULL)
);
CREATE INDEX idx_vendor_assessment_due
    ON vendor_assessments(tenant_id, organisation_id, next_reassessment_at)
    WHERE status='approved';
CREATE INDEX idx_vendor_assessment_history
    ON vendor_assessments(tenant_id, organisation_id, vendor_id, created_at DESC);

CREATE TABLE vendor_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    contract_id UUID,
    evidence_type TEXT NOT NULL CHECK (evidence_type IN (
        'certification','security_audit','questionnaire','privacy_assessment','insurance','other'
    )),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 300),
    reference TEXT NOT NULL CHECK (length(trim(reference)) BETWEEN 1 AND 1000),
    content_hash CHAR(64) NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    valid_from DATE,
    valid_until DATE,
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, contract_id)
        REFERENCES vendor_contracts(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (valid_until IS NULL OR valid_from IS NULL OR valid_until >= valid_from)
);
CREATE INDEX idx_vendor_evidence_validity
    ON vendor_evidence(tenant_id, organisation_id, vendor_id, valid_until);

CREATE TABLE vendor_access (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    system_name TEXT NOT NULL CHECK (length(trim(system_name)) BETWEEN 1 AND 300),
    principal TEXT NOT NULL CHECK (length(trim(principal)) BETWEEN 1 AND 300),
    access_scope TEXT NOT NULL CHECK (length(trim(access_scope)) BETWEEN 1 AND 2000),
    access_level TEXT NOT NULL CHECK (access_level IN ('read_only','standard','privileged','administrative')),
    ticket_reference TEXT NOT NULL CHECK (length(trim(ticket_reference)) BETWEEN 1 AND 500),
    expires_at TIMESTAMPTZ NOT NULL,
    last_used_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'pending_approval' CHECK (status IN (
        'pending_approval','active','rejected','revoked','expired'
    )),
    requested_by TEXT NOT NULL,
    reviewed_by TEXT,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (status NOT IN ('active','rejected','revoked','expired') OR reviewed_by IS NOT NULL),
    CHECK (status<>'revoked' OR revoked_at IS NOT NULL)
);
CREATE INDEX idx_vendor_access_active
    ON vendor_access(tenant_id, organisation_id, vendor_id, expires_at)
    WHERE status='active';

CREATE TABLE vendor_remediations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    assessment_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 300),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    severity TEXT NOT NULL CHECK (severity IN ('low','medium','high','critical')),
    owner_subject TEXT NOT NULL,
    due_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','in_progress','resolved','closed')),
    resolution_reference TEXT NOT NULL DEFAULT '',
    resolution_hash CHAR(64),
    created_by TEXT NOT NULL,
    verified_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, assessment_id)
        REFERENCES vendor_assessments(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    CHECK (resolution_hash IS NULL OR resolution_hash ~ '^[a-f0-9]{64}$'),
    CHECK (status NOT IN ('resolved','closed') OR (
        length(trim(resolution_reference)) > 0 AND resolution_hash IS NOT NULL
    )),
    CHECK (status <> 'closed' OR verified_by IS NOT NULL)
);
CREATE INDEX idx_vendor_remediation_due
    ON vendor_remediations(tenant_id, organisation_id, due_at, status);

CREATE TABLE vendor_data_asset_mappings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    asset_id UUID NOT NULL,
    relationship TEXT NOT NULL CHECK (length(trim(relationship)) BETWEEN 1 AND 300),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, vendor_id, asset_id, relationship)
);

CREATE TABLE vendor_processing_activity_mappings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    activity_asset_id UUID NOT NULL,
    relationship TEXT NOT NULL CHECK (length(trim(relationship)) BETWEEN 1 AND 300),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, activity_asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, vendor_id, notice_id, activity_asset_id, relationship)
);

CREATE TABLE vendor_transfer_mappings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    transfer_id UUID NOT NULL,
    relationship TEXT NOT NULL CHECK (length(trim(relationship)) BETWEEN 1 AND 300),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, transfer_id)
        REFERENCES transfer_cases(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, vendor_id, transfer_id, relationship)
);

CREATE TABLE vendor_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    resource_type TEXT NOT NULL CHECK (resource_type IN ('vendor','relationship','contract','assessment','access')),
    resource_id UUID NOT NULL,
    decision TEXT NOT NULL CHECK (decision IN ('approved','rejected','revoked')),
    reviewer_subject TEXT NOT NULL,
    rationale TEXT NOT NULL CHECK (length(trim(rationale)) BETWEEN 1 AND 4000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_vendor_reviews_resource
    ON vendor_reviews(tenant_id, organisation_id, resource_type, resource_id, created_at DESC);

CREATE TABLE vendor_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    vendor_id UUID NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id UUID,
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    actor TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(details)='object'),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, vendor_id)
        REFERENCES vendors(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, id)
);
CREATE INDEX idx_vendor_events_history
    ON vendor_events(tenant_id, organisation_id, vendor_id, occurred_at DESC, id);

CREATE OR REPLACE FUNCTION validate_vendor_review() RETURNS trigger AS $$
DECLARE
    resource_creator TEXT;
    resource_status TEXT;
    resource_vendor UUID;
BEGIN
    CASE NEW.resource_type
        WHEN 'vendor' THEN
            SELECT created_by,status,id INTO resource_creator,resource_status,resource_vendor
            FROM vendors WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.resource_id;
        WHEN 'relationship' THEN
            SELECT created_by,status,parent_vendor_id INTO resource_creator,resource_status,resource_vendor
            FROM vendor_relationships WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.resource_id;
        WHEN 'contract' THEN
            SELECT created_by,status,vendor_id INTO resource_creator,resource_status,resource_vendor
            FROM vendor_contracts WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.resource_id;
        WHEN 'assessment' THEN
            SELECT created_by,status,vendor_id INTO resource_creator,resource_status,resource_vendor
            FROM vendor_assessments WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.resource_id;
        WHEN 'access' THEN
            SELECT requested_by,status,vendor_id INTO resource_creator,resource_status,resource_vendor
            FROM vendor_access WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.resource_id;
    END CASE;
    IF resource_creator IS NULL OR resource_vendor IS DISTINCT FROM NEW.vendor_id THEN
        RAISE EXCEPTION 'vendor review target not found';
    END IF;
    IF NEW.reviewer_subject=resource_creator THEN
        RAISE EXCEPTION 'vendor review must be independent of creator';
    END IF;
    IF NEW.decision='revoked' THEN
        IF NEW.resource_type<>'access' OR resource_status<>'active' THEN
            RAISE EXCEPTION 'only active vendor access may be revoked';
        END IF;
    ELSIF resource_status NOT IN ('pending_review','pending_approval') THEN
        RAISE EXCEPTION 'vendor resource is not awaiting review';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_vendor_audit_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'vendor evidence, assessments, reviews, and events are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_vendor_assessment() RETURNS trigger AS $$
BEGIN
    IF NEW.id IS DISTINCT FROM OLD.id OR
       NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.vendor_id IS DISTINCT FROM OLD.vendor_id OR
       NEW.questionnaire_version IS DISTINCT FROM OLD.questionnaire_version OR
       NEW.risk_profile IS DISTINCT FROM OLD.risk_profile OR
       NEW.questionnaire_answers IS DISTINCT FROM OLD.questionnaire_answers OR
       NEW.inherent_score IS DISTINCT FROM OLD.inherent_score OR
       NEW.control_maturity IS DISTINCT FROM OLD.control_maturity OR
       NEW.residual_score IS DISTINCT FROM OLD.residual_score OR
       NEW.risk_level IS DISTINCT FROM OLD.risk_level OR
       NEW.reassessment_interval_days IS DISTINCT FROM OLD.reassessment_interval_days OR
       NEW.next_reassessment_at IS DISTINCT FROM OLD.next_reassessment_at OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') OR
       NEW.reviewed_by IS NULL OR NEW.reviewed_by IS NOT DISTINCT FROM OLD.reviewed_by
    THEN
        RAISE EXCEPTION 'vendor assessment contents are immutable; create a new reassessment';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_vendor_workflow_status() RETURNS trigger AS $$
DECLARE
    v_resource_type TEXT;
    v_review_decision TEXT;
    v_vendor_id UUID;
    review_found BOOLEAN;
BEGIN
    IF NEW.status IS NOT DISTINCT FROM OLD.status THEN
        RETURN NEW;
    END IF;
    IF TG_TABLE_NAME='vendor_contracts' AND NEW.status='pending_review'
       AND OLD.status IN ('draft','rejected') THEN
        RETURN NEW;
    END IF;
    CASE TG_TABLE_NAME
        WHEN 'vendors' THEN
            v_resource_type := 'vendor';
            v_vendor_id := NEW.id;
            IF OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') THEN
                RAISE EXCEPTION 'invalid vendor approval transition';
            END IF;
            v_review_decision := NEW.status;
        WHEN 'vendor_relationships' THEN
            v_resource_type := 'relationship';
            v_vendor_id := NEW.parent_vendor_id;
            IF OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') THEN
                RAISE EXCEPTION 'invalid subprocessor approval transition';
            END IF;
            v_review_decision := NEW.status;
        WHEN 'vendor_contracts' THEN
            v_resource_type := 'contract';
            v_vendor_id := NEW.vendor_id;
            IF OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') THEN
                RAISE EXCEPTION 'invalid vendor contract review transition';
            END IF;
            v_review_decision := NEW.status;
        WHEN 'vendor_assessments' THEN
            v_resource_type := 'assessment';
            v_vendor_id := NEW.vendor_id;
            IF OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') THEN
                RAISE EXCEPTION 'invalid vendor assessment review transition';
            END IF;
            v_review_decision := NEW.status;
        WHEN 'vendor_access' THEN
            v_resource_type := 'access';
            v_vendor_id := NEW.vendor_id;
            IF OLD.status='pending_approval' AND NEW.status IN ('active','rejected') THEN
                v_review_decision := CASE WHEN NEW.status='active' THEN 'approved' ELSE 'rejected' END;
            ELSIF OLD.status='active' AND NEW.status='revoked' THEN
                v_review_decision := 'revoked';
            ELSE
                RAISE EXCEPTION 'invalid vendor access transition';
            END IF;
    END CASE;
    SELECT EXISTS (
        SELECT 1 FROM vendor_reviews vr
        WHERE vr.tenant_id=NEW.tenant_id AND vr.organisation_id=NEW.organisation_id
          AND vr.vendor_id=v_vendor_id AND vr.resource_type=v_resource_type AND vr.resource_id=NEW.id
          AND vr.decision=v_review_decision AND vr.reviewer_subject=NEW.reviewed_by
    ) INTO review_found;
    IF NOT review_found OR NEW.reviewed_by IS NULL THEN
        RAISE EXCEPTION 'vendor workflow state requires an independent review record';
    END IF;
    IF TG_TABLE_NAME='vendor_access' AND NEW.status='revoked' AND NEW.revoked_at IS NULL THEN
        RAISE EXCEPTION 'revoked vendor access requires a revocation time';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION validate_vendor_initial_state() RETURNS trigger AS $$
DECLARE
    expected_status TEXT;
BEGIN
    CASE TG_TABLE_NAME
        WHEN 'vendors','vendor_relationships','vendor_assessments' THEN
            expected_status := 'pending_review';
        WHEN 'vendor_contracts' THEN
            expected_status := 'draft';
        WHEN 'vendor_access' THEN
            expected_status := 'pending_approval';
    END CASE;
    IF NEW.status IS DISTINCT FROM expected_status OR NEW.reviewed_by IS NOT NULL THEN
        RAISE EXCEPTION 'vendor workflow records must be created in their initial state';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_vendor_contract_terms() RETURNS trigger AS $$
BEGIN
    IF NEW.id IS DISTINCT FROM OLD.id OR
       NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.vendor_id IS DISTINCT FROM OLD.vendor_id OR
       NEW.contract_type IS DISTINCT FROM OLD.contract_type OR
       NEW.title IS DISTINCT FROM OLD.title OR
       NEW.contract_reference IS DISTINCT FROM OLD.contract_reference OR
       NEW.document_reference IS DISTINCT FROM OLD.document_reference OR
       NEW.content_hash IS DISTINCT FROM OLD.content_hash OR
       NEW.effective_at IS DISTINCT FROM OLD.effective_at OR
       NEW.expires_at IS DISTINCT FROM OLD.expires_at OR
       NEW.auto_renewal IS DISTINCT FROM OLD.auto_renewal OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at
    THEN
        RAISE EXCEPTION 'vendor contract terms are immutable; create a new contract version';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION validate_vendor_activity_mapping() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM privacy_notice_processing_activities
        WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id
          AND notice_id=NEW.notice_id AND activity_asset_id=NEW.activity_asset_id
    ) THEN
        RAISE EXCEPTION 'processing activity mapping does not exist';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER vendor_review_guard
    BEFORE INSERT ON vendor_reviews
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_review();
CREATE TRIGGER vendor_initial_state_guard
    BEFORE INSERT ON vendors
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_initial_state();
CREATE TRIGGER vendor_relationship_initial_state_guard
    BEFORE INSERT ON vendor_relationships
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_initial_state();
CREATE TRIGGER vendor_contract_initial_state_guard
    BEFORE INSERT ON vendor_contracts
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_initial_state();
CREATE TRIGGER vendor_assessment_initial_state_guard
    BEFORE INSERT ON vendor_assessments
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_initial_state();
CREATE TRIGGER vendor_access_initial_state_guard
    BEFORE INSERT ON vendor_access
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_initial_state();
CREATE TRIGGER vendor_contract_terms_guard
    BEFORE UPDATE ON vendor_contracts
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_contract_terms();
CREATE TRIGGER vendor_reviews_immutable
    BEFORE UPDATE OR DELETE ON vendor_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_vendor_audit_mutation();
CREATE TRIGGER vendor_evidence_immutable
    BEFORE UPDATE OR DELETE ON vendor_evidence
    FOR EACH ROW EXECUTE FUNCTION reject_vendor_audit_mutation();
CREATE TRIGGER vendor_assessment_guard
    BEFORE UPDATE ON vendor_assessments
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_assessment();
CREATE TRIGGER vendor_assessments_immutable
    BEFORE DELETE ON vendor_assessments
    FOR EACH ROW EXECUTE FUNCTION reject_vendor_audit_mutation();
CREATE TRIGGER vendor_status_guard
    BEFORE UPDATE OF status ON vendors
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_workflow_status();
CREATE TRIGGER vendor_relationship_status_guard
    BEFORE UPDATE OF status ON vendor_relationships
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_workflow_status();
CREATE TRIGGER vendor_contract_status_guard
    BEFORE UPDATE OF status ON vendor_contracts
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_workflow_status();
CREATE TRIGGER vendor_assessment_status_guard
    BEFORE UPDATE OF status ON vendor_assessments
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_workflow_status();
CREATE TRIGGER vendor_access_status_guard
    BEFORE UPDATE OF status ON vendor_access
    FOR EACH ROW EXECUTE FUNCTION protect_vendor_workflow_status();
CREATE TRIGGER vendor_events_immutable
    BEFORE UPDATE OR DELETE ON vendor_events
    FOR EACH ROW EXECUTE FUNCTION reject_vendor_audit_mutation();
CREATE TRIGGER vendor_activity_mapping_guard
    BEFORE INSERT ON vendor_processing_activity_mappings
    FOR EACH ROW EXECUTE FUNCTION validate_vendor_activity_mapping();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'vendors','vendor_relationships','vendor_contracts','vendor_assessments','vendor_evidence',
        'vendor_access','vendor_remediations','vendor_data_asset_mappings',
        'vendor_processing_activity_mappings','vendor_transfer_mappings','vendor_reviews','vendor_events'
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
