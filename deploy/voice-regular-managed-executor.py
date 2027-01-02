#!/usr/bin/env python3
"""Managed ordinary voice continuation under original deployment lock.
No automatic activation of previously disabled voice; no sudo, volume deletion,
public signalling, Internet media tests or arbitrary command execution.
"""
import fcntl
import hashlib
import ipaddress
import io
import tarfile
import importlib.util
import urllib.parse
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import time

ROOT=Path('/opt/phara')
PRIVATE=ROOT/'.voice-regular-managed'
ENV=PRIVATE/'regular-direct.env'
CONFIG=PRIVATE/'config.json'
STAGE=None
OVERLAY=None
SITE=None
PUBLIC_IPV4=None
OWNER=None
WORKSPACE_SERVICE='postgres'
OVERLAY_SHA='e283e9284121b6b22aea119b05f82986e93be85512f8430e905ed27cc5cb6bc1'
PHASE='preflight'
INDEX='sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c'
CHILD='sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f'
SFU='livekit/livekit-server:v1.14.1@'+INDEX
PREFIX='.voice-regular.'
OTHER=('app','platform','postgres','messenger-postgres','caddy')
BASE_NET={'phara_messenger-control','phara_messenger-data'}
CTRL='phara_voice-regular-control'; MEDIA='phara_voice-regular-media'
DIRECT={'PATH':'/usr/bin:/bin','HOME':str(Path.home()),'LANG':'C','DOCKER_HOST':'unix:///var/run/docker.sock'}
VARS={'PHARA_REGULAR_VOICE_HOST_LAN_IPV4','PHARA_REGULAR_VOICE_CONTROL_IP','PHARA_REGULAR_VOICE_MEDIA_IP','PHARA_REGULAR_VOICE_CONTROL_SUBNET','PHARA_REGULAR_VOICE_MEDIA_SUBNET'}
EXPECTED={'PHARA_VOICE_ENABLED':'false','PHARA_VOICE_CANARY_REQUESTED':'false','PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED':'false','PHARA_VOICE_REGULAR_DIRECT_REQUESTED':'true'}

class Refusal(Exception): pass
def phase(name):
    global PHASE
    PHASE=name
def safe_failure(error):
    return str(error) if isinstance(error,Refusal) and re.fullmatch('[a-z0-9-]+',str(error)) else 'unexpected-local-error'
def need(ok,name):
    if not ok: raise Refusal(name)
def run(*a,timeout=60,ok=True):
    try:
        p=subprocess.run(a,cwd=ROOT,env=DIRECT,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout)
    except (OSError,subprocess.TimeoutExpired):
        raise Refusal('bounded-command')
    if ok: need(p.returncode==0,'command-failed')
    return p
def docker(*a,**kw): return run('/usr/bin/docker',*a,**kw)
def view(kind,name,template): return json.loads(docker(kind,'inspect','--format','{{json '+template+'}}',name).stdout)
def exact_file(path,mode=None):
    s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and s.st_uid==OWNER and s.st_nlink==1 and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode),'file-identity')
    return s
def smallfile(path,mode=None):
    s=exact_file(path,mode);need(0<s.st_size<=65536,'file-size');f=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
    try:
        a=os.fstat(f);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'file-race')
        with os.fdopen(f,'rb',closefd=False) as r: b=r.read(65537)
        need(len(b)==s.st_size,'file-read');return b
    finally: os.close(f)
def receipt(expected):
    raw=smallfile(ENV,0o400);need(hashlib.sha256(raw).hexdigest()==expected,'receipt-sha');raw=raw.decode('ascii');v={}
    for line in raw.splitlines():
        k,sep,x=line.partition('=');need(sep=='=' and k in VARS and k not in v and re.fullmatch(r'[0-9./]+',x),'receipt-field');v[k]=x
    need(set(v)==VARS,'receipt-fields')
    # Exact current operator-approved private target; not a WAN claim.
    return v
def name(s): return PREFIX+s
def exists(p): return os.path.lexists(ROOT/p)
def marker(s): return ROOT/name(s)
def markers():
    return [s for s in ('enabled','transition','rollback') if exists(name(s))]
def create(p,data):
    f=os.open(p,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW,0o600)
    try:
        with os.fdopen(f,'wb',closefd=False) as w: w.write(data);w.flush();os.fsync(f)
    finally: os.close(f)
def move_marker(old,new,record):
    need(smallfile(marker(old),0o600)==record and not exists(name(new)),'marker-identity')
    os.rename(marker(old),marker(new))
def actual_service(service): return WORKSPACE_SERVICE if service=='postgres' else service
def select_workspace():
    global WORKSPACE_SERVICE
    path=STAGE/'deploy/workspace-postgres-topology.py'
    exact_file(path)
    spec=importlib.util.spec_from_file_location('workspace_topology',path);module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
    WORKSPACE_SERVICE=module.verify(module.record(ROOT))
def ids(service):
    service=actual_service(service)
    raw=docker('container','ls','--all','--no-trunc','--filter','label=com.docker.compose.project=phara','--filter','label=com.docker.compose.service='+service,'--format','{{.ID}}').stdout.decode('ascii').splitlines()
    need(len(raw)<=1 and all(re.fullmatch('[a-f0-9]{64}',x) for x in raw),'container-id')
    return raw[0] if raw else None
