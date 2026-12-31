#!/usr/bin/env python3
"""Dormant exact-byte archive transport. No SSH, Docker, deployment or cache mount.

Caller must authenticate the current receipt independently and provide a private
stage. The existing deploy verifier remains the final authority; this only
reconstructs the exact two original archive files. Ordinary CI does not call it.
"""
import contextlib
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import stat
import struct
import tempfile
import time

_ver_spec = importlib.util.spec_from_file_location('phara_deploy_verifier', Path(__file__).with_name('verify-deploy-images.py'))
ver = importlib.util.module_from_spec(_ver_spec)
_ver_spec.loader.exec_module(ver)

VERSION = 1
MIN_CHUNK = 16 << 10
MAX_CHUNK = 256 << 10
MAX_PAIR = 1 << 30
MAX_COUNT = MAX_PAIR // MIN_CHUNK + 2
MAX_META = 8 << 20
MAX_RECEIPT = 1 << 20
END = 0xffffffff
NAMES = tuple(ver.ARCHIVES.items())
HEX = re.compile(r'[0-9a-f]{64}')
GEAR = tuple(int.from_bytes(hashlib.sha256(bytes([i])).digest()[:8], 'big') for i in range(256))
U64 = (1 << 64) - 1


class Invalid(Exception):
    pass


def require(value, message):
    if not value:
        raise Invalid(message)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def canonical(value):
    return json.dumps(value, separators=(',', ':'), sort_keys=True, ensure_ascii=True).encode('ascii')


def parse(raw):
    try:
        value = ver.read_json(raw)
        require(canonical(value) == raw, 'noncanonical transfer frame')
        return value
    except (ValueError, TypeError, UnicodeError, ver.Invalid) as exc:
        raise Invalid('invalid transfer frame') from exc


def read_exact(stream, n, ceiling):
    require(type(n) is int and 0 <= n <= ceiling, 'transfer length outside bound')
    result = bytearray()
    while len(result) < n:
        data = stream.read(n - len(result))
        require(data and len(data) <= n-len(result), 'interrupted transfer')
        result.extend(data)
    return bytes(result)


def write_all(stream, data):
    view = memoryview(data)
    while view:
        n = stream.write(view)
        require(type(n) is int and 0 < n <= len(view), 'interrupted transfer write')
        view = view[n:]


def send_json(stream, obj):
    raw = canonical(obj)
    require(0 < len(raw) <= MAX_META, 'transfer metadata outside bound')
    write_all(stream, struct.pack('!I', len(raw)))
    write_all(stream, raw)
    stream.flush()


def recv_json(stream):
    n, = struct.unpack('!I', read_exact(stream, 4, 4))
    require(n > 0, 'empty metadata frame')
    return parse(read_exact(stream, n, MAX_META))


def file_identity(path, ceiling):
    path = Path(path)
    st = path.lstat()
    require(stat.S_ISREG(st.st_mode) and not path.is_symlink() and st.st_nlink == 1 and 0 < st.st_size <= ceiling,
            'invalid transfer file')
    return st


def validate_receipt(stage, source, expected_sha):
    require(isinstance(source, str) and ver.SHA.fullmatch(source) and isinstance(expected_sha, str) and HEX.fullmatch(expected_sha), 'invalid current release identity')
    path = Path(stage) / ver.RECEIPT
    file_identity(path, MAX_RECEIPT)
    raw = path.read_bytes()
    require(sha(raw) == expected_sha, 'current receipt digest mismatch')
    try:
        r = ver.read_json(raw)
        require(type(r) is dict and set(r) == {'format', 'sourceSha', 'artifact', 'images'} and type(r['format']) is int and r['format'] == 2 and r['sourceSha'] == source and type(r['images']) is dict and set(r['images']) == set(ver.ARCHIVES), 'invalid current receipt')
        art = r['artifact']
        require(type(art) is dict and set(art) == {'run','buildAttempt','id','sha256'} and art == ver.artifact_record(art['run'],art['buildAttempt'],art['id'],art['sha256']), 'invalid receipt artifact')
        count = 0
        for kind, _ in NAMES:
            record = r['images'][kind]
            require(type(record) is dict and set(record) == {'archiveSha256','archiveBytes','tag','identity','manifest'} and record['tag'] == ver.REPOS[kind]+':'+source and isinstance(record['archiveSha256'], str) and HEX.fullmatch(record['archiveSha256']) and type(record['archiveBytes']) is int and 0 < record['archiveBytes'] <= MAX_PAIR, 'invalid receipt archive record')
            count += record['archiveBytes']
        require(count <= MAX_PAIR, 'archive pair exceeds bound')
        return r
    except (ValueError, TypeError, KeyError, ver.Invalid) as exc:
        raise Invalid('invalid current receipt') from exc


