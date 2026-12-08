# Local Setup

## Prerequisites

- Node.js 24+
- npm 11+
- Go 1.24+
- Docker Desktop or Docker Engine with Compose
- Make, optionally

## First Setup

```powers
npm ci
cd apps/backend
go mod download
cd ../..
copy .env.example .env.development
```

The repository contains a development environment file. Secrets in `.env.development` are local placeholders only.

## Start the Entire Environment

```powershell
npm run infra:up
```

The services are:

- Frontend: http://localhost:3000
- Backend: http://localhost:8080
- OpenAPI: http://localhost:8080/openapi.json
- Liveness: http://localhost:8080/health/live
- Readiness: http://localhost:8080/health/ready
- Keycloak: http://localhost:8081
- PostgreSQL: localhost:5432
- Redis: localhost:6379
- NATS: localhost:4222

## Stop and Reset

```powershell
npm run infra:down
npm run infra:reset
```

Reset removes persistent database and queue volumes.

## Run Tests

```powershell
npm test
npm run backend:test
```

## Run Linters and Formatters

```powershell
npm run lint
npm run backend:lint
npm run backend:format
npm run prettier:check
```

## Apply Migrations

```powershell
npm run migrate-up
```

## Secure Environment Configuration

- Never commit real secrets.
- Commit only `.env.example`, `.env.development` with local placeholders and staging variable names.
- Production uses secret-manager-injected variables.
- Rotate local placeholders and Keycloak credentials before any shared deployment.
- API keys must remain server-side.
- Add no secrets to `NEXT_PUBLIC_*` variables.

## Staging

Provide a secret-backed environment file and run:

```powershell
docker compose --env-file .env.staging -f deploy/docker/docker-compose.staging.yml up --build
```

## Production

Provide the required variables from an approved secret manager:

- `BACKEND_IMAGE`
- `FRONTEND_IMAGE`
- `DATABASE_URL`
- `REDIS_URL`
- `NATS_URL`
- `KEYCLOAK_ISSUER`
- `NEXT_PUBLIC_API_URL`

Run through the deployment platform rather than exposing secrets in shell history or source control.
