# GLOBAL PRIVACY OS Integration Test Report

**Updated:** 2026-12-08  
**Scope:** 27 backend module directories, frontend routes and API references, authentication,
tenant isolation, subscription controls, migration integrity, regression checks, and local
service availability.

## Executive summary

The repository regression suites pass after the fixes in this review. A static cross-check found
no unmatched frontend API path bases: all 107 normalized frontend API path bases match one of 270
registered backend routes. Security-focused unit tests cover tenant-owner authorization. Frontend
checks also cover visible API failure handling and tenant context on AI change-summary submission.

This was **not a live end-to-end acceptance run**: the API, frontend, and Keycloak were not
running. A PostgreSQL listener was present, but `DATABASE_URL` and PostgreSQL/migration client
tools were unavailable. Consequently, no real authenticated browser-to-API workflows or database
migration execution could be performed. Do not treat this report as proof that all production
flows work.

## Test results

| Area                              | Result                              | Evidence / limitation                                                                                                                                                                                                                    |
| --------------------------------- | ----------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Backend regression                | PASS                                | `go test -cover ./...`; all compiled Go package tests passed.                                                                                                                                                                            |
| Backend static analysis           | PASS                                | `go vet ./...`.                                                                                                                                                                                                                          |
| Frontend regression               | PASS                                | `npm test`; 6 test files, 6 tests passed, including API failure feedback and tenant-context checks.                                                                                                                                      |
| Frontend lint                     | PASS                                | `npm run lint`.                                                                                                                                                                                                                          |
| Frontend production build         | PASS                                | `npm run build`; TypeScript and static generation passed.                                                                                                                                                                                |
| Frontend-to-backend route mapping | PASS (static)                       | 107 normalized frontend API path bases matched registered routes; 0 unmatched. Does not verify HTTP methods, payload schemas, or live responses.                                                                                         |
| Authentication and permissions    | PASS (unit/HTTP tests)              | Bearer-token rejection, privilege escalation, MFA gates, assigned-scope auditor access, and deletion operator checks passed.                                                                                                             |
| Tenant isolation                  | PASS (unit/static migration checks) | Cross-tenant membership and organisation tests passed. Tenant-owner mutation authorization is covered. New hierarchy references are checked in stores and constrained by migration `000026`; the migration was not applied to a live DB. |
| Subscription entitlements         | PASS (unit/HTTP tests)              | Starter feature gates, Starter resource limits, enterprise self-selection rejection, and regional-residency gating passed.                                                                                                               |
| Concurrency/load                  | PASS (in-process smoke only)        | 500 concurrent authenticated requests to the tenant feature gate returned the expected denial. This is not a network, database, or production-capacity load test.                                                                        |
| Race detector                     | NOT RUN                             | `go test -race` requires CGO; `CGO_ENABLED=0`, and no C compiler was available.                                                                                                                                                          |
| Live browser/API E2E              | BLOCKED                             | No listener on ports 3000, 8080, or 8081 (frontend, API, Keycloak).                                                                                                                                                                      |
| PostgreSQL migration execution    | BLOCKED                             | Local PostgreSQL accepted TCP connections, but `DATABASE_URL`, `psql`, `pg_isready`, `migrate`, and Docker were unavailable. Podman had no running machine/connection. Migration checks are static/unit tests only.                      |
| External connector/provider tests | NOT RUN                             | No live connector credentials or external provider configuration were used; no destructive or external side effects were invoked.                                                                                                        |

## Module coverage inventory

The workspace has 27 backend `internal` directories. Twenty-six contain Go packages covered by
`go test -cover ./...`; `internal/health` has no Go files (the health handlers live in `internal/http`).
Coverage is statement coverage for each package, not a measure of end-to-end feature completeness.

|   # | Module/package        | Unit/build status                     | Statement coverage | Dedicated frontend page       |
| --: | --------------------- | ------------------------------------- | -----------------: | ----------------------------- |
|   1 | assistant             | PASS                                  |              42.6% | Yes                           |
|   2 | audit                 | PASS                                  |              10.5% | No                            |
|   3 | auth                  | PASS                                  |              42.1% | Shared login/account UI       |
|   4 | change                | PASS                                  |              10.0% | Yes                           |
|   5 | children              | PASS                                  |              20.1% | No                            |
|   6 | compliance            | PASS                                  |               5.9% | No                            |
|   7 | config                | PASS                                  |              66.7% | No                            |
|   8 | consent               | PASS                                  |               6.2% | Yes (`privacy`, `notices`)    |
|   9 | dashboard             | Build PASS; no package tests          |               0.0% | Yes                           |
|  10 | deletion              | PASS                                  |              13.6% | Yes                           |
|  11 | grievances            | PASS                                  |               5.4% | No                            |
|  12 | health                | No Go package; handler package tested |                N/A | No                            |
|  13 | http/API              | PASS                                  |               9.1% | Shared API client             |
|  14 | impact assessments    | PASS                                  |              13.3% | No                            |
|  15 | incidents             | PASS                                  |               8.0% | No                            |
|  16 | integrations          | PASS                                  |              22.5% | Yes                           |
|  17 | inventory             | PASS                                  |               9.7% | Yes                           |
|  18 | observability         | PASS                                  |              84.0% | No                            |
|  19 | policy                | PASS                                  |              28.2% | Yes                           |
|  20 | regulatory            | PASS                                  |               9.9% | Yes                           |
|  21 | retention             | PASS                                  |              16.1% | Yes                           |
|  22 | rights                | PASS                                  |              16.1% | Yes (including public portal) |
|  23 | security management   | PASS                                  |              20.7% | No                            |
|  24 | tenancy/organisations | PASS                                  |              26.1% | Yes                           |
|  25 | transfers             | PASS                                  |              19.5% | No                            |
|  26 | vendors               | PASS                                  |               9.3% | No                            |
|  27 | workflows             | PASS                                  |              18.7% | Yes                           |

