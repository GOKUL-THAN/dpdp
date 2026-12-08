# Privacy Intelligence Assistant

The assistant provides advisory research and analysis over tenant- and organisation-scoped sources. It does not make approvals, send notices, change records, or execute privacy operations. Every result is a draft that requires human review.

## Capabilities

Supported task types include regulatory research, legal document search, privacy notice and contract analysis, PII classification assistance, compliance gap analysis, risk summarisation, breach report assistance, audit preparation, regulatory change summaries, and natural-language data inventory search.

Text sources are ingested through `POST /api/v1/assistant/documents`. Supported source types are official legal sources, notices, contracts, assessments, incidents, audits, and other text. PDF/OCR extraction is not included; extract and review document text before ingestion. New sources are pending review and cannot be retrieved until a different reviewer approves them. Approval requires MFA and a rationale. The database prevents self-approval and makes source metadata, chunks, reviews, and access events immutable.

The assistant uses pgvector cosine similarity for approved document chunks. If OpenSearch is configured, it adds lexical candidates using metadata from approved legal sources only; document bodies and tenant documents are not copied into OpenSearch. PostgreSQL re-checks tenant, organisation, approval status, and allowed-role permissions before returning any chunk. Natural-language inventory search uses PostgreSQL full-text matching over real inventory metadata, scoped to the current tenant and organisation.

## Citations and legal safeguards

Official legal sources must include a jurisdiction, regulation, provision, official HTTPS source URL, effective date, issuing authority, and verification date. The independent reviewer is responsible for validating the URL, source, applicable version, and dates. The application does not independently verify a source merely because it was submitted as an official source.

For legal tasks, the assistant suppresses its generated conclusion unless at least one cited, retrieved source has all required legal metadata and has been approved. Citations are built by the server from retrieved records; model-generated URLs and source identifiers are not trusted. Each legal citation includes jurisdiction, regulation, provision, official source, effective date, and verification date. Where evidence is missing, the response is marked `insufficient_evidence`.

Model confidence is an uncalibrated estimate. It is not a legal conclusion or compliance score. Review legal answers with qualified counsel and verify current official materials before relying on them. Regulatory coverage, applicability, and legal deadlines are not inferred solely from model output.

Retrieved document text and user-supplied analysis material are treated as untrusted content. The model receives no tools or operational credentials. Responses always set `requires_human_review=true` and `execution_performed=false`.

Generated answers are encrypted and retained as drafts for independent review. An `assistant-reviewer` may accept a draft for advisory use or reject it with a rationale; this workflow is not legal approval and does not trigger another system action. The append-only review record and answer hash support later audit.

## Data protection and access

The assistant is disabled unless an administrator configures the provider, an independent AES-256 encryption key, and `AI_DATA_PROCESSING_APPROVED=true`. That setting is an explicit deployment-level approval that the configured provider and processing arrangement are authorised for the data and jurisdictions involved. It is not set by default.

Each user action that sends a question, document, supplied analysis material, or permission-matched retrieved excerpts to the configured AI/embedding provider also requires `confirm_external_processing=true`. The UI presents this as a deliberate confirmation. Configure only a provider covered by the organisation's security, residency, and processor requirements; prefer a self-hosted provider where appropriate.

Document chunks are encrypted with AES-256-GCM using tenant-derived keys before persistence in PostgreSQL. Embeddings and operational metadata remain in the database and must be protected by database encryption, access controls, and backup controls. The audit log records hashes, task, model, actor, and cited source IDs, not raw questions, supplied text, or generated answers.

The API requires tenant membership, organisation scoping, an assistant role, and MFA for queries and source ingestion/review. Documents are retrievable only when an allowed role intersects the caller's roles. Assign Keycloak realm roles intentionally:

- `assistant-user`: query approved sources.
- `assistant-curator`: ingest sources and view the source queue.
- `assistant-reviewer`: independently review sources and view the queue.
- `privacy-admin`: operational override for assistant access, still subject to MFA and independent source review.

Do not grant these roles by default to broad user groups. Restrict OpenSearch and PostgreSQL to internal workloads and use TLS and workload-scoped credentials outside local development.

## Configuration

Set all provider settings together:

```text
AI_BASE_URL=https://your-approved-provider.example/v1
AI_API_KEY=<secret from a secret manager>
AI_CHAT_MODEL=<chat model>
AI_EMBEDDING_MODEL=<1536-dimension embedding model>
AI_DOCUMENT_ENCRYPTION_KEY=<base64-encoded random 32-byte key>
AI_DATA_PROCESSING_APPROVED=true
```

The OpenAI-compatible provider must implement `/chat/completions` with JSON-object output and `/embeddings`. Embedding responses must contain exactly 1536 dimensions. Do not reuse the audit-document encryption key.

OpenSearch is an optional lexical metadata accelerator; vector retrieval remains available when it is omitted:

```text
OPENSEARCH_URL=https://your-internal-opensearch.example
OPENSEARCH_USERNAME=<least-privilege service account>
OPENSEARCH_PASSWORD=<secret from a secret manager>
```

The development compose file includes a local, unauthenticated OpenSearch service under the `assistant-search` profile. It is intended only for local development:

```powershell
docker compose --profile assistant-search -f deploy\docker\docker-compose.development.yml up
```

Configure `OPENSEARCH_URL=http://opensearch:9200` only for that development service. Staging and production deployments must use authenticated HTTPS. The backend creates its metadata-only index when first used.

The development and staging PostgreSQL images include pgvector. For managed PostgreSQL, install/allow the pgvector extension before applying migration `000023_privacy_intelligence_assistant`. Keep the encryption key in a secret manager and back it up separately from the database; losing it makes encrypted document chunks unreadable.

## API

- `POST /api/v1/assistant/ask`: submit a task, question, optional analysis text, organisation ID, and provider-processing confirmation.
- `GET /api/v1/assistant/documents?organisation_id=...`: list source metadata for curators/reviewers.
- `POST /api/v1/assistant/documents`: ingest text as a pending-review source.
- `POST /api/v1/assistant/documents/review`: approve/reject a source with an independent reviewer and rationale.
- `GET /api/v1/assistant/answers?organisation_id=...`: MFA-protected answer review queue.
- `POST /api/v1/assistant/answers/review`: accept an answer as advisory or reject it with an independent reviewer and rationale.

Request and response bodies are not cached. Source text and raw prompts are excluded from application access logs and assistant audit records.
