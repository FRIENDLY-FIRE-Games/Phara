#!/usr/bin/env python3
"""One-purpose reviewed DND opt-in for the actual DND-aware bridge only.
Default is a read-only preflight (existing isolated backup status checks).
No service start/recreate, deployment, secret output, or generic env editing.
"""
import fcntl, hashlib, importlib.util, json, os, pathlib, re, stat, subprocess, sys, time
ROOT=pathlib.Path('/opt/phara')
STAGE=ROOT/'.release.dndbridge'
PLAN=ROOT/'.dnd-activation-review'/'approved.json'
BRIDGE='a4313ce1efc8db8183962b00b9167ea1714288ef22536284f0edc28521fc4cd4'
HEX=re.compile('[a-f0-9]{64}'); IMAGE=re.compile('sha256:[a-f0-9]{64}')
SCHEMA={'workspace':74,'messenger':13}
FLAG='PHARA_PRESENCE_DND_ENABLED'
STACKS={'workspace':'555034d65e9eb5ec2e052587cf169bb7c7065558eedbea3faca91ab7eee275c2','messenger':'b447c0ca389db009ff6a93541dcda8ae2c0aeece02af792a5d39dbd5e82f2f29'}
PINS={
 'deploy/presence-private-managed-adapter.py':'e45c4a321d3f30cb3431ac7b56c6a09d5b3858baafcc9f300416fb8eee57e18b',
 'deploy/presence-private-managed-transition.py':'982c933bbcd9b83399b435b1342066e2b71eff0fa8d890a93c6fc69e571b9c4b',
 'deploy/presence-private-managed-contract.py':'a9bdc7baaf711ac5630690cbb03a5e95b93d846904e11c6ac90759babf9b3fd6',
 'deploy/voice-regular-managed-executor.py':'b97b6fe67cb519973d0ee79043240fba4535ea414579c1647900dd6e795780da',
 'deploy/voice-regular-managed-contract.py':'1aff569ca1b06155e7c2258045bce571758c3746cf4a24bc390429ca3461832e',
 'deploy/release-schema-gate.py':'9d4fdaa8f08c7c74e195869861da47d0c6037daac80a07bc270e9dba4d75e370',
 'deploy/workspace-postgres-topology.py':'d3fdb8a801956cfeaf875d70dd4c8be101ff8424caaf1962223bfc52238993ed',
 'deploy/verify-deploy-images.py':'d208b3948ad26cad411aa0ad6f7e63196f164197814e9a83b20da7ed73b01e24',
 'deploy/schema-maintenance-runner.py':'2534bfc4ece189986263578344dcb0a51c30462b509842414d943f471cb997bf',
 'deploy/schema-backup-receipt.py':'f075bb7d6a867146293646635fb9d86e628c4abcbaf033b228e26ab56a09c92f',
 'deploy/messenger-vps.sh':'82fca41da085d43eae6d17467c58a340a11c14318f676c9cde9c99100b881d83',
 'deploy/voice-pilot-guard.sh':'b312119987ad05285e3c2cbfc6d66c6a3ca96b556e6122627f1e5515c8f46cd0',
 'deploy/vps.sh':'2e78facb1a52ad828478f820b056e674d5b73c352395efd204e876c884c449e1',
 'compose.yaml':'61f5d789692a19e34095051ca8bba8364d4f3a4b4a597c965140583cec554d94',
 'compose.messenger.yaml':'6b333162dd723fc2822864d28e6e0932058fbb512725c9781ab71b7cdeeebda2',
 'compose.voice-regular-direct.yaml':'e283e9284121b6b22aea119b05f82986e93be85512f8430e905ed27cc5cb6bc1',
 'compose.presence-private.review.yaml':'1376046140e16b235b756edbac10c3ca014fae87d8369f7a7f63b1cc8afc1185',
}
# Raw signed Git source and exact topology-transformed live map are distinct.
RAW_COMPOSE_PINS={
 'compose.yaml':'675a17e89a7d7b34dd4a594795800665ea55ee0e92b0448acaf682f3edccdf73',
 'compose.messenger.yaml':'8f656af54bb226f0fe348a6355c4dc7fad091c0ccf9788aff9b2cf6bf365789d',
}
SOURCE_MAP_PATHS=('compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','compose.presence-private.review.yaml','deploy/presence-private-managed-contract.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/release-schema-gate.py','deploy/vps.sh','deploy/messenger-vps.sh','deploy/voice-pilot-guard.sh','deploy/presence-private-managed-adapter.py')
SOURCE_MAP_SHA='f8132893c95c9eee7750aaf99e407a0f121a530b21afce25ca7079837a3ad495'
RAW_SOURCE_MAP_SHA='9fc13053bd519106d3e8b79375e4d818e81b73df83fb0f2f2cf238e833c0172f'
INSTALLED_BACKUP_PINS={
 'deploy/workspace-local-backup.compose.yaml':'6258b29aa08daf24826e17f70a12056e20867e38be3a5a959b64a46ba378c64a',
 'deploy/messenger-backup.compose.yaml':'6089fbe0c84cc759aa93a5bbf571413b392b2cd9c3d4d71b904a6bd10071b5c9',
 'deploy/workspace-backup-common.py':'e71d71cb71100e9990dcede8bab5f1bd8096b5cbcf1a0198882e5f56c0452072',
 'deploy/messenger-backup-common.py':'e71d71cb71100e9990dcede8bab5f1bd8096b5cbcf1a0198882e5f56c0452072',
 'deploy/workspace-backup-storage.py':'9c6d47400743a121634a88591aacf90c2a6c33e41bfedf46ecf6d05a88fb3840',
 'deploy/messenger-backup.py':'9c6d47400743a121634a88591aacf90c2a6c33e41bfedf46ecf6d05a88fb3840',
 'deploy/workspace-local-backup.py':'fbb4f7589652630285f4cab97c81a58e44edad13bfbdc93e0a8b460893c2b4c1',
}
LATER=('.messenger.env','.voice-regular-managed/regular-direct.env','.presence-private-managed/presence.env')
OPTIONAL={'app':('PHARA_QUIET_VIRGIN_OWNER_ENABLED','PHARA_WORKSPACE_ALERTS_ENABLED','PHARA_QUIET_FENCE_DELIVERY_ENABLED','PHARA_MENTION_OWNER_ENABLED','PHARA_WORKSPACE_QUIET_CONTROL_ENABLED','PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED',FLAG), 'messenger':('PHARA_QUIET_VIRGIN_WRITER_ENABLED','PHARA_QUIET_FENCE_WRITER_ENABLED','PHARA_MESSENGER_MENTION_RUNTIME_ENABLED','PHARA_CHANNEL_MENTIONS_ENABLED',FLAG)}
class Refused(ValueError): pass
def need(ok):
    if not ok: raise Refused('DND activation refused')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def canon(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def strict(raw):
    def pairs(xs):
        d={}
        for k,v in xs:need(k not in d);d[k]=v
        return d
    x=json.loads(raw,object_pairs_hook=pairs);need(type(x) is dict and canon(x)==raw);return x
def same(a,b):return (a.st_dev,a.st_ino,a.st_size,a.st_uid,a.st_gid,a.st_mode,a.st_mtime_ns,a.st_ctime_ns)==(b.st_dev,b.st_ino,b.st_size,b.st_uid,b.st_gid,b.st_mode,b.st_mtime_ns,b.st_ctime_ns)
def directory(p,mode=None):
    s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==os.geteuid() and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode));return s
