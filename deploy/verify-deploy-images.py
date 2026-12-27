#!/usr/bin/env python3
"""Derive release image identity from verified docker-save archives, then reuse
only exact content-addressed daemon images. No archive member is extracted.
"""
import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import subprocess
import sys
import tarfile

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


def derive_image(path, kind, commit, expected_sha):
    sha, count = archive_hash(path)
    require(sha == expected_sha, 'image archive digest mismatch')
    manifest = None
    candidates = {}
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
    return {'archiveSha256': sha, 'archiveBytes': count, 'tag': tag,
            'identity': image_config(candidates[config_name], config_name, commit, layers)}


def artifact_record(run, attempt, artifact, digest):
    require(all(isinstance(x, str) and ID.fullmatch(x) for x in (run, attempt, artifact)) and
            isinstance(digest, str) and HEX.fullmatch(digest), 'invalid deployment artifact identity')
    return {'run': run, 'buildAttempt': attempt, 'id': artifact, 'sha256': digest}


def derive(stage, commit, app_sha, backup_sha, run, attempt, artifact, digest):
    require(SHA.fullmatch(commit) and HEX.fullmatch(app_sha) and HEX.fullmatch(backup_sha), 'invalid release identity')
    record = {'format': 1, 'sourceSha': commit, 'artifact': artifact_record(run, attempt, artifact, digest), 'images': {}}
    for kind, expected in (('app', app_sha), ('backup', backup_sha)):
        record['images'][kind] = derive_image(stage / ARCHIVES[kind], kind, commit, expected)
    require(sum(v['archiveBytes'] for v in record['images'].values()) <= MAX_ARCHIVE, 'image pair exceeds archive limit')
    with (stage / RECEIPT).open('xb') as output:
        output.write((json.dumps(record, sort_keys=True, separators=(',', ':')) + '\n').encode())


def verified_receipt(stage, commit):
    require(SHA.fullmatch(commit), 'invalid release source SHA')
    raw = regular(stage / RECEIPT, MAX_METADATA).read_bytes()
    receipt = read_json(raw)
    require(isinstance(receipt, dict) and set(receipt) == {'format', 'sourceSha', 'artifact', 'images'} and
            type(receipt['format']) is int and receipt['format'] == 1 and receipt['sourceSha'] == commit and
            isinstance(receipt['artifact'], dict) and isinstance(receipt['images'], dict) and
            set(receipt['images']) == set(ARCHIVES), 'invalid release image identity receipt')
    art = receipt['artifact']
    require(set(art) == {'run', 'buildAttempt', 'id', 'sha256'} and
            art == artifact_record(art['run'], art['buildAttempt'], art['id'], art['sha256']), 'invalid receipt artifact')
    for kind, record in receipt['images'].items():
        require(isinstance(record, dict) and set(record) == {'archiveSha256', 'archiveBytes', 'tag', 'identity'} and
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
        # Verify the original transported archive bytes on VPS; no decompression
        # and no Docker load are needed when the content-addressed image matches.
        require(archive_hash(stage / ARCHIVES[kind]) == (record['archiveSha256'], record['archiveBytes']),
                'transported image archive differs from verified artifact')
    require(sum(v['archiveBytes'] for v in receipt['images'].values()) <= MAX_ARCHIVE, 'image pair exceeds archive limit')
    return receipt['images']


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
            require(actual == record['identity'], 'existing deployment image identity mismatch')
    for kind in missing:
        print('Loading verified ' + kind + ' image')
        result = runner(['docker', 'image', 'load', '--input', str(stage / ARCHIVES[kind])], capture_output=True, timeout=600)
        require(result.returncode == 0, 'verified image load failed')
    for kind in ARCHIVES:
        record = records[kind]
        require(inspect_image(record['tag'], runner) == record['identity'], 'final deployment image identity mismatch')
        if kind not in missing:
            print('Reusing exact verified ' + kind + ' image')


def main():
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest='operation', required=True)
    for action in ('derive', 'ensure'):
        command = sub.add_parser(action)
        command.add_argument('stage', type=Path)
        command.add_argument('commit')
        if action == 'derive':
            for key in ('app_sha', 'backup_sha', 'run', 'attempt', 'artifact', 'digest'):
                command.add_argument(key)
    args = parser.parse_args()
    try:
        if args.operation == 'derive':
            derive(args.stage, args.commit, args.app_sha, args.backup_sha, args.run, args.attempt, args.artifact, args.digest)
        else:
            ensure(args.stage, args.commit)
    except (Invalid, OSError, ValueError, TypeError, KeyError, tarfile.TarError, EOFError, subprocess.SubprocessError) as error:
        # Fixed diagnostics only; never print Docker output, archive JSON or paths.
        print('Deployment image identity refused: ' + (str(error) if isinstance(error, Invalid) else 'invalid or unavailable input'), file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())
