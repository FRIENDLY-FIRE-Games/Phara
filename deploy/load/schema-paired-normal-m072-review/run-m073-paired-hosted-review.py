#!/usr/bin/env python3
"""Hosted synthetic independent encrypted recovery of measured 73/12.
Uses the previously reviewed isolated Docker/age/receipt infrastructure.
No live access, activation, real data or ordinary migration registration.
"""
import argparse,hashlib,json,os,pathlib,re,secrets,signal,sys,tempfile
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[2]
import importlib.util
def load(name,path):
    s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
prior=load('m073_previous',HERE/'run-m011-paired-hosted-review.py')
hosted=prior.hosted;quiet=hosted.quiet;base=hosted.base;identity=hosted.identity
need=base.need;sha=base.sha;canonical=base.canonical;KINDS=base.KINDS
OLD='ffe4c61b93ba5744c28b17e692ccf68de8f1c4f29acad4e97c3134e35990dc4c'
SCOPE=quiet.SCOPE;INC=prior.FIRST_EPOCH;EPOCH='73737373-7373-4373-8373-737373737373'
SCHEMAS={'workspace':73,'messenger':12}
CAT={'workspace':'be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78','messenger':'3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85'}
class M073(prior.M011):
    def __init__(self,cache,scratch,old,archive,receipt,receipt_sha):
        base.Fixture.__init__(self,ROOT,old,cache,{})
        self.scope=SCOPE;self.tmp=scratch;self.target=ROOT;self.archive=archive;self.receipt=receipt;self.receipt_sha=receipt_sha
        self.target_helpers={n:{'path':'deploy/'+n,'sha256':sha((ROOT/'deploy'/n).read_bytes())} for n in ('backup.py','workspace-local-backup.py','messenger-backup.py')}
        for n in self.target_helpers:base.source(ROOT,self.target_helpers[n])
        stacks={}
        for k in KINDS:
            names=('backup.py','messenger-backup.py','workspace-local-backup.py') if k=='workspace' else ('backup.py','messenger-backup.py')
            stacks[k]=sha(canonical({n:self.target_helpers[n]['sha256'] for n in names}))
        self.entry={'backupStacks':{'target':stacks}};self.pairkey=secrets.token_bytes(32)
        quiet.NEW_CHANGED={k:list(v) for k,v in quiet.NEW_CHANGED.items()}
        quiet.NEW_CHANGED['workspace']+=['phara_quiet_prospective_epochs']
        quiet.NEW_CHANGED['messenger']+=['messenger_quiet_prospective_epochs','messenger_quiet_prospective_policy_fences','messenger_quiet_prospective_attempts']
    def guard_engine(self):
        need(os.environ.get('PHARA_M073_PAIR_SYNTHETIC')=='1','explicit-m073-hosted-only');hosted.HostedQuiet.guard_engine(self)
    def exact73(self,pair):
        qdir=ROOT/'internal/schema73/sql';checks={'workspace':[('owner-catalog73.query',CAT['workspace']),('historical-target73-acl.query','t'),('board-target73-acl.query','t'),('prior-board-target-catalog.query','41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01')],'messenger':[('messenger-catalog12.query',CAT['messenger']),('messenger-quiet-catalog12.query','548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec'),('messenger-acl12.query','t')]}
        for k in KINDS:
            need(self.ledger(pair[k])==list(range(1,SCHEMAS[k]+1)),'exact-73-12-ledger')
            for n,expected in checks[k]:need(self.query(pair[k],(qdir/n).read_bytes())==expected,'exact-73-12-catalogue')
        need(self.query(pair['workspace'],b'SET search_path=public,pg_catalog;\n'+(qdir/'prior-voice-m069-catalog.query').read_bytes())=='205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3','exact-prior-voice')
        need(self.query(pair['workspace'],b'SET search_path=public,pg_catalog;\n'+(qdir/'voice-target73-acl.query').read_bytes())=='t','exact-prior-voice-acl')
        return CAT
    def run(self):
        self.guard_engine();self.phase='m073-synthetic-keys'
        keys=self.vol('keys');recipients=self.vol('recipients')
        for v in (keys,recipients):self.init_vol(v,'chmod 700 /setup; chown 10001:10001 /setup')
        self.d(*self.common(),'--read-only',*self.volmount(keys,'/keys'),*self.volmount(recipients,'/recipients'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; age-keygen -o /keys/identity >/dev/null 2>&1; age-keygen -y /keys/identity > /recipients/recipients.txt')
        self.phase='m073-compile-predecessor';oldbin=self.vol('old-bin');self.build(self.old,oldbin)
        source={k:self.pg(k,'source-'+k,'postgres' if k=='workspace' else 'messenger-postgres') for k in KINDS}
        self.phase='m073-exact-predecessor'
        self.binary(source['workspace'],oldbin,'migrate',prior.OLD_APPROVALS['workspace'])
        self.query(source['workspace'],"UPDATE public.phara_platform_config SET server_scope='"+SCOPE+"' WHERE singleton AND NOT capture_enabled;",False)
        self.binary(source['messenger'],oldbin,'migrate',prior.OLD_APPROVALS['messenger']+prior.TARGET_APPROVALS)
        self.platform_reader(source['workspace'],True)
        self.query(source['workspace'],(HERE/'baseline-workspace-seed.sql').read_bytes(),False)
        self.query(source['messenger'],(HERE/'baseline-messenger-seed.sql').read_bytes(),False)
        self.query(source['workspace'],"UPDATE public.phara_presence_review_epoch SET incarnation='"+INC+"' WHERE singleton AND phase='open';",False)
        self.fixture_sql(source['workspace'],'seed-owner-synthetic.psql')
        # This previous fixture was explicitly ledger10; adapt only its gate
        # to exact 11 on a new isolated DB, not its synthetic rows.
        raw=(HERE/'seed-messenger-synthetic.psql').read_text(encoding='utf-8')
        need(raw.count('FROM messenger_schema_migrations)<>10')==1,'exact-m010-fixture-gate')
        raw=raw.replace('FROM messenger_schema_migrations)<>10','FROM messenger_schema_migrations)<>11')
        self.d('exec','-i',source['messenger']['id'],'psql','-XAtq','-v','ON_ERROR_STOP=1','-v','phara_disposable_pair=1','-v','old_epoch='+INC,'-U','phara_messenger','-d','messenger',data=raw.encode())
        self.platform_reader(source['workspace'])
        self.query(source['messenger'],"INSERT INTO public.messenger_channel_personal_preferences(membership_id,version,favorite,mute_requested) SELECT id,3,true,false FROM public.messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1 AND left_at IS NULL; INSERT INTO public.messenger_channel_info_metadata(channel_id,kind,visibility,version,header,handle) VALUES('00000000-0000-4000-8000-000000000201','text','private',4,'Synthetic M011 header','synthetic_handle');",False)
        # Exact already independently measured embedded migration bodies.
        self.phase='m073-target-embedded-ddl'
        for k,name in [('workspace','073_quiet_prospective_owner.sql'),('messenger','012_quiet_prospective_messenger.sql')]:
            self.query(source[k],(ROOT/'internal/schema73/sql'/name).read_bytes(),False)
        self.seed_prospective(source)
        self.phase='m073-attachment-seed'
        self.query(source['workspace'],"INSERT INTO phara_task_attachment_files(id,name,size,preview) VALUES('"+prior.ATTACHMENT_ID+"','Synthetic file',"+str(len(prior.ATTACHMENT_CONTENT))+",false); INSERT INTO phara_task_attachments(task_id,file_id) VALUES(1,'"+prior.ATTACHMENT_ID+"');",False)
        resources={k:self.resources('target-'+k,k,keys,recipients) for k in KINDS}
        self.d(*self.common(),'--read-only',*self.volmount(resources['workspace']['data'],'/fixture-data'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; test ! -e /fixture-data/attachments/$1; printf %s "$2" > /fixture-data/attachments/$1','fixture',prior.ATTACHMENT_ID,prior.ATTACHMENT_CONTENT.decode('ascii'))
        self.phase='m073-source-catalogue';catalog=self.exact73(source)
        restored,restored_res,pair,receipt=self.encrypted_pair(source,resources,ROOT,self.target_helpers,'target-restore',SCHEMAS,catalog)
        self.phase='m073-restored-catalogue';need(self.exact73(restored)==catalog,'restored-exact-73-12')
        self.phase='m073-restored-retirement'
        need(self.query(restored['workspace'],"SELECT (SELECT count(*)=1 FROM phara_quiet_prospective_epochs WHERE retired_at IS NOT NULL AND delivery_epoch='"+EPOCH+"') AND (SELECT count(*)=1 FROM phara_quiet_prospective_permit_epochs) AND (SELECT count(*)=1 FROM phara_quiet_prospective_fence_events) AND (SELECT phase='retired' AND incarnation<>'"+INC+"' FROM phara_presence_review_epoch WHERE singleton);")=='t','restored-owner-epoch-retirement-history')
        need(self.query(restored['messenger'],"SELECT (SELECT count(*)=1 FROM messenger_quiet_prospective_epochs WHERE retired_at IS NOT NULL AND delivery_epoch='"+EPOCH+"') AND (SELECT count(*)=1 FROM messenger_quiet_prospective_policy_fences WHERE phase='unknown') AND (SELECT count(*)=2 FROM messenger_quiet_prospective_attempts) AND (SELECT count(*)=1 FROM messenger_quiet_prospective_attempts WHERE acknowledged_at IS NOT NULL AND app_ack_sha256=decode(repeat('77',32),'hex')) AND (SELECT count(*)=1 FROM messenger_quiet_prospective_attempts WHERE unconfirmed_at IS NOT NULL AND acknowledged_at IS NULL) AND (SELECT count(*)=1 FROM messenger_quiet_prospective_fence_events);")=='t','restored-writer-epoch-retirement-history')
        return {'fixtureOnly':True,'schema':SCHEMAS,'catalogs':CAT,'pairedCiphertextBindingSHA256':pair,'independentRestoreSHA256':receipt,'result':'actual-encrypted-73-12-paired-restore-retired-preserved'}
    def seed_prospective(self,pair):
        self.phase='m073-seed-prospective'
        self.query(pair['workspace'],(HERE/'seed-m073-owner.sql').read_bytes(),False)
        self.query(pair['messenger'],(HERE/'seed-m073-messenger.sql').read_bytes(),False)

def main():
    identity.hosted();need(os.environ.get('PHARA_M073_PAIR_SYNTHETIC')=='1','explicit-m073-hosted-only')
    p=argparse.ArgumentParser()
    for arg in ('revision','old-source','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args();runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    need(ROOT.parent==runner/'.worktrees' and cache==ROOT.parent/'local-test-cache','hosted-source-cache-boundary')
    need(base.git(ROOT,'rev-parse','HEAD')==a.revision and base.HEX.fullmatch(a.revision) and not base.git(ROOT,'status','--porcelain','--untracked-files=all'),'exact-clean-review-source')
    for manifest in ('source.sha256','source.m011.sha256'):
        for line in (HERE/manifest).read_text(encoding='ascii').splitlines():
            digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and sha((HERE/name).read_bytes())==digest,'fixture-source-pin')
    old=pathlib.Path(a.old_source).resolve(strict=True);need(old.parent==ROOT.parent and old!=ROOT and base.git(old,'rev-parse','HEAD')==OLD and not base.git(old,'status','--porcelain','--untracked-files=all'),'exact-old-source')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True)
    need(archive.parent==runner and receipt.parent==runner and base.HEX.fullmatch(a.backup_receipt_sha),'hosted-fixture-artifact-path')
    with tempfile.TemporaryDirectory(prefix='.m073-schema-fixture-',dir=ROOT.parent) as temp:
        fixture=M073(cache,pathlib.Path(temp),old,archive,receipt,a.backup_receipt_sha)
        try:result=fixture.run()
        except BaseException as error:quiet.report_phase_failure(fixture,error);raise
        finally:fixture.cleanup()
        print(canonical(result).decode('ascii'))
if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Hosted M073 paired fixture refused/incomplete: '+base.failure_code(e)+'; no production action')
