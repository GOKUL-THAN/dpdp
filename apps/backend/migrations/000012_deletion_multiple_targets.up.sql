DO $$
DECLARE
    constraint_name TEXT;
BEGIN
    FOR constraint_name IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = 'deletion_request_targets'::regclass
          AND contype = 'u'
          AND pg_get_constraintdef(oid) =
              'UNIQUE (tenant_id, organisation_id, request_id, connector_id)'
    LOOP
        EXECUTE format('ALTER TABLE deletion_request_targets DROP CONSTRAINT %I', constraint_name);
    END LOOP;
END $$;

ALTER TABLE deletion_request_targets
    ADD CONSTRAINT deletion_request_targets_resource_unique
    UNIQUE (tenant_id, organisation_id, request_id, connector_id, resource_hash);
