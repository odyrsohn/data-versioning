---
name: version-dataset
description: Create, inspect, and verify content-addressed dataset versions with the datavault CLI. Use when snapshotting an eval set, promoting a golden dataset, or auditing lineage.
---

# Version a dataset with datavault

Spec anchor: `docs/sdd/specs/SPEC-001-dataset-versioning.md`.

## Commands

```bash
cd versioning   # or anywhere with datavault on PYTHONPATH

# snapshot a directory as a new version (parent = current head)
python3 -m datavault.cli commit <dataset> <path/to/dataset-dir>

# promote a golden dataset — sign-off is REQUIRED or verify fails
python3 -m datavault.cli commit <dataset> <dir> --golden --signed-off-by ml-lead@corp

# history (newest → root)
python3 -m datavault.cli log <dataset>

# full lineage integrity check
python3 -m datavault.cli verify <dataset>
```

`--store <root>` points at the repo root holding `.datavault/` (default `.`).

## Semantics you can rely on

- Version id = sha256 over sorted (path, sha256) pairs → identical data
  yields the identical id; committing unchanged data is a no-op ("no
  changes" message, no new manifest).
- `verify` fails on: tampered manifests (id ≠ content hash), unknown
  parents, multiple roots, cycles, golden versions without sign-off.
- Manifests are plain JSON under `.datavault/<dataset>/<version>.json`;
  never edit them by hand — that is exactly what `verify` detects.

## Extending

- New manifest fields: add in `versioning/datavault/manifest.py`
  `build_manifest`; they are NOT part of the version hash unless you add
  them to `manifest_version` (spec change — REQ-VER-1).
- New lineage rule: `versioning/datavault/lineage.py` `validate_chain`,
  with a test per rule in `versioning/tests/test_datavault.py`.

## Verify

```bash
cd versioning && python3 -m unittest discover -s tests && ruff check .
```
