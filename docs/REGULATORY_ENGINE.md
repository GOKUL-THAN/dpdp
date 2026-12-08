# Global Regulatory Intelligence Engine

## Scope

The regulatory engine is an official-source catalog and jurisdiction-aware rules system. It does not generate or infer legal provisions.

## Registry Model

- Jurisdictions: country or supranational jurisdiction.
- Regulatory authorities: official regulator or legislative authority.
- Official legal sources: official law, guidance, proposed rule or repealed source.
- Regulations: catalogued law or regulatory instrument.
- Regulation versions: immutable document and effective-date versions.
- Legal provisions: source-linked provision records imported by authorized personnel.
- Amendments: relationships between historical and replacement versions.
- Applicability rules: approved JSON conditions and obligation templates.
- Assessments: tenant-specific conclusions with evidence and review status.
- Obligations: approved jurisdiction-specific compliance actions.
- Deadlines: one-time or recurring dates linked to obligations.
- Regulatory changes: detected official-source changes awaiting legal review.
- Change notifications: tenant delivery records.

## Initial Jurisdictions

The migration registers catalog entries for India, the European Union, the United Kingdom, United States, Brazil, Singapore, Australia, Japan, China, South Korea, Thailand, Indonesia, Malaysia, Philippines, UAE, Saudi Arabia, South Africa, Kenya, Nigeria and Canada.

The official-source catalog includes the requested priority instruments and official authority links. It does not contain provision text until imported from a verified official source.

## Activation Guard

Regulations, versions, provisions, rules and obligations remain draft until an authorized reviewer approves them. PostgreSQL triggers reject activation for records that are not `review_status='approved'`.

## Approval Workflow

1. Create a draft catalog, version, provision or rule.
2. Review the official source and evidence.
3. Record an authorized review decision.
4. Activate only a version or obligation with approved review.
5. Generate tenant obligations and deadlines from approved rules.

## Jurisdiction-Specific Obligations

Tenant assessments and obligations are tenant-scoped and RLS-protected. An obligation must link to a jurisdiction and should link to an approved regulation or provision. Source URLs remain visible for evidence and review.
