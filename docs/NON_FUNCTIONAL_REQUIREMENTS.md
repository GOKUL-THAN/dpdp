# Non-Functional Requirements

## NFR-01 Availability

The control plane and critical privacy workflows require a production target of 99.9% monthly availability. Regional data planes should provide independent failure isolation. Planned maintenance must not require cross-region service disruption.

## NFR-02 Performance

- APIs must satisfy documented p95 latency targets per operation class.
- Standard read requests target p95 below 500 ms under baseline load.
- Sensitive state transitions must be durably acknowledged before success is returned.
- Discovery jobs must run asynchronously and return bounded job status payloads.
- Long-running reports must generate through workers.

## NFR-03 Scalability

The system must support horizontal API and worker scaling. Database and Redis capacity limits must be visible and tested. Bulk operations must use batching and backpressure.

## NFR-04 Security

The system will align with OWASP ASVS and OWASP API Security guidance. Security acceptance includes authentication, tenant isolation, RBAC/ABAC, input validation, rate limiting, encryption and audit integrity.

## NFR-05 Recoverability

- Point-in-time backups are required.
- Recovery objectives are set per tier and region.
- Initial production targets should be 15-minute RPO and 60-minute RTO for critical control-plane services.
- Regional customer data recovery must not require cross-region restoration.
- Recovery drills are required.

## NFR-06 Tenant Isolation

All tenant-owned operations must pass RLS and application authorization checks. Isolation tests must include direct API, worker and database contexts.

## NFR-07 Data Residency

Customer personal data must remain in approved regions. Cross-region metadata and transfer flows require documented policy and authorization.

## NFR-08 Maintainability

Domain boundaries must be explicit. Modules must expose interfaces and avoid domain-coupling through database tables. Configuration must not require application forks for jurisdictions.

## NFR-09 Observability

The system must emit structured logs, metrics and distributed traces. Sensitive fields must be redacted. SLO dashboards must include availability, latency, queue lag and error rate.

## NFR-10 Compatibility

Browsers and enterprise integrations require documented supported versions. API contracts must provide deprecation periods and backward compatibility rules.

## NFR-11 Accessibility

Frontend interfaces will meet WCAG 2.2 AA. Keyboard navigation, semantic labels, contrast and screen-reader behavior are acceptance requirements.

## NFR-12 Internationalization

The interface must support locale-aware dates, numbers and translations. Jurisdictional content must preserve source language and approved translations.

## NFR-13 Auditability

Critical actions must generate formal audit evidence. Audit history must be append-only and integrity protected.

## NFR-14 Backup and Evidence

Backups must be encrypted and access restricted. Evidence files require malware checks and immutable or integrity-verifiable storage.

## NFR-15 Portability

The system must support Docker and Kubernetes. Cloud-specific capabilities must be isolated behind adapters. Stateless application components must support horizontal scaling.
