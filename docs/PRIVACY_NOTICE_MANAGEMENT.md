# Privacy Notice Management

## Notice lifecycle

Notices are organisation-scoped, numbered versions. A draft can be edited, linked to processing purposes and inventory activity records, localized, then submitted for review. Review decisions are append-only. Approval is only possible after submission and is blocked when the submitter is also the approver. Publication is only possible after approval. Published notice content and translations are immutable; create a new notice version for later changes.

Purpose links reference `privacy_purposes`, whose `processing_authority` remains distinct from consent. Activity links reference tenant-scoped `data_inventory_assets`; their processing-purpose and legal-basis fields remain the inventory source of context. Consent events already reference the exact notice ID and version used at collection. Notice acknowledgement is a separate append-only record and does not imply consent.

## Templates, languages, and public links

Templates are created by customers for a jurisdiction, language, and version. They remain drafts until a different privacy administrator approves them against an HTTPS source URL. No jurisdiction-specific legal text is pre-seeded or presented as legal advice. An approved template can be selected to supply the initial draft content.

The base notice has a language code, with additional language versions stored as translations. Translations are reviewed together with the parent notice version, locked on submission, and published only after approval. Public retrieval requires an exact published locale; the API does not silently substitute another language.

- Public API: `GET /api/v1/public/privacy-notices/{tenantId}/{noticeId}/{locale}`
- Human-facing page: `/public-notice/{tenantId}/{noticeId}/{locale}`

The public API returns only a published notice. Share URLs can be derived from its tenant, notice ID, and locale; IDs are not treated as authorization secrets.

## Reviews, history, notifications, and acknowledgement

`POST /api/v1/privacy/notices/review` accepts `submit`, `approve`, or `reject`. Approve/reject decisions require a submitted draft. The review history records decisions and publication and is append-only. A rejected draft can be revised and resubmitted.

Publishing creates an in-app notice-change notification for each active member of the organisation. Members can list their own notifications and mark them read. The notification table is a durable in-app inbox; no email or external delivery connector is configured by this module.

An authenticated user can acknowledge the exact published notice and locale via `POST /api/v1/privacy/notices/acknowledge`. The subject and source application come from verified OIDC claims. Duplicate acknowledgements are idempotent.

## AI-assisted drafting

Drafting is optional and disabled unless all three environment variables are configured:

- `NOTICE_AI_BASE_URL`: OpenAI-compatible provider base URL ending in the API version path (for example `/v1`).
- `NOTICE_AI_API_KEY`: secret supplied through the deployment secret manager or local environment file.
- `NOTICE_AI_MODEL`: model identifier.

The provider URL must use HTTPS except for a loopback provider in non-production. The administrator explicitly invokes the draft endpoint. The payload excludes organisation IDs and subject-level records; it contains the notice metadata, selected purpose codes, jurisdictions, and facts entered by the operator. Do not enter personal data in the facts field. The model is instructed not to invent legal requirements and to mark missing information for legal review. Its response is returned as an unsaved suggestion only: it is not itself a notice version, approval, or publication.

## API summary

| Endpoint                                    | Methods   | Function                                         |
| ------------------------------------------- | --------- | ------------------------------------------------ |
| `/api/v1/privacy/notices`                   | GET, POST | List or create a versioned draft                 |
| `/api/v1/privacy/notices/{noticeId}`        | PUT       | Revise a draft or rejected version               |
| `/api/v1/privacy/notices/review`            | POST      | Submit, approve, or reject                       |
| `/api/v1/privacy/notices/publish`           | POST      | Publish an approved version                      |
| `/api/v1/privacy/notices/translations`      | GET, POST | List or save draft translations                  |
| `/api/v1/privacy/notices/history`           | GET       | Read append-only review/publication history      |
| `/api/v1/privacy/notices/acknowledgements`  | GET       | Privacy-admin audit of recorded acknowledgements |
| `/api/v1/privacy/notice-templates`          | GET, POST | List or create jurisdiction/language templates   |
| `/api/v1/privacy/notice-templates/review`   | POST      | Approve or reject a template                     |
| `/api/v1/privacy/notices/acknowledge`       | POST      | Record an authenticated user acknowledgement     |
| `/api/v1/privacy/notices/notifications`     | GET       | List the current user's notice notifications     |
| `/api/v1/privacy/notices/notifications/ack` | POST      | Mark a notification read                         |
| `/api/v1/privacy/notices/ai-draft`          | POST      | Request an unsaved AI draft suggestion           |

All management data uses forced tenant RLS. Review, template, publish, and authoring operations require the `privacy-admin` role; the public read route is unauthenticated and returns only published content.

## Verification

```powershell
go test ./apps/backend/...
go vet ./apps/backend/...
npm run lint
npm test
npm run build
npm run prettier:check
```

Apply migrations `000007` and `000008` in order. A live PostgreSQL/RLS run is still required in an environment with PostgreSQL available.
