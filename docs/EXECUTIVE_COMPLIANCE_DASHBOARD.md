# Executive Compliance Dashboard

The executive dashboard at `/dashboard` reads aggregate values from persisted application records. It is scoped to the selected tenant and organisation. Access requires the `executive-reader` or `privacy-admin` Keycloak role.

## Filters and outputs

- Organisation selector, inclusive date range, country/jurisdiction, and department filters.
- Country and department comparisons and monthly trends, calculated from attributed records.
- Metric-card drill-downs show safe status, severity, framework, or source breakdowns; cards link to the owning UI module where one exists.
- CSV export contains aggregate metric labels, values, and methodology only. It does not export case details, evidence, contact information, or other personal data.

The JSON endpoint is `GET /api/v1/dashboard/executive`; CSV is `GET /api/v1/dashboard/executive/export.csv`. Both require `organisation_id`. `from` and `to` use `YYYY-MM-DD`; the default range is the prior 365 days through today, and the maximum range is 731 inclusive calendar days. Optional `country` accepts an ISO country or jurisdiction code; `department` is matched to stored department attribution.

## Metric methodology

Activity metrics use each source table's persisted creation, receipt, assessment, or occurrence timestamp. Repeated compliance assessment runs are counted separately. Current queues such as high/critical vendor assessments, due retention records, and overdue work are evaluated at report-generation time and identify this in their metric methodology. The dashboard does not infer regulatory applicability from organisation location: confirmed applicability requires an approved assessment explicitly marked applicable; unresolved/potential counts include linked regulations with unapproved assessments or approved assessments that lack an applicability decision.

Processing activity records count inventory assets with `asset_type = 'processing_activity'`. The current schema has no independent processing-activities register, so this figure must not be interpreted as a complete processing-activities inventory.

Country and department filters are applied only where a source record stores those attributes. For metrics without the required attribution, totals remain organisation-scoped and the API returns a metric-specific filter note. The date range does not change current-state queues. The response includes a methodology summary and per-metric explanation so users can distinguish records, classifications, and legal determinations.

All dashboard queries run in a repeatable-read, read-only transaction with tenant row-level security context and explicit tenant/organisation predicates.