def check_id(i,s):
    s=actual_service(s)
    need(i is not None and view('container',i,'.Id')==i and view('container',i,'(index .Config.Labels "com.docker.compose.project")')=='phara' and view('container',i,'(index .Config.Labels "com.docker.compose.service")')==s,'container-label')
def live(i):
    need(view('container',i,'.State.Running') is True,'container-not-running')
def mounts(i):
    return sorted([(m['Type'],m.get('Name',''),m['Source'],m['Destination'],m['RW']) for m in view('container',i,'.Mounts')])
def ports(i):
    return view('container',i,'.HostConfig.PortBindings') or {}
def nets(i):
    return view('container',i,'.NetworkSettings.Networks')
def env_voice(i):
    # Only the four explicitly nonsecret voice flags, never other env values.
    fmt='{{range .Config.Env}}{{if or (eq (index (split . "=") 0) "PHARA_VOICE_ENABLED") (eq (index (split . "=") 0) "PHARA_VOICE_CANARY_REQUESTED") (eq (index (split . "=") 0) "PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED") (eq (index (split . "=") 0) "PHARA_VOICE_REGULAR_DIRECT_REQUESTED")}}{{println .}}{{end}}{{end}}'
    lines=docker('container','inspect','--format',fmt,i).stdout.decode('ascii').splitlines()
    return dict(x.split('=',1) for x in lines if x)
def healthy(i):
    live(i)
    need(view('container',i,'.State.Health.Status')=='healthy','container-health')
def anchors():
    a={}
    for s in OTHER:
        i=ids(s);check_id(i,s);live(i)
        if s!='caddy':healthy(i)
        a[s]={'id':i,'image':view('container',i,'.Image'),'mounts':[list(m) for m in mounts(i)],'networks':sorted(nets(i)),'ports':ports(i)}
    return a
def current_messenger(release,image,enabled):
    i=ids('messenger');check_id(i,'messenger');healthy(i)
    need(view('container',i,'.Image')==image and view('container',i,'.Config.Image')=='phara:'+release and not ports(i),'messenger-image')
    expected=BASE_NET|({CTRL} if enabled else set());need(set(nets(i))==expected,'messenger-networks')
    flags=env_voice(i)
    if enabled:need(flags==EXPECTED,'voice-flags')
    else:need(all(v in ('','false') for v in flags.values()),'voice-already-enabled')
    return i
def image_check(release,image):
    ref='phara:'+release
    need(view('image',ref,'.Id')==image and view('image',ref,'(index .Config.Labels "org.opencontainers.image.revision")')==release,'release-image')
    need(view('image',SFU,'.Id')==INDEX and any(s.endswith('@'+INDEX) for s in view('image',SFU,'.RepoDigests')),'sfu-index')
    p=json.loads(docker('image','inspect','--platform','linux/amd64','--format','{{json .}}',SFU).stdout)
    need(p['Id']==CHILD and p['Descriptor']['digest']==CHILD and p['Os']=='linux' and p['Architecture']=='amd64' and any(s.endswith('@'+INDEX) for s in p['RepoDigests']),'sfu-child')
def net_id(n):
    p=docker('network','inspect','--format','{{.Id}}',n,ok=False)
    if p.returncode!=0:return None
    i=p.stdout.decode('ascii').strip();need(re.fullmatch('[a-f0-9]{64}',i),'network-id');return i
def check_net(n,sub,internal):
    i=net_id(n);need(i is not None,'network-missing')
    need(view('network',i,'.Name')==n and view('network',i,'(index .Labels "com.docker.compose.project")')=='phara' and view('network',i,'(index .Labels "com.docker.compose.network")')==n.removeprefix('phara_') and view('network',i,'.Internal') is internal and view('network',i,'.Driver')=='bridge' and view('network',i,'.EnableIPv6') is False,'network-identity')
    items=view('network',i,'.IPAM.Config');need(len(items)==1 and items[0]['Subnet']==sub,'network-subnet')
    return i
def channel_info_setting():
    # Only the bounded owned private .messenger.env can supply this flag.
    raw=smallfile(ROOT/'.messenger.env',0o600);need(len(raw)<=16384,'channel-info-config-size')
    try:
        lines=raw.decode('ascii').splitlines()
    except UnicodeError:raise Refusal('channel-info-config') from None
    key='PHARA_MESSENGER_CHANNEL_INFO_ENABLED';values=[line[len(key)+1:] for line in lines if line.startswith(key+'=')]
    need(len(values)<=1 and all(v in ('true','false') for v in values),'channel-info-config')
    value=values[0] if values else 'false'
    if value=='true':
        need(not any(exists(n) for n in ('.schema-maintenance.transition','.schema-maintenance.recovery')),'channel-info-maintenance-off')
        need(schema_gate().ordinary_pin()=={'workspace':75,'messenger':13},'channel-info-schema-pin')
        ledger()
    return value

def discussion_setting():
    # Only the owned, bounded private .messenger.env can activate discussions.
    raw=smallfile(ROOT/'.messenger.env',0o600);need(len(raw)<=16384,'discussion-config-size')
    try: lines=raw.decode('ascii').splitlines()
    except UnicodeError:raise Refusal('discussion-config') from None
    key='PHARA_MESSENGER_DISCUSSIONS_ENABLED'
    matched=[line for line in lines if re.match(r'^\s*(?:export\s+)?'+key+r'\s*=',line)]
    need(len(matched)<=1 and all(line in (key+'=true',key+'=false') for line in matched),'discussion-config')
    value=matched[0].split('=',1)[1] if matched else 'false'
    if value=='true':
        need(exists('.messenger.enabled') and not any(exists(n) for n in ('.schema-maintenance.transition','.schema-maintenance.recovery')),'discussion-maintenance-off')
        need(schema_gate().ordinary_pin()=={'workspace':75,'messenger':13},'discussion-schema-pin')
        ledger()
    return value

