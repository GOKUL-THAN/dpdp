CREATE TABLE audit_projects (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    project_code TEXT NOT NULL CHECK (length(trim(project_code)) BETWEEN 2 AND 40),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    audit_type TEXT NOT NULL CHECK (audit_type IN ('internal','external','regulatory','certification')),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN (
        'pending_review','active','rejected','closed'
    )),
    starts_at TIMESTAMPTZ,
    due_at TIMESTAMPTZ,
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id) REFERENCES organisations(tenant_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,project_code),
    CHECK (due_at IS NULL OR starts_at IS NULL OR due_at >= starts_at),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_audit_projects_status
    ON audit_projects(tenant_id,organisation_id,status,due_at);

CREATE TABLE audit_scopes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('control','system','process','business_unit','vendor')),
    reference TEXT NOT NULL DEFAULT '' CHECK (length(trim(reference)) <= 200),
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,project_id)
        REFERENCES audit_projects(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,id)
);
CREATE INDEX idx_audit_scopes_project
    ON audit_scopes(tenant_id,organisation_id,project_id);

CREATE TABLE audit_assignments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    scope_id UUID NOT NULL,
    auditor_subject TEXT NOT NULL CHECK (length(trim(auditor_subject)) BETWEEN 1 AND 200),
    assigned_by TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','revoked')),
    revoked_by TEXT,
    revoke_rationale TEXT,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,project_id,scope_id)
        REFERENCES audit_scopes(tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK ((status='revoked') = (revoked_by IS NOT NULL AND revoked_at IS NOT NULL
        AND revoke_rationale IS NOT NULL)),
    CHECK (revoke_rationale IS NULL OR length(trim(revoke_rationale)) BETWEEN 10 AND 2000)
);
CREATE UNIQUE INDEX idx_audit_assignments_active_unique
    ON audit_assignments(tenant_id,organisation_id,project_id,scope_id,auditor_subject)
    WHERE status='active';
CREATE INDEX idx_audit_assignments_auditor
    ON audit_assignments(tenant_id,organisation_id,auditor_subject,project_id,scope_id)
    WHERE status='active';

