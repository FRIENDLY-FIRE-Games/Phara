#!/usr/bin/env bash
# The protected mirror acquisition verifies the RSA signatures before calling
# this script. Keep the existing v1 public catalog and download paths.
set -euo pipefail
umask 077
[[ $# == 4 ]]
python3 -I - "$@" <<'PYTHON'
import base64, fcntl, hashlib, json, os, re, stat, sys, tempfile
from pathlib import Path

stage, platform, version, root = Path(sys.argv[1]), sys.argv[2], sys.argv[3], Path(sys.argv[4])
FILES = {"windows": "Phara-Setup.exe", "android": "Phara.apk"}
VERSION = re.compile(r"1\.0\.([1-9][0-9]{0,9})")
LIMIT = 512 << 20
MARKER = b"phara-independent-client-streams-v1\n"

def require(ok, message):
    if not ok:
        raise ValueError(message)

def version_build(value):
    match = VERSION.fullmatch(value) if isinstance(value, str) else None
    require(match is not None, "invalid version")
    build = int(match[1])
    require(build <= 2100000000, "invalid build")
    return build

def ordinary_dir(p):
    require(stat.S_ISDIR(p.lstat().st_mode), "unsafe directory")

def regular(p):
    fd = os.open(p, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    try:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1, "unsafe release file")
        return os.fdopen(fd, "rb")
    except BaseException:
        os.close(fd)
        raise

def read(p, maximum):
    with regular(p) as stream:
        raw = stream.read(maximum + 1)
        require(0 < len(raw) <= maximum, "invalid file size")
        return raw

def unique(items):
    result = {}
    for key, value in items:
        require(key not in result, "duplicate JSON key")
        result[key] = value
    return result

def decode(raw):
    result = json.loads(raw, object_pairs_hook=unique)
    require(type(result) is dict, "invalid catalog")
    return result

def canonical(meta):
    return json.dumps(meta, ensure_ascii=True, sort_keys=True, separators=(",", ":"), allow_nan=False).encode() + b"\n"

def b64(value, sizes=None):
    require(isinstance(value, str), "invalid base64")
    data = base64.b64decode(value, validate=True)
    require(base64.b64encode(data).decode() == value and (sizes is None or len(data) in sizes), "invalid base64")
    return data

def verify_metadata(meta, kind):
    require(type(meta) is dict, "invalid metadata")
    fields = {"platform", "version", "build", "size", "sha256", "signature"}
    require(set(meta) == fields or (kind == "windows" and set(meta) == fields | {"delta"}), "unexpected metadata")
    require(meta["platform"] == kind and type(meta["build"]) is int and meta["build"] == version_build(meta["version"]), "release identity mismatch")
    require(type(meta["size"]) is int and 0 < meta["size"] <= LIMIT, "invalid package size")
    require(isinstance(meta["sha256"], str) and re.fullmatch(r"[a-f0-9]{64}", meta["sha256"]), "invalid package hash")
    b64(meta["signature"], {256,384,512})
    if "delta" not in meta:
        return []
    delta = meta["delta"]
    require(type(delta) is dict and set(delta) == {"version", "map", "signature"} and type(delta["version"]) is int and delta["version"] == 1, "invalid map")
    b64(delta["signature"], {256,384,512})
    require(isinstance(delta["map"], str) and 0 < len(delta["map"]) <= 12288, "invalid map")
    raw = b64(delta["map"])
    require(0 < len(raw) <= 9216 and len(raw) % 36 == 0, "invalid map")
    blocks = [(int.from_bytes(raw[i:i+4], "big"), raw[i+4:i+36]) for i in range(0,len(raw),36)]
    require(all(0 < n <= 4<<20 and (i == len(blocks)-1 or n >= 2<<20) for i,(n,_) in enumerate(blocks)) and sum(n for n,_ in blocks) == meta["size"], "invalid block sizes")
    return blocks

def verify_asset(p, meta, kind, output=None):
    blocks = verify_metadata(meta,kind)
    with regular(p) as stream:
        require(os.fstat(stream.fileno()).st_size == meta["size"], "wrong package size")
        sha = hashlib.sha256()
        size = 0
        if blocks:
            for n, digest in blocks:
                part = stream.read(n)
                require(len(part) == n and hashlib.sha256(part).digest() == digest, "wrong block")
                sha.update(part)
                size += len(part)
                if output is not None:
                    output.write(part)
            require(not stream.read(1), "trailing package data")
        else:
            while part := stream.read(1024*1024):
                size += len(part)
                require(size <= meta["size"], "oversized package")
                sha.update(part)
                if output is not None:
                    output.write(part)
        require(size == meta["size"] and sha.hexdigest() == meta["sha256"], "wrong package hash")

def exists(p):
    return os.path.lexists(p)

def sync_dir(p):
    fd = os.open(p, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)

def write_once(p, writer):
    fd, tmpname = tempfile.mkstemp(prefix=".install.", dir=p.parent)
    tmp = Path(tmpname)
    try:
        with os.fdopen(fd,"wb") as stream:
            writer(stream)
            stream.flush()
            os.fchmod(stream.fileno(),0o644)
            os.fsync(stream.fileno())
        # Publish one immutable regular file without replacing an old one.
        os.link(tmp,p,follow_symlinks=False)
        tmp.unlink()
        sync_dir(p.parent)
    finally:
        if exists(tmp):
            tmp.unlink()

def replace_pointer(p, raw):
    fd, tmpname = tempfile.mkstemp(prefix=".latest.",dir=p.parent)
    tmp = Path(tmpname)
    try:
        with os.fdopen(fd,"wb") as stream:
            stream.write(raw)
            stream.flush()
            os.fchmod(stream.fileno(),0o644)
            os.fsync(stream.fileno())
        os.replace(tmp,p)
        sync_dir(p.parent)
    finally:
        if exists(tmp):
            tmp.unlink()

def check_current(catalog, builds):
    require(set(catalog) == set(FILES), "missing active platform")
    for kind, meta in catalog.items():
        verify_metadata(meta,kind)
        target = builds/meta["version"]
        ordinary_dir(target)
        verify_asset(target/FILES[kind],meta,kind)

def main():
    require(platform in FILES, "invalid platform")
    build = version_build(version)
    ordinary_dir(stage)
    ordinary_dir(root)
    lock = root/".publish.lock"
    fd = os.open(lock, os.O_WRONLY | os.O_APPEND | os.O_CREAT | os.O_NOFOLLOW | os.O_NONBLOCK, 0o600)
    try:
        fcntl.flock(fd,fcntl.LOCK_EX)
        info = os.fstat(fd)
        observed = lock.lstat()
        require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1 and (info.st_dev,info.st_ino)==(observed.st_dev,observed.st_ino), "unsafe publish lock")
        stage_catalog = decode(read(stage/"latest.json",16384))
        require(set(stage_catalog)=={platform}, "single-platform catalog required")
        meta = stage_catalog[platform]
        verify_metadata(meta,platform)
        require(meta["version"] == version and meta["build"] == build, "stage version mismatch")
        filename = FILES[platform]
        verify_asset(stage/filename,meta,platform)
        builds = root/"builds"
        ordinary_dir(builds)
        pointer = root/"latest.json"
        current = decode(read(pointer,16384))
        check_current(current,builds)
        old = current[platform]
        require(build >= old["build"], "platform rollback")
        require(build != old["build"] or meta == old, "platform version immutable")
        # A first split must advance the selected platform; preserve both legacy
        # entries byte-for-byte semantically and never re-sign its sibling.
        if build == old["build"]:
            print("Already published exact platform metadata and bytes")
            return
        marker = root/".independent-client-streams"
        if exists(marker):
            require(read(marker,128)==MARKER,"unknown stream marker")
        else:
            write_once(marker,lambda out:out.write(MARKER))
        target = builds/version
        if not exists(target):
            target.mkdir(mode=0o700)
            # The mirror reader runs as a different UID. Only the newly
            # created directory is made traversable; never chmod a prior one.
            os.chmod(target,0o755,follow_symlinks=False)
            sync_dir(builds)
        ordinary_dir(target)
        asset = target/filename
        sidecar = target/(platform+".json")
        if exists(sidecar):
            require(decode(read(sidecar,16384))==meta,"platform version immutable")
        elif exists(asset):
            # A pre-split paired directory can already contain this numeric
            # version. Reuse only the exact existing legacy signed identity.
            legacy = target/"latest.json"
            if exists(legacy):
                require(decode(read(legacy,16384)).get(platform)==meta,"legacy version immutable")
            else:
                raise ValueError("unbound existing platform package")
        # Commit metadata identity before creating the artifact; retries may
        # complete only the exact pinned identity, never claim an orphan.
        if not exists(sidecar):
            write_once(sidecar,lambda out:out.write(canonical(meta)))
        if exists(asset):
            verify_asset(asset,meta,platform)
        else:
            write_once(asset,lambda out:verify_asset(stage/filename,meta,platform,out))
        require(decode(read(sidecar,16384))==meta,"installed identity mismatch")
        verify_asset(asset,meta,platform)
        require(decode(read(pointer,16384))==current,"catalog drift under lock")
        next_catalog = dict(current)
        next_catalog[platform] = meta
        check_current(next_catalog,builds)
        raw = canonical(next_catalog)
        require(len(raw)<=16384,"catalog too large")
        replace_pointer(pointer,raw)
        # Exact sibling remains available. Do not delete any historical artifact
        # here: a separate per-stream retention review can reclaim it safely.
        require(read(pointer,16384)==raw,"catalog commit mismatch")
        check_current(next_catalog,builds)
        print(f"Published immutable {platform} {version}; sibling unchanged")
    finally:
        os.close(fd)

try:
    main()
except (OSError,ValueError,TypeError,KeyError,AttributeError,RecursionError) as error:
    print("Independent publication refused:",str(error),file=sys.stderr)
    sys.exit(1)
PYTHON
