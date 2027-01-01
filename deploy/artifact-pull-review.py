#!/usr/bin/env python3
"""Dormant review helper: obtain one exact GitHub artifact, or refuse.
No deployment, Docker, credentials transport, retry, or workflow integration.
"""
import datetime
import hashlib
import http.client
import importlib.util
import json
import os
from pathlib import Path
import re
import ssl
import stat
import sys
import tempfile
import time
import urllib.parse
import zipfile

MAX = 1 << 30
CHUNK = 1 << 20
WIRE_MAX = 16384
DEADLINE = 15 * 60
HOST = re.compile(r"[a-z0-9]{3,24}\.blob\.core\.windows\.net")
ID = re.compile(r"[1-9][0-9]{0,20}")
HEX = re.compile(r"[a-f0-9]{64}")


class Refused(Exception):
    pass


def require(condition):
    if not condition:
        raise Refused("artifact pull refused")


def direct_get(host, path, headers):
    # No redirect handler, environment proxy, caller-provided CA or token logging.
    connection = http.client.HTTPSConnection(host, timeout=8, context=ssl.create_default_context(cafile="/etc/ssl/certs/ca-certificates.crt"))
    try:
        connection.request("GET", path, headers=headers)
        return connection, connection.getresponse()
    except Exception:
        connection.close()
        raise


def location_target(url, now):
    require(type(url) is str and 0 < len(url) <= 8192 and url.isascii())
    require(all(32 < ord(c) < 127 for c in url))
    parsed = urllib.parse.urlsplit(url)
    require(parsed.scheme == "https" and parsed.hostname is not None and
            HOST.fullmatch(parsed.hostname) and parsed.netloc == parsed.hostname and not parsed.fragment)
    require(parsed.path.startswith("/") and not parsed.path.startswith("//") and
            "\\" not in parsed.path and len(parsed.path.split("/")) >= 3)
    pairs = urllib.parse.parse_qsl(parsed.query, keep_blank_values=True, strict_parsing=True,
                                   max_num_fields=40)
    query = dict(pairs)
    require(len(query) == len(pairs) and query.get("sp") == "r" and query.get("sr") == "b" and
            query.get("spr") == "https" and bool(query.get("sig")))
    # Deliberately strict: any observed different provider/permission/lifetime
    # requires separate review, never a permissive redirect fallback.
    expiry = datetime.datetime.fromisoformat(query["se"].replace("Z", "+00:00"))
    require(expiry.tzinfo is not None)
    expires = expiry.timestamp()
    require(now < expires <= now + 90)
    return parsed.hostname, parsed.path + "?" + parsed.query


def issue(artifact, size, token, get=direct_get, clock=time.time):
    require(ID.fullmatch(artifact) and type(size) is int and 0 < size <= MAX and
            type(token) is str and 0 < len(token) <= 4096 and
            all(32 < ord(c) < 127 for c in token))
    conn, response = get("api.github.com",
                         "/repos/FRIENDLY-FIRE-Games/Phara/actions/artifacts/" + artifact + "/zip",
                         {"Authorization": "Bearer " + token, "Accept": "application/vnd.github+json",
                          "X-GitHub-Api-Version": "2022-11-28", "User-Agent": "phara-artifact-pull"})
    try:
        require(response.status == 302)
        headers = [value for key, value in response.getheaders() if key.lower() == "location"]
        require(len(headers) == 1)
        now = int(clock())
        location_target(headers[0], now)
        return {"artifact": artifact, "size": size, "issued": now, "url": headers[0]}
    finally:
        conn.close()


