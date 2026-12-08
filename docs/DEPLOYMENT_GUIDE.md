# GLOBAL PRIVACY OS Deployment Guide

## Status and scope

This repository contains deployment preparation, not a completed deployment. No cloud
resources have been provisioned and no live acceptance tests have run. The AWS EKS path is
the reference deployment. The Azure and GCP files are Helm compatibility overlays only;
they do not provision those providers' networks, Kubernetes clusters, databases, secrets,
load balancers, or monitoring.

Do not treat deployment as accepted until the staging and production gates below pass in
the actual target environments. Select regions, data residency, RTO/RPO, availability,
capacity, and cost targets before provisioning. Review every Terraform plan; the example
uses billable multi-AZ resources.

## AWS architecture

- Separate staging and production VPCs, private EKS clusters, managed node groups, RDS
  PostgreSQL, TLS-enabled ElastiCache Redis, encrypted EFS, and AWS Backup.
- Public ALB ingress terminates HTTPS with ACM. Production ingress requires the regional
  WAF ACL. EKS API endpoints are private; deployment runners need VPC access.
- External Secrets Operator uses IRSA to read only Secrets Manager names below the
  environment prefix. CSI drivers use separate IRSA roles rather than worker-node
  credentials. The GitHub deployment role is limited to namespace administration.
- Backend, frontend, and migration images are built for a commit and pushed to GHCR.
  Production requires a successful push-triggered staging deployment for the selected
  commit and reuses its commit-SHA tag without rebuilding. Production is a protected,
  manual deployment from `main`.
- PostgreSQL snapshots are managed by RDS. AWS Backup selects tagged EFS and EBS storage.
  Cross-region copies and a tested regional failover are not configured.

## One-time AWS bootstrap

Use a secured operator workstation and a separate state key for each environment. Keep
Terraform state encrypted, versioned, access-controlled, and private: it contains
infrastructure details and generated credentials. Never commit `terraform.tfvars`,
backend configuration, state, plans, credentials, or Kubernetes Secret manifests.

1. Create a dedicated S3 state bucket in the chosen account and region. Enable versioning,
   server-side encryption, public-access blocking, and narrowly scoped access for the
   Terraform operators. The example backend uses S3 lockfiles (`use_lockfile = true`).
2. Copy `deploy/terraform/aws/terraform.tfvars.example` to a protected, environment-local
   file. Set the region, currently supported EKS/PostgreSQL versions, approved instance
   sizes, ACM certificate ARN, and the GitHub OIDC deployment role ARN. Choose non-overlap
   CIDRs if the environments may later be connected.
3. Configure the GitHub deployment role's OIDC trust for this repository and the intended
   GitHub environment. Give it only the AWS actions needed to describe EKS and create and
   inspect the pre-deployment RDS snapshot. Do not put AWS credentials in GitHub secrets.
   The Terraform-created EKS access entry grants this role `AmazonEKSAdminPolicy` only in
   the environment namespace. The Terraform operator remains a cluster administrator.
4. Copy the appropriate `backend-{staging,production}.hcl.example` to a local backend
   file, replacing the bucket and region. Use a unique key per environment.
5. From `deploy/terraform/aws`, run the following separately for each environment, with
   the selected files:

   ```sh
   terraform init -backend-config=/secure/path/backend-staging.hcl
   terraform plan -var-file=/secure/path/staging.tfvars -out=/secure/path/staging.tfplan
   terraform show /secure/path/staging.tfplan
   terraform apply /secure/path/staging.tfplan
   ```

   Obtain the required change approval before applying. Review the plan for region,
   network, access, encryption, backup, and estimated-cost correctness. The RDS and Redis
   resources have deletion protection; the database and EFS also use Terraform
   `prevent_destroy`.
6. Record non-secret Terraform outputs in the environment's protected configuration:
   cluster/VPC names, database and Redis endpoints, EFS ID, ACM certificate ARN, WAF ARN,
   and External Secrets IRSA role ARN. Never use the RDS master credential for the
   application.
7. Install the AWS Load Balancer Controller using its AWS-recommended IAM policy and
   dedicated IRSA role. Install External Secrets Operator with the service account named
   `external-secrets` in namespace `external-secrets`, annotated with the output
   `external_secrets_role_arn`. Install `metrics-server` for HPA and a Prometheus Operator
   if `ServiceMonitor`/`PrometheusRule` resources are enabled. Configure centralized
   logs, metrics, and alert routing for the environment.
