# Authentication and Identity

## Identity Provider

Keycloak is the authoritative identity provider. OAuth 2.0 authorization code flow with PKCE is used by the Next.js application.

## Supported Flows

- Registration through Keycloak.
- Login through Keycloak.
- Logout and refresh-token revocation.
- Password reset by verified email action.
- Email verification during registration or administrator action.
- TOTP MFA through required actions.
- Enterprise SSO and OIDC identity providers.
- Session listing and remote logout through Keycloak administration APIs.
- Login history through Keycloak event APIs.
- User invitation and required-action delivery.
- Enable and disable lifecycle operations.

## Token Handling

The frontend uses `keycloak-js`, starts the SSO check, uses PKCE S256 and refreshes access tokens before expiration. Refresh tokens are revoked on reuse.

The Go backend verifies bearer tokens against Keycloak discovery/JWKS. The verifier checks issuer and configured client ID. Realm roles and optional tenant/organization claims are copied into the authorization context.

## Authorization

The middleware rejects missing, invalid and expired bearer tokens. Administrative handlers require the `privacy-admin` realm role. Session and login-history handlers only expose data for the authenticated subject.

The audit module uses the `audit-manager`, `audit-reviewer`, `audit-auditor`, `external-auditor`, and `audit-action-owner` realm roles. Existing `privacy-admin` users can manage audits, and `privacy-auditor` grants read-only access restricted to explicitly assigned, active audit scopes. Evidence, project, finding, report, and corrective-action approvals require a separate reviewer with trusted MFA.

## Account Lockout

The Keycloak realm enables brute-force protection. Five failures trigger progressive lockout. Lockout state and login events remain in Keycloak.

## MFA

The realm enables TOTP required actions and can prompt users to configure TOTP. Enterprise identity providers must configure MFA according to their own assurance policy.

## Session and Device Management

- Keycloak account console manages account security and devices.
- Backend `/api/v1/auth/sessions` lists sessions for the authenticated subject.
- Backend `DELETE /api/v1/auth/sessions/{sessionId}` terminates an owned session.
- Backend `/api/v1/auth/history` lists login events for the subject.

## Invitations and Lifecycle

Administrators with `privacy-admin` can:

- Invite a user and send verification/password actions.
- Send password reset actions.
- Send email verification actions.
- Disable or enable a user.

These operations require the backend Keycloak service account and must use least-privilege realm-management roles.

## Environment Variables

- `KEYCLOAK_ISSUER`
- `KEYCLOAK_WEB_CLIENT_ID`
- `KEYCLOAK_ADMIN_CLIENT_ID`
- `KEYCLOAK_ADMIN_CLIENT_SECRET`
- `NEXT_PUBLIC_KEYCLOAK_URL`
- `NEXT_PUBLIC_KEYCLOAK_REALM`
- `NEXT_PUBLIC_KEYCLOAK_CLIENT_ID`
