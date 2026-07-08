# Data Versioning Pipeline & GDPR Wipeout Engine

Two halves of dataset governance: **datavault** (Python) gives every ML
evaluation set a content-addressed, verifiable lineage; the **wipeout
orchestrator** (Go) executes certified Right-to-Erasure requests as a
checkpointed saga across hot/cold/archive storage tiers.

```
datavault commit ──▶ .datavault/<ds>/<version>.json ──mirror──▶ S3 metadata bucket

DSAR tooling ──POST /v1/forget──▶ orchestrator (Go)
              (bearer token,      │ saga: hot → cold → archive → metadata
               certified=true)    │ durable checkpoint after each step
                                  ▼
                    S3 tier buckets  tenants/<tenant_id>/*  (incl. versions)
```

Diagrams: [docs/architecture.md](docs/architecture.md)

## Repository layout

```
├── versioning/            Python: DVC-style manifests + lineage validation
│   └── datavault/         manifest.py (content-addressed versions),
│                          lineage.py (tamper/cycle/provenance checks), cli.py
├── orchestrator/          Go: Right-to-Erasure wipeout engine
│   ├── saga/              transactional state machine + atomic file checkpoints
│   ├── storage/           tier purge steps (idempotent by contract)
│   └── api/               authenticated /v1/forget endpoint
├── iac/aws/               Terraform: tier buckets, lifecycle transitions,
│                          soft-delete/permanent-wipe, scoped IAM, default_tags
├── iac/azure/             Terraform twin: tier containers, Hot/Cool/Archive
│                          lifecycle, Key Vault secret, Container App
├── .github/workflows/     fmt/vet/tests → tf validate both roots → plan/apply
└── docs/finops-policy.md
```

## Multi-cloud (AWS + Azure)

Both providers are valid deployment targets. Tier purges run behind the
`storage.Deleter` interface — `TIER_PROVIDER=dir|s3|azure` selects local
directories (dev), per-tier S3 buckets, or per-tier Blob containers at
startup, all honoring the same idempotent contract the saga's crash
recovery depends on. Translation table (S3↔Blob, SSM↔Key Vault,
ECS↔Container Apps, …) and gaps:
[docs/cloud-portability.md](docs/cloud-portability.md).

## Local development

Prerequisites: Go ≥ 1.25, Python ≥ 3.11. No cloud credentials needed —
datavault is stdlib-only and the orchestrator runs against directory-backed
tiers locally.

```bash
# Dataset versioning
cd versioning
python -m unittest discover -s tests
python -m datavault.cli commit evalset ./my-dataset        # snapshot
python -m datavault.cli commit evalset ./my-dataset --golden --signed-off-by ml-lead@corp
python -m datavault.cli log evalset                        # history
python -m datavault.cli verify evalset                     # lineage integrity

# Wipeout engine
cd orchestrator
go test -race ./...
API_TOKEN=dev-secret CHECKPOINT_DIR=/tmp/wipeout/ckpt TIER_ROOT=/tmp/wipeout/tiers go run .

curl -s -X POST localhost:8090/v1/forget \
  -H 'Authorization: Bearer dev-secret' \
  -d '{"request_id":"dsar-42","tenant_id":"acme","certified":true,"requested_by":"dpo@corp"}'
curl -s localhost:8090/v1/forget/dsar-42 -H 'Authorization: Bearer dev-secret'
```

### Execution triggers

- **Wipeout:** authenticated `POST /v1/forget` with a certified payload;
  re-submitting the same `request_id` is idempotent.
- **Crash recovery:** on boot, and every minute after, the orchestrator
  resumes every incomplete saga from its durable checkpoint — completed
  steps are never re-executed.
- **Versioning sync:** `datavault commit` in dataset CI jobs; manifests are
  mirrored to the S3 metadata bucket.

## Structured logging & on-call slicing

The orchestrator emits single-line JSON: `time`, `level`, `msg` (a stable
snake_case event name), `service`, `env`, plus `tenant_id`/`failure_mode`/
`saga_id`/`step`/`attempts` as available. Four saved CloudWatch Logs
Insights queries (`iac/aws/queries.tf`) answer on-call questions directly —
`by-tenant`, `by-failure-mode`, `stuck-sagas`, `wipeout-audit`. Details:
[.claude/skills/debug-stuck-saga](.claude/skills/debug-stuck-saga/SKILL.md),
design: [.plan/standardized-logging.md](.plan/standardized-logging.md).

## Deployment

PRs run gofmt/vet, `go test -race`, ruff, unittest, `terraform validate`,
and post `terraform plan` as a comment. Merging to `main` applies Terraform,
builds the orchestrator image, pushes it to ECR and rolls the ECS service.
Auth is GitHub OIDC → AWS roles; no static keys.

## Storage optimization for FinOps (highlight)

Every resource inherits the five `app:*` cost-allocation tags via provider
`default_tags`. Lifecycle rules transition data Hot → IA → Glacier, expire
stale hot copies at 90 days, and permanently wipe soft-deleted versions
within 14–30 days — so dormant tenant footprints clean themselves up and
storage cost decays instead of compounding. Details:
[docs/finops-policy.md](docs/finops-policy.md).
