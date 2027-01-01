#!/usr/bin/env bash
set -euo pipefail
umask 077
stage=${1:?missing release stage}
version=${2:?missing release version}
root=${3:?missing release directory}
[[ "$version" =~ ^1[.]0[.][1-9][0-9]{0,9}$ ]]
[[ -d "$stage" && -d "$root" && ! -L "$stage" && ! -L "$root" && ! -L "$root/.publish.lock" ]]
[[ ! -e "$root/.publish.lock" || -f "$root/.publish.lock" ]]
exec 9>>"$root/.publish.lock"
flock -x 9
# A split mirror must never be republished or pruned by the paired publisher.
[[ ! -e "$root/.independent-client-streams" && ! -L "$root/.independent-client-streams" ]]
# Authenticate the content of both platform packages and the latest pointer before publication.
python3 -I - "$stage" "$version" "$root" <<'PYTHON'
import base64, hashlib, json, os, pathlib, stat, sys
stage, version, root = pathlib.Path(sys.argv[1]), sys.argv[2], pathlib.Path(sys.argv[3])
build = int(version.rsplit(".", 1)[1])
assert 0 < build <= 2100000000
def regular(file):
    info = file.lstat()
    assert stat.S_ISREG(info.st_mode) and info.st_nlink == 1, "unsafe release file"
    return info
lock = regular(root / ".publish.lock")
held = os.fstat(9)
assert (lock.st_dev, lock.st_ino) == (held.st_dev, held.st_ino), "publish lock mismatch"
def digest(file):
    sha = hashlib.sha256()
    with file.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            sha.update(chunk)
    return sha.hexdigest()
def delta_blocks(meta, platform):
    fields = {"platform", "version", "build", "size", "sha256", "signature"}
    if platform != "windows" or "delta" not in meta:
        assert set(meta) == fields
        return []
    assert set(meta) == fields | {"delta"}
    delta = meta["delta"]
    assert set(delta) == {"version", "map", "signature"} and type(delta["version"]) is int and delta["version"] == 1
    assert len(base64.b64decode(delta["signature"], validate=True)) in {256,384,512}
    assert isinstance(delta["map"], str) and 0 < len(delta["map"]) <= 12288
    raw = base64.b64decode(delta["map"], validate=True)
    assert base64.b64encode(raw).decode() == delta["map"] and 0 < len(raw) <= 9216 and len(raw) % 36 == 0
    blocks = []
    for i in range(0, len(raw), 36):
        length = int.from_bytes(raw[i:i+4], "big")
        assert 0 < length <= 4 * 1024 * 1024 and (i+36 == len(raw) or length >= 2 * 1024 * 1024)
        blocks.append((length, raw[i+4:i+36]))
    assert sum(length for length, _ in blocks) == meta["size"]
    return blocks

def verify_blocks(stream, blocks):
    if not blocks:
        return
    stream.seek(0)
    for length, digest in blocks:
        data = stream.read(length)
        assert len(data) == length and hashlib.sha256(data).digest() == digest
    assert not stream.read(1)

latest = stage / "latest.json"
assert regular(latest).st_size <= 16384
catalog = json.loads(latest.read_text())
assert set(catalog) == {"windows", "android"}
for platform, filename in (("windows","Phara-Setup.exe"), ("android","Phara.apk")):
    meta = catalog[platform]
    blocks = delta_blocks(meta, platform)
    assert meta["platform"] == platform and meta["version"] == version and meta["build"] == build
    assert len(base64.b64decode(meta["signature"], validate=True)) in {256,384,512}
    file = stage / filename
    assert 0 < meta["size"] <= 512 * 1024 * 1024
    assert regular(file).st_size == meta["size"] and digest(file) == meta["sha256"]
    with file.open("rb") as stream:
        verify_blocks(stream, blocks)
current = root / "latest.json"
assert not current.is_symlink()
if current.exists():
    regular(current)
    old = json.loads(current.read_text())
    assert old["windows"]["build"] == old["android"]["build"] <= build, "cannot roll back client availability"
builds = root / "builds"
assert not builds.is_symlink()
if builds.exists():
    assert builds.is_dir()
target = builds / version
assert not target.is_symlink()
if target.exists():
    assert target.is_dir() and {p.name for p in target.iterdir()} == {"Phara-Setup.exe", "Phara.apk", "latest.json"}
    for name in ("Phara-Setup.exe", "Phara.apk", "latest.json"):
        regular(target / name)
PYTHON

install -d -m 0755 "$root/builds"
target="$root/builds/$version"
if [[ -e "$target" ]]; then
    # Release versions are immutable. Retry only when all contents match exactly.
    for file in Phara-Setup.exe Phara.apk latest.json; do
        cmp -s "$stage/$file" "$target/$file" || { echo 'release version already exists with different content' >&2; exit 1; }
    done
else
    work=$(mktemp -d "$root/builds/.install.XXXXXXXX")
    trap 'rm -f -- "$work/Phara-Setup.exe" "$work/Phara.apk" "$work/latest.json"; rmdir -- "$work"' EXIT
    chmod 0755 "$work"
    for file in Phara-Setup.exe Phara.apk latest.json; do install -m 0644 "$stage/$file" "$work/$file"; done
    mv -T -- "$work" "$target"
    trap - EXIT
fi
pointer=$(mktemp "$root/.latest.XXXXXXXX")
trap 'rm -f -- "$pointer"' EXIT
install -m 0644 "$target/latest.json" "$pointer"
mv -f -- "$pointer" "$root/latest.json"
trap - EXIT

# Retain only the newest verified release in this VPS mirror. This runs
# after the atomic pointer replacement, while the existing flock is held.
python3 -I - "$stage" "$version" "$root" <<'PYTHON'
import base64, hashlib, json, os, re, stat, sys
from contextlib import contextmanager

