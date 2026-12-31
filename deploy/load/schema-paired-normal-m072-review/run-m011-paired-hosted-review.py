#!/usr/bin/env python3
"""One exact future Messenger11 normal encrypted-pair rehearsal, hosted only.
Reuse the reviewed M072/M010 Docker/age/receipt and isolation machinery.
No activation, deployment, production data or synthetic success record.
"""
import argparse,hashlib,hmac,importlib.util,json,os,pathlib,re,secrets,signal,sys,tempfile
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[2]
def load(name,path):
    s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
hosted=load('m011_hosted_previous',HERE/'run-paired-hosted-review.py')
quiet=hosted.quiet;base=hosted.base;identity=hosted.identity;need=base.need;sha=base.sha;canonical=base.canonical;KINDS=base.KINDS
OLD_REVISION='7590302cc26770e7afec7b3cf4a7cb053252e1d763f169596bdd08306d582de1'
OLD_SCHEMA={'workspace':72,'messenger':10};TARGET_SCHEMA={'workspace':72,'messenger':11}
PIN='7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882'
SCOPE=quiet.SCOPE;FIRST_EPOCH='72727272-7272-4272-8272-727272727287';SECOND_EPOCH='72727272-7272-4272-8272-727272727288'
ATTACHMENT_ID='A'*43;ATTACHMENT_CONTENT=b'synthetic-m011-attachment-v1';ATTACHMENT_SHA=sha(ATTACHMENT_CONTENT)
OLD_APPROVALS={'workspace':quiet.BASE_APPROVALS+('-e',quiet.TARGET_APPROVALS['workspace']),'messenger':('-e',quiet.TARGET_APPROVALS['messenger'])}
TARGET_APPROVALS=('-e','PHARA_MESSENGER_M011_APPROVAL='+PIN)
PENDING='deploy/schema-guards/m072-m011-pending-registry.json';COMPAT='deploy/schema-guards/m072-m011-normal-pending-compatibility.json'

def source_manifest(root):
    # The reviewed pending entry is source-authenticated but still NOT active.
    source=load('m011_pending_source',root/'deploy/schema-maintenance-source.py')
    registry=load('m011_pending_registry',root/'deploy/schema-maintenance-registry.py')
    draft=json.loads((root/PENDING).read_bytes());compat=json.loads((root/COMPAT).read_bytes())
    need(draft['registered'] is False and compat['normalMeasurement'] is None and not any(x['oldSchema']==OLD_SCHEMA and x['targetSchema']==TARGET_SCHEMA for x in registry.REGISTERED_TRANSITIONS),'m011-still-pending')
    entry,manifest,approvals=source.registry_entry(root,[draft['entry']],OLD_SCHEMA,TARGET_SCHEMA)
    need(len(manifest)==1 and manifest[0]['version']==11 and manifest[0]['kind']=='messenger' and manifest[0]['catalogSHA256']==PIN and source.approvals('workspace',approvals)==() and source.approvals('messenger',approvals)==TARGET_APPROVALS,'m011-exact-one-migration')
    need(compat['oldSchema']==OLD_SCHEMA and compat['targetSchema']==TARGET_SCHEMA,'m011-pending-compatibility')
    need(set(compat['oldHelpers'])==set(compat['targetHelpers'])=={'backup.py','workspace-local-backup.py','messenger-backup.py'} and compat['oldHelpers']['backup.py']==compat['targetHelpers']['backup.py'] and compat['oldHelpers']['workspace-local-backup.py']==compat['targetHelpers']['workspace-local-backup.py'] and compat['oldHelpers']['messenger-backup.py']!=compat['targetHelpers']['messenger-backup.py'],'m011-helper-only-change')
    return source,entry,compat

