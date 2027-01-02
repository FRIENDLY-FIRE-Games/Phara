#!/usr/bin/env python3
"""Review-only cross-run server artifact admission. No CLI, SSH, or workflow registration."""
import hashlib
import importlib.util
import json
from pathlib import Path
import re
import shutil
import stat
import zipfile

_spec = importlib.util.spec_from_file_location('image_identity', Path(__file__).with_name('verify-deploy-images.py'))
image = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(image)
REPO, REPO_ID = 'FRIENDLY-FIRE-Games/Phara', 1480755663
WORKFLOW = '.github/workflows/deploy-vps.yml'
SHA = re.compile(r'(?:[a-f0-9]{40}|[a-f0-9]{64})')
HEX = re.compile(r'[a-f0-9]{64}')
MAX = 1 << 30
SMALL = 1 << 20

def need(ok, message):
    if not ok:
        raise ValueError(message)

def canonical(value):
    return (json.dumps(value, sort_keys=True, separators=(',', ':')) + '\n').encode()

def sha(raw):
    return hashlib.sha256(raw).hexdigest()

def positive(v):
    return type(v) is int and 0 < v <= 9007199254740991

def hexstr(v, pattern=HEX):
    return isinstance(v, str) and pattern.fullmatch(v) is not None

def exact_repo(row):
    return isinstance(row, dict) and row.get('id') == REPO_ID and row.get('full_name') == REPO

def identity(pin, io):
    # io is an independently authenticated read-only Git/GitHub observer. The
    # future protected workflow must not accept caller-supplied metadata JSON.
    need(io.main() == io.head() == pin['source'] and io.tree(pin['source']) == pin['tree'], 'current main or tree drift')
    c = io.commit(pin['source'])
    need(c.get('sha') == pin['source'] and c.get('tree', {}).get('sha') == pin['tree'] and
         c.get('verification', {}).get('verified') is True and c['verification'].get('reason') == 'valid', 'unsigned source or tree mismatch')

def run_check(pin, io, run_id, attempt, event):
    r = io.run_attempt(run_id, attempt)
    need(r.get('id') == run_id and r.get('run_attempt') == attempt and r.get('path') == WORKFLOW and
         exact_repo(r.get('repository')) and exact_repo(r.get('head_repository')) and
         r.get('head_branch') == 'main' and r.get('head_sha') == pin['source'] and r.get('event') == event and
         r.get('status') == 'completed' and r.get('conclusion') == 'success', 'original run identity or result mismatch')
    p = io.jobs(run_id, attempt)
    jobs = p.get('jobs')
    need(isinstance(jobs, list) and p.get('total_count') == len(jobs) <= 100 and len(jobs) > 0 and
         len({j.get('id') for j in jobs}) == len(jobs) and len({j.get('name') for j in jobs}) == len(jobs), 'ambiguous job page')
    return jobs

def exact_job(jobs, name, pin, run_id, attempt, required):
    hits = [j for j in jobs if j.get('name') == name]
    need(len(hits) == 1, 'required job missing or duplicate')
    j = hits[0]
    need(positive(j.get('id')) and j.get('run_id') == run_id and j.get('run_attempt') == attempt and
         j.get('head_sha') == pin['source'] and j.get('status') == 'completed' and j.get('conclusion') == 'success', 'required job was not successful')
    steps = j.get('steps')
    need(isinstance(steps, list) and 0 < len(steps) <= 100, 'required steps absent')
    for name in required:
        matches = [s for s in steps if s.get('name') == name]
        need(len(matches) == 1 and matches[0].get('status') == 'completed' and matches[0].get('conclusion') == 'success', 'required step was not successful')
    return j['id']

def artifact(pin, io, artifact_id, digest, run_id, name, maximum):
    a = io.artifact(artifact_id)
    w = a.get('workflow_run', {})
    need(a.get('id') == artifact_id and a.get('name') == name and a.get('digest') == 'sha256:' + digest and
         a.get('expired') is False and positive(a.get('size_in_bytes')) and a['size_in_bytes'] <= maximum and
         w.get('id') == run_id and w.get('repository_id') == REPO_ID and w.get('head_repository_id') == REPO_ID and
         w.get('head_branch') == 'main' and w.get('head_sha') == pin['source'], 'artifact identity, size or expiry mismatch')

def zip_members(path, digest, expected, maximum):
    p = Path(path)
    need(p.is_file() and not p.is_symlink() and 0 < p.stat().st_size <= maximum and image.archive_hash(p)[0] == digest, 'artifact archive digest or size mismatch')
    z = zipfile.ZipFile(p, 'r')
    try:
        entries = z.infolist()
        need(len(entries) == len(expected) and {e.filename for e in entries} == set(expected), 'unexpected artifact entries')
        need(all(not e.is_dir() and stat.S_IFMT(e.external_attr >> 16) in (0, stat.S_IFREG) and not e.flag_bits & 1 and
                 0 < e.file_size <= maximum for e in entries) and sum(e.file_size for e in entries) <= maximum, 'unsafe artifact entry')
        return z
    except Exception:
        z.close()
        raise

