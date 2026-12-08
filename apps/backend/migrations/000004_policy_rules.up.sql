CREATE TABLE policy_rule_versions (
    id UUID PRIMARY KEY,
    rule_key TEXT NOT NULL,
    jurisdiction_code CHAR(2) REFERENCES jurisdictions(code),
    industry_code TEXT,
    version_label TEXT NOT NULL,
    effective_from DATE,
    effective_to DATE,
    priority INTEGER NOT NULL DEFAULT 100,
    conflict_key TEXT,
    applicability_conditions JSONB NOT NULL DEFAULT '{}'::jsonb,
    exemptions JSONB NOT NULL DEFAULT '[]'::jsonb,
    legal_exceptions JSONB NOT NULL DEFAULT '[]'::jsonb,
    dependencies TEXT[] NOT NULL DEFAULT '{}',
    technical_expression JSONB NOT NULL DEFAULT '{}'::jsonb,
    obligation_template JSONB NOT NULL DEFAULT '{}'::jsonb,
    enforcement_action TEXT,
    legal_interpretation TEXT,
    policy_as_code JSONB NOT NULL DEFAULT '{}'::jsonb,
    policy_document_url TEXT,
    source_urls TEXT[] NOT NULL DEFAULT '{}',
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'draft',
    superseded_by UUID REFERENCES policy_rule_versions(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (rule_key, version_label)
);

CREATE TABLE policy_rule_tests (
    id UUID PRIMARY KEY,
    rule_id UUID NOT NULL REFERENCES policy_rule_versions(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    input JSONB NOT NULL DEFAULT '{}'::jsonb,
    expected_outcome TEXT NOT NULL,
    expected_obligation_key TEXT,
    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE policy_rule_test_runs (
    id UUID PRIMARY KEY,
    rule_id UUID NOT NULL REFERENCES policy_rule_versions(id) ON DELETE CASCADE,
    test_id UUID NOT NULL REFERENCES policy_rule_tests(id) ON DELETE CASCADE,
    tenant_id UUID,
    passed BOOLEAN NOT NULL,
    actual_outcome TEXT,
    actual_obligation_key TEXT,
    trace JSONB NOT NULL DEFAULT '{}'::jsonb,
    run_by TEXT,
    run_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE policy_evaluation_results (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    processing_activity_id UUID,
    jurisdiction_code CHAR(2),
    industry_code TEXT,
    as_of_date DATE NOT NULL,
    input_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    applied_rule_ids UUID[] NOT NULL DEFAULT '{}',
    generated_obligation_ids UUID[] NOT NULL DEFAULT '{}',
    conflict_resolution JSONB NOT NULL DEFAULT '{}'::jsonb,
    trace JSONB NOT NULL DEFAULT '{}'::jsonb,
    evaluated_by TEXT,
    evaluated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE policy_rule_rollbacks (
    id UUID PRIMARY KEY,
    rule_key TEXT NOT NULL,
    from_version_id UUID NOT NULL REFERENCES policy_rule_versions(id),
    to_version_id UUID NOT NULL REFERENCES policy_rule_versions(id),
    reason TEXT,
    approved_by TEXT,
    approved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_policy_rules_jurisdiction ON policy_rule_versions(jurisdiction_code);
CREATE INDEX idx_policy_rules_key_status ON policy_rule_versions(rule_key,status);
CREATE INDEX idx_policy_evaluations_tenant ON policy_evaluation_results(tenant_id);
CREATE INDEX idx_policy_tests_rule ON policy_rule_tests(rule_id);

ALTER TABLE policy_rule_test_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE policy_evaluation_results ENABLE ROW LEVEL SECURITY;
ALTER TABLE policy_rule_rollbacks ENABLE ROW LEVEL SECURITY;

ALTER TABLE policy_rule_test_runs FORCE ROW LEVEL SECURITY;
ALTER TABLE policy_evaluation_results FORCE ROW LEVEL SECURITY;
ALTER TABLE policy_rule_rollbacks FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_policy_test_runs ON policy_rule_test_runs
    USING (tenant_id IS NULL OR tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id IS NULL OR tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_policy_evaluations ON policy_evaluation_results
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_policy_rollbacks ON policy_rule_rollbacks
    USING (true)
    WITH CHECK (true);

CREATE OR REPLACE FUNCTION require_approved_policy_activation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'active' AND NEW.review_status <> 'approved' THEN
        RAISE EXCEPTION 'policy rule activation requires approved legal review';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER policy_rule_activation_guard
BEFORE INSERT OR UPDATE OF status, review_status ON policy_rule_versions
FOR EACH ROW EXECUTE FUNCTION require_approved_policy_activation();
