"""Dataset manifest generation (content-addressed versions)."""

from __future__ import annotations

import hashlib
import json
from datetime import datetime, timezone
from pathlib import Path

CHUNK = 1 << 20


def file_sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        while chunk := fh.read(CHUNK):
            h.update(chunk)
    return h.hexdigest()


def manifest_version(files: list[dict]) -> str:
    """Content-addressed version: sha256 over the sorted (path, hash) pairs.

    Identical data always yields the identical version id, regardless of
    scan order or timestamps — the property lineage validation relies on.
    """
    canonical = json.dumps(
        sorted((f["path"], f["sha256"]) for f in files),
        separators=(",", ":"),
    )
    return hashlib.sha256(canonical.encode()).hexdigest()[:16]


def build_manifest(
    dataset_dir: str | Path,
    dataset: str,
    parent: str | None = None,
    golden: bool = False,
    signed_off_by: str | None = None,
) -> dict:
    """Scan a dataset directory into a version manifest."""
    root = Path(dataset_dir)
    if not root.is_dir():
        raise FileNotFoundError(f"dataset directory not found: {root}")

    files = sorted(
        (
            {
                "path": str(p.relative_to(root)),
                "size": p.stat().st_size,
                "sha256": file_sha256(p),
            }
            for p in root.rglob("*")
            if p.is_file()
        ),
        key=lambda f: f["path"],
    )
    if not files:
        raise ValueError(f"dataset directory is empty: {root}")

    return {
        "schema": "datavault/v1",
        "dataset": dataset,
        "version": manifest_version(files),
        "parent": parent,
        "golden": golden,
        "signed_off_by": signed_off_by,
        "created_at": datetime.now(timezone.utc).isoformat(),
        "file_count": len(files),
        "total_bytes": sum(f["size"] for f in files),
        "files": files,
    }
