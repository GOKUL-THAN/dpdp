# Third-party privacy risk management

The vendor API maintains a tenant- and organisation-scoped processor inventory and its privacy governance evidence. All operations require tenant authentication and a governance role; PostgreSQL row-level security provides the storage boundary. See `/openapi.json` for request and response schemas.

## Workflow

1. Register a vendor with its legal identity, role, services, data categories, and processing jurisdictions at `POST /api/v1/vendors`. Registration starts in `pending_review`; an independent vendor reviewer or privacy administrator must approve or reject it at `/api/v1/vendors/review`.
2. Record contracts at `/api/v1/vendors/contracts`. The API stores document references and SHA-256 hashes, not contract files. Submit drafts for independent legal review through `/contracts/submit` and `/contracts/review`. Approved contract terms are immutable; create a new contract record for amendments. Query approved contracts nearing expiry at `/contracts/expiring`; notifications are not sent automatically.
3. Add subprocessors as vendor records and propose parent/subprocessor relationships at `/api/v1/vendors/relationships`. Both vendors must be approved, relationship cycles are rejected, and an independent reviewer must approve or reject the relationship. Approval requires the subprocessor to have an effective, unexpired, approved DPA when its role is `subprocessor`.
4. Retrieve the fixed, versioned security questionnaire at `/api/v1/vendors/questionnaire`. Submit the completed answers, risk profile, and reassessment interval to `/api/v1/vendors/assessments`. Scoring is calculated server-side; answers and scores are immutable and require independent review. Due reassessments are queryable at `/api/v1/vendors/assessments/due`.
5. Record certifications, audit reports, insurance, and other evidence at `/api/v1/vendors/evidence`. Evidence is stored as an external reference, SHA-256 hash, and optional validity dates; upload and retention of the underlying files belong to the configured evidence repository.
6. Map approved vendors to data assets, processing activities, and international transfers at `/api/v1/vendors/mappings`. A processing-activity mapping identifies both its privacy notice and associated data asset. A processor or subprocessor must have an effective, unexpired, approved DPA before mappings can be added.
7. Request time-bounded vendor system access at `/api/v1/vendors/access`. A different reviewer must approve, reject, or revoke it at `/access/review`. Approving access for a processor or subprocessor requires a current approved DPA. Record observed access use at `/access/use`; this endpoint does not synchronize access from external systems. Access expiry is recorded, but automatic revocation is not performed.
8. Track risk findings as remediation records. A remediation may be started, resolved with evidence, and independently verified before closure. Use `/api/v1/vendors/history` for the append-only governance event timeline.

## Risk scoring

The current questionnaire version is `1`. It contains fixed questions and weights; all questions must be answered with `yes`, `partial`, or `no`, except eligible controls may use `not_applicable`. Subprocessor oversight cannot be marked not applicable when subprocessors exist, and transfer safeguards cannot be marked not applicable when the profile indicates an international transfer.

The server calculates an inherent exposure score from data sensitivity, volume, system criticality, access level, international transfer, and subprocessor count. Questionnaire maturity reduces inherent exposure by up to 35%. Residual score bands are low (<25), moderate (<50), high (<75), and critical (75-100). The assessment interval is limited to 30-365 days. Scores support prioritisation and do not replace legal or security judgement.

## API and controls

- Vendor records and related resources are tenant- and organisation-scoped.
- Creation and high-impact workflow transitions are independently reviewed; database triggers require matching review records for state changes.
- Contract terms, assessment evidence, reviews, and event history are immutable/append-only. Amendments and reassessments create new records.
- `vendor-manager` and `privacy-admin` manage inventory and requests; `vendor-reviewer`, `legal-reviewer`, and `security-analyst` have read/review permissions according to operation. The API enforces operation-specific roles.
- Mapping a vendor to a processing activity or transfer records a relationship; it does not itself approve the underlying processing activity or international transfer.
- Contract expiry, reassessment due dates, and access expiry are queryable tracking data. This module does not send email alerts, automatically expire access, or connect to external vendor identity/access systems.

The governance history records application workflow actions, not a complete record of actions performed inside a vendor's systems. Review source evidence and the organisation's approved policies before granting access or relying on a vendor assessment.