CREATE TABLE audit_control_tests (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    scope_id UUID NOT NULL,
    control_reference TEXT NOT NULL CHECK (length(trim(control_reference)) BETWEEN 1 AND 200),
    procedure TEXT NOT NULL CHECK (length(trim(procedure)) BETWEEN 1 AND 4000),
    outcome TEXT NOT NULL CHECK (outcome IN ('pass','fail','not_applicable','needs_follow_up')),
    notes TEXT NOT NULL DEFAULT '' CHECK (length(trim(notes)) <= 4000),
    tested_by TEXT NOT NULL,
    tested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    supersedes_id UUID,
    FOREIGN KEY (tenant_id,organisation_id,project_id,scope_id)
        REFERENCES audit_scopes(tenant_id,organisation_id,project_id,id),
    FOREIGN KEY (tenant_id,organisation_id,project_id,supersedes_id)
        REFERENCES audit_control_tests(tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (supersedes_id IS NULL OR supersedes_id <> id)
);
CREATE INDEX idx_audit_control_tests_scope
    ON audit_control_tests(tenant_id,organisation_id,project_id,scope_id,tested_at DESC);

CREATE TABLE audit_evidence (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    scope_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    description TEXT NOT NULL DEFAULT '' CHECK (length(trim(description)) <= 2000),
    created_by TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,project_id,scope_id)
        REFERENCES audit_scopes(tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_audit_evidence_scope
    ON audit_evidence(tenant_id,organisation_id,project_id,scope_id,created_at DESC);

CREATE TABLE audit_evidence_versions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    evidence_id UUID NOT NULL,
    version_number INTEGER NOT NULL CHECK (version_number > 0),
    storage_key UUID NOT NULL UNIQUE,
    file_name TEXT NOT NULL CHECK (length(trim(file_name)) BETWEEN 1 AND 255),
    content_type TEXT NOT NULL CHECK (content_type IN (
        'application/pdf','text/plain','image/png','image/jpeg',
        'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
        'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
    )),
    content_hash TEXT NOT NULL CHECK (content_hash ~ '^[a-f0-9]{64}$'),
    size_bytes BIGINT NOT NULL CHECK (size_bytes BETWEEN 1 AND 26214400),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    uploaded_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id,project_id,evidence_id)
        REFERENCES audit_evidence(tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,evidence_id,version_number),
    CHECK (reviewed_by IS NULL OR reviewed_by <> uploaded_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_audit_evidence_versions
    ON audit_evidence_versions(tenant_id,organisation_id,project_id,evidence_id,version_number DESC);

CREATE TABLE audit_findings (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    scope_id UUID NOT NULL,
    test_id UUID,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    description TEXT NOT NULL CHECK (length(trim(description)) BETWEEN 1 AND 4000),
    severity TEXT NOT NULL CHECK (severity IN ('low','medium','high','critical')),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','accepted','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id,project_id,scope_id)
        REFERENCES audit_scopes(tenant_id,organisation_id,project_id,id),
    FOREIGN KEY (tenant_id,organisation_id,project_id,test_id)
        REFERENCES audit_control_tests(tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);
CREATE INDEX idx_audit_findings_project
    ON audit_findings(tenant_id,organisation_id,project_id,status,severity);

CREATE TABLE audit_corrective_actions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    finding_id UUID NOT NULL,
    title TEXT NOT NULL CHECK (length(trim(title)) BETWEEN 1 AND 200),
    owner_subject TEXT NOT NULL CHECK (length(trim(owner_subject)) BETWEEN 1 AND 200),
    due_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN (
        'open','in_progress','resolved','verified','cancelled'
    )),
    resolution TEXT,
    created_by TEXT NOT NULL,
    verified_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,project_id,finding_id)
        REFERENCES audit_findings(tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    CHECK (resolution IS NULL OR length(trim(resolution)) BETWEEN 10 AND 4000),
    CHECK (verified_by IS NULL OR verified_by <> owner_subject)
);
CREATE INDEX idx_audit_corrective_actions
    ON audit_corrective_actions(tenant_id,organisation_id,project_id,status,due_at);

CREATE TABLE audit_reports (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    version_number INTEGER NOT NULL CHECK (version_number > 0),
    snapshot JSONB NOT NULL,
    snapshot_hash TEXT NOT NULL CHECK (snapshot_hash ~ '^[a-f0-9]{64}$'),
    status TEXT NOT NULL DEFAULT 'pending_review' CHECK (status IN ('pending_review','approved','rejected')),
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    review_rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id,project_id)
        REFERENCES audit_projects(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,version_number),
    CHECK (reviewed_by IS NULL OR reviewed_by <> created_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000)
);

CREATE TABLE audit_events (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    sequence_number BIGINT NOT NULL CHECK (sequence_number > 0),
    previous_hash TEXT NOT NULL CHECK (previous_hash ~ '^[a-f0-9]{64}$'),
    event_hash TEXT NOT NULL CHECK (event_hash ~ '^[a-f0-9]{64}$'),
    event_type TEXT NOT NULL CHECK (length(trim(event_type)) BETWEEN 1 AND 100),
    entity_type TEXT NOT NULL CHECK (length(trim(entity_type)) BETWEEN 1 AND 100),
    entity_id UUID,
    actor_subject TEXT NOT NULL,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id,organisation_id,project_id)
        REFERENCES audit_projects(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,sequence_number),
    UNIQUE (tenant_id,organisation_id,id)
);
CREATE INDEX idx_audit_events_project
    ON audit_events(tenant_id,organisation_id,project_id,sequence_number);