def producer(pin, io, archive_zip, receipt_zip, stage):
    """Return canonical admission evidence after independent original image derivation.
    Stage is an absent disposable directory on a fresh isolated runner."""
    fields = {'source','tree','run','attempt','artifactId','artifactSHA256','receiptId','receiptArtifactSHA256','receiptSHA256'}
    need(isinstance(pin, dict) and set(pin) == fields and all(hexstr(pin[k], SHA) for k in ('source','tree')) and
         all(hexstr(pin[k]) for k in ('artifactSHA256','receiptArtifactSHA256','receiptSHA256')) and
         all(positive(pin[k]) for k in ('run','attempt','artifactId','receiptId')) and pin['attempt'] < 100 and pin['artifactId'] != pin['receiptId'], 'invalid explicit producer pin')
    identity(pin, io)
    jobs = run_check(pin, io, pin['run'], pin['attempt'], 'push')
    job_id = exact_job(jobs, 'build', pin, pin['run'], pin['attempt'], (
        'Build release (no deployment credentials)', 'Build-only exact official artifact receipt (no deployment credentials)'))
    need(all(j.get('name') != 'deploy' or j.get('conclusion') == 'skipped' for j in jobs), 'producer must remain build-only')
    artifact(pin, io, pin['artifactId'], pin['artifactSHA256'], pin['run'], f"phara-deploy-{pin['attempt']}", MAX)
    artifact(pin, io, pin['receiptId'], pin['receiptArtifactSHA256'], pin['run'], f"phara-maintenance-receipt-{pin['attempt']}", SMALL)
    with zip_members(receipt_zip, pin['receiptArtifactSHA256'], [image.RECEIPT], SMALL) as z:
        original = z.read(image.RECEIPT)
    need(sha(original) == pin['receiptSHA256'], 'original receipt bytes mismatch')
    record = image.read_json(original)
    need(record.get('format') == 2 and record.get('sourceSha') == pin['source'] and
         record.get('artifact') == image.artifact_record(str(pin['run']), str(pin['attempt']), str(pin['artifactId']), pin['artifactSHA256']) and
         set(record.get('images', {})) == set(image.ARCHIVES), 'original receipt identity mismatch')
    stage = Path(stage)
    stage.mkdir(mode=0o700, exist_ok=False)
    with zip_members(archive_zip, pin['artifactSHA256'], list(image.ARCHIVES.values()), MAX) as z:
        for name in image.ARCHIVES.values():
            with z.open(name) as src, (stage / name).open('xb') as dst:
                shutil.copyfileobj(src, dst, 1 << 20)
    # This derives from the actual archive contents, not caller or receipt metadata.
    image.derive(stage, pin['source'], record['images']['app']['archiveSha256'], record['images']['backup']['archiveSha256'],
                 str(pin['run']), str(pin['attempt']), str(pin['artifactId']), pin['artifactSHA256'])
    need((stage / image.RECEIPT).read_bytes() == original, 'independently derived receipt differs')
    image.verified_receipt(stage, pin['source'])
    identity(pin, io)
    # Existing producer format has no archive-mode provenance. Always select
    # original full archive transfer; never infer/enable delta from legacy metadata.
    return {'format': 1, 'kind': 'server-producer-admission', 'repo': REPO, 'producerJob': job_id, **pin, 'transferMode': 'full'}

def consumption(original_pin, deploy_pin, io, archive_zip, receipt_zip, stage, proof_zip):
    """Future release consumer: require actual deployment, never producer alone.
    Consumption receipt must be emitted by the protected runner AFTER HTTPS."""
    admission = producer(original_pin, io, archive_zip, receipt_zip, stage)
    need(isinstance(deploy_pin, dict) and set(deploy_pin) == {'run','attempt','artifactId','artifactSHA256','receiptSHA256'} and
         all(positive(deploy_pin[k]) for k in ('run','attempt','artifactId')) and deploy_pin['attempt'] < 100 and
         deploy_pin['run'] != admission['run'] and deploy_pin['artifactId'] not in (admission['artifactId'], admission['receiptId']) and
         all(hexstr(deploy_pin[k]) for k in ('artifactSHA256','receiptSHA256')), 'invalid explicit deploy consumption pin')
    identity(admission, io)
    jobs = run_check(admission, io, deploy_pin['run'], deploy_pin['attempt'], 'workflow_dispatch')
    exact_job(jobs, 'deploy', admission, deploy_pin['run'], deploy_pin['attempt'], (
        'Verify exact post-maintenance 74/13 controller sources before SSH', 'Verify original producer artifact on a fresh runner',
        'Deploy over SSH', 'Check public HTTPS', 'Upload exact deployment consumption receipt'))
    artifact(admission, io, deploy_pin['artifactId'], deploy_pin['artifactSHA256'], deploy_pin['run'],
             f"phara-deploy-consumption-{deploy_pin['attempt']}", SMALL)
    with zip_members(proof_zip, deploy_pin['artifactSHA256'], ['phara-deploy-consumption.json'], SMALL) as z:
        raw = z.read('phara-deploy-consumption.json')
    expected = {'format': 1, 'kind': 'server-deployment-consumption', 'source': admission['source'], 'tree': admission['tree'],
                'producerAdmissionSHA256': sha(canonical(admission)), 'producerRun': admission['run'], 'producerAttempt': admission['attempt'],
                'imageArtifactId': admission['artifactId'], 'imageArtifactSHA256': admission['artifactSHA256'],
                'imageReceiptSHA256': admission['receiptSHA256'], 'deployRun': deploy_pin['run'], 'deployAttempt': deploy_pin['attempt']}
    need(sha(raw) == deploy_pin['receiptSHA256'] and raw == canonical(expected), 'deployment consumption does not bind original verified producer')
    identity(admission, io)
    return expected
