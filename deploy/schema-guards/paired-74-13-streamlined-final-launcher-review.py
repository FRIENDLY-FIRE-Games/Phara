"""Closed final one-session root launcher composition (source review only).
No CLI or production admission: external exact root/product/stage pins and
complete controller acceptance must be reviewed before opening. Never reuse
old outer scripts, historical c5 artifact or a caller-provided approval.
"""
import hashlib,json,os,pathlib,re,stat,sys,time,types,threading
ROOT=pathlib.Path('/opt/phara');TRUST=pathlib.Path('/root');P='deploy/schema-guards/';HEX=re.compile('[a-f0-9]{64}');MAX=1<<20;ARCHIVE_MAX=1<<30;ORIGIN='https://phara.friendlyfire.games';PAYLOAD={'phara-image.tar.gz','phara-backup-image.tar.gz','phara-deploy-identities.json'}
REVIEWED_ACCEPTANCE_SHA256=None;REVIEWED_ROOT_PROJECTION_SHA256=None;REVIEWED_ROOT_INDEX_SHA256=None;REVIEWED_ROOT_BUNDLE_SOURCE_SHA256=None;REVIEWED_FULL_STAGE_SHA256=None;REVIEWED_CONTROLLER_ACCEPTANCE_SHA256=None
CHILD={'adapter':P+'paired-74-13-maintenance-adapter-review.py','observation':P+'paired-74-13-operator-observation-review.py','binding':P+'paired-74-13-streamlined-binding-review.py','recipient':P+'paired-73-13-operator-recipient.py','capacity':P+'paired-74-13-streamlined-capacity-review.py','render':P+'paired-74-13-maintenance-render-review.py','capture':P+'paired-73-13-operator-capture.py','restore':P+'paired-74-13-operator-isolated-restore-review.py','receipts':P+'paired-74-13-operator-receipts-review.py','helper_promotion':P+'paired-74-13-operator-helper-promotion-review.py','compose_promotion':P+'paired-74-13-operator-compose-promotion-review.py','runtime':P+'paired-74-13-operator-runtime-review.py','ingress':P+'paired-74-13-ingress-review.py','marker':P+'paired-74-13-operator-marker-driver-review.py','gateway':P+'paired-73-13-operator-gateway.py','release_state':P+'paired-74-13-operator-release-state-review.py','machine':P+'paired-74-13-streamlined-machine-receipts-review.py','driver':P+'paired-74-13-streamlined-driver-review.py','recovery':P+'paired-73-13-streamlined-recovery-review.py'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def digest(v):return sha(canon(v))
def unique(items):
 d={}
 for k,v in items:need(k not in d,'launcher-duplicate-json');d[k]=v
 return d
def decoded(raw):need(type(raw)is bytes and 0<len(raw)<=MAX,'launcher-json-size');v=json.loads(raw,object_pairs_hook=unique);need(type(v)is dict and canon(v)==raw,'launcher-canonical-json');return v
def gates():need(all(valid(p) for p in (REVIEWED_ACCEPTANCE_SHA256,REVIEWED_ROOT_PROJECTION_SHA256,REVIEWED_ROOT_INDEX_SHA256,REVIEWED_ROOT_BUNDLE_SOURCE_SHA256,REVIEWED_FULL_STAGE_SHA256,REVIEWED_CONTROLLER_ACCEPTANCE_SHA256)),'launcher-production-admission-closed')
def safe(n):return type(n)is str and 0<len(n)<=240 and (n=='.env.messenger.example' or re.fullmatch(r'[A-Za-z0-9_-][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*',n) is not None) and all(x not in ('','.','..') for x in n.split('/')) and not ('\\' in n or ':' in n) and not n.endswith('.env')
def ordinary_stage(n):return type(n)is str and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',n) and not re.fullmatch(r'/opt/phara/\.release\.[a-f0-9]{32}',n)
def directory(p,owner,mode):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==owner and stat.S_IMODE(s.st_mode)==mode,'launcher-exact-directory');return s
def file_bytes(path,owner,mode,size,limit,return_raw=True):
 s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and s.st_uid==owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==mode and type(size)is int and 0<size<=limit and s.st_size==size,'launcher-exact-file');fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW);h=hashlib.sha256();chunks=[];count=0
 try:
  identity=lambda x:(x.st_dev,x.st_ino,x.st_uid,x.st_gid,x.st_mode,x.st_nlink,x.st_size,x.st_mtime_ns,x.st_ctime_ns);need(identity(os.fstat(fd))==identity(s),'launcher-file-open-race')
  while chunk:=os.read(fd,min(1<<20,size+1-count)):
   count+=len(chunk);need(count<=size,'launcher-file-size');h.update(chunk)
   if return_raw:chunks.append(chunk)
  need(count==size and identity(os.fstat(fd))==identity(s)==identity(path.lstat()),'launcher-file-read-race');return b''.join(chunks) if return_raw else h.hexdigest()
 finally:os.close(fd)
