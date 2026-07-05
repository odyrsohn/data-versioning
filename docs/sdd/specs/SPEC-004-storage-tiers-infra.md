# SPEC-004 — Storage tiers, lifecycle & deletion authority

| | |
|---|---|
| Status | Active |
| Owner | mlops-platform |
| Anchors verified | branch `feature/sdd-and-skills` |

## Context

Dataset storage spans temperature tiers with automated cost decay; soft
delete must be recoverable for a bounded window and then permanently wiped;
hard-delete authority must be concentrated in one principal.

## Goals / Non-goals

- Goals: per-tier buckets matching the saga's step model, self-cleaning
  retention, single deletion authority, cost attribution by construction.
- Non-goals: cross-region replication, object lock / legal hold.

## Requirements

- **REQ-TIER-1** Three tier buckets (hot, cold, archive) exist per env,
  named `${app}-${env}-<tier>-<account>`, each versioned, encrypted (KMS),
  public access blocked.
- **REQ-TIER-2** Lifecycle policy is defined once in `locals.tiers` and
  generated per tier: cold → IA at 30d; archive → Glacier on arrival; hot
  current versions expire at 90d.
- **REQ-TIER-3** Versioning is the soft-delete mechanism; noncurrent
  versions are permanently wiped by lifecycle after 14d (hot) / 30d
  (cold, archive).
- **REQ-TIER-4** Only the orchestrator role holds `s3:DeleteObjectVersion`
  (and `DeleteObject`), scoped to `tenants/*` in the tier buckets. The
  versioning-sync role can write manifests only, never delete.
- **REQ-TIER-5** The metadata (manifest) bucket is separate, versioned,
  and exempt from tenant wipeout — manifests contain hashes, not personal
  data.
- **REQ-TIER-6** All resources inherit the five `app:*` tags via provider
  `default_tags`; the orchestrator's ECS task definition consumes
  `API_TOKEN` from SSM (see SPEC-003 REQ-ERA-6).
- **REQ-TIER-7** The IaC is **multi-cloud**: two sibling roots (`iac/aws`,
  `iac/azure`) with identical variable names; both must `terraform validate`
  in CI. The Azure root mirrors the tier model (one storage account, tier
  containers hot/cold/archive + metadata; access tiers Hot/Cool/Archive ≙
  STANDARD/IA/GLACIER; blob versioning + version delete-after-days ≙
  soft delete → permanent wipe; Key Vault secret ≙ SSM; Container App ≙ ECS
  task; per-container Blob Data Contributor for the orchestrator identity ≙
  the concentrated s3:DeleteObjectVersion authority). Azure uses
  `local.common_tags` per resource (no provider default_tags). Gaps live in
  `docs/cloud-portability.md`.

## Anchors

| Req | Implementation | Tests / gates |
|---|---|---|
| REQ-TIER-1 | `iac/aws/s3.tf` `aws_s3_bucket.tier` + posture resources | `terraform validate` + plan review |
| REQ-TIER-2 | `iac/aws/s3.tf` `locals.tiers`, dynamic lifecycle blocks | plan review; skill `tune-lifecycle-rules` |
| REQ-TIER-3 | `noncurrent_version_expiration` per tier | plan review |
| REQ-TIER-4 | `iac/aws/iam.tf` orchestrator + versioning_sync policies | plan review |
| REQ-TIER-5 | `iac/aws/s3.tf` `aws_s3_bucket.metadata`; step order in `orchestrator/main.go` | SPEC-002 REQ-SAGA-2 |
| REQ-TIER-6 | `iac/aws/main.tf` `default_tags`; `iac/aws/ecs.tf`, `iac/aws/secrets.tf` | grep gate below |
| REQ-TIER-7 | `iac/azure/*` (storage.tf, secrets.tf, containerapp.tf, queries.tf); CI matrix | `terraform validate` both roots (CI matrix) |

## Verification

```bash
for root in iac/aws iac/azure; do
  (cd "$root" && terraform fmt -check -recursive \
    && terraform init -backend=false && terraform validate)
done
grep -rn '"app:' iac/ --include='*.tf' | grep -v main.tf && echo "TAG VIOLATION" || echo ok
```

## Open questions

- S3 Object Lock (compliance mode) for the archive tier?