def stable_file(p,mode=None,limit=65536):
    s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and s.st_nlink==1 and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode) and 0<s.st_size<=limit)
    f=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
    try:
        need(same(s,os.fstat(f)));raw=os.read(f,limit+1);need(len(raw)==s.st_size and same(s,os.fstat(f)) and same(s,p.lstat()));return s,raw
    finally:os.close(f)
def lock():
    p=ROOT/'.deploy.lock';s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and s.st_size==0)
    fd=os.open(p,os.O_RDWR|os.O_NOFOLLOW)
    try:
        need(same(s,os.fstat(fd)));fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB);need(same(s,p.lstat()))
        if fd!=9:os.dup2(fd,9,inheritable=True);os.close(fd);fd=9
        else:os.set_inheritable(9,True)
        return s
    except BaseException:os.close(fd);raise

def plan(raw,approved,now):
    need(HEX.fullmatch(approved) and sha(raw)==approved);p=strict(raw)
    need(set(p)=={'format','intent','bridge','target','createdAt','artifactReceiptSHA256','artifact','envSHA256','markerSHA256','backupImages','backupStatusSHA256'} and p['format']==1 and p['intent']=='enable-ordinary-workspace-dnd' and p['bridge']==BRIDGE and HEX.fullmatch(p['target']) and p['target']!=BRIDGE and type(p['createdAt']) is int and now-900<=p['createdAt']<=now+5)
    need(all(HEX.fullmatch(p[k]) for k in ('artifactReceiptSHA256','envSHA256')))
    need(set(p['artifact'])=={'run','buildAttempt','id','sha256'} and all(type(p['artifact'][k]) is int and p['artifact'][k]>0 for k in ('run','buildAttempt','id')) and HEX.fullmatch(p['artifact']['sha256']))
    need(set(p['markerSHA256'])=={'presence','voice'} and all(HEX.fullmatch(v) for v in p['markerSHA256'].values()))
    need(set(p['backupImages'])==set(p['backupStatusSHA256'])==set(SCHEMA))
    for kind in SCHEMA:
        b=p['backupImages'][kind];need(set(b)=={'tag','image'} and re.fullmatch('phara-backup:[a-f0-9]{64}',b['tag']) and IMAGE.fullmatch(b['image']) and HEX.fullmatch(p['backupStatusSHA256'][kind]))
    return p