def compose(release,enabled,*args,source=None):
    env=dict(DIRECT);env['PHARA_IMAGE']='phara:'+release;env['PHARA_MESSENGER_CHANNEL_INFO_ENABLED']=channel_info_setting();env['PHARA_MESSENGER_DISCUSSIONS_ENABLED']=discussion_setting()
    a=['/usr/bin/docker','compose','--project-name','phara','--project-directory',str(ROOT),'--env-file','.env','--env-file','.messenger.env']
    if enabled: a+=['--env-file',str(ENV)]
    base=ROOT if source is None else source
    a+=['--file',str(base/'compose.yaml'),'--file',str(base/'compose.messenger.yaml')]
    if enabled:a+=['--file',str(OVERLAY),'--profile','voice-regular-direct']
    try: p=subprocess.run(a+list(args),cwd=ROOT,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=150)
    except (OSError,subprocess.TimeoutExpired):raise Refusal('compose-timeout')
    need(p.returncode==0,'compose-failed')
def recreate(release,enabled):
    compose(release,enabled,'up','-d','--wait','--wait-timeout','90','--no-deps','--no-build','--pull','never','--force-recreate','messenger')
def sfu_check(v):
    i=ids('livekit');check_id(i,'livekit');live(i)
    need(view('container',i,'.Image')==INDEX and view('container',i,'.ImageManifestDescriptor')['digest']==CHILD and view('container',i,'.Config.Image')==SFU,'sfu-container-image')
    need(view('container',i,'.Config.User')=='10001:10001' and view('container',i,'.HostConfig.ReadonlyRootfs') is True and view('container',i,'.HostConfig.CapDrop')==['ALL'] and 'no-new-privileges:true' in view('container',i,'.HostConfig.SecurityOpt') and not view('container',i,'.HostConfig.Privileged'),'sfu-hardening')
    need(mounts(i)==sorted([('bind','','/etc/phara/voice-regular-direct/livekit.yaml','/run/phara-voice/livekit.yaml',False),('bind','','/etc/phara/voice-regular-direct/keys.yaml','/run/phara-voice/keys.yaml',False)]),'sfu-mounts')
    lan=v['PHARA_REGULAR_VOICE_HOST_LAN_IPV4'];need(ports(i)=={'7881/tcp':[{'HostIp':lan,'HostPort':'7881'}],'7882/udp':[{'HostIp':lan,'HostPort':'7882'}]},'sfu-ports')
    n=nets(i);need(set(n)=={CTRL,MEDIA} and n[CTRL]['IPAddress']==v['PHARA_REGULAR_VOICE_CONTROL_IP'] and n[MEDIA]['IPAddress']==v['PHARA_REGULAR_VOICE_MEDIA_IP'],'sfu-networks')
    for name,prefix,internal in ((CTRL,'CONTROL',True),(MEDIA,'MEDIA',False)):check_net(name,v['PHARA_REGULAR_VOICE_'+prefix+'_SUBNET'],internal)
    return i
def local_health(i,ctrl):
    docker('exec',i,'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
    # Actual private SFU local health from Messenger. No token, public route,
    # synthetic media, customer credentials or internet readiness assertion.
    docker('exec',i,'/usr/local/bin/phara','check','http://'+ctrl+':7880/')
    p=docker('logs','--tail','250',i)
    need(b'voice disabled:' not in p.stdout+p.stderr,'voice-startup-disabled')
def public_dns():
    # Bounded normal-trust public DNS configuration lookup; not a media probe.
    q=run('/usr/bin/curl','--noproxy','*','--proto','=https','--fail','--silent','--max-time','10','--max-filesize','32768','https://dns.google/resolve?'+urllib.parse.urlencode({'name':SITE,'type':'A'})).stdout
    need(0<len(q)<=32768,'public-dns-size')
    d=json.loads(q);need(d.get('Status')==0 and d.get('TC') is False,'public-dns-response')
    question=d.get('Question');need(type(question) is list and len(question)==1 and question[0].get('name')==SITE+'.' and question[0].get('type')==1,'public-dns-question')
    answer=d.get('Answer');need(type(answer) is list and 1<=len(answer)<=8 and all(x.get('type') in (1,5) for x in answer),'public-dns-answer')
    # Exactly one A reached through the answer chain; no duplicate, unrelated
    # or alternative addresses. The root-owned node IP must match this value.
    current=SITE+'.';used=set()
    for _ in range(len(answer)):
        matches=[(n,x) for n,x in enumerate(answer) if x.get('name')==current]
        need(len(matches)==1,'public-dns-chain');n,x=matches[0]
        need(n not in used,'public-dns-loop');used.add(n)
        if x.get('type')==1:
            need(x.get('data')==PUBLIC_IPV4 and len(used)==len(answer),'public-ip-changed');return
        target=x.get('data');need(isinstance(target,str) and re.fullmatch(r'[a-z0-9.-]+\.',target),'public-dns-cname');current=target
    raise Refusal('public-dns-chain')
def site_health(v):
    # Existing public HTTPS identity reached at the known local LAN address.
    # No external DNS, internet media check or user credential.
    origin='https://'+SITE;lan=v['PHARA_REGULAR_VOICE_HOST_LAN_IPV4']
    p=run('/usr/bin/curl','--noproxy','*','--proto','=https','--resolve',SITE+':443:'+lan,'--fail','--silent','--max-time','10',origin+'/readyz')
    need(p.stdout in (b'ready',b'ready\n'),'site-health')

# This executor is called exclusively from the staged deploy entrypoint while
# its original FD9 remains open. No alternate lock path or nested invocation.
def canonical(r): return json.dumps(r,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def strict(raw):
    def pairs(xs):
        r={}
        for k,v in xs:need(k not in r,'duplicate-json');r[k]=v
        return r
    r=json.loads(raw,object_pairs_hook=pairs);need(type(r) is dict and raw==canonical(r),'canonical-json');return r
def sha(path):return hashlib.sha256(smallfile(path)).hexdigest()
def directory(path,mode=None):
    s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISDIR(s.st_mode) and s.st_uid==OWNER and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode),'directory-identity')
