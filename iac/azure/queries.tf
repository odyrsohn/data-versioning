# Saved Logs Insights queries translation: Log Analytics saved searches
# (KQL over ContainerAppConsoleLogs_CL, parsing the canonical JSON
# envelope). Same four on-call slices as iac/aws/queries.tf.
locals {
  envelope = "ContainerAppConsoleLogs_CL | extend e = parse_json(Log_s)"

  saved_searches = {
    "by-tenant" = <<-KQL
      ${local.envelope}
      | where e.tenant_id == "TENANT_ID_HERE"
      | project TimeGenerated, service = e.service, msg = e.msg, saga_id = e.saga_id,
                step = e.step, failure_mode = e.failure_mode, attempts = e.attempts
      | order by TimeGenerated desc
      | take 200
    KQL

    "by-failure-mode" = <<-KQL
      ${local.envelope}
      | where isnotempty(e.failure_mode)
      | summarize events = count() by failure_mode = tostring(e.failure_mode), bin(TimeGenerated, 1h)
      | order by events desc
    KQL

    "stuck-sagas" = <<-KQL
      ${local.envelope}
      | where e.msg == "saga_halted"
      | summarize last_failure = max(TimeGenerated), attempts = max(toint(e.attempts))
                by saga_id = tostring(e.saga_id), tenant_id = tostring(e.tenant_id),
                  failure_mode = tostring(e.failure_mode)
      | order by attempts desc
    KQL

    "wipeout-audit" = <<-KQL
      ${local.envelope}
      | where e.msg in ("wipeout_accepted", "tier_purged", "saga_completed")
              and e.tenant_id == "TENANT_ID_HERE"
      | project TimeGenerated, msg = e.msg, step = e.step, saga_id = e.saga_id
      | order by TimeGenerated asc
    KQL
  }
}

resource "azurerm_log_analytics_saved_search" "oncall" {
  for_each = local.saved_searches

  name                       = "${var.app_name}-${var.env}-${each.key}"
  log_analytics_workspace_id = azurerm_log_analytics_workspace.this.id
  category                   = "oncall-slices"
  display_name               = "${var.app_name}-${var.env}/${each.key}"
  query                      = each.value
}
