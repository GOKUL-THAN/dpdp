CREATE TABLE jurisdictions (
    code CHAR(2) PRIMARY KEY,
    name TEXT NOT NULL,
    region TEXT,
    status TEXT NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO jurisdictions (code, name, region) VALUES
    ('IN','India','Asia-Pacific'),
    ('EU','European Union','Europe'),
    ('GB','United Kingdom','Europe'),
    ('US','United States','North America'),
    ('BR','Brazil','Latin America'),
    ('SG','Singapore','Asia-Pacific'),
    ('AU','Australia','Asia-Pacific'),
    ('JP','Japan','Asia-Pacific'),
    ('CN','China','Asia-Pacific'),
    ('KR','South Korea','Asia-Pacific'),
    ('TH','Thailand','Asia-Pacific'),
    ('ID','Indonesia','Asia-Pacific'),
    ('MY','Malaysia','Asia-Pacific'),
    ('PH','Philippines','Asia-Pacific'),
    ('AE','United Arab Emirates','Middle East'),
    ('SA','Saudi Arabia','Middle East'),
    ('ZA','South Africa','Africa'),
    ('KE','Kenya','Africa'),
    ('NG','Nigeria','Africa'),
    ('CA','Canada','North America');

CREATE TABLE regulatory_authorities (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    name TEXT NOT NULL,
    official_url TEXT,
    active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE official_legal_sources (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    authority_id UUID REFERENCES regulatory_authorities(id),
    title TEXT NOT NULL,
    source_type TEXT NOT NULL,
    official_url TEXT NOT NULL,
    language_code CHAR(2) NOT NULL DEFAULT 'en',
    verified BOOLEAN NOT NULL DEFAULT false,
    verified_by TEXT,
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (jurisdiction_code, official_url)
);

INSERT INTO regulatory_authorities (id, jurisdiction_code, name, official_url) VALUES
    ('10000000-0000-4000-8000-000000000001','IN','India Ministry of Electronics and Information Technology','https://www.meity.gov.in/'),
    ('10000000-0000-4000-8000-000000000002','EU','EUR-Lex / European Union','https://eur-lex.europa.eu/homepage.html'),
    ('10000000-0000-4000-8000-000000000003','GB','UK Information Commissioner''s Office','https://ico.org.uk/'),
    ('10000000-0000-4000-8000-000000000004','US','California Legislative Information','https://leginfo.legislature.ca.gov/'),
    ('10000000-0000-4000-8000-000000000005','BR','Brazil National Data Protection Authority','https://www.gov.br/anpd/'),
    ('10000000-0000-4000-8000-000000000006','SG','Singapore Personal Data Protection Commission','https://www.pdpc.gov.sg/'),
    ('10000000-0000-4000-8000-000000000007','AU','Australian Office of the Australian Information Commissioner','https://www.oaic.gov.au/'),
    ('10000000-0000-4000-8000-000000000008','JP','Japan Personal Information Protection Commission','https://www.ppc.go.jp/en/'),
    ('10000000-0000-4000-8000-000000000009','CN','Cyberspace Administration of China','https://www.cac.gov.cn/'),
    ('10000000-0000-4000-8000-000000000010','KR','Personal Information Protection Commission of Korea','https://www.pipc.go.kr/eng/');

INSERT INTO official_legal_sources (id, jurisdiction_code, authority_id, title, source_type, official_url, verified) VALUES
    ('20000000-0000-4000-8000-000000000001','IN','10000000-0000-4000-8000-000000000001','Official India DPDP Act sources','official_law','https://www.meity.gov.in/data-protection-framework',true),
    ('20000000-0000-4000-8000-000000000002','EU','10000000-0000-4000-8000-000000000002','EUR-Lex GDPR','official_law','https://eur-lex.europa.eu/eli/reg/2016/679/oj',true),
    ('20000000-0000-4000-8000-000000000003','GB','10000000-0000-4000-8000-000000000003','ICO UK GDPR guidance','official_guidance','https://ico.org.uk/for-organisations/uk-gdpr-guidance-and-resources/',true),
    ('20000000-0000-4000-8000-000000000004','US','10000000-0000-4000-8000-000000000004','California Consumer Privacy Act and CPRA','official_law','https://leginfo.legislature.ca.gov/faces/codes_displayText.xhtml?division=3.&chapter=1.&part=4&lawCode=CIV',true),
    ('20000000-0000-4000-8000-000000000005','BR','10000000-0000-4000-8000-000000000005','Brazil LGPD official source','official_law','https://www.gov.br/anpd/pt-br/centrais-de-conteudo/outros-documentos-legais-e-regulamentares',true),
    ('20000000-0000-4000-8000-000000000006','SG','10000000-0000-4000-8000-000000000006','Singapore PDPA official source','official_law','https://sso.agc.gov.sg/Act/PDPA2012',true),
    ('20000000-0000-4000-8000-000000000007','AU','10000000-0000-4000-8000-000000000007','Australian Privacy Act official source','official_law','https://www.legislation.gov.au/C2004A03712/latest/text',true),
    ('20000000-0000-4000-8000-000000000008','JP','10000000-0000-4000-8000-000000000008','Japan APPI official source','official_law','https://www.ppc.go.jp/en/laws/',true),
    ('20000000-0000-4000-8000-000000000009','CN','10000000-0000-4000-8000-000000000009','China PIPL official source','official_law','https://www.cac.gov.cn/2021-08/20/c_1631050028355286.htm',true),
    ('20000000-0000-4000-8000-000000000010','KR','10000000-0000-4000-8000-000000000010','South Korea PIPA official source','official_law','https://www.pipc.go.kr/eng/contents.do?schM=View&schBbsCode=E01&schNttNo=E01010000',true);

INSERT INTO regulations (id, jurisdiction_code, authority_id, official_source_id, name, short_name, regulation_type, status) VALUES
    ('30000000-0000-4000-8000-000000000001','IN','10000000-0000-4000-8000-000000000001','20000000-0000-4000-8000-000000000001','Digital Personal Data Protection Act','DPDP','law','catalogued'),
    ('30000000-0000-4000-8000-000000000002','EU','10000000-0000-4000-8000-000000000002','20000000-0000-4000-8000-000000000002','General Data Protection Regulation','GDPR','law','catalogued'),
    ('30000000-0000-4000-8000-000000000003','GB','10000000-0000-4000-8000-000000000003','20000000-0000-4000-8000-000000000003','UK GDPR','UK GDPR','law','catalogued'),
    ('30000000-0000-4000-8000-000000000004','US','10000000-0000-4000-8000-000000000004','20000000-0000-4000-8000-000000000004','California Consumer Privacy Act / CPRA','CCPA-CPRA','state_law','catalogued'),
    ('30000000-0000-4000-8000-000000000005','BR','10000000-0000-4000-8000-000000000005','20000000-0000-4000-8000-000000000005','Lei Geral de Proteção de Dados','LGPD','law','catalogued'),
    ('30000000-0000-4000-8000-000000000006','SG','10000000-0000-4000-8000-000000000006','20000000-0000-4000-8000-000000000006','Personal Data Protection Act','PDPA','law','catalogued'),
    ('30000000-0000-4000-8000-000000000007','AU','10000000-0000-4000-8000-000000000007','20000000-0000-4000-8000-000000000007','Privacy Act','Privacy Act','law','catalogued'),
    ('30000000-0000-4000-8000-000000000008','JP','10000000-0000-4000-8000-000000000008','20000000-0000-4000-8000-000000000008','Act on Protection of Personal Information','APPI','law','catalogued'),
    ('30000000-0000-4000-8000-000000000009','CN','10000000-0000-4000-8000-000000000009','20000000-0000-4000-8000-000000000009','Personal Information Protection Law','PIPL','law','catalogued'),
    ('30000000-0000-4000-8000-000000000010','KR','10000000-0000-4000-8000-000000000010','20000000-0000-4000-8000-000000000010','Personal Information Protection Act','PIPA','law','catalogued');

CREATE TABLE regulations (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    authority_id UUID REFERENCES regulatory_authorities(id),
    official_source_id UUID REFERENCES official_legal_sources(id),
    name TEXT NOT NULL,
    short_name TEXT,
    regulation_type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'catalogued',
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    publication_date DATE,
    effective_date DATE,
    expiry_date DATE,
    repeal_date DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulation_versions (
    id UUID PRIMARY KEY,
    regulation_id UUID NOT NULL REFERENCES regulations(id) ON DELETE CASCADE,
    version_label TEXT NOT NULL,
    official_source_id UUID REFERENCES official_legal_sources(id),
    document_url TEXT,
    document_sha256 CHAR(64),
    publication_date DATE,
    effective_date DATE,
    expiry_date DATE,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'draft',
    amendment_of UUID REFERENCES regulation_versions(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (regulation_id, version_label)
);

CREATE TABLE legal_provisions (
    id UUID PRIMARY KEY,
    regulation_version_id UUID NOT NULL REFERENCES regulation_versions(id) ON DELETE CASCADE,
    provision_key TEXT,
    provision_label TEXT,
    official_url TEXT,
    source_text_excerpt TEXT,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'draft',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulation_amendments (
    id UUID PRIMARY KEY,
    regulation_id UUID NOT NULL REFERENCES regulations(id) ON DELETE CASCADE,
    from_version_id UUID REFERENCES regulation_versions(id),
    to_version_id UUID REFERENCES regulation_versions(id),
    amendment_source_id UUID REFERENCES official_legal_sources(id),
    title TEXT NOT NULL,
    publication_date DATE,
    effective_date DATE,
    repealed BOOLEAN NOT NULL DEFAULT false,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE applicability_rules (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    regulation_id UUID REFERENCES regulations(id),
    industry_code TEXT,
    rule_key TEXT NOT NULL,
    conditions JSONB NOT NULL DEFAULT '{}'::jsonb,
    obligation_template JSONB NOT NULL DEFAULT '{}'::jsonb,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'draft',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (jurisdiction_code, rule_key)
);

CREATE TABLE regulatory_reviews (
    id UUID PRIMARY KEY,
    target_type TEXT NOT NULL,
    target_id UUID NOT NULL,
    reviewer_subject TEXT,
    decision TEXT,
    rationale TEXT,
    evidence_url TEXT,
    decided_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_changes (
    id UUID PRIMARY KEY,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    regulation_id UUID REFERENCES regulations(id),
    source_id UUID REFERENCES official_legal_sources(id),
    change_type TEXT NOT NULL,
    detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    summary TEXT,
    review_status TEXT NOT NULL DEFAULT 'draft',
    approved_by TEXT,
    approved_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'open',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tenant_applicability_assessments (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    industry_code TEXT,
    regulation_id UUID REFERENCES regulations(id),
    applicable BOOLEAN,
    confidence TEXT,
    evidence JSONB NOT NULL DEFAULT '{}'::jsonb,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_obligations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    regulation_id UUID REFERENCES regulations(id),
    provision_id UUID REFERENCES legal_provisions(id),
    obligation_key TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT,
    source_url TEXT,
    review_status TEXT NOT NULL DEFAULT 'draft',
    reviewed_by TEXT,
    reviewed_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'draft',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_deadlines (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    obligation_id UUID REFERENCES regulatory_obligations(id),
    jurisdiction_code CHAR(2) NOT NULL REFERENCES jurisdictions(code),
    title TEXT NOT NULL,
    due_date DATE,
    recurring_rule TEXT,
    status TEXT NOT NULL DEFAULT 'open',
    source_url TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE regulatory_change_notifications (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    organisation_id UUID,
    change_id UUID NOT NULL REFERENCES regulatory_changes(id),
    recipient_subject TEXT,
    channel TEXT NOT NULL DEFAULT 'in_app',
    status TEXT NOT NULL DEFAULT 'pending',
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_regulations_jurisdiction ON regulations(jurisdiction_code);
CREATE INDEX idx_versions_regulation ON regulation_versions(regulation_id);
CREATE INDEX idx_provisions_version ON legal_provisions(regulation_version_id);
CREATE INDEX idx_assessments_tenant ON tenant_applicability_assessments(tenant_id);
CREATE INDEX idx_obligations_tenant ON regulatory_obligations(tenant_id);
CREATE INDEX idx_deadlines_tenant ON regulatory_deadlines(tenant_id);
CREATE INDEX idx_changes_status ON regulatory_changes(status);

ALTER TABLE tenant_applicability_assessments ENABLE ROW LEVEL SECURITY;
ALTER TABLE regulatory_obligations ENABLE ROW LEVEL SECURITY;
ALTER TABLE regulatory_deadlines ENABLE ROW LEVEL SECURITY;
ALTER TABLE regulatory_change_notifications ENABLE ROW LEVEL SECURITY;

ALTER TABLE tenant_applicability_assessments FORCE ROW LEVEL SECURITY;
ALTER TABLE regulatory_obligations FORCE ROW LEVEL SECURITY;
ALTER TABLE regulatory_deadlines FORCE ROW LEVEL SECURITY;
ALTER TABLE regulatory_change_notifications FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_isolation_assessments ON tenant_applicability_assessments
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_obligations ON regulatory_obligations
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_deadlines ON regulatory_deadlines
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_isolation_notifications ON regulatory_change_notifications
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE OR REPLACE FUNCTION require_approved_activation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status IN ('active','approved','published') AND NEW.review_status <> 'approved' THEN
        RAISE EXCEPTION 'activation requires approved legal review';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER regulation_version_activation_guard
BEFORE INSERT OR UPDATE OF status, review_status ON regulation_versions
FOR EACH ROW EXECUTE FUNCTION require_approved_activation();

CREATE TRIGGER regulation_activation_guard
BEFORE INSERT OR UPDATE OF status, review_status ON regulations
FOR EACH ROW EXECUTE FUNCTION require_approved_activation();

CREATE TRIGGER legal_provision_activation_guard
BEFORE INSERT OR UPDATE OF status, review_status ON legal_provisions
FOR EACH ROW EXECUTE FUNCTION require_approved_activation();

CREATE TRIGGER applicability_rule_activation_guard
BEFORE INSERT OR UPDATE OF status, review_status ON applicability_rules
FOR EACH ROW EXECUTE FUNCTION require_approved_activation();

CREATE TRIGGER regulatory_obligation_activation_guard
BEFORE INSERT OR UPDATE OF status, review_status ON regulatory_obligations
FOR EACH ROW EXECUTE FUNCTION require_approved_activation();