def archive_delta_pending():
    stages={p.name for p in ROOT.glob('.release.*') if re.fullmatch(r'\.release\.[a-f0-9]{32}',p.name)} | {p.name for p in ROOT.glob('.release-delta.*')}
    return os.path.lexists(ROOT/'.archive-delta-transition'),stages

def archive_delta_lock_held(path,size):
    # Independent descriptor must see an existing lock; never create, unlock
    # or replace the caller's original open file description.
    s=exact_file(path,0o600);need(s.st_size==size,'archive-delta-lock-size')
    fd=os.open(path,os.O_RDWR|os.O_NOFOLLOW|os.O_CLOEXEC)
    try:
        a=os.fstat(fd);need((a.st_dev,a.st_ino)==(s.st_dev,s.st_ino),'archive-delta-lock-identity')
        try:fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
        except BlockingIOError:return
        else:
            fcntl.flock(fd,fcntl.LOCK_UN);need(False,'archive-delta-lock-not-held')
    finally:os.close(fd)

def archive_delta_authority(stage=None,release=None,receipt_sha=None):
    marked,stages=archive_delta_pending()
    if not marked and not stages:return
    # Independent voice/DDNS has no exact vps stage/receipt arguments and must
    # fail closed before any service operation. Explicit continuation is only
    # the same private delta stage under the still-held original lock.
    need(marked and isinstance(stage,Path) and stage.parent==ROOT and re.fullmatch(r'\.release\.[a-f0-9]{32}',stage.name) and stages=={stage.name} and isinstance(release,str) and re.fullmatch(r'[a-f0-9]{64}',release),'archive-delta-continuation-required')
    directory(stage,0o700)
    actual=hashlib.sha256(smallfile(stage/'phara-deploy-identities.json',0o600)).hexdigest()
    need(receipt_sha is None or receipt_sha==actual,'archive-delta-receipt-mismatch')
    marker=ROOT/'.archive-delta-transition'
    expected=('PHARA_ARCHIVE_DELTA_V1\nstage='+stage.name+'\nsource='+release+'\nreceipt='+actual+'\n').encode('ascii')
    need(smallfile(marker,0o600)==expected,'archive-delta-marker-mismatch')
    tx=strict(smallfile(stage/'phara-transfer-state.json',0o600))
    need(set(tx)=={'token','sourceSha','receiptSha256','manifestSha256','bundleSha256','created','phase'} and tx['token']==stage.name.removeprefix('.release.') and tx['sourceSha']==release and tx['receiptSha256']==actual and tx['phase']=='committing' and type(tx['created']) is int and tx['created']>0 and all(isinstance(tx[k],str) and re.fullmatch(r'[a-f0-9]{64}',tx[k]) for k in ('manifestSha256','bundleSha256')),'archive-delta-stage-not-committing')
    archive_delta_lock_held(ROOT/'.deploy.lock',0)
    archive_delta_lock_held(stage/'.transfer.lock',5)
    need(smallfile(marker,0o600)==expected,'archive-delta-marker-drift')

def lock(presence_transition=False,archive_stage=None,archive_release=None,archive_receipt=None):
    s=exact_file(ROOT/'.deploy.lock',0o600);a=os.fstat(9)
    need(stat.S_ISREG(a.st_mode) and (a.st_dev,a.st_ino)==(s.st_dev,s.st_ino),'original-lock')
    archive_delta_authority(archive_stage,archive_release,archive_receipt)
    fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
    archive_delta_authority(archive_stage,archive_release,archive_receipt)
    need(presence_transition or not any(os.path.lexists(ROOT/n) for n in (".presence-private.enabled",".presence-private.transition",".presence-private.rollback")),"presence-private-continuation-required")
