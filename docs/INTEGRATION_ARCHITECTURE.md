# Integration Architecture

## Integration Principles

- Least-privilege credentials.
- Region-aware routing.
- Signed events and webhooks.
- Idempotent handlers.
- Observable sync status.
- Customer-side connectors for restricted environments.
- No direct cross-tenant connector access.

## Connector Types

| Type         | Examples                                   |
| ------------ | ------------------------------------------ |
| Identity     | Keycloak, OIDC, enterprise directories     |
| Discovery    | Databases, object storage, SaaS APIs       |
| Rights       | Ticketing, CRM and identity systems        |
| Consent      | CMS, product preference APIs               |
| Deletion     | Cloud stores, databases and SaaS platforms |
| Notification | Email, SMS and collaboration providers     |
| Regulatory   | Official publications and licensed sources |
| AI           | Approved LLM providers                     |
| Evidence     | Object storage and signature providers     |

## Integration State

Every integration run records:

- Integration and tenant
- Region
- Connector version
- Start and finish time
- Correlation ID
- Idempotency scope
- Accepted, rejected and failed counts
- Sensitive operation decisions
- Retry state

## Event Architecture

NATS is the initial event transport. The architecture permits replacement with Kafka-compatible infrastructure:

- Durable subjects by domain.
- Typed payload schemas.
- Tenant and region in metadata.
- Correlation and idempotency identifiers.
- Bounded retry policies.
- Dead-letter subjects.
- Replay controls.
- Cross-region policy checks.

## Webhooks

- HMAC or asymmetric signatures.
- Timestamp and replay protection.
- Key rotation.
- Allowlisted source and delivery IPs where practical.
- Strict payload validation.
- Per-tenant delivery credentials.

## Connector Security

Credentials remain in secrets management and are referenced by integration records. Workers obtain short-lived or narrowly scoped credentials. Data access is minimized and logged.

## Data Discovery Platform

The connector registry accepts PostgreSQL, MySQL, MongoDB, AWS, Azure, Google
Cloud, Salesforce, Microsoft 365, SAP, Snowflake, REST API, and webhook
connector types. The in-repository customer-agent package includes metadata
adapters for PostgreSQL and MySQL. The SQL adapter can also be paired with a
registered Snowflake driver. Other provider types are extension points: a
provider adapter and its credential resolver must be supplied by the
customer-side agent before those connectors can run.

An agent registers adapters with `integrations.AdapterRegistry`, then runs
`integrations.CustomerAgent` using an `AgentAPI`, a tenant-specific secret
resolver, and the assigned tenant/organisation scope. `RegisterDefaultSQLAdapters`
registers the PostgreSQL and MySQL adapters. Provider implementations must
implement `integrations.Adapter` and should:

- Resolve the stored secret-manager reference locally; never return credential
  values to the control plane.
- Use read-only, least-privilege provider credentials and an explicit resource
  allowlist.
- Return only validated metadata, classifications, and lineage. Discovery
  reports reject arbitrary fields and raw sample values.
- Keep any optional sample scanning local to the customer agent and send only
  approved classification categories.
- Map provider errors to the bounded error codes accepted by the agent API.

For PostgreSQL and MySQL, the local secret must resolve to the connection string
format accepted by the registered Go SQL driver. The control plane stores only
the secret reference. SQL discovery requires an explicit `allowed_tables`
configuration and uses read-only transactions; optional local sample scanning
is separately gated by the `scan_locally` permission.

Schedules are constrained to 5 minutes through 30 days. Due work is claimed by
an explicitly assigned agent under a five-minute lease. Reports are
idempotency-hash checked; failures retry with bounded exponential delay up to
the configured attempt limit. Exhausted runs are finalized with an audit event
and unhealthy connector status. Inventory classification is monotonic during
automated discovery, and classification changes are appended to
`data_asset_classification_history`.

The control plane API and UI are documented in [OpenAPI](./API/openapi.yaml)
and exposed at `/integrations`. Migration
`000024_enterprise_integrations` extends the existing inventory/discovery
tables with scheduling, leases, retry state, and tenant-scoped append-only
audit history. Run this migration after `000006_data_inventory`.
