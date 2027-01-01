"""Bounded inactive combined-maintenance adapter; no CLI or auto-deploy hook.

Uses the existing verified old Host read-only controller and exact source
catalogue queries. Provides a secure FD9 journal and fixed command plans for a
future reviewed driver. No unreviewed backup/ingress/controller promotion or
runtime activation is silently supplied here.
"""
import fcntl, hashlib, importlib.util, json, os, pathlib, re, secrets, stat, sys, time
ROOT=pathlib.Path('/opt/phara')
JOURNAL='.schema-maintenance.transition'
PRESENCE='.presence-private.enabled';VOICE='.voice-regular.enabled'
PT='.presence-private.transition';VT='.voice-regular.transition'
BLOCKERS=('.schema-maintenance.recovery','.presence-private.rollback','.voice-regular.rollback','.voice-pilot.enabled','.voice-pilot.transition','.voice-pilot.rollback','.messenger.transition')
OLD={'workspace':72,'messenger':11};TARGET={'workspace':74,'messenger':13}
HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}')
SERVICES=('app','messenger','platform','postgres','messenger-postgres','caddy','livekit')
DURABLE=('postgres','messenger-postgres','caddy','livekit')
WRITERS=('caddy','messenger','livekit','app','platform')
VOICE_ANCHORS=('app','platform','postgres','messenger-postgres','caddy')
OWNER_FLAGS=('PHARA_PRESENCE_ENABLED','PHARA_PRESENCE_PRIVATE_ENABLED','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED','PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED','PHARA_VISUAL_BOARD_READ_ENABLED','PHARA_VISUAL_BOARD_COMMENTS_ENABLED','PHARA_VISUAL_BOARD_LIVE_ENABLED')
MESSENGER_FLAGS=('PHARA_PRESENCE_DIRECT_ENABLED','PHARA_PRESENCE_MEMBERS_ENABLED','PHARA_MESSENGER_CHANNEL_INFO_ENABLED','PHARA_VOICE_ENABLED','PHARA_VOICE_CANARY_REQUESTED','PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED','PHARA_VOICE_REGULAR_DIRECT_REQUESTED')
class Refused(ValueError):pass
def need(ok,reason):
    if not ok:raise Refused(reason)
def valid(v,p=HEX):return type(v) is str and p.fullmatch(v) is not None
def canonical(r):return json.dumps(r,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(pairs):
    r={}
    for k,v in pairs:need(k not in r,'duplicate-json');r[k]=v
    return r
def strict(raw):
    need(type(raw) is bytes and 0<len(raw)<=262144,'marker-size');r=json.loads(raw,object_pairs_hook=unique);need(type(r) is dict and canonical(r)==raw,'canonical-marker');return r

def load(path,name):
    spec=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m);return m

def anchor_receipt(a,network):
    need(set(a)==set(SERVICES) and all(valid(a[k]['id']) and valid(a[k]['image'],IMAGE) for k in SERVICES),'anchor-shape')
    need(len({a[k]['id'] for k in SERVICES})==len(SERVICES),'anchor-identity')
    need(valid(network['id']) and network['internal'] is True and network['members']==sorted([a['app']['id'],a['messenger']['id']]),'private-network-boundary')
    return sha(canonical({'durable':{k:a[k] for k in DURABLE},'network':{k:v for k,v in network.items() if k!='members'}}))

def check_target_markers(old,oldvoice,new,voice,plan,source_hashes,transition,baseline_messenger):
    """New exact 74/13 syntax and continuity; do not pretend old marker schema.
    Caller must independently prove actual target health and promoted controller.
    """
    o=strict(old);ov=strict(oldvoice);n=strict(new);v=strict(voice)
    need(set(o)==set(n)=={'kind','version','release','image','schema','scope','incarnation','network','envSHA','sources','anchors','voiceSHA'} and n['kind']=='scoped-presence' and n['version']==1 and o['schema']==OLD and n['schema']==TARGET,'target-marker-schema')
    need(n['release']==plan['targetRelease'] and n['image']==plan['targetImage'] and n['sources']==source_hashes and set(n['sources'])==transition.SOURCE_PINS and all(valid(x) for x in n['sources'].values()),'target-marker-source')
    need(all(n[k]==o[k] for k in ('scope','incarnation','envSHA')) and all(n['network'][k]==o['network'][k] for k in ('id','name','internal','driver','ipv6','subnet','appIP')),'target-private-identity')
    need(anchor_receipt(n['anchors'],n['network'])==anchor_receipt(o['anchors'],o['network'])==plan['immutableAnchorsSHA256'],'target-durable-anchor')
    for k in SERVICES:transition.anchor_check(n['anchors'][k])
    for k in ('app','messenger','platform'):
        a,b=o['anchors'][k],n['anchors'][k]
        need(b['id']!=a['id'] and b['image']==n['image'] and all(a[x]==b[x] for x in ('mounts','networks','ports')),'target-runtime-topology')
    need(set(v)==set(ov)=={'release','image','schema','anchors','messenger','messengerMounts'} and v['release']==n['release'] and v['image']==n['image'] and v['schema']==TARGET and n['voiceSHA']==sha(voice),'target-voice-receipt')
    need(valid(baseline_messenger) and v['messenger']==baseline_messenger and baseline_messenger not in (ov['messenger'],o['anchors']['messenger']['id'],n['anchors']['messenger']['id']) and set(v['anchors'])==set(VOICE_ANCHORS) and all(v['anchors'][k]==n['anchors'][k] for k in VOICE_ANCHORS),'target-voice-anchor')
    transition.mount_check(v['messengerMounts']);need(transition.VOICE_MOUNT not in v['messengerMounts'] and sorted(v['messengerMounts']+[transition.VOICE_MOUNT])==n['anchors']['messenger']['mounts'],'target-voice-mount')
    return n,v