def sync_dir():
    f=os.open(ROOT,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(f)
    finally:os.close(f)
def replace_tx(old,new):
    need(smallfile(marker('transition'),0o600)==canonical(old),'transition-drift')
    # Unique file, same owner/project/filesystem; a crash before replace is
    # fail-closed and leaves the original transition intact.
    p=ROOT/('.voice-regular-write-'+os.urandom(16).hex())
    create(p,canonical(new))
    try:os.replace(p,marker('transition'));sync_dir()
    finally:
        if p.exists():p.unlink()
def old_contract(raw):
    path=STAGE/'deploy/voice-regular-managed-contract.py'
    exact_file(path)
    spec=importlib.util.spec_from_file_location('managed_voice_contract',path);module=importlib.util.module_from_spec(spec);sys.modules[spec.name]=module;spec.loader.exec_module(module)
    module.parse_enabled_marker(raw)
def config(origin):
    global SITE,PUBLIC_IPV4
    directory(PRIVATE,0o700)
    c=strict(smallfile(CONFIG,0o400))
    need(set(c)=={'siteHost','publicIPv4','receiptSHA256','overlaySHA256'},'config-shape')
    SITE=c['siteHost'];PUBLIC_IPV4=c['publicIPv4'];a=ipaddress.IPv4Address(PUBLIC_IPV4)
    need(type(SITE) is str and re.fullmatch(r'[a-z0-9](?:[a-z0-9.-]{1,251}[a-z0-9])?',SITE) and origin=='https://'+SITE and str(a)==PUBLIC_IPV4 and a.is_global and not a.is_multicast and not a.is_reserved,'config-origin')
    need(c['overlaySHA256']==OVERLAY_SHA and sha(OVERLAY)==OVERLAY_SHA and type(c['receiptSHA256']) is str and re.fullmatch('[a-f0-9]{64}',c['receiptSHA256']),'config-pin')
    v=receipt(c['receiptSHA256'])
    for k in ('HOST_LAN_IPV4','CONTROL_IP','MEDIA_IP'):
        a=ipaddress.IPv4Address(v['PHARA_REGULAR_VOICE_'+k]);need(any(a in ipaddress.IPv4Network(n) for n in ('10.0.0.0/8','172.16.0.0/12','192.168.0.0/16')),'private-ip')
    cs,ms=[ipaddress.IPv4Network(v['PHARA_REGULAR_VOICE_'+k+'_SUBNET']) for k in ('CONTROL','MEDIA')]
    need(cs.prefixlen==ms.prefixlen==29 and not cs.overlaps(ms) and ipaddress.IPv4Address(v['PHARA_REGULAR_VOICE_CONTROL_IP']) in cs and ipaddress.IPv4Address(v['PHARA_REGULAR_VOICE_MEDIA_IP']) in ms,'private-subnets')
    return c,v
def image_id(release):
    image=view('image','phara:'+release,'.Id')
    need(type(image) is str and re.fullmatch('sha256:[a-f0-9]{64}',image),'image-id')
    return image
def stored_release(release):
    # Read only exact nonsecret image tag and release line from existing files.
    # Never print or return other environment contents.
    raw=smallfile(ROOT/'.env').decode('utf-8')
    tags=[l for l in raw.splitlines() if re.match(r'^\s*(?:export\s+)?PHARA_IMAGE\s*[:=]',l)]
    need(tags==['PHARA_IMAGE=phara:'+release] and smallfile(ROOT/'.messenger.release')==('phara:'+release+'\n').encode('ascii'),'committed-release')
def source_hashes(base):return {n:sha(base/n) for n in ('compose.yaml','compose.messenger.yaml')}
def schema_gate():
    # Fixed adjacent authenticated release source, not a local env or marker
    # version. The current #220 legacy pin remains 69/9.
    path=STAGE/'deploy/release-schema-gate.py';exact_file(path)
    spec=importlib.util.spec_from_file_location('release_schema_gate',path);module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
    return module
def same_schema(old):
    gate=schema_gate();pin=gate.enabled_pin(old)
    need(gate.same_schema(pin,gate.ordinary_pin()),'numbered-schema-maintenance-required')
    return pin
def ledger():
    gate=schema_gate()
    for kind,(service,db,role,_) in gate.SERVICES.items():
        i=ids(service);check_id(i,service);healthy(i)
        p=docker('exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000',i,'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',role,'-d',db,'-c',gate.sql(kind))
        need(p.stdout in (b't',b't\n'),'schema-drift')
def verify_anchors(old,release,image):
    now=anchors()
    # Existing PostgreSQL and Caddy must retain exact immutable identity.
    for service in ('postgres','messenger-postgres','caddy'):
        need(now[service]==old[service],'durable-anchor-drift')
    # App/platform may be replaced by normal release, but mounts, network
    # memberships and port bindings must remain those originally approved.
    for service in ('app','platform'):
        a,b=now[service],old[service]
        need(a['image']==image and view('container',a['id'],'.Config.Image')=='phara:'+release and all(a[k]==b[k] for k in ('mounts','networks','ports')),'app-anchor-drift')
    return now
def nonsecret_mounted(i,path,expected):
    # Docker archive reads only the two nonsecret config files; never copy
    # or print a credential. Verify exact root-owned regular file bytes.
    tar=docker('container','cp',i+':'+path,'-').stdout
    need(0<len(tar)<=65536,'mounted-config-size')
    with tarfile.open(fileobj=io.BytesIO(tar),mode='r:') as a:
        items=a.getmembers();need(len(items)==1,'mounted-config-entry')
        item=items[0];need(item.isfile() and item.name==path.rsplit('/',1)[1] and item.uid==0 and item.gid==0 and item.mode==0o444 and 0<item.size<=4096,'mounted-config-mode')
        f=a.extractfile(item);need(f is not None and f.read(4097)==expected,'mounted-config-drift')
def private_config(m,sfu,v):
    ctrl=v['PHARA_REGULAR_VOICE_CONTROL_IP'];media=v['PHARA_REGULAR_VOICE_MEDIA_IP']
    settings=canonical({'sfuIPv4':ctrl})
    livekit=f"""port: 7880
bind_addresses: ["{ctrl}"]
key_file: /run/phara-voice/keys.yaml
rtc:
  tcp_port: 7881
  udp_port: 7882
  use_external_ip: false
  advertise_internal_ip: false
  node_ip: "{PUBLIC_IPV4}"
  ips:
    includes: ["{media}/32"]
  turn_servers: []
room:
  auto_create: false
  max_participants: 8
  empty_timeout: 60
  departure_timeout: 15
turn:
  enabled: false
logging:
  level: warn
""".encode('ascii')
    nonsecret_mounted(m,'/run/phara-voice-regular-direct/runtime/settings.json',settings)
    nonsecret_mounted(sfu,'/run/phara-voice/livekit.yaml',livekit)
def exact_sfu(i):
    need(ids('livekit')==i,'sfu-id-drift');check_id(i,'livekit')
    need(view('container',i,'.Image')==INDEX and view('container',i,'.ImageManifestDescriptor')['digest']==CHILD and view('container',i,'.Config.Image')==SFU,'sfu-container-image')
def halt(i,service):
    check_id(i,service)
    if view('container',i,'.State.Running') is True:docker('container','stop','--time','15',i,timeout=30)
    need(view('container',i,'.State.Running') is False,'stop-unconfirmed')
def expected_messenger_mounts(i,old,enabled):
    base=old['messengerMounts'];extra=[['bind','','/etc/phara/voice-regular-direct/runtime','/run/phara-voice-regular-direct/runtime',False]] if enabled else []
    need(sorted([list(x) for x in mounts(i)])==sorted(base+extra),'messenger-mounts')
def tx_for(release,origin,kind='transition'):
    need(kind in ('transition','rollback') and markers()==[kind],'transition-marker')
    r=strict(smallfile(marker(kind),0o600))
    need(set(r)=={'version','phase','old','targetRelease','targetImage','oldSources','newSources','configSHA','currentMessenger','sfu','textCommitted','schema'} and r['version']==1 and r['targetRelease']==release and r['phase'] in ('draining','deploying-text','new-text-ready','reapplying','retrying','recovery-required') and type(r['textCommitted']) is bool,'transition-shape')
    need(r['phase'] not in ('draining','deploying-text') or not r['textCommitted'],'transition-commit-state')
    need(r['phase'] not in ('new-text-ready','reapplying') or r['textCommitted'],'transition-commit-state')
    for key in ('oldSources','newSources'):
        need(type(r[key]) is dict and set(r[key])=={'compose.yaml','compose.messenger.yaml'} and all(type(x) is str and re.fullmatch('[a-f0-9]{64}',x) for x in r[key].values()),'transition-source-pins')
    old_contract(canonical(r['old']));need(r['schema']==same_schema(r['old']),'transition-schema-pin');need(re.fullmatch('sha256:[a-f0-9]{64}',r['targetImage']) and all(re.fullmatch('[a-f0-9]{64}',r[k]) for k in ('currentMessenger','sfu','configSHA')),'transition-identity')
    c,v=config(origin);need(sha(CONFIG)==r['configSHA'],'config-changed');return r,v
def change(r,phase_name,committed=None):
    n=dict(r);n['phase']=phase_name
    if committed is not None:n['textCommitted']=committed
    replace_tx(r,n);return n
def check_current(release,origin,already=False):
    phase('preflight');need(markers()==['enabled'],'enabled-marker')
    raw=smallfile(marker('enabled'),0o600);old_contract(raw);old=strict(raw)
    c,v=config(origin);need((old['release']==release) is already,'same-release' if not already else 'different-release');same_schema(old)
    stored_release(old['release']);old_image=old['image'];image_check(old['release'],old_image)
    need(anchors()==old['anchors'],'current-anchor-drift')
    m=current_messenger(old['release'],old_image,True);expected_messenger_mounts(m,old,True)
    sfu=sfu_check(v);private_config(m,sfu,v)
    compose(release,False,'config','--quiet',source=STAGE);compose(release,True,'config','--quiet',source=STAGE)
    return raw,old,v,m,sfu
def verify_current(release,origin):
    # Only the already-committed exact enabled release may take this path.
    # The normal drain/finish path retains its strict different-release check.
    raw,old,v,m,sfu=check_current(release,origin,already=True)
    need(source_hashes(ROOT)==source_hashes(STAGE),'committed-source-drift')
    ledger();local_health(m,v['PHARA_REGULAR_VOICE_CONTROL_IP']);site_health(v)
    need(smallfile(marker('enabled'),0o600)==raw and anchors()==old['anchors'] and
         current_messenger(release,old['image'],True)==m and sfu_check(v)==sfu,'current-anchor-drift')
    print('Exact already-committed release and ordinary voice locally verified (no service changes)')

def drain(release,origin):
    raw,old,v,m,sfu=check_current(release,origin)
    target=image_id(release);image_check(release,target)
    local_health(m,v['PHARA_REGULAR_VOICE_CONTROL_IP']);site_health(v);public_dns();ledger()
    r={'version':1,'phase':'draining','old':old,'targetRelease':release,'targetImage':target,'oldSources':source_hashes(ROOT),'newSources':source_hashes(STAGE),'configSHA':sha(CONFIG),'currentMessenger':m,'sfu':sfu,'textCommitted':False,'schema':same_schema(old)}
    phase('draining');create(marker('transition'),canonical(r));sync_dir()
    need(smallfile(marker('enabled'),0o600)==raw,'enabled-drift')
    marker('enabled').unlink();sync_dir()
    halt(m,'messenger');exact_sfu(sfu);halt(sfu,'livekit')
    change(r,'deploying-text');print('Managed voice drained; exact baseline release may proceed')
def finish(release,origin):
    phase('text-commit');r,v=tx_for(release,origin);need(r['phase']=='deploying-text' and not r['textCommitted'],'text-phase')
    image=r['targetImage'];image_check(release,image);stored_release(release);need(source_hashes(ROOT)==r['newSources'],'committed-source-drift')
    ledger();new_anchors=verify_anchors(r['old']['anchors'],release,image)
    baseline=current_messenger(release,image,False);expected_messenger_mounts(baseline,r['old'],False);site_health(v)
    # Durable baseline commit is recorded before any attempt to restart SFU.
    r=change(r,'new-text-ready',True)
    public_dns();need(sha(CONFIG)==r['configSHA'],'config-changed')
    compose(release,True,'config','--quiet')
    r=change(r,'reapplying')
    phase('reapplying-sfu');exact_sfu(r['sfu']);need(view('container',r['sfu'],'.State.Running') is False,'sfu-not-drained')
    docker('container','start',r['sfu']);time.sleep(3);need(sfu_check(v)==r['sfu'],'sfu-restart-drift')
    phase('reapplying-messenger');recreate(release,True)
    i=current_messenger(release,image,True);expected_messenger_mounts(i,r['old'],True)
    private_config(i,r['sfu'],v);local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP']);time.sleep(7);local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP'])
    need(verify_anchors(r['old']['anchors'],release,image)==new_anchors and sfu_check(v)==r['sfu'],'continuation-anchor-drift');site_health(v)
    record={'release':release,'image':image,'anchors':new_anchors,'messenger':baseline,'messengerMounts':r['old']['messengerMounts'],'schema':r['schema']}
    old_contract(canonical(record))
    phase('voice-commit');need(smallfile(marker('transition'),0o600)==canonical(r) and not exists(name('enabled')),'commit-marker-drift')
    create(marker('enabled'),canonical(record));sync_dir();marker('transition').unlink();sync_dir()
    print('Managed release committed; ordinary voice locally ready (external media not measured)')
