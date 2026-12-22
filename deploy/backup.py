#!/usr/bin/env python3
import argparse
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
import fcntl
import hashlib
import io
import json
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import sys
import tarfile
import tempfile
from urllib.parse import urlsplit


DATABASE = "database.dump"
MANIFEST = "manifest.json"
IMAGE_ID = re.compile(r"[A-Za-z0-9_-]{43}")
POINT_ID = re.compile(r"[0-9]{8}T[0-9]{6}Z-[0-9a-f]{12}")
POINT_FORMAT = "%Y%m%dT%H%M%SZ"
OBJECT_SUFFIX = ".tar.age"
MARKER_SUFFIX = ".ready.json"
CHUNK = 1 << 20
MAX_AGE = timedelta(hours=24)


class BackupError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise BackupError(message)


def point_time(point):
    require(POINT_ID.fullmatch(point), "invalid recovery point ID")
    return datetime.strptime(point.split("-")[0], POINT_FORMAT).replace(tzinfo=timezone.utc)


def json_bytes(value):
    return (json.dumps(value, separators=(",", ":"), sort_keys=True) + "\n").encode()


@contextmanager
def process(args, **kwargs):
    child = subprocess.Popen(args, **kwargs)
    try:
        yield child
    finally:
        if child.poll() is None:
            child.terminate()
            try:
                child.wait(timeout=5)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()
        for stream in (child.stdin, child.stdout, child.stderr):
            if stream is not None:
                try:
                    stream.close()
                except BrokenPipeError:
                    pass


def checked(child, operation):
    if child.wait() != 0:
        raise BackupError(operation + " failed")


class DigestReader:
    def __init__(self, source):
        self.source = source
        self.digest = hashlib.sha256()
        self.size = 0

    def read(self, size):
        chunk = self.source.read(size)
        self.digest.update(chunk)
        self.size += len(chunk)
        return chunk

    def record(self):
        return {"sha256": self.digest.hexdigest(), "size": self.size}


def digest(source, target=None, expected_size=None):
    reader = DigestReader(source)
    while chunk := reader.read(CHUNK):
        require(expected_size is None or reader.size <= expected_size, "download exceeds recorded size")
        if target is not None:
            target.write(chunk)
    return reader.record()


class Store:
    def __init__(self):
        self.bucket = os.environ.get("PHARA_BACKUP_BUCKET", "")
        self.prefix = os.environ.get("PHARA_BACKUP_PREFIX", "").rstrip("/")
        endpoint = os.environ.get("PHARA_BACKUP_ENDPOINT", "")
        require(re.fullmatch(r"[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]", self.bucket), "set PHARA_BACKUP_BUCKET")
        require(re.fullmatch(r"[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*", self.prefix),
                "set a dedicated PHARA_BACKUP_PREFIX")
        self.prefix += "/"
        self.aws = ["aws"]
        if endpoint:
            parsed = urlsplit(endpoint)
            require(parsed.hostname and not parsed.username and not parsed.password and
                    (parsed.scheme == "https" or (parsed.scheme == "http" and parsed.hostname in ("localhost", "127.0.0.1", "::1"))) and
                    parsed.path in ("", "/") and not parsed.query and not parsed.fragment, "invalid S3 endpoint")
            self.aws.extend(["--endpoint-url", endpoint])

    def uri(self, point, suffix):
        point_time(point)
        return f"s3://{self.bucket}/{self.prefix}{point}{suffix}"

    def upload(self, path, uri):
        subprocess.run(self.aws + ["s3", "cp", str(path), uri, "--only-show-errors"], check=True, stdout=sys.stderr)

    @contextmanager
    def download(self, uri):
        with process(self.aws + ["s3", "cp", uri, "-", "--only-show-errors"], stdout=subprocess.PIPE) as child:
            yield child.stdout
            checked(child, "S3 download")

    def points(self):
        output = subprocess.check_output(self.aws + ["s3api", "list-objects-v2", "--bucket", self.bucket,
                                                      "--prefix", self.prefix, "--output", "json"])
        objects = {row["Key"]: row["Size"] for row in json.loads(output).get("Contents") or []}
        result = {}
        for key in objects:
            if not key.endswith(MARKER_SUFFIX):
                continue
            point = key[len(self.prefix):-len(MARKER_SUFFIX)]
            size = objects.get(self.prefix + point + OBJECT_SUFFIX)
            if POINT_ID.fullmatch(point) and isinstance(size, int) and size > 0:
                result[point] = size
        return dict(sorted(result.items(), reverse=True))

    def marker(self, point, object_size=None):
        with self.download(self.uri(point, MARKER_SUFFIX)) as stream:
            data = stream.read(16385)
            require(len(data) <= 16384, "recovery point marker is too large")
        record = json.loads(data)
        require(isinstance(record, dict) and record.get("point") == point and
                type(record.get("size")) is int and record["size"] > 0 and
                isinstance(record.get("sha256"), str) and re.fullmatch(r"[0-9a-f]{64}", record["sha256"]) and
                type(record.get("schema")) is int and record["schema"] > 0 and
                type(record.get("postgresMajor")) is int, "invalid recovery point marker")
        require(object_size is None or object_size == record["size"], "S3 object size differs from marker")
        return record


