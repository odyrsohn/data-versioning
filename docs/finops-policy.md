# FinOps & Governance Policy — Data Versioning / Wipeout Engine

**Status:** Mandatory. PRs that add untagged infrastructure fail review.

## Tagging rule

All AWS resources inherit five cost-allocation tags from the Terraform
provider `default_tags` block (`iac/aws/main.tf`): `app:name`,
`app:projectName`, `app:component`, `app:teamName`, `app:env`. Provider-level
enforcement means new resources are attributable by construction — there is
no untagged path.

## How tag-based lifecycle management cuts storage overhead

Storage is this project's dominant cost, and the tags plus lifecycle rules
work together to keep it shrinking automatically:

1. **Dormant data drains itself.** Lifecycle rules on the tier buckets move
   objects `STANDARD → STANDARD_IA (30d) → GLACIER`, expire stale hot copies
   at 90 days, and permanently wipe soft-deleted (noncurrent) versions after
   14–30 days. Nobody files a ticket to clean up an abandoned evaluation set;
   the rules do it.
2. **Tenant footprints stay isolated and measurable.** Every object lives
   under `tenants/<tenant_id>/`, so S3 Storage Lens and inventory reports
   split storage cost per tenant. When a tenant leaves, the wipeout saga
   deletes the prefix across all tiers and — because versioning noncurrent
   expiry is automated — the residual soft-delete cost decays to zero within
   the retention window instead of lingering indefinitely.
3. **Tags make the savings visible.** Grouping Cost Explorer by
   `app:component` isolates this pipeline's storage line; `app:env`
   separates the prod archive from disposable dev buckets, which are safe to
   nuke in bulk precisely because the tag identifies them.
4. **Budgets ride the same dimensions.** AWS Budgets scoped to
   `app:teamName=mlops-platform` + `app:env=prod` alert the owning team on
   real growth (new golden datasets) rather than account-level noise.

## Governance notes

- Versioned buckets are the soft-delete mechanism; the *only* principals
  with `s3:DeleteObjectVersion` are the wipeout engine's runtime role.
- The metadata bucket (datavault manifests) is exempt from tenant wipeout —
  manifests contain hashes, never personal data — and is negligible in size.
- Tag values are validated Terraform variables; changing one is a reviewed
  infrastructure change and therefore an auditable event.
