#!/usr/bin/env python3
"""One local disposable M071/9 -> proposed72/10 encrypted paired rehearsal.
No automatic invocation, no production access, no image pulls or host ports.
Requires exact root approval, existing cached pinned images and clean checkout.
"""
import argparse,hashlib,hmac,importlib.util,json,os,pathlib,re,secrets,signal,sys,tempfile
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[2]
def load(name,path):
    s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
base=load('paired_prior_review',HERE/'runner-base.review.py')
materialize=load('quiet_target_materialize',HERE/'materialize-target-helpers.py')
need=base.need;sha=base.sha;canonical=base.canonical;KINDS=base.KINDS
SCOPE='72727272-7272-4272-8272-727272727272'
BASE_APPROVALS=('-e','PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3','-e','PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675','-e','PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01')
OLD_CHANGED=base.OLD_EXCLUDE['workspace']+['phara_presence_review_epoch','phara_presence_review_catalog_actions','phara_presence_review_activity','phara_presence_review_leases','phara_presence_review_connection_handles']
NEW_CHANGED={'workspace':OLD_CHANGED+['phara_presence_review_app_socket_bindings','phara_presence_review_notification_policy_actions','phara_draft_quiet_step_up_actions','phara_presence_review_notification_permits','phara_presence_review_app_presentations','phara_draft_quiet_durable_permits','phara_draft_quiet_fence_context','phara_draft_quiet_fence_outbox'],'messenger':['messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_fence_inbox','messenger_channel_mention_review_dispatch']}

def pair_marker(status,schemas,catalogs,key):
    need(type(key) is bytes and len(key)==32 and set(status)==set(KINDS) and set(schemas)==set(KINDS),'pair-marker-input')
    for k in KINDS:
        r=status[k];need(r['service']==k and r['schema']==schemas[k] and r['postgresMajor']==17 and base.POINT.fullmatch(r['point']) and all(base.HEX.fullmatch(r[n]) for n in ('ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256')),'pair-marker-side')
    need(status['messenger']['scopeSHA256']==sha(SCOPE.encode('ascii')),'pair-marker-scope')
    value={'format':1,'scope':SCOPE,'schemas':schemas,'catalogs':catalogs,'receipts':status}
    return {'body':value,'authTag':hmac.new(key,b'phara-quiet-paired-fixture-v1\0'+canonical(value),hashlib.sha256).hexdigest()}

def verify_pair(marker,status,schemas,catalogs,key):
    expected=pair_marker(status,schemas,catalogs,key)
    need(set(marker)=={'body','authTag'} and hmac.compare_digest(marker['authTag'],expected['authTag']) and marker['body']==expected['body'],'pair-marker-mismatch')

def safe_phase(phase):
    return phase if isinstance(phase,str) and re.fullmatch('[a-z0-9-]{1,100}',phase) else 'unknown-phase'

def command_diagnostic(args,process):
    # Only fixed categories, never echo commands, environment, SQL or stderr.
    verbs={'run','exec','info','inspect','context','ps','container','network','volume','image'}
    top=args[0] if args and args[0] in verbs else 'other'
    raw=process.stderr[-16384:]+process.stdout[-4096:]
    category=base.command_failure(process,'synthetic-command')
    if category=='synthetic-command-failed':
        markers=((b'permission denied','permission-denied'),(b'no such file or directory','file-absent'),(b'no space left on device','disk-full'),(b'not enough memory','memory'),(b'out of memory','memory'),(b'cannot allocate memory','memory'),(b'oci runtime','oci-runtime'),(b'command not found','command-absent'),(b'no such image','image-absent'),(b'undefined:','go-compile'),(b'cannot find module','module-absent'),(b'no matching manifest','image-platform'),(b'failed to mount','mount-failed'))
        matches={label for marker,label in markers if marker in raw.lower()}
        if len(matches)==1:category='synthetic-command-'+matches.pop()
    return top,category,process.returncode

def report_phase_failure(fixture,error):
    print('quiet fixture failed phase='+safe_phase(fixture.phase)+' category='+base.failure_code(error),file=sys.stderr,flush=True)