PSQL = ["psql", "-XAtq", "--no-password", "--set=ON_ERROR_STOP=1"]
SNAPSHOT = r"""BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SELECT json_build_object('snapshot',pg_export_snapshot(),'capturedAt',clock_timestamp(),
    'schema',(SELECT max(version) FROM phara_schema_migrations),
    'postgresMajor',current_setting('server_version_num')::integer / 10000);
SELECT CASE WHEN to_regclass('phara_attachment_inventory') IS NULL
    THEN 'phara_document_images' ELSE 'phara_attachment_inventory' END AS inventory \gset
SELECT json_build_object('id',id,'size',size) FROM :inventory ORDER BY id;
\echo PHARA_SNAPSHOT_END
"""


def dump_snapshot(destination):
    with process(PSQL, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8") as child:
        child.stdin.write(SNAPSHOT)
        child.stdin.flush()
        first = child.stdout.readline()
        require(first, "could not export PostgreSQL snapshot")
        snapshot = json.loads(first)
        require(isinstance(snapshot.get("snapshot"), str) and snapshot.get("schema"), "invalid PostgreSQL snapshot")
        images = []
        for line in child.stdout:
            if line.strip() == "PHARA_SNAPSHOT_END":
                break
            image = json.loads(line)
            require(IMAGE_ID.fullmatch(image["id"]) and type(image["size"]) is int and image["size"] >= 0,
                    "invalid attachment metadata in PostgreSQL")
            images.append(image)
        else:
            raise BackupError("PostgreSQL attachment inventory is incomplete")
        subprocess.run(["pg_dump", "--no-password", "--format=custom", "--no-owner", "--no-privileges",
                        "--snapshot=" + snapshot.pop("snapshot"), "--file=" + str(destination)], check=True)
        child.stdin.write("ROLLBACK;\n\\q\n")
        child.stdin.close()
        checked(child, "PostgreSQL snapshot")
    return snapshot, images


def add_member(archive, name, size, source):
    entry = tarfile.TarInfo(name)
    entry.size = size
    entry.mode = 0o600
    reader = DigestReader(source)
    archive.addfile(entry, reader)
    require(reader.size == size, "incomplete archive member " + name)
    return reader.record()


def write_archive(output, dump, data_dir, snapshot, images, recipients):
    manifest = {"format": 1, **snapshot, "files": {}}
    with output.open("xb") as encrypted:
        with process(["age", "--encrypt", "--recipients-file", str(recipients)],
                     stdin=subprocess.PIPE, stdout=encrypted) as child:
            with tarfile.open(fileobj=child.stdin, mode="w|") as archive:
                with dump.open("rb") as source:
                    manifest["files"][DATABASE] = add_member(archive, DATABASE, dump.stat().st_size, source)
                for image in images:
                    name = "attachments/" + image["id"]
                    fd = os.open(data_dir / name, os.O_RDONLY | os.O_NOFOLLOW)
                    with os.fdopen(fd, "rb") as source:
                        info = os.fstat(source.fileno())
                        require(stat.S_ISREG(info.st_mode) and info.st_size == image["size"],
                                "attachment differs from snapshot metadata: " + image["id"])
                        manifest["files"][name] = add_member(archive, name, image["size"], source)
                content = json_bytes(manifest)
                add_member(archive, MANIFEST, len(content), io.BytesIO(content))
            child.stdin.close()
            checked(child, "age encryption")


def create(store, data_dir, recipients):
    require(recipients.is_file(), "age recipients file is missing")
    with tempfile.TemporaryDirectory(prefix="phara-backup-") as work:
        work = Path(work)
        dump, encrypted, marker = (work / name for name in (DATABASE, "archive.age", "ready.json"))
        snapshot, images = dump_snapshot(dump)
        captured = datetime.fromisoformat(snapshot["capturedAt"]).astimezone(timezone.utc)
        point = captured.strftime(POINT_FORMAT) + "-" + secrets.token_hex(6)
        snapshot.update(point=point, capturedAt=captured.isoformat())
        write_archive(encrypted, dump, data_dir, snapshot, images, recipients)
        dump.unlink()
        with encrypted.open("rb") as stream:
            record = digest(stream)
        uri = store.uri(point, OBJECT_SUFFIX)
        store.upload(encrypted, uri)
        with store.download(uri) as stream:
            uploaded = digest(stream, expected_size=record["size"])
        require(uploaded == record, "encrypted S3 copy failed verification")
        record.update(point=point, schema=snapshot["schema"], postgresMajor=snapshot["postgresMajor"])
        marker.write_bytes(json_bytes(record))
        store.upload(marker, store.uri(point, MARKER_SUFFIX))
        require(store.marker(point, record["size"]) == record, "S3 recovery point marker failed verification")
        print(point)


def unpack(encrypted, stage, identity, point, marker):
    files = {}
    manifest = None
    (stage / "attachments").mkdir(mode=0o750)
    with process(["age", "--decrypt", "--identity", identity, str(encrypted)], stdout=subprocess.PIPE) as child:
        with tarfile.open(fileobj=child.stdout, mode="r|") as archive:
            for entry in archive:
                name = entry.name
                require(entry.isfile() and (entry.size > 0 or entry.name.startswith("attachments/")),
                        "invalid archive member")
                source = archive.extractfile(entry)
                if name == MANIFEST:
                    require(manifest is None and entry.size <= 64 * CHUNK, "invalid archive manifest")
                    manifest = json.load(source)
                    continue
                require(name == DATABASE or (name.startswith("attachments/") and IMAGE_ID.fullmatch(name[12:])),
                        "unexpected archive path")
                require(name not in files, "duplicate archive member")
                with (stage / name).open("xb") as target:
                    files[name] = digest(source, target)
                    require(files[name]["size"] == entry.size, "incomplete archive member")
                    if name != DATABASE:
                        target.flush()
                        os.fsync(target.fileno())
            while child.stdout.read(CHUNK):
                pass
        checked(child, "age decryption")
    require(isinstance(manifest, dict) and manifest.get("format") == 1 and manifest.get("point") == point and
            manifest.get("schema") == marker["schema"] and manifest.get("postgresMajor") == marker["postgresMajor"] and
            manifest.get("files") == files and DATABASE in files, "archive manifest and extracted files differ")
    return files


def query(sql):
    return subprocess.check_output(PSQL + ["-c", sql], text=True, encoding="utf-8").strip()


def sync_directory(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def restore(store, data_dir, point, identity):
    marker = store.marker(point)
    require(data_dir.is_dir(), "restore data volume is missing")
    lock = os.open(data_dir / ".phara-restore.lock", os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    with os.fdopen(lock, "r+") as locked:
        fcntl.flock(locked, fcntl.LOCK_EX | fcntl.LOCK_NB)
        target = data_dir / "attachments"
        require(not target.is_symlink() and (not target.exists() or (target.is_dir() and not any(target.iterdir()))),
                "restore requires an empty attachment volume")
        fresh = query("""SELECT NOT EXISTS (
            SELECT 1 FROM pg_namespace n WHERE n.nspname !~ '^pg_' AND n.nspname NOT IN ('public','information_schema')
            UNION ALL SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'
            UNION ALL SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public'
            UNION ALL SELECT 1 FROM pg_extension e WHERE e.extname<>'plpgsql');""")
        require(fresh == "t", "restore requires an empty PostgreSQL database")
        require(int(query("SHOW server_version_num")) // 10000 >= marker["postgresMajor"],
                "PostgreSQL target is older than the recovery point")
        with tempfile.TemporaryDirectory(prefix=".phara-restore-", dir=data_dir) as work:
            stage = Path(work)
            encrypted = stage / "archive.age"
            with encrypted.open("xb") as output, store.download(store.uri(point, OBJECT_SUFFIX)) as stream:
                actual = digest(stream, output, marker["size"])
            require(actual == {"sha256": marker["sha256"], "size": marker["size"]}, "recovery point failed S3 checksum verification")
            files = unpack(encrypted, stage, identity, point, marker)
            encrypted.unlink()
            subprocess.run(["pg_restore", "--list", str(stage / DATABASE)], check=True, stdout=subprocess.DEVNULL)
            sync_directory(stage / "attachments")
            (stage / "attachments").rename(target)
            sync_directory(data_dir)
            subprocess.run(["pg_restore", "--no-password", "--dbname=" + os.environ["PGDATABASE"], "--single-transaction",
                            "--exit-on-error", "--no-owner", "--no-privileges", str(stage / DATABASE)], check=True)
            inventory = ("phara_attachment_inventory" if query(
                "SELECT to_regclass('phara_attachment_inventory') IS NOT NULL") == "t" else "phara_document_images")
            restored = query(f"SELECT id || ' ' || size FROM {inventory} ORDER BY id")
            expected = "\n".join(f"{name[12:]} {files[name]['size']}" for name in sorted(files) if name.startswith("attachments/"))
            require(restored == expected and query("SELECT max(version) FROM phara_schema_migrations") == str(marker["schema"]),
                    "restored PostgreSQL inventory differs from the archive")
    print(point)


def main():
    parser = argparse.ArgumentParser(description="Encrypted PostgreSQL and attachment recovery points for Phara")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("create")
    commands.add_parser("list")
    commands.add_parser("status")
    recover = commands.add_parser("restore")
    recover.add_argument("point")
    recover.add_argument("--identity", default="-")
    args = parser.parse_args()
    os.umask(0o077)
    os.environ.update(AWS_PAGER="", AWS_CLI_AUTO_PROMPT="off", AWS_EC2_METADATA_DISABLED="true")
    try:
        store = Store()
        data_dir = Path(os.environ.get("PHARA_DATA_DIR", "/var/lib/phara"))
        if args.command in ("create", "restore"):
            require(os.environ.get("PGDATABASE"), "set PGDATABASE and PostgreSQL connection options")
        if args.command == "create":
            create(store, data_dir, Path(os.environ.get("PHARA_BACKUP_RECIPIENTS", "/run/phara-backup/recipients.txt")))
        elif args.command == "restore":
            restore(store, data_dir, args.point, args.identity)
        else:
            points = store.points()
            if args.command == "list":
                for point in points:
                    print(point)
            else:
                require(points, "no verified recovery points")
                point = next(iter(points))
                store.marker(point, points[point])
                age = datetime.now(timezone.utc) - point_time(point)
                require(timedelta(0) <= age < MAX_AGE, "latest recovery point is outside the 24-hour RPO: " + point)
                print(f"{point} {int(age.total_seconds())}s")
    except subprocess.CalledProcessError as error:
        print(f"Phara backup: {error.cmd[0]} exited with code {error.returncode}", file=sys.stderr)
        return 1
    except (BackupError, OSError, tarfile.TarError, ValueError, KeyError) as error:
        print(f"Phara backup: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
