# Enterprise Audit and Evidence Management

The audit module provides tenant- and organisation-scoped audit projects, approval, scope definition, read-only auditor assignments, control-test history, encrypted evidence attachments, findings, corrective actions, reports, and tamper-evident event history. It is an operational record system; it does not determine legal compliance.

## Workflow

1. An `audit-manager` or `privacy-admin` creates a project with an audit type and optional schedule.
2. The manager adds project scopes and assigns auditor subjects to individual scopes. Scopes and assignments are immutable; an assignment can be revoked, and a replacement assignment is a new history record.
3. An `audit-reviewer`, `audit-manager`, or `privacy-admin` who is not the project creator approves or rejects the project. Approval requires at least one defined scope and trusted MFA.
4. After approval, managers record append-only control tests, evidence records, findings, and corrective actions. A corrected control test is a new test that supersedes the earlier test.
5. Evidence attachments are uploaded as new versions. Each version is immutable and remains unavailable to auditors until an independent reviewer approves it with trusted MFA.
6. Accepted findings can have due-dated corrective actions. Owners can start and resolve assigned actions; a different audit reviewer verifies resolution. Managers can reopen or cancel eligible actions.
7. Managers generate immutable report snapshots. A different reviewer can approve or reject each report version. A report contains the project scope, test results, findings, actions, approved evidence metadata and hashes, and active auditor assignments.
8. Project events are appended to a per-project SHA-256 hash chain. Managers can verify the complete chain and report snapshot hashes. Evidence downloads are logged in the same chain.
9. Managers can request closure after the latest report is approved, review queues are empty, all corrective actions are verified or cancelled, and no substantive audit changes have occurred since report approval. A different MFA-backed reviewer approves or rejects the request. While review is pending, project writes and assigned-auditor access are suspended; rejection reopens the project, while approval closes it permanently.

## Auditor access

An `audit-auditor`, `external-auditor`, or existing `privacy-auditor` can only read active or closed projects and scopes for which their authenticated subject has an active assignment. During closure review, assigned-auditor access is suspended; it resumes if closure is rejected and remains available after closure unless the assignment is revoked. The API checks the assignment on each read and each attachment download. Auditors see approved evidence versions only. They cannot create or change projects, scopes, tests, evidence, findings, actions, assignments, or reports. Revoking an assignment immediately removes that scope from subsequent reads, including after project closure. `audit-reviewer` reviewers are not auditors: with trusted MFA, they can inspect projects and pending evidence across the project to make independent review decisions. Their review authority does not grant them project-management or audit-record creation rights.

Audit managers and privacy administrators have tenant-scoped management access. Review decisions additionally require an `audit-reviewer`, `audit-manager`, or `privacy-admin` role, trusted MFA, a non-self reviewer, and a rationale.

## Document protection

Attachments are stored outside PostgreSQL. The built-in filesystem store encrypts each document with AES-256-GCM using a tenant-derived key, random nonces, and tenant/object-bound authenticated data. Files and per-tenant directories are created with owner-only permissions; existing evidence versions cannot be overwritten. Plaintext SHA-256 hashes and lengths are verified after decrypting each download. Attachments are returned as `application/octet-stream` with `Content-Disposition: attachment`, `nosniff`, and `no-store`.

The upload API accepts PDF, UTF-8 text, PNG, JPEG, DOCX, and XLSX attachments up to 25 MiB. Filename extensions and detected content signatures must match the declared type. Uploaded bytes are not stored in the database. The module does not scan for malware; deploy an approved scanning workflow before evidence is used if your environment requires one.

Set `AUDIT_DOCUMENT_ROOT` to an absolute writable path and `AUDIT_DOCUMENT_ENCRYPTION_KEY` to a base64-encoded random 32-byte key. Both settings must be configured together. In production, the backend requires both settings and uses the persistent `audit_documents` volume in `deploy/docker/docker-compose.production.yml`. Keep backups encrypted and tenant-controlled. Preserve the encryption key securely: replacing it without a managed re-encryption/rotation procedure makes existing attachments unreadable. The built-in filesystem backend is intended for a protected persistent volume; larger deployments can implement the `DocumentStorage` interface with a private object store and managed key service.

Local development may leave both settings empty; metadata APIs still work, while attachment upload and download fail closed as unavailable. To enable local attachment storage, configure an absolute path and a unique development key in `.env`, then recreate the backend container.

## API

All endpoints are under `/api/v1/audits` and require authenticated tenant context:

| Endpoint | Methods | Purpose |
| --- | --- | --- |
| `/projects` | GET, POST | List assigned projects or create a pending project |
| `/projects/review` | POST | Independently approve or reject a project |
| `/project-closures` | GET, POST | List closure history or request closure of a completed project |
| `/project-closures/review` | POST | Independently approve closure or return a project to active status |
| `/scopes` | GET, POST | List assigned scopes or add a scope to a pending project |
| `/assignments` | GET, POST | List or assign auditors by scope |
| `/assignments/revoke` | POST | Revoke an assignment without erasing its history |
| `/control-tests` | GET, POST | List or append test results |
| `/evidence` | GET, POST | List evidence metadata or create a scoped evidence record |
| `/evidence/versions` | POST | Upload a raw attachment body; requires `X-Audit-Evidence-ID` and URL-escaped `X-Audit-File-Name` headers |
| `/evidence/review` | POST | Independently approve or reject an attachment version |
| `/evidence/download` | GET | Download an approved attachment using `version_id` |
| `/findings` | GET, POST | List or create findings |
| `/findings/review` | POST | Independently accept or reject a finding |
| `/corrective-actions` | GET, POST | List or assign corrective actions |
| `/corrective-actions/action` | POST | Start, resolve, independently verify, reopen, or cancel an action |
| `/reports` | GET, POST | List or generate immutable report versions |
| `/reports/review` | POST | Independently approve or reject a report |
| `/history` | GET | Read paginated project history (auditors receive assigned-scope events only); optional `before_sequence` and `limit` (1-1000), returns `next_before_sequence` |
| `/integrity` | GET | Verify the full event chain (manager roles only) |

Read endpoints require `organisation_id`; project-level endpoints also require `project_id`. See `/openapi.json` for operation descriptions. Document uploads send raw file bytes, not JSON or base64.

## Data integrity and operations

Migrations `000020_audit_evidence_management` and `000021_audit_project_closure` enable forced tenant RLS on every audit table. Project reviews and closure transitions, evidence-version reviews, finding reviews, report reviews, corrective-action transitions, assignment revocations, scope records, control tests, report snapshots, and event history are guarded by database constraints/triggers. The event-chain verifier detects missing, reordered, or altered events and verifies each report snapshot against its hash. The chain is stored in PostgreSQL; for stronger protection against privileged database administrators, periodically export and independently anchor signed chain-head hashes in a separately controlled system.

Evidence and event records are retained append-only. Define retention, legal hold, export, backup, access-review, malware-scanning, key-rotation, and incident-response procedures for the deployment. Do not mount the document volume into untrusted workloads. Restrict key access to the backend secret-management boundary.
