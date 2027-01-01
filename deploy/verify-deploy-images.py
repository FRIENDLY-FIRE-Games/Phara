#!/usr/bin/env python3
"""Derive release image identity from verified docker-save archives, then reuse
only exact content-addressed daemon images. No archive member is extracted.
"""
import argparse
import hashlib
import json
import os
import selectors
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys
import tarfile
import time

CHUNK = 1 << 20
MAX_ARCHIVE = 1 << 30
MAX_TAR_BYTES = 4 << 30
MAX_MEMBERS = 4096
MAX_METADATA = 1 << 20
MAX_LAYERS = 128
RECEIPT = 'phara-deploy-identities.json'
ARCHIVES = {'app': 'phara-image.tar.gz', 'backup': 'phara-backup-image.tar.gz'}
REPOS = {'app': 'phara', 'backup': 'phara-backup'}
REVISION = 'org.opencontainers.image.revision'
OCI_MANIFEST = 'application/vnd.oci.image.manifest.v1+json'
DOCKER_MANIFEST = 'application/vnd.docker.distribution.manifest.v2+json'
MANIFEST_TYPES = {OCI_MANIFEST, DOCKER_MANIFEST}
CONFIG_TYPES = {'application/vnd.oci.image.config.v1+json', 'application/vnd.docker.container.image.v1+json'}
LAYER_TYPES = {'application/vnd.oci.image.layer.v1.tar', 'application/vnd.oci.image.layer.v1.tar+gzip',
               'application/vnd.oci.image.layer.v1.tar+zstd', 'application/vnd.docker.image.rootfs.diff.tar',
               'application/vnd.docker.image.rootfs.diff.tar.gzip'}

HEX = re.compile(r'[0-9a-f]{64}')
DIGEST = re.compile(r'sha256:[0-9a-f]{64}')
SHA = re.compile(r'(?:[0-9a-f]{40}|[0-9a-f]{64})')
ID = re.compile(r'[1-9][0-9]{0,20}')
CONFIG_PATH = re.compile(r'(?:blobs/sha256/([0-9a-f]{64})|([0-9a-f]{64})\.json)')
INSPECT = ('{"id":{{json .Id}},"os":{{json .Os}},"architecture":{{json .Architecture}},'
           '"user":{{json .Config.User}},"revision":{{json (index .Config.Labels "org.opencontainers.image.revision")}},'
           '"rootfsType":{{json .RootFS.Type}},"diffIds":{{json .RootFS.Layers}}}')


class Invalid(Exception):
    pass

class RebuildMismatch(Exception):
    """Only bounded local output demonstrably different from the archive bytes."""


def require(ok, message):
    if not ok:
        raise Invalid(message)


def unique_pairs(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, 'duplicate JSON key')
        result[key] = value
    return result


def read_json(raw):
    return json.loads(raw, object_pairs_hook=unique_pairs)


def regular(path, ceiling):
    require(path.is_file() and not path.is_symlink() and 0 < path.stat().st_size <= ceiling,
            'invalid deployment input file')
    return path


def archive_hash(path):
    sha = hashlib.sha256()
    count = 0
    with regular(path, MAX_ARCHIVE).open('rb') as stream:
        while data := stream.read(CHUNK):
            count += len(data)
            require(count <= MAX_ARCHIVE, 'image archive exceeds size limit')
            sha.update(data)
    return sha.hexdigest(), count


def canonical(name, directory=False):
    # Docker tar may use one conventional ./ prefix and trailing directory slash.
    require(isinstance(name, str),'invalid image archive member name')
    if name.startswith('./'):
        name = name[2:]
    if directory:
        name = name.rstrip('/')
        if name in ('', '.'):
            return ''
    require(isinstance(name, str) and 0 < len(name) <= 512 and
            not name.startswith('/') and '\\' not in name and
            all(32 <= ord(ch) < 127 for ch in name) and
            all(part not in ('', '.', '..') for part in name.split('/')) and
            str(PurePosixPath(name)) == name, 'invalid image archive member name')
    return name


