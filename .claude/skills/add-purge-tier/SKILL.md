---
name: add-purge-tier
description: Add a storage tier / purge step to the wipeout saga (e.g. a new cache, search index, or archive store that must be erased per tenant). Use whenever tenant data gains a new home.
---

# Add a purge tier to the wipeout saga

Every place tenant data lives MUST be a saga step, or right-to-erasure is
incomplete. Spec anchor: `docs/sdd/specs/SPEC-002-wipeout-saga.md`
(REQ-SAGA-*) — add a requirement row for the new tier.

## Steps

1. **Deleter** — implement `storage.Deleter`
   (`DeletePrefix(ctx, prefix) (int, error)`) in
   `orchestrator/storage/tiers.go` (or a new file in that package) for the
   backend. Contract:
   - **Idempotent**: deleting an already-empty prefix returns `(0, nil)`.
     Resume may re-run a step whose checkpoint write was lost.
   - Scope strictly to the `tenants/<id>/` prefix it is given; reject
     prefix escapes (see `DirDeleter`'s root check).
2. **Wire the step** — add a `&storage.PrefixTier{TierName: "<name>",
   Deleter: ...}` to the `saga.NewOrchestrator(...)` call in
   `orchestrator/main.go`. Order matters: data stores first, `metadata`
   LAST (metadata is what proves the others existed — purge it only after
   they succeeded).
3. **Tests** — extend `orchestrator/saga/saga_test.go`'s `tiers(...)`
   helper or add a case:
   - happy path purges the new tier and leaves other tenants intact;
   - transient failure at the new tier checkpoints and resumes without
     re-running earlier steps (model on
     `TestTransientFailureCheckpointsAndResumes`).
4. **IaC** — if the tier is a new AWS resource, add it in `iac/` (bucket:
   copy the tier-bucket posture in `iac/aws/s3.tf`), and grant the orchestrator
   role delete access in `iac/aws/iam.tf` — resource-scoped to `tenants/*`.
5. **Docs** — add the tier to the saga diagram in `docs/architecture.md`
   and the spec's Anchors table.

## Verify

```bash
cd orchestrator && go test -race ./...
# live: run locally, POST /v1/forget, confirm the new tier's step appears
# in GET /v1/forget/<id> step_state and flips to "done".
```

## Gotchas

- Existing checkpoints created before your change list the OLD step set —
  `Execute` iterates the orchestrator's current steps, so resumed sagas will
  also run the new tier. That is the correct GDPR behavior; note it in the
  rollout message.
