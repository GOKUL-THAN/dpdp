# Data deletion orchestration

The deletion module creates an auditable workflow for removing an exact inventory record from configured downstream systems. It does not infer a record from a broad query: SQL targets require one primary-key value, MongoDB targets require one document ID, and object-storage targets require a specific object version.

## Safety and authorization

- Creating connectors and requests, and reviewing requests, requires `privacy-admin`.
- A requester cannot approve their own request, and the deletion operator must be a different principal from both requester and reviewer. Approval creates idempotent jobs; it does not itself delete data.
- Processing requires the `deletion-operator` role. The API processes at most one due job per call; there is no background deletion scheduler.
- Before a provider is called, the job must belong to an approved, scheduled request. The worker re-evaluates retention in a transaction, including active, pending-review, and release-pending holds and pending exceptions. The transactional lifecycle lock serializes this check with hold creation.
- Each target carries a lifecycle correlation reference that must match the retention record, plus a separate exact connector-specific resource identifier. That cross-system mapping cannot be inferred by the platform: the requester supplies it, the independent reviewer sees the exact target before approval, and the worker revalidates the immutable mapping before execution.
- An unavailable retention store, missing/invalid eligibility decision, inactive connector, unconfigured provider, or missing certificate signer prevents provider deletion. Failures are explicit and retryable; no success-shaped fallback is used.
- Target mappings, audit events, approvals, attempts, and certificates are immutable or append-only. A verified certificate is issued only when every configured target has been verified absent.
- Certificates contain a SHA-256 content hash and an Ed25519 signature encoded as base64url. Distribute verification public keys and signer rotation metadata out-of-band; hashes do not anonymize low-entropy resource identifiers.

## Connectors and execution

The provider registry supports PostgreSQL, MySQL, MongoDB, AWS S3, Azure Blob, and custom providers. SQL adapters require a single-column primary key, an explicit `schema.table` allowlist, and a tenant column/value predicate on both deletion and verification. MongoDB adapters require an explicit `database.collection` allowlist and tenant field/value predicate. Object-storage adapters require an exact version and bucket/container allowlist, with an optional prefix boundary. Custom clients must enforce equivalent resource and tenant scopes. MongoDB, AWS, Azure, and custom clients are injected through provider interfaces; their SDK clients, secret resolution, and regional connection setup must be supplied by deployment-specific bootstrap code.

The default API bootstrap intentionally configures no deletion provider registry or certificate signer. As a result, deletion jobs fail closed and cannot issue provider calls until an operator explicitly configures trusted provider clients and a signing key. Connector credentials must be referenced through a secret manager; raw credentials are rejected from connector configuration. Do not expose deletion-capable credentials to the API process unless the deployment has approved its execution controls.

Retries use bounded exponential backoff and stop after the configured attempt limit. Reconciliation checks whether the exact resource is already absent before repeating an idempotent delete. Backup references and expiry dates are tracked for reporting. `POST /api/v1/deletion/backups/check` marks elapsed dates as `expired` and records an audit event; this is not backup-content verification. The system does not delete or independently verify backup contents. A certificate describes only configured targets and must not be interpreted as proof that backups or undiscovered copies are gone.

## API

All routes are tenant-scoped and require authentication:

- `GET|POST /api/v1/deletion/connectors`
- `POST /api/v1/deletion/connectors/active`
- `GET|POST /api/v1/deletion/requests`
- `POST /api/v1/deletion/requests/review`
- `GET /api/v1/deletion/jobs`
- `POST /api/v1/deletion/jobs/process`
- `GET /api/v1/deletion/attempts`
- `GET /api/v1/deletion/backups`
- `POST /api/v1/deletion/backups/check`
- `GET /api/v1/deletion/certificates?request_id=...`
- `GET /api/v1/deletion/history`

The process endpoint requires the `deletion-operator` role, a tenant membership, and a configured transactional retention evaluator. The dashboard invokes it only after an operator clicks **Process one due job**.

## Deployment

Apply migrations `000011_deletion_orchestration` and `000012_deletion_multiple_targets` after the privacy inventory and retention migrations. Validate forced row-level security against the production PostgreSQL version and verify that the application DB role is neither a table owner nor a superuser.

Before enabling any provider, review least-privilege credentials, regional endpoints, secret-manager access, provider retry semantics, certificate key custody/rotation, audit retention, backup schedules, and recovery procedures. Use provider test accounts and mocked provider clients in automated tests; never use production resources for test runs.