def recover(release,origin):
    phase('recovery')
    # No marker means preflight failed before any operation; do not mutate.
    if markers()==['enabled']:return
    r,v=tx_for(release,origin);old=r['old'];exact_sfu(r['sfu'])
    # Never infer compatibility after a migration or mixed file commit.
    ledger()
    chosen,image,sources=(release,r['targetImage'],r['newSources']) if r['textCommitted'] else (old['release'],old['image'],r['oldSources'])
    stored_release(chosen);need(source_hashes(ROOT)==sources,'recovery-source-ambiguous');image_check(chosen,image)
    now=anchors() if r['textCommitted'] else None
    if now is not None:verify_anchors(old['anchors'],chosen,image)
    else:
        for service in ('postgres','messenger-postgres','caddy'):
            i=ids(service);check_id(i,service);live(i)
            a=old['anchors'][service];need(i==a['id'] and view('container',i,'.Image')==a['image'] and [list(x) for x in mounts(i)]==a['mounts'] and sorted(nets(i))==a['networks'] and ports(i)==a['ports'],'recovery-anchor-drift')
    # Close only exact candidate voice transport, then baseline text recovery.
    m=ids('messenger')
    if m:check_id(m,'messenger');halt(m,'messenger')
    halt(r['sfu'],'livekit')
    if r['textCommitted']:recreate(chosen,False)
    else:compose(chosen,False,'up','-d','--wait','--wait-timeout','90','--no-deps','--no-build','--pull','never','app','platform','messenger')
    i=current_messenger(chosen,image,False);expected_messenger_mounts(i,old,False);verify_anchors(old['anchors'],chosen,image);site_health(v)
    r=change(r,'recovery-required');move_marker('transition','rollback',canonical(r));sync_dir()
    print('Managed voice continuation failed; verified '+('new' if r['textCommitted'] else 'old')+' text baseline restored; sticky rollback marker retained',file=sys.stderr)