8. As a cluster administrator, create the application namespace and restricted quota:

   ```sh
   kubectl apply -f deploy/kubernetes/namespaces/staging.yaml
   ```

   Use `production.yaml` for production. Create the encrypted `gp3` and `efs-sc`
   StorageClasses using the templates in `deploy/kubernetes/aws/`:

   ```sh
   ENVIRONMENT=staging envsubst < deploy/kubernetes/aws/storageclass-gp3.yaml.tmpl | kubectl apply -f -
   EFS_FILESYSTEM_ID="$(terraform output -raw audit_documents_efs_id)" envsubst \
     < deploy/kubernetes/aws/storageclass-efs.yaml.tmpl | kubectl apply -f -
   ```

   Run from an initialized Terraform directory and repeat with the production context.
   Ensure the EBS CSI driver honors the `Backup=daily` tag and verify a test volume is
   selected by AWS Backup.
9. Download the current AWS RDS CA bundle from the official AWS trust-store endpoint,
   verify it using AWS's published trust guidance, and create the namespace ConfigMap:

   ```sh
   kubectl create configmap rds-ca-bundle \
     --from-file=global-bundle.pem=/secure/path/global-bundle.pem \
     --namespace global-privacy-os-staging
   ```

   Use the production namespace for production. Set `DATABASE_URL` to use
   `sslmode=verify-full` and
   `sslrootcert=/etc/ssl/rds/global-bundle.pem`. The Helm chart mounts this public CA
   bundle into both the API and migration job.
10. As a cluster administrator, render the region into
    `deploy/kubernetes/aws/external-secrets-cluster-store.tmpl` and apply it once. This
    creates the cluster-scoped `ClusterSecretStore`; the routine deployment role cannot
    modify it.
11. Create the environment's Secrets Manager values before first deployment:
    - Runtime secret: JSON properties are environment variables. Required production
      names include `DATABASE_URL`, `REDIS_URL`, `NATS_URL`, `KEYCLOAK_ISSUER`,
      `KEYCLOAK_ADMIN_CLIENT_ID`, `KEYCLOAK_ADMIN_CLIENT_SECRET`,
      `PROMETHEUS_SCRAPE_TOKEN`, and `AUDIT_DOCUMENT_ENCRYPTION_KEY`. The audit key must
      be base64 for exactly 32 random bytes. Set `REDIS_URL` to TLS (`rediss://`) and use
      the database CA path above. Optional AI, OpenSearch, telemetry, age-assurance,
      Vault, email, and SMS values should be supplied only when those integrations are
      configured. If the AI assistant is enabled, configure its encryption key and
      data-processing approval according to the feature's policy.
    - NATS secret: JSON property `NATS_AUTH_TOKEN`, matching the token in `NATS_URL`.
    - GHCR pull secret: JSON property `.dockerconfigjson`, containing a Docker config
      for a narrowly scoped, read-only package token. Keep it in Secrets Manager only;
      the External Secrets Operator materializes a Kubernetes image-pull secret.
    Name each secret below the Terraform-created `global-privacy-os-{environment}/`
    prefix. The IRSA policy cannot read secrets outside that prefix.
12. Configure GitHub repository variables for HTTPS `STAGING_*_URL` and
    `PRODUCTION_*_URL` values for app, API, and Keycloak, and set shared
    `KEYCLOAK_REALM` and `KEYCLOAK_WEB_CLIENT_ID` to match both identity providers.
    In each GitHub Actions environment, set `AWS_REGION`, `AWS_DEPLOY_ROLE_ARN`,
    `EKS_CLUSTER_NAME`, `K8S_NAMESPACE`, `AWS_CERTIFICATE_ARN`,
    `AWS_RUNTIME_SECRET_NAME`, `AWS_NATS_SECRET_NAME`, and
    `AWS_IMAGE_PULL_SECRET_NAME`. Production also requires `AWS_WAF_ACL_ARN` and
    `RDS_INSTANCE_ID`.
    Use a VPC-connected self-hosted Linux runner labeled `deployment`, with AWS OIDC,
    `aws`, `kubectl`, Helm 3.18.6, `envsubst`, and network access to the private EKS API.
    Configure required reviewers on the GitHub `production` environment.