def digest_filename(name):
    result = CONFIG_PATH.fullmatch(name)
    return (result.group(1) or result.group(2)) if result else ''


def image_config(raw, config_name, commit, layers):
    sha = hashlib.sha256(raw).hexdigest()
    require(sha == digest_filename(config_name), 'image config digest/name mismatch')
    config = read_json(raw)
    require(isinstance(config, dict) and config.get('os') == 'linux' and config.get('architecture') == 'amd64',
            'unexpected image platform')
    settings, rootfs = config.get('config'), config.get('rootfs')
    require(isinstance(settings, dict) and settings.get('User') == '10001:10001' and
            isinstance(settings.get('Labels'), dict) and settings['Labels'].get(REVISION) == commit,
            'image source revision or runtime identity mismatch')
    require(isinstance(rootfs, dict) and rootfs.get('type') == 'layers', 'invalid image root filesystem')
    diffs = rootfs.get('diff_ids')
    require(isinstance(diffs, list) and 1 <= len(diffs) <= MAX_LAYERS and len(diffs) == len(layers) and
            all(isinstance(item, str) and DIGEST.fullmatch(item) for item in diffs), 'invalid image ordered diff IDs')
    return {'id': 'sha256:' + sha, 'os': 'linux', 'architecture': 'amd64', 'user': '10001:10001',
            'revision': commit, 'rootfsType': 'layers', 'diffIds': diffs}


def descriptor(value, types):
    require(isinstance(value, dict) and isinstance(value.get('mediaType'), str) and value['mediaType'] in types and
            isinstance(value.get('digest'), str) and DIGEST.fullmatch(value['digest']) and
            type(value.get('size')) is int and 0 < value['size'] <= MAX_TAR_BYTES,
            'invalid OCI content descriptor')
    return {key: value[key] for key in ('mediaType', 'digest', 'size')}


def blob_path(digest):
    return 'blobs/sha256/' + digest.removeprefix('sha256:')


def verify_oci_manifest(index, blobs, documents, config_name, layers, tag, config_id):
    # Old docker-save format has no OCI index. Only the exact config ID can be
    # proven on an old/classic daemon, never a manifest ID invented from inspect.
    if index is None:
        require(not config_name.startswith('blobs/sha256/'), 'modern image archive lacks OCI index')
        return None
    require(isinstance(index, dict) and index.get('schemaVersion') == 2 and
            isinstance(index.get('manifests'), list) and len(index['manifests']) == 1,
            'ambiguous OCI image index')
    selected = index['manifests'][0]
    manifest_ref = descriptor(selected, MANIFEST_TYPES)
    annotations = selected.get('annotations', {})
    require(isinstance(annotations, dict), 'invalid OCI index annotations')
    named = annotations.get('io.containerd.image.name')
    ref = annotations.get('org.opencontainers.image.ref.name')
    require(named is None or named in (tag, 'docker.io/library/' + tag),
            'OCI image name differs from release tag')
    require(ref is None or ref in (tag, tag.split(':', 1)[1]), 'OCI image ref differs from release tag')
    name = blob_path(manifest_ref['digest'])
    require(blobs.get(name) == manifest_ref['size'] and name in documents,
            'OCI manifest blob missing or digest/size mismatch')
    manifest = documents[name]
    require(manifest.get('schemaVersion') == 2 and manifest.get('mediaType', manifest_ref['mediaType']) == manifest_ref['mediaType'] and
            isinstance(manifest.get('layers'), list) and len(manifest['layers']) == len(layers),
            'invalid OCI image manifest')
    config = descriptor(manifest.get('config'), CONFIG_TYPES)
    require(config['digest'] == config_id and blob_path(config['digest']) == config_name and
            blobs.get(config_name) == config['size'], 'OCI manifest config differs from verified release config')
    for layer, actual_path in zip(manifest['layers'], layers):
        linked = descriptor(layer, LAYER_TYPES)
        require(blob_path(linked['digest']) == canonical(actual_path) and
                blobs.get(canonical(actual_path)) == linked['size'],
                'OCI manifest ordered layer linkage mismatch')
    return manifest_ref


