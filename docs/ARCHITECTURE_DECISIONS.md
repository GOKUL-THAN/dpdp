# Architecture Decisions, Risks and Priorities

## Architecture Decisions

### AD-01 Modular Monolith

Use a Go modular monolith for the initial backend. It reduces operational complexity while preserving module boundaries for later extraction.

### AD-02 PostgreSQL as Transactional Authority

PostgreSQL and migrations preserve transactional integrity. RLS and application authorization provide tenant defense in depth.

### AD-03 Regional Data Planes

Regional processing protects residency. The control plane retains only minimum metadata and authoritative policy.

### AD-04 Append-Only Sensitive History

Consent, rights and audit events are append-only. State tables may hold current state, while evidence remains in history.

### AD-05 Workflow State Machines

Sensitive operations use explicit workflows. Direct deletion or legal decisions are not exposed as autonomous side effects.

### AD-06 NATS Initially

NATS is operationally simpler for the initial platform. Kafka-compatible abstractions avoid migration lock-in.

### AD-07 Permission-Aware RAG

AI retrieval uses tenant, organization and document authorization filters. RAG does not replace legal review.

### AD-08 Provider Adapters

Object storage, secrets, identity, messaging and AI providers are behind internal interfaces to preserve portability.

## Technical Risks

| Risk                         | Impact | Likelihood | Mitigation                                                                  |
| ---------------------------- | ------ | ---------- | --------------------------------------------------------------------------- |
| Cross-tenant leakage         | Severe | Low-Medium | RLS, application authorization, isolation tests and AI namespace filtering  |
| Legal misinterpretation      | Severe | Medium     | Source versioning, legal review and uncertainty disclosure                  |
| Deletion bypass              | Severe | Low-Medium | State machines, holds, approvals and signed evidence                        |
| Residency violations         | Severe | Low-Medium | Region-aware routing, prohibited-region policy and transfer logs            |
| AI prompt injection          | High   | Medium     | Untrusted document treatment, output verification and allowlisted retrieval |
| Audit tampering              | Severe | Low-Medium | Restricted append-only roles and integrity chains                           |
| Discovery incompleteness     | High   | Medium     | Confidence status, source coverage and human review                         |
| Worker credential compromise | Severe | Low-Medium | Short-lived identity, least privilege and replay protection                 |
| Migration complexity         | High   | Medium     | Forward-compatible migrations and tenant-safe backfills                     |
| Queue replay side effects    | High   | Medium     | Idempotency, operation state and bounded replay                             |

## Implementation Priorities

### Priority 1

- Repository and migration structure.
- Tenant, organization and RLS foundation.
- Keycloak and RBAC/ABAC.
- Structured audit events.
- CI security baseline.

### Priority 2

- Regulatory source and provision model.
- Jurisdiction applicability.
- Organization configuration.
- System and processing inventory.
- Discovery isolation.

### Priority 3

- Consent and rights traceability.
- Retention, legal holds and deletion safety.
- Privacy notices.

### Priority 4

- Vendor, transfer and assessment governance.
- Incident and breach response.
- Controls and evidence.

### Priority 5

- Workflow integrations.
- AI privacy intelligence.
- Reporting and production hardening.

## Decisions Requiring Approval

Before implementation, confirm:

1. Target cloud providers.
2. Deployment model.
3. Initial tenants and scale.
4. Initial jurisdiction release scope.
5. Residency regions.
6. RPO and RTO.
7. Identity provider configuration.
8. Approved AI providers and document data handling.
9. Enterprise integration priority.
10. Regulatory legal-review authority.
