#!/usr/bin/env python3
"""Explicit staged numbered schema maintenance (not normal deploy).

Current source registry is intentionally empty. Future reviewed releases may
register exact SQL/catalog/ACL/helper pins; then this fixed runner performs
the separately approved prepoint/stop/dispatch/target baseline transition.
No prior binary is started after any SQL dispatch. Voice stays OFF until the
separately verified target recovery point and explicit continuation.
"""
import fcntl,hashlib,importlib.util,json,os,pathlib,re,stat,subprocess,sys,time

ROOT=pathlib.Path('/opt/phara')
PRIVATE=ROOT/'.schema-maintenance'
MARKER=ROOT/'.schema-maintenance.transition'
HEX=re.compile('[a-f0-9]{64}')
IMAGE=re.compile('sha256:[a-f0-9]{64}')
WORKSPACE_SERVICE='postgres'
WORKSPACE_CONTAINER=None
WORKSPACE_TOPOLOGY=None
WORKSPACE_RECORD=None
class Refused(ValueError):pass
def need(ok,name):
    if not ok:raise Refused(name)
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def strict(raw):
    def pairs(xs):
        r={}
        for k,v in xs:need(k not in r,'duplicate-json');r[k]=v
        return r
    r=json.loads(raw,object_pairs_hook=pairs);need(type(r) is dict and raw==canonical(r),'canonical-json');return r
def sha(raw):return hashlib.sha256(raw).hexdigest()
def file(path,mode=None):
    s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and s.st_nlink==1 and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode),'file-identity');return s
def read(path,mode=None,limit=131072):
    s=file(path,mode);need(0<s.st_size<=limit,'file-size');fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
    try:
        a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'file-race')
        with os.fdopen(fd,'rb',closefd=False) as f:raw=f.read(limit+1)
        need(len(raw)==s.st_size,'file-read');return raw
    finally:os.close(fd)
def directory(p,mode=None):
    s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==os.geteuid() and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode),'directory')
def put(p,raw,mode=0o600):
    f=os.open(p,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW,mode)
    try:
        with os.fdopen(f,'wb',closefd=False) as w:w.write(raw);w.flush();os.fsync(f)
        os.fchmod(f,mode)
    finally:os.close(f)
def sync_dir(p=ROOT):
    f=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(f)
    finally:os.close(f)
def replace_marker(old,new):
    need(read(MARKER,0o600)==canonical(old),'maintenance-marker-drift')
    p=ROOT/('.schema-maintenance-write-'+os.urandom(16).hex());put(p,canonical(new))
    try:os.replace(p,MARKER);sync_dir()
    finally:
        if p.exists():p.unlink()
def stage_module(stage,name):
    p=stage/'deploy'/name;file(p)
    spec=importlib.util.spec_from_file_location(name.replace('-','_'),p);m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m);return m
def lock():
    p=ROOT/'.deploy.lock';s=file(p,0o600);fd=os.open(p,os.O_RDWR|os.O_NOFOLLOW)
    try:
        a=os.fstat(fd);need((a.st_dev,a.st_ino)==(s.st_dev,s.st_ino),'lock-identity')
        if fd!=9:os.dup2(fd,9,inheritable=True);os.close(fd);fd=9
        else:os.set_inheritable(9,True)
        fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
        # Numbered maintenance is independent of ordinary delta continuation;
        # never migrate/stop before an unresolved archive stage is reviewed.
        need(not os.path.lexists(ROOT/'.archive-delta-transition') and not any(re.fullmatch(r'\.release\.[a-f0-9]{32}',p.name) for p in ROOT.glob('.release.*')) and not any(ROOT.glob('.release-delta.*')),'archive-delta-continuation-required')
        need(not any(os.path.lexists(ROOT/n) for n in (".presence-private.enabled",".presence-private.transition",".presence-private.rollback")),"presence-private-continuation-required")
    except BaseException:os.close(fd);raise
def require_channel_info_config_off():
    raw=read(ROOT/'.messenger.env',0o600,16384)
    key=b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED='
    values=[line[len(key):] for line in raw.splitlines() if line.startswith(key)]
    need(len(values)<=1 and all(v==b'false' for v in values),'channel-info-maintenance-off')

def require_channel_info_runtime_off(i):
    need(HEX.fullmatch(i),'channel-info-container')
    fmt='{{range .Config.Env}}{{if eq (index (split . "=") 0) "PHARA_MESSENGER_CHANNEL_INFO_ENABLED"}}{{println .}}{{end}}{{end}}'
    raw=docker('container','inspect','--format',fmt,i)
    need(raw in (b'',b'\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n',b'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=false\n\n'),'channel-info-runtime-off')

def run(args,env=None,data=None,timeout=180):
    e={'PATH':'/usr/bin:/bin','HOME':str(pathlib.Path.home()),'LANG':'C','DOCKER_HOST':'unix:///var/run/docker.sock'}
    if env:e.update(env)
    kwargs={'input':data} if data is not None else {'stdin':subprocess.DEVNULL}
    r=subprocess.run(args,cwd=ROOT,env=e,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout,pass_fds=(9,),**kwargs)
    need(r.returncode==0,'fixed-command-failed')
    return r.stdout