def plan_workspace_env_optin(base_raw,later_raw):
    """Pure nonlogging plan: exactly one canonical literal key, no file writes."""
    pattern=re.compile(rb"^[ \t]*(?:export[ \t]+)?PHARA_PRESENCE_DND_ENABLED(?=[ \t:=]|$)")
    assignment=re.compile(rb"^[ \t]*(?:export[ \t]+)?[A-Za-z_][A-Za-z0-9_]*[ \t]*[:=][ \t]*(.*)$")
    def lines(raw):
        need(type(raw) is bytes and 0<len(raw)<=65536 and all(v>=32 or v in (9,10) for v in raw))
        try:raw.decode("utf-8")
        except UnicodeError:raise Refused("DND-only activation env refused") from None
        result=raw.splitlines(keepends=True)
        for line in result:
            physical=line.rstrip(b"\n");trimmed=physical.strip(b" \t")
            if not trimmed or trimmed.startswith(b"#"):continue
            match=assignment.fullmatch(physical);need(match is not None)
            v=match[1]
            # Do not interpret multiline/continued values or edit another
            # setting that incorporates this feature key by interpolation.
            if v.startswith((b"'",b'"')):
                q=v[:1];quoted=re.escape(q)+rb"(?:\\.|[^"+re.escape(q)+rb"\\])*"+re.escape(q)+rb"(?:[ \t]+#.*)?[ \t]*"
                need(re.fullmatch(quoted,v) is not None)
            else:need(not v.rstrip(b" \t").endswith(b"\\"))
            need(pattern.match(physical) or b"PHARA_PRESENCE_DND_ENABLED" not in physical)
        return result
    def matches(raw):
        return [i for i,line in enumerate(lines(raw)) if pattern.match(line.rstrip(b"\n"))]
    for raw in later_raw:need(not matches(raw))
    raw_lines=lines(base_raw);found=matches(base_raw);need(len(found)<=1)
    if found:
        i=found[0];line=raw_lines[i]
        newline=b"\n" if line.endswith(b"\n") else b""
        need(line.rstrip(b"\n") in (b"PHARA_PRESENCE_DND_ENABLED=0",b"PHARA_PRESENCE_DND_ENABLED=1"))
        raw_lines[i]=b"PHARA_PRESENCE_DND_ENABLED=1"+newline
        return b"".join(raw_lines)
    return base_raw+(b"" if base_raw.endswith(b"\n") else b"\n")+b"PHARA_PRESENCE_DND_ENABLED=1\n"

def atomic_optin(path,original,raw,replacement):
    # The only mutable production file is the fixed ordinary .env. Caller holds
    # exact FD9 and has rechecked all live and receipt predicates immediately.
    need(replacement!=raw);parent=path.parent;tmp=parent/('.dnd-env-write-'+os.urandom(16).hex());fd=os.open(tmp,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW,0o600)
    try:
        s=os.fstat(fd);need(s.st_uid==original.st_uid)
        if s.st_gid!=original.st_gid:os.fchown(fd,-1,original.st_gid)
        os.fchmod(fd,stat.S_IMODE(original.st_mode))
        with os.fdopen(fd,'wb',closefd=False) as out:out.write(replacement);out.flush();os.fsync(fd)
        current,again=stable_file(path,0o600);need(same(original,current) and raw==again)
        staged,staged_raw=stable_file(tmp,0o600);need(same(staged,os.fstat(fd)) and staged_raw==replacement)
        os.replace(tmp,path)
        d=os.open(parent,os.O_DIRECTORY|os.O_NOFOLLOW|os.O_RDONLY)
        try:os.fsync(d)
        finally:os.close(d)
        after,actual=stable_file(path,0o600);need(actual==replacement and after.st_uid==original.st_uid and after.st_gid==original.st_gid and after.st_mode==original.st_mode)
    finally:
        # Never unlink a different file that replaced our exclusive name.
        original_temp=os.fstat(fd);os.close(fd)
        if os.path.lexists(tmp):
            current_temp=tmp.lstat()
            if stat.S_ISREG(current_temp.st_mode) and (original_temp.st_dev,original_temp.st_ino)==(current_temp.st_dev,current_temp.st_ino):tmp.unlink()

