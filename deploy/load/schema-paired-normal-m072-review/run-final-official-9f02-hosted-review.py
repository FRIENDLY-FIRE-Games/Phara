#!/usr/bin/env python3
"""Final official-image hosted-only 72/11 -> 74/13 registry, encrypted pair, and readiness.
The independently proven 72/11 -> 73/13 fixture is imported from an exact, clean
third worktree. Only fixture-level orchestration is adapted. Never invoke
production migration, operator markers, or a live server.
"""
import argparse,fcntl,hashlib,importlib.util,ipaddress,json,os,pathlib,re,signal,subprocess,sys,tempfile,time,uuid
HERE=pathlib.Path(__file__).resolve().parent
ROOT=None
PRODUCT='9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c'
RECEIPT_SHA='b089f231a7069f292e9f89907630133b95f8c21408f6675fbc10a00cb7d6edfb'
APP_ID='sha256:5c12a4429fd8f33cfd60d80af16c5e33f050c6d5fe86660962cca7cc9ecd9828'
BACKUP_ID='sha256:a81d4afca81e3ac1ca7d2011b26d894abd57bd0707b9fe6feaa398718ba7f6a2'
OLD_REV='e18d3d6276430d857f4da5ea544a117c699c8311bf9115a0125b35cc63cd0e06'
FIXTURE_REV='a45ecfd91f709314e8666c68af86fa4a09d30db72842b21e86b50337db6dea12'
OLD={'workspace':72,'messenger':11}
TARGET={'workspace':74,'messenger':13}
M074='f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149'
OWNER_PIN='be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78'
WRITER_PIN='247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd'
def load(name,path):
    spec=importlib.util.spec_from_file_location(name,path);mod=importlib.util.module_from_spec(spec);sys.modules[name]=mod;spec.loader.exec_module(mod);return mod

