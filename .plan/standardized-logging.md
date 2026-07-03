# Plan — Standardized, sliceable logging (data-versioning)

Goal: the wipeout engine and versioning tooling emit the same canonical JSON
log envelope as the other repos so on-call can slice by **tenant** and
**failure mode** instantly. (Language / client / serving-model dims don't
apply here — this is the data-governance plane, not LLM traffic; the plan
standardizes the shared keys that DO apply and keeps names identical across
repos so cross-service Logs Insights queries work.)

## Canonical log envelope (shared across all three repos)

| Key | Req | Notes |
|---|---|---|
| `time`, `level`, `msg` | ✔ | `msg` = stable snake_case event name |
| `service` | ✔ | `wipeout-orchestrator` \| `datavault-sync` |
| `env` | ✔ | dev/staging/prod |
| `tenant_id` | when known | slice dim 1 |
| `failure_mode` | on failures | slice dim 2 — here: `step:<tier>` (e.g. `step:cold`), `checkpoint_io`, `auth_rejected` |
| `saga_id` / `request_id` | when known | correlation (analog of record_id) |
| `step`, `attempts` | saga events | operational detail |

Rules: never log payload content; ids and metadata only.

## Gap analysis (today)

| Where | State | Problem |
|---|---|---|
| `orchestrator/main.go` | slog JSON logger instance | ✔ format; no `service`/`env` base attrs; prose msgs (`startup resume`, `retry sweep`) |
| `orchestrator/api/server.go` | JSON via injected logger | prose msgs (`wipeout accepted`, `saga execution halted`); no `failure_mode` key on failures |
| `orchestrator/storage/tiers.go` | **`slog.Info` on the DEFAULT logger** | default handler is TEXT ⇒ the `tier purged` event (the most important per-tenant evidence line!) is not JSON and invisible to JSON filters. Bug. |
| Saga failures | `last_error` in checkpoint only | log line on step failure lacks structured `failure_mode`/`step` keys |
| `versioning/datavault/cli.py` | `print()` human output | correct for a CLI; the future S3 sync job has no logger at all |
| IaC | no saved queries; alarms exist but no Logs Insights on-call menu | on-call greps |

## Work items

1. **Fix the default-logger leak** — `storage/tiers.go` must not use
   `slog.Info` directly: either inject the logger into `PrefixTier` or call
   `slog.SetDefault(jsonLogger)` in `main.go` (choose SetDefault — smallest
   diff, fixes any future stray call too). Event: `tier_purged`
   {tenant_id, step, objects, saga_id?}. Note: saga_id isn't in scope at
   tier level today — thread it via `context.Context` value or add it to
   the `Step.Purge` signature (preferred: context value, no interface break).
2. **Base attrs + event names** — `main.go`:
   `.With("service", "wipeout-orchestrator", "env", os.Getenv("APP_ENV"))`.
   Rename events: `wipeout_accepted`, `saga_halted` (+`failure_mode`:
   `step:<name>`, `step`, `attempts`, `saga_id`, `tenant_id`),
   `saga_completed` (new — currently completion is silent!), `resume_sweep`
   {completed, still_failing}, `auth_rejected` (new, WARN, on 401/403 —
   security signal, no token material logged).
3. **API request logging** — one event per POST /v1/forget outcome
   (accepted / rejected+reason) with request_id + tenant_id; GET status not
   logged (noise).
4. **datavault sync logger** — add `versioning/datavault/obslog.py`
   (same formatter as the other repos, service=`datavault-sync`) for the
   future mirror job; CLI keeps human `print`. Small; establishes the
   convention.
5. **Saved Logs Insights queries** (new `iac/queries.tf`,
   `aws_cloudwatch_query_definition` on the orchestrator log group):
   - `by-tenant`: `filter tenant_id = "TENANT_A" | fields @timestamp, msg, saga_id, step, failure_mode | sort @timestamp desc`
     → answers "Tenant A says erasure/outage — show me everything we did for them."
   - `by-failure-mode`: `filter ispresent(failure_mode) | stats count() by failure_mode, bin(1h)`
     → which tier/step is failing.
   - `stuck-sagas`: `filter msg = "saga_halted" | stats latest(@timestamp) as last_failure, max(attempts) as attempts by saga_id, tenant_id, failure_mode | sort attempts desc`
   - `wipeout-audit`: `filter msg in ["wipeout_accepted","tier_purged","saga_completed"] and tenant_id = "TENANT_A" | sort @timestamp asc`
     → the erasure evidence timeline for one tenant.
6. **Docs**: SPEC-002 (add REQ: saga lifecycle events are structured, incl.
   completion event + failure_mode key), SPEC-003 (auth_rejected event),
   anchors; CLAUDE.md conventions section gains the envelope + "never use
   the default slog logger before SetDefault".

## Acceptance

- All orchestrator log lines parse as JSON with `service`/`env`.
- `tier_purged` appears in JSON (regression test: capture stdout in a saga
  test and json.Unmarshal each line).
- The four saved queries return correct rows against a local saga run
  (happy path + injected transient failure).

## Rollout order & risks

1 (bug fix) ships first and alone — it changes the `tier purged` format;
nothing depends on the old text. Then 2–3 (event renames; no external
consumers today), then 5–6. No metric filters exist here yet, so renames are
risk-free now — which is exactly why to do this before adding filters.
