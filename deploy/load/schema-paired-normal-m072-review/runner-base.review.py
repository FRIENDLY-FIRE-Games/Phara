#!/usr/bin/env python3
"""Explicit local disposable paired schema transition measurement fixture.

No production endpoints/credentials/data. No image pulls, engine startup,
host ports, remote Docker, or media. Run only after root approves exact
combined source + committed fixture manifest + cached image identities.
"""
import argparse,hashlib,json,os,pathlib,re,secrets,stat,subprocess,sys,time
from datetime import datetime,timezone

PG='sha256:4b444e65387d720c34e85ca9a6ae6b1c232d0d02d23f874dbaf8779a34c35359'
PG_DIGEST='postgres@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57'
GO='sha256:0a8feea804651ce50932b36253b27566fe2bdca8289455a324aae2da2375dbce'
GO_DIGEST='golang@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e'
BACKUP='sha256:23ce784f518ec2fccdf1b917a150618d33185fe3ebc01ace0d9d23202551335e'
BACKUP_LABEL='c61b97425bf5'
HEX=re.compile('[a-f0-9]{64}')
POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
KINDS=('workspace','messenger')
OLD_EXCLUDE={'workspace':['phara_web_sessions','phara_draft_voice_canary_owner_actions','phara_platform_outbox','phara_platform_aggregate_versions'],'messenger':[]}
class Refused(ValueError):pass
def need(ok,name):
    if not ok:raise Refused(name)
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode()
def sha(b):return hashlib.sha256(b).hexdigest()
def strict(b):
    def pairs(xs):
        r={}
        for k,v in xs:need(k not in r,'duplicate-json');r[k]=v
        return r
    r=json.loads(b,object_pairs_hook=pairs);need(type(r) is dict and b==canonical(r),'canonical-manifest');return r
def failure_code(exc):
    if isinstance(exc,Refused) and re.fullmatch('[a-z0-9-]{1,100}',str(exc)):return str(exc)
    if isinstance(exc,subprocess.TimeoutExpired):return 'command-timeout'
    if isinstance(exc,TimeoutError):return 'operation-timeout'
    if isinstance(exc,FileNotFoundError):return 'system-file-absent'
    if isinstance(exc,PermissionError):return 'system-permission-denied'
    if isinstance(exc,OSError):return 'system-operation-failed'
    for cls,code in ((AttributeError,'python-attribute-error'),(KeyError,'python-key-error'),(TypeError,'python-type-error'),(UnicodeError,'python-unicode-error'),(ValueError,'python-value-error'),(IndexError,'python-index-error'),(RuntimeError,'python-runtime-error')):
        if isinstance(exc,cls):return code
    return 'exact-fixture-error'
def acl_mismatch_summary(before,after):
    # Diagnostic only: original raw ACL hash equality remains mandatory.
    # Emit bounded schema identifiers and default/explicit classification, never
    # ACL values, owners, privilege strings, arguments, or row contents.
    def key(line):
        parts=line.split('|',3)
        if len(parts)<3:return 'other:opaque'
        kind,name=parts[:2]
        if kind=='extension-function' and len(parts)==4:name=parts[2]
        if kind in ('function','extension-function'):name=name.split('(',1)[0].removeprefix('public.')
        if kind not in ('schema','relation','column','function','extension-function') or not re.fullmatch(r'(?:public|(?:phara|messenger)_[a-z0-9_]{1,85}(?:\.[a-z][a-z0-9_]{0,80})?)',name):return 'other:opaque'
        return kind+':'+name
    old=set(before.splitlines());new=set(after.splitlines())
    removed=old-new;added=new-old
    keys=sorted({key(x) for x in removed|added})
    def state(rows,k):
        found=[x for x in rows if key(x)==k]
        if not found:return 'absent'
        if len(found)!=1 or k=='other:opaque':return 'opaque'
        return 'default' if found[0].endswith('|<default>') else 'explicit'
    return 'ACL differing identifiers '+str(len(keys))+'; '+','.join(k+'='+state(removed,k)+'/'+state(added,k) for k in keys[:12])
def command_failure(p,prefix):
    # Never emit command, environment, SQL, output, or error text. Match
    # only fixed SQLSTATE / known exit categories on synthetic process output.
    raw=p.stderr[-16384:]+p.stdout[-4096:]
    codes=set(re.findall(rb'(?:SQLSTATE[ :]+|ERROR:\s+)([0-9A-Z]{5})(?:[):\s]|$)',raw))
    safe={b'23502':'not-null',b'23503':'foreign-key',b'23505':'unique',b'23514':'check',b'42804':'datatype',b'42703':'column',b'42P01':'relation',b'42501':'privilege',b'28P01':'authentication',b'57014':'cancelled',b'42601':'syntax',b'22023':'invalid-parameter'}
    known={safe[x] for x in codes if x in safe}
    if len(known)==1:return prefix+'-'+known.pop()
    if p.returncode==90:return prefix+'-network-boundary'
    if p.returncode==124:return prefix+'-timeout'
    if p.returncode in (126,127):return prefix+'-binary-exec'
    for marker,code in ((b'm069 catalog pin mismatch','catalog-pin'),(b'm069 owner acl or ledger mismatch','owner-acl'),(b'm069 migration requires separately reviewed maintenance approval','approval'),(b'm069 migration inventory unavailable','inventory'),(b'context deadline exceeded','deadline'),(b'schema recovery receipt refused','receipt-refused'),(b'workspace recovery refused','workspace-recovery-refused'),(b'workspace recovery operation failed','workspace-recovery-failed'),(b'messenger backup:','messenger-recovery-refused')):
        if marker in raw.lower():return prefix+'-'+code
    return prefix+'-failed'
def invoke(a,*,data=None,timeout=240,check=True):
    p=subprocess.run(a,input=data,stdin=subprocess.DEVNULL if data is None else None,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout)
    if check and p.returncode!=0:raise Refused(command_failure(p,'synthetic-command'))
    return p
