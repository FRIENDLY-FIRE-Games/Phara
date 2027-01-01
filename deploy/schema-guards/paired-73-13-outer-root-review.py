#!/usr/bin/env python3
"""Review-only one-session outer root launcher. Initially closed; no production
admission. Trusted wrapper itself must be separately root-owned, exact-pinned
source. It never imports deploy-owned stage code as root. The exact limited
root module bundle is copied as verified bytes into a fresh root-only directory
before any root-side execution; child imports only after actual UID/GID drop.
"""
import argparse,hashlib,json,os,pathlib,re,select,stat,sys,threading,time,types
ROOT=pathlib.Path('/opt/phara');TRUST_PARENT=pathlib.Path('/root');HEX=re.compile('[0-9a-f]{64}');ROOT_PREFIX='phara-paired-73-13-';OUTER_REVISION='receipt1';P='deploy/schema-guards/paired-73-13-';BIND=P+'operator-binding.py';CLOSED=b'REVIEWED_ACCEPTANCE_SHA256=None';MAX=1<<20;ARCHIVE_MAX=1<<30
MAIN='715d5dff181c740ecda84d293f66adeda2c9697ca86329f542118f49dfdfc8bb';TREE='624d58ca86bc987b7cfb4c7b08e2fe138f2e792e27a17394aa977fcb77e7a8e9';DRIVER='915242025ce57dcea8309a8bb9c9d4914da4a5f80c714e5a577768f9b4f1c440';DRIVER_TREE='3262ce7bfaf97b353b4f6eb3c2c4caff8c85b6cee86561ee50246e9faf89d8a8';ORIGIN='https://phara.friendlyfire.games'
REVIEWED_ROOT_ACCEPTANCE_SHA256=None
REVIEWED_STAGE_MANIFEST_SHA256=None
REVIEWED_ROOT_BUNDLE_SHA256=None
ROOT_MODULES={'binding':'operator-binding','stage_binding':'operator-stage-binding','launch':'operator-launch','broker':'operator-root-broker','root_hold':'operator-root-hold','hold':'operator-hold-review'}
CHILD_MODULES={'adapter':'maintenance-adapter','observation':'operator-observation','recipient':'operator-recipient','render':'maintenance-render','capture':'operator-capture','restore':'operator-isolated-restore','receipts':'operator-receipts','helper_promotion':'operator-helper-promotion','compose_promotion':'operator-compose-promotion','runtime':'operator-runtime','ingress':'ingress','broker':'operator-root-broker','marker':'operator-marker-driver','gateway':'operator-gateway','release_state':'operator-release-state'}
PAYLOAD={'phara-image.tar.gz','phara-backup-image.tar.gz','phara-deploy-identities.json'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(raw):return hashlib.sha256(raw).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def unique(items):
 d={}
 for k,v in items:need(k not in d,'outer-duplicate-json');d[k]=v
 return d
def js(raw):need(type(raw)is bytes and 0<len(raw)<=MAX,'outer-json-size');return json.loads(raw,object_pairs_hook=unique)
def valid(s):return type(s)is str and HEX.fullmatch(s) is not None
def gates():need(all(valid(p) for p in (REVIEWED_ROOT_ACCEPTANCE_SHA256,REVIEWED_STAGE_MANIFEST_SHA256,REVIEWED_ROOT_BUNDLE_SHA256)),'outer-production-admission-closed')
def ordinary_stage(name):return type(name)is str and re.fullmatch(r'\.release\.[A-Za-z0-9]+',name) is not None and re.fullmatch(r'\.release\.[a-f0-9]{32}',name) is None
def wrapper_name():gates();return 'phara-paired-73-13-outer-'+REVIEWED_STAGE_MANIFEST_SHA256[:24]+'-'+OUTER_REVISION+'.py'
def scratch_name():gates();return ROOT_PREFIX+REVIEWED_ROOT_ACCEPTANCE_SHA256[:24]+'-'+REVIEWED_STAGE_MANIFEST_SHA256[:24]+'-'+OUTER_REVISION
def bounded_error(phase,e):
 frames=[];tb=e.__traceback__
 while tb:
  f=tb.tb_frame;name=pathlib.Path(f.f_code.co_filename).name;func=f.f_code.co_name
  if re.fullmatch(r'[A-Za-z0-9_.-]{1,120}',name) and re.fullmatch(r'[A-Za-z0-9_<>]{1,80}',func):frames.append({'file':name,'function':func,'line':tb.tb_lineno})
  tb=tb.tb_next
 kind=type(e).__name__;return {'phase':phase,'errorClass':kind if re.fullmatch(r'[A-Za-z0-9_]{1,80}',kind) else 'Other','frames':frames[-6:]}
def report_refusal(phase,e):print('OPERATOR_REFUSED '+canon(bounded_error(phase,e)).decode('ascii'),file=sys.stderr,flush=True)
def safe(n):
 return type(n)is str and 0<len(n)<=240 and (n=='.env.messenger.example' or re.fullmatch(r'[A-Za-z0-9_-][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*',n) is not None) and all(x not in ('','.','..') for x in n.split('/')) and not ('\\' in n or ':' in n)
def exact_dir(p,owner,mode=0o700):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and not p.is_symlink() and s.st_uid==owner and stat.S_IMODE(s.st_mode)==mode,'outer-directory')
def read_file(p,owner,limit=MAX,expected=None):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid==owner and s.st_nlink==1 and not s.st_mode&0o022 and 0<s.st_size<=limit and (expected is None or s.st_size==expected),'outer-source-file');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'outer-source-race');chunks=[];count=0
  while chunk:=os.read(fd,min(1<<20,limit+1-count)):
   count+=len(chunk);need(count<=s.st_size,'outer-source-size');chunks.append(chunk)
  need(count==s.st_size,'outer-source-size');return b''.join(chunks)
 finally:os.close(fd)
