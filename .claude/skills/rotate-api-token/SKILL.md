---
name: rotate-api-token
description: Rotate or set the wipeout API bearer token (SSM-backed API_TOKEN). Use on schedule, on suspected exposure, or during first-time environment setup.
---

# Rotate the wipeout API token

The token authenticates `POST /v1/forget` / `GET /v1/forget/{id}` (compared
constant-time via SHA-256 in `orchestrator/api/server.go`). It lives in ONE
place: SSM parameter `/projects/data-versioning/API_TOKEN`. Terraform
declares the parameter but ignores its value — rotation never touches IaC.

## Steps

1. Generate and set the new value:
   ```bash
   NEW_TOKEN=$(openssl rand -hex 32)
   aws ssm put-parameter --name /projects/data-versioning/API_TOKEN \
     --type SecureString --value "$NEW_TOKEN" --overwrite
   ```
2. Restart the orchestrator task so ECS re-reads the secret (SSM `secrets`
   are injected at container start only):
   ```bash
   aws ecs update-service --cluster datavault-<env> \
     --service wipeout-orchestrator --force-new-deployment
   ```
   (Skip if the ECS service isn't attached yet — the task def in
   `iac/aws/ecs.tf` picks the value up on next launch.)
3. Distribute `$NEW_TOKEN` to the DSAR tooling that calls the API; the old
   token dies with the old tasks.
4. Confirm:
   ```bash
   curl -s -o /dev/null -w "%{http_code}\n" \
     -H "Authorization: Bearer $NEW_TOKEN" https://<host>/v1/forget/nope
   # 404 = authenticated, unknown saga (good). 403 = wrong token.
   ```

## Rules

- Never put the token in tfvars, env blocks, compose files, or CI variables.
- Local dev uses a throwaway: `API_TOKEN=dev-secret go run .` — fine, it
  never leaves the machine.
