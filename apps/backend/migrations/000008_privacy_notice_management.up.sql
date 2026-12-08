CREATE TABLE privacy_notice_templates (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code CHAR(2) NOT NULL,
    language_code TEXT NOT NULL,
    template_code TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    template_name TEXT NOT NULL,
    content_text TEXT NOT NULL,
    source_url TEXT,
    review_status TEXT NOT NULL DEFAULT 'draft' CHECK (review_status IN ('draft','approved','rejected')),
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, jurisdiction_code, language_code, template_code, version),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    CHECK (language_code ~ '^[a-z]{2,3}(-[A-Z][a-z]{3})?(-([A-Z]{2}|[0-9]{3}))?$'),
    CHECK (review_status <> 'approved' OR
           (reviewed_by IS NOT NULL AND source_url IS NOT NULL AND source_url LIKE 'https://%'))
);

ALTER TABLE privacy_notices
    ADD COLUMN language_code TEXT NOT NULL DEFAULT 'en',
    ADD COLUMN template_id UUID,
    ADD COLUMN review_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (review_status IN ('draft','submitted','approved','rejected')),
    ADD COLUMN reviewed_by TEXT,
    ADD COLUMN reviewed_at TIMESTAMPTZ,
    ADD COLUMN review_notes TEXT,
    ADD CONSTRAINT privacy_notice_language_code_valid
        CHECK (language_code ~ '^[a-z]{2,3}(-[A-Z][a-z]{3})?(-([A-Z]{2}|[0-9]{3}))?$');

UPDATE privacy_notices
SET review_status='approved', reviewed_by=published_by, reviewed_at=published_at
WHERE status='published';

ALTER TABLE privacy_notices
    ADD CONSTRAINT fk_privacy_notice_template
        FOREIGN KEY (tenant_id, organisation_id, template_id)
        REFERENCES privacy_notice_templates(tenant_id, organisation_id, id),
    ADD CONSTRAINT privacy_notice_published_requires_approval
        CHECK (status <> 'published' OR review_status='approved');

CREATE TABLE privacy_notice_purposes (
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    purpose_id UUID NOT NULL,
    PRIMARY KEY (tenant_id, notice_id, purpose_id),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, organisation_id, purpose_id)
        REFERENCES privacy_purposes(tenant_id, organisation_id, id)
);

CREATE TABLE privacy_notice_processing_activities (
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    activity_asset_id UUID NOT NULL,
    PRIMARY KEY (tenant_id, notice_id, activity_asset_id),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, organisation_id, activity_asset_id)
        REFERENCES data_inventory_assets(tenant_id, organisation_id, id)
);

CREATE TABLE privacy_notice_translations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    language_code TEXT NOT NULL,
    title TEXT NOT NULL,
    content_text TEXT NOT NULL,
    content_hash CHAR(64) NOT NULL,
    created_by TEXT,
    updated_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, notice_id, language_code),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id) ON DELETE CASCADE,
    CHECK (language_code ~ '^[a-z]{2,3}(-[A-Z][a-z]{3})?(-([A-Z]{2}|[0-9]{3}))?$')
);

CREATE TABLE privacy_notice_reviews (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_id UUID,
    template_id UUID,
    decision TEXT NOT NULL CHECK (decision IN ('submitted','approved','rejected','published')),
    reviewer_subject TEXT NOT NULL,
    comments TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id, template_id)
        REFERENCES privacy_notice_templates(tenant_id, organisation_id, id),
    CHECK ((notice_id IS NOT NULL AND template_id IS NULL) OR
           (notice_id IS NULL AND template_id IS NOT NULL))
);

CREATE TABLE privacy_notice_acknowledgements (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    subject_ref TEXT NOT NULL,
    language_code TEXT NOT NULL,
    source_application TEXT NOT NULL,
    acknowledgement_channel TEXT NOT NULL,
    acknowledged_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, notice_id, subject_ref, language_code)
);

CREATE TABLE privacy_notice_notifications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    notice_id UUID NOT NULL,
    user_subject TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','read')),
    read_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, organisation_id, notice_id)
        REFERENCES privacy_notices(tenant_id, organisation_id, id),
    UNIQUE (tenant_id, organisation_id, notice_id, user_subject)
);

CREATE INDEX idx_privacy_notice_notifications_pending
    ON privacy_notice_notifications(tenant_id, organisation_id, user_subject, status, created_at DESC);

