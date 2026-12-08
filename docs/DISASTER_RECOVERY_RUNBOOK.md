# Disaster Recovery Runbook

This runbook is a starting point, not evidence that recovery has been tested. Define
business-approved RTO/RPO and data residency constraints before production launch. Keep
the runbook and required contacts accessible if the primary cloud region is unavailable.

## Recovery points

- RDS PostgreSQL: automated backups and snapshots, with 14 days staging / 35 days
  production retention in the Terraform defaults.
- ElastiCache Redis: encrypted in-transit/at-rest, automatic snapshots using the configured
  retention (7 days by default). Confirm whether cache recovery is necessary or whether
  it can be safely rebuilt.
- EFS audit documents and tagged EBS volumes: daily AWS Backup plan. Persistent volume
  reclaim policy is `Retain`.
- Terraform state: versioned S3 object with lockfile and protected access.

The current configuration does not copy recovery points cross-region or cross-account.
AWS Backup and database snapshots in one region/account do not by themselves establish
regional disaster recovery or protection from account compromise.

## Before an incident

1. Assign incident commander, database recovery approver, privacy/security lead, and
   communications owner. Ensure access to the backup vault, state bucket, KMS access,
   application images, and private cluster runner is independently recoverable.
2. Record recovery objectives and data-loss tolerance, including acceptable replay or
   reconciliation for queued NATS messages.
3. In staging, restore an RDS snapshot and EFS/EBS recovery point into isolated resources.
   Validate migrations, API readiness, tenant boundaries, document decryption, and
   sampled evidence integrity. Record durations and exact runbook commands.
4. Set backup alarms for failed jobs, missing recovery points, retention, and vault access.
   Alert on EFS/EBS resources lacking the `Backup=daily` tag and verify NATS volumes are
   selected.

## Incident response

1. Declare the incident and establish a timeline. Identify affected regions, services,
   database snapshots, EFS filesystem, EBS volumes, KMS keys, and application image digest.
2. Prevent further writes if integrity or confidentiality is uncertain. Preserve logs,
   audit trails, and forensic copies before changing infrastructure. Do not delete the
   affected resources.
3. Choose a recovery point with the business/data owner. Document the expected lost-write
   interval and obtain approval before restoring. Never overwrite the original database
   or document filesystem as the first recovery action.
4. Restore the selected RDS snapshot/PITR to a new instance and restore EFS/EBS backups to
   separate resources. Recreate network access, TLS trust bundles, Secrets Manager
   entries, and KMS permissions using the approved infrastructure process.
5. Deploy the reviewed application image into an isolated recovery environment. Apply
   forward-compatible migrations only after comparing schema and recovery-point state.
   Verify database connectivity, audit-document decryption, OIDC, tenant isolation,
   permissions, monitoring, and representative read/write workflows using synthetic or
   approved data.
6. Reconcile asynchronous work and connector state. Confirm whether NATS stream data was
   restored; if not, follow product-specific idempotency/reconciliation procedures before
   re-enabling consumers.
7. Obtain security, privacy, and business approval before redirecting production DNS or
   resuming writes. Monitor error rates, database saturation, queue lag, and audit
   integrity closely.
8. Preserve the failed environment and recovery artifacts until the incident review and
   legal hold checks permit cleanup. Record actions, timestamps, approvals, recovery point,
   data loss, and verification evidence.

## After recovery

- Re-establish backups and verify a new successful recovery point.
- Reconcile events, connector jobs, notifications, and records created after the selected
  recovery point; use idempotency keys and avoid unreviewed replay.
- Rotate credentials if compromise is possible and review least-privilege access.
- Compare recovered audit evidence and integrity hashes against preserved sources.
- Complete post-incident reporting, notification analysis, and lessons learned under the
  applicable incident-response workflow.
- Do not declare disaster-recovery readiness until a timed, approved restore and failover
  exercise has met the defined RTO/RPO.
