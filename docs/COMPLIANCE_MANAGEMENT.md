# Central compliance management

The compliance engine connects reviewed legal obligations to technical and organisational controls, control owners, evidence, assessment snapshots, and remediation work. It is an operational evidence system—not a legal opinion, certification, or automatic declaration of compliance.

## Framework and obligation registry

`GET /api/v1/compliance/frameworks` lists the initial framework identifiers: `GDPR`, `DPDP`, `CCPA_CPRA`, and `LGPD`. Framework codes are extensible for additional standards. A framework code does not itself establish that a law applies.

Create an obligation with `POST /api/v1/compliance/obligations`. Each obligation must include its framework and jurisdiction, a unique code, exact source citation, official HTTPS source URL, and effective dates. New obligations start in `pending_review`. An independent privacy administrator with trusted MFA approves or rejects the obligation at `/obligations/review`. Where provided, a linked regulatory-catalog obligation must already have approved legal review and active status.

The engine intentionally does not seed interpreted provision text or claim that a framework catalog is a complete legal control set. Legal teams must verify each obligation’s source, jurisdictional scope, applicability, and operative dates before approval. This is especially important for DPDP Act/Rules commencement and phased provisions.

## Controls, mappings, and evidence

Create technical or organisational controls at `POST /api/v1/compliance/controls`, including an owner, implementation status, and one or more evidence requirement codes. Reassign an owner at `/controls/owner` and record status changes at `/controls/status`; both require a rationale and create audit entries. Controls can be mapped to approved obligations at `/mappings`; a different privacy administrator with MFA reviews each mapping at `/mappings/review`.

Submit evidence references—not uploaded document contents—at `/evidence`, with a SHA-256 content hash and optional validity end. References may use HTTPS, S3, Azure, or Vault URI schemes, and may not embed credentials or query parameters. Evidence starts pending and needs independent MFA-authenticated review at `/evidence/review`. Only verified evidence that is current at assessment time is considered. Expired and unreviewed evidence does not support an obligation.

## Assessments and reports

`POST /api/v1/compliance/assessments` snapshots active, approved obligations for a framework and organisation. Per-obligation outcomes are:

- `supported`: every approved control mapping has an implemented control and current, independently verified evidence for every declared evidence requirement.
- `gap`: one or more mapped controls are planned, unimplemented, or ineffective.
- `insufficient_evidence`: mappings exist, but control status or verified evidence does not establish support.
- `not_assessed`: no independently approved control mapping exists.

The engine never computes legal compliance from self-reported percentages. A control marked implemented without verified evidence is insufficient evidence, not a supported obligation. Assessment records retain evidence IDs, control states, reasons, actor, framework, and timestamp as immutable snapshots. Later evidence does not rewrite a prior assessment; run a new assessment to capture it.

`GET /api/v1/compliance/report` returns obligation review-state counts, the latest assessment, and open/overdue remediation counts. It does not produce a percentage or an overall legal compliance verdict.

## Remediation, audit, and access

Create an assigned remediation plan with an owner and due date at `/remediations/plans`. Add assigned deadline-bound tasks at `/remediations/tasks`, then advance tasks with rationale at `/remediations/tasks/action`. Plan status follows its task states. `GET /api/v1/compliance/audit` provides the append-only tenant- and organisation-scoped workflow history.

All records are tenant- and organisation-scoped with forced PostgreSQL row-level security. Writes require the privacy-admin role; obligation, mapping, and evidence approvals also require trusted MFA and a reviewer different from the creator. Read routes require authenticated tenant membership.

## API route summary

- `GET /compliance/frameworks`
- `GET|POST /compliance/obligations`; `POST /compliance/obligations/review`
- `GET|POST /compliance/controls`; `POST /compliance/controls/status`; `POST /compliance/controls/owner`
- `GET|POST /compliance/mappings`; `POST /compliance/mappings/review`
- `GET|POST /compliance/evidence`; `POST /compliance/evidence/review`
- `GET|POST /compliance/assessments`
- `GET|POST /compliance/remediations/plans`
- `GET|POST /compliance/remediations/tasks`; `POST /compliance/remediations/tasks/action`
- `GET /compliance/report`; `GET /compliance/audit`

All routes are prefixed with `/api/v1` and require `organisation_id` where appropriate.
