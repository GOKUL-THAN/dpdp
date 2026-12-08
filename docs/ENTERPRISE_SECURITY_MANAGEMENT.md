# Enterprise security management

The security module provides tenant-scoped access governance, event monitoring, control and policy review, security posture records, masking, tokenization, and telemetry integration. It uses the existing Keycloak identity provider and tenant membership checks; it does not replace Keycloak or claim to manage roles for unrelated product modules.

## Secure access defaults

All `/api/v1/security/*` routes require a verified bearer token, active tenant membership, and an organisation scope. Reads and writes then require a tenant security role, except the existing global `privacy-admin` role and the organisation's active `tenant-owner`. Security role assignments are tenant- and organisation-scoped and only authorize this module.

The fixed role catalog is available at `GET /api/v1/security/roles?organisation_id=...`:

| Role | Scope |
| --- | --- |
| `security-reader` | Read security resources and events. |
| `security-analyst` | Manage findings, ingest events, and use masking/tokenization. |
| `security-auditor` | Read security resources, audit history, and key status. |
| `security-operator` | Operate monitoring and findings, ingest and acknowledge events. |
| `security-admin` | Manage security access, policies, integrations, and approvals. |
| `security-ingest` | Ingest events and read the normalized event feed for SIEM collection. |

Use `/api/v1/security/access` to request/list access and assignments, `/access/review` for independent approval, and `/access/revoke` for revocation. A request can target only an active member of the same tenant and organisation. Self-grants are rejected. Grants always expire (at most 365 days); privileged grants expire within 30 days. Privileged access approvals require trusted MFA evidence for the reviewer and a registered OTP or WebAuthn credential for the target. If the target has no supported MFA credential, the API sets Keycloak's `CONFIGURE_TOTP` required action and leaves the request pending; the reviewer can approve after the target completes enrollment. New Keycloak invitations also require TOTP setup. The API trusts only an `amr` claim containing `otp`, `mfa`, `webauthn`, or `hwk`; configure a trusted Keycloak protocol mapper to include that claim. Sensitive tokenization and key-status endpoints fail closed without such MFA evidence.

## Security records and workflows

`GET/POST /api/v1/security/resources` manages:

- `security_policy` and `control_assessment`: draft, submit with status `pending_review`, then independently review. Database triggers prevent direct approval, definition edits, or deletion.
- `encryption_posture` and `key_inventory`: append a posture record with provider/resource references and status; never store key material.
- `vulnerability`: record CVE/finding, severity, owner, due date, and remediation state. Status transitions are guarded and audited.
- `api_monitor`: record service and threshold configuration. Request metrics are exported separately from policy records.
- `siem_integration`: record a supported SIEM (`splunk_hec`, `elastic`, or `generic_webhook`), HTTPS endpoint, and a `vault://` credential reference. Credentials are not stored or fetched by this API.
- `masking_policy` and `tokenization_policy`: approval-gated data handling policies.

`POST /api/v1/security/resources/action` advances a resource state and requires a rationale; reviewers must be different from creators and present MFA evidence. Assessment evidence is represented by a reference and SHA-256 hash, not an uploaded file.

## Events, alerts, and SIEM collection

`POST /api/v1/security/events` ingests normalized events. `external_id` makes repeated ingestion idempotent per tenant, organisation, and source. High/critical events serve as alerts and are acknowledged once at `/events/ack`; original event content is immutable. Payload details are size/depth limited and reject common credential and personal-data key names. Do not send raw secrets or personal data in event details.

`GET /api/v1/security/events?organisation_id=...&after=<RFC3339>&limit=100` is the tenant-scoped normalized JSON feed. Splunk, Elastic, or another SIEM collection agent can poll this feed using a service identity granted `security-ingest`; SIEM events can also be posted back to the event endpoint. For direct vendor delivery, configure a collector/agent with the SIEM's credential from the referenced secret manager. The application does not send tenant-configured URLs or retrieve SIEM credentials.

## Masking, tokenization, and keys

- `POST /api/v1/security/mask?organisation_id=...` masks a value in memory and returns `Cache-Control: no-store`; it never persists or logs the input. At most four trailing runes may be shown, and at least one rune remains masked.
- `POST /api/v1/security/tokenize?organisation_id=...` calls HashiCorp Vault Transit HMAC-SHA-256. Input is domain-separated with the tenant UUID, no plaintext or lookup table is stored, and the output is a deterministic one-way token. This is pseudonymization, not reversible tokenization; detokenization is deliberately unsupported.
- `GET /api/v1/security/keys/status?organisation_id=...` returns an allowlist of Vault key metadata only.

Configure `VAULT_ADDR`, `VAULT_TOKEN`, and `VAULT_TRANSIT_KEY` together. The token must be supplied through the deployment secret manager; production Vault URLs must use HTTPS. There is no local or plaintext fallback when Vault is unavailable.

## Prometheus, Grafana, and OpenTelemetry

Prometheus scrapes `GET /metrics` with `Authorization: Bearer <PROMETHEUS_SCRAPE_TOKEN>`. The endpoint is unavailable when no token is configured; configured tokens must be at least 32 characters. Metrics use bounded method/status labels and deliberately omit tenant IDs and URL paths. Grafana should use the Prometheus data source and can chart:

- `rate(http_server_requests_total[5m])`
- `histogram_quantile(0.95, sum by (le) (rate(http_server_request_duration_seconds_bucket[5m])))`

Set `OTEL_EXPORTER_OTLP_ENDPOINT` to an HTTPS OTLP/HTTP collector (HTTP is allowed only for loopback development). HTTP requests are traced, and normalized security-event type/severity/source metadata is attached to the request span without event payloads or tenant labels. Configure the collector to route traces to your observability platform or SIEM.

## Isolation, audit, and operations

Every security table has forced PostgreSQL row-level security using `app.tenant_id`; store queries also include tenant and organisation predicates. Access decisions are checked against active tenant membership and expiring assignments. Resource transitions and event acknowledgements create append-only audit entries. API access tokens and secret values are never written to these tables.

The application still relies on the existing deployment controls for TLS, PostgreSQL encryption at rest, network policy, secret rotation, SIEM retention, Prometheus scrape-network restrictions, and Vault policy scoping. Do not expose `/metrics`, Vault, or SIEM endpoints publicly.

See `/openapi.json` for request routes. The PostgreSQL migration is `000017_enterprise_security`; validate it against the target PostgreSQL version before production rollout.