## Staging deployment and acceptance

1. Deploy from `main` by pushing a reviewed commit or run the workflow with target
   `staging`. The workflow builds and scans all three images, syncs external secrets,
   runs the forward migration hook, waits for rollout, and performs HTTPS/frontend/API/
   Keycloak smoke checks.
2. Confirm ExternalSecret resources are Ready, pods have no image-pull or mount errors,
   the migration Job completed, the ingress has the expected DNS/TLS/WAF configuration,
   and the API reports ready.
3. Validate database persistence with synthetic staging-only data: create a record using
   the normal authenticated API, restart the backend, and verify the record remains.
   Verify tenant and role boundaries with isolated test tenants and accounts; do not use
   production personal data for acceptance.
4. Exercise each enabled integration with non-production credentials, including
   notifications, Keycloak, Redis, NATS, monitoring, and connector health. Verify an
   unauthorized tenant cannot read or modify another tenant's synthetic record.
5. Run representative concurrency and latency workloads, observe database connection
   counts, HPA behavior, CPU/memory, error rates, and saturation. Define and approve
   numeric SLO thresholds before the run; no production capacity claim is made by this
   repository alone.
6. Restore an RDS snapshot and AWS Backup EFS/EBS recovery point into isolated staging
   resources. Verify application recovery, audit-document readability, backup retention,
   and the documented RPO/RTO. Record timings and clean up only the identified test
   resources after approval.
7. Do not promote until security, tenant isolation, integration, persistence, performance,
   backup restoration, monitoring, and rollback acceptance are signed off.

## Production deployment and rollback

Production is a separate GitHub environment with required reviewers. Dispatch the workflow
from `main`, select `production`, and provide the full commit SHA that passed the
push-triggered staging workflow. The workflow confirms the commit is reachable from
`main`, requires a successful staging run for that SHA, scans the existing SHA-tagged
images without rebuilding, creates or reuses the pre-deployment RDS snapshot, applies Helm
atomically, and runs the same HTTPS smoke checks. GHCR commit tags are not registry-enforced
immutable; restrict package write access and retain/review image digests before production.

Database migrations are forward-only deployment hooks. Helm atomic rollback reverts
Kubernetes resources, not schema changes. Require backward-compatible expand/migrate/
contract changes. If a release fails, stop further rollout, inspect migration and pod
logs, and redeploy a compatible image only after confirming schema compatibility. Do not
blindly roll back the database or restore a production snapshot: either can discard
accepted writes. Database restore or point-in-time recovery requires an incident decision,
approved recovery point, and explicit data-loss communication.

## Azure and Google Cloud

`values-azure.yaml` and `values-gcp.yaml` demonstrate chart compatibility with external
ingress/TLS and RWX/RWO storage classes. Before using them, provision and independently
review the provider's network, private cluster, supported PostgreSQL/Redis equivalents,
KMS-backed storage, backup/restore, WAF, identity federation, secrets operator, monitoring,
and private deployment runner. Supply the `global-privacy-os-registry` pull secret, runtime
and NATS secrets, and the required TLS Secret. Configure `databaseTLS`/CA mounting for the
provider's database trust chain. No Azure/GCP Terraform or CI deployment workflow is
provided here; do not infer a production-ready deployment from successful Helm linting.

## Known gaps

- No cloud deployment, live acceptance, persistence verification, integration testing,
  restore exercise, or disaster-recovery failover has taken place.
- The AWS design does not configure cross-region backup copies, regional failover, or a
  tested recovery RTO/RPO.
- Monitoring components and the AWS Load Balancer Controller/External Secrets Operator
  require separate, approved cluster bootstrap.
- The runtime and migration job currently share `DATABASE_URL`; use a dedicated,
  least-privilege application role and a controlled migration privilege strategy. This
  repository does not yet provision or rotate those application-specific credentials.
- NATS uses in-cluster token authentication and NetworkPolicy; service-to-service NATS
  TLS is not configured.
- The deployment smoke test checks availability and OIDC discovery, not full user
  authentication, tenant isolation, or business workflows.
