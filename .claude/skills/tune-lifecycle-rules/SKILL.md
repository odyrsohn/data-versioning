---
name: tune-lifecycle-rules
description: Change storage tier lifecycle rules (Hot→IA→Glacier transitions, hot-copy expiry, soft-delete retention / permanent-wipe window). Use for cost tuning or retention-policy changes.
---

# Tune storage lifecycle rules

All tier lifecycle policy lives in ONE place: `locals.tiers` in
`iac/aws/s3.tf`. Each tier sets four knobs:

| Knob | Meaning |
|---|---|
| `ia_days` | days until STANDARD_IA transition (null = never) |
| `glacier_days` | days until GLACIER transition (null = never) |
| `expire_days` | days until current version expires (hot tier only today) |
| `noncurrent_exp` | days a soft-deleted (noncurrent) version survives before **permanent wipe** |

Spec anchor: `docs/sdd/specs/SPEC-004-storage-tiers-infra.md` (REQ-TIER-*).

## Steps

1. Edit the numbers in `locals.tiers` — do not hand-write new
   `aws_s3_bucket_lifecycle_configuration` resources; the dynamic blocks
   generate them per tier.
2. **Compliance guardrails** before lowering/raising `noncurrent_exp`:
   - it IS the GDPR permanent-wipe window for soft-deleted data — legal
     retention floor applies;
   - it also bounds how long a mistaken wipeout is recoverable. Today:
     hot 14d, cold/archive 30d.
3. `terraform plan` and read the diff: lifecycle changes are in-place and
   safe, but verify no rule was *removed* accidentally.
4. Update the FinOps numbers in `docs/finops-policy.md` and the tier
   lifecycle diagram in `docs/architecture.md` if the story changed.

## Verify

```bash
cd iac
terraform fmt -check -recursive
terraform init -backend=false && terraform validate
terraform plan   # review: only lifecycle_configuration diffs expected
```
