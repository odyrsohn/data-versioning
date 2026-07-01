output "tier_buckets" {
  description = "Storage tier buckets purged by the wipeout saga, in order"
  value       = { for k, b in aws_s3_bucket.tier : k => b.bucket }
}

output "metadata_bucket" {
  description = "datavault manifest mirror"
  value       = aws_s3_bucket.metadata.bucket
}

output "orchestrator_role_arn" {
  description = "Runtime role for the wipeout engine"
  value       = aws_iam_role.orchestrator.arn
}
