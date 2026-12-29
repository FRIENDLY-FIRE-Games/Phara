import pathlib
import tempfile
import unittest
import warnings
import zipfile
import subprocess
from unittest.mock import patch

from client_cache_manifest import APP, TEST, RUNNER, MAX_BINARY, InvalidManifest, check_xml, check_apk_entry, verify

NS = 'xmlns:android="http://schemas.android.com/apk/res/android"'


def manifest(package, children):
    return f'<?xml version="1.0" encoding="utf-8"?><manifest {NS} package="{package}">{children}</manifest>'.encode()


def instr(name=RUNNER, target=APP, extra=""):
    return f'<instrumentation android:name="{name}" android:targetPackage="{target}" {extra}/>'


class FixtureManifestTest(unittest.TestCase):
    def reject(self, raw, role, code):
        with self.assertRaisesRegex(InvalidManifest, "^" + code + "$"):
            check_xml(raw, role)

    def test_exact_package_and_target(self):
        check_xml(manifest(APP, '<application android:debuggable="true"/>'), "app")
        check_xml(manifest(TEST, '<application/>' + instr()), "test")

    def test_real_package_and_lookalike_rejected(self):
        app = '<application android:debuggable="true"/>'
        self.reject(manifest("games.friendlyfire.phara", app), "app", "app-package")
        self.reject(manifest(APP + ".other", app), "app", "app-package")
        self.reject(manifest("games.friendlyfire.phara.test", instr()), "test", "test-package")
        self.reject(manifest(APP, '<application/>'), "app", "app-not-debug-fixture")

    def test_no_instrumentation_or_spoofed_label(self):
        self.reject(manifest(APP, '<application android:debuggable="true"/>' + instr()), "app", "app-unexpected-instrumentation")
        self.reject(manifest(TEST, f'<application android:label="{RUNNER}"/>'), "test", "test-instrumentation-count")
        self.reject(manifest(TEST, '<application>' + instr() + '</application>'), "test", "test-instrumentation-count")
        self.reject(manifest(TEST, instr() + instr()), "test", "test-instrumentation-count")
        self.reject(manifest(TEST, instr() + '<x:instrumentation xmlns:x="urn:wrong"/>'), "test", "test-instrumentation-count")

    def test_runner_target_and_namespace_exact(self):
        self.reject(manifest(TEST, instr(name=".AndroidCacheFixtureRunner")), "test", "test-instrumentation-runner")
        self.reject(manifest(TEST, instr(name=RUNNER + "2")), "test", "test-instrumentation-runner")
        self.reject(manifest(TEST, instr(target="games.friendlyfire.phara")), "test", "test-instrumentation-target")
        self.reject(manifest(TEST, f'<instrumentation name="{RUNNER}" android:targetPackage="{APP}"/>'), "test", "test-instrumentation-runner")
        self.reject(manifest(TEST, instr(extra='android:targetProcesses="*"')), "test", "test-instrumentation-target-processes")

    def test_malformed_xml_and_dtd(self):
        self.reject(b"<manifest", "test", "test-xml-parse")
        self.reject(b"<!DOCTYPE manifest><manifest/>", "test", "test-xml-forbidden-declaration")
        self.reject(b"<notmanifest/>", "test", "test-manifest-root")
        self.reject(b"", "app", "app-xml-size")

    def test_exact_official_analyzer_arguments_and_fail_closed_exit(self):
        with tempfile.TemporaryDirectory(prefix="phara-cache-manifest-fixture-") as temp:
            apk = pathlib.Path(temp) / "fixture.apk"
            tool = pathlib.Path(temp) / "apkanalyzer"
            with zipfile.ZipFile(apk, "w") as z:
                z.writestr("AndroidManifest.xml", b"synthetic")
            good = manifest(APP, '<application android:debuggable="true"/>')
            with patch("client_cache_manifest.subprocess.run", return_value=subprocess.CompletedProcess([], 0, stdout=good)) as run:
                verify(tool, apk, "app")
                run.assert_called_once_with([str(tool), "manifest", "print", str(apk)], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=30, check=False)
            with patch("client_cache_manifest.subprocess.run", return_value=subprocess.CompletedProcess([], 9, stdout=good)):
                with self.assertRaisesRegex(InvalidManifest, "^app-analyzer-failed$"):
                    verify(tool, apk, "app")
            with patch("client_cache_manifest.subprocess.run", side_effect=subprocess.TimeoutExpired([], 30)):
                with self.assertRaisesRegex(InvalidManifest, "^app-analyzer-unavailable$"):
                    verify(tool, apk, "app")

    def test_binary_manifest_entry_bounds_no_duplicates(self):
        with tempfile.TemporaryDirectory(prefix="phara-cache-manifest-fixture-") as temp:
            apk = pathlib.Path(temp) / "fixture.apk"
            with zipfile.ZipFile(apk, "w") as z:
                z.writestr("AndroidManifest.xml", b"synthetic")
            check_apk_entry(apk, "app")
            with zipfile.ZipFile(apk, "a") as z:
                with warnings.catch_warnings():
                    warnings.simplefilter("ignore", UserWarning)
                    z.writestr("AndroidManifest.xml", b"duplicate")
            with self.assertRaisesRegex(InvalidManifest, "^app-apk-manifest-entry$"):
                check_apk_entry(apk, "app")
            with zipfile.ZipFile(apk, "w") as z:
                z.writestr("AndroidManifest.xml", b"x" * (MAX_BINARY + 1))
            with self.assertRaisesRegex(InvalidManifest, "^app-apk-manifest-size$"):
                check_apk_entry(apk, "app")


if __name__ == "__main__":
    unittest.main()