CREATE OR REPLACE FUNCTION guard_audit_project_review() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit projects are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.project_code IS DISTINCT FROM OLD.project_code OR NEW.title IS DISTINCT FROM OLD.title OR
       NEW.description IS DISTINCT FROM OLD.description OR NEW.audit_type IS DISTINCT FROM OLD.audit_type OR
       NEW.starts_at IS DISTINCT FROM OLD.starts_at OR NEW.due_at IS DISTINCT FROM OLD.due_at OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.status<>'pending_review' OR NEW.status NOT IN ('active','rejected') OR
       NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
       NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR NEW.reviewed_at IS NULL THEN
        RAISE EXCEPTION 'invalid or immutable audit project review';
    END IF;
    IF NEW.status='active' AND NOT EXISTS (
        SELECT 1 FROM audit_scopes s WHERE s.tenant_id=NEW.tenant_id
          AND s.organisation_id=NEW.organisation_id AND s.project_id=NEW.id
    ) THEN
        RAISE EXCEPTION 'audit project requires a defined scope before approval';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_scope_creation() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM audit_projects p WHERE p.tenant_id=NEW.tenant_id
          AND p.organisation_id=NEW.organisation_id AND p.id=NEW.project_id
          AND p.status='pending_review'
    ) THEN
        RAISE EXCEPTION 'audit scopes may only be added to pending projects';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_assignment_creation() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM audit_projects p WHERE p.tenant_id=NEW.tenant_id
          AND p.organisation_id=NEW.organisation_id AND p.id=NEW.project_id
          AND p.status IN ('pending_review','active')
    ) THEN
        RAISE EXCEPTION 'auditor assignments require a pending or active project';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_active_record_creation() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM audit_projects p WHERE p.tenant_id=NEW.tenant_id
          AND p.organisation_id=NEW.organisation_id AND p.id=NEW.project_id
          AND p.status='active'
    ) THEN
        RAISE EXCEPTION 'audit records require an active project';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_control_test_creation() RETURNS trigger AS $$
BEGIN
    IF NEW.supersedes_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM audit_control_tests t WHERE t.tenant_id=NEW.tenant_id
          AND t.organisation_id=NEW.organisation_id AND t.project_id=NEW.project_id
          AND t.id=NEW.supersedes_id AND t.scope_id=NEW.scope_id
          AND t.control_reference=NEW.control_reference
    ) THEN
        RAISE EXCEPTION 'superseded control test must match scope and control';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_finding_creation() RETURNS trigger AS $$