def filehash(p,owner,expected):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and not p.is_symlink() and s.st_uid==owner and s.st_nlink==1 and not s.st_mode&0o022 and s.st_size==expected and 0<expected<=ARCHIVE_MAX,'outer-stage-file');fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW);h=hashlib.sha256();n=0
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'outer-stage-race')
  while chunk:=os.read(fd,1<<20):n+=len(chunk);need(n<=expected,'outer-stage-size');h.update(chunk)
  need(n==expected,'outer-stage-size');return h.hexdigest()
 finally:os.close(fd)
def write_root(p,raw):
 fd=os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o400)
 try:
  with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(fd)
 finally:os.close(fd)
 s=p.lstat();need(s.st_uid==0 and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o400,'outer-root-copy-metadata')
def syncdir(p):
 fd=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:os.fsync(fd)
 finally:os.close(fd)
def load_bytes(name,raw,where):
 # Root callers supply only already pinned root-owned bytes. No sys.path or
 # importlib loader from mutable stage. Child modules execute after UID drop.
 m=types.ModuleType('paired_trusted_'+name);m.__file__=str(where);sys.modules[m.__name__]=m;exec(compile(raw,str(where),'exec'),m.__dict__);return m

def acceptance_shape(raw):
 a=js(raw);need(canon(a)==raw and sha(raw)==REVIEWED_ROOT_ACCEPTANCE_SHA256 and a['targetProductCommit']==MAIN and a['targetProductTree']==TREE and a['driverSourceCommit']==DRIVER and a['driverSourceTree']==DRIVER_TREE and valid(a['targetReceiptSHA256']) and len(a['driverFiles'])==34,'outer-acceptance-exact');return a

