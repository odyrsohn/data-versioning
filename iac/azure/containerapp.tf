# ECS/ECR translation: ACR + Container App for the wipeout orchestrator,
# with the API token injected from Key Vault via managed identity (≙ the
# ECS task definition's SSM `secrets` block).
resource "azurerm_container_registry" "this" {
  name                = replace("${var.app_name}${var.env}acr", "-", "")
  resource_group_name = azurerm_resource_group.this.name
  location            = azurerm_resource_group.this.location
  sku                 = "Basic"
  admin_enabled       = false
  tags                = local.common_tags
}

resource "azurerm_log_analytics_workspace" "this" {
  name                = "${var.app_name}-${var.env}-logs"
  location            = azurerm_resource_group.this.location
  resource_group_name = azurerm_resource_group.this.name
  sku                 = "PerGB2018"
  retention_in_days   = 30
  tags                = local.common_tags
}

resource "azurerm_container_app_environment" "this" {
  name                       = "${var.app_name}-${var.env}"
  location                   = azurerm_resource_group.this.location
  resource_group_name        = azurerm_resource_group.this.name
  log_analytics_workspace_id = azurerm_log_analytics_workspace.this.id
  tags                       = local.common_tags
}

resource "azurerm_user_assigned_identity" "orchestrator" {
  name                = "${var.app_name}-${var.env}-wipeout"
  location            = azurerm_resource_group.this.location
  resource_group_name = azurerm_resource_group.this.name
  tags                = local.common_tags
}

# Deletion authority: ONLY the orchestrator identity can delete blobs in the
# tier containers (translation of the s3:DeleteObjectVersion concentration).
resource "azurerm_role_assignment" "orchestrator_tier_contributor" {
  for_each = azurerm_storage_container.tier

  scope                = each.value.id
  role_definition_name = "Storage Blob Data Contributor"
  principal_id         = azurerm_user_assigned_identity.orchestrator.principal_id
}

resource "azurerm_role_assignment" "orchestrator_metadata_contributor" {
  scope                = azurerm_storage_container.metadata.id
  role_definition_name = "Storage Blob Data Contributor"
  principal_id         = azurerm_user_assigned_identity.orchestrator.principal_id
}

resource "azurerm_role_assignment" "orchestrator_kv_secrets" {
  scope                = azurerm_key_vault.this.id
  role_definition_name = "Key Vault Secrets User"
  principal_id         = azurerm_user_assigned_identity.orchestrator.principal_id
}

resource "azurerm_role_assignment" "orchestrator_acr_pull" {
  scope                = azurerm_container_registry.this.id
  role_definition_name = "AcrPull"
  principal_id         = azurerm_user_assigned_identity.orchestrator.principal_id
}

resource "azurerm_container_app" "orchestrator" {
  name                         = "wipeout-orchestrator"
  container_app_environment_id = azurerm_container_app_environment.this.id
  resource_group_name          = azurerm_resource_group.this.name
  revision_mode                = "Single"
  tags                         = local.common_tags

  identity {
    type         = "UserAssigned"
    identity_ids = [azurerm_user_assigned_identity.orchestrator.id]
  }

  registry {
    server   = azurerm_container_registry.this.login_server
    identity = azurerm_user_assigned_identity.orchestrator.id
  }

  secret {
    name                = "api-token"
    key_vault_secret_id = azurerm_key_vault_secret.api_token.id
    identity            = azurerm_user_assigned_identity.orchestrator.id
  }

  ingress {
    external_enabled = false # DSAR tooling reaches it inside the environment
    target_port      = 8090
    traffic_weight {
      latest_revision = true
      percentage      = 100
    }
  }

  template {
    min_replicas = 1
    max_replicas = 1 # single engine instance by design (saga lease-free model)

    container {
      name   = "orchestrator"
      image  = "${azurerm_container_registry.this.login_server}/datavault-orchestrator:latest"
      cpu    = 0.25
      memory = "0.5Gi"

      env {
        name        = "API_TOKEN"
        secret_name = "api-token"
      }
      env {
        name  = "APP_ENV"
        value = var.env
      }
      env {
        name  = "CHECKPOINT_DIR"
        value = "/var/lib/wipeout/checkpoints"
      }
      env {
        name  = "TIER_PROVIDER"
        value = "azure"
      }
      env {
        name  = "TIER_ACCOUNT_URL"
        value = azurerm_storage_account.tiers.primary_blob_endpoint
      }
      env {
        name  = "AZURE_CLIENT_ID"
        value = azurerm_user_assigned_identity.orchestrator.client_id
      }
    }
  }
}
