# Software Requirements Specification

## 1. Scope

This SRS describes the enterprise system requirements for GLOBAL PRIVACY OS. It complements the PRD and is the baseline for detailed design, implementation and acceptance testing.

## 2. System Overview

GLOBAL PRIVACY OS is a modular Go backend and Next.js frontend with PostgreSQL, Redis, NATS, OpenSearch, pgvector and Keycloak. Initial deployment is a modular monolith with independently deployable worker processes and later service extraction options.

## 3. External Interfaces

- Browser interface through HTTPS.
- REST APIs through versioned endpoints.
- Keycloak through OAuth 2.0/OIDC.
- PostgreSQL, Redis and OpenSearch.
- NATS for domain events.
- Object storage for evidence and extracted documents.
- Vault or cloud secrets manager.
- Enterprise SaaS and on-premises connectors.
- LLM providers behind an internal interface.

## 4. Actors

- Data subject
- End user
- Tenant administrator
- Organisation administrator
- Privacy manager
- Legal reviewer
- Data steward
- Security responder
- Vendor owner
- Auditor
- Integration service
- Background worker
- Regional compliance service

## 5. System Constraints

- The backend is Go.
- REST APIs are documented using OpenAPI.
- PostgreSQL is the transactional system of record.
- Tenant-owned records are tenant-scoped.
- Sensitive operations require authorization and audit events.
- The frontend must not receive or expose secrets.
- Mock data is permitted only in explicitly identified development environments.
- Legal conclusions require source provenance and human review.

## 6. Functional Requirements

See [FUNCTIONAL_REQUIREMENTS.md](./FUNCTIONAL_REQUIREMENTS.md).

## 7. Non-Functional Requirements

See [NON_FUNCTIONAL_REQUIREMENTS.md](./NON_FUNCTIONAL_REQUIREMENTS.md).

## 8. Data Requirements

- PostgreSQL migrations are append-safe and reversible where practical.
- Tenant and organization fields are present on tenant-owned records.
- Consent, rights and audit histories are append-only.
- Encryption keys support tenant and regional separation.
- Evidence references are immutable or integrity-protected.
- Personal data minimization applies to control-plane records.
- Retention periods are explicitly configurable.
- RLS is used in combination with application authorization.

## 9. API Requirements

- API versions are explicit.
- Payloads and responses use a consistent envelope or problem format.
- Pagination, filtering and sorting are consistent.
- Tenant and permission checks occur before data access.
- Idempotency is required for sensitive operations.
- Correlation IDs propagate across synchronous and asynchronous operations.
- OpenAPI is generated from implementation and reviewed in CI.

## 10. Audit and Evidence Requirements

Formal audit evidence is distinct from ordinary application logs. Audit events must include:

- Tenant and organization
- Actor and service identity
- Action and target
- Before/after summary or evidence reference
- Jurisdiction context where applicable
- Timestamp and source system
- Correlation and idempotency identifiers
- Integrity metadata

Audit APIs must not permit silent update or deletion.
