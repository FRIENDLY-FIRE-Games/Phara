"""Fail closed on unexpected fixture/ordinary APK manifest or fixture code."""
import os
import pathlib
import subprocess
import sys
import xml.etree.ElementTree as ET
import zipfile

NS = "{http://schemas.android.com/apk/res/android}"
FIXTURE = "games.friendlyfire.phara.coldpackagedfixture"
NORMAL = "games.friendlyfire.phara"
CLASS = NORMAL + ".ColdPackagedFixture"


def check(tool, apk, mode):
    assert pathlib.Path(apk).is_file()
    def run(*args):
        return subprocess.check_output([tool, *args, apk], timeout=120).decode()
    root = ET.fromstring(run("manifest", "print"))
    assert root.tag == "manifest"
    app, = root.findall("application")
    with zipfile.ZipFile(apk) as archive:
        assets = [n for n in archive.namelist() if "cold-fixture" in n.lower()]
    classes = run("dex", "packages", "--defined-only")
    if mode == "fixture":
        assert root.get("package") == FIXTURE
        assert not any(n.tag.startswith("uses-permission") for n in root)
        assert app.get(NS+"allowBackup") == "false"
        assert app.get(NS+"usesCleartextTraffic") == "false"
        activity, = app.findall("activity")
        assert activity.get(NS+"name") == CLASS+"Activity" and activity.get(NS+"exported") == "false"
        assert not any(app.findall(n) for n in ("service", "provider", "receiver", "activity-alias"))
        runner, = root.findall("instrumentation")
        assert runner.get(NS+"name") == CLASS+"Runner" and runner.get(NS+"targetPackage") == FIXTURE
        assert assets == ["assets/cold-fixture.html"] and "ColdPackagedFixtureActivity" in classes and "ColdPackagedFixtureRunner" in classes
    else:
        assert mode == "ordinary" and root.get("package") == NORMAL
        assert not assets and "ColdPackagedFixture" not in classes and not root.findall("instrumentation")
    print("PASS exact "+mode+" APK isolation")


if __name__ == "__main__":
    try:
        assert len(sys.argv) == 4
        check(*sys.argv[1:])
    except Exception:
        print("APK isolation check rejected", file=sys.stderr)
        sys.exit(1)
