#!/usr/bin/env python3
"""Hosted isolated M013 Discussions paired encrypted restore (Workspace73 unchanged)."""
import argparse,importlib.util,os,pathlib,re,signal,sys,tempfile
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[2]
s=importlib.util.spec_from_file_location('m013_previous',HERE/'run-m073-paired-hosted-review.py');prior=importlib.util.module_from_spec(s);sys.modules[s.name]=prior;s.loader.exec_module(prior)
base=prior.base;need=prior.need;sha=prior.sha;quiet=prior.quiet
P12=prior.CAT['messenger'];P13='247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd'
prior.SCHEMAS={'workspace':73,'messenger':13}
prior.CAT={**prior.CAT,'messenger':P13}
class M013(prior.M073):
    def guard_engine(self):
        need(os.environ.get('PHARA_M013_PAIR_SYNTHETIC')=='1','explicit-m013-hosted-only');prior.hosted.HostedQuiet.guard_engine(self)
    def seed_prospective(self,pair):
        super().seed_prospective(pair);self.phase='m013-exact-predecessor-and-discussions'
        self.check_messenger(pair['messenger'],12)
        qdir=ROOT/'internal/schema13/sql'
        self.query(pair['messenger'],("SET LOCAL search_path=public,pg_catalog;\nSELECT set_config('phara.discussions_m013.expected_scope','"+prior.SCOPE+"',true);\n").encode()+(qdir/'013_discussions.sql').read_bytes(),False)
        self.query(pair['messenger'],(HERE/'seed-m013-discussions.sql').read_bytes(),False)
        self.check_discussions(pair['messenger'])
    def check_messenger(self,db,version):
        qdir=ROOT/('internal/schema13/sql' if version==13 else 'internal/schema73/sql')
        need(self.ledger(db)==list(range(1,version+1)),'m013-exact-messenger-ledger')
        for n,value in [('messenger-catalog'+str(version)+'.query',P12+'|'+P13 if version==13 else P12),('messenger-quiet-catalog'+str(version)+'.query','548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec'),('messenger-acl'+str(version)+'.query','t')]:
            need(self.query(db,(qdir/n).read_bytes())==value,'m013-exact-messenger-catalogue')
    def exact73(self,pair):
        qdir=ROOT/'internal/schema73/sql';db=pair['workspace']
        need(self.ledger(db)==list(range(1,74)),'m013-exact-workspace-ledger')
        for n,value in [('owner-catalog73.query',prior.CAT['workspace']),('historical-target73-acl.query','t'),('board-target73-acl.query','t'),('prior-board-target-catalog.query','41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01')]:
            need(self.query(db,(qdir/n).read_bytes())==value,'m013-exact-workspace-catalogue')
        for n,value in [('prior-voice-m069-catalog.query','205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3'),('voice-target73-acl.query','t')]:
            need(self.query(db,b'SET search_path=public,pg_catalog;\n'+(qdir/n).read_bytes())==value,'m013-exact-prior-voice')
        self.check_messenger(pair['messenger'],13)
        return prior.CAT
    def check_discussions(self,db):
        need(self.query(db,(HERE/'verify-m013-discussions.query').read_bytes())=='t','m013-exact-follow-visibility-and-receipts')
    def encrypted_pair(self,pair,resources,root,helpers,suffix,schemas,catalogs):
        self.check_discussions(pair['messenger'])
        out=super().encrypted_pair(pair,resources,root,helpers,suffix,schemas,catalogs)
        self.check_discussions(out[0]['messenger']);self.check_discussions(pair['messenger'])
        return out
    def run(self):
        result=super().run();result['result']='actual-encrypted-73-13-paired-restore-retired-preserved-discussions';return result

def main():
    prior.identity.hosted();need(os.environ.get('PHARA_M013_PAIR_SYNTHETIC')=='1','explicit-m013-hosted-only')
    p=argparse.ArgumentParser()
    for arg in ('revision','old-source','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args();runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    need(ROOT.parent==runner/'.worktrees' and cache==ROOT.parent/'local-test-cache','hosted-source-cache-boundary')
    need(base.git(ROOT,'rev-parse','HEAD')==a.revision and base.HEX.fullmatch(a.revision) and not base.git(ROOT,'status','--porcelain','--untracked-files=all'),'exact-clean-review-source')
    for manifest in ('source.sha256','source.m011.sha256','source.m013.sha256'):
        for line in (HERE/manifest).read_text(encoding='ascii').splitlines():
            digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and sha((HERE/name).read_bytes())==digest,'fixture-source-pin')
    old=pathlib.Path(a.old_source).resolve(strict=True);need(old.parent==ROOT.parent and old!=ROOT and base.git(old,'rev-parse','HEAD')==prior.OLD and not base.git(old,'status','--porcelain','--untracked-files=all'),'exact-old-source')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True)
    need(archive.parent==runner and receipt.parent==runner and base.HEX.fullmatch(a.backup_receipt_sha),'hosted-fixture-artifact-path')
    with tempfile.TemporaryDirectory(prefix='.m013-schema-fixture-',dir=ROOT.parent) as temp:
        fixture=M013(cache,pathlib.Path(temp),old,archive,receipt,a.backup_receipt_sha)
        try:result=fixture.run()
        except BaseException as error:quiet.report_phase_failure(fixture,error);raise
        finally:fixture.cleanup()
        print(prior.canonical(result).decode('ascii'))
if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Hosted M013 paired fixture refused/incomplete: '+base.failure_code(e)+'; no production action')
