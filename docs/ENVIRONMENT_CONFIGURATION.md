# Environment Configuration

## Development

`.env.development` contains local-only placeholder credentials. It is not suitable for shared or deployed environments.

## Staging

Staging configuration must come from CI or a cloud secret manager. It must use:

- Managed or isolated PostgreSQL.
- TLS database connections.
- Managed or isolated Redis.
- Managed or isolated NATS/Kafka-compatible messaging.
- A staging Keycloak realm.
- Separate service identities and credentials.

## Production

Production requires external configuration for:

- `DATABASE_URL`
- `REDIS_URL`
- `NATS_URL`
- `KEYCLOAK_ISSUER`
- `NEXT_PUBLIC_API_URL`
- `KEYCLOAK_ADMIN_CLIENT_ID`
- `KEYCLOAK_ADMIN_CLIENT_SECRET`
- `KEYCLOAK_WEB_CLIENT_ID`
- Application and frontend image names

Production startup fails if required infrastructure variables are absent. This prevents accidentally starting with development credentials.

## Secret Handling

- Do not place secrets in frontend bundle variables.
- Do not commit private keys or real passwords.
- Grant database roles according to least privilege.
- Rotate Keycloak and database credentials.
- Use separate credentials for migrations, API, workers and integrations.
