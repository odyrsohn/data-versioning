"""datavault CLI: commit, log and verify dataset versions.

Manifests live under <repo>/.datavault/<dataset>/<version>.json — the local
metadata store that the sync job mirrors to the S3 metadata prefix.
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

from datavault.lineage import LineageError, validate_chain
from datavault.manifest import build_manifest

STORE = ".datavault"


def _dataset_dir(store_root: Path, dataset: str) -> Path:
    return store_root / STORE / dataset


def _load_all(store_root: Path, dataset: str) -> list[dict]:
    d = _dataset_dir(store_root, dataset)
    if not d.is_dir():
        return []
    return [json.loads(p.read_text()) for p in sorted(d.glob("*.json"))]


def _head(manifests: list[dict]) -> dict | None:
    """Newest manifest: the one no other manifest references as parent."""
    referenced = {m.get("parent") for m in manifests}
    heads = [m for m in manifests if m["version"] not in referenced]
    return max(heads, key=lambda m: m["created_at"]) if heads else None


def cmd_commit(args: argparse.Namespace) -> int:
    store_root = Path(args.store)
    existing = _load_all(store_root, args.dataset)
    head = _head(existing)

    manifest = build_manifest(
        args.path,
        args.dataset,
        parent=head["version"] if head else None,
        golden=args.golden,
        signed_off_by=args.signed_off_by,
    )
    if head and head["version"] == manifest["version"]:
        print(f"no changes: dataset already at version {head['version']}")
        return 0

    out = _dataset_dir(store_root, args.dataset)
    out.mkdir(parents=True, exist_ok=True)
    (out / f"{manifest['version']}.json").write_text(json.dumps(manifest, indent=2))
    print(
        f"committed {args.dataset}@{manifest['version']} ({manifest['file_count']} files)"
    )
    return 0


def cmd_log(args: argparse.Namespace) -> int:
    manifests = _load_all(Path(args.store), args.dataset)
    if not manifests:
        print(f"no versions for dataset {args.dataset}", file=sys.stderr)
        return 1
    by_version = {m["version"]: m for m in manifests}
    cur = _head(manifests)
    while cur:
        flag = " [golden]" if cur.get("golden") else ""
        print(f"{cur['version']}  {cur['created_at']}  files={cur['file_count']}{flag}")
        cur = by_version.get(cur.get("parent") or "")
    return 0


def cmd_verify(args: argparse.Namespace) -> int:
    manifests = _load_all(Path(args.store), args.dataset)
    try:
        ordered = validate_chain(manifests)
    except LineageError as exc:
        print(f"FAIL: {exc}", file=sys.stderr)
        return 1
    print(f"OK: {len(ordered)} version(s), lineage intact")
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="datavault", description=__doc__)
    parser.add_argument("--store", default=".", help="repo root holding .datavault/")
    sub = parser.add_subparsers(dest="command", required=True)

    p_commit = sub.add_parser(
        "commit", help="snapshot a dataset directory as a new version"
    )
    p_commit.add_argument("dataset")
    p_commit.add_argument("path", help="dataset directory to snapshot")
    p_commit.add_argument("--golden", action="store_true")
    p_commit.add_argument("--signed-off-by")
    p_commit.set_defaults(func=cmd_commit)

    p_log = sub.add_parser("log", help="show version history")
    p_log.add_argument("dataset")
    p_log.set_defaults(func=cmd_log)

    p_verify = sub.add_parser("verify", help="validate the full lineage chain")
    p_verify.add_argument("dataset")
    p_verify.set_defaults(func=cmd_verify)

    args = parser.parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    sys.exit(main())
