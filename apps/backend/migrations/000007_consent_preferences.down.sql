DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'privacy_reconciliation_reports',
        'privacy_sync_attempts',
        'privacy_sync_tasks',
        'privacy_sync_destinations',
        'privacy_preferences',
        'privacy_consent_current',
        'privacy_consent_events',
        'privacy_notices',
        'privacy_jurisdiction_rules',
        'privacy_purposes'
    ]
    LOOP
        EXECUTE format('DROP TABLE IF EXISTS %I', table_name);
    END LOOP;
END $$;
DROP FUNCTION IF EXISTS reject_immutable_privacy_record_mutation();
DROP FUNCTION IF EXISTS protect_published_privacy_notice_version();