BEGIN
    IF NEW.test_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM audit_control_tests t WHERE t.tenant_id=NEW.tenant_id
          AND t.organisation_id=NEW.organisation_id AND t.project_id=NEW.project_id
          AND t.id=NEW.test_id AND t.scope_id=NEW.scope_id
    ) THEN
        RAISE EXCEPTION 'finding control test must belong to the same scope';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_corrective_action_creation() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM audit_findings f WHERE f.tenant_id=NEW.tenant_id
          AND f.organisation_id=NEW.organisation_id AND f.project_id=NEW.project_id
          AND f.id=NEW.finding_id AND f.status='accepted'
    ) THEN
        RAISE EXCEPTION 'corrective actions require an accepted finding';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_evidence_review() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit evidence versions are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.project_id IS DISTINCT FROM OLD.project_id OR
       NEW.evidence_id IS DISTINCT FROM OLD.evidence_id OR NEW.version_number IS DISTINCT FROM OLD.version_number OR
       NEW.storage_key IS DISTINCT FROM OLD.storage_key OR NEW.file_name IS DISTINCT FROM OLD.file_name OR
       NEW.content_type IS DISTINCT FROM OLD.content_type OR NEW.content_hash IS DISTINCT FROM OLD.content_hash OR
       NEW.size_bytes IS DISTINCT FROM OLD.size_bytes OR NEW.uploaded_by IS DISTINCT FROM OLD.uploaded_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at OR OLD.status<>'pending_review' OR
       NEW.status NOT IN ('approved','rejected') OR NEW.reviewed_by IS NULL OR
       NEW.reviewed_by=OLD.uploaded_by OR NEW.review_rationale IS NULL OR
       length(trim(NEW.review_rationale))<10 OR NEW.reviewed_at IS NULL THEN
        RAISE EXCEPTION 'invalid or immutable audit evidence review';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_finding_review() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit findings are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.project_id IS DISTINCT FROM OLD.project_id OR
       NEW.scope_id IS DISTINCT FROM OLD.scope_id OR NEW.test_id IS DISTINCT FROM OLD.test_id OR
       NEW.title IS DISTINCT FROM OLD.title OR NEW.description IS DISTINCT FROM OLD.description OR
       NEW.severity IS DISTINCT FROM OLD.severity OR NEW.created_by IS DISTINCT FROM OLD.created_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at OR OLD.status<>'pending_review' OR
       NEW.status NOT IN ('accepted','rejected') OR NEW.reviewed_by IS NULL OR
       NEW.reviewed_by=OLD.created_by OR NEW.review_rationale IS NULL OR
       length(trim(NEW.review_rationale))<10 OR NEW.reviewed_at IS NULL THEN
        RAISE EXCEPTION 'invalid or immutable audit finding review';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_report_review() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit reports are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.project_id IS DISTINCT FROM OLD.project_id OR
       NEW.version_number IS DISTINCT FROM OLD.version_number OR NEW.snapshot IS DISTINCT FROM OLD.snapshot OR
       NEW.snapshot_hash IS DISTINCT FROM OLD.snapshot_hash OR NEW.created_by IS DISTINCT FROM OLD.created_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at OR OLD.status<>'pending_review' OR
       NEW.status NOT IN ('approved','rejected') OR NEW.reviewed_by IS NULL OR
       NEW.reviewed_by=OLD.created_by OR NEW.review_rationale IS NULL OR
       length(trim(NEW.review_rationale))<10 OR NEW.reviewed_at IS NULL THEN
        RAISE EXCEPTION 'invalid or immutable audit report review';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_assignment_revoke() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit assignments are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.project_id IS DISTINCT FROM OLD.project_id OR
       NEW.scope_id IS DISTINCT FROM OLD.scope_id OR NEW.auditor_subject IS DISTINCT FROM OLD.auditor_subject OR
       NEW.assigned_by IS DISTINCT FROM OLD.assigned_by OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.status<>'active' OR NEW.status<>'revoked' OR NEW.revoked_by IS NULL OR
       NEW.revoke_rationale IS NULL OR length(trim(NEW.revoke_rationale))<10 OR NEW.revoked_at IS NULL THEN
        RAISE EXCEPTION 'invalid or immutable audit assignment change';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_corrective_action() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit corrective actions are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR NEW.project_id IS DISTINCT FROM OLD.project_id OR
       NEW.finding_id IS DISTINCT FROM OLD.finding_id OR NEW.title IS DISTINCT FROM OLD.title OR
       NEW.owner_subject IS DISTINCT FROM OLD.owner_subject OR NEW.due_at IS DISTINCT FROM OLD.due_at OR
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at OR
       NOT ((OLD.status='open' AND NEW.status IN ('in_progress','cancelled')) OR
            (OLD.status='in_progress' AND NEW.status IN ('resolved','cancelled')) OR
            (OLD.status='resolved' AND NEW.status IN ('verified','in_progress'))) OR
       (NEW.status='resolved' AND (NEW.resolution IS NULL OR length(trim(NEW.resolution))<10)) OR
       (NEW.status='verified' AND (NEW.verified_by IS NULL OR NEW.verified_by=OLD.owner_subject)) THEN
        RAISE EXCEPTION 'invalid or immutable audit corrective action change';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_audit_append_only_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit tests, reports, events and scope records are append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER audit_project_review_guard
    BEFORE UPDATE OR DELETE ON audit_projects
    FOR EACH ROW EXECUTE FUNCTION guard_audit_project_review();
CREATE TRIGGER audit_scope_creation_guard
    BEFORE INSERT ON audit_scopes
    FOR EACH ROW EXECUTE FUNCTION guard_audit_scope_creation();
CREATE TRIGGER audit_assignment_creation_guard
    BEFORE INSERT ON audit_assignments
    FOR EACH ROW EXECUTE FUNCTION guard_audit_assignment_creation();
