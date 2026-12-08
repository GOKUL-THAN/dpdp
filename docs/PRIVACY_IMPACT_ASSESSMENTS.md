# Privacy impact assessment and risk management

The impact-assessment module supports privacy impact assessments (PIAs), jurisdiction-specific data protection impact assessment (DPIA) screening, privacy risk registers, mitigations, control mapping, evidence, approval, and reassessment. An assessment record is a governance tool; creating or completing one does not by itself mean the law requires it.

## Workflow

1. Define the processing scope, data categories and sensitivity, scale, affected jurisdictions, and relevant processing conditions. Optionally link a data asset with `asset_id`, or an existing processing activity with both `asset_id` and `notice_id`.
2. Create a draft PIA or DPIA using `POST /api/v1/impact-assessments` (also available at `/cases`). Supply applicability-screening facts for each jurisdiction. The system returns a recommendation and its reasons; it does not make the final legal determination.
3. Identify risks at `/risks`, record inherent and residual likelihood/impact, assign an owner and due date, and document treatment. Add controls at `/controls` and append-only evidence references with SHA-256 hashes at `/evidence`.
4. For cross-border processing, link the latest transfer assessment with `transfer_id` and `transfer_assessment_id`. The store verifies that the assessment is the latest snapshot for that transfer and that both transfer jurisdictions are in the processing profile. This is a read-through link to the transfer-governance engine; it neither duplicates nor approves the TIA or the transfer. A profile marked cross-border cannot be submitted without a link.
5. Submit the draft at `/submit`. A different reviewer must approve or reject it at `/review`, record a decision (`required`, `not_required`, or `uncertain`) for every scoped jurisdiction, and provide a rationale. An uncertain applicability decision cannot accompany approval. Approval of the assessment does not approve any underlying processing or transfer.
6. Review upcoming work at `/due`. Reassess by creating a new record linked with `previous_assessment_id`; approved assessments are immutable snapshots. Add updated risks, controls, and evidence to the new draft.
7. View all non-closed risks at `/risk-register`. Risk owners can update mitigation and residual scores using `/risks/action`; each action is append-only and auditable, including for previously approved assessments.
8. Use `/history` for the assessment timeline and `/transfer-link` to read the linked transfer assessment outcome and readiness.

## Applicability screening templates

Templates at `GET /api/v1/impact-assessments/templates` are source-backed starting points, not activated legal rules or legal advice. Applicability recommendations are conditional on the supplied facts. A qualified legal reviewer must verify current law, scope, commencement, supervisory-authority lists, and the organisation's facts before recording the final decision.

| Template | Conditional applicability represented |
| --- | --- |
| Global PIA | Optional governance assessment; it does not assert a statutory DPIA duty. |
| EU GDPR Article 35 | Screening asks whether processing is likely to result in high risk, whether the applicable authority's Article 35(4) list covers it, and whether Article 35(3) examples apply: systematic and extensive automated evaluation leading to legal or similarly significant effects; large-scale special-category or criminal-conviction data; or systematic large-scale monitoring of publicly accessible areas. A positive screen requires legal review, not automatic classification as mandatory. Article 35(5) authority lists and exemptions must also be considered. |
| India DPDP Act and Rules | A potential duty is surfaced only where a Significant Data Fiduciary designation is indicated. Verify the current designation, the staged commencement of the relevant Act provisions and Rule 13, and the rule text before deciding an assessment is due. Non-SDF status does not prevent an organisation from performing a voluntary PIA. |
| China PIPL | Screening considers Article 55 conditions such as sensitive personal information, automated decision-making, entrusted processing, provision to another personal information handler, public disclosure, cross-border transfer, or other significant impact on individual rights. A positive screen requires legal confirmation of scope and Article 56 recordkeeping. |
| Brazil LGPD | Article 38 allows the ANPD to require a personal-data protection impact report from a controller. The module does not treat every processing operation as subject to a mandatory report; it screens for an ANPD request and controller role. |

Other jurisdictions without a built-in template are returned for manual legal review rather than silently treated as not applicable. The included sources are the [GDPR text](https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng), the [India DPDP Rules 2025 Gazette](https://egazette.gov.in/WriteReadData/2025/267650.pdf), the [China PIPL](https://www.gov.cn/xinwen/2021-08/20/content_5632486.htm), and [Brazil's LGPD](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm). Legal reviewers should check the latest official text and effective dates.

## Risk scoring and safeguards

Each risk uses a 1-5 likelihood and 1-5 impact scale. The score is `likelihood × impact × 4` (4-100); bands are low (<25), moderate (<50), high (<75), and critical (75+). The assessment-level inherent and residual scores are the respective highest scores among non-closed risks, not averages; the displayed risk level is based on the residual score. Residual ratings cannot exceed inherent ratings. These configurable governance ratings are not legal thresholds and do not determine whether a DPIA is required.

Controls map to one risk (or the overall assessment) and may include evidence references and hashes. Assessment evidence and workflow history are append-only; files remain in the organisation's evidence repository. Risk treatment actions on approved assessments are separately recorded, and database guards prevent silent changes to review decisions, assessment snapshots, or audit history.

Records are tenant-isolated by PostgreSQL row-level security and organisation-scoped by the store and API. Typical roles are `impact-manager`, `impact-reviewer`, `risk-owner`, `legal-reviewer`, `security-analyst`, and `privacy-admin`; the API applies operation-specific role checks. See `/openapi.json` for endpoint details and request shapes.