def run_fixed(args,timeout=240):
    env={'PATH':'/usr/bin:/bin','HOME':str(pathlib.Path.home()),'LANG':'C','DOCKER_HOST':'unix:///var/run/docker.sock'}
    r=subprocess.run(args,cwd=ROOT,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout,pass_fds=(9,));need(r.returncode==0 and len(r.stdout)<=65536);return r.stdout

def exact_source_maps():
    transformed={n:PINS[n] for n in SOURCE_MAP_PATHS};raw={**transformed,**RAW_COMPOSE_PINS}
    need(sha(canon(transformed))==SOURCE_MAP_SHA and sha(canon(raw))==RAW_SOURCE_MAP_SHA)
    return raw,transformed

def verify_topology_pair(raw,transformed,render):
    names=tuple(RAW_COMPOSE_PINS);need(set(raw)==set(transformed)==set(names))
    need(all(sha(raw[n])==RAW_COMPOSE_PINS[n] and sha(transformed[n])==PINS[n] for n in names))
    actual=render(*(raw[n] for n in names));need(type(actual) is tuple and len(actual)==len(names) and all(actual[i]==transformed[n] for i,n in enumerate(names)))

def marker_guard(p):
    for name in ('.schema-maintenance.transition','.schema-maintenance.recovery','.presence-private.transition','.presence-private.rollback','.voice-regular.transition','.voice-regular.rollback','.voice-pilot.enabled','.voice-pilot.transition','.voice-pilot.rollback','.messenger.transition','.archive-delta-transition'):
        need(not os.path.lexists(ROOT/name))
    need(not any(ROOT.glob('.release-delta.*')) and not any(re.fullmatch(r'\.release\.[a-f0-9]{32}',x.name) for x in ROOT.glob('.release.*')))
    for k,n in (('presence','.presence-private.enabled'),('voice','.voice-regular.enabled')):
        _,raw=stable_file(ROOT/n,0o600);need(sha(raw)==p['markerSHA256'][k]);r=strict(raw);need(r['release']==BRIDGE and r['schema']==SCHEMA)
        if k=='presence':need(r['sources']==exact_source_maps()[1])
    need(stable_file(ROOT/'.messenger.release')[1]==('phara:'+BRIDGE+'\n').encode())

def artifact_matches(receipt,approved):
    # Official format-2 receipt stores canonical decimal strings; the reviewed
    # intent stores exact positive JSON integers. No other representation is
    # accepted, and conversion cannot widen the authorized artifact identity.
    fields=('run','buildAttempt','id')
    if type(receipt) is not dict or type(approved) is not dict:return False
    if set(receipt)!=set(approved) or set(receipt)!=set(fields)|{'sha256'}:return False
    if type(receipt['sha256']) is not str or type(approved['sha256']) is not str or not HEX.fullmatch(receipt['sha256']) or receipt['sha256']!=approved['sha256']:return False
    return all(type(receipt[k]) is str and type(approved[k]) is int and approved[k]>0 and receipt[k]==str(approved[k]) for k in fields)

