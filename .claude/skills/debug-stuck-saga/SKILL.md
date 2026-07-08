---
name: debug-stuck-saga
description: Diagnose and recover a wipeout saga that is failed or not completing (transient storage errors, bad tenant id, checkpoint issues). Use when a /v1/forget request doesn't reach status=completed.
---

# Debug a stuck wipeout saga

Spec anchor: `docs/sdd/specs/SPEC-002-wipeout-saga.md`.

## How it should behave

- Failure at step N ⇒ saga checkpointed `status=failed` with `last_error`,
  earlier steps marked `done`.
- The orchestrator retries ALL incomplete sagas on boot and every minute
  (`Resume` sweep in `orchestrator/main.go`) — transient cloud errors heal
  without intervention. `done` steps never re-execute.

## Diagnose

1. **Status endpoint** (authoritative, live):
   ```bash
   curl -s -H "Authorization: Bearer $API_TOKEN" \
     https://<host>/v1/forget/<request_id> | jq
   ```
   Read `status`, `attempts`, `last_error`, `step_state`.
2. **Checkpoint file** (forensics; survives the process):
   `$CHECKPOINT_DIR/<request_id>.json` — one JSON file per saga, written
   atomically. A `.tmp` sibling means a crash mid-write (harmless: the
   rename never happened, previous checkpoint is intact).
3. **Structured logs** — every line is JSON (`service=wipeout-orchestrator`,
   snake_case `msg`). Fastest path: the saved Logs Insights query
   `<app>-<env>/stuck-sagas` (`iac/aws/queries.tf`) lists every halted saga
   with its `failure_mode` and attempt count, ranked worst-first. By hand:
   - `saga_halted` — one per failed attempt: `saga_id`, `tenant_id`,
     `failure_mode="step:<name>"` (exactly which tier is failing —
     no need to parse the error string), `attempts`, `err`.
   - `resume_sweep` — `trigger=startup|periodic`, `completed`,
     `still_failing` (health of the retry loop itself).
   - `tier_purged` — per successful step; absence for a given
     `saga_id`/`step` pair means that step never completed.
   - `<app>-<env>/by-tenant` (same file) filters everything above to one
     tenant — the "Tenant X is complaining" starting point.

## Recover

| Symptom | Action |
|---|---|
| `failed`, attempts climbing, transient error text | Wait — the minute sweep retries. Investigate the tier if it persists > ~15 min. |
| `failed` with a permanent error (denied, missing bucket) | Fix the tier/IAM, then just wait for the sweep — no manual replay exists or is needed. |
| Saga absent (404) | Request never persisted — re-submit `POST /v1/forget` with the SAME `request_id` (idempotent). |
| `running` but no progress across sweeps | Process likely crashed mid-step; restart the service — boot `Resume` picks it up from the checkpoint. |

## Never do

- Never hand-edit or delete a checkpoint to force completion — that
  fabricates erasure evidence. Fix the underlying tier and let the saga
  finish truthfully.
- Never re-run a "stuck" saga by deleting and re-creating with a new
  `request_id`; you'd lose the audit trail linking to the DSAR request.

## Reproduce locally

```bash
cd orchestrator && go test -race -run TestTransientFailure ./saga/
API_TOKEN=dev CHECKPOINT_DIR=/tmp/w/ckpt TIER_ROOT=/tmp/w/tiers go run . &
curl -s -X POST localhost:8090/v1/forget -H 'Authorization: Bearer dev' \
  -d '{"request_id":"dbg-1","tenant_id":"acme","certified":true}'
curl -s localhost:8090/v1/forget/dbg-1 -H 'Authorization: Bearer dev' | jq .step_state
```
