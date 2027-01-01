"""Pinned quiescent local capture/status adapter. No CLI, restore or runtime path.

Uses the existing reviewed helper images and backup receipt adapter. The only
Compose service ever dispatched is workspace-backup OR messenger-local-backup;
no ordinary messenger_compose_setup, feature toggle, runtime service, shell,
network/role mutation, key read, or recovery point deletion. A real production
combined journal is required and the inactive top-level driver still refuses.
"""
import datetime,hashlib,json,os,pathlib,re,stat,time
ROOT=pathlib.Path('/opt/phara')
HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
SCHEMAS={'old':{'workspace':72,'messenger':11},'target':{'workspace':73,'messenger':13}}
OVERLAYS={'workspace':('paired-73-13-workspace-backup-only.compose.yaml','263b697f289d63e8c419c067e0d448f88d182f67902479e58929a6d5c9418716'),'messenger':('paired-73-13-messenger-backup-only.compose.yaml','028c613af9b3ed1cf2802ff99c1919ce9a172f37d113dffeaa2ca2e87329c47d')}
BASE={'workspace':('deploy/workspace-local-backup.compose.yaml','6258b29aa08daf24826e17f70a12056e20867e38be3a5a959b64a46ba378c64a'),'messenger':('deploy/messenger-backup.compose.yaml','6089fbe0c84cc759aa93a5bbf571413b392b2cd9c3d4d71b904a6bd10071b5c9')}
class Refused(ValueError):pass
def need(ok,msg):
    if not ok:raise Refused(msg)
def valid(v,p=HEX):return type(v) is str and p.fullmatch(v) is not None
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(pairs):
    out={}
    for k,v in pairs:need(k not in out,'duplicate-json');out[k]=v
    return out

def expected_directory(approval,which,kind):
    need(valid(approval) and which in SCHEMAS and kind in SCHEMAS[which],'cipher-store-selection')
    return ROOT/'.schema-maintenance'/('paired-'+approval)/(which+'-'+kind)