def source_guard(p):
    directory(STAGE,0o700);directory(STAGE/'deploy')
    for n,h in PINS.items():need(sha(stable_file(STAGE/n,limit=2*1024*1024)[1])==h)
    # Verify all 12 actual transformed source map paths on installed host,
    # plus exact selector source. Keep raw signed Compose bytes separately;
    # deterministically render, never mutate stage or installed Compose here.
    exact_source_maps();raw_dir=STAGE/'raw-signed-compose';directory(raw_dir,0o700)
    raw={n:stable_file(raw_dir/n)[1] for n in RAW_COMPOSE_PINS};transformed={n:stable_file(STAGE/n)[1] for n in RAW_COMPOSE_PINS}
    topology=STAGE/'deploy/workspace-postgres-topology.py';spec=importlib.util.spec_from_file_location('dnd_exact_bridge_topology',topology);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);verify_topology_pair(raw,transformed,m.render)
    for n in SOURCE_MAP_PATHS+('deploy/workspace-postgres-topology.py',):
        need(sha(stable_file(ROOT/n,limit=2*1024*1024)[1])==PINS[n])
    for n,h in INSTALLED_BACKUP_PINS.items():need(sha(stable_file(ROOT/n,limit=2*1024*1024)[1])==h)
    # The backup container runs UID10001. Do not mount an owner-only adapter.
    need(stat.S_IMODE(stable_file(STAGE/'deploy/schema-backup-receipt.py')[0].st_mode)==0o644)
    raw=stable_file(STAGE/'phara-deploy-identities.json',limit=262144)[1];need(sha(raw)==p['artifactReceiptSHA256'] and raw.endswith(b'\n'));r=strict(raw[:-1]);need(r['sourceSha']==BRIDGE and artifact_matches(r['artifact'],p['artifact']))
    # Existing verifier rechecks both archive bytes and present exact tags;
    # the operator must separately retain them (not the ephemeral stage) for reimport.
    out=run_fixed(['/usr/bin/python3','-B','-I',str(STAGE/'deploy/presence-private-managed-adapter.py'),'verify-current',str(STAGE),BRIDGE,'https://phara.friendlyfire.games',p['artifactReceiptSHA256']],300)
    need(out==b'Exact already committed Presence/Voice release verified\n')

def current_backup_and_flags(p):
    path=STAGE/'deploy/schema-maintenance-runner.py';spec=importlib.util.spec_from_file_location('dnd_exact_bridge_runner',path);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);m.select_workspace(STAGE);m.verify_ledger(SCHEMA)
    q=b"SELECT current_database()='phara' AND current_user='phara' AND session_user=current_user AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_choices WHERE mode NOT IN ('available','away'));"
    need(m.db_query('workspace',q)=='t')
    for side,flags in OPTIONAL.items():
        cid=m.cid(side);names=set(flags)|({'PHARA_PRESENCE_ENABLED'} if side=='app' else set())
        cond=' '.join('(eq (index (split . "=") 0) "'+k+'")' for k in sorted(names));fmt='{{range .Config.Env}}{{if or '+cond+'}}{{println .}}{{end}}{{end}}'
        raw=m.docker('container','inspect','--format',fmt,cid).decode('ascii');values={}
        for line in raw.splitlines():
            if not line:continue
            k,sep,v=line.partition('=');need(sep=='=' and k in names and k not in values);values[k]=v
        need(all(values.get(k,'0') in ('0','false') for k in flags));need(side!='app' or values.get('PHARA_PRESENCE_ENABLED')=='1')
    for kind in SCHEMA:
        r=m.status_receipt(STAGE,BRIDGE,kind,STACKS[kind],p['backupImages'][kind]);need(r['schema']==SCHEMA[kind] and r['helperStackSHA256']==STACKS[kind] and sha(canon(r))==p['backupStatusSHA256'][kind])

def execute(approved,apply=False):
    need(sys.platform=='linux' and os.geteuid()>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT);directory(ROOT);need(os.access(ROOT,os.W_OK|os.X_OK));directory(PLAN.parent,0o700)
    os.umask(0o077);l=lock()
    try:
        plan_raw=stable_file(PLAN,0o400,32768)[1];p=plan(plan_raw,approved,int(time.time()));marker_guard(p)
        original,raw=stable_file(ROOT/'.env',0o600);need(sha(raw)==p['envSHA256']);later=[stable_file(ROOT/n)[1] for n in LATER];replacement=plan_workspace_env_optin(raw,later);need(replacement!=raw)
        source_guard(p);current_backup_and_flags(p)
        # Recheck plan expiry/raw, current marker and all protected dotenv bytes
        # after potentially slow backup checks, under original exact lock.
        need(plan_raw==stable_file(PLAN,0o400,32768)[1]);plan(plan_raw,approved,int(time.time()));marker_guard(p);need(same(l,(ROOT/'.deploy.lock').lstat()) and same(l,os.fstat(9)))
        need(later==[stable_file(ROOT/n)[1] for n in LATER]);again,raw2=stable_file(ROOT/'.env',0o600);need(same(original,again) and raw==raw2)
        if apply:atomic_optin(ROOT/'.env',original,raw,replacement)
    finally:os.close(9)

if __name__=='__main__':
    try:
        need(len(sys.argv) in (2,3) and (len(sys.argv)==2 or sys.argv[1]=='--apply'));execute(sys.argv[-1],len(sys.argv)==3);print('true')
    except Exception:
        # No raw exception, plan digest, env bytes, command output or paths.
        print('false');sys.exit(1)
