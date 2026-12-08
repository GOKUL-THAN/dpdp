output "cluster_name" {
  value       = module.eks.cluster_name
  description = "EKS cluster name."
}

output "cluster_endpoint" {
  value       = module.eks.cluster_endpoint
  description = "Private EKS API endpoint. Deployment runners must have VPC access."
}

output "vpc_id" {
  value       = module.vpc.vpc_id
  description = "Environment VPC ID."
}

output "database_endpoint" {
  value       = aws_db_instance.database.address
  description = "Private PostgreSQL endpoint. Build the application URL using TLS and a least-privilege app role."
}

output "database_master_secret_arn" {
  value       = aws_db_instance.database.master_user_secret[0].secret_arn
  description = "AWS-managed RDS administrative credential secret ARN; do not use the admin user in the application."
}

output "redis_primary_endpoint" {
  value       = aws_elasticache_replication_group.redis.primary_endpoint_address
  description = "Private TLS Redis endpoint."
}

output "redis_auth_secret_arn" {
  value       = aws_secretsmanager_secret.redis_auth.arn
  description = "Secrets Manager ARN containing the Redis authentication token."
}

output "audit_documents_efs_id" {
  value       = aws_efs_file_system.audit_documents.id
  description = "Encrypted EFS filesystem ID for the RWX audit-document StorageClass."
}

output "backup_vault_name" {
  value       = aws_backup_vault.application.name
  description = "AWS Backup vault for tagged EBS and EFS resources."
}

output "waf_acl_arn" {
  value       = aws_wafv2_web_acl.application.arn
  description = "Regional WAF ACL ARN for the AWS Load Balancer Controller ingress annotation."
}

output "external_secrets_role_arn" {
  value       = aws_iam_role.external_secrets.arn
  description = "IRSA role ARN for the External Secrets Operator service account."
}

output "acm_certificate_arn" {
  value       = var.certificate_arn
  description = "Pre-validated ACM certificate ARN supplied to this deployment."
}
