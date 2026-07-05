# SPEC-003 — Right-to-Erasure API

| | |
|---|---|
| Status | Active |
| Owner | mlops-platform |
| Anchors verified | branch `feature/sdd-and-skills` |

## Context

DSAR/legal tooling triggers wipeouts over HTTP. The endpoint is the only
externally reachable surface of the engine and gates destructive action, so
authentication and input discipline are strict.

## Goals / Non-goals

- Goals: authenticated, certified, idempotent erasure requests; immediate
  durable acceptance; queryable saga status.
- Non-goals: request certification itself (upstream legal tooling), user
  identity resolution to tenant ids.

## Requirements

- **REQ-ERA-1** All API routes (except `/healthz`) require
  `Authorization: Bearer <token>`; comparison is constant-time over SHA-256
  digests. Missing token → `401`, wrong token → `403`.
- **REQ-ERA-2** `POST /v1/forget` requires `request_id`, `tenant_id`, and
  `certified: true`; anything else → `422`. Bodies capped at 64 KiB.
- **REQ-ERA-3** Acceptance is durable-then-async: the saga is persisted
  first, `202 {saga_id, status}` returned, and execution proceeds on a
  detached context (a crash after 202 loses nothing — boot Resume picks
  the saga up).
- **REQ-ERA-4** Re-submitting a `request_id` is idempotent — returns the
  existing saga rather than starting a second purge.
- **REQ-ERA-5** `GET /v1/forget/{id}` returns the saga's full durable state
  (status, attempts, per-step state, last_error); unknown id → `404`.
- **REQ-ERA-6** The token is provisioned exclusively via SSM parameter
  `/projects/data-versioning/API_TOKEN` (see skill `rotate-api-token`).
- **REQ-ERA-7** Rejected auth attempts emit `auth_rejected` (WARN) with
  `reason` (`missing_token`|`invalid_token`) and `path` — **never** the
  submitted token value. Successful auth is not logged (no per-request
  noise on the hot path).
- **REQ-ERA-8** `handleForget` emits `wipeout_accepted` (`saga_id`,
  `tenant_id`, `requested_by`) synchronously with the `202`, then the async
  execution emits exactly one of `saga_completed` (`saga_id`, `tenant_id`)
  or `saga_halted` (`saga_id`, `tenant_id`, `failure_mode="step:<name>"`
  via `Saga.FailingStep`, `attempts`, `err`). `GET` status reads are not
  logged.

## Anchors

| Req | Implementation | Tests |
|---|---|---|
| REQ-ERA-1 | `orchestrator/api/server.go` `auth` | `api/server_test.go` `TestAuthRequired` |
| REQ-ERA-2 | `handleForget` validation | `TestCertificationRequired` |
| REQ-ERA-3 | `handleForget` async goroutine + snapshot | `TestForgetAcceptedAndPurges` |
| REQ-ERA-4 | `saga.Orchestrator.Start` reload | `saga_test.go` `TestStartIsIdempotentPerRequestID` |
| REQ-ERA-5 | `handleStatus` | `TestStatusUnknownSaga`, polling in `TestForgetAcceptedAndPurges` |
| REQ-ERA-6 | `iac/aws/secrets.tf`, `iac/aws/ecs.tf` secrets block | terraform validate + `iac/README.md` |
| REQ-ERA-7 | `server.go` `auth` | `TestAuthRequired` (asserts `auth_rejected` reasons + base envelope) |
| REQ-ERA-8 | `server.go` `handleForget`; `saga.go` `Saga.FailingStep` | `TestForgetAcceptedAndPurges` (`wipeout_accepted`/`saga_completed`), `TestSagaHaltedCarriesFailureMode` |

## Verification

```bash
cd orchestrator && go test -race ./api/...
```

## Open questions

- Should `requested_by` be mandatory for the audit log?
