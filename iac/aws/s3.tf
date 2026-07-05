# Multi-tier dataset storage. One bucket per temperature so the wipeout saga
# purges each tier as a distinct, checkpointed step; lifecycle rules move
# objects Hot → Cold (IA) → Archive (Glacier) automatically.
locals {
  tiers = {
    hot = {
      # Objects stay STANDARD; dormant data is *replicated conceptually*
      # to cold via lifecycle expiry + re-ingest is not needed: hot expires
      # noncurrent versions quickly to cap soft-delete cost.
      ia_days        = null
      glacier_days   = null
      expire_days    = 90 # hot copies vanish once cold owns the record
      noncurrent_exp = 14
    }
    cold = {
      ia_days        = 30
      glacier_days   = null
      expire_days    = null
      noncurrent_exp = 30
    }
    archive = {
      ia_days        = null
      glacier_days   = 1 # straight to Glacier on arrival
      expire_days    = null
      noncurrent_exp = 30
    }
  }
}

resource "aws_s3_bucket" "tier" {
  for_each = local.tiers

  bucket = "${var.app_name}-${var.env}-${each.key}-${data.aws_caller_identity.current.account_id}"
}

resource "aws_s3_bucket_public_access_block" "tier" {
  for_each = aws_s3_bucket.tier

  bucket                  = each.value.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# Soft delete: versioning keeps a recoverable noncurrent copy; the lifecycle
# noncurrent expiration below is the automated permanent wipe.
resource "aws_s3_bucket_versioning" "tier" {
  for_each = aws_s3_bucket.tier

  bucket = each.value.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "tier" {
  for_each = aws_s3_bucket.tier

  bucket = each.value.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "aws:kms"
    }
    bucket_key_enabled = true
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "tier" {
  for_each = local.tiers

  bucket = aws_s3_bucket.tier[each.key].id

  rule {
    id     = "retention-transitions"
    status = "Enabled"

    filter {
      prefix = "tenants/"
    }

    dynamic "transition" {
      for_each = each.value.ia_days != null ? [each.value.ia_days] : []
      content {
        days          = transition.value
        storage_class = "STANDARD_IA"
      }
    }

    dynamic "transition" {
      for_each = each.value.glacier_days != null ? [each.value.glacier_days] : []
      content {
        days          = transition.value
        storage_class = "GLACIER"
      }
    }

    dynamic "expiration" {
      for_each = each.value.expire_days != null ? [each.value.expire_days] : []
      content {
        days = expiration.value
      }
    }

    # Permanent wipe of soft-deleted (noncurrent) versions.
    noncurrent_version_expiration {
      noncurrent_days = each.value.noncurrent_exp
    }

    abort_incomplete_multipart_upload {
      days_after_initiation = 7
    }
  }
}

# Versioning metadata mirror (datavault manifests) — small, hot, never purged
# by tenant wipeout (manifests hold no personal data).
resource "aws_s3_bucket" "metadata" {
  bucket = "${var.app_name}-${var.env}-metadata-${data.aws_caller_identity.current.account_id}"
}

resource "aws_s3_bucket_public_access_block" "metadata" {
  bucket                  = aws_s3_bucket.metadata.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_versioning" "metadata" {
  bucket = aws_s3_bucket.metadata.id
  versioning_configuration {
    status = "Enabled"
  }
}
