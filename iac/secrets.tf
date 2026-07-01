# Single source of truth for runtime secrets: SSM SecureString parameters.
# Terraform owns their existence and naming; VALUES are set manually (see
# iac/README.md) and never touched by applies (ignore_changes below).
locals {
  ssm_prefix = "/projects/data-versioning"
  secrets = [
    "API_TOKEN", # wipeout orchestrator bearer token for /v1/forget
  ]
}

resource "aws_ssm_parameter" "secret" {
  for_each = toset(local.secrets)

  name  = "${local.ssm_prefix}/${each.key}"
  type  = "SecureString"
  value = "CHANGE_ME"

  lifecycle {
    ignore_changes = [value]
  }
}
