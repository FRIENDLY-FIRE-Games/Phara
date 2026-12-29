"""Pure diagnostics tests. Never call adb, sockets or a device."""
import importlib.util
import pathlib
import subprocess
import unittest
from unittest.mock import patch
import xml.etree.ElementTree as ET

spec = importlib.util.spec_from_file_location("rehearsal", pathlib.Path(__file__).with_name("rehearsal-device-smoke.py"))
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)


class ProbeDiagnostics(unittest.TestCase):
    def setUp(self):
        fixture.TRANSPORT.clear()
        fixture.RECORDS.clear()

    def test_exact_native_button(self):
        valid = {"package": fixture.PACKAGE, "resource-id": "android:id/button1", "class": "android.widget.Button", "enabled": "true", "clickable": "true", "text": "Проверить"}
        self.assertTrue(fixture.verify_button(ET.Element("node",valid)))
        for field in valid:
            self.assertFalse(fixture.verify_button(ET.Element("node",{**valid,field:"wrong"})),field)

    def test_reverse_actual_tcp_not_nc_status(self):
        def tcp(*args, **kwargs):
            self.assertEqual(args,("shell","printf PHARA_TCP_CHECK | toybox nc -w 2 127.0.0.1 18443"))
            fixture.TRANSPORT.append(("Alpha","tcp"))
            raise subprocess.CalledProcessError(1,"synthetic")
        with patch.object(fixture,"adb",side_effect=tcp): fixture.verify_guest_reverse("Alpha",18443)
        with patch.object(fixture,"adb",return_value="") as cmd:
            with self.assertRaisesRegex(RuntimeError,"unexpected synthetic reverse route"): fixture.verify_guest_reverse("Beta",18443)
            cmd.assert_not_called()
        with patch.object(fixture,"adb",return_value=""), patch.object(fixture.time,"monotonic",side_effect=[0,0,6]), patch.object(fixture.time,"sleep"):
            with self.assertRaisesRegex(RuntimeError,"guest TCP reverse Alpha"): fixture.verify_guest_reverse("Alpha",18443)

    def test_reverse_rejects_http(self):
        def unwanted(*args, **kwargs):
            fixture.TRANSPORT.append(("Alpha","tcp"))
            fixture.RECORDS.append(("Alpha","/api/client-info"))
        with patch.object(fixture,"adb",side_effect=unwanted):
            with self.assertRaisesRegex(RuntimeError,"unexpected HTTP"): fixture.verify_guest_reverse("Alpha",18443)

    def test_dispatch_dismissal_and_guard(self):
        with patch.object(fixture,"probe_ui_state",return_value=["confirmed"]): fixture.wait_probe_dispatch("Alpha",0)
        with patch.object(fixture,"probe_ui_state",return_value=["probe-dialog","unsupported-webview"]):
            with self.assertRaisesRegex(RuntimeError,"unsupported-webview"): fixture.wait_probe_dispatch("Alpha",0)
        fixture.TRANSPORT.append(("Alpha","tcp"))
        with patch.object(fixture,"probe_ui_state",return_value=["probe-dialog"]): fixture.wait_probe_dispatch("Alpha",0)
        with patch.object(fixture,"probe_ui_state",return_value=["probe-dialog","exact-positive-enabled"]), patch.object(fixture.time,"monotonic",side_effect=[0,0,9]), patch.object(fixture.time,"sleep"):
            with self.assertRaisesRegex(RuntimeError,"verify dialog did not dismiss"): fixture.wait_probe_dispatch("Alpha",1)
        with patch.object(fixture,"probe_ui_state",return_value=[]), patch.object(fixture.time,"monotonic",side_effect=[0,0,9]), patch.object(fixture.time,"sleep"):
            with self.assertRaisesRegex(RuntimeError,"dispatch unproven"): fixture.wait_probe_dispatch("Alpha",1)


if __name__ == "__main__": unittest.main()
