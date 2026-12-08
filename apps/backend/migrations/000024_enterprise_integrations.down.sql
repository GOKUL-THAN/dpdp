DROP TRIGGER IF EXISTS data_discovery_audit_append_only ON data_discovery_audit_events;
DROP FUNCTION IF EXISTS prevent_data_discovery_audit_mutation();
DROP TABLE IF EXISTS data_discovery_audit_events;

DROP INDEX IF EXISTS data_discovery_runs_schedule_idempotency_idx;
DROP INDEX IF EXISTS data_discovery_runs_due_idx;
DROP INDEX IF EXISTS data_discovery_integrations_due_idx;

ALTER TABLE data_discovery_runs
    DROP CONSTRAINT IF EXISTS data_discovery_runs_attempt_count_check,
    DROP CONSTRAINT IF EXISTS data_discovery_runs_max_attempts_check,
    DROP CONSTRAINT IF EXISTS data_discovery_runs_status_check,
    DROP COLUMN IF EXISTS scheduled_for,
    DROP COLUMN IF EXISTS idempotency_key,
    DROP COLUMN IF EXISTS attempt_count,
    DROP COLUMN IF EXISTS max_attempts,
    DROP COLUMN IF EXISTS next_attempt_at,
    DROP COLUMN IF EXISTS lease_owner,
    DROP COLUMN IF EXISTS lease_expires_at,
    DROP COLUMN IF EXISTS report_hash,
    DROP COLUMN IF EXISTS last_error_code;

ALTER TABLE data_discovery_integrations
    DROP CONSTRAINT IF EXISTS data_discovery_integrations_schedule_check,
    DROP CONSTRAINT IF EXISTS data_discovery_integrations_attempts_check,
    DROP CONSTRAINT IF EXISTS data_discovery_integrations_health_check,
    DROP COLUMN IF EXISTS agent_subjects,
    DROP COLUMN IF EXISTS permissions,
    DROP COLUMN IF EXISTS schedule_interval_seconds,
    DROP COLUMN IF EXISTS max_attempts,
    DROP COLUMN IF EXISTS next_run_at,
    DROP COLUMN IF EXISTS last_health_status,
    DROP COLUMN IF EXISTS last_error_code,
    DROP COLUMN IF EXISTS updated_at;
