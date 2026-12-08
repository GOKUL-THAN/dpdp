# Security incident and personal data breach management

The incident API records security events, investigations, evidence, affected systems and data, and jurisdiction-specific notification obligations. An incident is not automatically classified as a personal data breach or reportable event. Responders record the assessment and triggering events; each notification recipient has a separate obligation and review/send history.

## Workflow

1. Register an incident at `POST /api/v1/incidents`, or ingest a deduplicated monitoring alert at `POST /api/v1/incidents/alerts`.
2. Record affected systems and personal-data categories at `/api/v1/incidents/targets`. Classify severity and assess risk with `/api/v1/incidents/actions`.
3. Record the verified occurrence time for controller awareness (`establish_awareness`), processor awareness (`establish_processor_awareness`), and breach confirmation as applicable. These events are append-only and their occurrence times, not incident creation time, drive notification deadlines.
4. Record investigation events, root cause, containment/remediation, lessons learned, and evidence references. Evidence is stored outside the incident database; this API stores the protected reference and SHA-256 integrity hash.
5. Review the available legal rule templates at `GET /api/v1/incidents/rules/templates`. Create organization-specific rule versions with an official source URL, exact source hash, effective dates, and a valid IANA timezone. A separate legal reviewer must verify the source and approve/activate each rule.
6. Create a separate obligation for each recipient at `/api/v1/incidents/obligations`. The server binds it to the earliest matching recorded trigger event, applies the legal rule’s effective-date and risk conditions, and calculates any fixed deadline from that event.
7. A legal reviewer approves the notification or records why it is not required. For a rule permitting an extension, a responder records the request first and a legal reviewer records the granted extension with its approval reference and evidence hash. A notifier records external dispatch evidence at `/api/v1/incidents/obligations/action`; this API does not send notifications.
8. Close an incident only after root cause and remediation are recorded and no notification obligations remain open. Record lessons learned before closure when appropriate.

## Included legal templates

Templates are inactive and do not constitute legal advice. They have no pre-filled source hash: compute the SHA-256 hash from the exact official source document reviewed, and require independent legal review before activation. Keep jurisdiction applicability, exceptions, amendments, and effective dates current.

### India: DPDP Act and Rules

The templates cite section 8(6) of the Digital Personal Data Protection Act, 2023 and Rule 7 of the Digital Personal Data Protection Rules, 2025, notified as G.S.R. 846(E) on 14 November 2025. Rule 7 workflows are effective **14 May 2027** under the Rules' deferred commencement provision; no Rule 7 obligation can be created for an earlier awareness event.

- Affected Data Principals: notify **without delay** after awareness of a personal data breach (Rule 7(1)).
- Data Protection Board initial intimation: notify **without delay** after awareness (Rule 7(2)(a)).
- Data Protection Board detailed information: provide it within **72 hours** of awareness (Rule 7(2)(b)). A longer period is available only if permitted by the Board on written request; record the request and the Board's grant separately.

Official source: [Digital Personal Data Protection Rules, 2025, Gazette of India (G.S.R. 846(E))](https://egazette.gov.in/WriteReadData/2025/267650.pdf).

### European Union: GDPR

- Supervisory authority: notify without undue delay and, where feasible, no later than **72 hours after becoming aware** of a personal data breach, unless it is unlikely to result in a risk to individuals' rights and freedoms (Article 33(1)). If late, record the reasons. Where information cannot be provided at once, provide it in phases without undue further delay (Article 33(4)).
- Processor to controller: notify without undue delay after becoming aware (Article 33(2)).
- Affected individuals: communicate without undue delay if the breach is likely to result in a **high risk**, subject to the Article 34(3) exceptions.

Official source: [Regulation (EU) 2016/679, Articles 33–34, EUR-Lex](https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng).

The GDPR 72-hour deadline is elapsed time from the recorded controller-awareness event, not 72 business hours. Other jurisdictions and required parties are configured through the same reviewed rule model rather than inferred from these templates.

## API and authorization

- Incident registration, alerts, targets, timeline, evidence, and workflow actions require an authenticated tenant member with `incident-responder` or `privacy-admin` as appropriate; alert integrations may use `incident-ingest`.
- Rule templates and rule listing require `incident-responder`, `privacy-admin`, or `legal-reviewer`. Creating rules requires `privacy-admin`; reviewing and activating them requires `legal-reviewer`.
- Obligation approval and not-required decisions require `legal-reviewer`; external send evidence requires `incident-notifier` or `privacy-admin`. Extension requests require `incident-responder` or `privacy-admin`, and recording a grant requires `legal-reviewer`.
- See `/openapi.json` for request shapes and responses. Timeline, evidence, and rule-review records are append-only and tenant isolated.

Rules are organization-scoped and source-versioned. This workflow supports legal review and deadline tracking; it does not determine legal applicability automatically, replace counsel, or submit notices to regulators, individuals, or other parties.