def main():
    global ROOT
    if not (os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('PHARA_FINAL_9F02_74_SYNTHETIC')=='1' and sys.platform=='linux'):
        raise RuntimeError('hosted M074 fixture only')
    p=argparse.ArgumentParser()
    for arg in ('revision','product-source','old-source','fixture-source','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args()
    ROOT=pathlib.Path(a.product_source).resolve(strict=True)
    if a.revision!=PRODUCT:raise RuntimeError('exact official product required')
    if subprocess.check_output(["git","-C",str(ROOT),"rev-parse","HEAD^{tree}"],timeout=10).decode().strip()!="447437cb5eb8c2c9c35f3ef5460ddd14a78dcc3322c266ffb10649422b7c9435":raise RuntimeError("protected PR246 exact product tree required")
    runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True)
    worktrees=runner/'.worktrees'
    old=pathlib.Path(a.old_source).resolve(strict=True);legacy=pathlib.Path(a.fixture_source).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    if not (ROOT==worktrees/'target' and old==worktrees/'old' and legacy==worktrees/'fixture' and cache==worktrees/'local-test-cache'):
        raise RuntimeError('fixture worktree boundary refused')
    # Verify all external code identities before any library import. The
    # previous source fixture is immutable and is never executed as a command.
    for source,revision in ((ROOT,a.revision),(old,OLD_REV),(legacy,FIXTURE_REV)):
        if not re.fullmatch('[a-f0-9]{64}',revision):
            raise RuntimeError('invalid fixture revision')
        def git(*args):
            return subprocess.check_output(['git','-C',str(source),*args],stderr=subprocess.DEVNULL,timeout=10).decode('utf-8').strip()
        if git('rev-parse','HEAD')!=revision or git('status','--porcelain','--untracked-files=all'):
            raise RuntimeError('exact fixture source refused before import')
    # Import the exact previous tested fixture as a library; do not invoke its
    # historical migration entrypoint or alter its recorded source.
    legacy_here=legacy/'deploy/load/schema-paired-normal-m072-review'
    r=load('m074_legacy_rehearsal',legacy_here/'run-maintenance-paired-hosted-review.py')
    media=load('m074_legacy_media',legacy_here/'maintenance-media-active.py')
    base=r.base;m011=r.m011;quiet=r.quiet;need=base.need;sha=base.sha;canonical=base.canonical;KINDS=base.KINDS;scope=r.SCOPE
    r.prior.identity.hosted()
    for source,revision in ((ROOT,a.revision),(old,OLD_REV),(legacy,FIXTURE_REV)):
        need(base.HEX.fullmatch(revision) and base.git(source,'rev-parse','HEAD')==revision and not base.git(source,'status','--porcelain','--untracked-files=all'),'m074-exact-source')
    for manifest in ('source.sha256','source.m011.sha256','source.m013.sha256','source.maintenance.sha256','source.integrated-media.sha256'):
        for line in (legacy_here/manifest).read_text(encoding='ascii').splitlines():
            digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and sha((legacy_here/name).read_bytes())==digest,'m074-legacy-fixture-source-pin')
    for name in ('messenger-ordinary-media-browser.mjs','messenger-ordinary-sfu-image.py','messenger-media-peer.mjs','messenger-media-netns.mjs','messenger-media-topology.mjs','messenger-media-ice-policy.mjs','messenger-media-diagnostics.mjs','messenger-media-metrics.mjs'):
        need((ROOT/'deploy/load'/name).read_bytes()==(legacy/'deploy/load'/name).read_bytes(),'m074-exact-media-fixture-source')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True)
    official=runner/'official-final-9f02-74';need(archive==official/'phara-backup-image.tar.gz' and receipt==official/'phara-deploy-identities.json' and a.backup_receipt_sha==RECEIPT_SHA,'m074-official-artifact-boundary')
    need(sha((ROOT/'internal/schema74/sql/074_password_policy.sql').read_bytes())==M074,'m074-immutable-migration')
    for folder in ('internal/schema73/sql','internal/schema13/sql'):
        found=sorted(x.name for x in (ROOT/folder).iterdir())
        # Preserve the exact individually reviewed M073/M013 migration SQL.
        reviewed=legacy/folder
        need(found==sorted(x.name for x in reviewed.iterdir()) and all((ROOT/folder/name).read_bytes()==(reviewed/name).read_bytes() for name in found),'m074-preserved-paired-predecessor-sql')
    # Bind the original fixture's target image guard and class constructor to
    # the exact current source. OLD/TARGET are only synthetic probe expectations.
    r.OLD=OLD;r.TARGET=TARGET;r.prior.ROOT=ROOT;r.prior.hosted.ROOT=ROOT
    m011.OLD_SCHEMA=OLD
    target_registry=(ROOT/'cmd/phara/migrate_schema71.go').read_text(encoding='utf-8')
    step=(ROOT/'internal/schema74/schema.go').read_text(encoding='utf-8')
    need('return migrateProspectiveThenPasswordPolicy(ctx, tx)' in target_registry and 'if err := migrateProspective73(ctx, tx); err != nil {return err}' in target_registry and 'return migratePasswordPolicy74(ctx, tx)' in target_registry and 'if err:=schema73.CheckOwnerTx(ctx,tx);err!=nil{return err}' in step,'m074-exact-intermediate-registry-check')
    old_catalog=r.OLD_CAT
    target_catalog={'workspace':sha(canonical({'previousCatalogue':OWNER_PIN,'migration':M074,'passwordSettingsCheck':sha((ROOT/'internal/schema74/sql/auth-settings74.query').read_bytes())})),'messenger':WRITER_PIN}
    class Readiness(media.Media):
        """Actual images + same Caddy/SFU/keys, HTTPS readiness only.
        Decoded audio was already run on c5 official and unchanged voice
        source in PR246. Do not claim a new media capture here."""
        def readiness(self,phase,app,messenger):
            s=self.f.inspect('container',self.sfu);c=self.f.inspect('container',self.caddy)
            need(s['State']['Running'] and c['State']['Running'] and set(s['NetworkSettings']['Networks'])=={self.sfunet,self.medianet} and set(c['NetworkSettings']['Networks'])=={self.appnet,self.msgnet,self.medianet},'readiness-sfu-network')
            for n,ids in ((self.sfunet,{self.sfu,messenger}),(self.medianet,{self.sfu,self.caddy}),(self.f.control,{app,messenger})):
                data=self.f.inspect('network',n);need(data['Internal'] is True and set(data['Containers'])==ids,'readiness-private-membership')
            gateway=c['NetworkSettings']['Networks'][self.medianet]['IPAddress']
            need(ipaddress.ip_address(gateway).is_private,'readiness-private-gateway')
            pid=s['State']['Pid'];need(type(pid) is int and pid>1,'readiness-sfu-pid')
            host=os.readlink('/proc/self/ns/net');ns=self.run('/usr/bin/sudo','-n','/usr/bin/readlink',f'/proc/{pid}/ns/net').decode().strip()
            need(re.fullmatch(r'net:\[[0-9]+\]',host) and re.fullmatch(r'net:\[[0-9]+\]',ns) and ns!=host,'readiness-namespace')
            command=['/usr/bin/sudo','-n','/usr/bin/nsenter','--target',str(pid),'--net','--','/usr/bin/setpriv','--reuid',str(os.geteuid()),'--regid',str(os.getegid()),'--clear-groups','--bounding-set=-all','--inh-caps=-all','--ambient-caps=-all','--no-new-privs','/usr/bin/curl','--noproxy','*','--proto','=https','--connect-to','127.0.0.1:19443:'+gateway+':19443','--cacert',str(self.work/'ca.crt'),'--silent','--show-error','--max-time','8','--max-filesize','1048576','--write-out','\n%{http_code}','--config','-']
            def probe(path,cookie=None,account=None):
                allowed={'/readyz','/internal','/api/messenger/v1/session','/api/messenger/v1/voice/status'}
                need(path in allowed,'readiness-fixed-route')
                config=b''
                if cookie:
                    key,token=cookie
                    need(key in ('phara_session','__Host-phara_session') and re.fullmatch('[A-Za-z0-9_-]{43}',token),'readiness-synthetic-cookie')
                    config=('header = "Cookie: '+key+'='+token+'"\n').encode('ascii')
                # Match MessengerAPI: /session establishes the account; every
                # subsequent voice request must send the bound X-Phara-Account.
                if account is not None:
                    need(path=='/api/messenger/v1/voice/status' and cookie is not None and type(account) is int and account>0,'readiness-bound-account')
                    config+=('header = "X-Phara-Account: '+str(account)+'"\n').encode('ascii')
                config+=b'header = "Accept: application/json"\n'
                p=subprocess.run(command+[media.ORIGIN+path],input=config,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15,check=False)
                if p.returncode!=0:return None,b''
                raw=p.stdout.rsplit(b'\n',1);need(len(raw)==2 and re.fullmatch(rb'[0-9]{3}',raw[1]) and len(raw[0])<=1048576,'readiness-http-shape')
                return int(raw[1]),raw[0]
            for _ in range(30):
                code,_=probe('/readyz')
                if code==200:break
                time.sleep(.5)
            else:raise media.IntegratedRefused('actual-https-readiness')
            need(probe('/internal')[0]==404,'readiness-internal-route-denied')
            need(probe('/api/messenger/v1/session')[0]==401 and probe('/api/messenger/v1/session',('phara_session',self.tokens[0]))[0]==401,'readiness-legacy-cookie-denied')
            accounts=set();actors=[]
            for token in self.tokens:
                cookie=('__Host-phara_session',token)
                code,raw=probe('/api/messenger/v1/session',cookie);need(code==200,'readiness-session')
                row=json.loads(raw);account=row.get('accountId');need(type(account) is int and account>0,'readiness-account')
                accounts.add(account);actors.append((cookie,account))
                need(probe('/api/messenger/v1/voice/status',cookie)[0]==401,'readiness-missing-account-denied')
                code,raw=probe('/api/messenger/v1/voice/status',cookie,account)
                need(code==200,'readiness-voice-http-'+str(code))
                need(json.loads(raw).get('enabled') is True,'readiness-voice-disabled')
            need(len(accounts)==3,'readiness-distinct-accounts')
            for i,(cookie,account) in enumerate(actors):
                foreign=actors[(i+1)%len(actors)][1];need(foreign!=account,'readiness-foreign-fixture')
                need(probe('/api/messenger/v1/voice/status',cookie,foreign)[0]==401,'readiness-foreign-account-denied')
            return {'https':True,'authenticatedDistinctAccounts':3,'legacyCookieDenied':True,'internalRouteDenied':True,'missingAccountDenied':True,'foreignAccountDenied':True,'ordinaryVoiceEnabled':True,'decodedAudioNotRepeated':True}
        def active(self,pair,phase,inc,app_data):
            need(phase in ('old','target') and phase not in self.summaries,'integrated-media-phase');need((phase=='old' and not self.f.sql_started) or (phase=='target' and self.f.sql_started and self.f.target_verified),'integrated-sticky-no-old-runtime')
            if phase=='old':
                need(self.f.last_marker is None and not self.f.marker.exists(),'integrated-old-marker')
                self.setup(pair)
            else:
                marker=json.loads(self.f.marker.read_bytes());need(self.f.marker.read_bytes()==self.f.last_marker and marker.get('phase')=='postpoint-verified' and marker.get('sqlStarted') is True and marker.get('targetVerified') is True,'integrated-target-postpoint-marker')
                need(self.actual_key_digest()==self.fixed_key_digest,'integrated-before-target-key-drift');need(self.old_anchor==media.sha(media.canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy),'keys':self.fixed_key_digest})),'integrated-before-target-ingress-drift')
            image=os.environ['PHARA_INTEGRATED_'+phase.upper()+'_IMAGE'];need(media.IMAGE.fullmatch(image),'integrated-product-image');meta=self.f.inspect('image',image);revision=self.base.git(self.f.old if phase=='old' else self.root,'rev-parse','HEAD');need(meta['Id']==image and meta['Config']['User']=='10001:10001' and meta['Config']['Labels']['org.opencontainers.image.revision']==revision and meta['Os']=='linux' and meta['Architecture']=='amd64','integrated-product-source-identity')
            # Durable synthetic journal claim before first runtime dispatch;
            # after SQL start only the verified target may ever enter this phase.
            self.f.state(phase+'-media-start-dispatched',ingress=media.sha(media.canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy)})))
            self.start(self.sfu)
            # Actual private SFU HTTP readiness with the pinned product utility.
            for _ in range(30):
                p=self.f.d(*self.f.common(self.sfunet),'--entrypoint','/usr/local/bin/phara',image,'check','http://'+self.sfu_ip+':7880/',check=False)
                if p.returncode==0:break
                time.sleep(.5)
            else:raise media.IntegratedRefused('integrated-sfu-ready')
            app=self.create('media-app-'+phase,image,pair['workspace']['net'],env=self.env('app',pair,inc),mounts=self.f.volmount(app_data,'/var/lib/phara')+self.f.volmount(self.releases,'/fixture/releases',True)+tuple(self.presence['owner']),command=('serve',));self.attach(app,self.appnet,alias='app');self.attach(app,self.f.control,alias='app',ip=self.f.control_ip)
            platform=self.create('media-platform-'+phase,image,pair['workspace']['net'],env=self.env('platform',pair,inc),entrypoint='/usr/local/bin/phara-platform',command=('serve',));self.attach(platform,self.msgnet,alias='platform')
            messenger=self.create('media-messenger-'+phase,image,pair['messenger']['net'],env=self.env('messenger',pair,inc),mounts=self.f.bind(self.runtime,'/run/phara-voice-regular-direct/runtime')+tuple(self.presence['messenger']),entrypoint='/usr/local/bin/phara-messenger',command=('serve',));self.attach(messenger,self.msgnet,alias='messenger');self.attach(messenger,self.sfunet);self.attach(messenger,self.f.control)
            self.start(app);self.ready(app);self.start(platform);self.ready(platform);self.start(messenger);self.ready(messenger)
            for role,i in [('owner',app),('messenger',messenger)]:self.docker('exec',i,'/usr/local/bin/phara','presence-private-file-metadata',role)
            self.docker('exec',messenger,'/usr/local/bin/phara','presence-private-local-state','enabled')
            self.start(self.caddy);self.product_ids[phase]=[app,platform,messenger];self.summaries[phase]=self.readiness(phase,app,messenger)
            for i in (self.caddy,messenger,self.sfu):
                logs=self.base.invoke(['docker','logs',i],timeout=30,check=False);need(logs.returncode==0,'integrated-service-log-proof');raw=logs.stdout+logs.stderr
                need(re.search(rb'access_token=|phara_client_id=|join_request=|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+',raw) is None and all(x.encode('ascii') not in raw for x in (*self.tokens,self.sfu_secret,self.secret['gateway'])),'integrated-log-credential-absence')
            self.f.state(phase+'-media-drain-dispatched',ingress=media.sha(media.canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy)})))
            for i,remove in ((self.caddy,False),(messenger,True),(self.sfu,False),(app,True),(platform,True)):self.stop(i,remove)
            self.f.barrier(pair)
            if phase=='old':self.old_anchor=media.sha(media.canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy),'keys':self.fixed_key_digest}))
            else:need(self.actual_key_digest()==self.fixed_key_digest and self.old_anchor==media.sha(media.canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy),'keys':self.fixed_key_digest})) and set(self.product_ids['old']).isdisjoint(self.product_ids['target']),'integrated-same-ingress-new-writers')
            print('PASS integrated '+phase+' actual HTTPS ordinary session/voice readiness, scoped private readiness, exact ingress stop and same durable DB barrier',flush=True)
    class Successor(r.Rehearsal):
        def __init__(self,scratch):
            # Consume only the legacy manifest old checks, never its target authorization.
            r.prior.M073.__init__(self,cache,scratch,old,archive,receipt,a.backup_receipt_sha)
            self.source_manifest=r.contract.load_source(legacy)
            self.old_helpers={n:{'path':'deploy/'+n,'sha256':sha((old/'deploy'/n).read_bytes())} for n in self.target_helpers}
            for n in self.old_helpers:base.source(old,self.old_helpers[n])
            def stack(k):
                names=('backup.py','messenger-backup.py','workspace-local-backup.py') if k=='workspace' else ('backup.py','messenger-backup.py')
                return sha(canonical({n:self.old_helpers[n]['sha256'] for n in names}))
            self.entry['backupStacks']['old']={k:stack(k) for k in KINDS}
            self.fixture_marker=str(uuid.uuid4());self.sql_started=False;self.target_verified=False;self.marker=self.tmp/'maintenance.json';self.control=None;self.last_marker=None;self.capture_receipts=None;self.actual_media=None
        def guard_engine(self):
            # Preserve the original hosted-only, clean-engine, pinned PG/Go
            # guards. Replace ONLY the synthetic backup-label admission with
            # actual official artifact receipt, archive and config identities.
            r.prior.identity.hosted()
            need(os.environ.get('PHARA_SCHEMA_PAIRED_HOSTED_FIXTURE')=='1' and os.environ.get('PHARA_QUIET_SCHEMA_SYNTHETIC')=='1' and os.environ.get('PHARA_PAIRED_MAINTENANCE_SYNTHETIC')=='1','explicit-official-hosted-only')
            need(not pathlib.Path('/opt/phara').exists() and not os.environ.get('SSH_AUTH_SOCK'),'no-production-boundary')
            need(self.out('context','show')=='default' and self.out('context','inspect','default','--format','{{.Endpoints.docker.Host}}')=='unix:///var/run/docker.sock','hosted-docker-context')
            data=json.loads(self.d('info','--format','{{json .}}').stdout);need(data.get('OSType')=='linux' and data.get('MemTotal',0)>=6*1024**3,'hosted-engine')
            mem=re.search(r'^MemAvailable:\s+(\d+) kB$',pathlib.Path('/proc/meminfo').read_text(encoding='ascii'),re.M)
            need(mem is not None and int(mem.group(1))>=6*1024**2,'hosted-memory-headroom')
            need(not self.out('ps','-q'),'hosted-no-conflicting-containers')
            for ident,repo in ((base.PG,base.PG_DIGEST),(base.GO,base.GO_DIGEST)):
                i=self.inspect('image',ident);need(i['Id']==ident and i['RepoDigests']==[repo] and i['Architecture']=='amd64' and i['Os']=='linux','pinned-hosted-image')
            need(sha(receipt.read_bytes())==RECEIPT_SHA,'official-receipt-sha')
            verifier=load('final_official_image_verifier',ROOT/'deploy/verify-deploy-images.py')
            verifier.verify_present(official,PRODUCT)
            records=verifier.verified_receipt(official,PRODUCT)
            need(records['app']['identity']['id']==APP_ID and records['backup']['identity']['id']==BACKUP_ID and os.environ.get('PHARA_INTEGRATED_TARGET_IMAGE')==APP_ID,'official-pair-config-ids')
            base.BACKUP=BACKUP_ID
            print('PASS exact official target app and backup image identities, isolated engine boundary',flush=True)
        def compile_all(self,root,vol,kind):
            if kind=='old':return super().compile_all(root,vol,kind)
            # Actual target migration and runtime use official app image; only
            # source-derived test probes need compiling on this disposable job.
            need(root==ROOT and kind=='target','official-target-probe-source')
            self.target_bin=vol
            user=self.build_user(vol)
            for role,pkg in [('owner','auth'),('messenger','messenger')]:
                command='umask 022; mkdir /tmp/probe-src; cp -R /src/. /tmp/probe-src/; cd /tmp/probe-src; cp /probes/maintenance-'+role+'-probe.go.txt internal/'+pkg+'/paired_maintenance_probe_test.go; go test -c -buildvcs=false -vet=off -tags phara_paired_maintenance_fixture -o /out/'+role+'-probe ./internal/'+pkg
                self.source_compile('official-target-'+role+'-probe',root,vol,user,command,*self.bind(legacy_here,'/probes'))
        def binary(self,db,vol,action,flags=(),assert_refusal=False,refusal_marker=None):
            if vol!=getattr(self,'target_bin',None):return super().binary(db,vol,action,flags,assert_refusal,refusal_marker)
            need(action=='migrate' and db['kind'] in KINDS,'official-migrator-action')
            net=self.inspect('network',db['net'])
            need(net['Internal'] is True and net['Labels']['phara.local.paired.schema']==self.nonce,'official-migrator-isolated-network')
            binary='/usr/local/bin/phara' if db['kind']=='workspace' else '/usr/local/bin/phara-messenger'
            args=self.common(db['net'],memory='512m')+['--read-only','-e',f"DATABASE_URL=postgres://{db['role']}:{self.password}@{db['alias']}:5432/{db['db']}?sslmode=disable",'-e','PHARA_AUTH_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=','-e','PHARA_PLATFORM_SCOPE='+self.scope,*flags,'--entrypoint',binary,APP_ID,action]
            p=self.d(*args,timeout=60,check=False)
            if not assert_refusal and p.returncode!=0:raise base.Refused(base.command_failure(p,'official-migrator'))
            if assert_refusal:
                text=p.stdout+p.stderr
                need(p.returncode not in (0,90,124) and (b'schema' in text.lower() or b'migration' in text.lower()),'official-unapproved-binary-not-refused')
                if refusal_marker is not None:need(refusal_marker in text,'wrong-registered-refusal-marker')
        def exact(self,pair,schemas):
            if schemas==OLD:return r.Rehearsal.exact(self,pair,'oldChecks',OLD)
            need(schemas==TARGET,'m074-unknown-schema')
            qdir=ROOT/'internal/schema74/sql'
            v=schemas['workspace']
            for k in KINDS:need(self.ledger(pair[k])==list(range(1,schemas[k]+1)),'m074-exact-ledger')
            db=pair['workspace'];checks=[(f'owner-catalog{v}.query',OWNER_PIN), (f'historical-target{v}-acl.query','t'),(f'board-target{v}-acl.query','t'),('prior-board-target-catalog.query','41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01')]
            if v==74:checks.append(('auth-settings74.query','t'))
            for name,value in checks:need(self.query(db,(qdir/name).read_bytes())==value,'m074-exact-owner-catalog')
            for name,value in [('prior-voice-m069-catalog.query','205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3'),(f'voice-target{v}-acl.query','t')]:
                need(self.query(db,b'SET search_path=public,pg_catalog;\n'+(qdir/name).read_bytes())==value,'m074-exact-voice-acl')
            for name,value in [('messenger-catalog13.query',r.prev.P12+'|'+WRITER_PIN),('messenger-quiet-catalog13.query','548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec'),('messenger-acl13.query','t')]:
                need(self.query(pair['messenger'],(ROOT/'internal/schema13/sql'/name).read_bytes())==value,'m074-exact-writer-catalog')
            for k,table in [('workspace','phara_platform_config'),('messenger','messenger_platform_config')]:
                need(self.query(pair[k],f"SELECT (SELECT count(*) FROM public.{table})=1 AND EXISTS(SELECT 1 FROM public.{table} WHERE singleton AND server_scope='{scope}'::uuid);")=='t','m074-exact-scope')
        def attachment_check(self,resources):
            m011.M011.attachment_check(self,resources)
        def pair_restore(self,pair,resources,root,helpers,suffix,schemas,catalogs):
            self.barrier(pair)
            restored,res,marker,receipt=m011.M011.encrypted_pair(self,pair,resources,root,helpers,suffix,schemas,catalogs)
            self.exact(restored,schemas)
            need(self.query(restored['workspace'],"SELECT phase='retired' FROM public.phara_presence_review_epoch WHERE singleton;")=='t','m074-restored-presence-retired')
            return restored,res,marker,receipt
        def run(self):
            self.guard_engine();self.phase='m074-compile-exact-old-target';oldbin=self.vol('old-bin');targetbin=self.vol('target-bin')
            self.compile_all(old,oldbin,'old');self.compile_all(ROOT,targetbin,'target')
            self.phase='m074-key-setup';self.keys()
            keys=self.vol('keys');recipients=self.vol('recipients')
            for v in (keys,recipients):self.init_vol(v,'chmod 700 /setup; chown 10001:10001 /setup')
            self.d(*self.common(),'--read-only',*self.volmount(keys,'/keys'),*self.volmount(recipients,'/recipients'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; age-keygen -o /keys/identity >/dev/null 2>&1; age-keygen -y /keys/identity > /recipients/recipients.txt')
            pair={k:self.pg(k,'source-'+k,'postgres' if k=='workspace' else 'messenger-postgres') for k in KINDS}
            self.phase='m074-old-normal-registry'
            self.binary(pair['workspace'],oldbin,'migrate',m011.OLD_APPROVALS['workspace'])
            self.query(pair['workspace'],"UPDATE public.phara_platform_config SET server_scope='"+scope+"' WHERE singleton AND NOT capture_enabled;",False)
            self.binary(pair['messenger'],oldbin,'migrate',m011.OLD_APPROVALS['messenger']+m011.TARGET_APPROVALS)
            self.platform_reader(pair['workspace'],True)
            self.query(pair['workspace'],(legacy_here/'baseline-workspace-seed.sql').read_bytes(),False)
            self.query(pair['messenger'],(legacy_here/'baseline-messenger-seed.sql').read_bytes(),False)
            for name in ('baseline-presence-seed.sql','baseline-board-seed.sql'):
                raw=(legacy_here/name).read_bytes();need(raw.count(b'generate_series(1,71)')==1,'m074-seed-predecessor')
                self.query(pair['workspace'],raw.replace(b'generate_series(1,71)',b'generate_series(1,72)'),False)
            self.platform_reader(pair['workspace'])
            self.query(pair['workspace'],"UPDATE public.phara_auth_settings SET remember_days=45 WHERE singleton; UPDATE public.phara_accounts SET password_hash=decode(repeat('24',48),'hex') WHERE id=1;",False)
            self.query(pair['messenger'],"INSERT INTO public.messenger_channel_personal_preferences(membership_id,version,favorite,mute_requested) SELECT id,3,true,false FROM public.messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1 AND left_at IS NULL; INSERT INTO public.messenger_channel_info_metadata(channel_id,kind,visibility,version,header,handle) VALUES('00000000-0000-4000-8000-000000000201','text','private',4,'Synthetic M011 header','synthetic_handle'); INSERT INTO public.messenger_voice_social_preferences(account_id,version,ring_enabled,do_not_disturb,ignored_account_ids) VALUES(1,3,true,false,'{}');",False)
            for k in KINDS:self.d('exec',pair[k]['id'],'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c',f"COMMENT ON DATABASE {pair[k]['db']} IS '{self.fixture_marker}';")
            inc=self.query(pair['workspace'],"SELECT incarnation::text FROM public.phara_presence_review_epoch WHERE singleton AND phase='open';")
            need(re.fullmatch('[a-f0-9-]{36}',inc),'m074-open-incarnation')
            self.exact(pair,OLD);anchor=self.stable_db(pair)
            self.control=self.private_control();n=self.inspect('network',self.control);sub=ipaddress.ip_network(n['IPAM']['Config'][0]['Subnet']);need(sub.version==4 and sub.is_private and sub.num_addresses>=8,'m074-control-network')
            self.control_ip=str(sub.network_address+2);network_id=n['Id']
            self.query(pair['workspace'],"INSERT INTO phara_task_attachment_files(id,name,size,preview) VALUES('"+m011.ATTACHMENT_ID+"','Synthetic file',"+str(len(m011.ATTACHMENT_CONTENT))+",false); INSERT INTO phara_task_attachments(task_id,file_id) VALUES(1,'"+m011.ATTACHMENT_ID+"');",False)
            resources={k:self.resources('prepoint-'+k,k,keys,recipients) for k in KINDS}
            self.d(*self.common(),'--read-only',*self.volmount(resources['workspace']['data'],'/fixture-data'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; test ! -e /fixture-data/attachments/$1; printf %s "$2" > /fixture-data/attachments/$1','fixture',m011.ATTACHMENT_ID,m011.ATTACHMENT_CONTENT.decode('ascii'))
            self.phase='m074-old-active';self.probe(pair,oldbin,OLD,inc,'old')
            self.actual_media=Readiness(self,base);self.actual_media.active(pair,'old',inc,resources['workspace']['data'])
            self.state('writers-stopped',anchors=anchor,controlNetwork=network_id)
            self.phase='m074-prepoint';oldcopy,_,oldpair,oldrestore=self.pair_restore(pair,resources,old,self.old_helpers,'old-restore',OLD,old_catalog)
            need(self.query(oldcopy['workspace'],"SELECT remember_days=45 FROM public.phara_auth_settings WHERE singleton;")=='t','m074-old-settings-recovered')
            [self.remove_probe(oldcopy[k]['id']) for k in KINDS];self.barrier(pair);self.state('prepoint-verified',pair=oldpair,restore=oldrestore)
            self.phase='m074-refusal-before-write';self.binary(pair['workspace'],targetbin,'migrate',assert_refusal=True);self.exact(pair,OLD)
            # The exact target registry must refuse each absent approval before SQL.
            self.binary(pair['workspace'],targetbin,'migrate',('-e','PHARA_WORKSPACE_M073_APPROVAL='+OWNER_PIN),assert_refusal=True)
            self.binary(pair['workspace'],targetbin,'migrate',('-e','PHARA_WORKSPACE_M074_APPROVAL='+M074),assert_refusal=True)
            self.binary(pair['messenger'],targetbin,'migrate',assert_refusal=True)
            self.exact(pair,OLD)
            names={k:v[0] for k,v in self.stable_rows(pair).items()}
            names['workspace']=[n for n in names['workspace'] if n!='phara_auth_settings']
            before=self.stable_rows(pair,names)
            self.barrier(pair);self.sql_started=True;self.state('migration-started',prepoint=oldpair)
            self.phase='m074-owner-combined-upgrade'
            self.binary(pair['workspace'],targetbin,'migrate',('-e','PHARA_WORKSPACE_M073_APPROVAL='+OWNER_PIN,'-e','PHARA_WORKSPACE_M074_APPROVAL='+M074))
            # The exact 74 registry checks 73 in the same transaction before
            # applying M074. No intermediate old/73 application may start.
            need(self.ledger(pair['workspace'])==list(range(1,75)) and self.ledger(pair['messenger'])==list(range(1,12)),'m074-partial-ledger')
            for schema,vol in ((OLD,oldbin),(TARGET,targetbin)):
                try:self.probe(pair,vol,schema,inc,'partial');raise AssertionError('partial-runtime-started')
                except base.Refused:pass
            self.binary(pair['workspace'],oldbin,'migrate',assert_refusal=True)
            self.binary(pair['workspace'],targetbin,'migrate')
            self.phase='m074-messenger-combined-upgrade'
            self.binary(pair['messenger'],targetbin,'migrate',('-e','PHARA_MESSENGER_M012_APPROVAL='+r.prev.P12,'-e','PHARA_MESSENGER_M013_APPROVAL='+WRITER_PIN))
            self.binary(pair['messenger'],targetbin,'migrate')
            self.exact(pair,TARGET)
            after=self.stable_rows(pair,names)
            need(all(after[k][1]==before[k][1] for k in KINDS),'m074-existing-durable-rows')
            need(self.query(pair['workspace'],"SELECT NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs);")=='t' and self.query(pair['messenger'],"SELECT NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_discussion_follows);")=='t','m074-no-new-delivery-or-follows')
            need(self.query(pair['workspace'],"SELECT remember_days=45 AND password_min_length=15 FROM public.phara_auth_settings WHERE singleton;")=='t','m074-default-and-old-settings')
            self.query(pair['workspace'],"UPDATE public.phara_auth_settings SET password_min_length=24 WHERE singleton;",False)
            self.target_verified=True;self.state('target-schema-verified')
            need(self.stable_db(pair)==anchor and self.inspect('network',self.control)['Id']==network_id,'m074-anchor-drift')
            self.barrier(pair)
            self.phase='m074-postpoint';targetres={k:self.resources('postpoint-'+k,k,keys,recipients) for k in KINDS};targetres['workspace']['data']=resources['workspace']['data']
            newcopy,_,newpair,newrestore=self.pair_restore(pair,targetres,ROOT,self.target_helpers,'target-restore',TARGET,target_catalog)
            need(self.query(newcopy['workspace'],"SELECT remember_days=45 AND password_min_length=24 FROM public.phara_auth_settings WHERE singleton;")=='t','m074-configured-policy-recovered')
            need(self.query(newcopy['workspace'],"SELECT password_hash=decode(repeat('24',48),'hex') FROM public.phara_accounts WHERE id=1;")=='t','m074-existing-hash-recovered')
            [self.remove_probe(newcopy[k]['id']) for k in KINDS];need(newpair!=oldpair and newrestore!=oldrestore,'m074-independent-pair')
            self.barrier(pair);self.state('postpoint-verified',pair=newpair,restore=newrestore)
            self.phase='m074-target-active';self.probe(pair,targetbin,TARGET,inc,'target')
            self.actual_media.active(pair,'target',inc,resources['workspace']['data'])
            need(self.stable_db(pair)==anchor and self.inspect('network',self.control)['Id']==network_id,'m074-final-anchor')
            self.key_unchanged();self.exact(pair,TARGET);self.state('fixture-complete')
            need(set(self.actual_media.summaries)=={'old','target'} and self.actual_media.old_anchor is not None,'m074-real-readiness-both-sides')
            print('PASS official 9f02 actual 72/11 -> 74/13 grouped owner and messenger migrations, approvals and partial startup refused, existing data and ACL unchanged, authenticated independent old and target recovery, policy and old password hash restored, Board Presence Messenger and actual ordinary HTTPS readiness continuity',flush=True)
            return {'fixtureOnly':True,'officialSource':PRODUCT,'officialApp':APP_ID,'officialBackup':BACKUP_ID,'schema':TARGET,'oldPairSHA256':oldpair,'oldRestoreSHA256':oldrestore,'targetPairSHA256':newpair,'targetRestoreSHA256':newrestore,'actualReadiness':self.actual_media.summaries,'decodedAudioNotRepeated':True,'baselineOfficialAudioRun':53157551642,'protectedVoiceRun':53160271244,'protectedVoiceJobs':[164619026672,164619026315,164619026626],'protectedVoiceTree':'447437cb5eb8c2c9c35f3ef5460ddd14a78dcc3322c266ffb10649422b7c9435','sameIngressIdentityAndKeys':True}
        def cleanup(self):
            try:super().cleanup()
            finally:
                if self.actual_media is not None:self.actual_media.cleanup()
    with tempfile.TemporaryDirectory(prefix='.m074-final-official-9f02-fixture-',dir=worktrees) as tmp:
        scratch=pathlib.Path(tmp)
        with open(scratch/'fixture.lock','xb') as lock:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB);fixture=Successor(scratch)
            try:result=fixture.run()
            except BaseException as e:quiet.report_phase_failure(fixture,e);raise
            finally:fixture.cleanup()
            print(canonical(result).decode('ascii'))

if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception:sys.exit('Hosted M074 successor fixture refused/incomplete; no production action')
