ALTER TABLE audit_projects
    DROP CONSTRAINT audit_projects_status_check,
    ADD CONSTRAINT audit_projects_status_check
        CHECK (status IN ('pending_review','active','rejected','close_pending_review','closed'));

CREATE TABLE audit_project_closures (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID NOT NULL,
    project_id UUID NOT NULL,
    version_number INTEGER NOT NULL CHECK (version_number > 0),
    status TEXT NOT NULL DEFAULT 'pending_review'
        CHECK (status IN ('pending_review','approved','rejected')),
    request_rationale TEXT NOT NULL CHECK (length(trim(request_rationale)) BETWEEN 10 AND 2000),
    requested_by TEXT NOT NULL,
    review_rationale TEXT,
    reviewed_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    FOREIGN KEY (tenant_id,organisation_id,project_id)
        REFERENCES audit_projects(tenant_id,organisation_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,id),
    UNIQUE (tenant_id,organisation_id,project_id,version_number),
    CHECK (reviewed_by IS NULL OR reviewed_by <> requested_by),
    CHECK ((reviewed_by IS NULL) = (reviewed_at IS NULL)),
    CHECK (review_rationale IS NULL OR length(trim(review_rationale)) BETWEEN 10 AND 2000),
    CHECK ((status='pending_review') =
        (reviewed_by IS NULL AND reviewed_at IS NULL AND review_rationale IS NULL))
);
CREATE UNIQUE INDEX idx_audit_project_closures_pending
    ON audit_project_closures(tenant_id,organisation_id,project_id)
    WHERE status='pending_review';
CREATE INDEX idx_audit_project_closures_history
    ON audit_project_closures(tenant_id,organisation_id,project_id,version_number DESC);

CREATE OR REPLACE FUNCTION audit_project_closure_ready(
    p_tenant_id UUID, p_organisation_id UUID, p_project_id UUID
) RETURNS boolean AS $$
    WITH latest_report AS (
        SELECT id,status FROM audit_reports
        WHERE tenant_id=p_tenant_id AND organisation_id=p_organisation_id
          AND project_id=p_project_id
        ORDER BY version_number DESC LIMIT 1
    ), approved_report AS (
        SELECT r.id,e.sequence_number
        FROM latest_report r JOIN audit_events e
          ON e.tenant_id=p_tenant_id AND e.organisation_id=p_organisation_id
         AND e.project_id=p_project_id AND e.entity_id=r.id
         AND e.event_type='report_approved'
        WHERE r.status='approved'
    )
    SELECT EXISTS (SELECT 1 FROM approved_report)
      AND NOT EXISTS (SELECT 1 FROM audit_reports
          WHERE tenant_id=p_tenant_id AND organisation_id=p_organisation_id
            AND project_id=p_project_id AND status='pending_review')
      AND NOT EXISTS (SELECT 1 FROM audit_findings
          WHERE tenant_id=p_tenant_id AND organisation_id=p_organisation_id
            AND project_id=p_project_id AND status='pending_review')
      AND NOT EXISTS (SELECT 1 FROM audit_corrective_actions
          WHERE tenant_id=p_tenant_id AND organisation_id=p_organisation_id
            AND project_id=p_project_id AND status NOT IN ('verified','cancelled'))
      AND NOT EXISTS (SELECT 1 FROM audit_evidence_versions
          WHERE tenant_id=p_tenant_id AND organisation_id=p_organisation_id
            AND project_id=p_project_id AND status='pending_review')
      AND NOT EXISTS (
          SELECT 1 FROM audit_events e,approved_report r
          WHERE e.tenant_id=p_tenant_id AND e.organisation_id=p_organisation_id
            AND e.project_id=p_project_id AND e.sequence_number>r.sequence_number
            AND e.event_type NOT IN (
                'evidence_version_accessed','project_closure_requested','project_closure_rejected'
            )
      );
