# Output names mirror iac/aws/outputs.tf concepts.
output "tier_containers" {
  description = "Storage tier containers purged by the wipeout saga (≙ tier_buckets)"
  value       = { for k, c in azurerm_storage_container.tier : k => c.name }
}

output "tiers_account_url" {
  description = "Blob endpoint for the tier containers (TIER_ACCOUNT_URL)"
  value       = azurerm_storage_account.tiers.primary_blob_endpoint
}

output "metadata_container" {
  description = "datavault manifest mirror (≙ metadata_bucket)"
  value       = azurerm_storage_container.metadata.name
}

output "orchestrator_identity_client_id" {
  description = "Managed identity running the wipeout engine (≙ orchestrator_role_arn)"
  value       = azurerm_user_assigned_identity.orchestrator.client_id
}

output "acr_login_server" {
  description = "Image push target (≙ ECR repository url)"
  value       = azurerm_container_registry.this.login_server
}

output "key_vault_name" {
  description = "Vault holding API-TOKEN (see iac/README.md for the set command)"
  value       = azurerm_key_vault.this.name
}
