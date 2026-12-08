# API Architecture and Verified Contract

## API style

The backend exposes REST endpoints under `/api/v1`. The running server's
`GET /openapi.json` document and route handlers are the current sources of truth; this document
does not imply that every planned domain or contract is implemented.

## Authentication and tenant context

- Protected API requests use `Authorization: Bearer <access-token>`.
- Tenant-scoped handlers accept `X-Tenant-ID` as a tenant selection hint and verify membership
  server-side. The header does not grant access by itself.
- Several routes require administrator or tenant-owner permissions in addition to membership.
- Public individual-rights portal routes are an explicit exception and use their own token flow.

## Error responses

The shared backend problem writer currently emits `application/problem+json` with `type`,
`status`, and a machine-readable `code`. A uniform human-readable `detail`, correlation ID, or
field-level validation structure is not established across all endpoints. Frontend callers
should treat non-2xx responses as errors and must not interpret them as empty successful results.

## Endpoint-specific behavior

Collection payloads, filters, pagination, status transitions, and error codes vary by route.
There is no verified universal `items/page/page_size/next_cursor/total` response contract.
Check the OpenAPI document and the relevant handler before relying on a particular payload shape.

The current server has route groups for tenant and organisation management, regulatory and
policy operations, change management, inventory, consent, rights, privacy notices, retention,
deletion, incidents, integrations, AI assistance, and workflows. A mounted API does not imply
complete frontend coverage or end-to-end verification for that domain.

## Idempotency and external operations

An idempotency key is not a uniformly verified requirement across all sensitive operations.
Callers must not assume retries are safe unless the specific endpoint or connector implementation
documents and tests idempotency. Destructive operations must continue to enforce authorization,
legal holds, policy checks, and explicit approval at the service boundary.

## OpenAPI and documentation

`GET /openapi.json` is served by the API. Review it alongside route handlers; it should be
expanded and contract-tested before being treated as an exhaustive client contract.

## Security and operational requirements

Production ingress should provide TLS, distributed rate limiting, abuse monitoring, and
redaction for public rights-request submissions and status checks. Public status credentials must
not be placed in URLs or logged. The deployment-specific enforcement of these controls has not
been demonstrated by local unit tests.

The application must verify tenant membership and role authorization independently of client
headers, validate request bodies, avoid secrets in URLs, and record sensitive operations. These
are requirements; see [INTEGRATION_TEST_REPORT.md](INTEGRATION_TEST_REPORT.md) for what has and
has not been verified.