CREATE TRIGGER audit_assignment_revoke_guard
    BEFORE UPDATE OR DELETE ON audit_assignments
    FOR EACH ROW EXECUTE FUNCTION guard_audit_assignment_revoke();
CREATE TRIGGER audit_control_test_creation_guard
    BEFORE INSERT ON audit_control_tests
    FOR EACH ROW EXECUTE FUNCTION guard_audit_control_test_creation();
CREATE TRIGGER audit_active_control_test_creation_guard
    BEFORE INSERT ON audit_control_tests
    FOR EACH ROW EXECUTE FUNCTION guard_audit_active_record_creation();
CREATE TRIGGER audit_active_evidence_creation_guard
    BEFORE INSERT ON audit_evidence
    FOR EACH ROW EXECUTE FUNCTION guard_audit_active_record_creation();
CREATE TRIGGER audit_active_evidence_version_creation_guard
    BEFORE INSERT ON audit_evidence_versions
    FOR EACH ROW EXECUTE FUNCTION guard_audit_active_record_creation();
CREATE TRIGGER audit_evidence_version_review_guard
    BEFORE UPDATE OR DELETE ON audit_evidence_versions
    FOR EACH ROW EXECUTE FUNCTION guard_audit_evidence_review();
CREATE TRIGGER audit_finding_creation_guard
    BEFORE INSERT ON audit_findings
    FOR EACH ROW EXECUTE FUNCTION guard_audit_finding_creation();
CREATE TRIGGER audit_active_finding_creation_guard
    BEFORE INSERT ON audit_findings
    FOR EACH ROW EXECUTE FUNCTION guard_audit_active_record_creation();
CREATE TRIGGER audit_finding_review_guard
    BEFORE UPDATE OR DELETE ON audit_findings
    FOR EACH ROW EXECUTE FUNCTION guard_audit_finding_review();
CREATE TRIGGER audit_active_report_creation_guard
    BEFORE INSERT ON audit_reports
    FOR EACH ROW EXECUTE FUNCTION guard_audit_active_record_creation();
CREATE TRIGGER audit_report_review_guard
    BEFORE UPDATE OR DELETE ON audit_reports
    FOR EACH ROW EXECUTE FUNCTION guard_audit_report_review();
CREATE TRIGGER audit_active_corrective_action_creation_guard
    BEFORE INSERT ON audit_corrective_actions
    FOR EACH ROW EXECUTE FUNCTION guard_audit_active_record_creation();
CREATE TRIGGER audit_corrective_action_creation_guard
    BEFORE INSERT ON audit_corrective_actions
    FOR EACH ROW EXECUTE FUNCTION guard_audit_corrective_action_creation();
CREATE TRIGGER audit_corrective_action_guard
    BEFORE UPDATE OR DELETE ON audit_corrective_actions
    FOR EACH ROW EXECUTE FUNCTION guard_audit_corrective_action();
CREATE TRIGGER audit_control_tests_append_only
    BEFORE UPDATE OR DELETE ON audit_control_tests
    FOR EACH ROW EXECUTE FUNCTION reject_audit_append_only_mutation();
CREATE TRIGGER audit_events_append_only
    BEFORE UPDATE OR DELETE ON audit_events
    FOR EACH ROW EXECUTE FUNCTION reject_audit_append_only_mutation();
CREATE TRIGGER audit_scopes_append_only
    BEFORE UPDATE OR DELETE ON audit_scopes
    FOR EACH ROW EXECUTE FUNCTION reject_audit_append_only_mutation();
CREATE TRIGGER audit_evidence_append_only
    BEFORE UPDATE OR DELETE ON audit_evidence
    FOR EACH ROW EXECUTE FUNCTION reject_audit_append_only_mutation();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'audit_projects','audit_scopes','audit_assignments','audit_control_tests',
        'audit_evidence','audit_evidence_versions','audit_findings',
        'audit_corrective_actions','audit_reports','audit_events'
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