def git(root,*a):return invoke(['git','-C',str(root),*a]).stdout.decode().strip()
def source(root,entry):
    need(type(entry) is dict and set(entry)>={'path','sha256'} and type(entry['path']) is str and re.fullmatch(r'(?:docs/|cmd/|internal/|deploy/)[a-zA-Z0-9_./-]+',entry['path']) and '..' not in pathlib.PurePosixPath(entry['path']).parts and HEX.fullmatch(entry['sha256']),'source-entry')
    p=root/entry['path'];s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and 0<s.st_size<=1024*1024,'source-file')
    raw=p.read_bytes();need(sha(raw)==entry['sha256'] and git(root,'hash-object','--no-filters',entry['path'])==git(root,'rev-parse','HEAD:'+entry['path']),'source-hash');return raw
def validate(root,old,target_revision,manifest_path):
    need(root.parent.name=='.worktrees' and old.parent==root.parent and old!=root and HEX.fullmatch(target_revision),'source-worktree')
    need(git(root,'rev-parse','HEAD')==target_revision and not git(root,'status','--porcelain','--untracked-files=all') and not git(old,'status','--porcelain','--untracked-files=all'),'source-revision')
    need(type(manifest_path) is str and re.fullmatch(r'deploy/load/schema-paired-transition[._a-zA-Z0-9-]*\.json',manifest_path),'manifest-path')
    p=root/manifest_path;need(p.resolve(strict=True)==p and p.is_file() and git(root,'hash-object','--no-filters',manifest_path)==git(root,'rev-parse','HEAD:'+manifest_path),'committed-manifest')
    r=strict(p.read_bytes())
    base_keys={'oldRevision','oldSchema','targetSchema','steps','oldChecks','targetChecks','oldSeed','targetSeed','restoreChecks','targetVolatile','oldHelpers','targetHelpers','registered'}
    need(set(r) in (base_keys,base_keys|{'pinQueries'}) and r['oldRevision']==git(old,'rev-parse','HEAD') and HEX.fullmatch(r['oldRevision']) and r['oldSchema']=={'workspace':69,'messenger':9} and type(r['registered']) is bool,'manifest-shape')
    t=r['targetSchema'];need(type(t) is dict and set(t)==set(KINDS) and all(type(t[k]) is int and r['oldSchema'][k]<=t[k]<=1024 for k in KINDS) and t!=r['oldSchema'],'target-pin')
    expected=[(k,v) for k in KINDS for v in range(r['oldSchema'][k]+1,t[k]+1)]
    need([(x['kind'],x['version']) for x in r['steps']]==expected,'contiguous-steps')
    for e in r['steps']:
        need(set(e)=={'kind','version','path','sha256','approvalSHA256'} and (HEX.fullmatch(e['approvalSHA256']) if r['registered'] else e['approvalSHA256'] is None),'step-pin');source(root,e)
    for field in ('oldChecks','targetChecks','restoreChecks'):
        seen=set()
        for e in r[field]:
            need(set(e)=={'kind','type','role','path','sha256','expected'} and e['kind'] in KINDS and e['type'] in ('catalog','acl','invariant') and e['role'] in (('phara',) if e['kind']=='workspace' else ('phara_messenger','phara_messenger_bootstrap')),'check-shape')
            need(e['expected']=='t' if e['type']!='catalog' else (e['expected'] is None and not r['registered'] and field in ('oldChecks','targetChecks') or type(e['expected']) is str and HEX.fullmatch(e['expected'])),'check-expected')
            source(root,e);seen.add((e['kind'],e['type']))
        if field!='restoreChecks':need({(k,c) for k in KINDS for c in ('catalog','acl')}<=seen,'both-domain-guards')
        else:need(all((k,'invariant') in seen for k in KINDS),'restore-invariants')
    if 'pinQueries' in r:
        pins=r['pinQueries'];need(t['workspace']==71 and not r['registered'] and type(pins) is dict and set(pins)=={'voice','presence','board'} and len(set(pins.values()))==3,'fixture-pin-queries')
        paths={e['path']:e for e in r['targetChecks'] if e['kind']=='workspace' and e['type']=='catalog'}
        need(all(type(v) is str and v in paths for v in pins.values()) and paths[pins['voice']]['expected']=='205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3','fixture-voice-pin')
    for field in ('oldSeed','targetSeed'):
        need(type(r[field]) is list and {e['kind'] for e in r[field]}==set(KINDS),'seed-pair')
        for e in r[field]:need(set(e)=={'kind','path','sha256'},'seed-entry');source(root,e)
    for field,base in (('oldHelpers',old),('targetHelpers',root)):
        entries=r[field];need(set(entries)=={'backup.py','messenger-backup.py','workspace-local-backup.py'},'helper-stack')
        for name,e in entries.items():source(base,e)
    need(type(r['targetVolatile']) is dict and set(r['targetVolatile'])==set(KINDS),'volatile-shape')
    for k in KINDS:
        need(type(r['targetVolatile'][k]) is list and all(re.fullmatch('[a-z][a-z0-9_]{0,80}',x) for x in r['targetVolatile'][k]) and set(OLD_EXCLUDE[k])<=set(r['targetVolatile'][k]),'volatile-reviewed')
    return r
