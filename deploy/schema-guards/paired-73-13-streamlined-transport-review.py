"""Review-only protected nonsecret receipt-adapter transport. No CLI, no live
admission. Successor root/deploy coordinator must hold original FD9 and exact
single approval before copying or running the fixed isolated probe; no source
or credential mode changes. The actual container probe must pass before outage.
"""
import hashlib,json,os,pathlib,re,stat
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');ADAPTER='deploy/schema-backup-receipt.py';ADAPTER_SHA='c5eebb14a1f8f350ec31f9d5a4dfb36e4bdd6c0fb654c8b2f971b87df5d15187';DEST='schema-backup-receipt.py';MOUNT='/opt/phara/schema-backup-receipt.py';MAX=1<<20
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':')).encode('ascii')
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def copy_path(approval):
 need(valid(approval),'transport-approval');return ROOT/'.schema-maintenance'/('paired-'+approval)/'receipt-transport'/DEST

def read_fixed(path,owner,mode=None):
 s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and not path.is_symlink() and s.st_uid==owner and s.st_nlink==1 and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode) and 0<s.st_size<=MAX,'transport-source-file');fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'transport-file-race');b=os.read(fd,s.st_size+1);need(len(b)==s.st_size,'transport-file-size');return b
 finally:os.close(fd)
def protected_parent(path,owner):
 s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISDIR(s.st_mode) and not path.is_symlink() and s.st_uid==owner and stat.S_IMODE(s.st_mode)==0o700,'transport-protected-parent')
def syncdir(path):
 fd=os.open(path,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:os.fsync(fd)
 finally:os.close(fd)
def prepare_copy(stage,approval,lock_check):
 # Called only by successor coordinator AFTER explicit single approval, while
 # writers still live. Caller cannot select arbitrary files or writable mounts.
 # No root: owner retains original stage source (0600) unchanged. The copy is
 # nonsecret public repository code; mode0444 inside owner0700 parent permits
 # container UID10001 bind reads without exposing any credential or host path.
 lock_check();owner=os.geteuid();need(owner>0 and pathlib.Path.cwd()==ROOT and ROOT.resolve()==ROOT and stage.parent==ROOT and re.fullmatch(r'\.release\.[A-Za-z0-9]+',stage.name) and not re.fullmatch(r'\.release\.[a-f0-9]{32}',stage.name),'transport-host-stage-boundary');source=stage/ADAPTER;raw=read_fixed(source,owner,0o600);need(sha(raw)==ADAPTER_SHA,'transport-exact-nonsecret-code');dest=copy_path(approval)
 for p in (ROOT/'.schema-maintenance',dest.parent.parent):protected_parent(p,owner)
 need(not os.path.lexists(dest.parent),'transport-copy-directory-exists');os.mkdir(dest.parent,0o700);protected_parent(dest.parent,owner);fd=os.open(dest,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o400)
 try:
  os.fchmod(fd,0o444)
  with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(fd)
 finally:os.close(fd)
 syncdir(dest.parent);syncdir(dest.parent.parent);need(read_fixed(dest,owner,0o444)==raw and read_fixed(source,owner,0o600)==raw,'transport-copy-exact-readback');return {'path':str(dest),'sha256':ADAPTER_SHA,'mode':'0444'}
def copy_witness(approval,owner):
 dest=copy_path(approval);protected_parent(dest.parent,owner);need(sha(read_fixed(dest,owner,0o444))==ADAPTER_SHA,'transport-copy-drift');return dest

def probe_commands(approval,backup):
 # Exact authenticated backup image tag/id must be independently verified by
 # coordinator immediately before/after command. No network, DB or credentials,
 # only the actual UID10001 readonly bind + exact byte digest and compilation.
 path=copy_path(approval);need(type(backup)is dict and set(backup)=={'tag','image'} and type(backup['tag'])is str and re.fullmatch('phara-backup:[a-f0-9]{64}',backup['tag']) and type(backup['image'])is str and IMAGE.fullmatch(backup['image']),'transport-image-pin');script="import pathlib,hashlib; p=pathlib.Path('/opt/phara/schema-backup-receipt.py'); b=p.read_bytes(); assert hashlib.sha256(b).hexdigest()=='"+ADAPTER_SHA+"'; compile(b,str(p),'exec'); print('PHARA_RECEIPT_TRANSPORT_OK')"
 return ('run','--rm','--pull','never','--network','none','--read-only','--memory','64m','--memory-swap','64m','--pids-limit','32','--user','10001:10001','--cap-drop','ALL','--security-opt','no-new-privileges','--mount','type=bind,source='+str(path)+',target='+MOUNT+',readonly','--entrypoint','python3',backup['tag'],'-I','-c',script)
def verified_probe(runner,approval,backup,lock_check):
 lock_check();owner=os.geteuid();need(owner>0 and pathlib.Path.cwd()==ROOT,'transport-probe-boundary');path=copy_witness(approval,owner);runner.image_pin(backup['tag'],backup['image']);need(runner.view('image',backup['tag'],'.Config.User')=='10001:10001','transport-real-image-user');raw=runner.docker(*probe_commands(approval,backup),timeout=30);need(raw==b'PHARA_RECEIPT_TRANSPORT_OK\n' and copy_witness(approval,owner)==path,'transport-real-container-probe-failed');runner.image_pin(backup['tag'],backup['image']);return {'image':backup['image'],'adapterSHA256':ADAPTER_SHA,'probeResultSHA256':sha(raw)}
def rewrite_status(stage,approval,kind,argv):
 # Exact old backup-only status command only. Replace one specific source
 # bind, never add arbitrary service/argv; capture/empty commands unchanged.
 need(kind in ('workspace','messenger') and type(argv)is tuple and argv[0]=='compose' and argv.count('run')==1 and argv.count('--entrypoint')==1 and argv.count('-v')==1 and type(stage)is str and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',stage),'transport-status-shape');i=argv.index('-v');expected=stage+'/'+ADAPTER+':'+MOUNT+':ro';need(argv[i+1]==expected and argv[i-2:i]==('--entrypoint','python3'),'transport-exact-original-bind');service='workspace-backup' if kind=='workspace' else 'messenger-local-backup';need(argv[i+2:i+7]==(service,'-I',MOUNT,kind,'status') and len(argv)==i+8 and valid(argv[-1]),'transport-fixed-status-command');# Compose run supports its existing volume flag; the exact copy already exists and is rechecked, so no implicit host-path creation.
 mount=str(copy_path(approval))+':'+MOUNT+':ro';return argv[:i]+('-v',mount)+argv[i+2:]
