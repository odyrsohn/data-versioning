# IaC — data-versioning

Terraform stack (S3 backend, `us-east-1`).

```bash
terraform init
terraform plan
terraform apply
```

## Secrets (SSM Parameter Store)

Terraform creates the parameters below under `/projects/data-versioning/` as
SecureStrings with placeholder values and **ignores value changes** — set the
real values manually once (and again whenever they rotate):

```bash
aws ssm put-parameter --name /projects/data-versioning/API_TOKEN \
  --type SecureString --value '<bearer token for /v1/forget>' --overwrite
```

| Parameter | Consumed by | Purpose |
|---|---|---|
| `API_TOKEN` | orchestrator task | Bearer auth on the Right-to-Erasure API |

The orchestrator ECS task definition consumes it via the `secrets` block;
non-secret env vars (`CHECKPOINT_DIR`, `TIER_ROOT`) are declared in the IaC
(`ecs.tf`). The ECS *service* is attached when VPC networking is provided.
