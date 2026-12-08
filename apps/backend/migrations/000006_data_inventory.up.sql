CREATE TABLE personal_data_categories (
    id UUID PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT,
    sensitivity_default TEXT NOT NULL DEFAULT 'personal',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO personal_data_categories (id, code, name, description, sensitivity_default) VALUES
    ('60000000-0000-4000-8000-000000000001','identity','Identity data','Configurable personal data category','personal'),
    ('60000000-0000-4000-8000-000000000002','contact','Contact data','Configurable personal data category','personal'),
    ('60000000-0000-4000-8000-000000000003','financial','Financial data','Configurable personal data category','sensitive'),
    ('60000000-0000-4000-8000-000000000004','health','Health data','Configurable personal data category','sensitive'),
    ('60000000-0000-4000-8000-000000000005','biometric','Biometric data','Configurable personal data category','highly_sensitive'),
    ('60000000-0000-4000-8000-000000000006','location','Location data','Configurable personal data category','sensitive'),
    ('60000000-0000-4000-8000-000000000007','employment','Employment data','Configurable personal data category','personal'),
    ('60000000-0000-4000-8000-000000000008','online_identifier','Online identifiers','Configurable personal data category','personal');

CREATE TABLE tenant_classification_schemes (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    jurisdiction_code CHAR(2) NOT NULL,
    scheme_code TEXT NOT NULL,
    scheme_name TEXT NOT NULL,
    classification_levels TEXT[] NOT NULL DEFAULT '{}',
    category_mappings JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, jurisdiction_code, scheme_code),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id)
);

CREATE TABLE data_inventory_assets (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    asset_key TEXT,
    name TEXT NOT NULL,
    description TEXT,
    asset_type TEXT NOT NULL DEFAULT 'dataset',
    data_owner_subject TEXT,
    source_system TEXT NOT NULL,
    source_type TEXT NOT NULL DEFAULT 'manual',
    storage_location TEXT,
    storage_region TEXT,
    processing_purpose TEXT,
    legal_basis TEXT,
    recipients JSONB NOT NULL DEFAULT '[]'::jsonb,
    category_codes TEXT[] NOT NULL DEFAULT '{}',
    sensitivity TEXT NOT NULL DEFAULT 'unclassified',
    jurisdiction_classifications JSONB NOT NULL DEFAULT '{}'::jsonb,
    jurisdiction_codes TEXT[] NOT NULL DEFAULT '{}',
    retention_period_days INTEGER,
    retention_description TEXT,
    record_count BIGINT,
    discovered_at TIMESTAMPTZ,
    last_classified_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'active',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT,
    updated_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, asset_key),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id)
);

CREATE TABLE data_asset_classification_history (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    asset_id UUID NOT NULL,
    previous_sensitivity TEXT,
    new_sensitivity TEXT NOT NULL,
    previous_jurisdiction_classifications JSONB NOT NULL DEFAULT '{}'::jsonb,
    new_jurisdiction_classifications JSONB NOT NULL DEFAULT '{}'::jsonb,
    category_codes TEXT[] NOT NULL DEFAULT '{}',
    classification_source TEXT NOT NULL,
    actor_subject TEXT,
    rationale TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, asset_id) REFERENCES data_inventory_assets(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE data_asset_lineage (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    from_asset_id UUID NOT NULL,
    to_asset_id UUID NOT NULL,
    relationship TEXT NOT NULL DEFAULT 'derived_from',
    description TEXT,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (from_asset_id <> to_asset_id),
    UNIQUE (tenant_id, from_asset_id, to_asset_id, relationship),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, from_asset_id) REFERENCES data_inventory_assets(tenant_id, organisation_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, organisation_id, to_asset_id) REFERENCES data_inventory_assets(tenant_id, organisation_id, id) ON DELETE CASCADE
);

CREATE TABLE data_discovery_integrations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    name TEXT NOT NULL,
    connector_type TEXT NOT NULL,
    source_system TEXT NOT NULL,
    configuration JSONB NOT NULL DEFAULT '{}'::jsonb,
    credential_reference TEXT,
    enabled BOOLEAN NOT NULL DEFAULT true,
    last_run_at TIMESTAMPTZ,
    created_by TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, organisation_id, id),
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id)
);

CREATE TABLE data_discovery_runs (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    organisation_id UUID NOT NULL,
    integration_id UUID,
    status TEXT NOT NULL DEFAULT 'pending',
    discovered_count INTEGER NOT NULL DEFAULT 0,
    created_count INTEGER NOT NULL DEFAULT 0,
    updated_count INTEGER NOT NULL DEFAULT 0,
    error_count INTEGER NOT NULL DEFAULT 0,
    summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_by TEXT,
    FOREIGN KEY (tenant_id, organisation_id) REFERENCES organisations(tenant_id, id),
    FOREIGN KEY (tenant_id, organisation_id, integration_id)
        REFERENCES data_discovery_integrations(tenant_id, organisation_id, id)
);

CREATE INDEX idx_inventory_tenant_org ON data_inventory_assets(tenant_id, organisation_id);
CREATE INDEX idx_inventory_categories ON data_inventory_assets USING gin(category_codes);
CREATE INDEX idx_inventory_jurisdictions ON data_inventory_assets USING gin(jurisdiction_codes);
CREATE INDEX idx_inventory_sensitivity ON data_inventory_assets(tenant_id, sensitivity);
CREATE INDEX idx_classification_history_asset ON data_asset_classification_history(tenant_id, asset_id, created_at DESC);
CREATE INDEX idx_lineage_tenant ON data_asset_lineage(tenant_id, organisation_id);

ALTER TABLE data_inventory_assets ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_asset_classification_history ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_asset_lineage ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_discovery_integrations ENABLE ROW LEVEL SECURITY;
ALTER TABLE data_discovery_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_classification_schemes ENABLE ROW LEVEL SECURITY;

ALTER TABLE data_inventory_assets FORCE ROW LEVEL SECURITY;
ALTER TABLE data_asset_classification_history FORCE ROW LEVEL SECURITY;
ALTER TABLE data_asset_lineage FORCE ROW LEVEL SECURITY;
ALTER TABLE data_discovery_integrations FORCE ROW LEVEL SECURITY;
ALTER TABLE data_discovery_runs FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_classification_schemes FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_inventory_assets ON data_inventory_assets
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_classification_history ON data_asset_classification_history
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_asset_lineage ON data_asset_lineage
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_discovery_integrations ON data_discovery_integrations
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_discovery_runs ON data_discovery_runs
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_classification_schemes ON tenant_classification_schemes
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
