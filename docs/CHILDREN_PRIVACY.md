# Children's privacy and guardian management

The child privacy module stores organisation-specific, versioned policy profiles for each jurisdiction. There is no global age default: a policy must cite an official legal source, be independently reviewed, and be explicitly activated for a non-overlapping effective period. Missing, expired, or unreviewed policy produces `legal_review_required`; unknown or stale age produces `age_assurance_required`, never an adult assumption.

## Jurisdiction configuration

Create a draft at `POST /api/v1/children/policies`, submit it at `/policies/submit`, have a different privacy administrator review it at `/policies/review`, and activate the approved version at `/policies/activate`. Reviews and activation require trusted MFA evidence. Configure each jurisdiction independently, including:

- The minimum digital-consent age and the distinct age threshold used to determine whether the person remains a child.
- Whether guardian consent applies, whether it is limited to direct offers of services to children or to consent-based processing, and whether a verified guardian relationship is mandatory.
- Whether behavioral tracking, behavioral monitoring, and targeted advertising are prohibited for children.
- Official source, legal citation, and commencement/effective dates.

These settings are legal-review inputs, not a substitute for counsel. For example, GDPR Article 8 applies to consent under Article 6(1)(a) for an information-society service offered directly to a child; the default age is 16, and Member States may lower it to no less than 13. Configure the relevant Member State separately. GDPR does not create a blanket advertising ban in Article 8; configure restrictions only where the applicable law or approved policy requires them.

For India, configure the child threshold and guardian-consent and processing restrictions against the Digital Personal Data Protection Act, 2023, section 9, and the applicable DPDP Rules. The Rules have phased commencement; enter and review the actual effective date from the relevant official commencement notification instead of assuming that publication alone makes a requirement operative.

Official references:

- [India DPDP Rules, 2025, Gazette notification](https://egazette.gov.in/WriteReadData/2025/267650.pdf)
- [GDPR, including Article 8, EUR-Lex](https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng)

## Age assurance and data minimisation

Set `AGE_ASSURANCE_ENDPOINT` and `AGE_ASSURANCE_TOKEN` together to enable the HTTPS age-assurance gateway. The token must contain at least 32 characters and be stored in the deployment secret manager. The gateway receives only the short-lived provider assertion, jurisdiction, minimum digital-consent age, and child-age threshold. It must return a threshold-relative `age_band`, provider and method identifiers, a SHA-256 evidence hash, and an expiry. Redirects, unknown response fields, exact ages, dates of birth, and identity-document fields are rejected or not persisted.

The accepted age bands are:

- `under_guardian_consent_age`
- `child_above_guardian_consent_age`
- `at_or_above_child_age`

Only the band, thresholds used, provider/method, evidence hash, and validity period are retained. The assertion itself is transient and is never logged or stored. The connector is optional at deployment; without it, age-assurance requests return service unavailable and evaluation remains fail-closed.

## Guardian verification and consent

A parent or legal guardian submits a relationship using pseudonymous UUID or SHA-256 subject references and an evidence hash. A different, MFA-authenticated privacy administrator records the verification decision and rationale. Raw identity documents, names, email addresses, phone numbers, birth dates, and government identifiers are not accepted as child or guardian references and are not stored. `document_review` means the evidence is reviewed outside this service; only its hash is retained.

Only the authenticated guardian associated with a verified relationship can record a purpose-specific consent grant or withdrawal. The request names a published privacy notice; the backend resolves and records its code, version, and content hash, and requires that notice to cover the selected purpose and jurisdiction. The append-only event also records the policy, action, idempotency key, and evidence hash. A withdrawal is accepted only when a prior grant exists. The current policy decision requires consent from a currently verified guardian when that jurisdiction's configured conditions apply.

## Evaluation and audit

`POST /api/v1/children/evaluate` evaluates one subject, purpose, jurisdiction, age band, guardian relationship/consent, and processing flags. Results include the decision, reasons, jurisdiction policy version, and age band; every evaluation is audited. Child restrictions apply to both under-consent-age children and older minors, while guardian-consent requirements can be scoped to the lower digital-consent threshold. Active restrictions deny behavioral tracking, behavioral monitoring, or targeted advertising as configured for that jurisdiction.

All records are tenant- and organisation-scoped with forced PostgreSQL row-level security. Policy definitions, age assessments, consent evidence, and audit events are retained as immutable evidence; relationship decisions have guarded transitions. `GET /api/v1/children/audit` returns the append-only audit history.

