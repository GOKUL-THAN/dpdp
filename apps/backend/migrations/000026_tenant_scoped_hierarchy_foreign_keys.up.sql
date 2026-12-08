ALTER TABLE organisations
    ADD CONSTRAINT organisations_parent_tenant_fk
        FOREIGN KEY (tenant_id,parent_organisation_id)
        REFERENCES organisations(tenant_id,id);

ALTER TABLE branches
    ADD CONSTRAINT branches_organisation_tenant_fk
        FOREIGN KEY (tenant_id,organisation_id)
        REFERENCES organisations(tenant_id,id)
        ON DELETE CASCADE;

ALTER TABLE departments
    ADD CONSTRAINT departments_organisation_tenant_fk
        FOREIGN KEY (tenant_id,organisation_id)
        REFERENCES organisations(tenant_id,id)
        ON DELETE CASCADE,
    ADD CONSTRAINT departments_branch_scope_fk
        FOREIGN KEY (tenant_id,organisation_id,branch_id)
        REFERENCES branches(tenant_id,organisation_id,id),
    ADD CONSTRAINT departments_parent_scope_fk
        FOREIGN KEY (tenant_id,organisation_id,parent_department_id)
        REFERENCES departments(tenant_id,organisation_id,id);

ALTER TABLE employees
    ADD CONSTRAINT employees_organisation_tenant_fk
        FOREIGN KEY (tenant_id,organisation_id)
        REFERENCES organisations(tenant_id,id)
        ON DELETE CASCADE,
    ADD CONSTRAINT employees_branch_scope_fk
        FOREIGN KEY (tenant_id,organisation_id,branch_id)
        REFERENCES branches(tenant_id,organisation_id,id),
    ADD CONSTRAINT employees_department_scope_fk
        FOREIGN KEY (tenant_id,organisation_id,department_id)
        REFERENCES departments(tenant_id,organisation_id,id);
