"""datavault — programmatic data-versioning metadata for ML datasets.

Mimics the DVC/LakeFS commit model: a dataset version is a content-addressed
manifest (sha256 over its file hashes) linked to its parent, giving every
evaluation set and golden dataset a verifiable lineage chain.
"""

from datavault.lineage import LineageError, validate_chain
from datavault.manifest import build_manifest, manifest_version

__all__ = ["build_manifest", "manifest_version", "validate_chain", "LineageError"]