def chunks(stream, ceiling):
    offset = 0
    rolling = 0
    piece = bytearray()
    total = 0
    while raw := stream.read(1 << 20):
        total += len(raw)
        require(total <= ceiling, 'chunk input exceeds bound')
        for byte in raw:
            piece.append(byte)
            rolling = ((rolling << 1) + GEAR[byte]) & U64
            size = len(piece)
            if size >= MIN_CHUNK and ((rolling & 65535) == 0 or size >= MAX_CHUNK):
                yield offset, bytes(piece), sha(piece)
                offset += size
                piece.clear()
                rolling = 0
    if piece:
        yield offset, bytes(piece), sha(piece)


def make_manifest(stage, source, receipt_sha):
    stage = Path(stage)
    receipt = validate_receipt(stage, source, receipt_sha)
    # Full existing authority before sender offers any bytes.
    ver.verified_receipt(stage, source)
    archives = []
    for kind, name in NAMES:
        record = receipt['images'][kind]
        entries = []
        total = hashlib.sha256()
        with (stage / name).open('rb') as stream:
            for _, chunk, digest in chunks(stream, record['archiveBytes']):
                entries.append([len(chunk), digest])
                total.update(chunk)
        require(total.hexdigest() == record['archiveSha256'], 'source changed while chunking')
        archives.append({'kind':kind,'bytes':record['archiveBytes'],'sha256':record['archiveSha256'],'chunks':entries})
    m = {'version':VERSION,'sourceSha':source,'receiptSha256':receipt_sha,'artifact':receipt['artifact'],'archives':archives}
    validate_manifest(m, receipt, source, receipt_sha)
    return m


def validate_manifest(m, receipt, source, receipt_sha):
    require(type(m) is dict and set(m) == {'version','sourceSha','receiptSha256','artifact','archives'} and type(m['version']) is int and m['version'] == VERSION and m['sourceSha'] == source and m['receiptSha256'] == receipt_sha and m['artifact'] == receipt['artifact'] and type(m['archives']) is list and len(m['archives']) == 2, 'manifest release identity mismatch')
    flat = []
    count = 0
    for archive, (kind, name) in zip(m['archives'], NAMES):
        expected = receipt['images'][kind]
        require(type(archive) is dict and set(archive) == {'kind','bytes','sha256','chunks'} and archive['kind'] == kind and type(archive['bytes']) is int and archive['bytes'] == expected['archiveBytes'] and archive['sha256'] == expected['archiveSha256'] and type(archive['chunks']) is list and 0 < len(archive['chunks']) <= MAX_COUNT, 'manifest archive mismatch')
        offset = 0
        for i, entry in enumerate(archive['chunks']):
            require(type(entry) is list and len(entry) == 2 and type(entry[0]) is int and 0 < entry[0] <= MAX_CHUNK and (i == len(archive['chunks'])-1 or entry[0] >= MIN_CHUNK) and isinstance(entry[1], str) and HEX.fullmatch(entry[1]), 'invalid chunk entry')
            flat.append((kind, name, offset, entry[0], entry[1]))
            offset += entry[0]
            require(offset <= archive['bytes'] and len(flat) <= MAX_COUNT, 'manifest chunk limits exceeded')
        require(offset == archive['bytes'], 'manifest archive length mismatch')
        count += offset
    require(count <= MAX_PAIR, 'manifest pair limit exceeded')
    return flat


def check_missing(request, manifest_sha, count):
    require(type(request) is dict and set(request) == {'manifestSha256','missing'} and request['manifestSha256'] == manifest_sha and type(request['missing']) is list and len(request['missing']) <= count, 'invalid missing request')
    indices = request['missing']
    require(all(type(i) is int and 0 <= i < count for i in indices) and indices == sorted(set(indices)), 'invalid missing index order')
    return indices


