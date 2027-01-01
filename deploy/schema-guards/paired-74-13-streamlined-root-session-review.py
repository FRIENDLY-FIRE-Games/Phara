"""Closed outer-session boundary primitives, no executable root admission.
Keep initial human approval deadline separate from 45s typed RPC. Root parent
possesses genuine terminal approval; child never sets or obtains root authority.
"""
import hashlib,json,os,pathlib,re,select,socket,stat,sys,time
MAX=65536;HEX=re.compile('[a-f0-9]{64}');INITIAL=1800;RPC=45;ROOT=pathlib.Path('/opt/phara');REVIEWED_ROOT_LAUNCHER_SHA256=None
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def digest(v):return hashlib.sha256(canon(v)).hexdigest()
def unique(items):
 d={}
 for k,v in items:need(k not in d,'session-duplicate-json');d[k]=v
 return d
def write_initial(sock,value):
 raw=canon(value)+b'\n';need(len(raw)<=MAX,'session-frame-size');sock.sendall(raw)
def read_initial(sock):
 # One byte reads avoid buffered read-ahead into subsequent 45s RPC stream.
 raw=bytearray();deadline=time.monotonic()+INITIAL
 while len(raw)<MAX:
  remaining=deadline-time.monotonic();need(remaining>0,'session-initial-deadline');sock.settimeout(remaining);b=sock.recv(1);need(bool(b),'session-initial-eof');raw+=b
  if b==b'\n':
   v=json.loads(raw,object_pairs_hook=unique);need(type(v)is dict and canon(v)+b'\n'==bytes(raw),'session-initial-canonical');return v
 raise Refused('session-frame-size')
def send_approved(parent,policy,authorization,explicit_operator_digest,now):
 # Called only by reviewed root process after its own actual TTY confirmation.
 # No caller-supplied substitute approval, no subsequent human prompts.
 need(parent.gettimeout() is None,'session-parent-initial-socket');s=policy.approve(authorization,explicit_operator_digest,now);need(s.auth()==authorization and s.singleOperatorApprovalSHA256==explicit_operator_digest,'session-human-approval-binding');write_initial(parent,{'authorization':authorization,'explicitOperatorDigest':explicit_operator_digest});return s
def accept_approved(child,policy,expected_prepared_sha,now):
 need(child.gettimeout()==INITIAL and valid(expected_prepared_sha),'session-child-initial-socket');v=read_initial(child);need(set(v)=={'authorization','explicitOperatorDigest'} and digest(v['authorization'])==v['explicitOperatorDigest'] and v['authorization']['preparedSHA256']==expected_prepared_sha,'session-approved-scope');s=policy.approve(v['authorization'],v['explicitOperatorDigest'],now);child.settimeout(RPC);return s

def normalize_identity(owner,expected_name):
 import pwd
 user=pwd.getpwuid(owner);need(owner>0 and user.pw_uid==owner and user.pw_name==expected_name and user.pw_gid>0 and os.getuid()==os.geteuid()==owner and os.getgid()==os.getegid()==user.pw_gid,'session-child-pwd-identity');home=pathlib.Path(user.pw_dir);need(home.is_absolute() and home.resolve(strict=True)==home,'session-child-home-path');s=home.lstat();need(stat.S_ISDIR(s.st_mode) and not home.is_symlink() and s.st_uid==owner and not s.st_mode&0o022,'session-child-home-owner');env={'PATH':'/usr/bin:/bin','HOME':str(home),'USER':user.pw_name,'LOGNAME':user.pw_name,'LANG':'C','LC_ALL':'C','DOCKER_HOST':'unix:///var/run/docker.sock'};os.environ.clear();os.environ.update(env);need(pathlib.Path.home()==home and dict(os.environ)==env,'session-child-clean-environment');return True
def normalize_child(owner):return normalize_identity(owner,'phara-deploy')
def drop_identity(owner,expected_name):
 import pwd
 need(os.geteuid()==0,'session-existing-root-required');u=pwd.getpwuid(owner);need(owner>0 and u.pw_uid==owner and u.pw_name==expected_name and u.pw_gid>0,'session-exact-owner-user');groups=os.getgrouplist(u.pw_name,u.pw_gid);need(type(groups)is list and u.pw_gid in groups and 0 not in groups and all(type(g)is int and g>0 for g in groups),'session-safe-existing-owner-groups');os.setgroups(groups);os.setgid(u.pw_gid);os.setuid(owner);need(os.getuid()==os.geteuid()==owner and os.getgid()==os.getegid()==u.pw_gid and 0 not in os.getgroups(),'session-drop-verified');return normalize_identity(owner,expected_name)
def drop_child(owner):return drop_identity(owner,'phara-deploy')