class Quiet(base.Fixture):
    def __init__(self,cache,scratch):
        super().__init__(ROOT,ROOT,cache,{})
        self.scope=SCOPE;self.tmp=scratch;self.target=scratch/'helpers';self.generated=materialize.build(self.target)
        self.owner=load('quiet_target_workspace',self.target/'workspace-local-backup.py')
        self.messenger=load('quiet_target_messenger',self.target/'messenger-backup.py')
        self.pinpath=scratch/'quiet-pins.json'
        self.old_helpers={n:{'path':'deploy/'+n,'sha256':d} for n,d in materialize.BASE.items()}
        self.pairkey=secrets.token_bytes(32)
    def d(self,*args,data=None,timeout=240,check=True):
        p=super().d(*args,data=data,timeout=timeout,check=False)
        if check and p.returncode!=0:
            verb,category,rc=command_diagnostic(args,p)
            print('quiet fixture command failed phase='+safe_phase(self.phase)+' command='+verb+' category='+category+' exit='+str(rc),file=sys.stderr,flush=True)
            raise base.Refused(category)
        return p
    def helper_mounts(self,root,entries,kind):
        if root!=self.target:return super().helper_mounts(root,entries,kind)
        args=[];hashes={}
        for name,digest in self.generated.items():
            path=self.target/name;need(sha(path.read_bytes())==digest,'target-helper-drift')
            hashes[name]=digest;args+=list(self.bind(path,'/opt/phara/'+name))
        args+=list(self.bind(ROOT/'deploy/schema-backup-receipt.py','/opt/phara/schema-backup-receipt.py'))
        args+=list(self.bind(self.pinpath,'/run/phara-quiet-schema-pins.json'));args+=['-e','PHARA_QUIET_SCHEMA_SYNTHETIC=1']
        names=('backup.py','messenger-backup.py','workspace-local-backup.py') if kind=='workspace' else ('backup.py','messenger-backup.py')
        return args,sha(canonical({n:hashes[n] for n in names}))
    def fixture_sql(self,db,name,old_epoch=None):
        raw=(HERE/name).read_text(encoding='utf-8')
        for linked in ('proposed-072-owner.sql','proposed-010-messenger.sql'):
            raw=raw.replace('\\ir '+linked,(HERE/linked).read_text(encoding='utf-8'))
        args=['exec','-i',db['id'],'psql','-XAtq','-v','ON_ERROR_STOP=1','-v','phara_disposable_pair=1','-U',db['role'],'-d',db['db']]
        if old_epoch is not None:
            need(re.fullmatch('[a-f0-9-]{36}',old_epoch),'fixture-old-incarnation');args+=['-v','old_epoch='+old_epoch]
        self.d(*args,data=raw.encode('utf-8'))
    def platform_reader(self,db,create=False):
        if db['kind']!='workspace':return
        if create:
            self.d('exec',db['id'],'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','phara','-c','CREATE ROLE phara_platform LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS')
            self.query(db,'GRANT CONNECT ON DATABASE phara TO phara_platform; GRANT USAGE ON SCHEMA public TO phara_platform;',False)
            return
        raw=(ROOT/'deploy/provision-platform.sh').read_text(encoding='utf-8')
        grants=[l for l in raw.splitlines() if l.startswith('GRANT ') and ' ON phara_' in l]
        need(len(grants)==9 and all(l.endswith(' TO phara_platform;') for l in grants),'historical-platform-grants')
        self.query(db,'\n'.join(grants),False)
        need(self.query(db,"SELECT NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member='phara_platform'::regrole OR roleid='phara_platform'::regrole) AND NOT has_column_privilege('phara_platform','public.phara_accounts','password_hash','SELECT') AND NOT has_table_privilege('phara_platform','public.phara_tasks','SELECT') AND NOT has_schema_privilege('phara_platform','public','CREATE');")=='t','historical-platform-negative-grants')
    def fingerprints_pair(self,pair,exclude):
        return {k:self.fingerprints(pair[k],exclude[k]) for k in KINDS}
    def encrypted_round(self,pair,resources,root,helpers,suffix,exclude,schemas,catalogs):
        before=self.fingerprints_pair(pair,exclude);full=self.fingerprints_pair(pair,{k:[] for k in KINDS});status={};restored={};targets={}
        for k in KINDS:
            self.phase=suffix+'-capture-'+k
            point=self.backup(pair[k],resources[k],root,helpers,'create')
            self.phase=suffix+'-status-'+k;status[k]=self.backup(pair[k],resources[k],root,helpers,'status');need(status[k]['point']==point,'status-point')
        marker=pair_marker(status,schemas,catalogs,self.pairkey)
        timestamps=[int(base.datetime.strptime(status[k]['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=base.timezone.utc).timestamp()) for k in KINDS]
        need(max(timestamps)-min(timestamps)<=1800,'pair-capture-window')
        # Identity bind before either independent restore. A crossed or altered
        # pair must fail before target writes; no network or data leaves fixture.
        verify_pair(marker,status,schemas,catalogs,self.pairkey)
        for k in KINDS:
            self.phase=suffix+'-restore-db-'+k
            verify_pair(marker,status,schemas,catalogs,self.pairkey)
            targets[k]=self.pg(k,suffix+'-'+k,'restore-postgres' if k=='workspace' else 'messenger-postgres')
            self.platform_reader(targets[k],True)
            res=self.restore_resources(resources[k],suffix+'-'+k,k)
            self.phase=suffix+'-restore-helper-'+k
            restored[k]=self.backup(targets[k],res,root,helpers,'restore',status[k]['point'])
            need(all(restored[k].get(n)==v for n,v in status[k].items()) and restored[k]['isolatedRestoreVerified'] is True,'restore-receipt-mismatch')
            self.phase=suffix+'-restore-acl-'+k;self.platform_reader(targets[k])
            self.phase=suffix+'-restored-fingerprint-'+k;actual=self.fingerprints(targets[k],exclude[k]);need(actual==before[k],'restored-schema-durable-acl-mismatch')
            need(self.fingerprints(pair[k])==full[k],'capture-source-mutated')
        return targets,sha(canonical(marker)),sha(canonical(restored))
    def run(self):
        self.guard_engine();self.phase='synthetic-key-generation'
        keys=self.vol('keys');recipients=self.vol('recipients')
        for v in (keys,recipients):self.init_vol(v,'chmod 700 /setup; chown 10001:10001 /setup')
        self.d(*self.common(),'--read-only',*self.volmount(keys,'/keys'),*self.volmount(recipients,'/recipients'), '--entrypoint','sh',base.BACKUP,'-ec','umask 077; age-keygen -o /keys/identity >/dev/null 2>&1; age-keygen -y /keys/identity > /recipients/recipients.txt')
        self.phase='compile-current71-9';binvol=self.vol('old-bin');self.build(ROOT,binvol)
        old={k:self.pg(k,'old-'+k,'postgres' if k=='workspace' else 'messenger-postgres') for k in KINDS}
        self.phase='current-baseline-workspace-migrate';self.binary(old['workspace'],binvol,'migrate',BASE_APPROVALS)
        self.phase='current-baseline-scope'
        self.query(old['workspace'],"UPDATE public.phara_platform_config SET server_scope='"+SCOPE+"' WHERE singleton AND NOT capture_enabled;",False)
        need(self.query(old['workspace'],'SELECT server_scope FROM public.phara_platform_config WHERE singleton;')==SCOPE,'fixed-source-scope')
        self.phase='current-baseline-messenger-migrate';self.binary(old['messenger'],binvol,'migrate')
        for k,n in (('workspace',71),('messenger',9)):need(self.ledger(old[k])==list(range(1,n+1)),'old-ledger')
        self.phase='baseline-reader-create';self.platform_reader(old['workspace'],True)
        for ix,name in enumerate(('baseline-workspace-seed.sql','baseline-presence-seed.sql','baseline-board-seed.sql')):
            self.phase='baseline-workspace-seed-'+str(ix+1);self.query(old['workspace'],(HERE/name).read_bytes(),False)
        self.phase='baseline-messenger-seed';self.query(old['messenger'],(HERE/'baseline-messenger-seed.sql').read_bytes(),False)
        self.phase='baseline-platform-acl';self.platform_reader(old['workspace'])
        self.phase='old-paired-encrypted-recovery';oldres={k:self.resources('pre-'+k,k,keys,recipients) for k in KINDS}
        migrated,oldpair,oldrestore=self.encrypted_round(old,oldres,ROOT,self.old_helpers,'old-restore',{'workspace':OLD_CHANGED,'messenger':[]},{'workspace':71,'messenger':9},{})
        self.phase='proposed-owner-migration';self.fixture_sql(migrated['workspace'],'apply-owner-synthetic.psql')
        self.phase='proposed-messenger-migration';self.fixture_sql(migrated['messenger'],'apply-messenger-synthetic.psql')
        for k,n in (('workspace',72),('messenger',10)):
            need(self.ledger(migrated[k])==list(range(1,n+1)),'target-ledger');self.binary(migrated[k],binvol,'migrate',assert_refusal=True)
        # The old encrypted restore retired the presence epoch. For the new
        # synthetic target seed only, set a new explicitly isolated current epoch;
        # do not change old durable choices/history or real activation.
        self.query(migrated['workspace'],"UPDATE public.phara_presence_review_epoch SET incarnation='72727272-7272-4272-8272-727272727287',phase='open' WHERE singleton AND phase='retired';",False)
        old_epoch=self.query(migrated['workspace'],'SELECT incarnation FROM public.phara_presence_review_epoch WHERE singleton;')
        self.fixture_sql(migrated['workspace'],'seed-owner-synthetic.psql');self.fixture_sql(migrated['messenger'],'seed-messenger-synthetic.psql',old_epoch)
        self.phase='independent-catalog-measurement';catalogs={}
        for k,module,kind in (('workspace',self.owner,'owner'),('messenger',self.messenger,'messenger')):
            sql='SET LOCAL search_path=pg_catalog;\n'+module.quiet_catalog_sql(kind);v=self.query(migrated[k],'BEGIN READ ONLY;\n'+sql+'\nCOMMIT;');need(base.HEX.fullmatch(v),'catalogue-measurement');catalogs[k]=v
        pins={'format':1,'scope':SCOPE,'ownerSchema':72,'messengerSchema':10,'ownerCatalog':catalogs['workspace'],'messengerCatalog':catalogs['messenger']}
        self.pinpath.write_bytes(canonical(pins)+b'\n');self.pinpath.chmod(0o444)
        self.phase='target-paired-encrypted-recovery';targetres={k:self.resources('target-'+k,k,keys,recipients) for k in KINDS}
        target,newpair,newrestore=self.encrypted_round(migrated,targetres,self.target,{},'target-restore',NEW_CHANGED,{'workspace':72,'messenger':10},catalogs)
        for k,module,kind in (('workspace',self.owner,'owner'),('messenger',self.messenger,'messenger')):
            self.phase='target-retirement-and-catalog-'+k
            result=self.query(target[k],(HERE/('verify-owner-restored.query' if k=='workspace' else 'verify-messenger-restored.query')).read_bytes());need(result=='t','restored-retirement-invariant')
            value=self.query(target[k],'BEGIN READ ONLY;\nSET LOCAL search_path=pg_catalog;\n'+module.quiet_catalog_sql(kind)+'\nCOMMIT;');need(value==catalogs[k],'independent-postrestore-catalog')
        return {'format':1,'registered':False,'fixtureOnly':True,'catalogs':catalogs,'oldPairSHA256':oldpair,'oldRestoreSHA256':oldrestore,'targetPairSHA256':newpair,'targetRestoreSHA256':newrestore,'targetHelperHashes':self.generated,'result':'synthetic-paired-recovery-complete'}

def main():
    p=argparse.ArgumentParser();p.add_argument('--cache',type=pathlib.Path,required=True);p.add_argument('--revision',required=True);a=p.parse_args()
    need(os.environ.get('PHARA_QUIET_SCHEMA_SYNTHETIC')=='1' and os.environ.get('PHARA_SCHEMA_PAIRED_LOCAL_FIXTURE')=='1','explicit-local-fixture-only')
    need(base.git(ROOT,'rev-parse','HEAD')==a.revision and base.HEX.fullmatch(a.revision) and not base.git(ROOT,'status','--porcelain','--untracked-files=all'),'exact-clean-review-source')
    cache=a.cache.resolve(strict=True);need(cache==ROOT.parent/'local-test-cache' and (cache/'go-mod').is_dir() and (cache/'go-build').is_dir(),'exact-local-cache')
    for line in (HERE/'source.sha256').read_text(encoding='ascii').splitlines():
        digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and sha((HERE/name).read_bytes())==digest,'fixture-source-pin')
    # Within project worktree, private temporary generated byte artifacts only.
    with tempfile.TemporaryDirectory(prefix='.quiet-schema-fixture-',dir=ROOT.parent) as temp:
        fixture=Quiet(cache,pathlib.Path(temp));try_result=None
        try:try_result=fixture.run()
        except BaseException as error:
            report_phase_failure(fixture,error);raise
        finally:fixture.cleanup()
        print(canonical(try_result).decode('ascii'))
if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Quiet paired review refused/incomplete: '+base.failure_code(e)+'; no production action')