CREATE OR REPLACE FUNCTION protect_privacy_notice_review_workflow() RETURNS trigger AS $$
BEGIN
    IF NEW.review_status='approved' AND OLD.review_status<>'submitted' THEN
        RAISE EXCEPTION 'notice approval requires prior submission';
    END IF;
    IF NEW.review_status='rejected' AND OLD.review_status<>'submitted' THEN
        RAISE EXCEPTION 'notice rejection requires a submitted notice';
    END IF;
    IF OLD.review_status='approved' AND NEW.review_status<>'approved' THEN
        RAISE EXCEPTION 'approved notice versions cannot be reopened';
    END IF;
    IF OLD.review_status='submitted' AND NEW.review_status NOT IN ('submitted','approved','rejected') THEN
        RAISE EXCEPTION 'submitted notice must be approved or rejected';
    END IF;
    IF OLD.review_status NOT IN ('draft','rejected') AND (
        NEW.notice_code IS DISTINCT FROM OLD.notice_code
        OR NEW.version IS DISTINCT FROM OLD.version
        OR NEW.title IS DISTINCT FROM OLD.title
        OR NEW.notice_url IS DISTINCT FROM OLD.notice_url
        OR NEW.content_text IS DISTINCT FROM OLD.content_text
        OR NEW.content_hash IS DISTINCT FROM OLD.content_hash
        OR NEW.jurisdiction_codes IS DISTINCT FROM OLD.jurisdiction_codes
        OR NEW.effective_from IS DISTINCT FROM OLD.effective_from
        OR NEW.language_code IS DISTINCT FROM OLD.language_code
        OR NEW.template_id IS DISTINCT FROM OLD.template_id
    ) THEN
        RAISE EXCEPTION 'reviewed privacy notice versions are immutable';
    END IF;
    IF OLD.status <> 'draft' AND (
        NEW.published_by IS DISTINCT FROM OLD.published_by
        OR NEW.published_at IS DISTINCT FROM OLD.published_at
        OR NEW.reviewed_by IS DISTINCT FROM OLD.reviewed_by
        OR NEW.reviewed_at IS DISTINCT FROM OLD.reviewed_at
    ) THEN
        RAISE EXCEPTION 'published notice review and publication metadata are immutable';
    END IF;
    IF OLD.status='published' AND NEW.status NOT IN ('published','retired') THEN
        RAISE EXCEPTION 'published notices cannot return to draft';
    END IF;
    IF OLD.status='retired' AND NEW.status <> 'retired' THEN
        RAISE EXCEPTION 'retired notices cannot be republished';
    END IF;
    IF TG_OP <> 'DELETE' AND NEW.review_status='approved' AND (
        NEW.reviewed_by IS NULL OR NEW.reviewed_at IS NULL OR
        NEW.reviewed_by=NEW.created_by
    ) THEN
        RAISE EXCEPTION 'notice approval requires an independent reviewer';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_notice_localization() RETURNS trigger AS $$
DECLARE notice_review_status TEXT;
BEGIN
    IF TG_OP='DELETE' THEN
        SELECT review_status INTO notice_review_status FROM privacy_notices
        WHERE tenant_id=OLD.tenant_id AND organisation_id=OLD.organisation_id AND id=OLD.notice_id;
    ELSE
        SELECT review_status INTO notice_review_status FROM privacy_notices
        WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.notice_id;
    END IF;
    IF notice_review_status IS NULL OR notice_review_status NOT IN ('draft','rejected') THEN
        RAISE EXCEPTION 'notice translations are immutable after review submission';
    END IF;
    IF TG_OP='DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION reject_privacy_notice_evidence_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'privacy notice review and acknowledgement records are append-only';
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_approved_notice_template() RETURNS trigger AS $$
BEGIN
    IF TG_OP <> 'DELETE' AND NEW.review_status='approved' AND (
        NEW.reviewed_by IS NULL OR NEW.reviewed_by=NEW.created_by
    ) THEN
        RAISE EXCEPTION 'template approval requires an independent reviewer';
    END IF;
    IF OLD.review_status='approved' THEN
        RAISE EXCEPTION 'approved privacy notice templates are immutable';
    END IF;
    IF TG_OP='DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION protect_notice_association() RETURNS trigger AS $$
DECLARE notice_review_status TEXT;
BEGIN
    IF TG_OP='DELETE' THEN
        SELECT review_status INTO notice_review_status FROM privacy_notices
        WHERE tenant_id=OLD.tenant_id AND organisation_id=OLD.organisation_id AND id=OLD.notice_id;
    ELSE
        SELECT review_status INTO notice_review_status FROM privacy_notices
        WHERE tenant_id=NEW.tenant_id AND organisation_id=NEW.organisation_id AND id=NEW.notice_id;
    END IF;
    IF notice_review_status IS NULL OR notice_review_status NOT IN ('draft','rejected') THEN
        RAISE EXCEPTION 'notice purpose and activity links are immutable after review submission';
    END IF;
    IF TG_OP='DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER privacy_notice_workflow_guard
    BEFORE UPDATE ON privacy_notices
    FOR EACH ROW EXECUTE FUNCTION protect_privacy_notice_review_workflow();
CREATE TRIGGER privacy_notice_translation_guard
    BEFORE INSERT OR UPDATE OR DELETE ON privacy_notice_translations
    FOR EACH ROW EXECUTE FUNCTION protect_notice_localization();
CREATE TRIGGER privacy_notice_purpose_link_guard
    BEFORE INSERT OR UPDATE OR DELETE ON privacy_notice_purposes
    FOR EACH ROW EXECUTE FUNCTION protect_notice_association();
CREATE TRIGGER privacy_notice_activity_link_guard
    BEFORE INSERT OR UPDATE OR DELETE ON privacy_notice_processing_activities
    FOR EACH ROW EXECUTE FUNCTION protect_notice_association();
CREATE TRIGGER privacy_notice_reviews_immutable
    BEFORE UPDATE OR DELETE ON privacy_notice_reviews
    FOR EACH ROW EXECUTE FUNCTION reject_privacy_notice_evidence_mutation();
CREATE TRIGGER privacy_notice_acknowledgements_immutable
    BEFORE UPDATE OR DELETE ON privacy_notice_acknowledgements
    FOR EACH ROW EXECUTE FUNCTION reject_privacy_notice_evidence_mutation();
CREATE TRIGGER privacy_notice_template_immutable
    BEFORE UPDATE OR DELETE ON privacy_notice_templates
    FOR EACH ROW EXECUTE FUNCTION protect_approved_notice_template();

DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'privacy_notice_templates',
        'privacy_notice_purposes',
        'privacy_notice_processing_activities',
        'privacy_notice_translations',
        'privacy_notice_reviews',
        'privacy_notice_acknowledgements',
        'privacy_notice_notifications'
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
