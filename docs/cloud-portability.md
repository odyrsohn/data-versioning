# Cloud Portability — AWS ↔ Azure

Both providers are first-class deployment targets. Terraform lives in two
sibling root modules with identical variable/output conventions:

```
iac/aws/     S3 backend        us-east-1        provider default_tags
iac/azure/   azurerm backend   eastus           local.common_tags on every resource
```

The wipeout engine never references a provider directly — tier purges sit
behind the idempotent `storage.Deleter` interface, selected by
**`TIER_PROVIDER=dir|s3|azure`** (default `dir` = local dev). Switching
clouds is configuration: deploy the other root, point the orchestrator at
its outputs.

## Service translation table

| Concept | AWS | Azure | Notes / gotchas |
|---|---|---|---|
| Tier storage | **S3** bucket per tier (hot/cold/archive) | **Blob** container per tier in one storage account | Same prefix scheme (`tenants/<id>/…`). Storage-account names: 3–24 lowercase alphanumerics, globally unique. |
| Storage classes | STANDARD → STANDARD_IA → GLACIER | **Hot → Cool → Archive** access tiers | Same decay curve via `azurerm_storage_management_policy`, per-container prefix rules. |
| Soft delete → permanent wipe | Versioning + `noncurrent_version_expiration` | Blob **versioning** + version `delete_after_days` | Identical recoverable-window semantics (hot 14d, cold/archive 30d). |
| Deletion authority | Only the orchestrator role holds `s3:DeleteObjectVersion` | Only the orchestrator **managed identity** holds Blob Data Contributor on the tier containers | Concentrated hard-delete rights on both. |
| Secrets | **SSM Parameter Store** SecureString | **Key Vault** secret | Same convention: Terraform declares with `ignore_changes = [value]`; values set manually. KV secret names allow only alphanumerics + dashes → `API-TOKEN` (not `API_TOKEN`); the env var name is unchanged. |
| Container runtime | **ECS Fargate** task definition | **Container App** | Secret injection: ECS `secrets` valueFrom ≙ Container App `secret` + `env.secret_name`, via managed identity. |
| Registry | **ECR** | **ACR** | |
| Logs + queries | **CloudWatch Logs** + Logs Insights | **Log Analytics** + KQL | Same four saved on-call slices (by-tenant, by-failure-mode, stuck-sagas, wipeout-audit) as `azurerm_log_analytics_saved_search`. |
| Workload identity | IAM task role | User-assigned **managed identity** | SDK auth: AWS default chain ≙ `DefaultAzureCredential`. |
| Terraform state | S3 backend + DynamoDB lock | `azurerm` backend | Blob leases lock natively. |
| CI auth | GitHub OIDC → IAM role | GitHub OIDC → federated credential (`azure/login`) | Both keyless. |
| Cost tags | provider `default_tags` | `local.common_tags` per resource + RG tags | Same `app:*` keys; Azure enforcement via Azure Policy tag inheritance (optional). |

## App-layer provider matrix (this repo)

| Seam | dir (dev) | AWS impl | Azure impl | Selecting env vars |
|---|---|---|---|---|
| `storage.Deleter` per tier | `DirDeleter` | `S3Deleter` (`storage/s3.go`) | `BlobDeleter` (`storage/blob.go`) | `TIER_PROVIDER` + `TIER_ROOT` \| `TIER_BUCKET_HOT/COLD/ARCHIVE/METADATA` \| `TIER_ACCOUNT_URL` |

Selection lives in `storage.TiersFromEnv` (`storage/fromenv.go`), which
always returns the fixed saga order with **metadata last**. All deleters
honor the same contract: idempotent (`DeletePrefix` of an empty prefix is a
no-op — required for safe saga resume), scoped strictly to
`tenants/<id>/`, errors propagate so the saga checkpoints `failed` and the
resume sweep retries. Unknown providers fail fast.

Design note shared by both clouds: the deleters hard-delete **current**
objects only; soft-deleted versions are wiped by each cloud's lifecycle
policy, keeping the GDPR recoverable window intact either way.

## First deployment on Azure

```bash
cd iac/azure && terraform init && terraform apply
az keyvault secret set --vault-name $(terraform output -raw key_vault_name) \
  --name API-TOKEN --value '<bearer token>'
# push datavault-orchestrator image to the ACR output; the Container App
# runs with TIER_PROVIDER=azure + TIER_ACCOUNT_URL wired (containerapp.tf)
```

CI: set repo variable `CLOUD_PROVIDER=azure` + the `AZURE_CLIENT_ID`/
`AZURE_TENANT_ID`/`AZURE_SUBSCRIPTION_ID` secrets. Both roots always
validate in CI regardless of the active provider.

## Known translation gaps (this repo)

1. **S3 versioned-bucket note**: `S3Deleter` deletes current versions;
   delete markers/noncurrent versions decay via lifecycle. A
   compliance-grade immediate hard-wipe would need `ListObjectVersions` +
   `DeleteObjectVersion` batching — documented trade-off, identical
   end-state timing on both clouds.
2. Azure Blob has no batch-delete equivalent of `DeleteObjects` (1000/batch)
   in the flat SDK path — `BlobDeleter` deletes per blob; fine at saga
   scale, slower for very large tenants.
3. Key Vault secret names can't contain underscores (`API-TOKEN` vs
   `/projects/data-versioning/API_TOKEN`).