def sender(stage, source, receipt_sha, reader, writer):
    stage = Path(stage)
    m = make_manifest(stage, source, receipt_sha)
    receipt = validate_receipt(stage, source, receipt_sha)
    flat = validate_manifest(m, receipt, source, receipt_sha)
    manifest_sha = sha(canonical(m))
    send_json(writer, m)
    missing = check_missing(recv_json(reader), manifest_sha, len(flat))
    sent = 0
    with contextlib.ExitStack() as stack:
        files = {kind:stack.enter_context((stage/name).open('rb')) for kind,name in NAMES}
        for index in missing:
            kind, _, offset, size, expected = flat[index]
            files[kind].seek(offset)
            body = read_exact(files[kind], size, MAX_CHUNK)
            require(sha(body) == expected, 'source chunk changed')
            write_all(writer, struct.pack('!II', index, size))
            write_all(writer, body)
            sent += size
    write_all(writer, struct.pack('!II', END, 0))
    writer.flush()
    writer.close()  # explicit EOF; receiver refuses any trailing bytes
    require(recv_json(reader) == {'manifestSha256':manifest_sha,'verified':True}, 'receiver did not verify exact archives')
    return sent


def basis_index(basis, sizes):
    """Only receives open streams from a validated previous complete basis."""
    out = {}
    count = 0
    for kind, _ in NAMES:
        stream = basis[kind]
        stream.seek(0)
        for offset, chunk, digest in chunks(stream, sizes[kind]):
            out[(len(chunk),digest)] = (kind,offset)
            count += 1
            require(count <= MAX_COUNT, 'basis chunk bound exceeded')
    return out


def fsync_dir(path):
    if os.name == 'posix':
        fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try: os.fsync(fd)
        finally: os.close(fd)


def receiver(stage, source, receipt_sha, reader, writer, basis=None):
    stage = Path(stage)
    require(stage.is_dir() and not stage.is_symlink(), 'invalid receiver stage')
    stage = stage.resolve()
    if os.name == 'posix': private_directory(stage)
    receipt = validate_receipt(stage, source, receipt_sha)
    m = recv_json(reader)
    flat = validate_manifest(m, receipt, source, receipt_sha)
    manifest_sha = sha(canonical(m))
    expected_size = sum(x['bytes'] for x in m['archives'])
    require(shutil.disk_usage(stage).free >= expected_size + (64 << 20), 'insufficient transfer stage space')
    for _, name in NAMES:
        require(not (stage/name).exists() and not (stage/name).is_symlink(), 'receiver archive already exists')
    require(basis is None or isinstance(basis, VerifiedBasis), 'basis is not verified')
    hints = basis_index(basis.streams, basis.sizes) if basis is not None else {}
    missing = [i for i, (_,_,_,size,digest) in enumerate(flat) if (size,digest) not in hints]
    send_json(writer, {'manifestSha256':manifest_sha,'missing':missing})
    missing_set = set(missing)
    owners = []
    temporary = {}
    hashes = {kind:hashlib.sha256() for kind,_ in NAMES}
    try:
        with contextlib.ExitStack() as stack:
            output = {}
            for kind,name in NAMES:
                fd, path = tempfile.mkstemp(prefix='.'+name+'.', suffix='.part', dir=stage)
                p = Path(path); owners.append(p); temporary[kind]=p
                output[kind] = stack.enter_context(os.fdopen(fd,'wb'))
            for index,(kind,_,_,size,digest) in enumerate(flat):
                if index in missing_set:
                    frame_index,frame_size = struct.unpack('!II',read_exact(reader,8,8))
                    require(frame_index == index and frame_size == size, 'missing chunk frame order/length mismatch')
                    body = read_exact(reader,size,MAX_CHUNK)
                else:
                    old_kind,offset = hints[(size,digest)]
                    stream = basis.streams[old_kind];stream.seek(offset)
                    body = read_exact(stream,size,MAX_CHUNK)
                require(sha(body) == digest, 'chunk digest mismatch')
                write_all(output[kind],body);hashes[kind].update(body)
            require(struct.unpack('!II',read_exact(reader,8,8)) == (END,0), 'extra or missing transfer frames')
            require(reader.read(1) == b'', 'trailing transfer bytes')
            for kind,_ in NAMES:
                output[kind].flush();os.fsync(output[kind].fileno())
        # Independent complete outer bytes check before any ordinary verifier.
        for kind,name in NAMES:
            expected=receipt['images'][kind];path=temporary[kind]
            require(hashes[kind].hexdigest()==expected['archiveSha256'] and path.stat().st_size==expected['archiveBytes'] and ver.archive_hash(path)==(expected['archiveSha256'],expected['archiveBytes']), 'full reconstructed archive mismatch')
            target=stage/name
            require(not target.exists() and not target.is_symlink(), 'receiver archive appeared')
            os.replace(path,target);owners.remove(path);owners.append(target)
        fsync_dir(stage)
        validate_receipt(stage,source,receipt_sha)
        ver.verified_receipt(stage,source)
        send_json(writer,{'manifestSha256':manifest_sha,'verified':True})
        owners.clear()
        return sum(flat[i][3] for i in missing)
    finally:
        for path in owners:
            if path.exists():
                require(path.parent==stage and path.is_file() and not path.is_symlink(), 'unexpected owned stage path')
                path.unlink()