“PASS” means the existing package tests/build passed; it does not mean every business workflow was
exercised. In particular, audit, children, compliance, grievances, impact assessments, incidents,
security management, international transfers, and vendor management do not have a dedicated
operator page in the current frontend route inventory.

## Findings and changes made

| #   | Severity  | File                                                                                                                                                                                                                                                                        | Lines                                 | Finding and change                                                                                                                                                                                                         | Confidence |
| --- | --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- |
| 1   | 🟠 HIGH   | [tenancy.go](../apps/backend/internal/http/tenancy.go)                                                                                                                                                                                                                      | 31-51                                 | Self-service registration accepted an Enterprise plan selection without a billing/approval flow. Registration now assigns Starter only and rejects an Enterprise request.                                                  | 9/10       |
| 2   | 🟠 HIGH   | [server.go](../apps/backend/internal/http/server.go)                                                                                                                                                                                                                        | 111-212, 417-448                      | Plan features were not checked on protected APIs. Tenant-scoped feature gates now enforce the defined entitlements; resource caps are enforced in the tenant store.                                                        | 8/10       |
| 3   | 🟠 HIGH   | [postgres_store.go](../apps/backend/internal/tenancy/postgres_store.go)                                                                                                                                                                                                     | 135-265                               | Tenant/organisation hierarchy references were not consistently checked. Store validations and composite tenant-scoped foreign keys were added.                                                                             | 8/10       |
| 4   | 🟡 MEDIUM | [change Postgres store](../apps/backend/internal/change/postgres_store.go), [policy Postgres store](../apps/backend/internal/policy/postgres_store.go), [regulatory Postgres store](../apps/backend/internal/regulatory/postgres_store.go)                                  | See commit calls                      | Some writes ignored transaction commit errors. Commit errors are now returned.                                                                                                                                             | 8/10       |
| 5   | 🟡 MEDIUM | [organisation page](../apps/frontend/app/organizations/page.tsx), [change-management page](../apps/frontend/app/change-management/page.tsx), [registration page](../apps/frontend/app/organizations/register/page.tsx), [policy page](../apps/frontend/app/policy/page.tsx) | Previous early-return checks          | Eight form actions silently stopped on API failure. They now surface errors; related loading/empty states and regulatory/settings failures were also corrected.                                                            | 9/10       |
| 6   | 🟠 HIGH   | [tenancy.go](../apps/backend/internal/http/tenancy.go)                                                                                                                                                                                                                      | 105, 154, 194, 239, 276, 313, 360-386 | Membership-only access allowed non-owners to mutate tenant configuration and organisation hierarchy. Mutations now require tenant-owner membership or `privacy-admin`; regression tests cover denial and authorized cases. | 9/10       |

The composite relationship constraints are in [migration 000026](../apps/backend/migrations/000026_tenant_scoped_hierarchy_foreign_keys.up.sql)
with a corresponding down migration. The migration has not been applied to PostgreSQL in this
environment.

## Security review

A read-only security review found one high-severity authorization flaw, which was fixed and
regression-tested. The result is not a penetration test and does not replace a deployment-specific
assessment.

| #   | Severity | File                                                   | Lines                                 | Vulnerability                                                                                                                                           | Confidence |
| --- | -------- | ------------------------------------------------------ | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- |
| 1   | 🟠 HIGH  | [tenancy.go](../apps/backend/internal/http/tenancy.go) | 105, 154, 194, 239, 276, 313, 360-386 | Membership-only authorization permitted non-owner tenant and organisation mutations; fixed with owner/privacy-admin authorization and regression tests. | 9/10       |

## Outstanding integration gaps

1. **Run live E2E after provisioning services.** Start PostgreSQL, migrations, Keycloak, API, and
   frontend; then exercise login, tenant switching, role checks, and representative CRUD/review
   flows for every module using seeded test tenants.
2. **Apply and verify migrations 000001-000026.** Verify up/down behavior, RLS, composite foreign
   keys, append-only audit history, and tenant scoping against PostgreSQL.
3. **Complete UI coverage and action audit.** The modules marked “No” above lack a dedicated
   operator page. The silent API-failure paths found in the reviewed organisation, tenant,
   regulatory, policy, and change-management screens were fixed; this is not an exhaustive
   verification of every button or workflow in every screen.
4. **Increase backend coverage.** Overall statement coverage remains low in several data-heavy
   modules; dashboard has no package tests. Add PostgreSQL-backed service/API tests before treating
   those modules as integration-verified.
5. **Run deployment-scale load and race testing.** The in-process smoke test does not measure DB
   contention, queue throughput, provider latency, or saturation behavior. Enable CGO and rerun the
   race detector in a suitable CI environment.
6. **Complete subscription lifecycle.** Enterprise upgrades are deliberately blocked from
   self-service until an authorized billing/plan-change workflow exists. No billing integration
   was exercised.

## Reproduction commands

```powershell
Set-Location apps\backend
go test -cover ./...
go vet ./...

Set-Location ..\frontend
npm run lint
npm test
npm run build
```