def derive_image(path, kind, commit, expected_sha):
    sha, count = archive_hash(path)
    require(sha == expected_sha, 'image archive digest mismatch')
    manifest = None
    index = None
    candidates = {}
    documents = {}
    blobs = {}
    regular_names = set()
    seen = set()
    total = 0
    members = 0
    # One streaming pass; bounded JSON candidates only (modern blob or legacy
    # config path); layer streams are skipped, not extracted or held in memory.
    with tarfile.open(path, 'r|gz') as archive:
        for entry in archive:
            members += 1
            require(members <= MAX_MEMBERS and (entry.isfile() or entry.isdir()), 'invalid image archive entry')
            name = canonical(entry.name, entry.isdir())
            require(name not in seen, 'duplicate image archive member')
            seen.add(name)
            if entry.isdir():
                require(entry.size == 0, 'invalid image directory')
                continue
            regular_names.add(name)
            total += entry.size
            require(0 <= entry.size <= MAX_TAR_BYTES and total <= MAX_TAR_BYTES, 'image archive expansion exceeds limit')
            if name == 'manifest.json':
                require(0 < entry.size <= MAX_METADATA, 'invalid image manifest size')
                manifest = read_json(archive.extractfile(entry).read(MAX_METADATA + 1))
            elif name == 'index.json':
                require(0 < entry.size <= MAX_METADATA, 'invalid OCI index size')
                index = read_json(archive.extractfile(entry).read(MAX_METADATA + 1))
                require(isinstance(index, dict), 'invalid OCI image index')
            elif name.startswith('blobs/sha256/') and digest_filename(name):
                expected = digest_filename(name)
                digest = hashlib.sha256()
                stream = archive.extractfile(entry)
                raw = None
                if 0 < entry.size <= MAX_METADATA:
                    raw = stream.read(MAX_METADATA + 1)
                    digest.update(raw)
                else:
                    while data := stream.read(CHUNK):
                        digest.update(data)
                require(digest.hexdigest() == expected, 'OCI blob content digest mismatch')
                blobs[name] = entry.size
                if raw and raw.lstrip().startswith(b'{'):
                    try:
                        value = read_json(raw)
                    except (Invalid, ValueError, UnicodeError):
                        continue
                    if isinstance(value, dict) and 'rootfs' in value and 'config' in value:
                        require(len(candidates) < 8, 'too many image config candidates')
                        candidates[name] = raw
                    if isinstance(value, dict) and 'schemaVersion' in value and 'config' in value and 'layers' in value:
                        require(len(documents) < 8, 'too many OCI manifest candidates')
                        documents[name] = value
            elif digest_filename(name) and 0 < entry.size <= MAX_METADATA:
                raw = archive.extractfile(entry).read(MAX_METADATA + 1)
                if raw.lstrip().startswith(b'{'):
                    try:
                        value = read_json(raw)
                    except (Invalid, ValueError, UnicodeError):
                        continue
                    if isinstance(value, dict) and 'rootfs' in value and 'config' in value:
                        require(len(candidates) < 8, 'too many image config candidates')
                        candidates[name] = raw
    require(isinstance(manifest, list) and len(manifest) == 1 and isinstance(manifest[0], dict),
            'image archive must contain one manifest entry')
    entry = manifest[0]
    tag = REPOS[kind] + ':' + commit
    require(entry.get('RepoTags') == [tag], 'image archive has unexpected tags')
    config_name = canonical(entry.get('Config', ''))
    layers = entry.get('Layers')
    require(config_name in candidates and isinstance(layers, list) and 1 <= len(layers) <= MAX_LAYERS and
            all(isinstance(item, str) and canonical(item) in regular_names and canonical(item) != config_name for item in layers),
            'image archive manifest/config/layers mismatch')
    identity = image_config(candidates[config_name], config_name, commit, layers)
    manifest_ref = verify_oci_manifest(index, blobs, documents, config_name, layers, tag, identity['id'])
    return {'archiveSha256': sha, 'archiveBytes': count, 'tag': tag,
            'identity': identity, 'manifest': manifest_ref}