_BASIS_TOKEN = object()

class VerifiedBasis:
    """Previous complete archive streams; cache bytes remain untrusted hints."""
    def __init__(self, streams, sizes, token):
        require(token is _BASIS_TOKEN, 'verified basis constructor is private')
        self.streams = streams
        self.sizes = sizes


@contextlib.contextmanager
def verified_basis_from_stage(stage, source, receipt_sha):
    """Portable review boundary for a known prior complete verified stage.

    This is not a cache installation. Ordinary cache callers must additionally
    use the POSIX ownership/lock boundary below.
    """
    stage = Path(stage)
    record = validate_receipt(stage, source, receipt_sha)
    ver.verified_receipt(stage, source)
    with contextlib.ExitStack() as stack:
        files = {}
        for kind,name in NAMES:
            path = stage/name
            before = file_identity(path, MAX_PAIR)
            stream = stack.enter_context(path.open('rb'))
            after = os.fstat(stream.fileno())
            require((before.st_dev,before.st_ino,before.st_size)==(after.st_dev,after.st_ino,after.st_size), 'basis file changed')
            files[kind]=stream
        yield VerifiedBasis(files,{kind:record['images'][kind]['archiveBytes'] for kind,_ in NAMES},_BASIS_TOKEN)


CACHE_FILES = {ver.RECEIPT, 'receipt.sha256', *ver.ARCHIVES.values()}


def private_directory(path):
    require(os.name == 'posix', 'private cache requires POSIX ownership proof')
    path = Path(path)
    require(path.is_absolute() and path.resolve() == path, 'cache directory path mismatch')
    st = path.lstat()
    require(stat.S_ISDIR(st.st_mode) and not path.is_symlink() and st.st_uid == os.geteuid() and stat.S_IMODE(st.st_mode) == 0o700, 'cache directory ownership/mode mismatch')
    return path


def private_file(path, ceiling):
    st = file_identity(path, ceiling)
    require(os.name == 'posix' and st.st_uid == os.geteuid() and stat.S_IMODE(st.st_mode) == 0o600, 'cache file ownership/mode mismatch')
    return st


@contextlib.contextmanager
def cache_lock(root):
    # Caller must pass a pre-reviewed, fixed project-owned directory. This
    # helper never creates a root or a live deployment path.
    root = private_directory(root)
    import fcntl
    fd = os.open(root/'.lock', os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600)
    try:
        st = os.fstat(fd)
        require(stat.S_ISREG(st.st_mode) and st.st_uid == os.geteuid() and stat.S_IMODE(st.st_mode) == 0o600 and st.st_nlink == 1 and st.st_size == 0, 'cache lock identity mismatch')
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        require({p.name for p in root.iterdir()} <= {'.lock','basis'}, 'cache contains unexpected or interrupted entries')
        yield root
    finally:
        os.close(fd)


def cache_basis_metadata(directory, require_fresh=False):
    directory = private_directory(directory)
    require({p.name for p in directory.iterdir()} == CACHE_FILES, 'cache basis inventory mismatch')
    for name in CACHE_FILES:
        private_file(directory/name, 65 if name=='receipt.sha256' else MAX_RECEIPT if name==ver.RECEIPT else MAX_PAIR)
    if require_fresh:
        age=time.time()-(directory/'receipt.sha256').stat().st_mtime
        require(0 <= age <= 7*24*3600, 'cache basis expired or future-dated')
    pin = (directory/'receipt.sha256').read_text(encoding='ascii')
    require(len(pin)==65 and pin.endswith('\n') and HEX.fullmatch(pin[:-1]), 'cache receipt pin malformed')
    record = ver.read_json((directory/ver.RECEIPT).read_bytes())
    require(type(record) is dict and isinstance(record.get('sourceSha'),str), 'cache source invalid')
    receipt=validate_receipt(directory,record['sourceSha'],pin[:-1])
    require(sum(v['archiveBytes'] for v in receipt['images'].values()) <= MAX_PAIR,'cache pair limit exceeded')
    return record['sourceSha'],pin[:-1]