class SecureStore:
    """Production filesystem primitive; only an already verified inherited FD9.
    No arbitrary path operations, symlinks, root execution or lock replacement.
    """
    def __init__(self,lock_check):
        need(sys.platform=='linux' and os.geteuid()>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT,'host-boundary');self.lock_check=lock_check;self.owner=os.geteuid();self.lock()
    def lock(self):
        self.lock_check();s=(ROOT/'.deploy.lock').lstat();a=os.fstat(9)
        need(stat.S_ISREG(s.st_mode) and s.st_uid==self.owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600 and (s.st_dev,s.st_ino)==(a.st_dev,a.st_ino),'original-fd9')
        fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
    def path(self,name):
        need(name in (JOURNAL,PRESENCE,VOICE,PT,VT,'.messenger.enabled')+BLOCKERS or re.fullmatch(r'\.paired-maintenance-write-[a-f0-9]{32}',name),'marker-name');return ROOT/name
    def exists(self,name):return os.path.lexists(self.path(name))
    def read(self,name):
        self.lock();p=self.path(name);s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==self.owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600 and 0<s.st_size<=262144,'marker-file')
        fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
        try:
            a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'marker-race');raw=os.read(fd,s.st_size+1);need(len(raw)==s.st_size,'marker-read');return raw
        finally:os.close(fd)
    def verify_ready_for_drain(self,approval):
        # Do not open a real outage until the independently reviewed backup-only
        # capture/receipt adapter and target ordinary controller are available.
        self.lock();raise Refused('actual-ingress-and-sfu-rehearsal-required')
    def verify_promoted(self,r):
        # Production promotion is deliberately not in this review. A new
        # 74/13-aware installed ordinary controller must be separately pinned
        # and reviewed before any active marker can be converted or cleared.
        self.lock();need(r.get('controllerManifestSHA256')=='6f3c6443d35f0ae456e1b8644ad130c129c6d04fc5a33635f7d86470ae939f62','target-controller-promotion-required')
        expected=r['targetMarkers']['presence']['sources']
        need(set(expected)=={'compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','compose.presence-private.review.yaml','deploy/presence-private-managed-contract.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/release-schema-gate.py','deploy/vps.sh','deploy/messenger-vps.sh','deploy/voice-pilot-guard.sh','deploy/presence-private-managed-adapter.py'} and sha(canonical(expected))==r['approved']['targetSourceSHA256'],'promoted-source-projection')
        for name,pin in expected.items():
            p=ROOT/name;need(p.resolve(strict=True)==p,'promoted-source-path');s=p.lstat();need(stat.S_ISREG(s.st_mode) and s.st_uid==self.owner and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=1024*1024,'promoted-source-file')
            fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
            try:
                a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'promoted-source-race');raw=os.read(fd,s.st_size+1);need(len(raw)==s.st_size and sha(raw)==pin,'promoted-source-drift')
            finally:os.close(fd)
        # Source promotion is implemented, but actual ingress/SFU continuity
        # and final combined target runtime observation remain separate gates.
        raise Refused('actual-ingress-and-sfu-rehearsal-required')
    def sync(self):
        fd=os.open(ROOT,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
        try:os.fsync(fd)
        finally:os.close(fd)
    def create(self,name,raw):
        self.lock();need(type(raw) is bytes and 0<len(raw)<=262144,'marker-size');fd=os.open(self.path(name),os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
        try:
            os.fchmod(fd,0o600)
            with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(f.fileno())
        finally:os.close(fd)
        self.sync()
    def replace(self,name,expected,raw):
        self.lock();need(self.read(name)==expected,'marker-drift');tmp='.paired-maintenance-write-'+secrets.token_hex(16);self.create(tmp,raw)
        try:
            need(self.read(name)==expected,'marker-race');os.replace(self.path(tmp),self.path(name));self.sync()
        finally:
            if self.exists(tmp):self.path(tmp).unlink();self.sync()
    def remove(self,name,expected):
        self.lock();need(self.read(name)==expected,'marker-drift');self.path(name).unlink();self.sync()

class CombinedJournal:
    """Concrete atomic multi-marker commit by sticky common journal.
    Old enabled bytes remain until exact target conversion; partial updates are
    never interpreted as an ordinary enabled mode. No automatic retry method.
    """
    def __init__(self,store):self.s=store
    def active(self):
        self.s.lock();r=strict(self.s.read(JOURNAL));need(r['kind']=='paired-numbered-maintenance-v1','journal-kind');return r
    def begin(self,preflight,approval_sha):
        self.s.lock();need(not any(self.s.exists(k) for k in (JOURNAL,PT,VT)+BLOCKERS),'other-transition')
        need(type(preflight) is dict and set(preflight)=={'plan','oldPresence','oldVoice','oldMessengerEnabledSHA256','artifactSHA256','targetSourceSHA256','controllerSHA256','stage','ingressInterruption','voiceInterruption'} and preflight['ingressInterruption'] is True and preflight['voiceInterruption'] is True and valid(approval_sha) and sha(canonical(preflight))==approval_sha,'explicit-combined-approval')
        old=canonical(preflight['oldPresence']);voice=canonical(preflight['oldVoice']);need(self.s.read(PRESENCE)==old and self.s.read(VOICE)==voice and sha(self.s.read('.messenger.enabled'))==preflight['oldMessengerEnabledSHA256'],'enabled-marker-drift')
        need(all(valid(preflight[k]) for k in ('artifactSHA256','targetSourceSHA256','controllerSHA256')) and preflight['controllerSHA256']==CONTROLLER_SHA and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',preflight['stage']) and not re.fullmatch(r'/opt/phara/\.release\.[a-f0-9]{32}',preflight['stage']),'artifact-source-binding')
        need(self.s.verify_ready_for_drain(preflight) is True,'drain-driver-not-reviewed')
        plan=preflight['plan'];need(plan['oldRelease']==preflight['oldPresence']['release'] and preflight['oldPresence']['schema']==OLD and preflight['oldVoice']['schema']==OLD,'old-schema')
        r={'kind':'paired-numbered-maintenance-v1','phase':'approved-drain','approvalSHA256':approval_sha,'approved':preflight,'sqlStarted':False,'targetVerified':False,'prepoint':None,'postpoint':None,'targetMarkers':None}
        # Common marker must be durable first; component markers then prevent
        # old standalone controllers even if one of them ignores common state.
        self.s.create(JOURNAL,canonical(r));self.s.create(PT,self.component(r,'presence'));self.s.create(VT,self.component(r,'voice'));return r
    def component(self,r,name):return canonical({'kind':'paired-numbered-maintenance-v1','component':name,'approvalSHA256':r['approvalSHA256']})
    def exact(self,r):
        need(self.active()==r and sha(canonical(r['approved']))==r['approvalSHA256'] and self.s.read(PT)==self.component(r,'presence') and self.s.read(VT)==self.component(r,'voice'),'sticky-journal-drift')
    def update(self,r,phase,**fields):
        self.exact(r);new={**r,'phase':phase,**fields};self.s.replace(JOURNAL,canonical(r),canonical(new));return new
    def drain_commands(self,r,now):
        self.exact(r);need(r['phase']=='hold-verified' and type(r.get('holdIdentitySHA256')) is str and valid(r['holdIdentitySHA256']) and now<r['approved']['plan']['expiresAt'],'drain-phase')
        a=r['approved']['oldPresence']['anchors'];need(all(valid(a[k]['id']) for k in WRITERS),'writer-identity')
        return tuple(('/usr/bin/docker','container','stop','--time','15',a[k]['id']) for k in WRITERS)
    def writers_stopped(self,r,actual):
        self.exact(r);need(r['phase']=='hold-verified' and valid(r.get('holdIdentitySHA256')) and type(actual) is dict and set(actual)=={'stopped','oldCatalogue','barrier','immutableAnchorsSHA256','at'} and actual['barrier'] is True and actual['oldCatalogue'] is True and actual['immutableAnchorsSHA256']==r['approved']['plan']['immutableAnchorsSHA256'] and type(actual['at']) is int and actual['at']<r['approved']['plan']['expiresAt'],'quiescent-evidence')
        need(actual['stopped']=={k:r['approved']['oldPresence']['anchors'][k]['id'] for k in WRITERS},'writer-stop-identity')
        return self.update(r,'writers-stopped',barrierAt=actual['at'])
    def bind_prepoint(self,r,contract,manifest,status,restored,now,approval_sha,cleanup_verified,barrier_verified):
        self.exact(r);need(r['phase']=='writers-stopped' and now<r['approved']['plan']['expiresAt'] and cleanup_verified is True and barrier_verified is True,'prepoint-phase')
        p=contract.pair(manifest,'old',status,restored,r['approved']['plan']['scopeSHA256'],r['barrierAt'],now)
        need(valid(approval_sha) and approval_sha==sha(canonical({'combinedApprovalSHA256':r['approvalSHA256'],'pairSHA256':p[0],'restoreSHA256':p[1]})),'exact-prepoint-approval')
        return self.update(r,'prepoint-verified',prepoint={'pairSHA256':p[0],'restoreSHA256':p[1],'approvalSHA256':approval_sha})
    def migration_started(self,r,now,barrier_verified,old_verified):
        self.exact(r);need(r['phase']=='prepoint-verified' and not r['sqlStarted'] and now<r['approved']['plan']['expiresAt'] and barrier_verified is True and old_verified is True,'sql-start-phase')
        # Persist before returning command plan. Never automatically repeat SQL.
        return self.update(r,'migration-started',sqlStarted=True)
    def claim_workspace(self,r,stage,manifest):
        self.exact(r);need(r['phase']=='migration-started' and r['sqlStarted'],'workspace-dispatch-once')
        plan=migration_commands(stage,r['approved']['plan']['targetRelease'],r,manifest)
        n=self.update(r,'workspace-sql-dispatched');return n,{'env':plan['env'],'argv':plan['commands'][0]}
    def workspace_verified(self,r,actual):
        self.exact(r);need(r['phase']=='workspace-sql-dispatched' and actual=={'schema':{'workspace':74,'messenger':11},'exactCatalogue':True,'scopeVerified':True,'barrier':True},'partial-catalogue-not-exact')
        return self.update(r,'workspace-verified')
    def claim_messenger(self,r,stage,manifest):
        self.exact(r);need(r['phase']=='workspace-verified' and r['sqlStarted'],'messenger-dispatch-once');need(valid(r.get('workspacePartialMachineReceiptSHA256')) and r.get('machineReceipts',{}).get('workspacePartial',{}).get('receiptSHA256')==r['workspacePartialMachineReceiptSHA256'] and r['machineReceipts']['workspacePartial'].get('authorizationSHA256')==r.get('singleOperatorApprovalSHA256'),'messenger-partial-machine-receipt-required')
        # Pure planner only; actual journal must match workspace-verified now.
        plan=migration_commands(stage,r['approved']['plan']['targetRelease'],{**r,'phase':'migration-started'},manifest)
        n=self.update(r,'messenger-sql-dispatched');return n,{'env':plan['env'],'argv':plan['commands'][1]}
    def target_verified(self,r,actual):
        self.exact(r);need(r['phase']=='messenger-sql-dispatched' and r['sqlStarted'] and type(actual) is dict and set(actual)=={'schema','exactCatalogue','scopeVerified','barrier','at'} and actual['schema']==TARGET and all(actual[k] is True for k in ('exactCatalogue','scopeVerified','barrier')) and type(actual['at']) is int and actual['at']>=r['barrierAt'],'target-evidence')
        return self.update(r,'target-schema-verified',targetVerified=True,targetAt=actual['at'])
    def bind_postpoint(self,r,contract,manifest,status,restored,now,cleanup_verified,barrier_verified):
        self.exact(r);need(r['phase']=='target-schema-verified' and r['targetVerified'] and cleanup_verified is True and barrier_verified is True,'postpoint-phase');p=contract.pair(manifest,'target',status,restored,r['approved']['plan']['scopeSHA256'],r['targetAt'],now)
        need(p[0]!=r['prepoint']['pairSHA256'] and p[1]!=r['prepoint']['restoreSHA256'],'reused-prepoint')
        return self.update(r,'postpoint-verified',postpoint={'pairSHA256':p[0],'restoreSHA256':p[1]})
    def prepare_conversion(self,r,new,voice,source_hashes,transition,target_health):
        self.exact(r);need(r['phase']=='target-runtime-verified' and r.get('renderReceiptSHA256') and r.get('baselineObservation') and valid(r.get('releaseStateSHA256')) and r.get('releaseStateReceipt') and r['targetVerified'] and type(target_health) is dict and set(target_health)=={'schema','scope','incarnation','baselineMessenger','directMembers','board','channelInfo','voice','additionalDeliveryDisabled'} and target_health['schema']==TARGET and all(target_health[k] is True for k in ('directMembers','board','channelInfo','voice','additionalDeliveryDisabled')) and target_health['scope']==r['approved']['oldPresence']['scope'] and target_health['incarnation']==r['approved']['oldPresence']['incarnation'],'target-health')
        need(sha(canonical(source_hashes))==r['approved']['targetSourceSHA256'],'unapproved-target-controller-source')
        n,v=check_target_markers(canonical(r['approved']['oldPresence']),canonical(r['approved']['oldVoice']),new,voice,r['approved']['plan'],source_hashes,transition,target_health['baselineMessenger'])
        return self.update(r,'conversion-prepared',targetMarkers={'presence':n,'voice':v},targetHealthSHA256=sha(canonical(target_health)))
    def commit_conversion(self,r,target_health):
        # Promoted-controller verifier is NOT provided by this inactive module:
        # old existing 72/11 gate/controller must refuse until its own reviewed
        # source promotion. Never clear sticky marker solely from caller bool.
        self.exact(r);need(r['phase']=='conversion-prepared' and type(target_health) is dict and sha(canonical(target_health))==r['targetHealthSHA256'],'conversion-not-ready')
        need(self.s.verify_promoted(r) is True,'target-controller-not-promoted')
        # Common and both component markers persist throughout partial writes.
        for name,key,oldkey in ((VOICE,'voice','oldVoice'),(PRESENCE,'presence','oldPresence')):
            self.s.replace(name,canonical(r['approved'][oldkey]),canonical(r['targetMarkers'][key]))
        for name,key in ((VOICE,'voice'),(PRESENCE,'presence')):need(self.s.read(name)==canonical(r['targetMarkers'][key]),'target-marker-commit-drift')
        next_r=self.update(r,'conversion-committed')
        self.s.remove(PT,self.component(next_r,'presence'));self.s.remove(VT,self.component(next_r,'voice'));self.s.remove(JOURNAL,canonical(next_r))
    def failure(self,r):
        self.exact(r);return self.update(r,'recovery-required')


def migration_commands(stage,release,record,manifest):
    """Fixed one-shot commands only after durable SQL-start; no dispatcher."""
    need(type(stage) is str and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',stage) and not re.fullmatch(r'/opt/phara/\.release\.[a-f0-9]{32}',stage) and valid(release) and record['approved']['plan']['targetRelease']==release and record['approved']['stage']==stage and record['sqlStarted'] is True and record['phase']=='migration-started','migration-command-boundary')
    steps=manifest['steps'];need([(x['kind'],x['version'],x['approval']) for x in steps]==[('workspace',73,'be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78'),('workspace',74,'f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149'),('messenger',12,'3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85'),('messenger',13,'247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd')],'exact-migration-source')
    base=('/usr/bin/docker','compose','--project-name','phara','--project-directory','/opt/phara','--env-file','/opt/phara/.env','--env-file','/opt/phara/.messenger.env','--file',stage+'/compose.yaml','--file',stage+'/compose.messenger.yaml','run','--rm','--no-deps','-T','--pull','never')
    return {'env':{'PHARA_IMAGE':'phara:'+release},'commands':(base+('-e','PHARA_WORKSPACE_M073_APPROVAL='+steps[0]['approval'],'-e','PHARA_WORKSPACE_M074_APPROVAL='+steps[1]['approval'],'migrate'),base+('-e','PHARA_MESSENGER_M012_APPROVAL='+steps[2]['approval'],'-e','PHARA_MESSENGER_M013_APPROVAL='+steps[3]['approval'],'messenger-migrate'))}

CONTROLLER_SHA='15612120b827f8cc47afd7b340e87f9e3eba1257b4875b2fb971b5b70bd930a9'
BACKUP_ONLY_MODULE_SHA='520f25d415c23132a12fad31f3f8ec87e2ffd9e2e85410a0786c50c201e9ee8e'
PROMOTION_MODULE_SHA='9a07ee9f8105bf2aa3988ff23bfe840657288a7f453118f141160fb826098e22'
# Exact unchanged c5 Compose target, distinct from immutable installed predecessor.
DISCUSSIONS_ENV='PHARA_MESSENGER_DISCUSSIONS_ENABLED'
DISCUSSIONS_LINE=b'      PHARA_MESSENGER_DISCUSSIONS_ENABLED: ${PHARA_MESSENGER_DISCUSSIONS_ENABLED:-false}\n'
COMPOSE_NAMES=('compose.yaml','compose.messenger.yaml')
TARGET_MESSENGER_COMPOSE=('8f656af54bb226f0fe348a6355c4dc7fad091c0ccf9788aff9b2cf6bf365789d','6b333162dd723fc2822864d28e6e0932058fbb512725c9781ab71b7cdeeebda2')
def target_compose_pair(pins,raw):
    need(set(raw)==set(COMPOSE_NAMES) and raw['compose.messenger.yaml'].count(DISCUSSIONS_LINE)==1,'target-discussions-source')
    actual={k:sha(raw[k]) for k in COMPOSE_NAMES}
    predecessor={k:sha(raw[k].replace(DISCUSSIONS_LINE,b'') if k=='compose.messenger.yaml' else raw[k]) for k in COMPOSE_NAMES}
    old_pairs=({k:pins['files'][k] for k in COMPOSE_NAMES},pins['renderedCompose'])
    for i,old in enumerate(old_pairs):
        target={**old,'compose.messenger.yaml':TARGET_MESSENGER_COMPOSE[i]}
        if actual==target and predecessor==old:return bool(i),dict(old),target
    raise Refused('exact-target-rendered-compose-pair')
class LivePreflight:
    """Concrete read-only original host collector. No live execute entrypoint.

    Stage must be the exact official image artifact plus reviewed source files.
    Uses the existing controllers only for their exact old 72/11 admitted path;
    their active mode guards are not patched or bypassed.
    """
    def __init__(self,stage,release,origin,artifact_sha):
        self.stage=pathlib.Path(stage);self.release=release;self.origin=origin;self.artifact_sha=artifact_sha
        need(sys.platform=='linux' and os.geteuid()>0 and pathlib.Path.cwd()==ROOT and self.stage.parent==ROOT and re.fullmatch(r'\.release\.[A-Za-z0-9]+',self.stage.name) and not re.fullmatch(r'\.release\.[a-f0-9]{32}',self.stage.name) and valid(release) and valid(artifact_sha),'host-stage-boundary')
        self.verify_pins()
        contract_path=self.stage/'deploy/schema-guards/paired-74-13-maintenance-review.py';need(sha(self.read_source(contract_path))=='e9a48ac20c348a7b89fbf4c363b58abac6e8411f068cc2c07e7caebc9ff26a09','maintenance-contract-source');self.contract=load(contract_path,'paired_maintenance_contract')
        self.manifest=self.contract.load_source(self.stage)
        promote_path=self.stage/'deploy/schema-guards/paired-74-13-controller-promotion-review.py';need(sha(self.read_source(promote_path))==PROMOTION_MODULE_SHA,'promotion-module-source');self.promotion=load(promote_path,'paired_controller_promotion');self.promotion_candidate=self.promotion.load_candidate(self.stage,self.read_source)
        backup_path=self.stage/'deploy/schema-guards/paired-74-13-backup-only-review.py';need(sha(self.read_source(backup_path))==BACKUP_ONLY_MODULE_SHA,'backup-only-module-source');self.backup_only=load(backup_path,'paired_backup_only')
        mod=load(self.stage/'deploy/presence-private-managed-adapter.py','paired_old_presence_host');self.host=mod.Host(str(self.stage),release,origin,artifact_sha);self.hostmod=mod
        self.runner=load(self.stage/'deploy/schema-maintenance-runner.py','paired_exact_catalog_runner')
        self.runner.select_workspace(self.stage);self.runner.bind_workspace(self.host.v)
        need(self.rendered_workspace==(self.runner.WORKSPACE_SERVICE=='workspace-postgres'),'rendered-workspace-topology-binding')
        self.store=SecureStore(self.host.lock)
    def verify_pins(self):
        p=self.stage/'deploy/schema-guards/paired-73-13-old-controller-pins.json';raw=self.read_source(p);need(sha(raw)==CONTROLLER_SHA,'old-controller-manifest')
        pins=json.loads(raw,object_pairs_hook=unique);need(set(pins)=={'files','renderedCompose'},'controller-pin-shape')
        raw_compose={k:self.read_source(self.stage/k) for k in COMPOSE_NAMES}
        self.rendered_workspace,self.old_compose_pins,self.target_compose_pins=target_compose_pair(pins,raw_compose)
        for path,pin in pins['files'].items():
            if path not in COMPOSE_NAMES:need(sha(self.read_source(self.stage/path))==pin,'old-controller-source-pin')
        # The installed Caddy must be the single exact Phara gateway config, not
        # some shared or external ingress service. Never rewrite its config.
        for path in ('deploy/Caddyfile','deploy/Caddyfile.messenger'):
            need(self.read_source(ROOT/path)==self.read_source(self.stage/path),'caddy-source-drift')
    def read_source(self,p):
        need(p.resolve(strict=True)==p,'source-path');s=p.lstat();need(stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid==os.geteuid() and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=1024*1024,'source-file');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
        try:
            a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'source-file-race');raw=os.read(fd,s.st_size+1);need(len(raw)==s.st_size,'source-read');return raw
        finally:os.close(fd)
    def exact(self,which,schemas,scope):
        self.host.lock();self.runner.recheck_workspace();self.runner.verify_workspace_role();self.runner.verify_ledger(schemas);out={}
        paths=self.manifest[which] if which!='partialChecks' else [n for n in self.manifest['targetChecks'] if '/messenger-' not in n]+[n for n in self.manifest['oldChecks'] if '/messenger-' in n]
        need((which=='partialChecks')==(schemas=={'workspace':74,'messenger':11}),'partial-check-scope')
        for path in paths:
            kind='messenger' if '/messenger-' in path else 'workspace';raw=self.read_source(self.stage/path);need(sha(raw)==self.manifest['files'][path],'query-source-drift')
            if 'prior-voice' in path or 'voice-target' in path:raw=b'SET search_path=public,pg_catalog;\n'+raw
            out[path]=self.runner.db_query(kind,raw,'phara_messenger' if kind=='messenger' else 'phara')
        if which=='partialChecks':need(out=={n:self.manifest['checks'][n] for n in paths},'partial-exact-catalogue')
        else:self.contract.checks_match(self.manifest,which,out)
        need(self.host.t.uuid_ok(scope),'scope-format')
        for kind,table,role in [('workspace','phara_platform_config','phara'),('messenger','messenger_platform_config','phara_messenger')]:
            q=f"SELECT (SELECT count(*) FROM public.{table})=1 AND EXISTS(SELECT 1 FROM public.{table} WHERE singleton AND server_scope='{scope}'::uuid);".encode('ascii')
            need(self.runner.db_query(kind,q,role)=='t','database-scope')
        return out
    def flag_env(self,container,names):
        cond=' '.join('(eq (index (split . "=") 0) "'+n+'")' for n in sorted(names))
        fmt='{{range .Config.Env}}{{if or '+cond+'}}{{println .}}{{end}}{{end}}'
        return self.hostmod.filtered_env(self.host.v.docker('container','inspect','--format',fmt,container).stdout,set(names))
    def verify_backup_helpers(self,which):
        """Actual mounted helper source stack identities, no key/config reads."""
        self.host.lock();need(which in ('old','target'),'backup-stack-side')
        names={'workspace':{'backup.py':'workspace-backup-common.py','messenger-backup.py':'workspace-backup-storage.py','workspace-local-backup.py':'workspace-local-backup.py'},'messenger':{'backup.py':'messenger-backup-common.py','messenger-backup.py':'messenger-backup.py'}}
        actual={k:sha(canonical({logical:sha(self.read_source(ROOT/'deploy'/name)) for logical,name in files.items()})) for k,files in names.items()}
        need(actual==self.manifest['backupStacks'][which],'installed-backup-stack-drift');return actual
    def private_configuration(self,r):
        v=self.host.v
        # Nonsecret fixed config and mount paths only. No PEM/HMAC/DB/password
        # file reads or output; existing Host checked actual private file modes.
        return sha(canonical({'presenceEnv':sha(self.host.raw_env()),'voiceEnv':v.sha(v.ENV),'voiceConfig':v.sha(v.CONFIG),'presenceMounts':{k:r['anchors'][k]['mounts'] for k in ('app','messenger')},'sfuMounts':r['anchors']['livekit']['mounts']}))
    def prepare(self):
        h=self.host;h.lock();self.verify_pins();need(self.rendered_workspace==(self.runner.WORKSPACE_SERVICE=='workspace-postgres'),'rendered-topology-drift');old=h.inspect_current();target=h.target()
        need(old['schema']==OLD and target['schema']==OLD and old['release']!=target['release'] and old['image']!=target['image'],'old-current-artifact')
        need({k:sha(self.read_source(ROOT/k)) for k in COMPOSE_NAMES}==self.old_compose_pins and {k:old['sources'][k] for k in COMPOSE_NAMES}==self.old_compose_pins and {k:target['sources'][k] for k in COMPOSE_NAMES}==self.target_compose_pins,'exact-old-target-compose-source-binding')
        # target.schema is the OLD controller's render pin, never successor
        # evidence. Exact target source pins/actual final checks establish 74/13.
        checks=self.exact('oldChecks',OLD,old['scope']);self.verify_backup_helpers('old');a=old['anchors']
        flags={**self.flag_env(a['app']['id'],OWNER_FLAGS),**self.flag_env(a['messenger']['id'],MESSENGER_FLAGS)}
        need(flags==self.contract.FLAGS,'old-active-flags')
        need(self.flag_env(a['messenger']['id'],(DISCUSSIONS_ENV,))=={},'old-discussions-flag-present')
        caddy=[m for m in a['caddy']['mounts'] if m[3]=='/etc/caddy/Caddyfile'];need(caddy==[['bind','','/opt/phara/deploy/Caddyfile.messenger','/etc/caddy/Caddyfile',False]],'exact-dedicated-ingress')
        need(all(not a[k]['ports'] for k in ('app','platform','messenger','postgres','messenger-postgres')),'public-writer-port')
        raw_voice=h.read_voice();old_voice=h.t.strict(raw_voice);need(self.store.read(PRESENCE)==canonical(old) and self.store.read(VOICE)==raw_voice and self.store.read('.messenger.enabled')==b'text-v1\n','active-marker-bytes')
        now=int(time.time());plan={'oldRelease':old['release'],'oldImage':old['image'],'targetRelease':target['release'],'targetImage':target['image'],'sourceSHA256':self.contract.SOURCE_SHA,'scopeSHA256':sha(old['scope'].encode('ascii')),'incarnationSHA256':sha(old['incarnation'].encode('ascii')),'immutableAnchorsSHA256':anchor_receipt(a,old['network']),'privateConfigurationSHA256':self.private_configuration(old),'activeFlagsSHA256':sha(canonical(flags)),'expiresAt':now+3600}
        # Existing old actual Host validates site, readyz, signed private
        # direct/member health, SFU local health, exact topology and metadata;
        # old Go startup refuses if Board or ChannelInfo explicitly enabled but
        # unavailable. New prospective delivery remains dormant in this binary.
        obs={'release':old['release'],'image':old['image'],'schema':OLD,'scopeSHA256':plan['scopeSHA256'],'incarnationSHA256':plan['incarnationSHA256'],'immutableAnchorsSHA256':plan['immutableAnchorsSHA256'],'privateConfigurationSHA256':plan['privateConfigurationSHA256'],'flags':flags,'presenceReadySchema':OLD,'boardReady':True,'channelInfoReady':True,'voiceReady':True,'roleScopeVerified':True,'originalLockHeld':True,'additionalDeliveryDisabled':True}
        approval={'plan':plan,'oldPresence':old,'oldVoice':old_voice,'oldMessengerEnabledSHA256':sha(self.store.read('.messenger.enabled')),'artifactSHA256':self.artifact_sha,'targetSourceSHA256':sha(canonical(self.promotion.projected_sources(target['sources'],self.promotion_candidate))),'controllerSHA256':CONTROLLER_SHA,'stage':str(self.stage),'ingressInterruption':True,'voiceInterruption':True}
        return approval,checks,obs
    def authorize_prepared(self,prepared,approved_sha,now):
        # Only the exact previously displayed/authorized operation is admitted;
        # re-read live old state before journal creation, preserving expiry.
        approval,checks,obs=self.prepare();approval['plan']['expiresAt']=prepared['plan']['expiresAt']
        need(approval==prepared and sha(canonical(prepared))==approved_sha,'preflight-drift')
        self.contract.begin(self.manifest,prepared['plan'],sha(canonical(prepared['plan'])),now,checks,obs)
        return CombinedJournal(self.store).begin(prepared,approved_sha)
    def stopped_evidence(self,r,which='oldChecks',schemas=OLD):
        # After the fixed stop plan, independently check exact stopped IDs,
        # DB anchors, zero other client backends, and unchanged old identity.
        self.host.lock();old=r['approved']['oldPresence'];v=self.host.v;stopped={}
        for k in WRITERS:
            i=v.ids(k);v.check_id(i,k);need(i==old['anchors'][k]['id'] and v.view('container',i,'.State.Running') is False,'writer-not-stopped');stopped[k]=i
        for k in ('postgres','messenger-postgres'):
            i=v.ids(k);need(i==old['anchors'][k]['id'] and self.host.anchor(i,k)==old['anchors'][k],'database-anchor-drift')
        for k in ('caddy','livekit'):
            need(self.host.anchor(stopped[k],k,ready=False)==old['anchors'][k],'stopped-ingress-media-anchor-drift')
        need(v.net_id('phara_presence-control')==old['network']['id'],'control-network-drift')
        self.exact(which,schemas,old['scope']);self.runner.writer_barrier()
        now=int(time.time())
        if schemas==OLD:return {'stopped':stopped,'oldCatalogue':True,'barrier':True,'immutableAnchorsSHA256':anchor_receipt(old['anchors'],old['network']),'at':now}
        if schemas=={'workspace':74,'messenger':11}:return {'schema':schemas,'exactCatalogue':True,'scopeVerified':True,'barrier':True}
        need(schemas==TARGET,'target-schema');return {'schema':TARGET,'exactCatalogue':True,'scopeVerified':True,'barrier':True,'at':now}