def artifact_record(run, attempt, artifact, digest):
    require(all(isinstance(x, str) and ID.fullmatch(x) for x in (run, attempt, artifact)) and
            isinstance(digest, str) and HEX.fullmatch(digest), 'invalid deployment artifact identity')
    return {'run': run, 'buildAttempt': attempt, 'id': artifact, 'sha256': digest}


def derive(stage, commit, app_sha, backup_sha, run, attempt, artifact, digest):
    require(SHA.fullmatch(commit) and HEX.fullmatch(app_sha) and HEX.fullmatch(backup_sha), 'invalid release identity')
    record = {'format': 2, 'sourceSha': commit, 'artifact': artifact_record(run, attempt, artifact, digest), 'images': {}}
    for kind, expected in (('app', app_sha), ('backup', backup_sha)):
        record['images'][kind] = derive_image(stage / ARCHIVES[kind], kind, commit, expected)
    require(sum(v['archiveBytes'] for v in record['images'].values()) <= MAX_ARCHIVE, 'image pair exceeds archive limit')
    with (stage / RECEIPT).open('xb') as output:
        output.write((json.dumps(record, sort_keys=True, separators=(',', ':')) + '\n').encode())


def receipt_records(stage, commit):
    require(SHA.fullmatch(commit), 'invalid release source SHA')
    raw = regular(stage / RECEIPT, MAX_METADATA).read_bytes()
    receipt = read_json(raw)
    require(isinstance(receipt, dict) and set(receipt) == {'format', 'sourceSha', 'artifact', 'images'} and
            type(receipt['format']) is int and receipt['format'] == 2 and receipt['sourceSha'] == commit and
            isinstance(receipt['artifact'], dict) and isinstance(receipt['images'], dict) and
            set(receipt['images']) == set(ARCHIVES), 'invalid release image identity receipt')
    art = receipt['artifact']
    require(set(art) == {'run', 'buildAttempt', 'id', 'sha256'} and
            art == artifact_record(art['run'], art['buildAttempt'], art['id'], art['sha256']), 'invalid receipt artifact')
    for kind, record in receipt['images'].items():
        require(isinstance(record, dict) and set(record) == {'archiveSha256', 'archiveBytes', 'tag', 'identity', 'manifest'} and
                record['tag'] == REPOS[kind] + ':' + commit and isinstance(record['archiveSha256'], str) and
                HEX.fullmatch(record['archiveSha256']) and type(record['archiveBytes']) is int and
                0 < record['archiveBytes'] <= MAX_ARCHIVE and isinstance(record['identity'], dict), 'invalid receipt image')
        identity = record['identity']
        require(set(identity) == {'id', 'os', 'architecture', 'user', 'revision', 'rootfsType', 'diffIds'} and
                identity['os'] == 'linux' and identity['architecture'] == 'amd64' and identity['user'] == '10001:10001' and
                identity['revision'] == commit and identity['rootfsType'] == 'layers' and
                isinstance(identity['id'], str) and DIGEST.fullmatch(identity['id']) and
                isinstance(identity['diffIds'], list) and 1 <= len(identity['diffIds']) <= MAX_LAYERS and
                all(isinstance(x, str) and DIGEST.fullmatch(x) for x in identity['diffIds']), 'invalid receipt config identity')
        if record['manifest'] is not None:
            require(record['manifest'] == descriptor(record['manifest'], MANIFEST_TYPES) and
                    record['manifest']['digest'] != identity['id'], 'invalid receipt manifest identity')
    require(sum(v['archiveBytes'] for v in receipt['images'].values()) <= MAX_ARCHIVE, 'image pair exceeds archive limit')
    return receipt['images']


