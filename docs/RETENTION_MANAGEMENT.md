# Data Retention Management

## Scope and legal configuration

Retention policies are tenant- and organisation-scoped, versioned configurations. A rule is specific to a processing purpose and jurisdiction, and can additionally target an inventory asset or asset type. It specifies:

- A positive retention period in calendar days, months, or years.
- An explicit clock start (`record_created`, `purpose_ended`, or `last_activity`).
- An IANA timezone and effective date interval.
- Whether a configured period represents a mandatory minimum.
- For a mandatory minimum, a legal citation and HTTPS official-source URL.

No legal retention periods, exceptions, or jurisdictional interpretations are preloaded. A configured rule is not legal advice or an applicability finding. An authorised legal reviewer must verify the source, applicability, start event, period, and effective dates. Policy creators cannot approve their own policy. Policies transition from draft to submitted to approved/rejected; only approved policies can be activated. Rule snapshots are immutable after submission, and policy versions must be created for changed requirements.

The evaluator applies all matching, effective, approved rules and uses the latest resulting expiry so a shorter schedule cannot override a longer one. Calendar months and years are calculated in the configured timezone and clamp month-end dates (for example, a month from January 31 ends on the last day of February). Effective dates are evaluated as local calendar dates in the configured timezone.

## Lifecycle and deletion decisions

Lifecycle entries are scoped to one registered inventory asset, purpose, jurisdiction, and opaque record reference. The reference must not contain a person's name, email, or other directly identifying data. At least one active, approved, effective rule must apply. The lifecycle stores an immutable snapshot of the rules used to create its schedule; reevaluation continues to enforce those original periods even after a policy is deactivated or its rule's effective interval ends, and also considers currently applicable rules.

The relevant clock-start event can be recorded when it occurs through `POST /api/v1/retention/lifecycle/events`. Record creation and purpose end can each be recorded once; last activity must advance monotonically and cannot be recorded after purpose end. Event timestamps cannot be in the future. A schedule whose configured clock has not started remains without an expiry and cannot be considered deletion-eligible. Once its event is recorded, an evaluation computes the expiry. These timestamp events and all evaluations are audited.

`POST /api/v1/retention/evaluate` records an append-only decision with the matched policies and rules, required-until date, legal-hold IDs, exception IDs, reasons, actor, and evaluation time. Outcomes include:

- `blocked_no_applicable_policy` and `blocked_invalid_rule` for missing, ambiguous-by-configuration, or un-evaluable requirements.
- `blocked_by_legal_hold` for matching pending, active, or release-pending holds.
- `blocked_by_pending_exception` until a requested exception has an independent decision.
- `blocked_by_mandatory_retention` while a mandatory minimum period remains in force.
- `retention_period_active` while another configured period or approved extension remains.
- `deletion_eligible` only after every matching configured period has expired without a blocking hold or pending exception.

An approved exception can only extend the schedule expiry. It cannot shorten a mandatory period or bypass any legal hold. Pending exceptions conservatively block eligibility. Holds are recorded as blocking immediately, even while pending review; releasing a hold requires a separate reviewer and the hold continues blocking during release review.

**This module does not itself delete data.** A `deletion_eligible` result is evidence of an evaluation, not a deletion command, an irrevocable authorization, or proof that no hold has been added since that evaluation. The separate [deletion orchestration](./DELETION_ORCHESTRATION.md) workflow re-evaluates eligibility in a transaction immediately before invoking an explicitly configured provider and fails closed on every missing, stale, unavailable, or non-eligible decision.

## Holds, exceptions, and evidence

Legal holds support organisation, asset, or record scope, optional jurisdiction scope, legal citation, HTTPS official source, reason, and effective time. Hold scope and legal evidence are immutable. Approval, rejection, release requests, and independent release decisions are audited.

Retention exceptions require a reason and a legal basis, a future extension date, and independent review. An exception is not a mechanism to evade mandatory retention or legal holds.

Policy reviews, hold reviews, retention decisions, and lifecycle workflow events are append-only in PostgreSQL. All retention tables use forced row-level security bound to `app.tenant_id`; store queries additionally constrain tenant and organisation. Data references are opaque identifiers; evidence documents remain in external controlled repositories.

## API summary

All management APIs require authentication, tenant membership, and the `privacy-admin` role:

- `GET|POST /api/v1/retention/policies`
- `POST /api/v1/retention/policies/review` (`submit`, `approve`, `reject`)
- `POST /api/v1/retention/policies/activate`
- `GET|POST /api/v1/retention/holds`
- `POST /api/v1/retention/holds/review` (`approve`, `reject`, `approve_release`, `reject_release`)
- `POST /api/v1/retention/holds/release`
- `GET|POST /api/v1/retention/schedules`
- `POST /api/v1/retention/lifecycle/events`
- `GET|POST /api/v1/retention/exceptions`
- `POST /api/v1/retention/exceptions/review`
- `POST /api/v1/retention/evaluate`
- `GET /api/v1/retention/notifications`
- `POST /api/v1/retention/notifications/process`
- `GET /api/v1/retention/history`
- `GET /api/v1/retention/report`

The interactive management view is `/retention`; route details are also exposed through `/openapi.json`.

## Notifications and operations

Expiry processing idempotently creates in-product notifications keyed by the lifecycle, notification type, and scheduled expiry date; it does not send email or contact an external system. An operator or scheduled job with an authenticated service identity must invoke the notification-processing route. Production deployment should configure a scheduled caller, monitoring, alerts for failed runs, and an external delivery provider if notifications must leave the application.

The aggregate report summarizes schedules, currently due dates, applicable holds, and the latest recorded decisions. The eligible count is based on the latest recorded decision and current holds; it may not reflect a new policy, exception, or other change since that evaluation. Treat it as a dashboard metric only, never as current deletion authority; re-evaluation is required at action time.

The migration is `000010_retention_management`. Validate it and all forced-RLS policies against a supported PostgreSQL instance before deployment. Ensure connection roles are not table owners or superusers in production so RLS cannot be bypassed.

## Known limitations

- Legal provisions and retention periods require customer legal review; no legal periods are supplied.
- Retention matching currently uses purpose, jurisdiction, and optional asset/asset-type scope. It does not infer a subject's legal jurisdiction, evaluate complex exemptions, or automatically link rules to regulatory-obligation records.
- `privacy-admin` is the current coarse permission for policy and hold workflows; finer-grained legal, records-management, and system-operator roles remain a production hardening item.
- Notifications are in-product records only. A scheduled dispatcher and outbound delivery integrations are operational follow-up work.
- The deletion workflow only operates on explicitly configured targets. It cannot prove the absence of undiscovered copies, and backup expiry records are tracking evidence rather than backup deletion.
