# Individual Privacy Rights Management

## Scope and legal configuration

The module accepts and coordinates access, correction, rectification, completion, erasure, portability, restriction, objection, consent withdrawal, grievance, nomination and opt-out requests. This list is a technical vocabulary only; it is **not** a claim that any right applies in a particular jurisdiction.

Nothing is pre-seeded. A customer privacy administrator creates a rule for a specific organisation, jurisdiction and right, including:

- Legal citation and HTTPS official-source URL.
- Explicit applicability notes and configured exemption codes.
- Effective dates, a version, and an IANA timezone for local deadline calculation. Jurisdiction identifiers accept country codes and reviewer-defined regional suffixes such as `US-CA`; these examples are identifiers only and do not imply that any provision is configured.
- A positive deadline amount, explicit unit (`calendar_days`, `calendar_months`, or `business_days`), and start event (`received` or `identity_verified`).
- Whether the start day is included or excluded. Calendar months are clamped to the target month's final day; an inclusive rule subtracts one calendar day from that clamped anniversary.
- For business-day rules, an explicit set of excluded weekdays and holiday calendar. Weekdays use Go's numeric convention (`0` Sunday through `6` Saturday); there is no assumed global weekend.

The rule creator cannot approve their own rule. Approval is append-only; approved rules are immutable and a changed interpretation requires a new version. Activation is limited to an approved rule effective today and rejects overlapping active rule periods for the same right and jurisdiction. Do not copy legal interpretations, deadlines, exemptions, or source URLs from examples without verification by an authorised legal reviewer.

An active rule is an operational configuration, not an automated legal applicability decision. The individual selects a jurisdiction and provides a basis; the case handler can confirm the jurisdiction against another active rule. The workflow currently does not evaluate narrative applicability conditions or determine exemptions automatically. Staff must verify jurisdiction and eligibility and select only an exemption code present on that rule, documenting the reason.

## Public portal

The authenticated management page `/rights` provides a public portal link scoped to the current tenant and organisation:

```text
/individual-rights/{tenantId}/{organisationId}
```

The portal offers only rules that are independently approved, activated and effective for the selected jurisdiction. Submission requires an available right, requester contact details, jurisdiction basis and a description. No configured rule means no request can be submitted under that right/jurisdiction.

On submission the system returns a random bearer token, shown only once, and a request reference. The token is stored only as a SHA-256 hash and must be saved by the requester; it is not recoverable. Public status lookup requires both values and uses a constant-time token comparison. Do not place the access token in a URL, analytics, logs or support tickets. Public portal status is scoped by tenant and organisation and exposes only status, deadline, resolution and portal notifications.

Identity verification is a manual case-team action. The requester portal does not claim to verify identity, email ownership, or legal eligibility. A case handler must attach a protected evidence reference and SHA-256 digest when recording verification. Store the evidence document in an access-controlled evidence repository, not in this request database.

## Workflow

```text
submitted (identity pending)
  -> verify_identity (evidence required; starts configured deadline when applicable)
  -> assign (department required; assignee optional)
  -> in_progress
     -> request_information -> awaiting_individual -> resume
     -> await_department -> awaiting_department -> resume
     -> request_approval -> awaiting_approval -> approve / reject_approval
     -> resolve (requires approval)
     -> deny (requires a configured exemption and documented reason)
     -> escalate -> resume
```

`confirm_jurisdiction` rebinds the case to an active, reviewed and currently effective rule for the same right. If the confirmed rule starts its clock at receipt, the deadline is recomputed from the original receipt time; if it starts at identity verification, the deadline is computed only after verification. All deadline calculations use the configured jurisdiction timezone. Business-day calculations use only the configured excluded weekdays and holidays. No universal deadline, timezone, weekend or start-day convention is applied.

Each state transition, submission, review and evidence registration creates an append-only event in the same transaction. The database prevents changes to rule review history, request events, evidence metadata and portal notifications. Request and rule records are protected by tenant Row-Level Security; application queries also constrain both tenant and organisation.

The initial notification implementation is an in-portal update feed. Email/SMS delivery and delivery receipts require a separately configured notification provider and are not represented as delivered by this implementation.

## API summary

Public routes:

- `GET /api/v1/public/individual-rights/{tenantId}/{organisationId}/rules?jurisdiction=IN`
- `POST /api/v1/public/individual-rights/{tenantId}/{organisationId}/requests`
- `POST /api/v1/public/individual-rights/{tenantId}/{organisationId}/requests/{reference}/status`

Authenticated routes require the tenant context and the `privacy-admin` role:

- `GET|POST /api/v1/rights/rules`
- `POST /api/v1/rights/rules/review`
- `POST /api/v1/rights/rules/activate`
- `GET /api/v1/rights/requests`
- `POST /api/v1/rights/requests/action`
- `GET /api/v1/rights/requests/history`
- `GET|POST /api/v1/rights/requests/evidence`

## Security and operations

- Terminate TLS at the trusted ingress. Apply distributed IP/tenant rate limits, bot protection and request-size limits to public submit/status routes before production exposure.
- Do not log request descriptions, email addresses, access tokens, identity evidence references or response bodies. Configure request-body and query-string redaction at every proxy/telemetry layer.
- Keep evidence documents outside the application database; store only controlled references and digests here. Apply regional residency and retention/deletion schedules to both stores.
- Protect backups, database volumes and transport with the organisation's approved encryption controls and limit staff case access by least privilege. The first release uses the existing coarse `privacy-admin` permission for the entire case queue; finer case/department authorization is a production hardening item.
- Monitor overdue cases against each stored deadline and provide escalation policies; the current UI surfaces deadlines but no scheduled escalation worker is included.
- Public notification feed is not an email delivery system. Configure external notification delivery and verified contact workflows before relying on outbound updates.
- The database migration is `000009_individual_rights_management`; validate it against PostgreSQL and RLS-enabled roles before deployment.

## Known limitations

- Jurisdiction applicability and exemptions are reviewed by humans; no legal rules are shipped or generated.
- Jurisdiction identifiers support country-level codes and a regional suffix; the customer must define consistent identifiers for subnational laws. A code is not an applicability determination.
- Business-day counting excludes the configured weekdays and holiday dates. The customer must configure the correct local calendar and legal counting convention.
- The current workflow does not pause or extend a deadline during information requests, exemptions or other statutory suspension events. Case handlers must follow the approved legal rule and record those events; a configurable pause model is a future extension.
- The public receipt exposes the initial status once; the portal currently provides no passwordless email-link recovery, and a lost token cannot be reset through self-service.
- Public route abuse throttling and outbound email/SMS delivery are ingress/provider responsibilities and must be configured before production.