def fetch(envelope, destination, expected_sha, get=direct_get, clock=time.time, ticks=time.monotonic):
    require(type(envelope) is dict and set(envelope) == {"artifact", "size", "issued", "url"})
    size, issued = envelope["size"], envelope["issued"]
    now = clock()
    require(type(size) is int and 0 < size <= MAX and type(issued) is int and -5 <= now - issued <= 45)
    host, path = location_target(envelope["url"], now)
    deadline = ticks() + DEADLINE
    conn, response = get(host, path, {"User-Agent": "phara-artifact-pull", "Accept-Encoding": "identity"})
    try:
        require(response.status == 200 and not response.getheader("Transfer-Encoding") and
                response.getheader("Content-Encoding") in (None, "identity") and
                response.getheader("Content-Length") == str(size))
        count = 0
        digest = hashlib.sha256()
        with destination.open("xb") as out:
            while True:
                require(ticks() <= deadline)
                block = response.read1(CHUNK)
                require(ticks() <= deadline)
                if not block:
                    break
                count += len(block)
                require(count <= size)
                digest.update(block)
                out.write(block)
        require(count == size and digest.hexdigest() == expected_sha)
    finally:
        conn.close()


def unpack(archive, temporary, records, names):
    # No extractall; no archive-provided paths, permissions or symlinks.
    expected = {value: records[key] for key, value in names.items()}
    with zipfile.ZipFile(archive) as z:
        entries = z.infolist()
        require(len(entries) == len(expected) and {e.filename for e in entries} == set(expected))
        for entry in entries:
            record = expected[entry.filename]
            file_type = stat.S_IFMT(entry.external_attr >> 16)
            require(not entry.is_dir() and file_type in (0, stat.S_IFREG) and not entry.flag_bits & 1 and
                    entry.file_size == record["archiveBytes"])
            count = 0
            digest = hashlib.sha256()
            with z.open(entry) as src, (temporary / entry.filename).open("xb") as dst:
                while block := src.read(CHUNK):
                    count += len(block)
                    require(count <= record["archiveBytes"])
                    digest.update(block)
                    dst.write(block)
            require(count == record["archiveBytes"] and digest.hexdigest() == record["archiveSha256"])


def prepare(stage, source, pin, envelope, fetcher=fetch):
    stage = stage.absolute()
    st = stage.lstat()
    require(stage.resolve() == stage and stat.S_ISDIR(st.st_mode) and st.st_uid == os.geteuid() and
            stat.S_IMODE(st.st_mode) == 0o700 and HEX.fullmatch(pin))
    spec = importlib.util.spec_from_file_location("receipt_verifier", Path(__file__).with_name("verify-deploy-images.py"))
    verifier = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(verifier)
    receipt_file = verifier.regular(stage / verifier.RECEIPT, verifier.MAX_METADATA)
    raw = receipt_file.read_bytes()
    require(hashlib.sha256(raw).hexdigest() == pin)
    records = verifier.receipt_records(stage, source)
    artifact = verifier.read_json(raw)["artifact"]
    require(type(envelope) is dict and envelope.get("artifact") == artifact["id"])
    paths = [stage / name for name in verifier.ARCHIVES.values()]
    require(all(not p.exists() and not p.is_symlink() for p in paths))
    with tempfile.TemporaryDirectory(prefix=".pull.", dir=stage) as temporary:
        temporary = Path(temporary)
        archive = temporary / "artifact.zip"
        fetcher(envelope, archive, artifact["sha256"])
        unpack(archive, temporary, records, verifier.ARCHIVES)
        for path in paths:
            os.link(temporary / path.name, path)
        verifier.verified_receipt(stage, source)


def main():
    # The envelope is secret while valid: pipe it directly, never argv/env/log.
    # No exception text or traceback (could contain URL/header fragments).
    try:
        os.umask(0o077)
        if len(sys.argv) == 4 and sys.argv[1] == "issue":
            envelope = issue(sys.argv[2], int(sys.argv[3]), os.environ["GH_TOKEN"])
            sys.stdout.write(json.dumps(envelope, separators=(",", ":"), ensure_ascii=True))
        elif len(sys.argv) == 5 and sys.argv[1] == "prepare":
            data = sys.stdin.buffer.read(WIRE_MAX + 1)
            require(0 < len(data) <= WIRE_MAX)
            prepare(Path(sys.argv[2]), sys.argv[3], sys.argv[4], json.loads(data))
            print("PHARA_ARTIFACT_PULL_PREPARED")
        else:
            raise Refused()
        return 0
    except Exception:
        print("Artifact pull not acknowledged; no automatic continuation.", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
