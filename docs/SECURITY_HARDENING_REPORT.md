# Security and Performance Hardening Report

**Assessment date:** 2026-12-08  
**Scope:** Repository-level review and checks for GLOBAL PRIVACY OS. This is not a certification or an independent penetration test.

## Executive summary

The review identified and remediated two production configuration weaknesses and two dependency vulnerabilities. It also tightened evidence-file path confinement and made database and HTTP response close errors visible. Local static analysis, dependency scans, backend tests, frontend checks, and an in-memory concurrency smoke measurement passed after the changes.

Dynamic application testing, container image scanning, database-backed performance testing, and backup/disaster-recovery validation could not be completed in this environment. These remain release-readiness items.

## Findings and remediation

| #   | Severity  | File                                                        | Lines        | Vulnerability                                                                                                                                                                                                                 | Confidence |
| --- | --------- | ----------------------------------------------------------- | ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- |
| 1   | 🟠 HIGH   | `deploy/docker/docker-compose.production.yml`               | 43, 63       | Production API and frontend HTTP ports were published on all host interfaces, allowing traffic to bypass a TLS-terminating proxy. Both now bind to `127.0.0.1`; production still requires a trusted TLS proxy.                | 8/10       |
| 2   | 🟡 MEDIUM | `apps/backend/internal/config/config.go`                    | 116, 151-160 | Production OIDC issuer URLs were not required to use HTTPS, exposing discovery/JWKS retrieval to transport interception if configured with HTTP. Production now rejects non-HTTPS, user-info, query, and fragment components. | 8/10       |
| 3   | 🟠 HIGH   | `apps/backend/go.mod`, `go.work`, `apps/backend/Dockerfile` | 5, 2, 1      | Go `net/http` in toolchain 1.27.3 was affected by GO-2026-6859. Workspace, module, and container builder now use Go 1.27.4, the fixed version.                                                                                | 9/10       |
| 4   | 🟡 MEDIUM | `apps/backend/go.mod`                                       | 20           | Transitive `filippo.io/edwards25519` v1.1.0 was affected by GO-2026-4503. Updated to v1.1.1; the subsequent Go vulnerability scan reported no findings.                                                                       | 9/10       |

Gosec also flagged SQL query construction and evidence-file path operations. The SQL identifiers are validated/escaped or quoted and data values are bound separately; the warnings were documented with narrow suppressions. Evidence file operations now use `os.Root` to constrain access beneath the configured document directory. Directory permissions are owner-only (`0700`; execute permission is required for directory traversal).

## Scan and test results

| Check                                    | Result                                                                                                                                                                                   |
| ---------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Go SAST (`gosec`, all backend packages)  | Passed; 103 Go files / 46,012 lines scanned; 0 findings after review and remediation. Five narrow suppressions document safe SQL identifier construction and owner-only directory modes. |
| Go SCA / call-graph scan (`govulncheck`) | Passed after fixes; no vulnerabilities found across 35 modules and the Go 1.27.4 standard library.                                                                                       |
| npm SCA (`npm audit`)                    | Passed; 0 reported vulnerabilities across 462 dependencies (including development dependencies).                                                                                         |
| Backend regression tests                 | `go test ./...` passed.                                                                                                                                                                  |
| Go static checks                         | `go vet ./...` passed.                                                                                                                                                                   |
| Frontend checks                          | `npm run lint`, `npm test` (4 files / 4 tests), and `npm run build` passed.                                                                                                              |
| DAST                                     | Not run: no running application deployment or approved test target was available.                                                                                                        |
| Container image scan                     | Not run: Docker is unavailable; the configured Podman WSL machine cannot start because its virtual disk is missing; no built image was available to scan.                                |

## Local concurrency and resource measurement

The existing in-memory HTTP handler smoke test was run 10 times: 20 concurrent workers × 25 requests × 10 runs = 5,000 requests. Its reported test duration was 0.518 seconds, corresponding to approximately **9,653 requests/second** and **0.104 ms average handler time** in this test harness. Sampled peak working set was **357.4 MiB** and sampled process-tree CPU time was **4.734 seconds**; these include the Go test runner and are not application-only resource figures.

This is a synthetic, in-process authorization/feature-gate test with an in-memory tenant store. It is not representative of network p50/p95 latency, production capacity, or database performance. No database URL, PostgreSQL client, or running database was available, so query latency and database concurrency were not measured. The race detector was not run because CGO is disabled and no C compiler is available.

## Unresolved risks and required deployment validation

- Run authenticated DAST/API security tests against a staging deployment, including authorization boundaries, tenant isolation, rate limits, upload limits, and security headers.
- Build and scan the exact release images with a container scanner, then pin approved base images by digest and establish image update policy.
- Configure and verify a TLS reverse proxy in front of the loopback-bound production ports; do not expose the backend or frontend ports directly.
- Validate production secrets-manager access, database TLS/least-privilege roles, encryption-at-rest and key rotation, audit-log integrity, and tenant-specific backup isolation using deployment configuration and live credentials.
- Exercise database query latency, realistic concurrent workloads, resource limits, backup restoration, and disaster-recovery objectives in staging.
- Establish scheduled SAST/SCA/image scanning and remediation ownership in CI/CD; this assessment does not establish that scans run continuously.

No security certification or assurance of absence of vulnerabilities is claimed.