def trusted_file(parent,name,pin):
 p=parent/name;need(valid(pin) and name in ('acceptance.json','root-projection.json','full-stage.json','root-bundle.py','controller-acceptance.json'),'launcher-trusted-input-name');raw=file_bytes(p,0,0o400,p.lstat().st_size,MAX);need(sha(raw)==pin,'launcher-trusted-input-pin');return raw
def load_fixed(role,raw,where):
 # Root uses only exact separately trusted root-bundle.py; child uses fixed
 # stage role bytes after real UID drop. No sys.path insertion.
 name='paired74_launcher_'+role;need(name not in sys.modules,'launcher-role-reuse');m=types.ModuleType(name);m.__file__=str(where);sys.modules[name]=m;exec(compile(raw,m.__file__,'exec'),m.__dict__);return m

def stage_manifest(raw,projection,acceptance):
 m=decoded(raw);need(set(m)=={'format','stagePath','targetRelease','targetTree','targetImageReceiptSHA256','entries'} and m['format']==1 and ordinary_stage(m['stagePath']) and m['stagePath']==projection['stagePath'] and m['targetRelease']==acceptance['targetProductCommit'] and m['targetTree']==acceptance['targetProductTree'] and m['targetImageReceiptSHA256']==acceptance['targetImageReceiptSHA256'] and projection['fullStageManifestSHA256']==sha(raw),'launcher-full-stage-binding');e=m['entries'];need(type(e)is dict and 40<=len(e)<=512 and set(PAYLOAD)<=set(e) and set(CHILD.values())<=set(e),'launcher-full-stage-inventory')
 for n,x in e.items():need(safe(n) and type(x)is dict and set(x)=={'sha256','bytes','mode','origin'} and valid(x['sha256']) and type(x['bytes'])is int and 0<x['bytes']<=(ARCHIVE_MAX if n in PAYLOAD and n.endswith('.gz') else MAX) and x['mode'] in ('0600','0700') and x['origin'] in ('product','driver','official-payload') and (x['origin']=='official-payload')==(n in PAYLOAD),'launcher-full-stage-entry')
 for n,x in projection['entries'].items():need(n in e and e[n]['mode']=='0600' and x=={'sha256':e[n]['sha256'],'bytes':e[n]['bytes']},'launcher-root-projection-stage-entry');
 need(all(e[n]['origin']=='driver' and e[n]['mode']=='0600' for n in CHILD.values()),'launcher-child-source-origin');return m

def verified_stage(stage,owner,entries):
 directory(stage,owner,0o700);seen=set()
 for base,dirs,files in os.walk(stage,followlinks=False):
  for n in dirs:directory(pathlib.Path(base)/n,owner,0o700)
  for n in files:
   p=pathlib.Path(base)/n;rel=p.relative_to(stage).as_posix();need(rel in entries and rel not in seen,'launcher-stage-extra');x=entries[rel];need(file_bytes(p,owner,int(x['mode'],8),x['bytes'],ARCHIVE_MAX if rel in PAYLOAD and rel.endswith('.gz') else MAX,False)==x['sha256'],'launcher-stage-file-pin');seen.add(rel)
 need(seen==set(entries),'launcher-stage-missing');return True

def original_lock(owner):
 import fcntl
 p=ROOT/'.deploy.lock';s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==owner and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1,'launcher-original-lock');fd=os.open(p,os.O_RDWR|os.O_NOFOLLOW)
 try:
  a=os.fstat(fd);need((a.st_dev,a.st_ino)==(s.st_dev,s.st_ino),'launcher-lock-open-race');fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
  if fd!=9:
   try:os.fstat(9)
   except OSError:pass
   else:raise Refused('launcher-unexpected-fd9')
   os.dup2(fd,9);os.close(fd);fd=9
  return fd
 except BaseException:os.close(fd);raise

