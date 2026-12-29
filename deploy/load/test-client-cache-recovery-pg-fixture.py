"""Local actual crypto and guard tests; no PG or hosted bypass."""
import importlib.util
import os
import shutil
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

MODULE = Path(__file__).with_name("client-cache-recovery-pg-fixture.py")
spec = importlib.util.spec_from_file_location("recovery_pg_fixture", MODULE)
pg = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = pg
spec.loader.exec_module(pg)
anchor = pg.anchor


class TestRecoveryPGGuard(unittest.TestCase):
    def test_nonhosted_refused_before_any_docker(self):
        with patch.dict(os.environ, {"GITHUB_ACTIONS": "false"}), patch.object(pg, "run") as call:
            with self.assertRaises(anchor.Refused):
                pg.PG("a" * 64, "phara-cache-proof-" + "b" * 24)
            call.assert_not_called()

    def test_witness_and_echo_gate_actual_synthetic_cipher(self):
        node = shutil.which("node") or shutil.which("node.exe")
        self.assertIsNotNone(node, "real local Node required")
        original_run = pg.run

        def local_command(args, **kw):
            self.assertEqual(args[0], "node")
            return original_run([node, *args[1:]], **kw)
        with tempfile.TemporaryDirectory(prefix="phara-recovery-fixture-") as directory, patch.object(pg, "run", side_effect=local_command):
            root = Path(directory)
            with anchor.LockedFixture(root, genesis=True) as lock:
                initial = lock.bootstrap(anchor.fresh(), anchor.fresh())
                initial = lock.activate(initial, anchor.echoes(initial))
            cipher = pg.CipherProbe(root)
            record = cipher.seal(initial)
            self.assertFalse(cipher.open(initial, record, lambda: None, lambda: anchor.echoes(initial)))
            self.assertEqual(cipher.decrypt_count, 0)
            self.assertTrue(cipher.open(initial, record, lambda: initial, lambda: anchor.echoes(initial)))
            self.assertEqual(cipher.decrypt_count, 1)
            with anchor.LockedFixture(root) as lock:
                latest = lock.begin(initial)
                latest = lock.activate(latest, anchor.echoes(latest))
            fresh_record = cipher.seal(latest)
            self.assertFalse(cipher.open(latest, fresh_record, lambda: initial, lambda: anchor.echoes(latest)))
            self.assertFalse(cipher.open(latest, fresh_record, lambda: latest, lambda: anchor.echoes(initial)))
            self.assertFalse(cipher.open(initial, record, lambda: latest, lambda: anchor.echoes(latest)))
            self.assertEqual(cipher.decrypt_count, 1)
            self.assertTrue(cipher.open(latest, fresh_record, lambda: latest, lambda: anchor.echoes(latest)))
            calls = 0

            def changing_witness():
                nonlocal calls
                calls += 1
                return latest if calls <= 2 else None
            self.assertFalse(cipher.open(latest, fresh_record, changing_witness, lambda: anchor.echoes(latest)))
            self.assertEqual(cipher.decrypt_count, 3)


if __name__ == "__main__":
    unittest.main(verbosity=2)
