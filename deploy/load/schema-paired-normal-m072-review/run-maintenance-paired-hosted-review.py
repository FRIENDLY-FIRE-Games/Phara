#!/usr/bin/env python3
"""Hosted-only 72/11 -> 73/13 actual paired registry/recovery/private readiness.
No production executor, Compose, public ingress, SFU, or production marker conversion.
"""
import argparse,fcntl,hashlib,importlib.util,ipaddress,json,os,pathlib,re,secrets,signal,subprocess,sys,tempfile,time,uuid
HERE=pathlib.Path(__file__).resolve().parent;ROOT=HERE.parents[2]
def load(name,path):
    s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
prev=load('maintenance_m013',HERE/'run-m013-paired-hosted-review.py')
prior=prev.prior;m011=prior.prior;base=prior.base;quiet=prior.quiet;need=base.need;sha=base.sha;canonical=base.canonical;KINDS=base.KINDS
contract=load('maintenance_contract',ROOT/'deploy/schema-guards/paired-73-13-maintenance-review.py')
OLD=contract.OLD;TARGET=contract.TARGET;SCOPE=prior.SCOPE
OLD_CAT={'workspace':'31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02','messenger':'7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882'}
TARGET_CAT=prior.CAT
class Rehearsal(prior.M073):
    def __init__(self,*args):
        super().__init__(*args);self.source_manifest=contract.load_source(ROOT)
        self.old_helpers={n:{'path':'deploy/'+n,'sha256':sha((self.old/'deploy'/n).read_bytes())} for n in self.target_helpers}
        for n in self.old_helpers:base.source(self.old,self.old_helpers[n])
        def stack(k):
            names=('backup.py','messenger-backup.py','workspace-local-backup.py') if k=='workspace' else ('backup.py','messenger-backup.py')
            return sha(canonical({n:self.old_helpers[n]['sha256'] for n in names}))
        self.entry['backupStacks']['old']={k:stack(k) for k in KINDS}
        need(self.entry['backupStacks']==self.source_manifest['backupStacks'],'maintenance-exact-helper-stacks')
        m011.OLD_SCHEMA=OLD
        self.fixture_marker=str(uuid.uuid4());self.sql_started=False;self.target_verified=False;self.marker=self.tmp/'maintenance.json';self.control=None;self.last_marker=None;self.capture_receipts=None
    def guard_engine(self):
        need(os.environ.get('PHARA_PAIRED_MAINTENANCE_SYNTHETIC')=='1','explicit-maintenance-hosted-only');prior.hosted.HostedQuiet.guard_engine(self)
    def state(self,phase,**extra):
        data=canonical({'fixtureOnly':True,'nonce':self.nonce,'phase':phase,'sqlStarted':self.sql_started,'targetVerified':self.target_verified,**extra})
        tmp=self.tmp/'maintenance.next';need(not tmp.exists(),'marker-temp-collision')
        need((self.last_marker is None and not self.marker.exists()) or (self.last_marker is not None and self.marker.is_file() and not self.marker.is_symlink() and self.marker.read_bytes()==self.last_marker),'fixture-marker-drift')
        with open(tmp,'xb') as f:os.fchmod(f.fileno(),0o600);f.write(data);f.flush();os.fsync(f.fileno())
        os.replace(tmp,self.marker);fd=os.open(self.tmp,os.O_DIRECTORY);os.fsync(fd);os.close(fd);self.last_marker=data
    def barrier(self,pair):
        for k in KINDS:
            need(self.query(pair[k],"SELECT NOT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend');")=='t','maintenance-writer-barrier')
        if self.control is not None:need(not self.inspect('network',self.control)['Containers'],'maintenance-private-ingress-barrier')
    def exact(self,pair,which,schemas):
        for k in KINDS:need(self.ledger(pair[k])==list(range(1,schemas[k]+1)),'maintenance-exact-ledger')
        got={}
        for path in self.source_manifest[which]:
            k='messenger' if '/messenger-' in path else 'workspace'
            raw=base.source(ROOT,{'path':path,'sha256':self.source_manifest['files'][path]})
            if 'prior-voice' in path or 'voice-target' in path:raw=b'SET search_path=public,pg_catalog;\n'+raw
            got[path]=self.query(pair[k],raw)
        contract.checks_match(self.source_manifest,which,got)
        for k,table in [('workspace','phara_platform_config'),('messenger','messenger_platform_config')]:
            need(self.query(pair[k],f"SELECT (SELECT count(*) FROM public.{table})=1 AND EXISTS(SELECT 1 FROM public.{table} WHERE singleton AND server_scope='{SCOPE}'::uuid); ")=='t','maintenance-exact-scope')
        return got
    def stable_db(self,pair):
        out={}
        for k in KINDS:
            i=self.inspect('container',pair[k]['id']);n=self.inspect('network',pair[k]['net']);need(i['Config']['Labels']['phara.local.paired.schema']==self.nonce and not i['HostConfig']['PortBindings'] and n['Internal'] is True,'maintenance-db-boundary')
            out[k]={'id':i['Id'],'image':i['Image'],'net':n['Id'],'mounts':i['Mounts']}
        return sha(canonical(out))
    def keys(self):
        p=self.tmp/'presence-keys';p.mkdir(mode=0o700);ca=p/'ca';ca.mkdir(mode=0o700)
        def openssl(*a):
            r=subprocess.run(['openssl',*a],cwd=ca,stdout=subprocess.PIPE,stderr=subprocess.PIPE,check=False);need(r.returncode==0,'synthetic-openssl');return r.stdout
        openssl('genpkey','-algorithm','ED25519','-out','ca.key');openssl('req','-new','-x509','-key','ca.key','-out','ca.pem','-days','1','-subj','/CN=Disposable maintenance CA','-addext','basicConstraints=critical,CA:TRUE','-addext','keyUsage=critical,keyCertSign,cRLSign')
        for name,ext in [('app','extendedKeyUsage=serverAuth\nsubjectAltName=DNS:app'),('direct','extendedKeyUsage=clientAuth')]:
            (ca/(name+'.ext')).write_text('basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\n'+ext+'\n',encoding='ascii')
            openssl('genpkey','-algorithm','ED25519','-out',name+'.key');openssl('req','-new','-key',name+'.key','-out',name+'.csr','-subj','/CN='+name);openssl('x509','-req','-in',name+'.csr','-CA','ca.pem','-CAkey','ca.key','-CAcreateserial','-out',name+'.pem','-days','1','-extfile',name+'.ext')
            pub=openssl('x509','-in',name+'.pem','-pubkey','-noout');r=subprocess.run(['openssl','pkey','-pubin','-outform','DER'],input=pub,stdout=subprocess.PIPE,stderr=subprocess.PIPE,check=False);need(r.returncode==0,'synthetic-spki');(ca/(name+'.spki')).write_bytes(hashlib.sha256(r.stdout).hexdigest().encode('ascii'))
        openssl('genpkey','-algorithm','ED25519','-out','ticket.key');ticket=openssl('pkey','-in','ticket.key','-pubout','-outform','DER');need(ticket[:12]==bytes.fromhex('302a300506032b6570032100') and len(ticket)==44,'synthetic-ticket-public');(ca/'ticket-public').write_bytes(ticket[12:])
        for name in ('direct-request','direct-response'):(ca/name).write_bytes(secrets.token_bytes(32))
        self.keydirs={};pins={}
        for role,names in [('workspace',('ca.pem','app.pem','app.key','direct.spki','ticket-public','direct-request','direct-response')),('messenger',('ca.pem','direct.pem','direct.key','app.spki','ticket-public','direct-request','direct-response'))]:
            # Parent stays 0700. The mounted leaf must be readable by the
            # synthetic container UID10001; mkdir(mode) honors inherited
            # umask077 and silently creates 0700 without explicit chmod.
            path=p/role;path.mkdir(mode=0o755);path.chmod(0o755)
            need((p.stat().st_mode&0o777)==0o700 and (path.stat().st_mode&0o777)==0o755,'synthetic-key-bind-permissions');self.keydirs[role]=path
            for name in names:
                dest=path/name;dest.write_bytes((ca/name).read_bytes());dest.chmod(0o444);pins[role+'/'+name]=sha(dest.read_bytes())
        self.key_pin=sha(canonical(pins))
    def key_unchanged(self):
        need(all((p.parent.stat().st_mode&0o777)==0o700 and (p.stat().st_mode&0o777)==0o755 and all((n.stat().st_mode&0o777)==0o444 for n in p.iterdir()) for p in self.keydirs.values()),'synthetic-key-bind-permissions')
        actual={k+'/'+n.name:sha(n.read_bytes()) for k,p in self.keydirs.items() for n in p.iterdir()};need(sha(canonical(actual))==self.key_pin,'maintenance-synthetic-key-drift')
    def source_compile(self,phase,root,vol,user,command,*extra):
        # Only exact read-only source, public Go module cache and output volume
        # are mounted. This is executed before ANY database/key setup. On
        # failure publish bounded source-compiler diagnostics, never command,
        # environment, container inspect or runtime/SQL/credential output.
        self.phase=phase
        args=self.common(user=user,memory='2g')+['--read-only','--tmpfs','/tmp:rw,exec,nosuid,nodev,size=1073741824','-e','HOME=/tmp','-e','GOTOOLCHAIN=local','-e','GOPROXY=off','-e','GOSUMDB=off','-e','GOFLAGS=-mod=readonly','-e','GOMODCACHE=/go/pkg/mod','-e','GOCACHE=/local-cache','-e','GOMAXPROCS=2','-e','CGO_ENABLED=0',*self.bind(root,'/src'),*self.bind(self.cache/'go-mod','/go/pkg/mod',False),*self.bind(self.cache/'go-build','/local-cache',False),*self.volmount(vol,'/out'),*extra,'-w','/src','--entrypoint','sh',base.GO,'-ec',command]
        p=base.invoke(['docker',*args],timeout=600,check=False)
        if p.returncode!=0:
            raw=(p.stdout+p.stderr)[-8192:].decode('utf-8','replace')
            lines=[''.join(c if c.isprintable() or c=='\t' else '?' for c in line)[:400] for line in raw.splitlines()[-40:]]
            print('Source-only compiler diagnostics ('+phase+') exit='+str(p.returncode)+'\n'+'\n'.join(lines),flush=True)
            raise base.Refused('source-compile-failed')
    def compile_all(self,root,vol,kind):
        # Hosted build_user initializes ownership. After chown the root helper
        # has no FOWNER and cannot chmod it a second time. Initialize once per
        # newly created fixture volume, not once per compilation phase.
        self.phase='maintenance-compile-'+kind+'-volume-init'
        user=self.build_user(vol)
        self.source_compile('maintenance-compile-'+kind+'-owner-migrator',root,vol,user,'umask 022; go build -trimpath -buildvcs=false -o /out/phara ./cmd/phara')
        self.source_compile('maintenance-compile-'+kind+'-messenger-migrator',root,vol,user,'umask 022; go build -trimpath -buildvcs=false -o /out/phara-messenger ./cmd/phara-messenger')
        # Copy checked-in source into disposable private tmpfs and add only one
        # exact test file. Do not rely on Go overlay directory/file extension
        # discovery; original clean source trees and caches are unchanged.
        for role,pkg in [('owner','auth'),('messenger','messenger')]:
            command='umask 022; mkdir /tmp/probe-src; cp -R /src/. /tmp/probe-src/; cd /tmp/probe-src; cp /probes/maintenance-'+role+'-probe.go.txt internal/'+pkg+'/paired_maintenance_probe_test.go; go test -c -buildvcs=false -vet=off -tags phara_paired_maintenance_fixture -o /out/'+role+'-probe ./internal/'+pkg
            self.source_compile('maintenance-compile-'+kind+'-'+role+'-probe',root,vol,user,command,*self.bind(HERE,'/probes'))
    def network_action(self,action,*args):
        # Only known synthetic private network create/connect commands. Never
        # echo raw stderr, endpoint IDs, host addresses, or foreign metadata.
        need(action in ('create','connect'),'maintenance-network-action')
        p=base.invoke(['docker','network',action,*args],timeout=60,check=False)
        if p.returncode!=0:
            raw=(p.stdout+p.stderr)[-4096:].decode('utf-8','replace').lower()
            categories=(('user specified ip address','explicit-subnet-required'),('user configured subnets','explicit-subnet-required'),('overlap','overlapping-pool'),('address already in use','address-in-use'),('already exists','existing-endpoint'),('already connected','existing-endpoint'),('no such','missing-network-or-container'),('is not in the subnet','address-outside-pool'),('permission denied','permission-denied'))
            category=next((v for pattern,v in categories if pattern in raw),'network-command-failed')
            print('Synthetic private network '+action+' refused: '+category+' exit='+str(p.returncode),flush=True)
            raise base.Refused('maintenance-network-'+category)
        return p.stdout.decode('ascii').strip()
    def private_control(self):
        # Docker refuses network connect --ip on automatically allocated IPAM.
        # Explicit user subnet, collision checked against current local daemon
        # network pools; unrelated networks are observed, never changed.
        used=[]
        for name in self.out('network','ls','--quiet','--no-trunc').splitlines():
            need(re.fullmatch('[a-f0-9]{64}',name),'maintenance-local-network-id')
            for item in self.inspect('network',name).get('IPAM',{}).get('Config') or []:
                if item.get('Subnet'):
                    n=ipaddress.ip_network(item['Subnet'],strict=True)
                    if n.version==4:used.append(n)
        candidates=(ipaddress.ip_network('10.251.'+str(i)+'.0/29') for i in range(256))
        sub=next((n for n in candidates if not any(n.overlaps(prior) for prior in used)),None);need(sub is not None,'maintenance-private-subnet-unavailable')
        name=self.prefix+'-private-control';need(self.d('network','inspect',name,check=False).returncode!=0,'maintenance-network-collision')
        ident=self.network_action('create','--internal','--subnet',str(sub),'--gateway',str(sub.network_address+1),'--label',self.label,name)
        self.networks.append(name);n=self.inspect('network',name)
        need(n['Id']==ident and n['Internal'] is True and not n['EnableIPv6'] and n['Labels']['phara.local.paired.schema']==self.nonce and n['IPAM']['Config']==[{'Subnet':str(sub),'Gateway':str(sub.network_address+1)}],'maintenance-explicit-private-network')
        return name
    def probe_diagnostic(self,role,logs,state):
        # Never output actual Go text, SQL, DSN, stack, cert, or raw inspect.
        # Select fixed allowlisted stage/failure markers only, bounded input.
        need(role in ('owner','messenger'),'maintenance-probe-role')
        stages={'start','dsn','db-connect','binding','schema-version','db-marker','self-presence','board-read','board-comments','board-live','keys','private-server','control-ip','listener','messenger-ready','wrong-incarnation','signed-readiness','channel-info','channel-info-read','voice-preferences','foreign-ledger','discussion-route'}
        failures=stages|{'self-presence-current','key-read','peer-pin','ticket-public','listener-ended','probe-timeout','unexpected-operation','foreign-scope','direct-current','members-current','foreign-member','foreign-transport','default-route','binary-missing'}
        categories={'false','deadline','canceled','database-error','refused','sqlstate-28P01','sqlstate-28000','sqlstate-42501','sqlstate-42P01','sqlstate-42703','sqlstate-3D000','sqlstate-08006','sqlstate-08001','sqlstate-57014','sqlstate-23505','sqlstate-23514'}
        stage='no-source-stage';failure='no-source-failure';category='none'
        prefix='PAIRED_'+role.upper()+'_PROBE_'
        for line in logs[-65536:].decode('utf-8','replace').splitlines():
            if line.startswith(prefix+'STAGE:') and line[len(prefix+'STAGE:'):] in stages:stage=line[len(prefix+'STAGE:'):]
            if line.startswith(prefix+'FAIL:'):
                fields=line[len(prefix+'FAIL:'):].split(':')
                if len(fields)==2 and fields[0] in failures and fields[1] in categories:failure,category=fields
            if line in ('PAIRED_PROBE_SHELL_FAIL:default-route','PAIRED_PROBE_SHELL_FAIL:binary-missing'):failure=line.rsplit(':',1)[1];category='refused'
        rc=state.get('ExitCode');rc=rc if type(rc) is int and 0<=rc<=255 else -1
        print('Synthetic '+role+' probe stage='+stage+' failure='+failure+' category='+category+' exit='+str(rc)+' oom='+str(state.get('OOMKilled') is True).lower(),flush=True)
    def probe_logs(self,container):
        p=base.invoke(['docker','logs','--tail','100',container],timeout=30,check=False);need(p.returncode==0,'maintenance-probe-logs');return p.stdout+p.stderr
    def probe_container(self,db,vol,schemas,inc,phase):
        k=db['kind'];name=self.prefix+'-'+phase+'-'+k;binary='owner-probe' if k=='workspace' else 'messenger-probe';test='TestPairedMaintenanceOwnerProbe' if k=='workspace' else 'TestPairedMaintenanceMessengerProbe'
        args=['create','--name',name,'--label',self.label,'--network',db['net'],'--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','512m','--memory-swap','512m','--cpus','2','--read-only','--tmpfs','/tmp:rw,noexec,nosuid,nodev,size=16777216',*self.volmount(vol,'/bin-fixture',True),*self.bind(self.keydirs[k],'/probe-keys'),'-e','GITHUB_ACTIONS=true','-e','RUNNER_ENVIRONMENT=github-hosted','-e','PHARA_PAIRED_MAINTENANCE_PROBE=1','-e','PHARA_TEST_DB_MARKER='+self.fixture_marker,'-e','PHARA_TEST_SCOPE='+SCOPE,'-e','PHARA_TEST_INC='+inc,'-e','PHARA_TEST_WORKSPACE_SCHEMA='+str(schemas['workspace']),'-e','PHARA_TEST_MESSENGER_SCHEMA='+str(schemas['messenger']),'-e','PHARA_TEST_CONTROL_IP='+self.control_ip,'-e',f"DATABASE_URL=postgres://{db['role']}:{self.password}@{db['alias']}:5432/{db['db']}?sslmode=disable",'--entrypoint','sh',base.GO,'-ec',"awk '$2==\"00000000\"{bad=1} END{exit bad}' /proc/net/route || { echo PAIRED_PROBE_SHELL_FAIL:default-route; exit 90; }; test -x /bin-fixture/$1 || { echo PAIRED_PROBE_SHELL_FAIL:binary-missing; exit 91; }; exec /bin-fixture/$1 -test.run ^$2$ -test.v -test.timeout=100s",'fixture',binary,test]
        i=self.out(*args);self.containers.append(i)
        attach=['network','connect']+(['--ip',self.control_ip,'--alias','app'] if k=='workspace' else [])+[self.control,i]
        self.network_action('connect',*attach[2:]);v=self.inspect('container',i);need(v['Config']['Labels']['phara.local.paired.schema']==self.nonce and not v['HostConfig']['PortBindings'],'maintenance-probe-boundary');return i
    def remove_probe(self,i):
        v=self.inspect('container',i);need(v['Config']['Labels']['phara.local.paired.schema']==self.nonce,'maintenance-probe-stop-label')
        if v['State']['Running']:self.d('stop','-t','5',i)
        self.d('container','rm',i)
    def probe(self,pair,vol,schemas,inc,phase):
        # Sticky marker is a test-only equivalent; never run old after first SQL.
        need((schemas==OLD and not self.sql_started) or (schemas==TARGET and self.sql_started and self.target_verified),'maintenance-incompatible-runtime-refused')
        self.key_unchanged();owner=self.probe_container(pair['workspace'],vol,schemas,inc,phase)
        self.d('start',owner)
        try:
            for _ in range(60):
                logs=self.probe_logs(owner);state=self.inspect('container',owner)['State']
                if b'PAIRED_OWNER_PROBE_LISTENING' in logs.splitlines() and state['Running']:break
                if not state['Running']:
                    self.probe_diagnostic('owner',self.probe_logs(owner),state);raise base.Refused('maintenance-owner-probe-failed')
                time.sleep(.5)
            else:
                self.probe_diagnostic('owner',self.probe_logs(owner),self.inspect('container',owner)['State']);raise base.Refused('maintenance-owner-listener-timeout')
            writer=self.probe_container(pair['messenger'],vol,schemas,inc,phase)
            try:
                p=self.d('start','-a',writer,timeout=70,check=False)
                if p.returncode!=0 or b'PAIRED_MESSENGER_PROBE_PASS' not in p.stdout+p.stderr:
                    self.probe_diagnostic('messenger',self.probe_logs(writer),self.inspect('container',writer)['State']);raise base.Refused('maintenance-messenger-probe-failed')
            finally:self.remove_probe(writer)
        finally:self.remove_probe(owner)
        self.barrier(pair)
    def backup(self,db,res,root,helpers,operation,point=None):
        value=super().backup(db,res,root,helpers,operation,point)
        if self.capture_receipts is not None and operation in ('status','restore'):
            self.capture_receipts[operation][db['kind']]=value
        return value
    def attachment_check(self,resources):
        # Same exact prior attachment byte proof, with bounded diagnostic
        # categories and separate inherited source/restore ordinals. Never
        # print paths or bytes. The volume is disposable and read-only.
        self.attachment_ordinal+=1
        need(self.attachment_ordinal in (1,2,3),'maintenance-attachment-proof-order')
        self.phase=self.attachment_suffix+'-attachment-'+('source-before','source-after','restored')[self.attachment_ordinal-1]
        v=resources['workspace']['data'];need(v in self.volumes and self.inspect('volume',v)['Labels']['phara.local.paired.schema']==self.nonce,'maintenance-attachment-volume')
        command='test ! -L /fixture-data/attachments/$1 || exit 81; test -f /fixture-data/attachments/$1 || exit 82; test "$(find /fixture-data/attachments -mindepth 1 -maxdepth 1 | wc -l)" = 1 || exit 83; sha256sum /fixture-data/attachments/$1 | cut -d" " -f1'
        args=self.common()+['--read-only',*self.volmount(v,'/fixture-data',True),'--entrypoint','sh',base.BACKUP,'-ec',command,'fixture',m011.ATTACHMENT_ID]
        p=base.invoke(['docker',*args],timeout=60,check=False)
        reasons={81:'symlink',82:'missing',83:'count'}
        if p.returncode!=0:
            print('Synthetic attachment '+self.phase+' refused: '+reasons.get(p.returncode,'helper-failure'),flush=True);raise base.Refused('maintenance-attachment-'+reasons.get(p.returncode,'helper-failure'))
        need(p.stdout.decode('ascii').strip()==m011.ATTACHMENT_SHA,'maintenance-attachment-byte-mismatch')
    def verified_pair(self,pair,resources,root,helpers,suffix,schemas,catalogs,which):
        self.barrier(pair);barrier=int(time.time());self.capture_receipts={'status':{},'restore':{}};self.attachment_suffix=suffix;self.attachment_ordinal=0
        try:
            result=m011.M011.encrypted_pair(self,pair,resources,root,helpers,suffix,schemas,catalogs)
            need(self.attachment_ordinal==3,'maintenance-all-attachments-proved')
            contract.pair(self.source_manifest,which,self.capture_receipts['status'],self.capture_receipts['restore'],sha(SCOPE.encode('ascii')),barrier,int(time.time()))
            return result
        finally:self.capture_receipts=None
    def stable_rows(self,pair,exclude=None):
        out={}
        for k in KINDS:
            names=self.query(pair[k],"SELECT relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND relkind IN('r','p','m','S') ORDER BY relname").splitlines()
            ledger='phara_schema_migrations' if k=='workspace' else 'messenger_schema_migrations';skip=[ledger]+([n for n in names if n not in exclude[k]] if exclude else [])
            out[k]=(names,self.fingerprints(pair[k],skip)[1])
        return out
    def run(self):
        self.guard_engine();self.phase='maintenance-compile-inputs';oldbin=self.vol('old-bin');targetbin=self.vol('target-bin')
        self.compile_all(self.old,oldbin,'old');self.compile_all(ROOT,targetbin,'target')
        self.phase='maintenance-fixture-keys';self.keys()
        keys=self.vol('keys');recipients=self.vol('recipients')
        for v in (keys,recipients):self.init_vol(v,'chmod 700 /setup; chown 10001:10001 /setup')
        self.d(*self.common(),'--read-only',*self.volmount(keys,'/keys'),*self.volmount(recipients,'/recipients'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; age-keygen -o /keys/identity >/dev/null 2>&1; age-keygen -y /keys/identity > /recipients/recipients.txt')
        pair={k:self.pg(k,'source-'+k,'postgres' if k=='workspace' else 'messenger-postgres') for k in KINDS}
        self.phase='maintenance-old-registry';self.binary(pair['workspace'],oldbin,'migrate',m011.OLD_APPROVALS['workspace']);self.query(pair['workspace'],"UPDATE public.phara_platform_config SET server_scope='"+SCOPE+"' WHERE singleton AND NOT capture_enabled;",False)
        self.binary(pair['messenger'],oldbin,'migrate',m011.OLD_APPROVALS['messenger']+m011.TARGET_APPROVALS)
        self.platform_reader(pair['workspace'],True)
        self.query(pair['workspace'],(HERE/'baseline-workspace-seed.sql').read_bytes(),False);self.query(pair['messenger'],(HERE/'baseline-messenger-seed.sql').read_bytes(),False)
        for name in ('baseline-presence-seed.sql','baseline-board-seed.sql'):
            raw=(HERE/name).read_bytes();need(raw.count(b'generate_series(1,71)')==1,'maintenance-historical-seed-guard');self.query(pair['workspace'],raw.replace(b'generate_series(1,71)',b'generate_series(1,72)'),False)
        self.platform_reader(pair['workspace'])
        self.query(pair['messenger'],"INSERT INTO public.messenger_channel_personal_preferences(membership_id,version,favorite,mute_requested) SELECT id,3,true,false FROM public.messenger_channel_members WHERE channel_id='00000000-0000-4000-8000-000000000201' AND account_id=1 AND left_at IS NULL; INSERT INTO public.messenger_channel_info_metadata(channel_id,kind,visibility,version,header,handle) VALUES('00000000-0000-4000-8000-000000000201','text','private',4,'Synthetic M011 header','synthetic_handle'); INSERT INTO public.messenger_voice_social_preferences(account_id,version,ring_enabled,do_not_disturb,ignored_account_ids) VALUES(1,3,true,false,'{}');",False)
        for k in KINDS:self.d('exec',pair[k]['id'],'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c',f"COMMENT ON DATABASE {pair[k]['db']} IS '{self.fixture_marker}';")
        inc=self.query(pair['workspace'],"SELECT incarnation::text FROM public.phara_presence_review_epoch WHERE singleton AND phase='open';");need(base.UUID.fullmatch(inc) if hasattr(base,'UUID') else re.fullmatch('[a-f0-9-]{36}',inc),'maintenance-open-incarnation')
        self.exact(pair,'oldChecks',OLD);anchor=self.stable_db(pair)
        self.control=self.private_control();n=self.inspect('network',self.control);sub=ipaddress.ip_network(n['IPAM']['Config'][0]['Subnet']);need(sub.version==4 and sub.is_private and sub.num_addresses>=8,'maintenance-private-subnet');self.control_ip=str(sub.network_address+2);network_id=n['Id']
        # Seed the exact already-proved M011 task attachment reference AND
        # bytes before the old probe's quiescent barrier. A file without DB
        # metadata is deliberately not restored by the backup helper.
        self.phase='maintenance-old-attachment-seed'
        self.query(pair['workspace'],"INSERT INTO phara_task_attachment_files(id,name,size,preview) VALUES('"+m011.ATTACHMENT_ID+"','Synthetic file',"+str(len(m011.ATTACHMENT_CONTENT))+",false); INSERT INTO phara_task_attachments(task_id,file_id) VALUES(1,'"+m011.ATTACHMENT_ID+"');",False)
        need(self.query(pair['workspace'],"SELECT (SELECT count(*) FROM phara_task_attachment_files WHERE id='"+m011.ATTACHMENT_ID+"' AND size="+str(len(m011.ATTACHMENT_CONTENT))+" AND NOT preview)=1 AND (SELECT count(*) FROM phara_task_attachments WHERE task_id=1 AND file_id='"+m011.ATTACHMENT_ID+"')=1;")== 't','maintenance-attachment-owner-reference')
        resources={k:self.resources('prepoint-'+k,k,keys,recipients) for k in KINDS}
        self.d(*self.common(),'--read-only',*self.volmount(resources['workspace']['data'],'/fixture-data'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; test ! -e /fixture-data/attachments/$1; printf %s "$2" > /fixture-data/attachments/$1','fixture',m011.ATTACHMENT_ID,m011.ATTACHMENT_CONTENT.decode('ascii'))
        self.phase='maintenance-old-active-probes';self.probe(pair,oldbin,OLD,inc,'old');self.state('writers-stopped',anchors=anchor,controlNetwork=network_id)
        self.phase='maintenance-prepoint';oldcopy,_,oldpair,oldrestore=self.verified_pair(pair,resources,self.old,self.old_helpers,'old-restore',OLD,OLD_CAT,'old')
        self.exact(oldcopy,'oldChecks',OLD);[self.remove_probe(oldcopy[k]['id']) for k in KINDS];self.barrier(pair);self.state('prepoint-verified',pair=oldpair,restore=oldrestore)
        # Real missing-approval refusals before any migration dispatch. The exact
        # old pair remains usable; no old service starts after SQL marker.
        self.phase='maintenance-unapproved-refusal';self.binary(pair['workspace'],targetbin,'migrate',assert_refusal=True);self.binary(pair['messenger'],targetbin,'migrate',assert_refusal=True);self.exact(pair,'oldChecks',OLD)
        durable=self.stable_rows(pair);self.barrier(pair);self.sql_started=True;self.state('migration-started',prepoint=oldpair)
        self.phase='maintenance-owner-migration';self.binary(pair['workspace'],targetbin,'migrate',('-e','PHARA_WORKSPACE_M073_APPROVAL='+TARGET_CAT['workspace']))
        # Actual partial ledger73/11. Sticky state forbids old and target probes.
        need(self.ledger(pair['workspace'])[-1]==73 and self.ledger(pair['messenger'])[-1]==11,'maintenance-partial-ledger')
        for schema,vol in ((OLD,oldbin),(TARGET,targetbin)):
            try:self.probe(pair,vol,schema,inc,'partial');raise AssertionError('partial-runtime-started')
            except base.Refused:pass
        self.phase='maintenance-messenger-migration';self.binary(pair['messenger'],targetbin,'migrate',('-e','PHARA_MESSENGER_M012_APPROVAL='+prev.P12,'-e','PHARA_MESSENGER_M013_APPROVAL='+prev.P13))
        self.exact(pair,'targetChecks',TARGET);need(self.query(pair['workspace'],"SELECT NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs);")=='t' and self.query(pair['messenger'],"SELECT NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_discussion_follows);")=='t','maintenance-no-new-delivery-or-follows');self.target_verified=True;self.state('target-schema-verified')
        after=self.stable_rows(pair,{k:v[0] for k,v in durable.items()});need(all(after[k][1]==durable[k][1] for k in KINDS),'maintenance-original-durable-rows-preserved')
        need(self.stable_db(pair)==anchor and self.inspect('network',self.control)['Id']==network_id,'maintenance-anchor-drift');self.barrier(pair)
        self.phase='maintenance-postpoint';targetres={k:self.resources('postpoint-'+k,k,keys,recipients) for k in KINDS};targetres['workspace']['data']=resources['workspace']['data']
        newcopy,_,newpair,newrestore=self.verified_pair(pair,targetres,ROOT,self.target_helpers,'target-restore',TARGET,TARGET_CAT,'target')
        self.exact(newcopy,'targetChecks',TARGET);[self.remove_probe(newcopy[k]['id']) for k in KINDS];need(newpair!=oldpair and newrestore!=oldrestore,'maintenance-new-independent-pair');self.barrier(pair);self.state('postpoint-verified',pair=newpair,restore=newrestore)
        self.phase='maintenance-target-active-probes';self.probe(pair,targetbin,TARGET,inc,'target');need(self.stable_db(pair)==anchor and self.inspect('network',self.control)['Id']==network_id,'maintenance-target-anchor-drift');self.key_unchanged()
        self.exact(pair,'targetChecks',TARGET);self.state('fixture-complete')
        return {'fixtureOnly':True,'schema':TARGET,'oldPairSHA256':oldpair,'oldRestoreSHA256':oldrestore,'targetPairSHA256':newpair,'targetRestoreSHA256':newrestore,'result':'actual-paired-registry-recovery-private-mtls-board-channel-info-voice-preference-continuity','limitations':['no production marker conversion','no public gateway or SFU media call','no DND/discussions activation']}

def main():
    prior.identity.hosted();need(os.environ.get('PHARA_PAIRED_MAINTENANCE_SYNTHETIC')=='1','explicit-maintenance-hosted-only')
    p=argparse.ArgumentParser()
    for arg in ('revision','old-source','cache','backup-archive','backup-receipt','backup-receipt-sha'):p.add_argument('--'+arg,required=True)
    a=p.parse_args();runner=pathlib.Path(os.environ['RUNNER_TEMP']).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    need(ROOT.parent==runner/'.worktrees' and cache==ROOT.parent/'local-test-cache','hosted-source-cache-boundary')
    need(base.git(ROOT,'rev-parse','HEAD')==a.revision and base.HEX.fullmatch(a.revision) and not base.git(ROOT,'status','--porcelain','--untracked-files=all'),'exact-clean-review-source')
    for manifest in ('source.sha256','source.m011.sha256','source.m013.sha256','source.maintenance.sha256'):
        for line in (HERE/manifest).read_text(encoding='ascii').splitlines():
            digest,name=line.split('  ');need(base.HEX.fullmatch(digest) and re.fullmatch('[a-zA-Z0-9_.-]+',name) and sha((HERE/name).read_bytes())==digest,'fixture-source-pin')
    old=pathlib.Path(a.old_source).resolve(strict=True);need(old.parent==ROOT.parent and old!=ROOT and base.git(old,'rev-parse','HEAD')==prior.OLD and not base.git(old,'status','--porcelain','--untracked-files=all'),'exact-old-source')
    archive=pathlib.Path(a.backup_archive).resolve(strict=True);receipt=pathlib.Path(a.backup_receipt).resolve(strict=True);need(archive.parent==runner and receipt.parent==runner and base.HEX.fullmatch(a.backup_receipt_sha),'hosted-fixture-artifact-path')
    with tempfile.TemporaryDirectory(prefix='.maintenance-pair-fixture-',dir=ROOT.parent) as temp:
        scratch=pathlib.Path(temp)
        with open(scratch/'fixture.lock','xb') as lock:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB);fixture=Rehearsal(cache,scratch,old,archive,receipt,a.backup_receipt_sha)
            try:result=fixture.run()
            except BaseException as error:quiet.report_phase_failure(fixture,error);raise
            finally:fixture.cleanup()
            print(canonical(result).decode('ascii'))
if __name__=='__main__':
    def interrupted(*_):raise KeyboardInterrupt
    signal.signal(signal.SIGTERM,interrupted)
    try:main()
    except Exception as e:sys.exit('Hosted maintenance rehearsal refused/incomplete: '+base.failure_code(e)+'; no production action')