def stage_shape(raw,stage,acceptance):
 m=js(raw);need(canon(m)+b'\n'==raw and sha(raw)==REVIEWED_STAGE_MANIFEST_SHA256 and m['format']==1 and m['status']=='reviewed-inactive-stage' and m['stagePath']==str(stage) and m['targetProductCommit']==MAIN and m['targetProductTree']==TREE and m['driverSourceCommit']==DRIVER and m['driverSourceTree']==DRIVER_TREE and m['targetReceiptSHA256']==acceptance['targetReceiptSHA256'] and m['artifact']==acceptance['artifact'] and m['acceptancePin']==REVIEWED_ROOT_ACCEPTANCE_SHA256 and m['rootTrust']=='EXTERNAL_ROOT_BUNDLE_REQUIRED' and m['composeTopology'] in ('regular-exact','rendered-exact'),'outer-stage-manifest-exact');entries=m['entries'];need(type(entries)is dict and len(entries)==127 and set(PAYLOAD)<=set(entries) and sum(x['origin']=='driver-closed' for x in entries.values())==34 and set(acceptance['driverFiles'])=={n for n,x in entries.items() if x['origin']=='driver-closed'},'outer-stage-inventory')
 for n,x in entries.items():
  need(safe(n) and not n.endswith('.env') and type(x)is dict and set(x)=={'sha256','bytes','mode','origin','local'} and valid(x['sha256']) and type(x['bytes'])is int and 0<x['bytes']<=(ARCHIVE_MAX if n in PAYLOAD and n.endswith('.gz') else MAX) and x['mode'] in ('0600','0700') and x['origin'] in ('product','driver-closed','official-payload') and x['local']==('payload/' if n in PAYLOAD else 'source-stage/')+n and (x['origin']=='official-payload')==(n in PAYLOAD),'outer-stage-entry')
 return m

def verify_stage(stage,owner,entries):
 exact_dir(stage,owner);seen=set()
 for base,dirs,files in os.walk(stage,followlinks=False):
  for n in dirs:
   p=pathlib.Path(base)/n;s=p.lstat();need(p.resolve()==p and stat.S_ISDIR(s.st_mode) and not p.is_symlink() and s.st_uid==owner and not s.st_mode&0o022,'outer-stage-subdir')
  for n in files:
   p=pathlib.Path(base)/n;rel=p.relative_to(stage).as_posix();need(rel in entries and rel not in seen,'outer-stage-extra');x=entries[rel];need(stat.S_IMODE(p.lstat().st_mode)==int(x['mode'],8) and filehash(p,owner,x['bytes'])==x['sha256'],'outer-stage-entry-digest');seen.add(rel)
 need(seen==set(entries),'outer-stage-missing');return True