def retry(release,origin):
    # Explicit operator recovery only after a previously verified text
    # restoration. Normal workflow never auto-retries a rollback marker.
    phase('retry-preflight');r,v=tx_for(release,origin,'rollback')
    need(r['phase']=='recovery-required','retry-phase')
    old=r['old'];chosen,image,sources=(release,r['targetImage'],r['newSources']) if r['textCommitted'] else (old['release'],old['image'],r['oldSources'])
    stored_release(chosen);need(source_hashes(ROOT)==sources,'retry-source-ambiguous');image_check(chosen,image);ledger()
    a=verify_anchors(old['anchors'],chosen,image);baseline=current_messenger(chosen,image,False);expected_messenger_mounts(baseline,old,False)
    exact_sfu(r['sfu']);need(view('container',r['sfu'],'.State.Running') is False,'retry-sfu-running')
    site_health(v);public_dns();compose(chosen,True,'config','--quiet')
    move_marker('rollback','transition',canonical(r));sync_dir();r=change(r,'retrying')
    try:
        phase('retry-sfu');docker('container','start',r['sfu']);time.sleep(3);need(sfu_check(v)==r['sfu'],'retry-sfu-drift')
        phase('retry-messenger');recreate(chosen,True);i=current_messenger(chosen,image,True);expected_messenger_mounts(i,old,True)
        private_config(i,r['sfu'],v);local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP']);time.sleep(7);local_health(i,v['PHARA_REGULAR_VOICE_CONTROL_IP'])
        need(verify_anchors(old['anchors'],chosen,image)==a and sfu_check(v)==r['sfu'],'retry-anchor-drift');site_health(v)
        record={'release':chosen,'image':image,'anchors':a,'messenger':baseline,'messengerMounts':old['messengerMounts'],'schema':r['schema']}
        old_contract(canonical(record));need(smallfile(marker('transition'),0o600)==canonical(r) and not exists(name('enabled')),'retry-marker-drift')
        create(marker('enabled'),canonical(record));sync_dir();marker('transition').unlink();sync_dir()
    except (Refusal,OSError,ValueError,KeyError,TypeError,tarfile.TarError) as e:
        print('Managed voice retry failed: '+PHASE+':'+safe_failure(e),file=sys.stderr)
        recover(release,origin);raise Refusal('retry-restored-text')
    print('Ordinary voice continuation restored on verified text baseline')