class M011(hosted.HostedQuiet):
    def __init__(self,cache,scratch,old,archive,receipt,receipt_sha):
        base.Fixture.__init__(self,ROOT,old,cache,{})
        self.scope=SCOPE;self.tmp=scratch;self.target=ROOT
        self.archive=archive;self.receipt=receipt;self.receipt_sha=receipt_sha
        self.source,self.entry,compat=source_manifest(ROOT)
        self.old_helpers={n:{'path':'deploy/'+n,'sha256':d} for n,d in compat['oldHelpers'].items()}
        self.target_helpers={n:{'path':'deploy/'+n,'sha256':d} for n,d in compat['targetHelpers'].items()}
        for n in self.old_helpers:base.source(old,self.old_helpers[n]);base.source(ROOT,self.target_helpers[n])
        self.pairkey=secrets.token_bytes(32)
    def guard_engine(self):
        need(os.environ.get('PHARA_M011_PAIR_SYNTHETIC')=='1','explicit-m011-hosted-only')
        super().guard_engine()
    def exact_checks(self,pair,which):
        checks=self.entry[which+'Checks'];phase=self.phase;catalogs={}
        for i,c in enumerate(checks):
            self.phase=f'{phase}-{c["kind"]}-{i+1}'
            value=self.query(pair[c['kind']],self.source.source_bytes(ROOT,c['queryPath'],c['querySHA256']),role=c['role'])
            need(value==c['expected'],'m011-exact-catalog-or-acl')
            if c['type']=='catalog':catalogs[c['queryPath']]=value
        self.phase=phase
        for k in KINDS:need(self.ledger(pair[k])==list(range(1,(OLD_SCHEMA if which=='old' else TARGET_SCHEMA)[k]+1)),'m011-exact-ledger')
        return catalogs
    def attachment_check(self,resources):
        # Read only exact fixture-owned volume, no arbitrary path or bytes logged.
        v=resources['workspace']['data']
        args=self.common()+['--read-only',*self.volmount(v,'/fixture-data',True),'--entrypoint','sh',base.BACKUP,'-ec','test -f /fixture-data/attachments/$1 && test ! -L /fixture-data/attachments/$1 && test "$(find /fixture-data/attachments -mindepth 1 -maxdepth 1 | wc -l)" = 1 && sha256sum /fixture-data/attachments/$1 | cut -d" " -f1','fixture',ATTACHMENT_ID]
        need(self.out(*args)==ATTACHMENT_SHA,'m011-exact-attachment-bytes')
    def encrypted_pair(self,pair,resources,root,helpers,suffix,schemas,catalogs):
        # Same exact prior pair algorithm, with the restored resources returned
        # so target capture cannot substitute a fresh empty attachment volume.
        exclude=quiet.NEW_CHANGED
        before={};full={};acl={};status={};restored={};targets={};target_resources={}
        self.attachment_check(resources)
        for k in KINDS:
            self.phase=suffix+'-durable-reference-'+k;before[k]=self.fingerprints(pair[k],exclude[k]);acl[k]=self.last_acl_rows
            self.phase=suffix+'-full-reference-'+k;full[k]=self.fingerprints(pair[k])
            self.phase=suffix+'-capture-'+k;point=self.backup(pair[k],resources[k],root,helpers,'create')
            self.phase=suffix+'-status-'+k;status[k]=self.backup(pair[k],resources[k],root,helpers,'status');need(status[k]['point']==point,'m011-status-point')
            need(status[k]['helperStackSHA256']==self.entry['backupStacks']['old' if schemas==OLD_SCHEMA else 'target'][k],'m011-helper-stack-receipt')
        marker=quiet.pair_marker(status,schemas,catalogs,self.pairkey)
        timestamps=[int(base.datetime.strptime(status[k]['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=base.timezone.utc).timestamp()) for k in KINDS]
        need(max(timestamps)-min(timestamps)<=1800,'m011-pair-capture-window')
        for k in KINDS:
            quiet.verify_pair(marker,status,schemas,catalogs,self.pairkey)
            self.phase=suffix+'-restore-db-'+k;targets[k]=self.pg(k,suffix+'-'+k,'restore-postgres' if k=='workspace' else 'messenger-postgres')
            self.platform_reader(targets[k],True);target_resources[k]=self.restore_resources(resources[k],suffix+'-'+k,k)
            self.phase=suffix+'-restore-helper-'+k;restored[k]=self.backup(targets[k],target_resources[k],root,helpers,'restore',status[k]['point'])
            need(all(restored[k].get(n)==v for n,v in status[k].items()) and restored[k]['isolatedRestoreVerified'] is True,'m011-restore-receipt')
            self.platform_reader(targets[k]);self.phase=suffix+'-restored-fingerprint-'+k;actual=self.fingerprints(targets[k],exclude[k])
            for i,component in enumerate(('schema','durable-rows','acl')):
                if component=='acl' and actual[i]!=before[k][i]:print(base.acl_mismatch_summary(acl[k],self.last_acl_rows),flush=True)
                need(actual[i]==before[k][i],'m011-restored-'+component+'-mismatch')
            self.phase=suffix+'-source-immutable-'+k;need(self.fingerprints(pair[k])==full[k],'m011-capture-source-mutated')
        self.attachment_check(resources);self.attachment_check(target_resources)
        return targets,target_resources,sha(canonical(marker)),sha(canonical(restored))
    def seed_m011(self,db):
        raw=(HERE/'seed-m011-synthetic.sql').read_bytes();need(b'\\i' not in raw,'m011-no-external-sql')
        self.query(db,raw,False)
    def run(self):
        self.guard_engine();self.phase='m011-synthetic-keys'
        keys=self.vol('keys');recipients=self.vol('recipients')
        for v in (keys,recipients):self.init_vol(v,'chmod 700 /setup; chown 10001:10001 /setup')
        self.d(*self.common(),'--read-only',*self.volmount(keys,'/keys'),*self.volmount(recipients,'/recipients'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; age-keygen -o /keys/identity >/dev/null 2>&1; age-keygen -y /keys/identity > /recipients/recipients.txt')
        self.phase='compile-old-72-10';oldbin=self.vol('old-bin');self.build(self.old,oldbin)
        self.phase='compile-target-72-11';targetbin=self.vol('target-bin');self.build(ROOT,targetbin)
        old={k:self.pg(k,'old-'+k,'postgres' if k=='workspace' else 'messenger-postgres') for k in KINDS}
        self.phase='m011-old-normal-workspace';self.binary(old['workspace'],oldbin,'migrate',OLD_APPROVALS['workspace'])
        self.query(old['workspace'],"UPDATE public.phara_platform_config SET server_scope='"+SCOPE+"' WHERE singleton AND NOT capture_enabled;",False)
        need(self.query(old['workspace'],'SELECT server_scope FROM public.phara_platform_config WHERE singleton;')==SCOPE,'m011-fixed-source-scope')
        self.phase='m011-old-normal-messenger';self.binary(old['messenger'],oldbin,'migrate',OLD_APPROVALS['messenger'])
        self.platform_reader(old['workspace'],True)
        self.phase='m011-old-durable-seed';self.query(old['workspace'],(HERE/'baseline-workspace-seed.sql').read_bytes(),False);self.query(old['messenger'],(HERE/'baseline-messenger-seed.sql').read_bytes(),False)
        self.query(old['workspace'],"UPDATE public.phara_presence_review_epoch SET incarnation='"+FIRST_EPOCH+"' WHERE singleton AND phase='open';",False)
        need(self.query(old['workspace'],'SELECT incarnation FROM public.phara_presence_review_epoch WHERE singleton;')==FIRST_EPOCH,'m011-old-open-epoch')
        self.fixture_sql(old['workspace'],'seed-owner-synthetic.psql');self.fixture_sql(old['messenger'],'seed-messenger-synthetic.psql',FIRST_EPOCH)
        self.platform_reader(old['workspace']);self.phase='m011-old-attachment-seed'
        self.query(old['workspace'],"INSERT INTO phara_task_attachment_files(id,name,size,preview) VALUES('"+ATTACHMENT_ID+"','Synthetic file',"+str(len(ATTACHMENT_CONTENT))+",false); INSERT INTO phara_task_attachments(task_id,file_id) VALUES(1,'"+ATTACHMENT_ID+"');",False)
        oldres={k:self.resources('pre-'+k,k,keys,recipients) for k in KINDS}
        self.d(*self.common(),'--read-only',*self.volmount(oldres['workspace']['data'],'/fixture-data'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; test ! -e /fixture-data/attachments/$1; printf %s "$2" > /fixture-data/attachments/$1','fixture',ATTACHMENT_ID,ATTACHMENT_CONTENT.decode('ascii'))
        self.phase='m011-old-catalogue';old_catalog=self.exact_checks(old,'old')
        migrated,migrated_res,oldpair,oldrestore=self.encrypted_pair(old,oldres,self.old,self.old_helpers,'old-restore',OLD_SCHEMA,old_catalog)
        self.phase='m011-old-independent-restore-verification';need(self.exact_checks(migrated,'old')==old_catalog,'m011-old-restored-catalogue')
        for k,name in (('workspace','verify-owner-restored.query'),('messenger','verify-messenger-restored.query')):need(self.query(migrated[k],(HERE/name).read_bytes())=='t','m011-old-retirement')
        self.phase='m011-unapproved-refusal';before=self.fingerprints(migrated['messenger']);self.binary(migrated['messenger'],targetbin,'migrate',assert_refusal=True,refusal_marker=b'M011 channel info migration requires separately reviewed maintenance approval');need(self.fingerprints(migrated['messenger'])==before,'m011-unapproved-mutated')
        self.phase='m011-only-normal-registered-migration';workspace_before=self.fingerprints(migrated['workspace']);self.binary(migrated['messenger'],targetbin,'migrate',TARGET_APPROVALS)
        need(self.fingerprints(migrated['workspace'])==workspace_before,'m011-workspace-changed')
        self.binary(migrated['messenger'],oldbin,'migrate',assert_refusal=True);self.binary(migrated['messenger'],targetbin,'migrate');self.binary(migrated['workspace'],targetbin,'migrate')
        self.phase='m011-target-catalogue';target_catalog=self.exact_checks(migrated,'target')
        self.phase='m011-new-durable-and-quiet-seed';self.seed_m011(migrated['messenger'])
        # Workspace remains schema72, including its already independently
        # retired owner state; a second encrypted restore must rotate it again.
        old_owner_epoch=self.query(migrated['workspace'],'SELECT incarnation FROM public.phara_presence_review_epoch WHERE singleton;')
        need(re.fullmatch('[a-f0-9-]{36}',old_owner_epoch),'m011-owner-epoch')
        postres={k:self.resources('post-'+k,k,keys,recipients) for k in KINDS};postres['workspace']['data']=migrated_res['workspace']['data']
        target,target_res,newpair,newrestore=self.encrypted_pair(migrated,postres,ROOT,self.target_helpers,'target-restore',TARGET_SCHEMA,target_catalog)
        self.phase='m011-target-independent-restore-verification';need(self.exact_checks(target,'target')==target_catalog,'m011-target-restored-catalogue')
        need(self.query(target['workspace'],(HERE/'verify-owner-restored.query').read_bytes())=='t','m011-target-owner-retirement')
        need(self.query(target['workspace'],"SELECT incarnation FROM public.phara_presence_review_epoch WHERE singleton;")!=old_owner_epoch,'m011-target-owner-fresh-retired-epoch')
        need(self.query(target['messenger'],(HERE/'verify-m011-restored.query').read_bytes())=='t','m011-target-messenger-durable-retirement')
        for k in KINDS:self.binary(target[k],targetbin,'migrate')
        self.binary(target['messenger'],oldbin,'migrate',assert_refusal=True)
        return {'format':1,'registeredSource':True,'fixtureOnly':True,'mode':'normal-registered-pair','oldRevision':OLD_REVISION,'targetRevision':base.git(ROOT,'rev-parse','HEAD'),'oldSchema':OLD_SCHEMA,'targetSchema':TARGET_SCHEMA,'oldPairSHA256':oldpair,'oldRestoreSHA256':oldrestore,'targetPairSHA256':newpair,'targetRestoreSHA256':newrestore,'measuredTargetHelpers':{n:e['sha256'] for n,e in self.target_helpers.items()},'catalogs':target_catalog,'result':'normal-registered-source-paired-recovery-complete'}

def main():
    identity.hosted();need(os.environ.get('PHARA_M011_PAIR_SYNTHETIC')=='1','explicit-m011-hosted-only')
    p=argparse.ArgumentParser()
    for arg in ('revision','old-source','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args();runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    need(ROOT.parent==runner/'.worktrees' and cache==ROOT.parent/'local-test-cache','hosted-source-cache-boundary')
    need(base.git(ROOT,'rev-parse','HEAD')==a.revision and base.HEX.fullmatch(a.revision) and not base.git(ROOT,'status','--porcelain','--untracked-files=all'),'exact-clean-review-source')
    for manifest in ('source.sha256','source.m011.sha256'):
        for line in (HERE/manifest).read_text(encoding='ascii').splitlines():
            digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and sha((HERE/name).read_bytes())==digest,'fixture-source-pin')
    old=pathlib.Path(a.old_source).resolve(strict=True);need(old.parent==ROOT.parent and old!=ROOT and base.git(old,'rev-parse','HEAD')==OLD_REVISION and not base.git(old,'status','--porcelain','--untracked-files=all'),'exact-old-source')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True)
    need(archive.parent==runner and receipt.parent==runner and base.HEX.fullmatch(a.backup_receipt_sha),'hosted-fixture-artifact-path')
    with tempfile.TemporaryDirectory(prefix='.m011-schema-fixture-',dir=ROOT.parent) as temp:
        fixture=M011(cache,pathlib.Path(temp),old,archive,receipt,a.backup_receipt_sha)
        try:result=fixture.run()
        except BaseException as error:quiet.report_phase_failure(fixture,error);raise
        finally:fixture.cleanup()
        print(canonical(result).decode('ascii'))
if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Hosted M011 paired fixture refused/incomplete: '+base.failure_code(e)+'; no production action')
