import io
import json
import logging
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from datavault import obslog


class TestJsonFormatter(unittest.TestCase):
    def setUp(self):
        self.buf = io.StringIO()
        self.handler = logging.StreamHandler(self.buf)
        self.handler.setFormatter(obslog.JsonFormatter("datavault-sync"))
        self.logger = logging.getLogger("test-datavault-obslog")
        self.logger.handlers = [self.handler]
        self.logger.setLevel(logging.DEBUG)
        self.logger.propagate = False

    def line(self) -> dict:
        return json.loads(self.buf.getvalue().strip().splitlines()[-1])

    def test_envelope_base_fields(self):
        obslog.log_event(self.logger, "manifest_synced", tenant_id="acme")
        rec = self.line()
        self.assertEqual(rec["msg"], "manifest_synced")
        self.assertEqual(rec["service"], "datavault-sync")
        self.assertEqual(rec["tenant_id"], "acme")
        self.assertIn("time", rec)
        self.assertIn("level", rec)

    def test_level_override(self):
        obslog.log_event(
            self.logger,
            "manifest_sync_failed",
            level=logging.ERROR,
            failure_mode="s3_io",
        )
        rec = self.line()
        self.assertEqual(rec["level"], "ERROR")
        self.assertEqual(rec["failure_mode"], "s3_io")


if __name__ == "__main__":
    unittest.main()
