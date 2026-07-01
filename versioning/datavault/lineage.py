"""Lineage validation for dataset version chains."""

from __future__ import annotations

from datavault.manifest import manifest_version


class LineageError(Exception):
    """A manifest chain violates provenance guarantees."""


def validate_chain(manifests: list[dict]) -> list[str]:
    """Validate a dataset's manifest history. Returns versions in order.

    Guarantees checked:
    - every version id matches its file content (no tampered manifests)
    - every parent reference resolves within the chain (no broken lineage)
    - the parent graph is acyclic with a single root
    - golden datasets carry a sign-off (provenance accountability)
    """
    if not manifests:
        raise LineageError("empty manifest chain")

    by_version: dict[str, dict] = {}
    for m in manifests:
        expected = manifest_version(m["files"])
        if m["version"] != expected:
            raise LineageError(
                f"version {m['version']} does not match content hash {expected} — manifest tampered?"
            )
        if m["version"] in by_version:
            raise LineageError(f"duplicate version {m['version']}")
        if m.get("golden") and not m.get("signed_off_by"):
            raise LineageError(f"golden version {m['version']} lacks signed_off_by")
        by_version[m["version"]] = m

    roots = [m for m in manifests if m.get("parent") is None]
    if len(roots) != 1:
        raise LineageError(f"expected exactly one root version, found {len(roots)}")

    for m in manifests:
        parent = m.get("parent")
        if parent is not None and parent not in by_version:
            raise LineageError(
                f"version {m['version']} references unknown parent {parent}"
            )

    # Walk each version to the root; a cycle would exceed the chain length.
    ordered: list[str] = []
    for m in manifests:
        seen: set[str] = set()
        cur: dict | None = m
        while cur is not None:
            if cur["version"] in seen:
                raise LineageError(f"lineage cycle detected at {cur['version']}")
            seen.add(cur["version"])
            parent = cur.get("parent")
            cur = by_version[parent] if parent else None
        ordered.append(m["version"])
    return ordered
