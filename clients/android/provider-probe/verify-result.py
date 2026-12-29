"""Validate fixed synthetic instrumentation result; never print raw output."""
import pathlib
import re
import sys

PROVIDER = "com.google.android.webview"
VERSION = r"[0-9]{1,6}(?:\.[0-9]{1,6}){3}"
FAILURES = {"unavailable", "unexpected-provider", "profile-identity-mismatch", "probe-failed"}


def verify(provider_dump, instrument):
    versions = re.findall(r"Current WebView package \(name, version\): \(com\.google\.android\.webview, (" + VERSION + r")\)", provider_dump)
    if len(versions) != 1: raise ValueError("unexpected-current-provider")
    fields = {}
    for key, value in re.findall(r"^INSTRUMENTATION_RESULT: ([a-z_]+)=([^\r\n]+)$",instrument,re.M):
        if key in fields: raise ValueError("duplicate-result")
        fields[key] = value
    status=fields.get("phara_probe")
    if status == "multi-profile-unsupported":
        if fields.get("provider") != PROVIDER or fields.get("version") != versions[0]: raise ValueError("provider-identity-mismatch")
        if re.findall(r"^INSTRUMENTATION_CODE: (-?\d+)\s*$",instrument,re.M) != ["0"]: raise ValueError("instrumentation-failed")
        raise ValueError("multi-profile-unsupported: " + PROVIDER + " " + versions[0])
    if status in FAILURES: raise ValueError(status)
    if status != "multi-profile-supported": raise ValueError("missing-capability-result")
    if fields.get("provider") != PROVIDER or fields.get("version") != versions[0]: raise ValueError("provider-identity-mismatch")
    if re.findall(r"^INSTRUMENTATION_CODE: (-?\d+)\s*$",instrument,re.M) != ["-1"]: raise ValueError("instrumentation-failed")
    return versions[0]


def read_bounded(path):
    with pathlib.Path(path).open("rb") as f: data=f.read(65537)
    if len(data)>65536: raise ValueError("oversized-output")
    return data.decode("utf-8",errors="strict").replace("\r\n","\n")


if __name__ == "__main__":
    try:
        if len(sys.argv)!=3: raise ValueError("invalid-arguments")
        version=verify(read_bounded(sys.argv[1]),read_bounded(sys.argv[2]))
    except (OSError, UnicodeError): sys.exit("Provider probe rejected: invalid-output")
    except ValueError as exc: sys.exit("Provider probe rejected: "+str(exc))
    print("Official current provider:",PROVIDER,version)