$$ LANGUAGE sql STABLE;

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
       NEW.created_by IS DISTINCT FROM OLD.created_by OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
        RAISE EXCEPTION 'audit project details are immutable';
    END IF;

    IF OLD.status='pending_review' THEN
        IF NEW.status NOT IN ('active','rejected') OR
           NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.created_by OR
           NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR
           NEW.reviewed_at IS NULL THEN
            RAISE EXCEPTION 'invalid or immutable audit project review';
        END IF;
        IF NEW.status='active' AND NOT EXISTS (
            SELECT 1 FROM audit_scopes s WHERE s.tenant_id=NEW.tenant_id
              AND s.organisation_id=NEW.organisation_id AND s.project_id=NEW.id
        ) THEN
            RAISE EXCEPTION 'audit project requires a defined scope before approval';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by OR
       NEW.review_rationale IS DISTINCT FROM OLD.review_rationale OR
       NEW.reviewed_at IS DISTINCT FROM OLD.reviewed_at THEN
        RAISE EXCEPTION 'initial project review is immutable';
    END IF;

    IF OLD.status='active' AND NEW.status='close_pending_review' AND EXISTS (
        SELECT 1 FROM audit_project_closures c WHERE c.tenant_id=NEW.tenant_id
          AND c.organisation_id=NEW.organisation_id AND c.project_id=NEW.id
          AND c.status='pending_review'
    ) THEN
        RETURN NEW;
    END IF;

    IF OLD.status='close_pending_review' AND NEW.status IN ('active','closed') AND EXISTS (
        SELECT 1 FROM audit_project_closures c WHERE c.tenant_id=NEW.tenant_id
          AND c.organisation_id=NEW.organisation_id AND c.project_id=NEW.id
          AND c.version_number=(SELECT MAX(latest.version_number)
              FROM audit_project_closures latest WHERE latest.tenant_id=NEW.tenant_id
                AND latest.organisation_id=NEW.organisation_id AND latest.project_id=NEW.id)
          AND ((NEW.status='closed' AND c.status='approved') OR
               (NEW.status='active' AND c.status='rejected'))
    ) THEN
        RETURN NEW;
    END IF;

    RAISE EXCEPTION 'invalid audit project state transition';
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_project_closure() RETURNS trigger AS $$
BEGIN
    IF TG_OP='DELETE' THEN
        RAISE EXCEPTION 'audit project closures are retained for audit history';
    END IF;
    IF NEW.id IS DISTINCT FROM OLD.id OR NEW.tenant_id IS DISTINCT FROM OLD.tenant_id OR
       NEW.organisation_id IS DISTINCT FROM OLD.organisation_id OR
       NEW.project_id IS DISTINCT FROM OLD.project_id OR
       NEW.version_number IS DISTINCT FROM OLD.version_number OR
       NEW.request_rationale IS DISTINCT FROM OLD.request_rationale OR
       NEW.requested_by IS DISTINCT FROM OLD.requested_by OR
       NEW.created_at IS DISTINCT FROM OLD.created_at OR
       OLD.status<>'pending_review' OR NEW.status NOT IN ('approved','rejected') OR
       NEW.reviewed_by IS NULL OR NEW.reviewed_by=OLD.requested_by OR
       NEW.reviewed_by=(SELECT p.created_by FROM audit_projects p
           WHERE p.tenant_id=NEW.tenant_id AND p.organisation_id=NEW.organisation_id
             AND p.id=NEW.project_id) OR
       NEW.review_rationale IS NULL OR length(trim(NEW.review_rationale))<10 OR
       NEW.reviewed_at IS NULL THEN
        RAISE EXCEPTION 'invalid or immutable audit project closure review';
    END IF;
    IF NEW.status='approved' AND NOT audit_project_closure_ready(
        NEW.tenant_id,NEW.organisation_id,NEW.project_id
    ) THEN
        RAISE EXCEPTION 'audit project is not ready for closure';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION guard_audit_project_closure_creation() RETURNS trigger AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM audit_projects p WHERE p.tenant_id=NEW.tenant_id
          AND p.organisation_id=NEW.organisation_id AND p.id=NEW.project_id
          AND p.status='active'
    ) THEN
        RAISE EXCEPTION 'audit closure requests require an active project';
    END IF;
    IF NOT audit_project_closure_ready(NEW.tenant_id,NEW.organisation_id,NEW.project_id) THEN
        RAISE EXCEPTION 'audit project is not ready for closure';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER audit_project_closure_creation_guard
    BEFORE INSERT ON audit_project_closures
    FOR EACH ROW EXECUTE FUNCTION guard_audit_project_closure_creation();
CREATE TRIGGER audit_project_closure_review_guard
    BEFORE UPDATE OR DELETE ON audit_project_closures
    FOR EACH ROW EXECUTE FUNCTION guard_audit_project_closure();

ALTER TABLE audit_project_closures ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_project_closures FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON audit_project_closures
    USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)
    WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
