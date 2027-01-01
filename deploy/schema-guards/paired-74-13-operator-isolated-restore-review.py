"""Concrete isolated restore provisioning using the proven paired fixture's
PG role/bootstrap and authenticated backup helper sequence. No CLI, no live
run; caller must hold original FD9 and exact explicit maintenance approval.
"""
import hashlib,json,os,pathlib,re,secrets,time
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
SCHEMAS={'old':{'workspace':72,'messenger':11},'target':{'workspace':74,'messenger':13}}
RETIRED={'workspace':{'phara_web_sessions','phara_draft_voice_canary_owner_actions','phara_platform_outbox','phara_platform_aggregate_versions','phara_presence_review_epoch','phara_presence_review_catalog_actions','phara_presence_review_activity','phara_presence_review_leases','phara_presence_review_connection_handles','phara_presence_review_app_socket_bindings','phara_presence_review_notification_policy_actions','phara_draft_quiet_step_up_actions','phara_presence_review_notification_permits','phara_presence_review_app_presentations','phara_draft_quiet_durable_permits','phara_draft_quiet_fence_context','phara_draft_quiet_fence_outbox'},'messenger':{'messenger_draft_quiet_fence_context','messenger_draft_quiet_fence_recipient','messenger_draft_quiet_receiver_leases','messenger_draft_quiet_fence_inbox','messenger_channel_mention_review_dispatch'}}
HELPERS={'workspace':{'backup.py':'workspace-backup-common.py','messenger-backup.py':'workspace-backup-storage.py','workspace-local-backup.py':'workspace-local-backup.py'},'messenger':{'backup.py':'messenger-backup-common.py','messenger-backup.py':'messenger-backup.py'}}
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
KEEPER_PG_VOLUME='/var/lib/postgresql/data'
KEEPER_TMPFS='rw,noexec,nosuid,nodev,size=1048576,uid=10001,gid=10001,mode=0700'
def keeper_mounts_ok(mounts,tmpfs,data):
    need(type(mounts) is list and type(tmpfs) is dict and set(tmpfs)=={KEEPER_PG_VOLUME} and set(tmpfs[KEEPER_PG_VOLUME].split(','))==set(KEEPER_TMPFS.split(',')),'restore-attachment-keeper-pg-tmpfs')
    keep=[x for x in mounts if x.get('Destination')=='/keep'];need(len(keep)==1 and keep[0]['Type']=='volume' and keep[0]['Name']==data and keep[0]['RW'] is False,'restore-attachment-keeper-mount')
    # Docker Engine may also enumerate the explicit tmpfs in .Mounts. It must
    # be exactly the inherited PostgreSQL VOLUME destination, never anonymous
    # writable disk. No other volume/bind mount is allowed.
    extra=[x for x in mounts if x.get('Destination')!='/keep'];need(not extra or len(extra)==1 and extra[0].get('Type')=='tmpfs' and extra[0].get('Destination')==KEEPER_PG_VOLUME,'restore-attachment-keeper-unexpected-mount');return True