def docker(*args,**kw):return run(['/usr/bin/docker',*args],**kw)
def view(kind,ref,expr):return json.loads(docker(kind,'inspect','--format','{{json '+expr+'}}',ref))
def compose(stage,release,*args):
    return docker('compose','--project-name','phara','--project-directory',str(ROOT),'--env-file','.env','--env-file','.messenger.env','--file',str(stage/'compose.yaml'),'--file',str(stage/'compose.messenger.yaml'),*args,env={'PHARA_IMAGE':'phara:'+release,'PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'false'},timeout=240)
def shell(stage,release,operation,*args,env=None):
    # Fixed trusted release functions, no caller-supplied shell code.
    commands={
        'check':'source "$1/deploy/messenger-vps.sh"; messenger_mode; [[ "$MESSENGER_MODE" == enabled ]]; messenger_validate_stage "$1"; messenger_check_files "$1"; messenger_compose_setup; messenger_mount_check deploy/Caddyfile.messenger "${messenger_active[@]}"; messenger_scope_check "${messenger_compose[@]}" --file "$1/compose.yaml" --file "$1/compose.messenger.yaml"',
        'backup':'source "$1/deploy/messenger-vps.sh"; messenger_compose_setup; messenger_backup_run status-receipt "$1/deploy/schema-backup-receipt.py" "$2"',
        'memory-before':'source "$1/deploy/messenger-vps.sh"; messenger_memory_preflight',
        'memory-after':'source "$1/deploy/messenger-vps.sh"; messenger_wait_after_images',
        'health':'source "$1/deploy/messenger-vps.sh"; messenger_public_health enabled',
        'install':'source "$1/deploy/messenger-vps.sh"; messenger_install_files "$1" "$2"',
    }
    need(operation in commands,'fixed-shell-op')
    e={'PHARA_IMAGE':'phara:'+release,'WORKSPACE_SERVICE':WORKSPACE_SERVICE}
    if env:e.update(env)
    return run(['/bin/bash','-euo','pipefail','-c',commands[operation],'schema-maintenance',str(stage),*args],e)
def image_pin(tag,expected):
    need(type(tag) is str and re.fullmatch('phara(?:-backup)?:[a-f0-9]{64}',tag) and IMAGE.fullmatch(expected) and view('image',tag,'.Id')==expected,'image-pin')
def cid(service):
    raw=docker('container','ls','--all','--no-trunc','--filter','label=com.docker.compose.project=phara','--filter','label=com.docker.compose.service='+service,'--format','{{.ID}}').decode().splitlines()
    need(len(raw)==1 and HEX.fullmatch(raw[0]),'container-id');i=raw[0]
    need(view('container',i,'(index .Config.Labels "com.docker.compose.project")')=='phara' and view('container',i,'(index .Config.Labels "com.docker.compose.service")')==service,'container-label');return i
def select_workspace(stage,render=False):
    # The normal-release selector is separately reviewed and installed alongside
    # this runner. Use only its fixed Docker commands through our protected
    # local socket, unchanged lock and bounded output; never inherit a caller's
    # Docker context. Initial execute renders the canonical stage exactly once.
    global WORKSPACE_SERVICE,WORKSPACE_CONTAINER,WORKSPACE_TOPOLOGY,WORKSPACE_RECORD
    topology=stage_module(stage,'workspace-postgres-topology.py')
    def fixed_invoke(*args):
        raw=docker(*args,timeout=15);need(len(raw)<=65536,'workspace-topology-output');return raw.decode('ascii')
    topology.invoke=fixed_invoke
    record=topology.record(ROOT)
    service=topology.prepare(ROOT,stage if render else None)
    need(service in ('postgres','workspace-postgres') and topology.record(ROOT)==record and
         (service=='postgres')==(record is None),'workspace-topology-selection')
    i=cid(service)
    if record is not None:need(i==record['newContainer'],'workspace-topology-container')
    WORKSPACE_SERVICE,WORKSPACE_CONTAINER,WORKSPACE_TOPOLOGY,WORKSPACE_RECORD=service,i,topology,record

def recheck_workspace():
    need(WORKSPACE_TOPOLOGY is not None and WORKSPACE_CONTAINER is not None,'workspace-topology-unselected')
    need(WORKSPACE_TOPOLOGY.record(ROOT)==WORKSPACE_RECORD and
         WORKSPACE_TOPOLOGY.verify(WORKSPACE_RECORD)==WORKSPACE_SERVICE and
         cid(WORKSPACE_SERVICE)==WORKSPACE_CONTAINER,'workspace-topology-drift')

def bind_workspace(m):
    # Preserve the logical anchor key postgres; only the real label changes.
    # A legacy executor can still be used only with the legacy topology.
    if WORKSPACE_SERVICE=='workspace-postgres':
        need(hasattr(m,'actual_service') and hasattr(m,'WORKSPACE_SERVICE'),'workspace-topology-executor')
        m.WORKSPACE_SERVICE=WORKSPACE_SERVICE
        need(m.actual_service('postgres')==WORKSPACE_SERVICE,'workspace-topology-executor')
    elif hasattr(m,'WORKSPACE_SERVICE'):
        m.WORKSPACE_SERVICE=WORKSPACE_SERVICE

def db_query(kind,raw,check_role=None):
    need(kind in ('workspace','messenger'),'catalog-kind')
    service,db,role=(WORKSPACE_SERVICE,'phara','phara') if kind=='workspace' else ('messenger-postgres','messenger','phara_messenger_bootstrap')
    if check_role is not None:
        need(check_role in (('phara',) if kind=='workspace' else ('phara_messenger','phara_messenger_bootstrap')),'catalog-role');role=check_role
    i=cid(service)
    if kind=='workspace':need(WORKSPACE_CONTAINER is not None and i==WORKSPACE_CONTAINER,'workspace-topology-container')
    out=docker('exec','-i','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=10000',i,'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',role,'-d',db,'-f','-',data=raw,timeout=20)
    need(len(out)<=1024,'catalog-output-size');return out.decode('ascii').strip()
def verify_ledger(pair):
    for k,n in pair.items():
        need(k in ('workspace','messenger') and type(n) is int and 1<=n<=1024,'ledger-pin')
        db,role,table=('phara','phara','phara_schema_migrations') if k=='workspace' else ('messenger','phara_messenger_bootstrap','messenger_schema_migrations')
        q=f"SELECT current_database()='{db}' AND current_user='{role}' AND session_user='{role}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{n})) FROM public.{table});"
        need(db_query(k,q.encode())=='t','ledger-mismatch')
def verify_checks(stage,source,checks):
    for c in checks:
        raw=source.source_bytes(stage,c['queryPath'],c['querySHA256'])
        need(db_query(c['kind'],raw,c['role'])==c['expected'],'catalog-or-acl-mismatch')
def verify_workspace_role():
    # Match the measured nonprivileged database-owner boundary. A distinct
    # existing login superuser is a necessary recovery precondition, not
    # proof of its operator authentication (verified separately before role
    # normalization). Never alter roles from the deployment runner.
    raw=b'''SELECT current_database()='phara' AND current_user='phara' AND session_user='phara'
AND EXISTS(SELECT 1 FROM pg_roles r JOIN pg_database d ON d.datdba=r.oid AND d.datname=current_database()
 WHERE r.rolname=current_user AND r.oid<>10 AND r.rolcanlogin AND NOT r.rolsuper AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls
 AND NOT EXISTS(SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid OR m.roleid=r.oid))
AND EXISTS(SELECT 1 FROM pg_roles a WHERE a.rolname<>current_user AND a.rolcanlogin AND a.rolsuper);'''
    need(db_query('workspace',raw)=='t','workspace-owner-role-normalization-required')

def writer_barrier():
    for k in ('workspace','messenger'):
        q=b"SELECT NOT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend');"
        need(db_query(k,q)=='t','database-writers-remain')
def status_receipt(stage,release,kind,stack,backup):
    image_pin(backup['tag'],backup['image'])
    if kind=='workspace':
        raw=docker('compose','--project-name','phara-workspace-backup','--project-directory',str(ROOT),'--env-file','.env','--file','deploy/workspace-local-backup.compose.yaml','run','--rm','--no-deps','-T','--entrypoint','python3','-v',str(stage/'deploy/schema-backup-receipt.py')+':/opt/phara/schema-backup-receipt.py:ro','workspace-backup','-I','/opt/phara/schema-backup-receipt.py','workspace','status',stack,env={'PHARA_BACKUP_IMAGE':backup['tag']},timeout=240)
    else:
        raw=shell(stage,release,'backup',stack,env={'PHARA_MESSENGER_BACKUP_IMAGE':backup['tag']})
    need(raw.endswith(b'\n') and len(raw)<=4096,'receipt-output')
    return strict(raw[:-1])
def proof_record(raw,old,target):
    r=strict(raw)
    need(set(r)=={'sourceRelease','targetRelease','restored','backupImages','cleanupProofSHA256','captureWindow'} and r['sourceRelease']==old and r['targetRelease']==target and HEX.fullmatch(r['cleanupProofSHA256']),'recovery-proof-shape')
    need(type(r['backupImages']) is dict and set(r['backupImages'])=={'workspace','messenger'},'backup-image-pair')
    for b in r['backupImages'].values():
        need(type(b) is dict and set(b)=={'tag','image'} and re.fullmatch('phara-backup:[a-f0-9]{64}',b['tag']) and IMAGE.fullmatch(b['image']),'backup-image-pin')
    return r
def change(record,phase):
    n=dict(record);n['phase']=phase;replace_marker(record,n);return n
def prepare_env(stage,target):
    raw=read(ROOT/'.env',0o600)
    lines=[line for line in raw.splitlines() if not re.match(rb'^\s*(?:export\s+)?(?:PHARA_IMAGE|PHARA_MESSENGER_BACKUP_IMAGE)\s*[:=]',line)]
    new=b'\n'.join(lines)+b'\nPHARA_IMAGE=phara:'+target.encode()+b'\nPHARA_MESSENGER_BACKUP_IMAGE=phara-backup:'+target.encode()+b'\n'
    p=stage/'schema-next.env'
    if os.path.lexists(p):need(read(p,0o600)==new,'staged-env-drift')
    else:put(p,new)
    return p
def execute(stage,target,identity_sha,approval_sha):
    source=stage_module(stage,'schema-maintenance-source.py');registry=stage_module(stage,'schema-maintenance-registry.py');gate=stage_module(stage,'release-schema-gate.py');contract=stage_module(stage,'release-schema-transition-review.py')
    plan_raw=read(PRIVATE/'approved-plan.json',0o400,32768);plan=strict(plan_raw)
    need(sha(plan_raw)==approval_sha and plan.get('targetRelease')==target and plan.get('targetSchema')==gate.ordinary_pin(),'explicit-plan-target')
    # CLOSED at current 69/9. No future source registration = no image import,
    # backup invocation, service stop, marker, or migration.
    entry,manifest,approvals=source.registry_entry(stage,registry.REGISTERED_TRANSITIONS,plan['oldSchema'],plan['targetSchema'])
    need(plan['migrationManifestSHA256']==sha(canonical(manifest)),'source-manifest-pin')
    old_helpers,target_helpers=helper_compatibility(stage,source,entry)
    for name,installed in (('backup.py','workspace-backup-common.py'),('messenger-backup.py','workspace-backup-storage.py'),('workspace-local-backup.py','workspace-local-backup.py')):
        need(sha(read(ROOT/'deploy'/installed,limit=1024*1024))==old_helpers[name] and sha(read(stage/'deploy'/name,limit=1024*1024))==target_helpers[name],'prestop-workspace-helper-pin')
    if entry['oldSchema']=={'workspace':71,'messenger':9} and entry['targetSchema']=={'workspace':72,'messenger':10} or m011_pair(entry):
        need(sha(read(ROOT/'deploy/messenger-backup.py',limit=1024*1024))==old_helpers['messenger-backup.py'] and sha(read(ROOT/'deploy/messenger-backup-common.py',limit=1024*1024))==old_helpers['backup.py'],'prestop-messenger-helper-pin')
    need(not os.path.lexists(MARKER) and not os.path.lexists(ROOT/'.schema-maintenance.recovery'),'existing-maintenance')
    need(not any(os.path.lexists(ROOT/n) for n in ('.voice-pilot.enabled','.voice-pilot.transition','.voice-pilot.rollback','.voice-regular.transition','.voice-regular.rollback','.messenger.transition')),'other-maintenance')
    m=stage_module(stage,'voice-regular-managed-executor.py');m.ROOT=ROOT;m.OWNER=os.geteuid();m.STAGE=stage;m.OVERLAY=stage/'compose.voice-regular-direct.yaml'
    select_workspace(stage,render=True);bind_workspace(m)
    old=plan['oldRelease'];old_image=plan['oldImage'];target_image=plan['targetImage']
    m.stored_release(old);image_pin('phara:'+old,old_image);verify_workspace_role()
    need(sha(read(stage/'phara-deploy-identities.json',limit=262144))==identity_sha,'image-receipt-digest')
    shell(stage,old,'memory-before');run(['/usr/bin/python3','-B','-I',str(stage/'deploy/prune-phara-images.py'),'ensure-local',str(stage),target,identity_sha],timeout=300)
    image_pin('phara:'+target,target_image);shell(stage,old,'memory-after')
    backup_target='phara-backup:'+target;need(view('image',backup_target,'(index .Config.Labels "org.opencontainers.image.revision")')==target,'target-backup-revision')
    shell(stage,target,'check')
    deps=(WORKSPACE_SERVICE,'caddy','messenger-postgres')
    need(sorted(compose(ROOT,old,'config','--hash',*deps).splitlines())==sorted(compose(stage,target,'config','--hash',*deps).splitlines()),'dependency-config-drift')
    verify_ledger(plan['oldSchema']);verify_checks(stage,source,entry['oldChecks'])
    anchors=m.anchors();m.verify_anchors(anchors,old,old_image)
    need(read(ROOT/'deploy/Caddyfile')==read(stage/'deploy/Caddyfile'),'caddy-source-drift')
    voice=None
    if os.path.lexists(m.marker('enabled')):
        raw=m.smallfile(m.marker('enabled'),0o600);m.old_contract(raw);voice=m.strict(raw)
        need(voice['release']==old and voice['image']==old_image and gate.enabled_pin(voice)==plan['oldSchema'] and anchors==voice['anchors'],'old-voice-pin')
        origin=run(['/bin/bash','-euo','pipefail','-c','source "$1/deploy/messenger-vps.sh"; messenger_public_origin','schema-maintenance',str(stage)]).decode().strip()
        _,v=m.config(origin);messenger=m.current_messenger(old,old_image,True);m.expected_messenger_mounts(messenger,voice,True);sfu=m.sfu_check(v);m.private_config(messenger,sfu,v)
    else:
        need(m.ids('livekit') is None,'unexpected-voice-sfu')
        messenger=m.current_messenger(old,old_image,False);sfu=None
    require_channel_info_runtime_off(messenger)
    proof=proof_record(read(PRIVATE/'recovery-proof.json',0o400,32768),old,target)
    stacks=entry['backupStacks']['old'];status={k:status_receipt(stage,old,k,stacks[k],proof['backupImages'][k]) for k in ('workspace','messenger')}
    pair_sha,_=source.verify_pair(status,proof['restored'],plan['oldSchema'],stacks,int(time.time()),proof['captureWindow'])
    contract.validate(plan,source_pin=gate.ordinary_pin(),source_manifest=manifest,verified_pair_sha=pair_sha,verified_recovery_sha=sha(canonical(proof)),approved_plan_sha=approval_sha,now=int(time.time()))
    next_env=prepare_env(stage,target)
    # Durable stop barrier. Any failure after first SQL is sticky; no old app
    # startup from this runner, even if an old ledger remains after failure.
    r={'format':1,'phase':'draining','approvalSHA256':approval_sha,'plan':plan,'anchors':anchors,'messenger':messenger,'messengerMounts':[list(x) for x in m.mounts(messenger)],'voice':voice,'sfu':sfu,'sqlStarted':False,'targetVerified':False,'targetTextCommitted':False,'oldSources':m.source_hashes(ROOT),'targetSources':m.source_hashes(stage)}
    put(MARKER,canonical(r));sync_dir()
    if voice is not None:
        m.create(m.marker('transition'),m.canonical({'kind':'schema-maintenance','approvalSHA256':approval_sha,'old':voice}));m.sync_dir()
        need(m.smallfile(m.marker('enabled'),0o600)==m.canonical(voice),'voice-marker-drift');m.marker('enabled').unlink();m.sync_dir()
    m.halt(messenger,'messenger')
    if sfu is not None:m.exact_sfu(sfu);m.halt(sfu,'livekit')
    for s in ('app','platform'):m.halt(anchors[s]['id'],s)
    writer_barrier();verify_workspace_role();verify_ledger(plan['oldSchema']);verify_checks(stage,source,entry['oldChecks'])
    need(int(time.time())<plan['expiresAt'],'approval-expired-before-sql');recheck_workspace();writer_barrier()
    r=change(r,'writers-stopped')
    n=dict(r);n.update(phase='migration-started',sqlStarted=True);replace_marker(r,n);r=n
    for kind in ('workspace','messenger'):
        if plan['oldSchema'][kind]!=plan['targetSchema'][kind]:
            service='migrate' if kind=='workspace' else 'messenger-migrate'
            flags=source.approvals(kind,approvals);need(bool(flags),'source-approval-missing')
            recheck_workspace();writer_barrier();compose(stage,target,'run','--rm','--no-deps','-T','--pull','never',*flags,service)
    verify_workspace_role();verify_ledger(plan['targetSchema']);verify_checks(stage,source,entry['targetChecks'])
    n=dict(r);n.update(phase='target-schema-verified',targetVerified=True);replace_marker(r,n);r=n
    commit_target_text(stage,target,r,m,source,entry,next_env)

def m011_pair(entry):
    return entry['oldSchema']=={'workspace':72,'messenger':10} and entry['targetSchema']=={'workspace':72,'messenger':11}

def helper_compatibility(stage,source,entry):
    # This reviewed transition changes only the Workspace wrapper. Common
    # archive implementation and independent Messenger helper must remain exact.
    paths={(step['backupCompatibilityPath'],step['backupCompatibilitySHA256']) for step in entry['steps']}
    need(len(paths)==1,'paired-helper-manifest');path,expected=next(iter(paths));record=strict(source.source_bytes(stage,path,expected))
    need(set(record)=={'format','oldSchema','targetSchema','oldHelpers','targetHelpers','measurement'} and record['format']==1 and record['oldSchema']==entry['oldSchema'] and record['targetSchema']==entry['targetSchema'],'paired-helper-manifest-shape')
    measurement=record['measurement'];quiet_pair=entry['oldSchema']=={'workspace':71,'messenger':9} and entry['targetSchema']=={'workspace':72,'messenger':10}
    keys={'mode','runID','oldRevision','targetRevision','oldPairSHA256','oldRestoreSHA256','targetPairSHA256','targetRestoreSHA256','measuredTargetHelperSHA256'}
    if quiet_pair or m011_pair(entry):
        # A fixture-only generalized source measurement is not this proof.
        keys=(keys-{'measuredTargetHelperSHA256'})|{'measuredTargetHelpers'}
        need(type(measurement) is dict and set(measurement)==keys and measurement['mode']=='normal-registered-pair' and type(measurement['runID']) is int and measurement['runID']>0 and all(type(measurement[k]) is str and HEX.fullmatch(measurement[k]) for k in keys-{'mode','runID','measuredTargetHelpers'}) and measurement['measuredTargetHelpers']==record['targetHelpers'],'normal-paired-measurement-proof-pin')
    else:
        need(type(measurement) is dict and set(measurement)==keys and measurement['mode']=='measurement-only' and type(measurement['runID']) is int and measurement['runID']>0 and all(type(measurement[k]) is str and HEX.fullmatch(measurement[k]) for k in keys-{'mode','runID'}),'paired-measurement-proof-pin')
    names={'backup.py','messenger-backup.py','workspace-local-backup.py'}
    for key,which in (('oldHelpers','old'),('targetHelpers','target')):
        h=record[key];need(type(h) is dict and set(h)==names and all(type(v) is str and HEX.fullmatch(v) for v in h.values()),'individual-helper-pins')
        need(sha(canonical(h))==entry['backupStacks'][which]['workspace'] and sha(canonical({n:h[n] for n in ('backup.py','messenger-backup.py')}))==entry['backupStacks'][which]['messenger'],'helper-stack-manifest-pin')
    old,target=record['oldHelpers'],record['targetHelpers']
    if m011_pair(entry):
        need(old['backup.py']==target['backup.py'] and old['workspace-local-backup.py']==target['workspace-local-backup.py'] and old['messenger-backup.py']!=target['messenger-backup.py'],'reviewed-messenger-only-helper-change')
    else:
        need(old['backup.py']==target['backup.py'] and old['workspace-local-backup.py']!=target['workspace-local-backup.py'],'reviewed-workspace-wrapper-change')
        if quiet_pair:need(old['messenger-backup.py']!=target['messenger-backup.py'],'reviewed-messenger-helper-change')
        else:need(old['messenger-backup.py']==target['messenger-backup.py'],'only-reviewed-workspace-wrapper-change')
    return old,target

def install_workspace_helper(stage,r,source,entry):
    need(r['sqlStarted'] is True and r['targetVerified'] is True and r['targetTextCommitted'] is False,'workspace-helper-before-target-verification')
    old,target=helper_compatibility(stage,source,entry)
    verify_workspace_role();verify_ledger(r['plan']['targetSchema']);verify_checks(stage,source,entry['targetChecks'])
    if entry['oldSchema']=={'workspace':71,'messenger':9} and entry['targetSchema']=={'workspace':72,'messenger':10}:
        install_quiet_pair_helpers(stage,old,target);return
    if m011_pair(entry):
        need(sha(read(ROOT/'deploy/workspace-local-backup.py',limit=1024*1024))==old['workspace-local-backup.py']==target['workspace-local-backup.py'],'unchanged-workspace-wrapper-pin')
        install_quiet_pair_helpers(stage,old,target,messenger_only=True);return
    paths={'backup.py':ROOT/'deploy/workspace-backup-common.py','messenger-backup.py':ROOT/'deploy/workspace-backup-storage.py','workspace-local-backup.py':ROOT/'deploy/workspace-local-backup.py'}
    # The independent common/storage files are not changed by this migration.
    for name in ('backup.py','messenger-backup.py'):
        need(sha(read(paths[name],limit=1024*1024))==old[name] and sha(read(stage/'deploy'/name,limit=1024*1024))==target[name],'workspace-common-helper-drift')
    wrapper='workspace-local-backup.py';installed=paths[wrapper];new=read(stage/'deploy'/wrapper,limit=1024*1024);need(sha(new)==target[wrapper],'target-workspace-helper-pin')
    current=read(installed,limit=1024*1024);retained=PRIVATE/('retained-workspace-helper-'+old[wrapper]+'.py')
    if os.path.lexists(retained):need(sha(read(retained,0o400,1024*1024))==old[wrapper],'retained-old-helper-drift')
    else:
        need(sha(current)==old[wrapper],'old-workspace-helper-pin');put(retained,current,0o400);sync_dir(PRIVATE)
    if sha(current)==target[wrapper]:return
    need(sha(current)==old[wrapper],'installed-workspace-helper-drift')
    tmp=installed.parent/('.workspace-helper-write-'+os.urandom(16).hex());mode=stat.S_IMODE(file(installed).st_mode);need(mode in (0o600,0o644),'installed-workspace-helper-mode');put(tmp,new,mode)
    try:
        need(read(installed,limit=1024*1024)==current,'workspace-helper-race');os.replace(tmp,installed);sync_dir(installed.parent)
        need(sha(read(installed,mode,1024*1024))==target[wrapper],'installed-target-helper-pin')
    finally:
        if tmp.exists():tmp.unlink()

def install_quiet_pair_helpers(stage,old,target,messenger_only=False):
    # Called only by sticky targetVerified path after both exact ledgers/ACL.
    # On a partial file install only identical target bytes may be resumed.
    pairs={'workspace-local-backup.py':'workspace-local-backup.py','workspace-backup-storage.py':'messenger-backup.py','messenger-backup.py':'messenger-backup.py'}
    if messenger_only:del pairs['workspace-local-backup.py']
    for name in ('workspace-backup-common.py','messenger-backup-common.py'):
        need(sha(read(ROOT/'deploy'/name,limit=1024*1024))==old['backup.py']==target['backup.py'],'quiet-common-helper-drift')
    for installed_name,source_name in pairs.items():
        installed=ROOT/'deploy'/installed_name;new=read(stage/'deploy'/source_name,limit=1024*1024);need(sha(new)==target[source_name],'quiet-target-helper-pin')
        current=read(installed,limit=1024*1024);retained=PRIVATE/('retained-quiet-'+installed_name+'-'+old[source_name])
        if os.path.lexists(retained):need(sha(read(retained,0o400,1024*1024))==old[source_name],'retained-quiet-helper-drift')
        else:need(sha(current)==old[source_name],'old-quiet-helper-pin');put(retained,current,0o400);sync_dir(PRIVATE)
        if sha(current)==target[source_name]:continue
        need(sha(current)==old[source_name],'installed-quiet-helper-drift');mode=stat.S_IMODE(file(installed).st_mode);need(mode in (0o600,0o644),'installed-quiet-helper-mode')
        tmp=installed.parent/('.quiet-helper-write-'+os.urandom(16).hex());put(tmp,new,mode)
        try:
            need(read(installed,limit=1024*1024)==current,'quiet-helper-race');os.replace(tmp,installed);sync_dir(installed.parent)
            need(sha(read(installed,mode,1024*1024))==target[source_name],'installed-target-quiet-helper-pin')
        finally:
            if tmp.exists():tmp.unlink()

def commit_target_text(stage,target,r,m,source,entry,next_env):
    plan=r['plan'];target_image=plan['targetImage'];anchors=r['anchors'];voice=r['voice']
    need(r['sqlStarted'] is True and r['targetVerified'] is True and not r['targetTextCommitted'] and r['phase']=='target-schema-verified','target-not-verified')
    need(m.source_hashes(stage)==r['targetSources'],'target-stage-source-drift')
    recheck_workspace()
    verify_workspace_role();verify_ledger(plan['targetSchema']);verify_checks(stage,source,entry['targetChecks'])
    for service in ('postgres','messenger-postgres','caddy'):
        i=m.ids(service);m.check_id(i,service);m.live(i);a=anchors[service]
        need(i==a['id'] and m.view('container',i,'.Image')==a['image'] and [list(x) for x in m.mounts(i)]==a['mounts'] and sorted(m.nets(i))==a['networks'] and m.ports(i)==a['ports'],'durable-anchor-drift')
    # Preserve exact old recovery wrapper; only now may the measured target
    # Workspace wrapper replace it. A failure remains sticky, no old binary.
    install_workspace_helper(stage,r,source,entry)
    # Only the fully verified target image can start now; never old fallback.
    compose(stage,target,'up','-d','--wait','--wait-timeout','120','--no-deps','--no-build','--pull','never','app','platform','messenger')
    m.verify_anchors(anchors,target,target_image);i=m.current_messenger(target,target_image,False);require_channel_info_runtime_off(i)
    expected=voice['messengerMounts'] if voice is not None else r['messengerMounts']
    need([list(x) for x in m.mounts(i)]==expected,'target-messenger-mounts')
    shell(stage,target,'health')
    shell(stage,target,'install',target)
    os.replace(stage/'compose.yaml',ROOT/'compose.yaml');os.replace(next_env,ROOT/'.env');sync_dir()
    m.stored_release(target);verify_workspace_role();verify_ledger(plan['targetSchema']);verify_checks(stage,source,entry['targetChecks']);shell(stage,target,'health')
    n=dict(r);n.update(phase='target-text-committed-awaiting-postpoint',targetTextCommitted=True);replace_marker(r,n)
    print('Exact target text committed; voice remains off, sticky maintenance pending independently verified target recovery point')

def recover_target(stage,target,identity_sha,approval_sha):
    # Explicit same target recovery only after actual target catalog/ACL
    # verification. No old image or database restore is invoked here.
    source=stage_module(stage,'schema-maintenance-source.py');registry=stage_module(stage,'schema-maintenance-registry.py');gate=stage_module(stage,'release-schema-gate.py')
    r=strict(read(MARKER,0o600));plan=r['plan']
    need(r['approvalSHA256']==approval_sha and sha(canonical(plan))==approval_sha and plan['targetRelease']==target and plan['targetSchema']==gate.ordinary_pin() and r['phase']=='target-schema-verified' and r['sqlStarted'] is True and r['targetVerified'] is True and r['targetTextCommitted'] is False,'explicit-target-recovery')
    entry,manifest,_=source.registry_entry(stage,registry.REGISTERED_TRANSITIONS,plan['oldSchema'],plan['targetSchema'])
    need(plan['migrationManifestSHA256']==sha(canonical(manifest)) and sha(read(stage/'phara-deploy-identities.json',limit=262144))==identity_sha,'target-source-receipt')
    image_pin('phara:'+target,plan['targetImage'])
    m=stage_module(stage,'voice-regular-managed-executor.py');m.ROOT=ROOT;m.OWNER=os.geteuid();m.STAGE=stage;m.OVERLAY=stage/'compose.voice-regular-direct.yaml'
    select_workspace(stage);bind_workspace(m);need(WORKSPACE_CONTAINER==r['anchors']['postgres']['id'],'workspace-topology-anchor')
    need(m.source_hashes(stage)==r['targetSources'],'target-stage-source-drift')
    actual=m.source_hashes(ROOT);need(actual in (r['oldSources'],r['targetSources']) or all(actual[k] in (r['oldSources'][k],r['targetSources'][k]) for k in actual),'installed-source-ambiguous')
    verify_workspace_role();verify_ledger(plan['targetSchema']);verify_checks(stage,source,entry['targetChecks'])
    next_env=prepare_env(stage,target);commit_target_text(stage,target,r,m,source,entry,next_env)
def finalize(stage,target,identity_sha,post_sha):
    source=stage_module(stage,'schema-maintenance-source.py');registry=stage_module(stage,'schema-maintenance-registry.py');gate=stage_module(stage,'release-schema-gate.py')
    r=strict(read(MARKER,0o600));need(r.get('phase')=='target-text-committed-awaiting-postpoint' and r.get('sqlStarted') is True and r.get('targetVerified') is True and r.get('targetTextCommitted') is True,'target-not-committed')
    plan=r['plan'];need(plan['targetRelease']==target and plan['targetSchema']==gate.ordinary_pin(),'target-schema-pin')
    entry,manifest,_=source.registry_entry(stage,registry.REGISTERED_TRANSITIONS,plan['oldSchema'],plan['targetSchema'])
    need(plan['migrationManifestSHA256']==sha(canonical(manifest)) and sha(read(stage/'phara-deploy-identities.json',limit=262144))==identity_sha,'target-source-receipt')
    approve_raw=read(PRIVATE/'postpoint-approval.json',0o400,4096);approval=strict(approve_raw)
    need(sha(approve_raw)==post_sha and set(approval)=={'originalApprovalSHA256','targetRelease','backupPairSHA256','recoveryProofSHA256','expiresAt'} and approval['originalApprovalSHA256']==r['approvalSHA256'] and approval['targetRelease']==target and type(approval['expiresAt']) is int and 0<approval['expiresAt']-int(time.time())<=3600,'explicit-postpoint-approval')
    m=stage_module(stage,'voice-regular-managed-executor.py');m.ROOT=ROOT;m.OWNER=os.geteuid();m.STAGE=stage;m.OVERLAY=stage/'compose.voice-regular-direct.yaml'
    select_workspace(stage);bind_workspace(m);need(WORKSPACE_CONTAINER==r['anchors']['postgres']['id'],'workspace-topology-anchor')
    target_image=plan['targetImage'];m.stored_release(target);image_pin('phara:'+target,target_image)
    verify_workspace_role();verify_ledger(plan['targetSchema']);verify_checks(stage,source,entry['targetChecks'])
    anchors=m.verify_anchors(r['anchors'],target,target_image);baseline=m.current_messenger(target,target_image,False);require_channel_info_runtime_off(baseline);shell(stage,target,'health')
    proof=proof_record(read(PRIVATE/'postpoint-proof.json',0o400,32768),target,target)
    stacks=entry['backupStacks']['target'];status={k:status_receipt(stage,target,k,stacks[k],proof['backupImages'][k]) for k in ('workspace','messenger')}
    pair_sha,_=source.verify_pair(status,proof['restored'],plan['targetSchema'],stacks,int(time.time()),proof['captureWindow'])
    need(approval['backupPairSHA256']==pair_sha and approval['recoveryProofSHA256']==sha(canonical(proof)) and int(time.time())<approval['expiresAt'],'postpoint-proof')
    voice=r['voice']
    if voice is not None:
        known={'kind':'schema-maintenance','approvalSHA256':r['approvalSHA256'],'old':voice}
        need(m.markers()==['transition'] and m.smallfile(m.marker('transition'),0o600)==m.canonical(known),'voice-maintenance-marker')
        origin=run(['/bin/bash','-euo','pipefail','-c','source "$1/deploy/messenger-vps.sh"; messenger_public_origin','schema-maintenance',str(stage)]).decode().strip()
        _,v=m.config(origin);m.public_dns()
        sfu=r['sfu'];m.exact_sfu(sfu);need(m.view('container',sfu,'.State.Running') is False,'sfu-not-drained')
        m.expected_messenger_mounts(baseline,voice,False)
        try:
            docker('container','start',sfu);time.sleep(3);need(m.sfu_check(v)==sfu,'sfu-restart-drift')
            m.recreate(target,True);i=m.current_messenger(target,target_image,True);require_channel_info_runtime_off(i);m.expected_messenger_mounts(i,voice,True)
            m.private_config(i,sfu,v);m.local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP']);time.sleep(7);m.local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP'])
            need(m.verify_anchors(r['anchors'],target,target_image)==anchors,'target-anchor-drift');m.site_health(v)
            record={'release':target,'image':target_image,'anchors':anchors,'messenger':baseline,'messengerMounts':voice['messengerMounts'],'schema':plan['targetSchema']}
            m.old_contract(m.canonical(record));need(m.smallfile(m.marker('transition'),0o600)==m.canonical(known) and not m.exists(m.name('enabled')),'voice-final-marker')
            m.create(m.marker('enabled'),m.canonical(record));m.sync_dir();m.marker('transition').unlink();m.sync_dir()
        except Exception:
            # Text already committed on verified target. No old binary.
            # Leave any ambiguous markers intact; only stop exact owned voice
            # resources and restore same target baseline if this is still the
            # original sole schema-specific transition.
            if m.markers()==['transition'] and m.smallfile(m.marker('transition'),0o600)==m.canonical(known):
                m.exact_sfu(sfu);m.halt(sfu,'livekit');m.recreate(target,False)
                i=m.current_messenger(target,target_image,False);require_channel_info_runtime_off(i);m.expected_messenger_mounts(i,voice,False);m.verify_anchors(r['anchors'],target,target_image);shell(stage,target,'health')
            raise Refused('target-voice-continuation-refused')
    else:
        need(not m.markers() and m.ids('livekit') is None,'unexpected-voice-mode')
    need(read(MARKER,0o600)==canonical(r),'final-marker-drift');MARKER.unlink();sync_dir()
    print('Exact numbered schema maintenance complete; target recovery verified; prior binary not used')
def main():
    need(os.geteuid()>0 and pathlib.Path.cwd()==ROOT and len(sys.argv)==6 and sys.argv[1] in ('--execute','--recover-target','--finalize') and all(HEX.fullmatch(v) for v in sys.argv[3:]),'explicit-operator-arguments')
    stage=pathlib.Path(sys.argv[2]);need(stage.parent==ROOT and re.fullmatch(r'\.release\.[A-Za-z0-9]+',stage.name),'exact-stage')
    directory(ROOT);directory(stage,0o700);directory(PRIVATE,0o700);lock()
    try:
        require_channel_info_config_off()
        if sys.argv[1]=='--execute':execute(stage,*sys.argv[3:])
        elif sys.argv[1]=='--recover-target':recover_target(stage,*sys.argv[3:])
        else:finalize(stage,*sys.argv[3:])
    finally:os.close(9)
if __name__=='__main__':
    try:main()
    except Exception as e:
        reason=str(e) if isinstance(e,Refused) and re.fullmatch('[a-z0-9-]+',str(e)) else 'exact-maintenance-refused'
        sys.exit('Schema maintenance refused/incomplete: '+reason+'; preserve markers and paired recovery, never start an incompatible prior image')
