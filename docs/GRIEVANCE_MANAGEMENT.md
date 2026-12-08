# Privacy Grievance and Complaint Management

## Scope and legal configuration

The grievance module records privacy complaints, assigns jurisdiction-specific response timelines, manages investigation and resolution, and tracks regulatory escalation. It is a workflow and evidence system, not a legal decision engine.

No legal deadlines or jurisdiction rules are seeded. A grievance manager must configure each timeline as either a law-backed rule or an organisational policy, including its source, version, effective dates, deadline unit and amount, timezone, start event, start-day convention, and optional business-day calendar. Law-backed rules require a legal citation and HTTPS official source. A different reviewer with trusted MFA must approve a rule; activation also requires trusted MFA. An activated rule must be approved and effective, and its effective period cannot overlap another active rule for the same organisation, jurisdiction and complaint category. Reviewed rules are immutable; create a new version when the interpretation changes.

Complaint intake is accepted only when a matching, active and effective rule exists. A rule can start its clock on receipt or triage. For a triage-triggered rule, no deadline is asserted until triage; triage records the exact rule version and computes the deadline. Business-day calculations use only the configured excluded weekdays and holidays. These calculations implement configured inputs; they do not establish that a law applies, determine a complainant's rights, or verify that the configured period is legally correct.

## Complaint lifecycle

Cases are received, triaged, investigated, optionally set to awaiting complainant or escalated, and resolved only after independent review. An authorised manager can withdraw an active case or reopen a resolved case. Assignment and lifecycle changes are recorded with an append-only event in the same database transaction. Reporter and intake details are immutable. Case communications and supporting document references are retained with the case history.

Public submissions return a complaint reference and one-time random tracking token. Only the token's SHA-256 hash is stored; the token is not recoverable. Status lookup requires both values and compares the token in constant time. The public response exposes no reporter details, internal notes, or proposed-but-unapproved resolution. Only explicitly public outbound communications appear in the public status feed.

Communications are records only: the API does not send email, letters, phone calls, or regulatory notices. Regulatory escalations require a source-backed request, independent reviewer approval with trusted MFA, then a staff member must manually deliver the notice and record external delivery evidence and any acknowledgment. This tool does not determine whether an authority must be notified or calculate a statutory notification duty automatically.

## Roles and access

- `grievance-officer`: creates staff cases and works cases assigned to them.
- `grievance-manager`: configures timelines, manages the organisation case queue, assigns and withdraws cases, and views aggregate reports.
- `grievance-reviewer`: performs independent timeline, resolution, and regulatory-escalation reviews; review actions require trusted MFA. Reviewers receive read-only broad case/document access.
- `privacy-admin`: acts as a manager and reviewer.

Reviews reject self-approval even if the caller has the reviewer role. Tenant RLS and tenant/organisation-scoped queries protect records. Case queue access is assigned-officer scoped for officers; managers and MFA-backed reviewers can inspect the organisation queue. Supporting documents use the existing encrypted file store; the database stores metadata, size, and SHA-256 digest. Uploads are limited to PDF, plain text, PNG, or JPEG, with a 10 MiB maximum. Downloads re-check the decrypted content hash and record access in case history.

## API summary

Unauthenticated public routes:

- `POST /api/v1/public/grievances/{tenantId}/{organisationId}/complaints`
- `POST /api/v1/public/grievances/{tenantId}/{organisationId}/complaints/{reference}/status`

Authenticated routes require tenant membership. Role and MFA requirements are enforced by the API:

- `GET|POST /api/v1/grievances/rules`; `POST /rules/review`; `POST /rules/activate`
- `GET|POST /api/v1/grievances/complaints`; `POST /complaints/action`; `POST /complaints/review`
- `GET|POST /api/v1/grievances/complaints/communications`
- `GET|POST /api/v1/grievances/complaints/documents`; `GET /api/v1/grievances/documents/{documentId}`
- `GET|POST /api/v1/grievances/complaints/escalations`
- `POST /api/v1/grievances/escalations/review`; `POST /api/v1/grievances/escalations/action`
- `GET /api/v1/grievances/complaints/history`; `GET /api/v1/grievances/report`

The report contains aggregate counts by status, category and jurisdiction, plus overdue, escalation-due and unassigned totals. It is calculated on request; there is no background deadline monitor or automated reminder delivery.

## Security and operations

- Configure TLS, IP and tenant rate limits, bot protection, request-size limits, and abuse monitoring on the public intake and status routes before public exposure.
- Do not log complaint descriptions, reporter contact information, tracking tokens, communication bodies, or document content. Redact request and response bodies at the ingress and telemetry layers.
- Protect PostgreSQL and backups with approved encryption and strict access controls. Configure the shared encrypted document store and its key before enabling uploads; database and file-store backups must follow the same regional residency and retention controls.
- Review role assignments periodically. The public token is a bearer credential: do not put it in URLs, analytics, support tickets, or logs.
- Apply retention rules to complaint data and evidence under the organisation's approved retention schedule. This migration deliberately prevents deletion of case records and their audit events; retention/deletion integration is required before production retention periods can be enforced.
- Migration: `000022_grievance_complaint_management`.

## Known limitations

- No default legal rules, response periods, regulatory contacts, or jurisdictional applicability decisions are included.
- Public abuse throttling and outbound notice delivery are deployment/provider responsibilities.
- Deadline pause/suspension rules, automated reminders, response templates, and external regulatory submission integrations are not implemented.
- `jurisdiction_basis` is a staff- or complainant-provided explanation; it is not independently verified by the system.
- Validate the migration against the deployed PostgreSQL version and verify RLS behavior using the production database roles before rollout.
- Newly added Keycloak grievance roles are not assigned automatically; an administrator must grant them to approved users.
