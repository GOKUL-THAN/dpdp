# International data transfer governance

The transfer API records cross-border data flows, evaluates them against active, source-verified jurisdiction rules, and requires a separate legal decision before a transfer is approved. A country or hosting location alone never grants approval. The source jurisdiction, destination jurisdiction, storage location, and onward recipient are recorded separately.

## Workflow

1. Register a transfer with its source and destination jurisdictions, data categories, purpose, recipient and role, storage location, and available volume/sensitivity facts. A downstream transfer references its parent with `parent_transfer_id`.
2. Record evidence references and SHA-256 hashes at `/api/v1/transfers/evidence`. Evidence files remain in the configured evidence repository; the API stores only references, descriptions, hashes, and jurisdiction scope.
3. Configure the jurisdiction rules that govern both sides of the transfer. Start from `GET /api/v1/transfers/rules/templates` where a supported template applies, or create an extensible rule using `POST /api/v1/transfers/rules`. Rule records require a legal citation, HTTPS official source, exact source hash, effective dates, and evidence requirements.
4. A legal reviewer other than the rule creator verifies the source and approves or rejects the rule. Only a source-verified approved rule can be activated. Rule versions are immutable after review; create a new version for amendments.
5. Run `POST /api/v1/transfers/evaluate`. The immutable assessment snapshots the active applicable rules and source versions, lists evidence gaps, and records why review is blocked or ready. Both source- and destination-jurisdiction rules are required; missing or expired rules fail closed.
6. If evidence and rules are complete, a separate legal reviewer other than the transfer creator and assessor may approve or reject the transfer with a rationale. An assessment can never approve a transfer automatically.
7. Record each onward transfer as a new transfer linked to its parent. It requires the parent to be approved, its own active jurisdiction rules and legal review, and explicit onward-transfer authorization evidence.
8. Read transfer assessments and append-only timeline events from `/api/v1/transfers/assessments` and `/api/v1/transfers/history`. Rule creation, source review, and activation history is available to legal reviewers at `/api/v1/transfers/rule-history`.

## Assessment and rule maintenance

Rule templates are starting points, not activated legal advice. Before creating and activating a template-based rule, the organisation's legal reviewer must check the official source, verify the rule's applicability and effective dates, calculate the SHA-256 hash from the exact source reviewed, and configure the required evidence alternatives. Keep rules current when laws or authoritative guidance change. An assessment records the source URL, citation, version, source hash, and effective dates used.

An evidence-complete assessment means only **eligible for legal review**. It is not a legal conclusion or permission to transfer. Approval is an explicit, independently audited action. Assessments with missing rules, evidence, parent approval, or onward-transfer authorization remain blocked from approval.

## Jurisdiction rule templates

The API provides inactive, review-required starting templates for the following legal regimes. A reviewer must verify the live legal text and applicable effective date, attach the exact source hash, and approve/activate an organisation-specific rule before assessments can use it. These templates do not determine adequacy or approve a transfer automatically.

### European Union

The GDPR template cites [Regulation (EU) 2016/679, Articles 44-49](https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng) and [Commission Implementing Decision (EU) 2021/914](https://eur-lex.europa.eu/eli/dec_impl/2021/914/oj/eng). Record the applicable Chapter V mechanism and supporting evidence. An adequacy route requires evidence of the relevant current adequacy decision and its scope; a safeguards route requires the applicable contractual safeguards and transfer-impact assessment evidence. TIA evidence is a governance requirement in this workflow; legal reviewers must assess its precise necessity and scope under current law and guidance. Other legal mechanisms must be identified and independently reviewed. A destination country or data-hosting location alone is not an adequacy decision.

### China

The China template is based on the Cyberspace Administration of China [Order No. 16, Provisions on Promoting and Regulating Cross-Border Data Flows](https://www.cac.gov.cn/2024-03/22/c_1712776611775634.htm), effective 22 March 2024, and the Personal Information Protection Law. For non-exempt exports, it records annual cumulative counts beginning 1 January:

- Subject to the statutory exceptions below, a CAC data-export security assessment applies to critical information infrastructure operators, important data, at least 1,000,000 non-sensitive personal-information subjects, or at least 10,000 sensitive-personal-information subjects.
- For a non-exempt export by a non-CIIO below those security-assessment thresholds, at least 100,000 non-sensitive subjects or any positive sensitive-personal-information count requires the standard-contract or certification route. In particular, sensitive counts below 10,000 are not treated as zero.
- The under-100,000 non-sensitive route is limited to non-CIIO exports that do not involve sensitive personal information or important data. The assessment requires evidence of the counts and an independently reviewed explanation of the applicable exclusion/exception.

The CAC provisions also set out exceptions (including certain contract, employment-management, emergency, foreign-data-return, and free-trade-zone cases). Select an exception basis only with evidence establishing its facts and scope; an exception claim remains subject to legal review. Important data requires a security-assessment route unless the documented free-trade-zone exception applies. For personal-information exports, attach the required impact-assessment evidence and records for applicable notice, separate consent, and safeguards. The template represents export routes as evidence requirements; it does not decide whether a claimed exception is legally available.

### Brazil

The Brazil template cites [LGPD, Articles 33-36](https://www.planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709.htm) and [ANPD Resolution CD/ANPD No. 19 of 23 August 2024](https://www.gov.br/anpd/pt-br/acesso-a-informacao/institucional/atos-normativos/regulamentacoes_anpd/resolucao-cd-anpd-no-19-de-23-de-agosto-de-2024), including its official erratum. Article 9 of the Resolution requires a valid LGPD legal basis as well as a valid international-transfer mechanism. Article 33 mechanisms include an ANPD adequacy decision, ANPD standard contractual clauses, approved global corporate rules or specific clauses, and other legally applicable statutory mechanisms. Record the particular mechanism and the evidence supporting it; do not infer adequacy from the recipient's location.

Where relying on ANPD standard contractual clauses, Resolution No. 19, Articles 15-16 requires the approved clauses to be incorporated in full and without alteration. Record transparency, data minimisation, onward-transfer controls, and accountability evidence. The Resolution allowed a 12-month period from publication to incorporate the ANPD clauses into contracts; reviewers should verify the current amended text and contract status rather than rely on that transitional period.

For each template, its jurisdiction-specific requirements are evidence gates, not substitutes for a current legal analysis. Legal reviewers must verify the precise source version, amendments, and applicability for each transfer before activating a rule.

## API and authorization

- Transfer operations require a tenant member with `transfer-manager`, `transfer-analyst`, `legal-reviewer`, or `privacy-admin`, as appropriate.
- Rule creation requires `transfer-manager`, `legal-reviewer`, or `privacy-admin`; source verification, approval, activation, and rule history require `legal-reviewer` or `privacy-admin`.
- Transfer approval and rejection require `legal-reviewer` or `privacy-admin`. The store additionally enforces separation from the transfer creator and assessor when approving.
- Every resource is scoped to the tenant and organisation. Evidence, assessments, reviews, and event history are append-only and protected by PostgreSQL row-level security.
- See `/openapi.json` for request shapes and response codes.

The engine provides traceable assessment and legal-review workflows. It does not submit transfers, fetch or verify source material automatically, or replace advice from qualified counsel.
