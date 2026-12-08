CREATE TYPE tenant_status AS ENUM ('trial', 'active', 'suspended', 'cancelled');
CREATE TYPE employee_status AS ENUM ('invited', 'active', 'inactive', 'terminated');
CREATE TYPE membership_status AS ENUM ('invited', 'active', 'suspended');

CREATE TABLE subscription_plans (
    id UUID PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    max_organisations INTEGER,
    max_branches INTEGER,
    max_departments INTEGER,
    max_employees INTEGER,
    features JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO subscription_plans (id, code, name, max_organisations, max_branches, max_departments, max_employees, features) VALUES
    ('00000000-0000-4000-8000-000000000001', 'starter', 'Starter', 1, 5, 20, 50,
     '{"data_inventory":true,"consent":true,"rights":true,"ai":false}'::jsonb),
    ('00000000-0000-4000-8000-000000000002', 'enterprise', 'Enterprise', NULL, NULL, NULL, NULL,
     '{"data_inventory":true,"consent":true,"rights":true,"ai":true,"regional_residency":true,"advanced_reporting":true}'::jsonb);

CREATE TABLE tenants (
    id UUID PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    status tenant_status NOT NULL DEFAULT 'trial',
    subscription_plan_id UUID NOT NULL REFERENCES subscription_plans(id),
    primary_country CHAR(2),
    primary_region TEXT,
    configuration JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tenant_feature_entitlements (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    feature_code TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT false,
    source TEXT NOT NULL,
    configuration JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, feature_code)
);

CREATE TABLE organisations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    parent_organisation_id UUID REFERENCES organisations(id),
    legal_name TEXT NOT NULL,
    display_name TEXT NOT NULL,
    industry_code TEXT,
    industry_name TEXT,
    country CHAR(2),
    jurisdiction_codes TEXT[] NOT NULL DEFAULT '{}',
    company_number TEXT,
    tax_id TEXT,
    website TEXT,
    address JSONB NOT NULL DEFAULT '{}'::jsonb,
    configuration JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id)
);

CREATE TABLE tenant_memberships (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    organisation_id UUID NOT NULL REFERENCES organisations(id) ON DELETE CASCADE,
    user_subject TEXT NOT NULL,
    role TEXT NOT NULL,
    status membership_status NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, organisation_id, user_subject)
);

CREATE TABLE branches (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    organisation_id UUID NOT NULL REFERENCES organisations(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    code TEXT,
    country CHAR(2),
    jurisdiction_codes TEXT[] NOT NULL DEFAULT '{}',
    address JSONB NOT NULL DEFAULT '{}'::jsonb,
    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE TABLE departments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    organisation_id UUID NOT NULL REFERENCES organisations(id) ON DELETE CASCADE,
    parent_department_id UUID REFERENCES departments(id),
    name TEXT NOT NULL,
    code TEXT,
    branch_id UUID REFERENCES branches(id),
    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE TABLE employees (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    organisation_id UUID NOT NULL REFERENCES organisations(id) ON DELETE CASCADE,
    department_id UUID REFERENCES departments(id),
    branch_id UUID REFERENCES branches(id),
    external_identity_subject TEXT,
    email TEXT NOT NULL,
    first_name TEXT,
    last_name TEXT,
    job_title TEXT,
    status employee_status NOT NULL DEFAULT 'invited',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, organisation_id, id)
);

CREATE INDEX idx_organisations_tenant ON organisations(tenant_id);
CREATE INDEX idx_memberships_subject ON tenant_memberships(user_subject);
CREATE INDEX idx_branches_tenant_org ON branches(tenant_id, organisation_id);
CREATE INDEX idx_departments_tenant_org ON departments(tenant_id, organisation_id);
CREATE INDEX idx_employees_tenant_org ON employees(tenant_id, organisation_id);
CREATE INDEX idx_employees_department ON employees(department_id);

ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_feature_entitlements ENABLE ROW LEVEL SECURITY;
ALTER TABLE organisations ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE branches ENABLE ROW LEVEL SECURITY;
ALTER TABLE departments ENABLE ROW LEVEL SECURITY;
ALTER TABLE employees ENABLE ROW LEVEL SECURITY;

ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_feature_entitlements FORCE ROW LEVEL SECURITY;
ALTER TABLE organisations FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_memberships FORCE ROW LEVEL SECURITY;
ALTER TABLE branches FORCE ROW LEVEL SECURITY;
ALTER TABLE departments FORCE ROW LEVEL SECURITY;
ALTER TABLE employees FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_tenants ON tenants
    USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY tenant_isolation_entitlements ON tenant_feature_entitlements
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY tenant_isolation_organisations ON organisations
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY tenant_isolation_memberships ON tenant_memberships
    USING (
        tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        OR user_subject = NULLIF(current_setting('app.user_subject', true), '')
    )
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY tenant_isolation_branches ON branches
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY tenant_isolation_departments ON departments
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY tenant_isolation_employees ON employees
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
