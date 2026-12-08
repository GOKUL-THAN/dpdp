# Regulatory Monitoring and Change Management

## Monitoring

Official-source monitors poll verified official legal sources on a configurable interval. Every run records HTTP status, hash, last check and next run.

## Document Ingestion

The ingestion service accepts only a source ID that exists in `official_legal_sources` and is marked verified. It:

- Requires HTTPS official-source URLs.
- Blocks cross-host redirects.
- Limits downloaded content to a bounded size.
- Computes SHA-256.
- Records publication/effective dates supplied by authorized reviewers.
- Stores the previous hash and creates a document version.
- Creates an amendment detection when the hash changes.

Raw downloaded content is not stored as source text. Extracted summaries and evidence remain reviewable and source-linked.

## Change Analysis

AI may create:

- A change summary.
- Citations.
- Uncertainty.
- Document-hash references.

AI summaries are draft records. They cannot approve themselves or activate a regulatory rule.

## Human Approval

PostgreSQL triggers require a human reviewer identity and explicit `human_approved=true` before an AI summary or customer impact can be marked approved.

Compliance tasks and alerts may be generated after human-reviewed impact assessment, but no AI summary alone changes a policy rule or legal obligation.

## Customer Impact

Customer impact records link a change to an organisation and processing activity. They preserve affected/not affected decisions, recommended actions and review history.

## Change History

The append-only history record includes:

- Actor.
- Action.
- Previous state.
- New state.
- Source URL.
- Document hash.
- Evidence URL.

## Testing

Automated tests verify AI-only approval is rejected, human customer-impact approval is required and document ingestion records immutable hash metadata.
