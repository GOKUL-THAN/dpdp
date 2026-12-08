# Database Design

This document combines a conceptual target model with implementation notes. The ER model and
entity lists below are not generated from the SQL migrations and must not be read as proof that
every listed entity or relationship exists in the deployed schema.

## Intended PostgreSQL Strategy

PostgreSQL is the transactional system of record. Logical schemas or separate databases may be used by region. pgvector is used for approved embeddings.

## Implemented migration inventory

The repository currently contains versioned PostgreSQL migrations `000001` through `000026`,
with paired up/down scripts. Migration `000026` adds tenant-scoped hierarchy foreign keys.
The migrations compile as repository files, but no live PostgreSQL migration execution or
up/down validation was performed for this review. The SQL files, not the conceptual entity list,
define the actual schema.

## Mandatory Tenant Columns

Tenant-owned tables contain:

- `id`
- `tenant_id`
- `organisation_id`
- `created_at`
- `created_by`
- `updated_at`
- `updated_by`

Additional tables such as immutable events contain no update or delete application operations.

## Core ER Model

```mermaid
erDiagram
  TENANT ||--o{ ORGANISATION : contains
  ORGANISATION ||--o{ ORGANISATION_UNIT : contains
  TENANT ||--o{ USER : has
  USER }o--o{ ROLE : receives
  ROLE }o--o{ PERMISSION : includes

  ORGANISATION ||--o{ JURISDICTION_CONTEXT : operates_in
  JURISDICTION ||--o{ REGULATION : governs
  REGULATION ||--o{ REGULATION_VERSION : has
  REGULATION_VERSION ||--o{ LEGAL_PROVISION : contains
  ORGANISATION ||--o{ APPLICABILITY_DECISION : receives

  ORGANISATION ||--o{ PROCESSING_ACTIVITY : defines
  ORGANISATION ||--o{ DATA_ASSET : owns
  PROCESSING_ACTIVITY }o--o{ DATA_ASSET : processes
  SYSTEM ||--o{ DATA_ASSET : exposes

  SUBJECT ||--o{ CONSENT_EVENT : creates
  PROCESSING_ACTIVITY ||--o{ CONSENT_EVENT : requires
  SUBJECT ||--o{ RIGHTS_REQUEST : submits
  RIGHTS_REQUEST ||--o{ RIGHTS_REQUEST_EVENT : records

  PROCESSING_ACTIVITY ||--o{ RETENTION_RULE : uses
  RETENTION_RULE ||--o{ DELETION_JOB : generates
  LEGAL_HOLD ||--o{ DELETION_JOB : protects

  VENDOR ||--o{ VENDOR_ASSESSMENT : has
  PROCESSING_ACTIVITY }o--o{ VENDOR : uses
  PROCESSING_ACTIVITY ||--o{ DATA_TRANSFER : involves

  PROCESSING_ACTIVITY ||--o{ PRIVACY_ASSESSMENT : receives
  ORGANISATION ||--o{ INCIDENT : owns
  CONTROL ||--o{ CONTROL_EVALUATION : receives
  CONTROL_EVALUATION ||--o{ EVIDENCE : supports
  AUDIT ||--o{ AUDIT_FINDING : contains
```

## Tenant and Residency Entities

- `tenant`
- `organisation`
- `organisation_unit`
- `region`
- `region_policy`
- `jurisdiction_context`
- `data_residency_assignment`

## Identity Entities

- `user`
- `role`
- `permission`
- `user_role`
- `identity_session`
- `service_identity`
- `api_key`

## Regulatory Entities

- `jurisdiction`
- `regulation`
- `regulation_version`
- `legal_provision`
- `applicability_rule`
- `applicability_decision`
- `regulatory_source`
- `amendment`
- `regulatory_change`
- `regulatory_review`

## Privacy Operation Entities

- `system`
- `system_connection`
- `data_asset`
- `data_category`
- `data_subject_category`
- `processing_activity`
- `processing_activity_version`
- `consent_record`
- `consent_event`
- `legal_basis`
- `privacy_notice`
- `privacy_notice_version`
- `rights_request`
- `rights_request_event`
- `retention_rule`
- `retention_schedule`
- `legal_hold`
- `deletion_job`
- `deletion_result`

## Governance Entities

- `vendor`
- `subprocessor`
- `vendor_assessment`
- `contract`
- `data_transfer`
- `transfer_mechanism`
- `privacy_assessment`
- `assessment_response`
- `assessment_decision`
- `incident`
- `breach_assessment`
- `notification`
- `control`
- `control_evaluation`
- `evidence`
- `audit`
- `audit_finding`

## Workflow and Platform Entities

- `workflow_definition`
- `workflow_instance`
- `task`
- `task_assignment`
- `workflow_event`
- `integration`
- `integration_secret_reference`
- `integration_run`
- `notification`
- `audit_event`
- `audit_event_hash`

## Indexing Strategy

Mandatory indexes include:

- `(tenant_id, organisation_id, id)`
- Foreign-key tenant pairs.
- Effective date ranges for regulatory records.
- State and due-date fields for workflows and rights.
- Consent subject and purpose indexes.
- Deletion schedule and hold indexes.
- Evidence and audit correlation identifiers.

No public API identifier should expose the ability to infer tenant data.

## Row-level security

The following is the intended isolation boundary. Static and in-memory tests are not sufficient
to prove that deployed RLS policies are correct or enabled.

RLS is a minimum database restriction, not a substitute for application authorization:

1. Application obtains verified tenant context.
2. Database transaction sets tenant context.
3. RLS filters tenant-owned records.
4. Repository uses organization filters where required.
5. Sensitive operations run with least-privilege database roles.

Live verification of policies, role privileges, migration ordering, and cross-tenant SQL behavior
requires a provisioned PostgreSQL instance and remains outstanding.

## Retention

Operational records retain according to tenant policy and applicable law. Audit evidence and formal legal decisions receive separately defined retention. Append-only event data must remain queryable while its retention period is active.

## Migration Rules

- Forward-only production migrations.
- Backward-compatible additive changes.
- Explicit RLS policy changes.
- Tenant-data backfills through bounded jobs.
- Migration dry-runs and rollback plans.
