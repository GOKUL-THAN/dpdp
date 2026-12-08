# Workflow automation

The workflow engine provides tenant- and organisation-scoped definitions, a transactional event
outbox, scheduled triggers, approval/task stages, an assigned-user inbox, notification templates,
retries, SLA escalation, run history, and append-only audit history.

## Safety and authorization

- Workflow definitions and templates are managed by `workflow-admin` or `privacy-admin`.
- `workflow-operator` reads and operates workflow queues; `workflow-user` and
  `workflow-approver` read assigned tasks and act only when the authenticated subject is the
  assigned subject. `workflow-worker` is reserved for a tenant-scoped service identity.
- The database applies forced row-level security using the authenticated tenant context. Every
  workflow API also requires an organisation ID and persists it with the tenant.
- Task actions only complete a task or record an approval/rejection. They do not execute deletion,
  change consent, close incidents, notify regulators, or otherwise mutate domain records.
- Conditions and templates can access only allowlisted metadata (`entity_id`, `entity_type`,
  `status`, `event_type`, `severity`, `risk_level`, `source`, `priority`). Domain outbox payloads
  intentionally omit personal-data fields.
- Notification credentials are stored as secret-manager references and are never returned by list
  APIs. External senders must resolve secrets server-side and must not log message contents or
  credential material.

## Triggers and payloads

Database triggers enqueue minimal events in the same transaction as the domain change. The worker
does not see an event until its source transaction commits.

| Domain | Event types |
| --- | --- |
| Consent | `consent.consent_granted`, `consent.consent_withdrawn`, `consent.consent_expired`, `consent.preference_changed` |
| Deletion | `deletion.request_status_changed` |
| Individual rights | `rights.request_status_changed` |
| Incident | `incident.status_changed` |
| Vendor | `vendor.status_changed`, `vendor.assessment_status_changed` |
| Audit | `audit.project_status_changed`, `audit.finding_status_changed`, `audit.corrective_action_status_changed` |
| Custom | `custom.*`, submitted through the authenticated event API with an idempotency key |

Conditions are ANDed and use `exists`, `eq`, `neq`, `contains`, or `in`. Stage assignment targets
are authenticated subject IDs. Each stage supports `any` or `all` completion, an optional deadline,
an optional escalation timer and escalation targets, and stage notification templates.

## Worker operation and delivery

The API exposes `POST /api/v1/workflows/worker/process`, protected by `workflow-worker`. Invoke it
for each authorised tenant/organisation from a trusted scheduler. The request accepts an
`organisation_id` and a bounded `limit` (1-100; default 50). Processing enqueues due schedules,
claims outbox events with `SKIP LOCKED` leases, advances matching workflows idempotently, escalates
overdue tasks, and dispatches notifications. The API does not start a global worker automatically;
deployments must configure and monitor the scheduler/service identity.

Outbox and delivery failures use bounded exponential retry and persist a bounded error code. Leases
allow crashed workers' work to be reclaimed. Delivery is at-least-once: external senders must honor
the notification idempotency key to prevent duplicate side effects.

In-app task assignment is built in. The API includes generic HTTPS email/SMS provider adapters and a
signed webhook sender. Configure `VAULT_ADDR`, `VAULT_TOKEN`, and `VAULT_TRANSIT_KEY` to enable
Vault-backed credentials, plus optional `WORKFLOW_EMAIL_ENDPOINT` and `WORKFLOW_SMS_ENDPOINT`
provider endpoints. These settings are passed to the backend by the supplied Docker Compose
configurations. Email/SMS endpoints must implement the JSON contract
`{idempotency_key, channel, to, subject, body}` and accept bearer authentication plus the
`Idempotency-Key` header. Templates use tenant- and organisation-scoped secret references such as
`vault://secret/data/tenants/<tenant-id>/organisations/<organisation-id>/workflows/email`. Vault KV
v1 and v2 string values named `value` are supported by the built-in resolver. Other secret-manager
schemes must follow the same `tenants/<tenant-id>/organisations/<organisation-id>/workflows/` path
scope and can be handled by a custom `SecretResolver`.

Webhook notifications POST a JSON envelope with an `Idempotency-Key` header and an
`X-Workflow-Signature: sha256=...` HMAC-SHA256 header. The built-in sender blocks private,
loopback, link-local, multicast, and shared-address-space destinations, validates DNS answers when
dialing, uses HTTPS, and does not follow redirects. Provider adapters use bounded timeouts and do
not log message contents, provider responses, or credentials. If a provider needs a different API
contract or secret manager, implement and register a `workflows.DeliverySender`. Email/SMS senders
are not registered until their endpoints and Vault are configured.

## API and UI

- `/api/v1/workflows/definitions` — create/list definitions; PATCH
  `/api/v1/workflows/definitions/{id}/enabled` toggles a definition.
- `/api/v1/workflows/notification-templates` — create/list versioned templates.
- `/api/v1/workflows/events` — enqueue allowlisted, idempotent custom events.
- `/api/v1/workflows/tasks` and `/api/v1/workflows/tasks/{id}` — assigned inbox and task action.
- `/api/v1/workflows/runs`, `/api/v1/workflows/history`, and
  `/api/v1/workflows/configuration-history` and `/api/v1/workflows/notifications` — run,
  configuration audit, and in-app notification views.

The user interface is available at `/workflows`. It includes definition and template forms, the
assigned task inbox, recent runs, audit history, and in-app notifications.
