# Saved CloudWatch Logs Insights queries — the on-call slicing menu for the
# wipeout orchestrator's structured logs. See .plan/standardized-logging.md
# and docs/sdd/specs/SPEC-002-wipeout-saga.md /
# docs/sdd/specs/SPEC-003-erasure-api.md for the event/field contract these
# depend on.
locals {
  saved_queries = {
    "by-tenant" = <<-QUERY
      fields @timestamp, service, msg, saga_id, step, failure_mode, attempts
      | filter tenant_id = "TENANT_ID_HERE"
      | sort @timestamp desc
      | limit 200
    QUERY

    "by-failure-mode" = <<-QUERY
      fields @timestamp, service, msg, tenant_id, failure_mode, saga_id
      | filter ispresent(failure_mode)
      | stats count() as events by failure_mode, bin(1h)
      | sort events desc
    QUERY

    "stuck-sagas" = <<-QUERY
      fields @timestamp, saga_id, tenant_id, failure_mode, attempts
      | filter msg = "saga_halted"
      | stats latest(@timestamp) as last_failure, max(attempts) as attempts by saga_id, tenant_id, failure_mode
      | sort attempts desc
    QUERY

    "wipeout-audit" = <<-QUERY
      fields @timestamp, msg, step, saga_id
      | filter msg in ["wipeout_accepted", "tier_purged", "saga_completed"] and tenant_id = "TENANT_ID_HERE"
      | sort @timestamp asc
    QUERY
  }
}

resource "aws_cloudwatch_query_definition" "oncall" {
  for_each = local.saved_queries

  name            = "${var.app_name}-${var.env}/${each.key}"
  log_group_names = [aws_cloudwatch_log_group.orchestrator.name]
  query_string    = each.value
}
