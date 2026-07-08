# Tier-bucket translation: one storage account, three tier containers
# (hot/cold/archive) + the metadata container, with per-container lifecycle
# rules. Azure access tiers map directly: Hot ≙ STANDARD, Cool ≙
# STANDARD_IA, Archive ≙ GLACIER. Blob versioning is the soft-delete
# mechanism; version delete-after-days is the automated permanent wipe —
# the same recoverable-window semantics as the AWS root.
resource "azurerm_storage_account" "tiers" {
  name                     = local.storage_account_name
  resource_group_name      = azurerm_resource_group.this.name
  location                 = azurerm_resource_group.this.location
  account_tier             = "Standard"
  account_replication_type = "LRS"

  min_tls_version                 = "TLS1_2"
  allow_nested_items_to_be_public = false

  blob_properties {
    versioning_enabled = true # soft delete via versions
    delete_retention_policy {
      days = 7
    }
  }

  tags = local.common_tags
}

resource "azurerm_storage_container" "tier" {
  for_each = toset(["hot", "cold", "archive"])

  name                  = each.key
  storage_account_id    = azurerm_storage_account.tiers.id
  container_access_type = "private"
}

# Versioning metadata mirror (datavault manifests) — hot, never purged by
# tenant wipeout (manifests hold hashes, no personal data).
resource "azurerm_storage_container" "metadata" {
  name                  = "metadata"
  storage_account_id    = azurerm_storage_account.tiers.id
  container_access_type = "private"
}

# Lifecycle knobs mirror locals.tiers in iac/aws/s3.tf:
#   hot:     current blobs expire at 90d, soft-deleted versions wiped at 14d
#   cold:    tier to Cool at 30d, versions wiped at 30d
#   archive: tier to Archive immediately (1d floor), versions wiped at 30d
resource "azurerm_storage_management_policy" "tiers" {
  storage_account_id = azurerm_storage_account.tiers.id

  rule {
    name    = "hot-retention"
    enabled = true
    filters {
      prefix_match = ["hot/tenants/"]
      blob_types   = ["blockBlob"]
    }
    actions {
      base_blob {
        delete_after_days_since_modification_greater_than = 90
      }
      version {
        delete_after_days_since_creation = 14
      }
    }
  }

  rule {
    name    = "cold-retention"
    enabled = true
    filters {
      prefix_match = ["cold/tenants/"]
      blob_types   = ["blockBlob"]
    }
    actions {
      base_blob {
        tier_to_cool_after_days_since_modification_greater_than = 30
      }
      version {
        delete_after_days_since_creation = 30
      }
    }
  }

  rule {
    name    = "archive-retention"
    enabled = true
    filters {
      prefix_match = ["archive/tenants/"]
      blob_types   = ["blockBlob"]
    }
    actions {
      base_blob {
        tier_to_archive_after_days_since_modification_greater_than = 1
      }
      version {
        delete_after_days_since_creation = 30
      }
    }
  }
}
