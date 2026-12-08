# GLOBAL PRIVACY OS

GLOBAL PRIVACY OS is a modular, multi-tenant enterprise privacy and data governance platform.

## Repository Layout

- `apps/frontend`: Next.js frontend.
- `apps/backend`: Go API and workers.
- `deploy/docker`: Docker Compose and container definitions.
- `config`: environment-specific configuration.
- `docs`: product, architecture and operations documentation.
- `.github/workflows`: continuous integration.

## Quick Start

See [docs/LOCAL_SETUP.md](docs/LOCAL_SETUP.md).

Workflow engine behavior, worker deployment, roles, retries, and external sender requirements are
documented in [docs/WORKFLOW_AUTOMATION.md](docs/WORKFLOW_AUTOMATION.md).

Deployment prerequisites, AWS staging/production procedures, provider compatibility limits,
and recovery requirements are documented in [docs/DEPLOYMENT_GUIDE.md](docs/DEPLOYMENT_GUIDE.md)
and [docs/DISASTER_RECOVERY_RUNBOOK.md](docs/DISASTER_RECOVERY_RUNBOOK.md).

```powershell
npm ci
npm run infra:up
```

## Available Services

- Frontend: http://localhost:3000
- Backend API: http://localhost:8080
- OpenAPI: http://localhost:8080/openapi.json
- Health: http://localhost:8080/health/live
- Readiness: http://localhost:8080/health/ready
- Keycloak: http://localhost:8081
- PostgreSQL: localhost:5432
- Redis: localhost:6379
- NATS: localhost:4222

## Validation

```powershell
npm run lint --workspace=apps/frontend
npm run test --workspace=apps/frontend
npm run build --workspace=apps/frontend
npm run backend:test
npm run backend:lint
```

## Verification status

The current implementation and test limitations are tracked in
[IMPLEMENTATION_STATUS.md](IMPLEMENTATION_STATUS.md). API behavior, database schema intent,
and the latest local test results are documented in
[docs/API_ARCHITECTURE.md](docs/API_ARCHITECTURE.md),
[docs/DATABASE_DESIGN.md](docs/DATABASE_DESIGN.md), and
[docs/INTEGRATION_TEST_REPORT.md](docs/INTEGRATION_TEST_REPORT.md).

Passing local tests and builds do not establish production readiness: live database migrations,
authenticated browser-to-API workflows, cloud deployments, and external provider integrations
remain unverified.
