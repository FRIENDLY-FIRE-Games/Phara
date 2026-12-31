#!/usr/bin/env python3
"""Hosted-only source adapter. No registered workflow or live service capability."""
import argparse,hashlib,importlib.util,json,os,pathlib,re,signal,sys,tempfile
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[2]
def load(name,path):
    s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
quiet=load('quiet_pair_fixture',HERE/'run-paired-review.py')
identity=load('quiet_hosted_image_identity',HERE/'hosted-backup-identity.review.py')
base=quiet.base;need=base.need
class HostedQuiet(quiet.Quiet):
    def __init__(self,cache,scratch,old,archive,receipt,receipt_sha):
        super().__init__(cache,scratch,old);self.archive=archive;self.receipt=receipt;self.receipt_sha=receipt_sha
    def build_user(self,vol):
        uid,gid=os.geteuid(),os.getegid();need(uid>0 and gid>0,'hosted-build-nonroot-owner')
        for p in (self.cache,self.cache/'go-mod',self.cache/'go-build'):
            st=p.lstat();need(p.resolve(strict=True)==p and p.is_dir() and st.st_uid==uid and st.st_gid==gid and st.st_mode & 0o777==0o700,'hosted-build-cache-owner')
        self.init_vol(vol,f'chmod 755 /setup; chown {uid}:{gid} /setup');return f'{uid}:{gid}'
    def guard_engine(self):
        identity.hosted();need(os.environ.get('PHARA_SCHEMA_PAIRED_HOSTED_FIXTURE')=='1' and os.environ.get('PHARA_QUIET_SCHEMA_SYNTHETIC')=='1','explicit-hosted-quiet-only')
        need(self.out('context','show')=='default' and self.out('context','inspect','default','--format','{{.Endpoints.docker.Host}}')=='unix:///var/run/docker.sock','hosted-docker-context')
        data=json.loads(self.d('info','--format','{{json .}}').stdout);need(data.get('OSType')=='linux' and data.get('MemTotal',0)>=6*1024**3,'hosted-engine')
        mem=re.search(r'^MemAvailable:\s+(\d+) kB$',pathlib.Path('/proc/meminfo').read_text(encoding='ascii'),re.M)
        need(mem is not None and int(mem.group(1))>=6*1024**2,'hosted-memory-headroom')
        need(not self.out('ps','-q'),'hosted-no-conflicting-containers')
        for ident,repo in ((base.PG,base.PG_DIGEST),(base.GO,base.GO_DIGEST)):
            i=self.inspect('image',ident);need(i['Id']==ident and i['RepoDigests']==[repo] and i['Architecture']=='amd64' and i['Os']=='linux','pinned-hosted-image')
        raw=self.receipt.read_bytes();need(hashlib.sha256(raw).hexdigest()==self.receipt_sha and raw.endswith(b'\n'),'fixture-backup-receipt-sha')
        receipt=json.loads(raw);need(raw==identity.canonical(receipt)+b'\n','fixture-backup-receipt-canonical')
        derived=identity.derive(ROOT,self.archive,base.git(ROOT,'rev-parse','HEAD'));need(receipt==derived,'fixture-backup-receipt-drift')
        record=receipt['record'];actual=self.inspect('image',record['tag'])
        need(actual['Config']['User']=='10001:10001' and actual['Config']['Labels']['phara.fixture.schema-paired']=='true','fixture-backup-label')
        base.BACKUP=actual['Id']

def main():
    identity.hosted();p=argparse.ArgumentParser()
    for arg in ('revision','old-source','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args();runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    need(ROOT.parent==runner/'.worktrees' and cache==ROOT.parent/'local-test-cache','hosted-source-cache-boundary')
    need(base.git(ROOT,'rev-parse','HEAD')==a.revision and base.HEX.fullmatch(a.revision) and not base.git(ROOT,'status','--porcelain','--untracked-files=all'),'exact-clean-review-source')
    for line in (HERE/'source.sha256').read_text(encoding='ascii').splitlines():
        digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and quiet.sha((HERE/name).read_bytes())==digest,'fixture-source-pin')
    old=pathlib.Path(a.old_source).resolve(strict=True);need(old.parent==ROOT.parent and old!=ROOT and base.git(old,'rev-parse','HEAD')==quiet.OLD_REVISION and not base.git(old,'status','--porcelain','--untracked-files=all'),'exact-old-source')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True)
    need(archive.parent==runner and receipt.parent==runner and base.HEX.fullmatch(a.backup_receipt_sha),'hosted-fixture-artifact-path')
    with tempfile.TemporaryDirectory(prefix='.quiet-schema-fixture-',dir=ROOT.parent) as temp:
        fixture=HostedQuiet(cache,pathlib.Path(temp),old,archive,receipt,a.backup_receipt_sha)
        try:result=fixture.run()
        except BaseException as error:
            quiet.report_phase_failure(fixture,error);raise
        finally:fixture.cleanup()
        print(quiet.canonical(result).decode('ascii'))
if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Hosted quiet paired fixture refused/incomplete: '+base.failure_code(e)+'; no production action')
