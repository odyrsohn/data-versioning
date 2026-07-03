# data-versioning

Content-addressed dataset versioning (`datavault`, Python) + GDPR
Right-to-Erasure wipeout engine (Go, Saga pattern across storage tiers).
Terraform in `iac/`, region `us-east-1`. Diagrams: `docs/architecture.md`.
Specs: `docs/sdd/`.

## Components & commands

| Component | Path | Test / lint |
|---|---|---|
| Wipeout orchestrator (Go 1.22) | `orchestrator/` | `go test -race ./...` · `gofmt -l .` · `go vet ./...` |
| datavault (Py 3.12, stdlib-only) | `versioning/` | `python3 -m unittest discover -s tests` · `ruff check .` |
| Terraform | `iac/` | `terraform fmt -check -recursive` · `terraform init -backend=false && terraform validate` |

Local orchestrator run:
`API_TOKEN=dev-secret CHECKPOINT_DIR=/tmp/w/ckpt TIER_ROOT=/tmp/w/tiers go run .` (`:8090`).
datavault CLI: `python3 -m datavault.cli commit|log|verify <dataset> [path]`.

## Hard conventions

- **Saga invariants** (`orchestrator/saga/`): every purge step is committed
  to the durable checkpoint **before** the next step starts; steps are
  idempotent by contract (re-purging an empty prefix is a no-op); execution
  is forward-only — there are no compensations for deletions. Never add a
  step that can't be safely re-run.
- **Checkpoints** are written atomically (temp file + rename). Any new
  checkpoint store must implement `saga.CheckpointStore` and keep
  `ListIncomplete` excluding completed sagas.
- **Deletion authority**: only the orchestrator role gets
  `s3:DeleteObjectVersion` (permanent wipe). Do not widen it.
- **Manifests are immutable + content-addressed**: a version id is the
  sha256 over sorted (path, hash) pairs — identical data ⇒ identical id.
  Golden datasets require `signed_off_by`. Manifests hold no personal data
  and are exempt from tenant wipeout.
- **Tags**: five `app:*` tags come from provider `default_tags`
  (`iac/main.tf`) — never set them per resource.
- **Secrets**: `API_TOKEN` lives at `/projects/data-versioning/API_TOKEN`
  (SSM SecureString, `ignore_changes = [value]`); set values manually per
  `iac/README.md`. Never move it to plain env/tfvars.
- **Never call `slog.Info`/etc. at package level without a configured
  default logger.** `main.go` calls `slog.SetDefault(...)` with the JSON
  handler + base attrs specifically because `storage/tiers.go`'s
  `tier_purged` event uses the package-level logger — this was a real bug
  (see `.plan/standardized-logging.md` item 1; regression test:
  `storage/tiers_test.go` `TestTierPurgedIsStructuredJSON`). If you add
  another package-level `slog.*` call anywhere, it inherits this same
  contract — don't introduce an injected-but-unconfigured logger instead.

## Structured logging (canonical envelope)

All orchestrator logging is single-line JSON: `time`, `level`, `msg` (a
**stable snake_case event name**, not prose), `service=wipeout-orchestrator`,
`env`, plus whichever of `tenant_id`, `failure_mode`, `saga_id`, `step`,
`attempts` apply. Events: `wipeout_accepted`, `saga_completed`,
`saga_halted` (`failure_mode="step:<name>"` via `Saga.FailingStep`),
`tier_purged`, `resume_sweep`, `auth_rejected` (never logs the token).
Event names + field keys are a compatibility contract — the four saved
Logs Insights queries (`iac/queries.tf`) match on them. Full design:
`.plan/standardized-logging.md`.

## Workflow

- PRs run gofmt/vet/tests, ruff/unittest, `terraform validate`, and post a
  plan comment; merge to `main` applies and deploys (OIDC).
- `.claude/skills/` holds guides for the five most common changes (new
  purge tier, dataset versioning, lifecycle tuning, token rotation,
  debugging a stuck saga).
- Specs in `docs/sdd/specs/` are spec-anchored: behavior changes start by
  updating the matching `SPEC-*` requirement and its Anchors table.