def child_preflight(stage,entries,acceptance,rootmods,owner):
 need(os.geteuid()==owner and owner>0 and pathlib.Path.cwd()==ROOT,'launcher-child-boundary');rootmods.session.verify_original_fd9(ROOT/'.deploy.lock',owner);need(verified_stage(stage,owner,entries),'launcher-child-stage-drift');m=types.SimpleNamespace(policy=rootmods.state,broker=rootmods.broker)
 for role,path in CHILD.items():
  x=entries[path];raw=file_bytes(stage/path,owner,0o600,x['bytes'],MAX);need(sha(raw)==x['sha256'],'launcher-child-module-pin');setattr(m,role,load_fixed('child_'+role,raw,stage/path))
 p=m.adapter.LivePreflight(stage,acceptance['targetProductCommit'],ORIGIN,acceptance['targetImageReceiptSHA256']);prepared,_,_=p.prepare();render=m.render.Render(p,None).preflight(prepared);capacity=m.capacity.project_capacity(p,{'phase':'approved-drain','sqlStarted':False,'approved':prepared});observed={'backupImages':m.binding.backup_images(p,prepared),'capacityProjectionSHA256':digest(capacity),'renderReceiptSHA256':digest(render),'transportAdapterSHA256':p.manifest['files']['deploy/schema-backup-receipt.py']};rootmods.session.exact_accepted_product(acceptance,prepared,observed);return p,m,prepared,observed

def child_run(sock,stage,entries,acceptance,rootmods,owner):
 # This child has no root after drop. Initial message is read-only prepared
 # evidence; root parent independently constructs the exact authorization.
 rootmods.session.drop_child(owner);os.chdir(ROOT);p,m,prepared,observed=child_preflight(stage,entries,acceptance,rootmods,owner);rootmods.session.write_initial(sock,{'prepared':prepared,'observed':observed});s=rootmods.session.accept_approved(sock,rootmods.state,digest(prepared),int(time.time()));client=rootmods.broker.Client(sock,s.auth(),s.singleOperatorApprovalSHA256)
 try:
  # Only the already verified immutable external root acceptance can open the
  # exact closed driver. None remains in source; no caller or child assertion.
  need(m.driver.REVIEWED_STREAMLINED_ACCEPTANCE_SHA256 is None and digest(acceptance)==REVIEWED_ACCEPTANCE_SHA256,'launcher-driver-acceptance-binding');m.driver.REVIEWED_STREAMLINED_ACCEPTANCE_SHA256=REVIEWED_ACCEPTANCE_SHA256;driver=m.driver.Driver(p,m,client,m.recovery.Recovery(m,client),acceptance);result=driver.run(prepared,s.auth(),s.singleOperatorApprovalSHA256);need(result=={'status':'target-ready-markers-cleared','schema':{'workspace':74,'messenger':13}},'launcher-child-target-result')
 finally:client.close()

class Progress:
 # Observational only: no approval, command, digest or private data. Stop
 # cleanly whether child succeeds, refuses or operator cancels.
 def __init__(self):self.stop=threading.Event();self.started=time.monotonic();self.thread=None
 def start(self):
  need(self.thread is None,'launcher-progress-once');self.thread=threading.Thread(target=self.run,daemon=True);self.thread.start()
 def run(self):
  while not self.stop.wait(10):print('Update checks / operation still in progress ('+str(int(time.monotonic()-self.started))+'s). Keep this terminal open.',flush=True)
 def close(self):
  self.stop.set()
  if self.thread is not None:self.thread.join(1)