def commands(stage,approval,which,kind,release,backup,stack):
    """Fixed backup-only argv; never accepts a service or arbitrary path."""
    need(type(stage) is str and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',stage) and valid(release) and valid(stack),'backup-source-binding')
    path=expected_directory(approval,which,kind);need(type(backup) is dict and set(backup)=={'tag','image'} and backup['tag']=='phara-backup:'+release and valid(backup['image'],IMAGE),'backup-image-pin')
    overlay=stage+'/deploy/schema-guards/'+OVERLAYS[kind][0];adapter=stage+'/deploy/schema-backup-receipt.py'
    if kind=='workspace':
        base=('compose','--project-name','phara-workspace-backup','--project-directory',str(ROOT),'--env-file','.env','--file',BASE[kind][0]);service='workspace-backup';image_env='PHARA_BACKUP_IMAGE'
    else:
        # Never call messenger_compose_setup: it is an ordinary runtime guard.
        # The independent fixed backup service has no runtime feature action.
        base=('compose','--project-name','phara','--project-directory',str(ROOT),'--env-file','.env','--env-file','.messenger.env','--file','compose.yaml','--file','compose.messenger.yaml','--file',BASE[kind][0]);service='messenger-local-backup';image_env='PHARA_MESSENGER_BACKUP_IMAGE'
    fixed=base+('--file',overlay,'run','--rm','--no-deps','--pull','never','-T')
    env={image_env:backup['tag'],'PHARA_PAIRED_BACKUP_STORE':str(path)}
    return {'env':env,'capture':fixed+(service,'create'),'status':fixed+('--entrypoint','python3','-v',adapter+':/opt/phara/schema-backup-receipt.py:ro',service,'-I','/opt/phara/schema-backup-receipt.py',kind,'status',stack),
            'empty':('run','--rm','--pull','never','--network','none','--read-only','--memory','64m','--memory-swap','64m','--pids-limit','32','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--mount','type=bind,source='+str(path)+',target=/cipher,readonly','--entrypoint','/bin/sh',backup['tag'],'-ec','entries=$(ls -A /cipher) && test -z "$entries"')}

def receipt(raw,kind,which,stack,scope,point,barrier,now):
    need(type(raw) is bytes and 0<len(raw)<=4096 and raw.endswith(b'\n'),'receipt-output');r=json.loads(raw,object_pairs_hook=unique)
    need(raw==canonical(r)+b'\n' and set(r)=={'format','service','point','schema','postgresMajor','ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256'},'receipt-shape')
    need(type(r['format']) is int and r['format']==1 and r['service']==kind and r['point']==point and valid(point,POINT) and type(r['schema']) is int and r['schema']==SCHEMAS[which][kind] and type(r['postgresMajor']) is int and r['postgresMajor']==17 and r['helperStackSHA256']==stack and r['scopeSHA256']==scope and all(valid(r[k]) for k in ('ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256')),'receipt-binding')
    stamp=int(datetime.datetime.strptime(point.split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=datetime.timezone.utc).timestamp());need(barrier<=stamp<=now,'receipt-after-barrier');return r

class QuiescentCapture:
    """Actual bounded host adapter; called only by future reviewed driver.
    Existing LivePreflight/CombinedJournal prove the real lock and phase. A
    separate authenticated image receipt approval binds exact old/target image
    IDs. No standalone entrypoint accepts synthetic caller evidence in prod.
    """
    def __init__(self,preflight,journal):self.host=preflight;self.journal=journal
    def phase(self,r,which):
        self.journal.exact(r);need(which in SCHEMAS and r['phase']==('writers-stopped' if which=='old' else 'target-schema-verified') and (r['sqlStarted'] is (which=='target')) and (r['targetVerified'] is (which=='target')),'backup-journal-phase')
        schemas=SCHEMAS[which];e=self.host.stopped_evidence(r,'oldChecks' if which=='old' else 'targetChecks',schemas)
        need(e['barrier'] is True,'backup-writer-barrier');return e
    def fixed_file(self,p,owner_mode=None):
        s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_nlink==1 and s.st_uid==os.geteuid() and not s.st_mode&0o022 and (owner_mode is None or stat.S_IMODE(s.st_mode)==owner_mode) and 0<s.st_size<=1024*1024,'backup-file-identity');return s
    def directory(self,path):
        for p in (ROOT/'.schema-maintenance',path.parent):
            s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o700,'backup-owned-parent')
        s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISDIR(s.st_mode) and s.st_uid==10001 and s.st_gid==10001 and stat.S_IMODE(s.st_mode)==0o700,'backup-cipher-directory')
        return (s.st_dev,s.st_ino)
    def check_inputs(self,r,which,kind,backup):
        h=self.host;h.host.lock();self.phase(r,which);h.verify_pins();stack=h.verify_backup_helpers(which)[kind]
        # Identity only for private credential files: helper/Compose read their
        # values internally and validate; this adapter never opens them.
        for name in ('.env','.backup.recipients'):
            self.fixed_file(ROOT/name)
        if kind=='workspace':self.fixed_file(ROOT/'.workspace-backup.auth.env',0o600)
        else:
            self.fixed_file(ROOT/'.messenger.env',0o600);self.fixed_file(ROOT/'.messenger-backup.auth.env',0o600);self.fixed_file(ROOT/'.messenger-backup.env',0o600)
            # Exact local backend selector only. Refuse rather than read or use
            # an external/S3 credentials file. No content is ever printed.
            p=ROOT/'.messenger-backup.env';need(p.stat().st_size in (len(b'PHARA_MESSENGER_BACKUP_BACKEND=local'),len(b'PHARA_MESSENGER_BACKUP_BACKEND=local\n')),'local-backend-required');raw=h.read_source(p)
            need(raw in (b'PHARA_MESSENGER_BACKUP_BACKEND=local',b'PHARA_MESSENGER_BACKUP_BACKEND=local\n'),'local-backend-required')
        name,pin=BASE[kind];need(sha(h.read_source(ROOT/name))==pin,'installed-backup-compose-drift')
        name,pin=OVERLAYS[kind];need(sha(h.read_source(h.stage/'deploy/schema-guards'/name))==pin,'staged-backup-overlay-drift')
        ap='deploy/schema-backup-receipt.py';need(sha(h.read_source(h.stage/ap))==h.manifest['files'][ap],'receipt-adapter-source')
        release=r['approved']['plan']['oldRelease' if which=='old' else 'targetRelease'];h.runner.image_pin(backup['tag'],backup['image'])
        need(h.runner.view('image',backup['tag'],'(index .Config.Labels "org.opencontainers.image.revision")')==release and h.runner.view('image',backup['tag'],'.Config.User')=='10001:10001','backup-image-revision-user')
        mem=re.search(r'^MemAvailable:\s+(\d+) kB$',pathlib.Path('/proc/meminfo').read_text(encoding='ascii'),re.M);need(mem is not None and int(mem.group(1))>=786432,'backup-memory-headroom')
        path=expected_directory(r['approvalSHA256'],which,kind);inode=self.directory(path)
        return stack,path,inode,commands(str(h.stage),r['approvalSHA256'],which,kind,release,backup,stack)
    def capture_pair(self,r,which,images,approval_sha):
        self.phase(r,which);need(type(images) is dict and set(images)==set(SCHEMAS[which]) and valid(approval_sha) and approval_sha==sha(canonical({'combinedApprovalSHA256':r['approvalSHA256'],'which':which,'backupImages':images})),'explicit-backup-images-approval')
        h=self.host;barrier=int(r['barrierAt'] if which=='old' else r['targetAt']);scope=r['approved']['plan']['scopeSHA256'];out={};stores={}
        # Both separate directories must be ready before starting either point.
        ready={k:self.check_inputs(r,which,k,images[k]) for k in ('workspace','messenger')}
        for k in ('workspace','messenger'):
            stack,path,inode,plan=ready[k];h.runner.docker(*plan['empty'],timeout=30)
        for k in ('workspace','messenger'):
            stack,path,inode,plan=ready[k];self.phase(r,which);need(self.directory(path)==inode,'cipher-store-drift')
            raw=h.runner.docker(*plan['capture'],env=plan['env'],timeout=600)
            need(type(raw) is bytes and raw.endswith(b'\n') and len(raw)<=64,'capture-point-output');point=raw[:-1].decode('ascii');need(valid(point,POINT),'capture-point')
            self.phase(r,which);need(self.directory(path)==inode,'cipher-store-drift')
            raw=h.runner.docker(*plan['status'],env=plan['env'],timeout=240);out[k]=receipt(raw,k,which,stack,scope,point,barrier,int(time.time()))
            stores[k]={'device':inode[0],'inode':inode[1],'point':point};self.phase(r,which)
        stamps=[datetime.datetime.strptime(out[k]['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=datetime.timezone.utc).timestamp() for k in out];need(max(stamps)-min(stamps)<=1800,'pair-capture-window')
        # Independent actual isolated restore receipt still required. Never
        # set isolatedRestoreVerified here or run restore against live DBs.
        return {'which':which,'combinedApprovalSHA256':r['approvalSHA256'],'backupImages':images,'status':out,'cipherStores':stores,'captureWindow':{'start':int(min(stamps)),'end':int(max(stamps))}}


def restore_store_binding(approval,which,kind,project):
    """Only a source bind description for existing independent restore path.
    Does not create/connect any database or invoke restore.
    """
    need(which in SCHEMAS and kind in SCHEMAS[which] and type(project) is str and re.fullmatch('phara-'+kind+'-restore-[a-z0-9]{6,32}',project),'isolated-restore-project')
    return {'path':str(expected_directory(approval,which,kind)),'readOnly':True,'project':project,'overlay':OVERLAYS[kind][0]}