def registered_contract(r):
    # Dedicated registered gate cannot fall back to measurement or accept a
    # proposed helper, self-measured target, different step or excluded data.
    need(r['registered'] is True and 'pinQueries' not in r and r['oldRevision']=='dbd19ce15bbb694aa260161bf9fa1e0283f743bad862259eb1943cc72b313ed2' and r['oldSchema']=={'workspace':69,'messenger':9} and r['targetSchema']=={'workspace':71,'messenger':9},'registered-exact-pair')
    expected=[(70,'cmd/phara/migrations/070_presence_status.sql','7e88e35b6d2c88fb31a4747208276a6f6c6b06e0f7eacec44646a0facd4d4178','86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675'),(71,'cmd/phara/migrations/071_visual_board_r0.sql','bbee48ee2f31db354a4a22845fa7dd8307a33fccb48913251decabce90b9ec0d','41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01')]
    need([(x['version'],x['path'],x['sha256'],x['approvalSHA256']) for x in r['steps']]==expected and all(x['kind']=='workspace' for x in r['steps']),'registered-exact-ddl')
    pins={'voice_m069_catalog_review.query':'205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3','presence-target-catalog.query':expected[0][3],'board-target-catalog.query':expected[1][3],'messenger-nine-catalog.query':'67c59b82440cb163b54958454952a2401470826b98e2b9d0a58d3f8f520a4879'}
    old={pathlib.PurePosixPath(e['path']).name:e['expected'] for e in r['oldChecks'] if e['type']=='catalog'}
    target={pathlib.PurePosixPath(e['path']).name:e['expected'] for e in r['targetChecks'] if e['type']=='catalog'}
    need(old=={k:pins[k] for k in ('voice_m069_catalog_review.query','messenger-nine-catalog.query')} and target==pins,'registered-measured-catalog-pins')
    need(r['targetHelpers']['workspace-local-backup.py']=={'path':'deploy/workspace-local-backup.py','sha256':'e1c5eddaa6fd63c584ea49bd6f76f690a6859100728f51a8cb260845f931d9d5'},'registered-canonical-helper')
    need(r['targetVolatile']=={'workspace':OLD_EXCLUDE['workspace']+['phara_presence_review_epoch','phara_presence_review_catalog_actions','phara_presence_review_activity','phara_presence_review_leases','phara_presence_review_connection_handles'],'messenger':[]},'registered-exact-volatile')