@contextlib.contextmanager
def open_private_cache(root):
    """One read-only previously verified basis, lock held across transfer.

    Unknown, partial, symlink, ownership mismatch or oversize cache aborts;
    caller may start a fresh no-cache path only before any deploy operation.
    """
    with cache_lock(root) as root:
        path=root/'basis'
        if not path.exists() and not path.is_symlink():
            yield None
            return
        source,pin=cache_basis_metadata(path,require_fresh=True)
        with verified_basis_from_stage(path,source,pin) as basis:
            yield basis


def remove_owned_basis(directory):
    # Never recursive. Only this fixed private inventory can be removed.
    directory=private_directory(directory)
    actual={p.name for p in directory.iterdir()}
    require(actual <= CACHE_FILES,'unexpected owned basis contents')
    for name in actual:
        p=directory/name
        private_file(p,65 if name=='receipt.sha256' else MAX_RECEIPT if name==ver.RECEIPT else MAX_PAIR)
        p.unlink()
    directory.rmdir()


def retain_after_successful_release(root, stage, source, receipt_sha):
    """Unregistered cache promotion seam; call only after existing vps success.

    It independently verifies the completed archive receipt again; neither
    this operation nor a cache entry authorizes a release. Holds a separate
    lock; one complete pair <=1GiB, at most two during rollover <=2GiB.
    A crash leaving unknown temporary entries refuses next cache use.
    """
    stage=Path(stage)
    receipt=validate_receipt(stage,source,receipt_sha)
    ver.verified_receipt(stage,source)
    required=sum(v['archiveBytes'] for v in receipt['images'].values())
    with cache_lock(root) as root:
        old=root/'basis'
        if old.exists() or old.is_symlink():
            old_source,old_pin=cache_basis_metadata(old)
            ver.verified_receipt(old,old_source)
        require(shutil.disk_usage(root).free >= required+(64<<20),'insufficient cache storage space')
        new=Path(tempfile.mkdtemp(prefix='.next-',dir=root));private_directory(new)
        retired=None
        try:
            for name in (ver.RECEIPT,*ver.ARCHIVES.values()):
                file_identity(stage/name,MAX_RECEIPT if name==ver.RECEIPT else MAX_PAIR)
                with (stage/name).open('rb') as src, os.fdopen(os.open(new/name,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600),'wb') as dst:
                    limit = MAX_RECEIPT if name==ver.RECEIPT else next(receipt['images'][k]['archiveBytes'] for k,n in NAMES if n==name)
                    count=0
                    while block:=src.read(1<<20):
                        count+=len(block);require(count<=limit,'cache source grew');dst.write(block)
                    dst.flush();os.fsync(dst.fileno())
            with os.fdopen(os.open(new/'receipt.sha256',os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600),'wb') as dst:
                dst.write((receipt_sha+'\n').encode('ascii'));dst.flush();os.fsync(dst.fileno())
            cache_basis_metadata(new);ver.verified_receipt(new,source);fsync_dir(new)
            if old.exists():
                retired=Path(tempfile.mkdtemp(prefix='.old-',dir=root));retired.rmdir()
                os.rename(old,retired)
            os.rename(new,old);fsync_dir(root)
            if retired is not None:
                remove_owned_basis(retired);fsync_dir(root)
        finally:
            if new.exists():
                # Failed copy can leave zero-byte partial files; refuse reuse
                # and remove only exact owned regular files, never other paths.
                private_directory(new)
                for p in new.iterdir():
                    st=p.lstat()
                    require(p.name in CACHE_FILES and stat.S_ISREG(st.st_mode) and not p.is_symlink() and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o600 and st.st_nlink==1, 'unexpected partial cache path')
                    p.unlink()
                new.rmdir()
            if retired is not None and retired.exists() and not old.exists():
                os.rename(retired,old);fsync_dir(root)
