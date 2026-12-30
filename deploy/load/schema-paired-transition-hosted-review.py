#!/usr/bin/env python3
"""Explicit disposable GitHub-hosted variant of paired fixture.

Distinct hosted guard; never spoof local Docker/Desktop identity. Exact
fixture-only backup artifact receipt from same trusted source build,
pinned Go/PG images, all fixture containers isolated after dependency warm.
"""
import argparse,hashlib,importlib.util,json,os,pathlib,re,signal,sys

def load(name,path):
    spec=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m);return m
HERE=pathlib.Path(__file__).resolve().parent
local=load('paired_local_fixture',HERE/'schema-paired-transition-local-review.py')
identity=load('paired_hosted_backup_identity',HERE/'schema-paired-hosted-backup-identity.py')
class Hosted(local.Fixture):
    def __init__(self,*args,archive,receipt,receipt_sha,**kwargs):
        super().__init__(*args,**kwargs);self.archive=archive;self.receipt=receipt;self.receipt_sha=receipt_sha
    def build_user(self,vol):
        # Host-owned 0700 cache binds are accessible to their exact owner,
        # not cap-dropped uid 0. Existing volume-only init grants no host access.
        uid,gid=os.geteuid(),os.getegid()
        local.need(uid>0 and gid>0,'hosted-build-nonroot-owner')
        for p in (self.cache,self.cache/'go-mod',self.cache/'go-build'):
            st=p.lstat();local.need(p.resolve(strict=True)==p and p.is_dir() and st.st_uid==uid and st.st_gid==gid and st.st_mode & 0o777==0o700,'hosted-build-cache-owner')
        self.init_vol(vol,f'chmod 755 /setup; chown {uid}:{gid} /setup')
        return f'{uid}:{gid}'
    def guard_engine(self):
        identity.hosted();local.need(os.environ.get('PHARA_SCHEMA_PAIRED_HOSTED_FIXTURE')=='1','explicit-hosted-only')
        local.need(self.out('context','show')=='default' and self.out('context','inspect','default','--format','{{.Endpoints.docker.Host}}')=='unix:///var/run/docker.sock','hosted-docker-context')
        info=json.loads(self.d('info','--format','{{json .}}').stdout);local.need(info.get('OSType')=='linux' and info.get('MemTotal',0)>=6*1024**3,'hosted-engine')
        for ident,repo in ((local.PG,local.PG_DIGEST),(local.GO,local.GO_DIGEST)):
            i=self.inspect('image',ident);local.need(i['Id']==ident and i['RepoDigests']==[repo] and i['Architecture']=='amd64' and i['Os']=='linux','pinned-hosted-image')
        raw=self.receipt.read_bytes();local.need(hashlib.sha256(raw).hexdigest()==self.receipt_sha and raw.endswith(b'\n'),'fixture-backup-receipt-sha')
        receipt=json.loads(raw);local.need(raw==identity.canonical(receipt)+b'\n','fixture-backup-receipt-canonical')
        revision=local.git(self.root,'rev-parse','HEAD')
        derived=identity.derive(self.root,self.archive,revision);local.need(receipt==derived,'fixture-backup-receipt-drift')
        record=receipt['record'];actual=self.inspect('image',record['tag'])
        local.need(actual['Config']['User']=='10001:10001' and actual['Config']['Labels']['phara.fixture.schema-paired']=='true','fixture-backup-label')
        # Explicit hosted artifact identity; not prior local cache identity.
        local.BACKUP=actual['Id']
def main():
    identity.hosted()
    p=argparse.ArgumentParser()
    for arg in ('old-source','target-revision','manifest','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args()
    root=HERE.parents[1];old=pathlib.Path(a.old_source).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True)
    local.need(root.parent==runner/'.worktrees' and old.parent==root.parent and cache==root.parent/'local-test-cache' and (cache/'go-mod').is_dir() and (cache/'go-build').is_dir(),'hosted-fixture-worktrees')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True)
    local.need(archive.parent==runner and receipt.parent==runner and re.fullmatch('[a-f0-9]{64}',a.backup_receipt_sha),'hosted-fixture-artifact-path')
    review=local.validate(root,old,a.target_revision,a.manifest)
    local.registered_contract(review)
    f=Hosted(root,old,cache,review,archive=archive,receipt=receipt,receipt_sha=a.backup_receipt_sha)
    try:result=f.run()
    except Exception:
        print('synthetic hosted paired fixture phase: '+f.phase,file=sys.stderr);raise
    finally:f.cleanup()
    print(local.canonical(result).decode())
if __name__=='__main__':
    def interrupted(signum,frame):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Hosted paired schema fixture refused/incomplete: '+local.failure_code(e)+'; no production action')
