import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from datavault import LineageError, build_manifest, validate_chain
from datavault.cli import main as cli_main


def make_dataset(root: Path, files: dict[str, str]) -> Path:
    ds = root / "dataset"
    for name, content in files.items():
        p = ds / name
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content)
    return ds


class TestManifest(unittest.TestCase):
    def test_version_is_content_addressed(self):
        with tempfile.TemporaryDirectory() as tmp:
            ds = make_dataset(Path(tmp), {"a.csv": "1,2", "sub/b.csv": "3,4"})
            m1 = build_manifest(ds, "evalset")
            m2 = build_manifest(ds, "evalset")
            self.assertEqual(m1["version"], m2["version"])
            self.assertEqual(m1["file_count"], 2)

    def test_version_changes_with_content(self):
        with tempfile.TemporaryDirectory() as tmp:
            ds = make_dataset(Path(tmp), {"a.csv": "1,2"})
            v1 = build_manifest(ds, "evalset")["version"]
            (ds / "a.csv").write_text("changed")
            v2 = build_manifest(ds, "evalset")["version"]
            self.assertNotEqual(v1, v2)

    def test_empty_dataset_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            empty = Path(tmp) / "empty"
            empty.mkdir()
            with self.assertRaises(ValueError):
                build_manifest(empty, "evalset")


class TestLineage(unittest.TestCase):
    def chain(self, tmp: Path) -> list[dict]:
        ds = make_dataset(tmp, {"a.csv": "v1"})
        m1 = build_manifest(ds, "evalset")
        (ds / "a.csv").write_text("v2")
        m2 = build_manifest(ds, "evalset", parent=m1["version"])
        return [m1, m2]

    def test_valid_chain(self):
        with tempfile.TemporaryDirectory() as tmp:
            chain = self.chain(Path(tmp))
            self.assertEqual(len(validate_chain(chain)), 2)

    def test_tampered_manifest_detected(self):
        with tempfile.TemporaryDirectory() as tmp:
            chain = self.chain(Path(tmp))
            chain[1]["files"][0]["sha256"] = "0" * 64
            with self.assertRaisesRegex(LineageError, "tampered"):
                validate_chain(chain)

    def test_unknown_parent_detected(self):
        with tempfile.TemporaryDirectory() as tmp:
            chain = self.chain(Path(tmp))
            chain[1]["parent"] = "deadbeef00000000"
            with self.assertRaisesRegex(LineageError, "unknown parent"):
                validate_chain(chain)

    def test_golden_requires_signoff(self):
        with tempfile.TemporaryDirectory() as tmp:
            ds = make_dataset(Path(tmp), {"a.csv": "gold"})
            m = build_manifest(ds, "golden-set", golden=True)
            with self.assertRaisesRegex(LineageError, "signed_off_by"):
                validate_chain([m])
            m["signed_off_by"] = "ml-lead@corp"
            self.assertEqual(len(validate_chain([m])), 1)


class TestCLI(unittest.TestCase):
    def test_commit_log_verify_roundtrip(self):
        with tempfile.TemporaryDirectory() as tmp:
            ds = make_dataset(Path(tmp), {"a.csv": "v1"})
            store = ["--store", tmp]

            self.assertEqual(cli_main([*store, "commit", "evalset", str(ds)]), 0)
            (ds / "a.csv").write_text("v2")
            self.assertEqual(cli_main([*store, "commit", "evalset", str(ds)]), 0)
            # Unchanged data: no new version.
            self.assertEqual(cli_main([*store, "commit", "evalset", str(ds)]), 0)

            manifests = list((Path(tmp) / ".datavault" / "evalset").glob("*.json"))
            self.assertEqual(len(manifests), 2)
            self.assertEqual(cli_main([*store, "log", "evalset"]), 0)
            self.assertEqual(cli_main([*store, "verify", "evalset"]), 0)

    def test_verify_fails_on_corruption(self):
        with tempfile.TemporaryDirectory() as tmp:
            ds = make_dataset(Path(tmp), {"a.csv": "v1"})
            cli_main(["--store", tmp, "commit", "evalset", str(ds)])
            victim = next((Path(tmp) / ".datavault" / "evalset").glob("*.json"))
            data = json.loads(victim.read_text())
            data["files"][0]["sha256"] = "0" * 64
            victim.write_text(json.dumps(data))
            self.assertEqual(cli_main(["--store", tmp, "verify", "evalset"]), 1)


if __name__ == "__main__":
    unittest.main()
