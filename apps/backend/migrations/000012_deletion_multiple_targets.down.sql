ALTER TABLE deletion_request_targets
    DROP CONSTRAINT IF EXISTS deletion_request_targets_resource_unique;

ALTER TABLE deletion_request_targets
    ADD CONSTRAINT deletion_request_targets_connector_unique
    UNIQUE (tenant_id, organisation_id, request_id, connector_id);