def verified_receipt(stage, commit):
    records = receipt_records(stage, commit)
    for kind, record in records.items():
        # Exact original bytes remain mandatory, including for current retries.
        require(archive_hash(stage / ARCHIVES[kind]) == (record['archiveSha256'], record['archiveBytes']),
                'transported image archive differs from verified artifact')
    return records


def inspect_image(tag, runner=subprocess.run):
    result = runner(['docker', 'image', 'inspect', '--format', INSPECT, tag], capture_output=True, timeout=30)
    if result.returncode == 0:
        require(0 < len(result.stdout) <= MAX_METADATA, 'invalid daemon image identity')
        return read_json(result.stdout)
    # A daemon/permission/inspection error is not proof of absence. Require a
    # separate successful exact-tag listing that has no matching image at all.
    present = runner(['docker', 'image', 'ls', '--filter', 'reference=' + tag, '--format', '{{.Repository}}:{{.Tag}}'],
                     capture_output=True, timeout=30)
    require(present.returncode == 0 and not present.stdout.strip(), 'cannot prove image tag is absent')
    return None


def matches_identity(record, actual, runner=subprocess.run):
    expected = record['identity']
    # Docker's classic image store uses the exact immutable config digest.
    if actual == expected:
        return True
    # Docker 29's containerd image store uses the OCI manifest digest instead.
    # This is not a fallback to similar fields: the manifest's exact bytes were
    # authenticated from the archive and linked to this config and ordered layers.
    manifest = record['manifest']
    if manifest is None or actual != {**expected, 'id': manifest['digest']}:
        return False
    result = runner(['docker', 'image', 'inspect', '--format', '{{json .Descriptor}}', record['tag']],
                    capture_output=True, timeout=30)
    if result.returncode != 0 or not 0 < len(result.stdout) <= MAX_METADATA:
        return False
    try:
        # Descriptor is corroboration only, never the trusted source of the ID.
        return descriptor(read_json(result.stdout), MANIFEST_TYPES) == manifest
    except (Invalid, ValueError, TypeError):
        return False


def ensure(stage, commit, runner=subprocess.run):
    records = verified_receipt(stage, commit)
    missing = []
    # Inspect the entire pair first. Never overwrite an unexpected tag, even
    # if another member is absent. Same-source rebuilds may differ in bytes.
    for kind in ARCHIVES:
        record = records[kind]
        actual = inspect_image(record['tag'], runner)
        if actual is None:
            missing.append(kind)
        else:
            require(matches_identity(record, actual, runner), 'existing deployment image identity mismatch')
    for kind in missing:
        print('Loading verified ' + kind + ' image')
        result = runner(['docker', 'image', 'load', '--input', str(stage / ARCHIVES[kind])], capture_output=True, timeout=600)
        require(result.returncode == 0, 'verified image load failed')
    for kind in ARCHIVES:
        record = records[kind]
        require(matches_identity(record, inspect_image(record['tag'], runner), runner), 'final deployment image identity mismatch')
        if kind not in missing:
            print('Reusing exact verified ' + kind + ' image')


def verify_present(stage, commit, runner=subprocess.run):
    # Idempotent verification only. Missing or divergent tags refuse; there is
    # deliberately no image load, replacement, cleanup or same-source guess.
    records = verified_receipt(stage, commit)
    for kind in ARCHIVES:
        record = records[kind]
        actual = inspect_image(record['tag'], runner)
        require(actual is not None and matches_identity(record, actual, runner), 'current deployment image identity mismatch')