def verify_original_fd9(path,owner):
 import fcntl
 p=path.lstat();a=os.fstat(9);need(path.resolve(strict=True)==path and stat.S_ISREG(p.st_mode) and p.st_uid==owner and p.st_nlink==1 and stat.S_IMODE(p.st_mode)==0o600 and (p.st_dev,p.st_ino)==(a.st_dev,a.st_ino),'session-original-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB);return True
def bounded_terminal_line(fd,seconds):
 need(os.isatty(fd) and 0<seconds<INITIAL,'session-terminal-boundary');deadline=time.monotonic()+seconds;buf=bytearray()
 while len(buf)<128:
  rem=deadline-time.monotonic();need(rem>0,'session-terminal-deadline');ready,_,_=select.select([fd],[],[],rem);need(bool(ready) and time.monotonic()<deadline,'session-terminal-deadline');b=os.read(fd,128-len(buf));need(bool(b),'session-terminal-eof');buf+=b
  if b'\n' in buf:
   need(buf[-1:]==b'\n' and buf.count(b'\n')==1,'session-terminal-line');return bytes(buf[:-1])
 raise Refused('session-terminal-line')
class TerminalApproval:
 def __init__(self):self.used=False
 def request(self,authorization,now,max_seconds=INITIAL-5):
  # This is user input only, never a default/automatic answer. Root caller
  # must already have independently verified all immutable and live pins.
  need(not self.used and os.geteuid()==0 and sys.platform=='linux','session-terminal-existing-root');self.used=True;remaining=authorization['expiresAt']-now;need(type(remaining)is int and 5<remaining<=3600 and isinstance(max_seconds,(int,float)) and 0<max_seconds<INITIAL,'session-approval-expiry');h=digest(authorization);need(authorization['oldSchema']=={'workspace':72,'messenger':11} and authorization['targetSchema']=={'workspace':74,'messenger':13} and all(valid(authorization[k]) for k in ('oldRelease','targetRelease','artifactSHA256','targetSourceSHA256')),'session-terminal-exact-scope');scope={'oldRelease':authorization['oldRelease'],'targetRelease':authorization['targetRelease'],'oldSchema':authorization['oldSchema'],'targetSchema':authorization['targetSchema'],'artifactSHA256':authorization['artifactSHA256'],'maxPlannedOutageSeconds':authorization['maxPlannedOutageSeconds'],'existingFlagsPreserved':True,'additionalDeliveryEnabled':False,'websiteAndVoiceInterruption':True};fd=os.open('/dev/tty',os.O_RDWR|os.O_NOCTTY|os.O_NOFOLLOW)
  try:
   need(os.isatty(fd),'session-terminal-required');out=b'Exact prepared update: '+canon(scope)+b'\nOne approval for this exact digest only. No service changes yet.\nType APPROVE '+h.encode('ascii')+b' to continue, or close terminal to cancel.\n';need(os.write(fd,out)==len(out),'session-terminal-prompt-write');line=bounded_terminal_line(fd,min(max_seconds,INITIAL-5,remaining-5));need(line==b'APPROVE '+h.encode('ascii'),'session-terminal-not-approved');return h
  finally:os.close(fd)

def exact_accepted_product(acceptance,prepared,observed):
 # External immutable acceptance (not child data) binds both actual release and
 # image config IDs; the exact stage and artifact receipt are rechecked by the
 # independent deploy-owner preflight before this read-only root preparation.
 plan=prepared['plan'];need(plan['oldRelease']==acceptance['oldRelease'] and plan['targetRelease']==acceptance['targetProductCommit'] and plan['targetImage']==acceptance['targetAppImage'] and plan['oldImage']==acceptance['oldAppImage'] and prepared['oldPresence']['image']==acceptance['oldAppImage'] and prepared['targetSourceSHA256']==acceptance['targetSourceSHA256'] and prepared['artifactSHA256']==acceptance['targetImageReceiptSHA256'],'session-exact-accepted-product');images=observed['backupImages'];need(set(images)=={'old','target'} and all(set(images[w])=={'workspace','messenger'} for w in ('old','target')) and observed['transportAdapterSHA256']==acceptance['rootFiles']['deploy/schema-backup-receipt.py'] and all(images[w][k]=={'tag':'phara-backup:'+acceptance['oldRelease' if w=='old' else 'targetProductCommit'],'image':acceptance['oldBackupImage' if w=='old' else 'targetBackupImage']} for w in ('old','target') for k in ('workspace','messenger')),'session-exact-backup-images');return True

def prepare_root_authorization(modules,acceptance,root_index,prepared,observed,owner,now,max_outage):
 # Read-only root observations independently replace child root-preflight/key
 # values. Root resource plan is derived here, not accepted from child input.
 # No actual approval, marker, swap, network or service mutation occurs here.
 need(os.geteuid()==0 and sys.platform=='linux' and type(observed)is dict and set(observed)=={'backupImages','capacityProjectionSHA256','renderReceiptSHA256','transportAdapterSHA256'},'session-root-preapproval-observations');need(root_index['acceptanceSHA256']==digest(acceptance) and root_index['targetRelease']==acceptance['targetProductCommit'] and root_index['stagePath']==prepared['stage'],'session-root-index-stage-binding');exact_accepted_product(acceptance,prepared,observed);t=modules.root_hold.Transport(modules.hold,owner,digest(prepared),prepared);actual={**observed,'rootPreflightSHA256':t.preflight(),'privateKeysSHA256':t.keys(),'swapPlan':modules.swap.plan(observed['capacityProjectionSHA256'])};return modules.state.make_authorization(prepared,actual,now,max_outage)

def serve_approved_review(parent,modules,prepared,authorization,explicit_operator_digest,owner,receipt_raw,now):
 # Review-only composition: caller tests supply synthetic authorization, actual
 # parent launcher remains closed. Both root coordinator and RootSession verify
 # exact original digest independently before using the bounded private socket.
 coord=modules.coordinator.Coordinator(modules,prepared,authorization,explicit_operator_digest,owner,receipt_raw,now);session=modules.broker.RootSession(modules.state,coord,authorization,explicit_operator_digest,now);send_approved(parent,modules.state,authorization,explicit_operator_digest,now);modules.broker.serve_review(parent,session);return coord,session

def production(*unused):need(valid(REVIEWED_ROOT_LAUNCHER_SHA256),'session-production-admission-closed');raise Refused('actual-protected-terminal-and-root-assembly-not-admitted')
