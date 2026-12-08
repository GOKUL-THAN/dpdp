ALTER TABLE employees
    DROP CONSTRAINT IF EXISTS employees_department_scope_fk,
    DROP CONSTRAINT IF EXISTS employees_branch_scope_fk,
    DROP CONSTRAINT IF EXISTS employees_organisation_tenant_fk;

ALTER TABLE departments
    DROP CONSTRAINT IF EXISTS departments_parent_scope_fk,
    DROP CONSTRAINT IF EXISTS departments_branch_scope_fk,
    DROP CONSTRAINT IF EXISTS departments_organisation_tenant_fk;

ALTER TABLE branches
    DROP CONSTRAINT IF EXISTS branches_organisation_tenant_fk;

ALTER TABLE organisations
    DROP CONSTRAINT IF EXISTS organisations_parent_tenant_fk;
