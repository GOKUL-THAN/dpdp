# Changelog

## Unreleased — QA review and integration fixes

- Required tenant-owner authorization for tenant and organisation hierarchy mutations, with
  regression tests for members, owners, and privacy administrators.
- Replaced silent API failures with visible error states for reviewed organisation,
  registration, tenant switching/settings, policy, regulatory, and change-management flows.
- Added loading/empty states and submit-state handling to the reviewed screens.
- Sent tenant context with AI-assisted change summary submissions and added a regression test.
- Required an explicit applicability decision when creating regulatory assessment drafts.
- Updated API, database, implementation-status, and integration-test documentation to distinguish
  implemented and tested behavior from intended or unverified behavior.