FILES = {"Phara-Setup.exe", "Phara.apk", "latest.json"}
VERSION = re.compile(r"1\.0\.[1-9][0-9]{0,9}")
DIR = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
READ = os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW

def identity(info):
    return info.st_dev, info.st_ino

def ordinary(info):
    assert stat.S_ISREG(info.st_mode) and info.st_nlink == 1
    return info

@contextmanager
def directory(name, parent=None):
    fd = os.open(name, DIR, dir_fd=parent)
    try:
        yield fd
    finally:
        os.close(fd)

@contextmanager
def file(parent, name, maximum):
    with os.fdopen(os.open(name, READ, dir_fd=parent), "rb") as stream:
        info = ordinary(os.fstat(stream.fileno()))
        assert 0 < info.st_size <= maximum
        yield stream, info

def read_catalog(parent):
    with file(parent, "latest.json", 16384) as (stream, info):
        raw = stream.read(16385)
        assert len(raw) == info.st_size
        return raw, identity(info)

def delta_blocks(meta, platform):
    fields = {"platform", "version", "build", "size", "sha256", "signature"}
    if platform != "windows" or "delta" not in meta:
        assert set(meta) == fields
        return []
    assert set(meta) == fields | {"delta"}
    delta = meta["delta"]
    assert set(delta) == {"version", "map", "signature"} and type(delta["version"]) is int and delta["version"] == 1
    assert len(base64.b64decode(delta["signature"], validate=True)) in {256,384,512}
    assert isinstance(delta["map"], str) and 0 < len(delta["map"]) <= 12288
    raw = base64.b64decode(delta["map"], validate=True)
    assert base64.b64encode(raw).decode() == delta["map"] and 0 < len(raw) <= 9216 and len(raw) % 36 == 0
    blocks = []
    for i in range(0, len(raw), 36):
        length = int.from_bytes(raw[i:i+4], "big")
        assert 0 < length <= 4 * 1024 * 1024 and (i+36 == len(raw) or length >= 2 * 1024 * 1024)
        blocks.append((length, raw[i+4:i+36]))
    assert sum(length for length, _ in blocks) == meta["size"]
    return blocks

def verify_blocks(stream, blocks):
    if not blocks:
        return
    stream.seek(0)
    for length, digest in blocks:
        data = stream.read(length)
        assert len(data) == length and hashlib.sha256(data).digest() == digest
    assert not stream.read(1)

def check_release(parent, version):
    assert set(os.listdir(parent)) == FILES
    raw, catalog_inode = read_catalog(parent)
    catalog = json.loads(raw)
    assert set(catalog) == {"windows", "android"}
    inodes = {"latest.json": catalog_inode}
    for platform, name in (("windows", "Phara-Setup.exe"), ("android", "Phara.apk")):
        meta = catalog[platform]
        blocks = delta_blocks(meta, platform)
        assert meta["platform"] == platform and meta["version"] == version
        assert type(meta["build"]) is int and meta["build"] == int(version.rsplit(".", 1)[1])
        assert len(base64.b64decode(meta["signature"], validate=True)) in {256, 384, 512}
        with file(parent, name, 512 * 1024 * 1024) as (stream, info):
            assert type(meta["size"]) is int and info.st_size == meta["size"]
            sha, size = hashlib.sha256(), 0
            while chunk := stream.read(1024 * 1024):
                size += len(chunk)
                assert size <= info.st_size
                sha.update(chunk)
            assert size == info.st_size and sha.hexdigest() == meta["sha256"]
            verify_blocks(stream, blocks)
            inodes[name] = identity(info)
    return raw, inodes

def same_directory(parent, name, opened):
    info = os.stat(name, dir_fd=parent, follow_symlinks=False)
    assert stat.S_ISDIR(info.st_mode) and identity(info) == identity(os.fstat(opened))

stage_path, version, root_path = sys.argv[1:]
current_build = int(version.rsplit(".", 1)[1])
with directory(stage_path) as stage, directory(root_path) as root, directory("builds", root) as builds:
    # Fail closed before any retention work if the published pointer is not
    # the exact stage and actual current package hashes do not match.
    with directory(version, builds) as current:
        require_raw, _ = check_release(current, version)
        assert read_catalog(stage)[0] == read_catalog(root)[0] == require_raw
        same_directory(builds, version, current)
        same_directory(root, "builds", builds)
    removed = preserved = 0
    for name in os.listdir(builds):
        if name == version:
            continue
        if not VERSION.fullmatch(name) or int(name.rsplit(".", 1)[1]) >= current_build:
            preserved += 1
            continue
        try:
            with directory(name, builds) as obsolete:
                _, inodes = check_release(obsolete, name)
                same_directory(builds, name, obsolete)
                assert set(os.listdir(obsolete)) == FILES
                # Check all exact regular single-link files again before
                # deleting any. A crash can only leave an incomplete old
                # directory, which the next publication will preserve.
                for entry in FILES:
                    assert identity(ordinary(os.stat(entry, dir_fd=obsolete, follow_symlinks=False))) == inodes[entry]
                for entry in FILES:
                    same_directory(builds, name, obsolete)
                    assert identity(ordinary(os.stat(entry, dir_fd=obsolete, follow_symlinks=False))) == inodes[entry]
                    os.unlink(entry, dir_fd=obsolete)
                same_directory(builds, name, obsolete)
                os.rmdir(name, dir_fd=builds)
                removed += 1
        except (OSError, ValueError, TypeError, KeyError, AttributeError, AssertionError, RecursionError):
            # Unknown or unsafe entries are retained, never log filenames.
            preserved += 1
    print(f"Mirror retention: removed {removed} obsolete releases; preserved {preserved} other entries")
PYTHON
echo "Published immutable native release $version"
