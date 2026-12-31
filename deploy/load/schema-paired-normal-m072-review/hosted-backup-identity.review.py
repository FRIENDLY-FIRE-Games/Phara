#!/usr/bin/env python3
"""Verify one fixture-only backup image built by the current hosted job.

Reuse the official archive identity parser; receipt is exact content-derived
from the authenticated source build and verified daemon image, never an
assertion that a prior local Docker image ID exists here.
"""
import hashlib,importlib.util,json,os,pathlib,re,stat,subprocess,sys

PG_REF='postgres@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57'
HEX=re.compile('[a-f0-9]{64}')
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode()
def sha(raw):return hashlib.sha256(raw).hexdigest()
def need(ok):
    if not ok:raise ValueError('hosted fixture backup identity refused')
def verifier(root):
    p=root/'deploy/verify-deploy-images.py';need(p.resolve(strict=True)==p and p.is_file())
    spec=importlib.util.spec_from_file_location('fixture_image_verifier',p);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
def git(root,*args):
    return subprocess.check_output(['git','-C',str(root),*args],stderr=subprocess.DEVNULL,timeout=10).decode().strip()
def recipe_bytes(root):
    p=root/'deploy/backup.Dockerfile';need(git(root,'hash-object','--no-filters','deploy/backup.Dockerfile')==git(root,'rev-parse','HEAD:deploy/backup.Dockerfile'))
    raw=p.read_bytes();prefix=b'FROM postgres:17.12\n'
    need(raw.startswith(prefix) and raw.count(prefix)==1)
    pinned=raw.replace(prefix,b'FROM postgres:17.12@'+PG_REF.split('@')[1].encode()+b'\n',1)
    return raw,pinned
def derive(root,archive,revision):
    need(git(root,'rev-parse','HEAD')==revision and HEX.fullmatch(revision))
    raw,pinned=recipe_bytes(root);v=verifier(root);archive_sha,_=v.archive_hash(archive)
    record=v.derive_image(archive,'backup',revision,archive_sha)
    actual=v.inspect_image(record['tag'])
    need(v.matches_identity(record,actual))
    return {'format':1,'fixtureOnly':True,'revision':revision,'baseRepoDigest':PG_REF,'officialRecipeSHA256':sha(raw),'pinnedRecipeSHA256':sha(pinned),'archiveSHA256':archive_sha,'record':record}
def hosted():
    need(os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and sys.platform.startswith('linux') and not any(os.environ.get(k) for k in ('DOCKER_HOST','DOCKER_CONTEXT')))
def main():
    hosted();need(len(sys.argv)==5 and sys.argv[1] in ('recipe','derive'))
    op,source,revision,out=sys.argv[1:];root=pathlib.Path(source).resolve(strict=True);p=pathlib.Path(out)
    need(git(root,'rev-parse','HEAD')==revision and HEX.fullmatch(revision))
    if op=='recipe':
        raw,pinned=recipe_bytes(root);p.write_bytes(pinned);print(sha(pinned))
    else:
        archive=p;record=derive(root,archive,revision);sys.stdout.buffer.write(canonical(record)+b'\n')
if __name__=='__main__':
    try:main()
    except Exception:sys.exit('hosted fixture backup identity refused')