def install_receipt_transport(stage,entry,raw):
 # Only the authenticated, nonsecret public receipt Python source is copied;
 # no private bundle, stage chmod, credentials, or arbitrary path. /run is
 # root-controlled and indexed by the exact stage and receipt source digest.
 need(os.geteuid()==0 and sys.platform=='linux' and stage.parent==ROOT and ordinary_stage(stage.name),'outer-receipt-root-stage')
 need(type(entry)is dict and type(raw)is bytes and 0<len(raw)<=MAX and type(entry['bytes'])is int and entry['bytes']==len(raw) and valid(entry['sha256']) and sha(raw)==entry['sha256'],'outer-receipt-exact-stage-source')
 parent=pathlib.Path('/run');ps=parent.lstat();need(parent.resolve(strict=True)==parent and stat.S_ISDIR(ps.st_mode) and ps.st_uid==0 and ps.st_gid==0 and not ps.st_mode&0o022,'outer-receipt-parent')
 name='phara-paired-receipt-'+sha(canon({'stage':str(stage),'sha256':entry['sha256']}));leaf='schema-backup-receipt.py';dest=parent/name
 # New directory starts private, then root-only writes one ordinary file.
 # Never reuse, remove, overwrite or broaden any pre-existing object.
 fd=os.open(parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:
  actual=os.fstat(fd);need((actual.st_dev,actual.st_ino)==(ps.st_dev,ps.st_ino),'outer-receipt-parent-race')
  need(not os.path.lexists(dest),'outer-receipt-collision');os.mkdir(name,0o700,dir_fd=fd)
  child=os.open(name,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=fd)
  try:
   ds=os.fstat(child);need(ds.st_uid==0 and ds.st_gid==0 and stat.S_IMODE(ds.st_mode)==0o700,'outer-receipt-new-directory')
   file_fd=os.open(leaf,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600,dir_fd=child)
   try:
    with os.fdopen(file_fd,'wb',closefd=False) as out:out.write(raw);out.flush();os.fsync(file_fd)
    fs=os.fstat(file_fd);need(stat.S_ISREG(fs.st_mode) and fs.st_uid==0 and fs.st_gid==0 and fs.st_nlink==1 and fs.st_size==len(raw),'outer-receipt-new-file')
    os.fchmod(file_fd,0o444);os.fsync(file_fd)
   finally:os.close(file_fd)
   # Search-only for the deployed child, no listing or mutation; the exact
   # single file is public source and is rehashed before every child bind.
   os.fchmod(child,0o711);os.fsync(child)
  finally:os.close(child)
  os.fsync(fd)
 finally:os.close(fd)
 ds=dest.lstat();p=dest/leaf;fs=p.lstat()
 need(dest.resolve(strict=True)==dest and ds.st_uid==0 and ds.st_gid==0 and stat.S_IMODE(ds.st_mode)==0o711 and p.resolve(strict=True)==p and stat.S_ISREG(fs.st_mode) and fs.st_uid==0 and fs.st_gid==0 and fs.st_nlink==1 and stat.S_IMODE(fs.st_mode)==0o444 and fs.st_size==len(raw),'outer-receipt-copy-metadata')
 need(sha(read_file(p,0,expected=len(raw)))==entry['sha256'],'outer-receipt-copy-bytes')
 return True

def root_bundle(acceptance,read_stage):
 # The external acceptance and root-bundle hashes are compiled by independent
 # reviewer. A deploy-owned stage is data only: never directly imported root.
 pin=REVIEWED_ROOT_ACCEPTANCE_SHA256;members={};original=None
 for role,name in ROOT_MODULES.items():
  path=P+name+'.py';raw=read_stage(path);expected=acceptance['driverFiles'][path]
  if role=='binding':
   opened=b"REVIEWED_ACCEPTANCE_SHA256='"+pin.encode('ascii')+b"'";need(raw.count(opened)==1 and CLOSED not in raw,'outer-binding-pin-only');original=raw.replace(opened,CLOSED);need(sha(original)==expected,'outer-binding-predecessor');members['binding.closed.py']=original
  else:need(sha(raw)==expected,'outer-root-module-pin')
  members[name+'.py']=raw
 index={'format':1,'acceptanceSHA256':pin,'stageManifestSHA256':REVIEWED_STAGE_MANIFEST_SHA256,'files':{n:sha(b) for n,b in members.items()}}
 need(original is not None and sha(canon(index))==REVIEWED_ROOT_BUNDLE_SHA256,'outer-root-bundle-pin');return members,index

def install_root_bundle(members,index,acceptance_raw,stage_raw):
 # This copy routine is reachable only after all three reviewed gates and
 # exact complete stage verification. Root owns destination, never overwrite.
 exact_dir(TRUST_PARENT,0);dest=TRUST_PARENT/scratch_name();need(not os.path.lexists(dest),'outer-root-bundle-collision');os.mkdir(dest,0o700);exact_dir(dest,0)
 for n,b in {**members,'root-bundle.json':canon(index),'acceptance.json':acceptance_raw,'stage-manifest.json':stage_raw}.items():need(safe(n) and '/' not in n,'outer-root-copy-name');write_root(dest/n,b)
 syncdir(dest);syncdir(TRUST_PARENT)
 for n,h in index['files'].items():need(sha(read_file(dest/n,0))==h,'outer-root-copy-drift')
 return dest

PROMPT_KEYS={'exact-paired-maintenance-and-interruption':(), 'pre-interruption-exact-plan':('combinedApprovalSHA256','rootPreflightSHA256','privateKeysSHA256','backupImages','capacity','renderReceiptSHA256','receiptTransportSHA256'), 'dedicated-retained-recovery-recipient':('combinedApprovalSHA256','oldRelease','targetRelease','originalRecipientsSHA256','maintenanceRecipientSHA256','isolatedRecipientsSHA256'), 'exact-independent-old-recovery-point':('combinedApprovalSHA256','pairSHA256','restoreSHA256'), 'exact-target-backup-helper-promotion':('combinedApprovalSHA256','targetRelease','artifactSHA256','oldStacks','targetStacks','prepointSHA256','preRestoreSHA256'), 'exact-target-controller-promotion':('combinedApprovalSHA256','promotionManifestSHA256','targetRelease','artifactSHA256','targetSourceSHA256','postpointSHA256','postrestoreSHA256')}
def public_value(v,depth=0):
 need(depth<=4,'outer-prompt-depth')
 if type(v) is dict:
  need(len(v)<=24 and all(type(k)is str and re.fullmatch('[A-Za-z][A-Za-z0-9]*',k) for k in v),'outer-prompt-field');return {k:public_value(x,depth+1) for k,x in v.items()}
 if type(v) is int:need(0<=v<2**63,'outer-prompt-number');return v
 if type(v) is bool:return v
 need(type(v)is str and (valid(v) or re.fullmatch(r'(?:sha256:|phara-backup:)[a-f0-9]{64}',v)),'outer-prompt-value');return v
def prompt_value(label,v):
 need(label in PROMPT_KEYS and type(v)is dict,'outer-prompt-label')
 if label=='exact-paired-maintenance-and-interruption':
  p=v['plan'];need(v['ingressInterruption'] is True and v['voiceInterruption'] is True and p['targetRelease']==MAIN and valid(p['oldRelease']) and valid(v['artifactSHA256']),'outer-prompt-scope');return {'oldRelease':p['oldRelease'],'targetRelease':p['targetRelease'],'sourceSchema':'72/11','targetSchema':'73/13','artifactSHA256':v['artifactSHA256'],'websiteAndVoiceInterruption':True,'existingBoardPresenceChannelInfoVoicePreserved':True,'additionalDeliveryEnabled':False}
 need(set(v)==set(PROMPT_KEYS[label]),'outer-prompt-keys');return public_value({k:v[k] for k in PROMPT_KEYS[label]})
INITIAL_APPROVAL_SECONDS=1800
BROKER_RPC_SECONDS=45
INITIAL_TTY_MARGIN_SECONDS=5
class InitialApprovalBroker:
 # Narrow facade for the immutable launch initial handshake only. No command
 # dispatch or RPC changes; restore pinned 45s before constructing original
 # Client. Each side may use only the socket commissioned by original channel.
 def __init__(self,broker):self._broker=broker;self._parent_fd=None;self._child_fd=None;self._client_created=False
 def channel(self):
  need(self._parent_fd is None and self._child_fd is None,'outer-initial-channel-once');parent,child=self._broker.channel()
  try:
   need(parent.gettimeout() is None and child.gettimeout()==BROKER_RPC_SECONDS,'outer-original-broker-timeout');self._parent_fd=parent.fileno();self._child_fd=child.fileno();child.settimeout(INITIAL_APPROVAL_SECONDS);need(child.gettimeout()==INITIAL_APPROVAL_SECONDS and parent.gettimeout() is None,'outer-initial-handshake-timeout');return parent,child
  except Exception:parent.close();child.close();raise
 def Client(self,sock):
  need(not self._client_created and sock.fileno()==self._child_fd and sock.gettimeout()==INITIAL_APPROVAL_SECONDS,'outer-initial-approved-socket');sock.settimeout(BROKER_RPC_SECONDS);need(sock.gettimeout()==BROKER_RPC_SECONDS,'outer-original-rpc-timeout-restored');self._client_created=True;return self._broker.Client(sock)
 def serve(self,sock,transport):
  need(sock.fileno()==self._parent_fd and sock.gettimeout() is None,'outer-original-root-broker-socket');return self._broker.serve(sock,transport)
def initial_terminal_seconds(v):
 expires=v['plan']['expiresAt'];need(type(expires)is int,'outer-initial-plan-expiry');remaining=expires-time.time();need(0<remaining<=3600,'outer-initial-plan-expired-or-future');seconds=min(INITIAL_APPROVAL_SECONDS-INITIAL_TTY_MARGIN_SECONDS,remaining-INITIAL_TTY_MARGIN_SECONDS);need(seconds>0,'outer-initial-plan-time-insufficient');return seconds
def bounded_terminal_line(fd,seconds):
 # Canonical tty normally releases a line at once. Monotonic deadline and
 # select/read also bound partial input on a noncanonical terminal. No input
 # bytes are included in diagnostics, and at most 128 are ever accepted.
 need(seconds>0 and seconds<INITIAL_APPROVAL_SECONDS,'outer-initial-terminal-budget');deadline=time.monotonic()+seconds;buf=b''
 while len(buf)<128:
  remain=deadline-time.monotonic();need(remain>0,'outer-initial-terminal-timeout');ready,_,_=select.select([fd],[],[],remain);need(bool(ready) and time.monotonic()<deadline,'outer-initial-terminal-timeout');chunk=os.read(fd,128-len(buf));need(bool(chunk),'outer-initial-terminal-eof');buf+=chunk
  if b'\n' in buf:
   need(buf.endswith(b'\n') and buf.count(b'\n')==1,'outer-initial-terminal-line');return buf.decode('ascii').strip()
 raise Refused('outer-initial-terminal-line')
PROGRESS_INTERVAL_SECONDS=10
PROGRESS_TEXT={
 'stage-checks':'Checking exact staged files and trusted source. No service changes.',
 'readonly':'Read-only preflight in progress. No services stopped.',
 'initial-wait':'Waiting for your first exact approval. No services stopped.',
 'preinterrupt':'Initial approval received. Checking resources and render prerequisites before downtime; keep terminal open.',
 'approval-wait':'Waiting for your actual exact approval at the terminal. No automatic continuation.',
 'working':'Working toward the next checkpoint. Keep this terminal open.'}
def emit_status(state,elapsed=None):
 # Observational only: fixed public strings, bounded elapsed integer, no
 # caller payload, journal, configuration, commands, secrets, or digest.
 try:
  text=PROGRESS_TEXT.get(state)
  if text is None:return
  if elapsed is not None:
   if type(elapsed)is not int or elapsed<0:return
   text='Still running (elapsed '+str(min(elapsed,864000))+' s): '+text
  raw=('[Phara] '+text+'\n').encode('ascii')
  # Never block the operation if stderr is unavailable/backpressured.
  if select.select([],[2],[],0)[1]:os.write(2,raw)
 except Exception:pass
class Progress:
 # Construct and start only inside actual post-fork child callbacks. Root has
 # no active thread before launch/fork. No operation state is inferred.
 def __init__(self,state):self.state=state;self.event=threading.Event();self.lock=threading.Lock();self.thread=None;self.started=time.monotonic()
 def start(self):
  emit_status(self.state)
  try:self.thread=threading.Thread(target=self._beat,name='phara-observational-progress',daemon=True);self.thread.start()
  except Exception:self.thread=None
 def _beat(self):
  while not self.event.wait(PROGRESS_INTERVAL_SECONDS):
   with self.lock:state=self.state
   emit_status(state,int(time.monotonic()-self.started))
 def set(self,state):
  if state not in PROGRESS_TEXT:return
  with self.lock:self.state=state
  emit_status(state)
 def stop(self):
  self.event.set()
  if self.thread is not None:
   try:self.thread.join(timeout=1)
   except Exception:pass

class Console:
 def __init__(self):self.progress=None
 def confirm_exact(self,label,v,digest):
  need(valid(digest) and sha(canon(v))==digest,'outer-prompt-digest');display=prompt_value(label,v);raw=canon(display);need(len(raw)<=8192,'outer-prompt-bound')
  # Only bounded digest metadata from fixed reviewed fields, no private keys,
  # credentials, DSN, unstructured exception, raw health or configuration.
  if self.progress is not None:self.progress.set('approval-wait')
  with open('/dev/tty','w',encoding='utf-8',buffering=1) as tty_out, open('/dev/tty','r',encoding='utf-8') as tty_in:
   tty_out.write('\n'+label+'\n'+raw.decode('ascii')+'\nConfirm exact SHA256 '+digest+' (paste digest, other input refuses):\n');tty_out.flush();answer=bounded_terminal_line(tty_in.fileno(),initial_terminal_seconds(v)) if label=='exact-paired-maintenance-and-interruption' else tty_in.readline(128).strip()
  need(answer==digest,'outer-operator-refused')
  if self.progress is not None:self.progress.set('working')
  return digest

def normalize_child_environment(owner):
 # sudo's root HOME may survive fork/setuid; Docker Compose then searches the
 # inaccessible root CLI plugin/config directory. Only the exact post-drop
 # deploy identity may reset its own process environment. Root parent, tty,
 # inherited original FD9 and trusted root broker remain untouched.
 import pwd
 user=pwd.getpwuid(owner);need(owner>0 and user.pw_uid==owner and user.pw_name=='phara-deploy' and user.pw_gid>0 and os.getuid()==os.geteuid()==owner and os.getgid()==os.getegid()==user.pw_gid,'outer-child-pwd-identity')
 home=pathlib.Path(user.pw_dir);need(home.is_absolute() and home.resolve(strict=True)==home,'outer-child-pwd-home-path');s=home.lstat();need(stat.S_ISDIR(s.st_mode) and not home.is_symlink() and s.st_uid==owner and not s.st_mode&0o022,'outer-child-pwd-home-owner')
 env={'PATH':'/usr/bin:/bin','HOME':str(home),'USER':user.pw_name,'LOGNAME':user.pw_name,'LANG':'C','LC_ALL':'C','DOCKER_HOST':'unix:///var/run/docker.sock'}
 os.environ.clear();os.environ.update(env);need(pathlib.Path.home()==home and dict(os.environ)==env,'outer-child-clean-environment');return True
def assemble(stage,acceptance,entries,owner,root_mods):
 # Called in actual deploy UID/GID child only, under inherited original FD9.
 state={};console=Console()
 def prepare_child():
  progress=None
  try:
   need(os.geteuid()==owner and owner>0 and pathlib.Path.cwd()==ROOT,'outer-child-owner');normalize_child_environment(owner);progress=Progress('readonly');progress.start();mods=types.SimpleNamespace()
   for role,name in CHILD_MODULES.items():
    n=P+name+'.py';raw=read_file(stage/n,owner,expected=entries[n]['bytes']);need(sha(raw)==entries[n]['sha256'],'outer-child-module-drift');setattr(mods,role,load_bytes(role,raw,stage/n))
   preflight=mods.adapter.LivePreflight(stage,MAIN,ORIGIN,acceptance['targetReceiptSHA256']);prepared,_,_=preflight.prepare();need(prepared['plan']['targetImage']==acceptance['images']['app']['actualInstalledID'],'outer-actual-installed-app-id');images=root_mods['binding'].backup_images(preflight,prepared);need(images['target']['workspace']['image']==images['target']['messenger']['image']==acceptance['images']['backup']['actualInstalledID'],'outer-actual-installed-backup-id');state.update(preflight=preflight,modules=mods,prepared=prepared);progress.stop();emit_status('initial-wait');return prepared
  except Exception as e:report_refusal('child-readonly-preflight',e);raise
  finally:
   if progress is not None:progress.stop()
 def run_child(prepared,digest,client):
  progress=None
  try:
   need(os.geteuid()==owner and state.get('prepared')==prepared,'outer-child-prepared');progress=Progress('preinterrupt');console.progress=progress;progress.start();return root_mods['binding'].Driver(state['preflight'],state['modules'],client,console,acceptance).run(prepared,digest)
  except Exception as e:report_refusal('child-driver',e);raise
  finally:
   console.progress=None
   if progress is not None:progress.stop()
 return prepare_child,run_child,console.confirm_exact

def launch(stage,acceptance_input,manifest_input):
 gates();need(sys.platform=='linux' and os.geteuid()==0 and sys.flags.isolated,'outer-root-isolated');# This very wrapper must already be independently installed as root-owned trusted source.
 wrapper=pathlib.Path(__file__).resolve(strict=True);need(pathlib.Path(__file__)==wrapper and wrapper.parent==TRUST_PARENT and wrapper.name==wrapper_name(),'outer-wrapper-location');s=wrapper.lstat();need(stat.S_ISREG(s.st_mode) and s.st_uid==0 and s.st_nlink==1 and not s.st_mode&0o022,'outer-wrapper-owner')
 import pwd
 owner=pwd.getpwnam('phara-deploy').pw_uid;need(owner>0 and stage.parent==ROOT and stage.resolve()==stage and ordinary_stage(stage.name),'outer-stage-path-or-reserved-archive-delta-name')
 # Inputs are data files from deploy owner; exact externally compiled SHA pins,
 # not file paths or caller approvals, authorize their bytes. No import.
 emit_status('stage-checks');acceptance_raw=read_file(acceptance_input,owner);stage_raw=read_file(manifest_input,owner);acceptance=acceptance_shape(acceptance_raw);manifest=stage_shape(stage_raw,stage,acceptance);entries=manifest['entries'];verify_stage(stage,owner,entries)
 def read_stage(n):need(safe(n) and n in entries and entries[n]['bytes']<=MAX,'outer-stage-read');b=read_file(stage/n,owner,expected=entries[n]['bytes']);need(sha(b)==entries[n]['sha256'],'outer-stage-read-sha');return b
 members,index=root_bundle(acceptance,read_stage);trusted=install_root_bundle(members,index,acceptance_raw,stage_raw);mods={}
 for role,name in ROOT_MODULES.items():
  n=name+'.py';b=read_file(trusted/n,0);need(sha(b)==index['files'][n],'outer-root-import-pin');mods[role]=load_bytes(role,b,trusted/n)
 # The pure root-owned stage binder validates closed predecessor byte delta,
 # official receipt, installed identity declarations and exact evidence.
 before=read_file(trusted/'binding.closed.py',0);proof=mods['stage_binding'].verify_acceptance(acceptance,before,read_stage,read_stage('phara-deploy-identities.json'));need(proof['acceptanceSHA256']==REVIEWED_ROOT_ACCEPTANCE_SHA256,'outer-stage-binding-proof');mods['binding'].acceptance_gate(acceptance)
 mods['launch'].root_lock(owner);verify_stage(stage,owner,entries);receipt_name='deploy/schema-backup-receipt.py';need(install_receipt_transport(stage,entries[receipt_name],read_stage(receipt_name)),'outer-receipt-transport-install');prepare,run,confirm=assemble(stage,acceptance,entries,owner,mods)
 result=mods['launch'].launch(mods['binding'],InitialApprovalBroker(mods['broker']),mods['root_hold'],mods['hold'],acceptance,owner,prepare,run,confirm);need(result=={'status':'target-ready-markers-cleared'},'outer-result');return result

def main():
 try:
  gates();p=argparse.ArgumentParser(description=__doc__);p.add_argument('--stage',required=True);p.add_argument('--acceptance',required=True);p.add_argument('--manifest',required=True);a=p.parse_args();print(json.dumps(launch(pathlib.Path(a.stage),pathlib.Path(a.acceptance),pathlib.Path(a.manifest)),sort_keys=True))
 except Exception as e:
  if isinstance(e,Refused):print('OPERATOR_REFUSED '+str(e),file=sys.stderr,flush=True)
  report_refusal('outer-root-or-launch',e);sys.exit(1)
if __name__=='__main__':main()
