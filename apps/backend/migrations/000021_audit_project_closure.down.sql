DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_project_closures) THEN
        RAISE EXCEPTION 'cannot roll back project closure after closure history has been recorded';
    END IF;
END;
$$;

DROP TABLE audit_project_closures;
DROP FUNCTION guard_audit_project_closure_creation();
DROP FUNCTION guard_audit_project_closure();
DROP FUNCTION audit_project_closure_ready(UUID,UUID,UUID);

ALTER TABLE audit_projects
    DROP CONSTRAINT audit_projects_status_check,
    ADD CONSTRAINT audit_projects_status_check
        CHECK (status IN ('pending_review','active','rejected','closed'));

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