def _local_save(tag, path, expected, deadline, popen=subprocess.Popen):
    """Bound the original full-mode docker-save | gzip stream, no import.

    Use the original producer compression command. Differing serialization is
    common across daemon versions; exact size AND hash, not similar layers,
    are the only acceptance criteria. Abort immediately at the byte ceiling.
    """
    source = compressed = None
    count = 0
    try:
        source = popen(['docker', 'image', 'save', tag], stdout=subprocess.PIPE,
                       stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        compressed = popen(['gzip'], stdin=source.stdout, stdout=subprocess.PIPE,
                           stderr=subprocess.DEVNULL)
        source.stdout.close()
        with path.open('xb') as output, selectors.DefaultSelector() as selector:
            selector.register(compressed.stdout, selectors.EVENT_READ)
            digest = hashlib.sha256()
            while True:
                left = deadline - time.monotonic()
                require(left > 0 and selector.select(left), 'local archive reconstruction timed out')
                data = os.read(compressed.stdout.fileno(), CHUNK)
                if not data:
                    break
                count += len(data)
                if count > expected['archiveBytes']:
                    raise RebuildMismatch('local serialization exceeded exact archive bytes')
                digest.update(data)
                output.write(data)
            for process in (compressed, source):
                left = deadline - time.monotonic()
                require(left > 0 and process.wait(timeout=left) == 0, 'local archive reconstruction failed')
            if (digest.hexdigest(), count) != (expected['archiveSha256'], expected['archiveBytes']):
                raise RebuildMismatch('local archive is not the original artifact bytes')
    finally:
        # Explicitly reap both children before any controlled fallback, even on
        # timeout, a byte-ceiling refusal, or another error. No background save.
        for process in (compressed, source):
            if process is not None and process.poll() is None:
                try:
                    process.kill()
                except ProcessLookupError:
                    pass
        for process in (compressed, source):
            if process is not None:
                process.wait(timeout=5)
                if process.stdout is not None:
                    process.stdout.close()


def rebuild_present(stage, commit, receipt_pin, runner=subprocess.run, save=_local_save):
    """Current retry staging only. Caller holds the original release mutex.

    Do not infer identity from tags or relabel an old image. Prove the whole
    exact installed pair before either save. Then recreate the original
    authenticated archive bytes; ordinary verification is still mandatory.
    """
    require(HEX.fullmatch(receipt_pin) and hashlib.sha256(regular(stage / RECEIPT, MAX_METADATA).read_bytes()).hexdigest() == receipt_pin,
            'local reconstruction receipt digest mismatch')
    records = receipt_records(stage, commit)
    for kind, record in records.items():
        require(not os.path.lexists(stage / ARCHIVES[kind]), 'local reconstruction archive path already exists')
        actual = inspect_image(record['tag'], runner)
        require(actual is not None and matches_identity(record, actual, runner), 'current deployment image identity mismatch')
    deadline = time.monotonic() + 90
    for kind, record in records.items():
        save(record['tag'], stage / ARCHIVES[kind], record, deadline)
        if archive_hash(stage / ARCHIVES[kind]) != (record['archiveSha256'], record['archiveBytes']):
            raise RebuildMismatch('local archive is not the original artifact bytes')
    verify_present(stage, commit, runner)

def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest='operation', required=True)
    for action in ('derive', 'ensure', 'verify-present', 'rebuild-present'):
        command = sub.add_parser(action)
        command.add_argument('stage', type=Path)
        command.add_argument('commit')
        if action == 'rebuild-present':
            command.add_argument('receipt_pin')
        if action == 'derive':
            for key in ('app_sha', 'backup_sha', 'run', 'attempt', 'artifact', 'digest'):
                command.add_argument(key)
    args = parser.parse_args()
    try:
        if args.operation == 'derive':
            derive(args.stage, args.commit, args.app_sha, args.backup_sha, args.run, args.attempt, args.artifact, args.digest)
        elif args.operation == 'ensure':
            ensure(args.stage, args.commit)
        elif args.operation == 'rebuild-present':
            rebuild_present(args.stage, args.commit, args.receipt_pin)
        else:
            verify_present(args.stage, args.commit)
    except RebuildMismatch:
        # Only exact local serialization mismatch can request a full upload.
        print("Local bytes differ; original archive transfer required.", file=sys.stderr)
        return 10
    except (Invalid, OSError, ValueError, TypeError, KeyError, tarfile.TarError, EOFError, subprocess.SubprocessError) as error:
        # Fixed diagnostics only; never print Docker output, archive JSON or paths.
        print('Deployment image identity refused: ' + (str(error) if isinstance(error, Invalid) else 'invalid or unavailable input'), file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())
