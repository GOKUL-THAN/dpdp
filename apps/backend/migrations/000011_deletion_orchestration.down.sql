DO $$
DECLARE
    table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'deletion_events','deletion_certificates','deletion_backup_expiry','deletion_attempts',
        'deletion_jobs','deletion_approvals','deletion_request_targets','deletion_requests','deletion_connectors'
    ] LOOP
        EXECUTE format('DROP TABLE IF EXISTS %I CASCADE', table_name);
    END LOOP;
END $$;

DROP FUNCTION IF EXISTS prevent_deletion_audit_mutation();