def launch():
 # No CLI. This exact source can execute only after independent external
 # acceptance, current official successor and full controller proof are pinned.
 gates();need(os.geteuid()==0 and sys.platform=='linux','launcher-existing-root-required');import pwd
 owner=pwd.getpwnam('phara-deploy').pw_uid;need(owner>0,'launcher-existing-deploy-owner');directory(TRUST,0,0o700);inputs=TRUST/('phara-paired-74-13-input-'+REVIEWED_FULL_STAGE_SHA256);directory(inputs,0,0o700);need({x.name for x in inputs.iterdir()}=={'acceptance.json','root-projection.json','full-stage.json','root-bundle.py','controller-acceptance.json'},'launcher-trusted-input-inventory');a=trusted_file(inputs,'acceptance.json',REVIEWED_ACCEPTANCE_SHA256);pr=trusted_file(inputs,'root-projection.json',REVIEWED_ROOT_PROJECTION_SHA256);fr=trusted_file(inputs,'full-stage.json',REVIEWED_FULL_STAGE_SHA256);bundle_raw=trusted_file(inputs,'root-bundle.py',REVIEWED_ROOT_BUNDLE_SOURCE_SHA256);controller=decoded(trusted_file(inputs,'controller-acceptance.json',REVIEWED_CONTROLLER_ACCEPTANCE_SHA256));acceptance=decoded(a);projection=decoded(pr);need(controller=={'kind':'exact-final-controller-acceptance','acceptanceSHA256':sha(a),'fullStageManifestSHA256':sha(fr),'actualControllerProofSHA256':acceptance['rootControllerProofSHA256'],'officialProductProofSHA256':acceptance['officialProductProofSHA256'],'receiptTransportProofSHA256':acceptance['receiptTransportProofSHA256']},'launcher-independent-controller-acceptance');full=stage_manifest(fr,projection,acceptance);stage=pathlib.Path(full['stagePath']);entries=full['entries'];lock=original_lock(owner)
 try:
  print('Read-only exact stage and host preflight. No services stopped.',flush=True);need(verified_stage(stage,owner,entries),'launcher-stage-invalid');bundle=load_fixed('trusted_bundle',bundle_raw,inputs/'root-bundle.py');need(bundle.REVIEWED_ACCEPTANCE_SHA256 is bundle.REVIEWED_STAGE_MANIFEST_SHA256 is bundle.REVIEWED_ROOT_INDEX_SHA256 is None,'launcher-closed-bundle-predecessor');bundle.REVIEWED_ACCEPTANCE_SHA256=REVIEWED_ACCEPTANCE_SHA256;bundle.REVIEWED_STAGE_MANIFEST_SHA256=REVIEWED_ROOT_PROJECTION_SHA256;bundle.REVIEWED_ROOT_INDEX_SHA256=REVIEWED_ROOT_INDEX_SHA256;members={role:file_bytes(stage/path,owner,0o600,entries[path]['bytes'],MAX) for role,path in bundle.ROLES.items()};dest=bundle.closed_install(a,pr,members);loaded,receipt,index=bundle.closed_load(dest);rootmods=types.SimpleNamespace(**loaded);rootmods.session.verify_original_fd9(ROOT/'.deploy.lock',owner)
  parent,child=rootmods.broker.channel();child.settimeout(rootmods.session.INITIAL);deadline=time.monotonic()+rootmods.session.INITIAL;pid=os.fork()
  if pid==0:
   parent.close()
   try:child_run(child,stage,entries,acceptance,rootmods,owner);os._exit(0)
   except BaseException as e:
    # Bounded child diagnostic. No raw database output, config, keys, or
    # exception message unless it is a single explicit symbolic refusal code.
    import traceback
    frames=traceback.extract_tb(e.__traceback__)
    code=str(e) if type(e).__name__ in ('Refused','Refusal') and re.fullmatch('[a-z0-9-]{1,80}',str(e)) else 'bounded-input-or-state'
    print(canon({'status':'CHILD_REFUSED_OR_INCOMPLETE','errorClass':type(e).__name__,'code':code,'frames':[{'file':pathlib.Path(x.filename).name,'function':x.name,'line':x.lineno} for x in frames[-8:]]}).decode('ascii'),file=sys.stderr,flush=True)
    os._exit(1)
  child.close();coord=None;session=None;progress=Progress()
  try:
   initial=rootmods.session.read_initial(parent);parent.settimeout(None);need(set(initial)=={'prepared','observed'},'launcher-child-preflight-shape');prepared=initial['prepared'];observed=initial['observed'];now=int(time.time());authorization=rootmods.session.prepare_root_authorization(rootmods,acceptance,index,prepared,observed,owner,now,1800);remaining=deadline-time.monotonic()-5;need(remaining>0,'launcher-initial-approval-time');approval=rootmods.session.TerminalApproval().request(authorization,now,remaining);print('Exact approval received. Verifying resources before interruption; keep terminal open.',flush=True);progress.start();coord,session=rootmods.session.serve_approved_review(parent,rootmods,prepared,authorization,approval,owner,receipt,int(time.time()))
  finally:
   progress.close();parent.close();_,status=os.waitpid(pid,0)
  # Socket completion is not success: require child result and independently
  # observed completed root resource restoration and target health. No old
  # restart or SQL retry in parent on ambiguous/post-SQL failure.
  need(os.WIFEXITED(status) and os.WEXITSTATUS(status)==0 and coord is not None and session.finished and coord.target_snapshot is not None and coord.target_snapshot['sqlStarted'] is True and coord.swap.disabled is False and coord.swap.restoreAttempted,'launcher-final-result-not-verified');need(coord.exact_runtime(coord.target_snapshot['targetMarkers'],{'workspace':74,'messenger':13}) and coord.clean_scratch(),'launcher-final-root-recheck');return {'status':'target-ready-markers-cleared','schema':{'workspace':74,'messenger':13}}
 finally:os.close(lock)
