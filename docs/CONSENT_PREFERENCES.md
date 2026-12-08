# Consent and Privacy Preference Engine

## Legal and product boundary

Processing authority is modelled on each purpose independently of consent. The configured authority values include consent, contract, legal obligation, vital interests, public task, legitimate interests, specified use, and other. The consent grant API only accepts purposes configured with `consent`; non-consent authorities are not converted into implied consent.

Jurisdiction rules are tenant/organisation-scoped configuration, not pre-seeded legal advice. A rule records the mechanism, authorities and preference choices it supports, effective dates, source URL, approval, and activation. An authorised privacy administrator must approve a rule with an HTTPS source URL before activation. Customers/legal reviewers remain responsible for interpreting and validating that source. This provides configurable coverage points for GDPR legal bases, DPDP consent and specified-use configurations, and US opt-out choices without embedding unverified jurisdiction conclusions.

## Data model

Migration `000007_consent_preferences` adds:

- Purposes with explicit `processing_authority`.
- Jurisdiction rules with draft/review/activate lifecycle.
- Immutable notice version snapshots with server-computed SHA-256 content hashes.
- Append-only consent/preference events and evidence metadata.
- Mutable current-state projections used for operational lookup.
- Configured sync destinations, leased propagation tasks, append-only sync attempts, and reconciliation reports.

All tenant tables use forced PostgreSQL RLS and transaction-local `app.tenant_id`. Composite foreign keys tie purposes, notices, event evidence, projections, destinations, and tasks to the same organisation and tenant. Database triggers reject update/delete of event, sync-attempt, and reconciliation-report records. Current-state projections and task statuses are intentionally mutable operational views.

Subjects should be represented by stable opaque identifiers, not email addresses or other directly identifying values. Evidence payloads should be minimal. The engine hashes the evidence JSON and retains its metadata for audit; avoid putting unnecessary personal data in it.

## API outline

All routes require an authenticated bearer token and tenant membership. `X-Tenant-ID` selects an already-authorized tenant. Source-application provenance is derived from the verified OIDC `azp` claim, not from caller-provided fields. External application service identities must be configured in Keycloak and granted tenant membership.

| Endpoint                                       | Methods   | Function                                              |
| ---------------------------------------------- | --------- | ----------------------------------------------------- |
| `/api/v1/privacy/purposes`                     | GET, POST | Define purpose and processing authority               |
| `/api/v1/privacy/jurisdiction-rules`           | GET, POST | Configure draft rules                                 |
| `/api/v1/privacy/jurisdiction-rules/review`    | POST      | Approve/reject with `privacy-admin` role              |
| `/api/v1/privacy/jurisdiction-rules/activate`  | POST      | Activate/deactivate reviewed rules                    |
| `/api/v1/privacy/notices`                      | GET, POST | Store versioned notice snapshots                      |
| `/api/v1/privacy/notices/publish`              | POST      | Publish a notice version                              |
| `/api/v1/privacy/consents/collect`             | POST      | Record grant and evidence                             |
| `/api/v1/privacy/consents/withdraw`            | POST      | Append withdrawal and queue destination tasks         |
| `/api/v1/privacy/consents/current`             | GET       | Read effective state for an opaque subject reference  |
| `/api/v1/privacy/consents/events`              | GET       | Read append-only subject history                      |
| `/api/v1/privacy/preferences`                  | GET, POST | Read/update configured privacy choices                |
| `/api/v1/privacy/sync/destinations`            | GET, POST | Configure tenant destinations                         |
| `/api/v1/privacy/sync/pending`                 | GET       | Lease tasks for the destination's OIDC client         |
| `/api/v1/privacy/sync/tasks/{id}/ack`          | POST      | Acknowledge result and append attempt evidence        |
| `/api/v1/privacy/sync/reconciliation/snapshot` | GET       | Return changed canonical states since a timestamp     |
| `/api/v1/privacy/sync/reconciliation/report`   | POST      | Record mismatch report and queue reconciliation tasks |
| `/api/v1/privacy/consents/expiry/process`      | POST      | Process up to 250 expired grants (admin)              |
| `/api/v1/privacy/audit.csv`                    | GET       | Export up to 10,000 filtered events (admin)           |

Collection requires an active approved jurisdiction consent rule, a consent-based purpose, and a published notice applicable to the jurisdiction. An idempotency key may be supplied in the body or `Idempotency-Key` header. Reuse with different event data returns a conflict. Withdrawal remains available even if a rule is later deactivated.

## Synchronisation and reconciliation

Propagation is pull-based to avoid arbitrary callback URLs and server-side request forgery risk. Each destination is bound to an authorized OIDC client ID. A consent grant, withdrawal, processed expiry, or preference change creates one task per enabled destination. The destination leases pending tasks, retrieves the subject's canonical consent/preference state using the read APIs, applies the state locally, and acknowledges success/failure. Failed tasks retry with backoff; abandoned leases become eligible again.

For reconciliation, a connector retrieves changed canonical states since its checkpoint, compares its own records, and submits checked/mismatch counts and opaque subject references. The report is immutable and mismatch tasks enter the same destination queue with action `reconcile`.

## Limitations

No automatic legal conclusions, statutory defaults, consent UX SDK, vendor-specific connector, scheduler, or Keycloak service-account provisioning is included. This module provides APIs and a management UI; external applications/workers and legal review must be configured. Database migration application and live RLS validation require PostgreSQL and were not runnable in the current environment.

## Verification

```powershell
go test ./apps/backend/...
go vet ./apps/backend/...
npm run lint
npm test
npm run build
```
