# SPEC-001 — Content-addressed dataset versioning & lineage

| | |
|---|---|
| Status | Active |
| Owner | mlops-platform |
| Anchors verified | branch `feature/sdd-and-skills` |

## Context

Model evaluation sets and golden datasets need verifiable provenance:
which data produced which eval numbers, who signed off, and proof nothing
was tampered with after the fact.

## Goals / Non-goals

- Goals: deterministic content-addressed versions, tamper-evident lineage,
  accountable golden datasets, stdlib-only tooling.
- Non-goals: data storage itself (manifests only), diff/merge tooling,
  remote locking.

## Requirements

- **REQ-VER-1** A version id is the sha256 (16 hex chars) over the sorted
  (path, sha256) pairs of the dataset's files — identical data always
  yields the identical id, regardless of scan order or timestamps.
- **REQ-VER-2** `commit` snapshots a directory into a manifest
  (`schema: datavault/v1`) linking `parent` to the current head; committing
  unchanged data creates no new version.
- **REQ-VER-3** Empty dataset directories are rejected.
- **REQ-VER-4** `verify` validates the full chain and fails on: version id
  ≠ recomputed content hash (tamper), duplicate versions, unknown parent,
  ≠ 1 root, lineage cycles.
- **REQ-VER-5** A `golden: true` manifest without `signed_off_by` fails
  verification (provenance accountability).
- **REQ-VER-6** Manifests are immutable JSON files under
  `.datavault/<dataset>/<version>.json`; `log` walks head → root, where
  head = the version no other manifest references as parent.

## Anchors

| Req | Implementation | Tests |
|---|---|---|
| REQ-VER-1 | `versioning/datavault/manifest.py` `manifest_version` | `tests/test_datavault.py` `test_version_is_content_addressed`, `test_version_changes_with_content` |
| REQ-VER-2 | `manifest.py` `build_manifest`; `cli.py` `cmd_commit` head/no-change logic | `TestCLI.test_commit_log_verify_roundtrip` |
| REQ-VER-3 | `build_manifest` empty guard | `test_empty_dataset_rejected` |
| REQ-VER-4 | `datavault/lineage.py` `validate_chain` | `TestLineage.*`, `TestCLI.test_verify_fails_on_corruption` |
| REQ-VER-5 | `validate_chain` golden check | `test_golden_requires_signoff` |
| REQ-VER-6 | `cli.py` `_load_all`, `_head`, `cmd_log` | `TestCLI.test_commit_log_verify_roundtrip` |

## Verification

```bash
cd versioning && python3 -m unittest discover -s tests && ruff check .
```

## Open questions

- Should `manifest_version` incorporate schema version to force re-hash on
  format changes?