class Restore:
    def __init__(self,preflight,journal,recipient,recipient_approval,capacity):
        self.p=preflight;self.j=journal;self.recipient=recipient;self.recipient_approval=recipient_approval;self.capacity=capacity;self.projects={};self.active={};self.completed=set();self.p.host.lock();need(os.geteuid()>0 and pathlib.Path.cwd()==ROOT and HEX.fullmatch(recipient_approval) and capacity['pgTmpfsBytes']==536870912 and capacity['scratchTmpfsBytes']==268435456 and capacity['attachmentTmpfsBytes']==2147483648,'restore-host-capacity-boundary')
    def d(self,*args,**kw):self.p.host.lock();return self.p.runner.docker(*args,**kw)
    def out(self,*args,**kw):return self.d(*args,**kw).decode('ascii').strip()
    def view(self,k,i,expr):return self.p.runner.view(k,i,expr)
    def project(self,r,w,k):need((w,k) in self.projects,'restore-project-unclaimed');return self.projects[(w,k)]
    def labels(self,project):return ('--label','com.docker.compose.project='+project,'--label','phara.paired.restore='+project)
    def check_empty(self,project):
        for a in (('container','ls','--all','--quiet'),('network','ls','--quiet'),('volume','ls','--quiet')):need(self.d(*a,'--filter','label=com.docker.compose.project='+project)==b'','restore-project-collision')
    def volume(self,project,suffix,uid,size):
        name=project+'-'+suffix;opts='rw,noexec,nosuid,nodev,noswap,size='+str(size)+',mode=0700,uid='+str(uid)+',gid='+str(uid);need(self.out('volume','create',*self.labels(project),'--driver','local','--opt','type=tmpfs','--opt','device=tmpfs','--opt','o='+opts,name)==name,'restore-volume-create');need(self.view('volume',name,'.Labels')['phara.paired.restore']==project and self.view('volume',name,'.Options')=={'type':'tmpfs','device':'tmpfs','o':opts},'restore-volume-options');return name
    def mount(self,name,path,ro=False):return ('--mount','type=volume,source='+name+',target='+path+',volume-nocopy'+(',readonly' if ro else ''))
    def bind(self,path,target):need(path.resolve(strict=True)==path,'restore-bind-symlink');return ('--mount','type=bind,source='+str(path)+',target='+target+',readonly')
    def q(self,db,sql,role=None,write=False):
        k=db['kind'];chosen=role or ('phara' if k=='workspace' else 'phara_messenger');need(chosen in ('postgres','phara','phara_messenger','phara_messenger_bootstrap'),'restore-fixed-role');a=['exec','-i'];a+=[] if write else ['-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=10000'];a += [db['id'],'psql','-XAtq','-v','ON_ERROR_STOP=1','-U',chosen,'-d',db['db'],'-f','-'];raw=self.d(*a,data=sql.encode('ascii') if type(sql) is str else sql,timeout=60);need(len(raw)<=8192,'restore-query-output');return raw.decode('ascii').strip()
    def bootstrap(self,db,password):
        i=db['id'];role='phara' if db['kind']=='workspace' else 'phara_messenger';target=db['db']
        def admin(sql,dbname='postgres'):self.d('exec','-i',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d',dbname,'-f','-',data=sql.encode('ascii'),timeout=60)
        admin(f"CREATE ROLE {role} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '{password}';")
        if db['kind']=='messenger':
            admin('CREATE ROLE phara_messenger_bootstrap LOGIN SUPERUSER; CREATE DATABASE messenger OWNER phara_messenger_bootstrap; ALTER ROLE phara_messenger NOINHERIT;');admin('REVOKE ALL ON DATABASE messenger FROM PUBLIC; GRANT CONNECT ON DATABASE messenger TO phara_messenger; REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO phara_messenger;','messenger')
        else:
            admin('CREATE DATABASE phara OWNER phara;');admin('CREATE ROLE phara_platform LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS;','phara');self.q(db,'GRANT CONNECT ON DATABASE phara TO phara_platform; GRANT USAGE ON SCHEMA public TO phara_platform;',write=True)
    def fingerprint(self,query,kind,full=False):
        # Same relation/sequence digest algorithm as actual paired fixture;
        # no raw row bodies leave SQL. All retained rows must match exactly.
        rels=[];data=[];base="SELECT c.relkind::text||'|'||c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p','m','S') ORDER BY c.relname"
        for offset in range(0,512,12):
            page=query(base+f' LIMIT 12 OFFSET {offset};').splitlines();need(len(page)<=12,'restore-relation-page');rels.extend(page)
            if len(page)<12:break
        else:raise Refused('restore-relation-count-bound')
        need(len(rels)==len(set(rels)) and rels,'restore-relation-inventory')
        for row in rels:
            typ,name=row.split('|');need(typ in ('r','p','m','S') and re.fullmatch('[a-z][a-z0-9_]*',name),'restore-relation-shape')
            if not full and name in RETIRED[kind]:continue
            q=f"SELECT '{name}',last_value,is_called FROM public.\"{name}\";" if typ=='S' else f"SELECT '{name}',count(*),encode(sha256(convert_to(coalesce(string_agg(to_jsonb(t)::text,chr(10) ORDER BY to_jsonb(t)::text),''),'UTF8')),'hex') FROM public.\"{name}\" t;"
            data.append(query(q))
        return sha(canonical(data))
    def source_query(self,k,sql):return self.p.runner.db_query(k,sql.encode('ascii'),'phara' if k=='workspace' else 'phara_messenger')
    def source_fingerprint(self,k,full=False):return self.fingerprint(lambda s:self.source_query(k,s),k,full)
    def run_authenticated_restore(self,r,w,k,status,store,image):
        try:return self._run_authenticated_restore(r,w,k,status,store,image)
        except Exception:
            if (w,k) in self.active:self.cleanup_owned(w,k)
            raise
    def _run_authenticated_restore(self,r,w,k,status,store,image):
        self.j.exact(r);need(w in SCHEMAS and k in SCHEMAS[w] and (w,k) not in self.projects and r['phase']==('writers-stopped' if w=='old' else 'target-schema-verified') and r['sqlStarted'] is (w=='target') and status['schema']==SCHEMAS[w][k] and POINT.fullmatch(status['point']) and store['point']==status['point'],'restore-phase-or-point')
        transport=self.p.backup_only.verified_receipt(self.p)
        scope=r['approved']['oldPresence']['scope'];need(sha(scope.encode('ascii'))==status['scopeSHA256'],'restore-scope');self.p.runner.image_pin(image['tag'],image['image']);path,identity,pin=self.recipient.verify(r,image,self.recipient_approval)
        cpath=ROOT/'.schema-maintenance'/('paired-'+r['approvalSHA256'])/(w+'-'+k);cs=cpath.lstat();need(cpath.resolve(strict=True)==cpath and (cs.st_dev,cs.st_ino)==(store['device'],store['inode']) and cs.st_uid==10001,'restore-cipher-inode')
        stack=self.p.verify_backup_helpers(w)[k];need(stack==status['helperStackSHA256'],'restore-helper-stack');project='phara-'+k+'-restore-'+secrets.token_hex(12);self.check_empty(project);self.projects[(w,k)]=project;record={'project':project,'volumes':[],'network':None,'db':None,'attachmentKeeper':None,'sourceFull':self.source_fingerprint(k,True),'sourceDurable':self.source_fingerprint(k),'backupImage':image['image']};self.active[(w,k)]=record
        # A separate exact project label on every object, no network/volume
        # shared with source; all plaintext scratch/data in noswap tmpfs.
        net=self.out('network','create','--internal',*self.labels(project),project+'-net');need(HEX.fullmatch(net) and self.view('network',net,'.Internal') is True and self.view('network',net,'.EnableIPv6') is False and self.view('network',net,'.Labels')['phara.paired.restore']==project,'restore-network');record['network']=net
        dbvol=self.volume(project,'pg',999,self.capacity['pgTmpfsBytes']);record['volumes'].append(dbvol);scratch=self.volume(project,'scratch',10001,self.capacity['scratchTmpfsBytes']);record['volumes'].append(scratch);data=None
        if k=='workspace':
            data=self.volume(project,'attachments',10001,self.capacity['attachmentTmpfsBytes']);record['volumes'].append(data)
            # Docker local tmpfs volume lifetime follows active mounts. Keep
            # an exact isolated read-only attachment mount alive from init
            # through restore helper exit and independent byte verification;
            # otherwise Docker unmounts tmpfs at --rm and loses its contents.
            declared=self.view('image',image['image'],'.Config.Volumes');need(declared in (None,{KEEPER_PG_VOLUME:{}}),'restore-backup-image-declared-volumes')
            # The pinned backup image inherits postgres:17.12 VOLUME. Explicit
            # tiny tmpfs overrides it, so keeper cannot allocate a hidden
            # anonymous disk volume and exact owned cleanup remains complete.
            keeper=self.out('run','--pull','never','-d','--name',project+'-attachment-keeper',*self.labels(project),'--network','none','--read-only','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','64m','--memory-swap','64m','--pids-limit','16','--tmpfs',KEEPER_PG_VOLUME+':'+KEEPER_TMPFS,*self.mount(data,'/keep',True),'--entrypoint','sleep',image['image'],'3600');need(HEX.fullmatch(keeper),'restore-attachment-keeper-id');record['attachmentKeeper']=keeper
            need(self.view('container',keeper,'.Image')==image['image'] and self.view('container',keeper,'.Config.Labels')['phara.paired.restore']==project and self.view('container',keeper,'.HostConfig.NetworkMode')=='none' and self.view('container',keeper,'.State.Running') is True and not self.view('container',keeper,'.HostConfig.PortBindings'),'restore-attachment-keeper-boundary')
            keeper_mounts_ok(self.view('container',keeper,'.Mounts'),self.view('container',keeper,'.HostConfig.Tmpfs'),data)
            self.d('run','--rm','--pull','never','--network','none','--read-only','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','64m','--memory-swap','64m',*self.mount(data,'/setup'),'--entrypoint','sh',image['image'],'-ec','umask 077; test ! -e /setup/.phara-volume; touch /setup/.phara-volume')
        password=secrets.token_hex(32);pg=r['approved']['oldPresence']['anchors']['postgres' if k=='workspace' else 'messenger-postgres']['image'];need(IMAGE.fullmatch(pg) and self.view('image',pg,'.Os')=='linux' and self.view('image',pg,'.Architecture')=='amd64','restore-pg-image');alias='restore-postgres' if k=='workspace' else 'messenger-postgres';base=['run','--rm','--pull','never','--name',project+'-helper',*self.labels(project),'--network',net,'--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','512m','--memory-swap','512m','--read-only','--pids-limit','128','-i']
        i=self.out('run','--pull','never','-d','--name',project+'-pg',*self.labels(project),'--network',net,'--network-alias',alias,'--user','999:999','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','768m','--memory-swap','768m','--cpus','2',*self.mount(dbvol,'/var/lib/postgresql/data'),'--tmpfs','/var/run/postgresql:rw,nosuid,nodev,size=16777216,uid=999,gid=999,mode=0750','-e','POSTGRES_DB=postgres','-e','POSTGRES_USER=postgres','-e','POSTGRES_PASSWORD='+password,pg);need(HEX.fullmatch(i) and self.view('container',i,'.Image')==pg and self.view('container',i,'.Config.Labels')['phara.paired.restore']==project and not self.view('container',i,'.HostConfig.PortBindings'),'restore-pg-boundary');record['db']={'id':i,'kind':k,'db':'phara' if k=='workspace' else 'messenger'}
        # Fixed in-container readiness loop, never an old source DB address.
        self.d('exec',i,'sh','-ec','i=0; until pg_isready -h 127.0.0.1 -U postgres -d postgres; do i=$((i+1)); test "$i" -lt 60; sleep 1; done',timeout=70);need(set(self.view('network',net,'.Containers'))=={i},'restore-network-membership');self.bootstrap(record['db'],password)
        args=base+list(self.mount(scratch,'/run/phara-messenger-scratch'))+list(self.bind(cpath,'/run/phara-'+('workspace' if k=='workspace' else 'messenger')+'-backups'))
        for logical,name in HELPERS[k].items():args+=self.bind(ROOT/'deploy'/name,'/opt/phara/'+logical)
        need(self.p.backup_only.verified_receipt(self.p)==transport,'restore-receipt-adapter-drift');adapter=pathlib.Path(transport['path']);args+=self.bind(adapter,'/opt/phara/schema-backup-receipt.py')
        auth=ROOT/('.workspace-backup.auth.env' if k=='workspace' else '.messenger-backup.auth.env');a=auth.lstat();need(auth.resolve(strict=True)==auth and a.st_uid==os.geteuid() and a.st_mode&0o777==0o600,'restore-auth-file-metadata');args+=['--env-file',str(auth),'-e','PGHOST='+alias,'-e','PGPORT=5432','-e','PGDATABASE='+record['db']['db'],'-e','PGUSER='+('phara' if k=='workspace' else 'phara_messenger'),'-e','PGPASSWORD='+password,'-e','PGSSLMODE=disable','-e','HOME=/run/phara-messenger-scratch','-e','TMPDIR=/run/phara-messenger-scratch']
        if k=='workspace':args+=['-e','PHARA_WORKSPACE_BACKUP_PROJECT='+project,*self.mount(data,'/var/lib/phara')]
        else:args+=['-e','PHARA_MESSENGER_RESTORE_PROJECT='+project,'-e','PHARA_MESSENGER_BACKUP_BACKEND=local','-e','PHARA_PLATFORM_SCOPE='+scope]
        if k=='workspace':
            # Both exact old and target Workspace restore helpers require a
            # literal 1GiB free floor PLUS encrypted archive bytes on DATA.
            # Keep DATA noswap tmpfs (capacity, not reserved physical RAM),
            # and check its actual free-space geometry before invoking restore.
            check="import pathlib,shutil; c=pathlib.Path('/cipher'); total=sum(p.stat().st_size for p in c.rglob('*') if p.is_file()); assert shutil.disk_usage('/data').free >= (1<<30)+total; print('attachment-floor-ok')"
            proof=self.out('run','--rm','--pull','never','--network','none','--read-only','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','64m','--memory-swap','64m',*self.mount(data,'/data',True),*self.bind(cpath,'/cipher'),'--entrypoint','python3',image['image'],'-I','-c',check);need(proof=='attachment-floor-ok','restore-attachment-free-floor')
        # Actual helper authenticates marker/ciphertext, verifies empty target,
        # exact historical/current schema & ACL and decrypts only stdin key.
        args+=['--entrypoint','sh',image['image'],'-ec','awk \'$2=="00000000"{bad=1} END{exit bad}\' /proc/net/route || exit 90; exec python3 -I "$@"','fixture','/opt/phara/schema-backup-receipt.py',k,'restore',stack,status['point']]
        record['data']=data;record['cipherPath']=cpath;record['cipherInode']=(cs.st_dev,cs.st_ino);raw=self.d(*args,data=identity,timeout=600);return raw
    def verify_restored_and_cleanup(self,r,w,k,receipt):
        try:return self._verify_restored_and_cleanup(r,w,k,receipt)
        except Exception:
            if (w,k) in self.active:self.cleanup_owned(w,k)
            raise
    def _verify_restored_and_cleanup(self,r,w,k,receipt):
        self.j.exact(r);a=self.active[(w,k)];db=a['db'];project=a['project'];need(receipt['restoreProjectSHA256']==sha(project.encode()) and set(self.view('network',a['network'],'.Containers'))=={db['id']},'restore-cleanup-identity')
        if k=='workspace':
            grants=[l for l in self.p.read_source(self.p.stage/'deploy/provision-platform.sh').decode('utf-8').splitlines() if l.startswith('GRANT ') and ' ON phara_' in l];need(len(grants)==9 and all(l.endswith(' TO phara_platform;') for l in grants),'restore-platform-grants');self.q(db,'\n'.join(grants),write=True)
        need(self.fingerprint(lambda sql:self.q(db,sql),k)==a['sourceDurable'] and self.source_fingerprint(k,True)==a['sourceFull'],'restore-durable-or-source-mismatch')
        # Independently re-run exact target/source catalogue and ACL queries
        # against restored owner role; helper itself already checks them.
        for n in self.p.manifest['oldChecks' if w=='old' else 'targetChecks']:
            if ('/messenger-' in n)!=(k=='messenger'):continue
            raw=self.p.read_source(self.p.stage/n);need(sha(raw)==self.p.manifest['files'][n],'restore-catalog-source-pin')
            if 'prior-voice' in n or 'voice-target' in n:raw=b'SET search_path=public,pg_catalog;\n'+raw
            need(self.q(db,raw)==self.p.manifest['checks'][n],'restore-catalog-acl-mismatch')
        # Workspace attachment proof must be supplied by exact source and
        # restored volume byte fingerprint before cleanup; this is mandatory.
        if k=='workspace':self.verify_attachments(r,a)
        c=a['cipherPath'].lstat();need((c.st_dev,c.st_ino)==a['cipherInode'],'restore-cipher-store-drift')
        self.cleanup_owned(w,k);self.completed.add((w,k))
    def cleanup_owned(self,w,k):
        # Failure cleanup is limited to exact known disposable resources, not
        # old/current DBs, source volumes, ciphertext, keys, or the real journal.
        a=self.active[(w,k)];project=a['project'];need(re.fullmatch('phara-'+k+'-restore-[a-f0-9]{24}',project),'restore-cleanup-project')
        db=a.get('db')
        if db is not None:
            i=db['id'];need(HEX.fullmatch(i) and self.view('container',i,'.Config.Labels')['phara.paired.restore']==project,'restore-owned-db')
            if self.view('container',i,'.State.Running'):self.d('container','stop','--time','15',i,timeout=30)
            self.d('container','rm',i);a['db']=None
        keeper=a.get('attachmentKeeper')
        if keeper is not None:
            need(HEX.fullmatch(keeper) and self.view('container',keeper,'.Config.Labels')['phara.paired.restore']==project and self.view('container',keeper,'.HostConfig.NetworkMode')=='none','restore-owned-attachment-keeper')
            if self.view('container',keeper,'.State.Running'):self.d('container','stop','--time','5',keeper,timeout=15)
            self.d('container','rm',keeper);a['attachmentKeeper']=None
        while a['volumes']:
            vol=a['volumes'][0];need(vol.startswith(project+'-') and self.view('volume',vol,'.Labels')['phara.paired.restore']==project,'restore-owned-volume');self.d('volume','rm',vol);a['volumes'].pop(0)
        net=a.get('network')
        if net is not None:
            need(HEX.fullmatch(net) and self.view('network',net,'.Labels')['phara.paired.restore']==project and not self.view('network',net,'.Containers'),'restore-owned-empty-network');self.d('network','rm',net);a['network']=None
        self.check_empty(project);del self.active[(w,k)]
    def verify_attachments(self,r,a):
        # Independently hash all file identities/bytes inside the exact source
        # and restored attachment mounts. Only a digest leaves the helper.
        mounts=r['approved']['oldPresence']['anchors']['app']['mounts'];live=[x for x in mounts if x[0]=='volume' and x[3]=='/var/lib/phara'];need(len(live)==1 and re.fullmatch('[a-zA-Z0-9_.-]+',live[0][1]),'restore-attachment-source-volume');source=live[0][1];need(a['data'] and source!=a['data'],'restore-attachment-isolation')
        code="import hashlib,os,pathlib,stat\nroot=pathlib.Path('/data/attachments')\nif not root.is_dir() or root.is_symlink():raise SystemExit('restore-attachment-root-missing')\nh=hashlib.sha256(); files=sorted(root.rglob('*'))\nfor p in files:\n s=p.lstat()\n if not stat.S_ISREG(s.st_mode) or p.is_symlink():raise SystemExit('restore-attachment-file-shape')\n h.update(str(p.relative_to(root)).encode()+b'\\0'); h.update(hashlib.file_digest(p.open('rb'),'sha256').digest())\nprint(h.hexdigest())"
        def pin(vol):
            raw=self.out('run','--rm','--pull','never','--network','none','--read-only','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','128m','--memory-swap','128m',*self.mount(vol,'/data',True),'--entrypoint','python3',a['backupImage'],'-I','-c',code);need(HEX.fullmatch(raw),'restore-attachment-digest');return raw
        keeper=a.get('attachmentKeeper');need(type(keeper) is str and HEX.fullmatch(keeper) and self.view('container',keeper,'.State.Running') is True,'restore-attachment-keeper-lost');source_pin=pin(source);restored_pin=pin(a['data']);need(source_pin==restored_pin,'restore-attachment-byte-mismatch')
