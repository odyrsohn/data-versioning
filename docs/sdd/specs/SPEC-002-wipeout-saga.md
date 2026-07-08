# SPEC-002 — Wipeout saga state machine & crash recovery

| | |
|---|---|
| Status | Active |
| Owner | mlops-platform |
| Anchors verified | branch `feature/sdd-and-skills` |

## Context

A "forget me" request must atomically erase a tenant across hot, cold,
archive and metadata stores. Individual purges can fail transiently
(cloud timeouts); the engine must resume exactly where it stopped without
re-deleting or leaving orphaned residues.

## Goals / Non-goals

- Goals: durable forward progress, no re-execution of completed steps, safe
  resume after crash at ANY point, honest failure states.
- Non-goals: rollback/compensation (deletions only move forward),
  distributed coordination beyond one engine instance.

## Requirements

- **REQ-SAGA-1** A saga is created and durably persisted BEFORE any
  destructive work starts; its id is the external `request_id`
  (idempotency key — re-submission returns the existing saga).
- **REQ-SAGA-2** Steps execute in fixed order (hot → cold → archive →
  metadata); metadata is last by design.
- **REQ-SAGA-3** After each successful step the saga is checkpointed with
  that step marked `done`; `done` steps are never re-executed on any later
  run.
- **REQ-SAGA-4** On step failure the saga is checkpointed `failed` with
  `last_error`; nothing is rolled back.
- **REQ-SAGA-5** `Resume` loads every incomplete saga and drives it
  forward; it runs at boot and on a periodic sweep (1 min), healing
  transient failures without operator action.
- **REQ-SAGA-6** Steps are idempotent by contract: purging an
  already-purged prefix is a no-op. (Covers the crash window between step
  execution and checkpoint write.)
- **REQ-SAGA-7** Checkpoints are written atomically (temp file + rename);
  saga ids are sanitized so external ids cannot traverse the checkpoint
  directory.
- **REQ-SAGA-8** Purge scope is exactly `tenants/<tenant_id>/` per tier;
  other tenants' data is untouched; filesystem deleters refuse prefix
  escapes.
- **REQ-SAGA-9** All orchestrator logging is structured JSON (canonical
  envelope: `service=wipeout-orchestrator`, `env`, snake_case `msg` event
  name) via `log/slog`, with the default logger configured
  (`slog.SetDefault`) so package-level log calls inherit the JSON handler
  and base attrs — not Go's plain-text zero-value default.
- **REQ-SAGA-10** Every completed tier purge emits `tier_purged`
  (`tenant_id`, `step`, `objects`, `saga_id` when available via
  `saga.WithSagaID`/`SagaIDFromContext`) — this is the per-tenant erasure
  evidence line and must always be valid JSON.
- **REQ-SAGA-11** `Resume` sweeps (boot and periodic) emit `resume_sweep`
  with `trigger` (`startup`|`periodic`), `completed`, `still_failing`.
- **REQ-SAGA-12** Four saved CloudWatch Logs Insights queries
  (`aws_cloudwatch_query_definition`, named `<app>-<env>/<slice>`) give
  on-call the standard slices without hand-written queries: `by-tenant`,
  `by-failure-mode`, `stuck-sagas` (halted sagas ranked by attempts),
  `wipeout-audit` (one tenant's `wipeout_accepted`/`tier_purged`/
  `saga_completed` timeline — the erasure evidence trail).
- **REQ-SAGA-13** Tier backends are provider-agnostic, selected by
  `TIER_PROVIDER` (`dir` default | `s3` | `azure`; unknown fails fast):
  `DirDeleter` (local), `S3Deleter` (per-tier buckets via
  `TIER_BUCKET_<TIER>`), `BlobDeleter` (per-tier containers in the account
  at `TIER_ACCOUNT_URL`). All satisfy the same idempotent
  `Deleter.DeletePrefix` contract; `TiersFromEnv` returns steps in the
  fixed saga order with metadata LAST. Soft-deleted versions are wiped by
  each cloud's lifecycle policy, not by the deleter.

## Design notes

State machine: `running → (step✓ checkpoint)* → completed`, any step error
⇒ `failed` (retryable via Resume). See the diagram in
`docs/architecture.md`.

## Anchors

| Req | Implementation | Tests |
|---|---|---|
| REQ-SAGA-1 | `orchestrator/saga/saga.go` `Orchestrator.Start` | `saga_test.go` `TestStartIsIdempotentPerRequestID` |
| REQ-SAGA-2 | step wiring in `orchestrator/main.go` | `TestHappyPathPurgesAllTiers` |
| REQ-SAGA-3 | `saga.go` `Execute` checkpoint-per-step | `TestTransientFailureCheckpointsAndResumes` (hot not re-run) |
| REQ-SAGA-4 | `Execute` failure path | same test (status=failed, last_error) |
| REQ-SAGA-5 | `saga.go` `Resume`; sweep in `main.go` | same test (fresh orchestrator resumes) |
| REQ-SAGA-6 | contract doc in `storage/tiers.go`; `MemDeleter`/`DirDeleter` behavior | `TestHappyPathPurgesAllTiers` |
| REQ-SAGA-7 | `saga/checkpoint.go` `FileStore.Save`/`path` | `TestListIncompleteSkipsCompleted` + atomic-write code path |
| REQ-SAGA-8 | `storage/tiers.go` `PrefixTier.Purge`, `DirDeleter` root check | `TestHappyPathPurgesAllTiers` (other tenant kept) |
| REQ-SAGA-9 | `main.go` `slog.SetDefault(logger.With(...))` | `storage/tiers_test.go` `TestTierPurgedIsStructuredJSON` (regression for the prior default-logger bug) |
| REQ-SAGA-10 | `storage/tiers.go` `PrefixTier.Purge`; `saga/context.go` `WithSagaID`/`SagaIDFromContext`; `saga.go` `Execute` | `TestTierPurgedIsStructuredJSON` |
| REQ-SAGA-11 | `main.go` startup + ticker `resume_sweep` calls | manual (live E2E in `.plan/standardized-logging.md`) |
| REQ-SAGA-12 | `iac/aws/queries.tf` `aws_cloudwatch_query_definition.oncall`; Azure twin `iac/azure/queries.tf` | `terraform validate`; query text review against emitted field names |
| REQ-SAGA-13 | `storage/fromenv.go` `TiersFromEnv`; `storage/s3.go` `S3Deleter`; `storage/blob.go` `BlobDeleter` | `storage/cloud_test.go` (fakes for both SDKs + selection tests) |

## Verification

```bash
cd orchestrator && gofmt -l . && go vet ./... && go test -race ./...
```

## Open questions

- Max-attempts circuit breaker + operator alert for permanently failing
  sagas (currently retries forever on the sweep)?
