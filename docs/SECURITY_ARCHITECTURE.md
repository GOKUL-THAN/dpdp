# Security Architecture

## Assurance Baseline

The implementation baseline is OWASP ASVS and OWASP API Security. Formal threat modeling is required before release of each module.

## Identity

- Keycloak for authentication and federation.
- OIDC authorization-code flow for interactive sessions.
- MFA for privileged and sensitive roles.
- Short-lived access tokens.
- Refresh-token rotation.
- Revokeable service identities.
- Key and session rotation procedures.

## Authorization

Authorization decisions combine:

- Tenant membership.
- Organization scope.
- RBAC permissions.
- Jurisdiction and region scope.
- Asset or processing-activity ownership.
- Workflow step.
- Risk and approval state.

No API or worker may bypass the authorization service.

## Tenant Isolation

Tenant-owned tables contain `tenant_id` and appropriate organization fields. PostgreSQL Row-Level Security enforces the tenant context. Application authorization performs a second independent check.

Tenant-isolation tests cover:

- Direct REST endpoints.
- GraphQL-style filters if introduced.
- Worker access.
- Search and vector retrieval.
- Evidence retrieval.
- CSV/report export.
- Database role misuse.

## Cryptography

- TLS is required externally and internally.
- PostgreSQL encryption is required for data at rest.
- Object storage uses tenant or regional encryption keys.
- Secrets are kept in Vault or a cloud secret manager.
- Key ownership and rotation are documented.
- Cryptographic signatures protect formal audit evidence.

## Application Security

- Strict input and output schemas.
- Parameterized database access.
- Output encoding and CSP.
- CSRF protection for browser session workflows.
- Rate limiting and abuse protection.
- Idempotency keys for sensitive operations.
- Malware, extension and content validation for uploads.
- Quarantine and asynchronous scanning before document processing.

## Audit Integrity

- Formal audit events are append-only.
- Application APIs cannot update or delete audit records.
- Database access uses a restricted append-only role.
- Hash-chain or external notarization is used for integrity.
- Audit evidence retains actor, target, action and correlation metadata.

## AI Security

- Approved-source allowlists.
- Tenant and organization authorization filters.
- Prompt and document instructions treated as untrusted data.
- Retrieved source chunks are tagged and attributed.
- Output citations are verified against retrieved records.
- Cross-tenant retrieval is denied.
- High-impact decisions require human approval.

## Data Protection

- Data minimization in control-plane records.
- Regional processing controls.
- Configurable retention.
- Pseudonymization for analytics where practical.
- Masking in support and diagnostics.
- Secrets and personal data redaction in logs.

## Vulnerability Management

- Dependency scanning.
- Container image scanning.
- Infrastructure policy scanning.
- SAST and secret scanning.
- Penetration testing.
- Patch and emergency response processes.
- Signed software artifacts and provenance.

## Threat Scenarios

1. Cross-tenant API access.
2. Cross-region evidence access.
3. Worker credential misuse.
4. Consent event tampering.
5. Deletion bypass or legal-hold bypass.
6. AI retrieval leakage.
7. Malicious uploaded document prompt injection.
8. Regulatory source spoofing.
9. Audit chain modification.
10. Compromised connector or webhook.
