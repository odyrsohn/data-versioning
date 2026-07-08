# IaC — data-versioning (multi-cloud)

Two sibling Terraform roots — **both are valid deployment targets**; pick
one per environment. Full service mapping: [docs/cloud-portability.md](../docs/cloud-portability.md).

| Root | Backend | Region | Notes |
|---|---|---|---|
| `aws/` | S3 (+ DynamoDB lock) | us-east-1 | provider `default_tags` |
| `azure/` | azurerm (blob-lease locking) | eastus | `local.common_tags` per resource |

```bash
cd iac/aws   && terraform init && terraform plan && terraform apply
cd iac/azure && terraform init && terraform plan && terraform apply
```

CI validates **both** roots on every PR; plan/apply/deploy run against the
provider selected by the repo variable `CLOUD_PROVIDER` (default `aws`).
Convention: a resource added to one root is added to the other in the same
change, or the gap is recorded in `docs/cloud-portability.md`.

## Secrets

One runtime secret: the wipeout API bearer token. The IaC declares it with
a placeholder and **ignores value changes** — set the real value manually
once (and on rotation):

**AWS** — SSM SecureString:

```bash
aws ssm put-parameter --name /projects/data-versioning/API_TOKEN \
  --type SecureString --value '<bearer token for /v1/forget>' --overwrite
```

**Azure** — Key Vault secret (KV names disallow underscores, hence
`API-TOKEN`; the container env var is still `API_TOKEN`):

```bash
az keyvault secret set --vault-name datavaultdevkv \
  --name API-TOKEN --value '<bearer token for /v1/forget>'
```

| Parameter | Consumed by | Purpose |
|---|---|---|
| `API_TOKEN` | orchestrator (ECS task / Container App) | Bearer auth on the Right-to-Erasure API |

Non-secret env vars (`CHECKPOINT_DIR`, `TIER_PROVIDER`, `TIER_ROOT` /
`TIER_BUCKET_*` / `TIER_ACCOUNT_URL`) are declared in the IaC.