def paired_presence_authority(action,release,receipt):
    # This exception is available ONLY for the normalized same-schema
    # ordinary release under the exact inherited original lock. Separate
    # DDNS/schema/retry paths still call lock() without the exception.
    need(action in ("check","drain","finish","recover") and re.fullmatch("[a-f0-9]{64}",receipt),"presence-phase")
    need(not exists(".presence-private.enabled") and not exists(".presence-private.rollback") and exists(".presence-private.transition"),"presence-transition-marker")
    raw=smallfile(ROOT/".presence-private.transition",0o600);tx=strict(raw)
    need(tx.get("kind")=="presence-continuation" and tx.get("phase")=="old-baseline-verified" and tx["baseline"] is not None and tx["target"]["release"]==release and tx["target"]["stage"]==str(STAGE) and tx["target"]["artifactSHA"]==receipt and tx["target"]["schema"]==schema_gate().ordinary_pin(),"presence-transition-binding")
    paths=("deploy/presence-private-managed-adapter.py","deploy/presence-private-managed-transition.py")
    need(all(sha(STAGE/p)==tx["target"]["sources"][p] for p in paths),"presence-source-pin")
    # Explicit code approval, false in this source. No env/marker override.
    path=STAGE/paths[0];spec=importlib.util.spec_from_file_location("presence_bound_adapter",path);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
    need(m.APPROVED is True,"presence-execution-not-approved")
    path=STAGE/paths[1];spec=importlib.util.spec_from_file_location("presence_bound_transition",path);t=importlib.util.module_from_spec(spec);spec.loader.exec_module(t)
    need(set(tx)=={"kind","phase","old","target","baseline","targetText"} and tx["targetText"] is None and sha(STAGE/"phara-deploy-identities.json")==receipt,"presence-transition-shape")
    t.pins(tx["target"]["sources"]);t.marker_check(tx["old"],True);t.marker_check(tx["baseline"],False)
    need(all(tx["old"][k]==tx["baseline"][k] for k in ("release","image","schema","sources")),"presence-normalized-baseline")
    t.stable(tx["old"],tx["baseline"],t.DURABLE|{"platform"});t.topology_transform(tx["old"],tx["baseline"],True,False)
    if action in ("check","drain"):
        need(markers()==["enabled"] and hashlib.sha256(smallfile(marker("enabled"),0o600)).hexdigest()==tx["baseline"]["voiceSHA"],"presence-normalized-voice-marker")
    need(smallfile(ROOT/".presence-private.transition",0o600)==raw,"presence-transition-drift")
def main():
    global STAGE,OVERLAY,OWNER
    OWNER=os.geteuid()
    paired=len(sys.argv)==7 and sys.argv[5]=="--presence-transition"
    need(OWNER>0 and (len(sys.argv)==5 or paired) and sys.argv[1] in ('check','verify-current','drain','finish','recover','retry') and re.fullmatch('[a-f0-9]{64}',sys.argv[3]),'explicit-arguments')
    action,path,release,origin=sys.argv[1:5];STAGE=Path(path);OVERLAY=STAGE/'compose.voice-regular-direct.yaml'
    need(ROOT.resolve(strict=True)==ROOT and Path.cwd()==ROOT and STAGE.parent==ROOT and re.fullmatch(r'\.release\.[A-Za-z0-9]+',STAGE.name),'project-stage')
    directory(ROOT);directory(STAGE,0o700);lock(paired,STAGE,release,sys.argv[6] if paired else None);select_workspace()
    if paired:paired_presence_authority(action,release,sys.argv[6])
    need(not any(exists('.voice-pilot.'+s) for s in ('enabled','transition','rollback')) and exists('.messenger.enabled') and not exists('.messenger.transition'),'other-mode')
    if action=='check':check_current(release,origin)
    elif action=='verify-current':verify_current(release,origin)
    elif action=='drain':drain(release,origin)
    elif action=='finish':finish(release,origin)
    elif action=='recover':recover(release,origin)
    else:retry(release,origin)
if __name__=='__main__':
    try:main()
    except (Refusal,OSError,ValueError,KeyError,TypeError,tarfile.TarError) as e:
        sys.exit('Managed voice operation refused/incomplete: '+PHASE+':'+safe_failure(e))
