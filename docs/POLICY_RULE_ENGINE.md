# Configurable Policy and Regulatory Rules Engine

## Rule Model

Each policy rule is a versioned record with:

- Rule key and human-readable version label.
- Jurisdiction and industry scope.
- Effective-from and effective-to dates.
- Priority and conflict key.
- Applicability conditions.
- Exemptions and legal exceptions.
- Rule dependencies.
- Safe JSON technical expression.
- Obligation template and enforcement action.
- Separate legal interpretation.
- Policy-as-code JSON and source URLs.
- Review, approval and activation status.
- Superseded-version relationship.

## Evaluation

The evaluator executes only allowlisted JSON operators. It does not execute user or policy code.

Supported conditions include `all`, `any`, `not`, `equals`, `not_equals`, `in`, `not_in`, `contains`, `exists`, `gte`, `lte`, `gt` and `lt`.

For each rule it evaluates:

1. Jurisdiction.
2. Industry.
3. Effective date range.
4. Dependencies.
5. Exemptions.
6. Legal exceptions.
7. Applicability conditions.
8. Priority and conflict resolution.

## Legal and Technical Separation

`legal_interpretation` records the human legal rationale and source evidence. `technical_expression` contains only machine-evaluated conditions. Neither field can activate a rule until authorized legal approval.

## Rule Approval and Rollback

- Draft rules cannot activate.
- Authorized reviewers approve a specific version.
- PostgreSQL blocks activation without approved review.
- Rollback activates an approved prior version and supersedes the current version.
- Rollback decisions are append-recorded.

## Policy as Code

Rules accept a policy-as-code JSON document and generate versioned database records. Safe fields are selected from allowlisted conditions and never interpreted as executable code.

## Simulator

The simulator returns every rule trace, including:

- Applied or not-applied outcome.
- Jurisdiction mismatch.
- Industry mismatch.
- Effective-date mismatch.
- Dependency failure.
- Exemption or exception match.
- Condition success or failure.
- Conflict resolution.
- Generated obligation template.

## Tests

Unit tests cover effective dates, jurisdiction, industry, exemptions, dependencies, priority conflicts and approval guards.
