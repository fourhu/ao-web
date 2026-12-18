import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


ROOT = Path(__file__).resolve().parent
CHECKER = ROOT / "refuse-mobile-pairings.py"


class MobilePairingGuardTest(unittest.TestCase):
    def check(self, files):
        with tempfile.TemporaryDirectory() as td:
            data = Path(td)
            mobile = data / "mobile"
            before = {}
            for name, payload in (files or {}).items():
                mobile.mkdir(parents=True, exist_ok=True)
                (mobile / name).write_text(json.dumps(payload), encoding="utf-8")
            for path in mobile.glob("*") if mobile.exists() else []:
                before[path.name] = path.read_bytes()
            result = subprocess.run([sys.executable, str(CHECKER), str(data)], capture_output=True, text=True)
            self.assertEqual({p.name: p.read_bytes() for p in mobile.glob("*")} if mobile.exists() else {}, before)
            return result

    def test_missing_and_empty_registry_allow(self):
        self.assertEqual(self.check(None).returncode, 0)
        self.assertEqual(self.check({"push-devices.json": {"devices": []}}).returncode, 0)

    def test_paired_device_refuses_without_printing_token(self):
        result = self.check({"push-devices.json": {"devices": [{"installId": "fixture-install", "token": "ExpoPushToken[synthetic]"}]}})
        self.assertEqual(result.returncode, 1)
        self.assertNotIn("ExpoPushToken", result.stderr)
        self.assertIn("separate AO_DATA_DIR", result.stderr)

    def test_malformed_registry_refuses(self):
        result = self.check({"access-devices.json": {"devices": [{"id": "device-fixture", "tokenHash": "synthetic-hash"}]}})
        self.assertEqual(result.returncode, 1)

    def test_active_tunnel_config_refuses_without_printing_credentials(self):
        result = self.check({"config.json": {"enabled": True, "password": "synthetic-password", "accountToken": "synthetic-token"}})
        self.assertEqual(result.returncode, 1)
        self.assertNotIn("synthetic", result.stderr)

    def test_secure_pairing_or_pending_cleanup_refuses(self):
        for field in ("securePairing", "serveCleanupPending", "useTailscale"):
            with self.subTest(field=field):
                self.assertEqual(self.check({"config.json": {field: True}}).returncode, 1)
        self.assertEqual(self.check({"config.json": {"servePort": 3011}}).returncode, 1)

    def test_malformed_registry_refuses(self):
        result = self.check({"push-devices.json": {"devices": "unknown"}})
        self.assertEqual(result.returncode, 1)


if __name__ == "__main__":
    unittest.main()