class Fixture:
    def __init__(self,root,old,cache,review):
        self.root=root;self.old=old;self.cache=cache;self.r=review
        self.nonce=secrets.token_hex(6);self.prefix='phara-paired-schema-'+self.nonce;self.label='phara.local.paired.schema='+self.nonce
        self.containers=[];self.helpers=[];self.networks=[];self.volumes=[];self.phase='initial'
        self.scope='11111111-1111-4111-8111-111111111111'
        self.hmac={k:secrets.token_hex(32) for k in KINDS};self.catalog_pins=None;self.catalog_pins_sha=None
        self.password='fixture-'+self.nonce+'-only-synthetic'
    def d(self,*a,data=None,timeout=240,check=True):
        return invoke(['docker',*a],data=data,timeout=timeout,check=check)
    def out(self,*a,**kw):return self.d(*a,**kw).stdout.decode().strip()
    def inspect(self,kind,name):return json.loads(self.d(kind,'inspect',name).stdout)[0]
    def guard_engine(self):
        need(os.environ.get('PHARA_SCHEMA_PAIRED_LOCAL_FIXTURE')=='1' and not any(os.environ.get(k) for k in ('GITHUB_ACTIONS','RUNNER_ENVIRONMENT','DOCKER_HOST','DOCKER_CONTEXT')),'explicit-local-only')
        need(self.out('context','show')=='default' and self.out('context','inspect','default','--format','{{.Endpoints.docker.Host}}')=='unix:///var/run/docker.sock','local-docker-context')
        info=json.loads(self.d('info','--format','{{json .}}').stdout);need(info.get('OSType')=='linux' and 'Docker Desktop' in info.get('OperatingSystem','') and info.get('MemTotal',0)>=6*1024**3,'local-desktop-engine')
        for ident,repo in ((PG,PG_DIGEST),(GO,GO_DIGEST)):
            i=self.inspect('image',ident);need(i['Id']==ident and i['RepoDigests']==[repo] and i['Architecture']=='amd64' and i['Os']=='linux','pinned-cache')
        b=self.inspect('image',BACKUP);need(b['Id']==BACKUP and b['Config']['User']=='10001:10001' and b['Config']['Labels']['phara.local.rank.backup']==BACKUP_LABEL,'backup-cache')
    def vol(self,suffix,scratch=False):
        name=self.prefix+'-'+suffix
        need(self.d('volume','inspect',name,check=False).returncode!=0,'volume-collision')
        args=['volume','create','--label',self.label]
        if scratch:args+=['--driver','local','--opt','type=tmpfs','--opt','device=tmpfs','--opt','o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001']
        self.out(*args,name);self.volumes.append(name);need(self.inspect('volume',name)['Labels']['phara.local.paired.schema']==self.nonce,'volume-label');return name
    def volmount(self,v,target,ro=False):
        return ('--mount','type=volume,source='+v+',target='+target+',volume-nocopy'+(',readonly' if ro else ''))
    def bind(self,path,target,ro=True):
        return ('--mount','type=bind,source='+str(path)+',target='+target+(',readonly' if ro else ''))
    def common(self,net='none',user='10001:10001',memory='512m'):
        name=self.prefix+'-helper-'+str(len(self.helpers)+1);self.helpers.append(name)
        return ['run','--rm','--pull','never','--name',name,'--label',self.label,'--network',net,'--user',user,'--cap-drop','ALL','--security-opt','no-new-privileges','--memory',memory,'--memory-swap',memory,'--cpus','2']
    def init_vol(self,v,command):
        self.d(*self.common(user='0:0'), '--cap-add','CHOWN','--cap-add','DAC_OVERRIDE',*self.volmount(v,'/setup'),'--entrypoint','sh',BACKUP,'-ec',command)
    def net(self,suffix):
        name=self.prefix+'-'+suffix
        need(self.d('network','inspect',name,check=False).returncode!=0,'network-collision')
        self.out('network','create','--internal','--label',self.label,name);self.networks.append(name)
        n=self.inspect('network',name);need(n['Internal'] is True and not n['EnableIPv6'] and n['Labels']['phara.local.paired.schema']==self.nonce,'network-boundary');return name
    def pg(self,kind,suffix,alias):
        net=self.net(suffix+'-net');name=self.prefix+'-'+suffix
        args=['run','--pull','never','-d','--name',name,'--label',self.label,'--network',net,'--network-alias',alias]+(['--network-alias','postgres'] if kind=='workspace' and alias!='postgres' else [])+['--user','999:999','--cap-drop','ALL','--security-opt','no-new-privileges','--memory','768m','--memory-swap','768m','--cpus','2','--tmpfs','/var/lib/postgresql/data:rw,nosuid,nodev,size=536870912,uid=999,gid=999,mode=0700','--tmpfs','/var/run/postgresql:rw,nosuid,nodev,size=16777216,uid=999,gid=999,mode=0750','-e','POSTGRES_DB=postgres','-e','POSTGRES_USER=postgres','-e','POSTGRES_PASSWORD='+self.password,PG]
        i=self.out(*args);self.containers.append(i)
        d=self.inspect('container',i);need(d['Config']['Labels']['phara.local.paired.schema']==self.nonce and d['HostConfig']['NetworkMode']==net and not d['HostConfig']['PortBindings'] and d['HostConfig']['CapDrop']==['ALL'],'pg-boundary')
        for _ in range(60):
            if self.d('exec',i,'pg_isready','-h','127.0.0.1','-U','postgres','-d','postgres',check=False).returncode==0:break
            time.sleep(.5)
        else:raise Refused('pg-ready')
        need(not re.search(r'^\S+\s+00000000\s',self.out('exec',i,'cat','/proc/net/route'),re.M),'pg-default-route')
        role,db=('phara','phara') if kind=='workspace' else ('phara_messenger','messenger')
        self.d('exec',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c',f"CREATE ROLE {role} LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '{self.password}'")
        if kind=='messenger':
            self.d('exec',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c',"CREATE ROLE phara_messenger_bootstrap LOGIN SUPERUSER")
            self.d('exec',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c','CREATE DATABASE messenger OWNER phara_messenger_bootstrap')
            self.d('exec',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c','ALTER ROLE phara_messenger NOINHERIT')
        else:self.d('exec',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','postgres','-c',f'CREATE DATABASE {db} OWNER {role}')
        if kind=='messenger':
            self.d('exec',i,'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','messenger','-c','REVOKE ALL ON DATABASE messenger FROM PUBLIC; GRANT CONNECT ON DATABASE messenger TO phara_messenger; REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO phara_messenger;')
        return {'id':i,'net':net,'alias':alias,'kind':kind,'role':role,'db':db}
    def query(self,db,sql,read_only=True,role=None):
        args=['exec','-i']
        if read_only:args+=['-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=10000']
        chosen=role or db['role'];need(chosen in (('phara',) if db['kind']=='workspace' else ('phara_messenger','phara_messenger_bootstrap')),'fixed-query-role')
        args += [db['id'],'psql','-XAtq','-v','ON_ERROR_STOP=1','-v','VERBOSITY=verbose','-U',chosen,'-d',db['db']]+([] if read_only else ['-1'])+['-f','-']
        p=self.d(*args,data=sql if type(sql) is bytes else sql.encode(),check=False)
        if p.returncode!=0:raise Refused(command_failure(p,'synthetic-sql'))
        return p.stdout.decode().strip()
    def ledger(self,db):
        table='phara_schema_migrations' if db['kind']=='workspace' else 'messenger_schema_migrations'
        return [int(x) for x in self.query(db,f'SELECT version FROM public.{table} ORDER BY version;').splitlines()]
    def build_user(self,vol):return '0:0'
    def build(self,root,vol):
        args=self.common(user=self.build_user(vol),memory='2g')+['--read-only','--tmpfs','/tmp:rw,exec,nosuid,nodev,size=1073741824','-e','HOME=/tmp','-e','GOTOOLCHAIN=local','-e','GOPROXY=off','-e','GOSUMDB=off','-e','GOFLAGS=-mod=readonly','-e','GOMODCACHE=/go/pkg/mod','-e','GOCACHE=/local-cache','-e','GOMAXPROCS=2',*self.bind(root,'/src'),*self.bind(self.cache/'go-mod','/go/pkg/mod',False),*self.bind(self.cache/'go-build','/local-cache',False),*self.volmount(vol,'/out'),'-w','/src','--entrypoint','sh',GO,'-ec','umask 022; go build -trimpath -buildvcs=false -o /out/phara ./cmd/phara; go build -trimpath -buildvcs=false -o /out/phara-messenger ./cmd/phara-messenger']
        self.d(*args,timeout=600)
    def binary(self,db,vol,action,flags=(),assert_refusal=False,refusal_marker=None):
        binary='phara' if db['kind']=='workspace' else 'phara-messenger'
        args=self.common(db['net'],memory='512m')+['--read-only',*self.volmount(vol,'/bin-fixture',True),'-e',f"DATABASE_URL=postgres://{db['role']}:{self.password}@{db['alias']}:5432/{db['db']}?sslmode=disable",'-e','PHARA_AUTH_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=','-e','PHARA_PLATFORM_SCOPE='+self.scope,*flags,'--entrypoint','sh',GO,'-ec',"awk '$2==\"00000000\"{bad=1} END{exit bad}' /proc/net/route || exit 90; exec timeout 45s \"/bin-fixture/$1\" \"$2\"",'fixture',binary,action]
        p=self.d(*args,timeout=60,check=False)
        if not assert_refusal and p.returncode!=0:raise Refused(command_failure(p,'synthetic-binary'))
        if assert_refusal:
            text=p.stdout+p.stderr
            need(p.returncode not in (0,90,124) and (b'schema' in text.lower() or b'migration' in text.lower()),'old-or-unapproved-binary-not-refused')
            if refusal_marker is not None:need(refusal_marker in text,'wrong-registered-refusal-marker')
    def seed(self,pair,entries,root):
        phase=self.phase
        for i,e in enumerate(entries):
            self.phase=f'{phase}-seed-{e["kind"]}-{i+1}';self.query(pair[e['kind']],source(root,e),False)
        self.phase=phase
    def fingerprints(self,db,exclude=()):
        # Only synthetic database row hashes; never raw row contents.
        phase=self.phase;self.phase=phase+'-relations'
        rels=self.query(db,"SELECT c.relkind::text||'|'||c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p','m','S') ORDER BY c.relname;").splitlines();data=[]
        for i,item in enumerate(rels):
            self.phase=f'{phase}-rowhash-{i+1}';kind,name=item.split('|');need(re.fullmatch('[a-z][a-z0-9_]*',name),'relation-name')
            if name in exclude:continue
            if kind=='S':q=f"SELECT '{name}',last_value,is_called FROM public.\"{name}\";"
            else:q=f"SELECT '{name}',count(*),encode(sha256(convert_to(coalesce(string_agg(to_jsonb(t)::text,chr(10) ORDER BY to_jsonb(t)::text),''),'UTF8')),'hex') FROM public.\"{name}\" t;"
            data.append(self.query(db,q))
        self.phase=phase+'-ddl';ddl=self.d('exec',db['id'],'pg_dump','--schema-only','--no-owner','--no-privileges','-U',db['role'],'-d',db['db']).stdout.decode().splitlines()
        ddl=[x for x in ddl if not re.fullmatch(r'\\(?:un)?restrict [A-Za-z0-9]+',x)]
        self.phase=phase+'-acl';acl=self.query(db,"""SELECT v FROM (
 SELECT 'schema|public|'||pg_get_userbyid(nspowner)||'|'||coalesce(nspacl::text,'<default>') v FROM pg_namespace WHERE nspname='public'
 UNION ALL SELECT 'relation|'||c.relname||'|'||pg_get_userbyid(c.relowner)||'|'||coalesce(c.relacl::text,'<default>') FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'
 UNION ALL SELECT 'column|'||c.relname||'.'||a.attname||'|'||a.attacl::text FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL
 UNION ALL SELECT 'function|public.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')|'||pg_get_userbyid(p.proowner)||'|'||coalesce(p.proacl::text,'<default>') FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND NOT EXISTS(SELECT 1 FROM pg_depend d WHERE d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e')
 UNION ALL SELECT 'extension-function|'||e.extname||'|public.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')|'||coalesce((SELECT string_agg(z,';' ORDER BY z) FROM (SELECT (CASE WHEN a.grantee=0 THEN 'PUBLIC' WHEN a.grantee=p.proowner THEN 'OWNER' ELSE pg_get_userbyid(a.grantee) END)||'/'||(CASE WHEN a.grantor=p.proowner THEN 'OWNER' ELSE pg_get_userbyid(a.grantor) END)||'/'||a.privilege_type||'/'||a.is_grantable::text AS z FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a) normalized),'<empty>') FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace JOIN pg_depend d ON d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e' JOIN pg_extension e ON e.oid=d.refobjid WHERE n.nspname='public'
 ) x ORDER BY v;""")
        self.last_acl_rows=acl
        self.phase=phase;return sha('\n'.join(ddl).encode()),sha('\n'.join(data).encode()),sha(acl.encode())
    def checks(self,pair,entries,measured=None):
        out={};phase=self.phase
        for i,e in enumerate(entries):
            self.phase=f'{phase}-check-{e["kind"]}-{e["type"]}-{i+1}'
            value=self.query(pair[e['kind']],source(self.root,e),role=e['role'])
            key=e['kind']+':'+e['path']
            if e['expected'] is None:
                need(HEX.fullmatch(value) and (measured is None or measured.get(key)==value),'catalog-measure')
            else:need(value==e['expected'],'catalog-or-acl-check')
            out[key]=value
        self.phase=phase;return out
    def helper_mounts(self,root,entries,kind):
        need(kind in KINDS,'helper-service');args=[];hashes={}
        for name,e in entries.items():
            raw=source(root,e);hashes[name]=sha(raw);args+=list(self.bind(root/e['path'],'/opt/phara/'+name))
        args+=list(self.bind(self.root/'deploy/schema-backup-receipt.py','/opt/phara/schema-backup-receipt.py'))
        if root==self.root and self.catalog_pins is not None:
            args+=list(self.bind(root,'/src'))+list(self.bind(self.catalog_pins,'/run/phara-schema-catalog-pins.json'))
        # Receipt adapter authenticates only the actual dependency stack of
        # its service: Messenger does not import the Workspace wrapper. All
        # three separately pinned sources still verified/mounted as before.
        names=('backup.py','messenger-backup.py','workspace-local-backup.py') if kind=='workspace' else ('backup.py','messenger-backup.py')
        return args,sha(canonical({n:hashes[n] for n in names}))
    def backup(self,db,resources,root,helpers,operation,point=None):
        phase=self.phase;self.phase=phase+'-helper-stack';kind=db['kind'];rest=operation=='restore';mounts,stack=self.helper_mounts(root,helpers,kind)
        project_nonce=self.nonce+sha(db['id'].encode())[:8]
        a=self.common(db['net'])+['-i','--read-only',*self.volmount(resources['scratch'],'/run/phara-messenger-scratch'),*mounts,'-e','PGHOST'+('=restore-postgres' if rest and kind=='workspace' else '=postgres' if kind=='workspace' else '=messenger-postgres'),'-e','PGPORT=5432','-e','PGDATABASE='+db['db'],'-e','PGUSER='+db['role'],'-e','PGPASSWORD='+self.password,'-e','PGSSLMODE=disable','-e','HOME=/run/phara-messenger-scratch','-e','TMPDIR=/run/phara-messenger-scratch']
        if kind=='workspace':
            a+=['-e','PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY='+self.hmac[kind],'-e','PHARA_WORKSPACE_BACKUP_PROJECT='+('phara-workspace-restore-'+project_nonce if rest else 'phara-workspace-backup'),*self.volmount(resources['data'],'/var/lib/phara',not rest),*self.volmount(resources['cipher'],'/run/phara-workspace-backups',rest)]
        else:
            a+=['-e','PHARA_PLATFORM_SCOPE='+self.scope,'-e','PHARA_MESSENGER_BACKUP_AUTH_KEY='+self.hmac[kind],'-e','PHARA_MESSENGER_BACKUP_BACKEND=local',*self.volmount(resources['cipher'],'/run/phara-messenger-backups',rest)]
            if rest:a+=['-e','PHARA_MESSENGER_RESTORE_PROJECT=phara-messenger-restore-'+project_nonce]
        if root==self.root and self.catalog_pins is not None:a+=['-e','PHARA_SCHEMA_M071_SYNTHETIC_REVIEW=1']
        if not rest:a+=list(self.volmount(resources['recipients'],'/run/phara-backup',True))
        cmd=['/opt/phara/'+('workspace-local-backup.py' if kind=='workspace' else 'messenger-backup.py'),operation] if operation=='create' else ['/opt/phara/schema-backup-receipt.py',kind,operation,stack]+([point] if rest else [])
        a+=['--entrypoint','sh',BACKUP,'-ec',"awk '$2==\"00000000\"{bad=1} END{exit bad}' /proc/net/route || exit 90; exec python3 -I \"$@\"",'fixture',*cmd]
        self.phase=phase+'-credential-transfer';key=self.d(*self.common(), '--read-only',*self.volmount(resources['keys'],'/keys',True),'--entrypoint','cat',BACKUP,'/keys/identity').stdout if rest else None
        self.phase=phase+'-helper-run';raw=self.d(*a,data=key,timeout=360).stdout
        self.phase=phase+'-receipt-parse'
        if operation=='create':
            p=raw.decode().strip();need(POINT.fullmatch(p),'capture-point');self.phase=phase;return p
        r=json.loads(raw);need(r['point']==point if rest else POINT.fullmatch(r['point']),'receipt-point');self.phase=phase;return r
    def resources(self,suffix,kind,keys,recipients):
        phase=self.phase;self.phase=phase+'-scratch';scratch=self.vol(suffix+'-scratch',True);self.phase=phase+'-cipher';cipher=self.vol(suffix+'-cipher')
        self.phase=phase+'-cipher-init';self.init_vol(cipher,'chmod 700 /setup; chown 10001:10001 /setup')
        r={'scratch':scratch,'cipher':cipher,'keys':keys,'recipients':recipients}
        if kind=='workspace':
            self.phase=phase+'-data';data=self.vol(suffix+'-data');self.phase=phase+'-data-init';self.init_vol(data,'touch /setup/.phara-volume; mkdir -m700 /setup/attachments; chmod 700 /setup; chown -R 10001:10001 /setup');r['data']=data
        self.phase=phase;return r
    def restore_resources(self,source,suffix,kind):
        r=dict(source)
        if kind=='workspace':
            data=self.vol(suffix+'-data');self.init_vol(data,'touch /setup/.phara-volume; chmod 700 /setup; chown 10001:10001 /setup');r['data']=data
        return r
    def pair_round(self,pair,resources,root,helpers,suffix,exclude):
        phase=self.phase;before={};full={};acl_before={}
        for k in KINDS:
            self.phase=phase+'-reference-durable-'+k;before[k]=self.fingerprints(pair[k],exclude[k]);acl_before[k]=self.last_acl_rows;self.phase=phase+'-reference-full-'+k;full[k]=self.fingerprints(pair[k])
        status={};restored={};targets={};target_res={}
        for k in KINDS:
            self.phase=phase+'-capture-'+k;point=self.backup(pair[k],resources[k],root,helpers,'create')
            self.phase=phase+'-status-'+k;status[k]=self.backup(pair[k],resources[k],root,helpers,'status');need(status[k]['point']==point,'status-point')
        self.phase=phase+'-paired-time'
        times=[int(datetime.strptime(status[k]['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=timezone.utc).timestamp()) for k in KINDS]
        need(max(times)-min(times)<=1800,'paired-capture-window')
        for k in KINDS:
            self.phase=phase+'-restore-db-'+k;targets[k]=self.pg(k,suffix+'-'+k, 'restore-postgres' if k=='workspace' else 'messenger-postgres')
            self.phase=phase+'-restore-resources-'+k;target_res[k]=self.restore_resources(resources[k],suffix+'-'+k,k)
            self.phase=phase+'-restore-'+k;restored[k]=self.backup(targets[k],target_res[k],root,helpers,'restore',status[k]['point'])
            need(all(restored[k].get(n)==v for n,v in status[k].items()) and restored[k]['isolatedRestoreVerified'] is True,'restore-receipt-mismatch')
            self.phase=phase+'-restored-fingerprint-'+k;actual=self.fingerprints(targets[k],exclude[k])
            for i,component in enumerate(('schema','durable-rows','acl')):
                if component=='acl' and actual[i]!=before[k][i]:print(acl_mismatch_summary(acl_before[k],self.last_acl_rows),flush=True)
                need(actual[i]==before[k][i],'restored-'+component+'-mismatch')
            self.phase=phase+'-source-immutable-'+k;actual=self.fingerprints(pair[k])
            for i,component in enumerate(('schema','all-rows','acl')):need(actual[i]==full[k][i],'capture-source-'+component+'-mutated')
        self.phase=phase;return targets,target_res,status,restored
    def cleanup(self):
        failed=False
        for i in reversed(self.helpers+self.containers):
            try:
                if self.d('container','inspect',i,check=False).returncode==0:
                    need(self.inspect('container',i)['Config']['Labels']['phara.local.paired.schema']==self.nonce,'cleanup-container-label');self.d('container','rm','-f','-v',i)
            except Exception:failed=True
        for n in reversed(self.networks):
            try:
                need(self.inspect('network',n)['Labels']['phara.local.paired.schema']==self.nonce,'cleanup-network-label');self.d('network','rm',n)
            except Exception:failed=True
        for v in reversed(self.volumes):
            try:
                need(self.inspect('volume',v)['Labels']['phara.local.paired.schema']==self.nonce,'cleanup-volume-label');self.d('volume','rm',v)
            except Exception:failed=True
        if self.helpers or self.containers or self.networks or self.volumes:
            for kind in ('container','network','volume'):
                args=['container','ls','--all'] if kind=='container' else [kind,'ls']
                try:need(not self.out(*args,'--filter','label='+self.label,'--format','{{.ID}}' if kind!='volume' else '{{.Name}}'),'fixture-resources-remain')
                except Exception:failed=True
            need(not failed,'exact-cleanup-incomplete')
            print('exact synthetic resources removed')
        if self.catalog_pins is not None:
            need(self.catalog_pins.is_file() and not self.catalog_pins.is_symlink() and sha(self.catalog_pins.read_bytes())==self.catalog_pins_sha,'fixture-pin-cleanup')
            self.catalog_pins.unlink()

    def remove_db(self,db):
        i=db['id'];need(self.inspect('container',i)['Config']['Labels']['phara.local.paired.schema']==self.nonce,'remove-db-label');self.d('container','rm','-f','-v',i)
        n=db['net'];need(self.inspect('network',n)['Labels']['phara.local.paired.schema']==self.nonce,'remove-net-label');self.d('network','rm',n);self.networks.remove(n)
    def run(self):
        self.guard_engine()
        # Separate synthetic backup authentication keys per domain, isolated
        # age key volume; no host or real user key material.
        keys=self.vol('keys');recipients=self.vol('recipients')
        for v in (keys,recipients):self.init_vol(v,'chmod 700 /setup; chown 10001:10001 /setup')
        self.d(*self.common(), '--read-only',*self.volmount(keys,'/keys'),*self.volmount(recipients,'/recipients'),'--entrypoint','sh',BACKUP,'-ec','umask 077; age-keygen -o /keys/identity >/dev/null 2>&1; age-keygen -y /keys/identity > /recipients/recipients.txt')
        self.phase='compile-old69'
        old_bin=self.vol('old-bin');self.build(self.old,old_bin)
        old={k:self.pg(k,'old-'+k,'postgres' if k=='workspace' else 'messenger-postgres') for k in KINDS}
        self.phase='old-baseline-workspace-migrate'
        self.binary(old['workspace'],old_bin,'migrate',('-e','PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3'))
        self.phase='old-baseline-workspace-scope'
        self.scope=self.query(old['workspace'],'SELECT server_scope::text FROM phara_platform_config WHERE singleton;')
        need(re.fullmatch('[a-f0-9-]{36}',self.scope),'synthetic-scope')
        self.phase='old-baseline-messenger-migrate';self.binary(old['messenger'],old_bin,'migrate')
        for k in KINDS:
            self.phase='old-baseline-ledger-'+k;need(self.ledger(old[k])==list(range(1,self.r['oldSchema'][k]+1)),'old-ledger')
        self.phase='old-baseline'
        self.seed(old,self.r['oldSeed'],self.root)
        old_catalog=self.checks(old,self.r['oldChecks'])
        self.phase='old-paired-capture-and-restore'
        old_res={}
        for k in KINDS:
            self.phase='old-paired-resources-'+k;old_res[k]=self.resources('pre-'+k,k,keys,recipients)
        self.phase='old-paired-capture-and-restore'
        migrated,migrated_res,old_status,old_restored=self.pair_round(old,old_res,self.old,self.r['oldHelpers'],'old-restore',OLD_EXCLUDE)
        self.checks(migrated,self.r['oldChecks'],old_catalog)
        # Preserve the old controlled restore's intended terminal fence; no
        # rerun of historical media or old migration regression suites.
        need(self.query(migrated['workspace'],"SELECT count(*) FROM phara_draft_voice_canary_owner_actions WHERE state IN ('prepared','approved','claimed');")=='0','old-restored-active-permit')
        for k in KINDS:self.remove_db(old[k])
        self.phase='future-exact-transition'
        if self.r['registered']:
            target_bin=self.vol('target-bin');self.build(self.root,target_bin)
            for k in KINDS:
                if self.r['oldSchema'][k]!=self.r['targetSchema'][k]:
                    prefix='PHARA_WORKSPACE_M' if k=='workspace' else 'PHARA_MESSENGER_M'
                    flags=tuple(x for e in self.r['steps'] if e['kind']==k for x in ('-e',prefix+('%03d'%e['version'])+'_APPROVAL='+e['approvalSHA256']))
                    # Exact grouped ordinary Workspace transition: prove neither
                    # omitted nor any single approval can write even the first step.
                    need(k=='workspace' and len(flags)==4 and self.r['oldSchema'][k]==69 and self.r['targetSchema'][k]==71,'registered-group-scope')
                    marker=b'M070/M071 grouped migration requires separately reviewed maintenance approval'
                    self.phase='registered-exact-owner'
                    need(self.query(migrated[k],"SELECT current_database()='phara' AND current_user='phara' AND session_user='phara' AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=current_user::regrole) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='postgres' AND rolcanlogin AND rolsuper AND NOT pg_has_role(current_user::regrole,oid,'MEMBER')) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole)")=='t','registered-owner-boundary')
                    before=self.fingerprints(migrated[k])
                    for i,partial in enumerate(((),flags[:2],flags[2:])):
                        self.phase=f'registered-refusal-{i}'
                        self.binary(migrated[k],target_bin,'migrate',partial,assert_refusal=True,refusal_marker=marker)
                        need(self.ledger(migrated[k])==list(range(1,70)),'unapproved-ledger-changed')
                        need(self.query(migrated[k],"SELECT to_regclass('public.phara_presence_review_epoch') IS NULL AND to_regclass('public.phara_visual_boards') IS NULL")=='t','partial-migration-shape')
                    need(self.fingerprints(migrated[k])==before,'unapproved-migration-mutated')
                    self.phase='registered-approved-group'
                    self.binary(migrated[k],target_bin,'migrate',flags)
        else:
            # Measurement only: exact proposed SQL bytes in disposable restored
            # old DB, one transaction per proposal with synthetic ledger row.
            # Not a real registered application migration or approval.
            for e in self.r['steps']:
                raw=source(self.root,e);k=e['kind'];table='phara_schema_migrations' if k=='workspace' else 'messenger_schema_migrations'
                need(not re.search(rb'INSERT\s+INTO\s+(?:public\.)?(?:phara|messenger)_schema_migrations',raw,re.I),'proposal-already-registers-ledger')
                self.query(migrated[k],raw+b'\n'+f'INSERT INTO public.{table}(version) VALUES ({e["version"]});'.encode(),False)
        for k in KINDS:
            need(self.ledger(migrated[k])==list(range(1,self.r['targetSchema'][k]+1)),'target-ledger')
            if self.r['oldSchema'][k]!=self.r['targetSchema'][k]:self.binary(migrated[k],old_bin,'serve',assert_refusal=True)
        self.seed(migrated,self.r['targetSeed'],self.root)
        target_catalog=self.checks(migrated,self.r['targetChecks'])
        if self.r['targetSchema']['messenger']==self.r['oldSchema']['messenger']:
            common=[k for k in old_catalog if k.startswith('messenger:') and k in target_catalog]
            need(bool(common) and all(old_catalog[k]==target_catalog[k] for k in common),'unchanged-messenger-catalog-drift')
        if 'pinQueries' in self.r:
            # Independent fixture measurement from exact source queries.
            # A separate read-only file is consumed by review-only target
            # backup helper; never a source/runtime production pin.
            pin_record={'schema':self.r['targetSchema']['workspace']}
            for key,path in self.r['pinQueries'].items():pin_record[key]=target_catalog['workspace:'+path]
            need(pin_record['voice']=='205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3' and all(HEX.fullmatch(pin_record[k]) for k in ('voice','presence','board')),'measured-catalog-pin')
            raw=canonical(pin_record);p=self.cache.parent/('.phara-schema-catalog-pins-'+self.nonce+'.json')
            fd=os.open(p,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW,0o444)
            try:
                with os.fdopen(fd,'wb',closefd=False) as out:out.write(raw);out.flush();os.fsync(fd)
                os.fchmod(fd,0o444)
            finally:os.close(fd)
            self.catalog_pins=p;self.catalog_pins_sha=sha(raw)

        self.phase='target-paired-capture-and-restore'
        post_res={}
        for k in KINDS:
            self.phase='target-paired-resources-'+k;post_res[k]=self.resources('post-'+k,k,keys,recipients)
        self.phase='target-paired-capture-and-restore'
        # Preserve exact restored synthetic workspace attachments into target
        # capture; do not capture a fresh empty substitute volume.
        post_res['workspace']['data']=migrated_res['workspace']['data']
        post,_,post_status,post_restored=self.pair_round(migrated,post_res,self.root,self.r['targetHelpers'],'target-restore',self.r['targetVolatile'])
        self.checks(post,self.r['targetChecks'],target_catalog);self.checks(post,self.r['restoreChecks'])
        for k in KINDS:need(self.ledger(post[k])==list(range(1,self.r['targetSchema'][k]+1)),'post-ledger')
        if self.r['registered']:
            for k in KINDS:self.binary(post[k],target_bin,'migrate')
        # Only exact nonsecret measured catalog hashes and authentic paired
        # receipt digests. Source registration remains a separate review.
        result={'oldRevision':self.r['oldRevision'],'targetRevision':git(self.root,'rev-parse','HEAD'),'oldSchema':self.r['oldSchema'],'targetSchema':self.r['targetSchema'],'mode':'registered' if self.r['registered'] else 'measurement-only','oldCatalog':old_catalog,'targetCatalog':target_catalog,'oldPairSHA256':sha(canonical(old_status)),'oldRestoreSHA256':sha(canonical(old_restored)),'targetPairSHA256':sha(canonical(post_status)),'targetRestoreSHA256':sha(canonical(post_restored))}
        return result

def main():
    parser=argparse.ArgumentParser()
    parser.add_argument('--old-source',required=True);parser.add_argument('--target-revision',required=True);parser.add_argument('--manifest',required=True);parser.add_argument('--cache',required=True)
    a=parser.parse_args()
    root=pathlib.Path(__file__).resolve().parents[2];old=pathlib.Path(a.old_source).resolve(strict=True);cache=pathlib.Path(a.cache).resolve(strict=True)
    need(cache.parent==root.parent and cache.name=='local-test-cache' and (cache/'go-mod').is_dir() and (cache/'go-build').is_dir(),'exact-local-cache')
    review=validate(root,old,a.target_revision,a.manifest)
    f=Fixture(root,old,cache,review)
    try:result=f.run()
    except Exception:
        print("synthetic paired fixture phase: "+f.phase,file=sys.stderr);raise
    finally:f.cleanup()
    print(canonical(result).decode())
if __name__=='__main__':
    try:main()
    except Exception as e:
        sys.exit('Paired synthetic schema fixture refused/incomplete: '+failure_code(e))
