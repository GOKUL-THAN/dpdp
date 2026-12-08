DO $$
DECLARE
    table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'retention_events','retention_notifications','retention_decisions','retention_exceptions',
        'retention_lifecycle','retention_hold_reviews','retention_legal_holds',
        'retention_policy_reviews','retention_policy_rules','retention_policies'
    ] LOOP
        EXECUTE format('DROP TABLE IF EXISTS %I CASCADE', table_name);
    END LOOP;
END $$;

DROP FUNCTION IF EXISTS prevent_retention_rule_mutation_after_review();
DROP FUNCTION IF EXISTS protect_retention_lifecycle_scope();
DROP FUNCTION IF EXISTS protect_retention_exception();
DROP FUNCTION IF EXISTS protect_retention_hold();
DROP FUNCTION IF EXISTS protect_retention_policy();
DROP FUNCTION IF EXISTS prevent_retention_record_delete();
DROP FUNCTION IF EXISTS prevent_retention_audit_mutation();
