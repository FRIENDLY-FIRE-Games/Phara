"""Validate the signed synthetic cache APK manifests before touching KVM/adb.
Use official SDK apkanalyzer's XML output, not aapt badging's optional summary.
No device access, no raw manifest/path output, no third-party dependency.
"""
import pathlib
import subprocess
import sys
import xml.etree.ElementTree as ET
import zipfile

APP = "games.friendlyfire.phara.cachefixture"
TEST = APP + ".test"
RUNNER = "games.friendlyfire.phara.AndroidCacheFixtureRunner"
ANDROID = "{http://schemas.android.com/apk/res/android}"
MAX_BINARY = 256 * 1024
MAX_XML = 512 * 1024


class InvalidManifest(ValueError):
    """Only a fixed diagnostic code, never manifest contents or a path."""


def require(condition, code):
    if not condition:
        raise InvalidManifest(code)


def check_xml(raw, role):
    require(role in ("app", "test"), "unknown-fixture-role")
    require(isinstance(raw, bytes) and 0 < len(raw) <= MAX_XML, role + "-xml-size")
    # apkanalyzer emits XML, not an external DTD or entity-bearing document.
    upper = raw.upper()
    require(b"<!DOCTYPE" not in upper and b"<!ENTITY" not in upper and b"\x00" not in raw, role + "-xml-forbidden-declaration")
    try:
        root = ET.fromstring(raw)
    except (ET.ParseError, ValueError):
        raise InvalidManifest(role + "-xml-parse") from None
    require(root.tag == "manifest", role + "-manifest-root")
    require(root.get("package") == (APP if role == "app" else TEST), role + "-package")
    # Only one direct instrumentation with exact namespaced attributes; a
    # label, nested element, similar name or additional instrument is not proof.
    instruments = [node for node in root.iter() if isinstance(node.tag, str) and node.tag.rsplit("}", 1)[-1] == "instrumentation"]
    if role == "app":
        require(not instruments, "app-unexpected-instrumentation")
        applications = root.findall("application")
        require(len(applications) == 1 and applications[0].get(ANDROID + "debuggable") == "true", "app-not-debug-fixture")
    else:
        require(len(instruments) == 1 and root.findall("instrumentation") == instruments, "test-instrumentation-count")
        instrument = instruments[0]
        require(instrument.get(ANDROID + "name") == RUNNER, "test-instrumentation-runner")
        require(instrument.get(ANDROID + "targetPackage") == APP, "test-instrumentation-target")
        require(ANDROID + "targetProcesses" not in instrument.attrib, "test-instrumentation-target-processes")


def check_apk_entry(apk, role):
    require(apk.is_file() and not apk.is_symlink(), role + "-apk-file")
    try:
        with zipfile.ZipFile(apk) as archive:
            entries = [item for item in archive.infolist() if item.filename.lower() == "androidmanifest.xml"]
            require(len(entries) == 1 and entries[0].filename == "AndroidManifest.xml" and not entries[0].is_dir(), role + "-apk-manifest-entry")
            require(0 < entries[0].file_size <= MAX_BINARY, role + "-apk-manifest-size")
    except (OSError, zipfile.BadZipFile, RuntimeError):
        raise InvalidManifest(role + "-apk-unreadable") from None


def verify(apkanalyzer, apk, role):
    check_apk_entry(apk, role)
    try:
        result = subprocess.run([str(apkanalyzer), "manifest", "print", str(apk)], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=30, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise InvalidManifest(role + "-analyzer-unavailable") from None
    require(result.returncode == 0, role + "-analyzer-failed")
    check_xml(result.stdout, role)
    print("PASS exact " + role + " fixture APK manifest", flush=True)


def main(argv):
    try:
        require(len(argv) == 3, "fixture-manifest-arguments")
        tool, app, test = map(pathlib.Path, argv)
        require(tool.is_file(), "sdk-apkanalyzer-unavailable")
        verify(tool, app, "app")
        verify(tool, test, "test")
    except InvalidManifest as exc:
        print("Android cache fixture manifest rejected: " + str(exc), file=sys.stderr, flush=True)
        return 1
    except Exception:
        print("Android cache fixture manifest rejected: unexpected-parser-failure", file=sys.stderr, flush=True)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))