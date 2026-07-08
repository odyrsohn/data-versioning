# SSM SecureString translation: Key Vault secret. Same convention — the IaC
# owns existence/naming with a placeholder value and ignores value changes;
# real values are set manually (see iac/README.md).
resource "azurerm_key_vault" "this" {
  name                = replace("${var.app_name}-${var.env}-kv", "-", "")
  location            = azurerm_resource_group.this.location
  resource_group_name = azurerm_resource_group.this.name
  tenant_id           = data.azurerm_client_config.current.tenant_id
  sku_name            = "standard"

  purge_protection_enabled   = false
  rbac_authorization_enabled = true
  tags                       = local.common_tags
}

resource "azurerm_role_assignment" "deployer_kv_secrets" {
  scope                = azurerm_key_vault.this.id
  role_definition_name = "Key Vault Secrets Officer"
  principal_id         = data.azurerm_client_config.current.object_id
}

resource "azurerm_key_vault_secret" "api_token" {
  name         = "API-TOKEN" # KV secret names: alphanumerics + dashes only
  key_vault_id = azurerm_key_vault.this.id
  value        = "CHANGE_ME"

  lifecycle {
    ignore_changes = [value]
  }

  depends_on = [azurerm_role_assignment.deployer_kv_secrets]
}
