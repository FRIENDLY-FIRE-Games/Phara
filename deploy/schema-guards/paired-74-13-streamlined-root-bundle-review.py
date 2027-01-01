"""Closed immutable root bundle review. No CLI, no admission or privilege acquisition.
A future independently reviewed root-owned launcher embeds the acceptance,
manifest and index digests; stage bytes are data until verified and copied.
"""
import hashlib,json,os,pathlib,re,stat,sys,types
HEX=re.compile('[a-f0-9]{64}');MAX=1<<20;TRUST_PARENT=pathlib.Path('/root');P='deploy/schema-guards/'
ROLES={'session':P+'paired-74-13-streamlined-root-session-review.py','state':P+'paired-74-13-streamlined-state-review.py','broker':P+'paired-74-13-streamlined-root-broker-review.py','root_hold':P+'paired-74-13-operator-root-hold-review.py','hold':P+'paired-73-13-operator-hold-review.py','recovery_hold':P+'paired-73-13-streamlined-root-hold-review.py','swap':P+'paired-74-13-streamlined-swap-review.py','coordinator':P+'paired-74-13-streamlined-root-coordinator-review.py','receipt':'deploy/schema-backup-receipt.py'}
REVIEWED_ACCEPTANCE_SHA256=None;REVIEWED_STAGE_MANIFEST_SHA256=None;REVIEWED_ROOT_INDEX_SHA256=None
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(items):
 out={}
 for k,v in items:need(k not in out,'bundle-duplicate-json');out[k]=v
 return out
def decoded(b):need(type(b)is bytes and 0<len(b)<=MAX,'bundle-json-size');v=json.loads(b,object_pairs_hook=unique);need(type(v)is dict and canon(v)==b,'bundle-canonical-json');return v
def index_for(acceptance_raw,manifest_raw,members):
 a=decoded(acceptance_raw);m=decoded(manifest_raw);need(type(members)is dict and set(members)==set(ROLES) and all(type(b)is bytes and 0<len(b)<=MAX for b in members.values()),'bundle-fixed-inventory');need(set(a)=={'format','kind','targetProductCommit','targetProductTree','targetImageReceiptSHA256','targetSourceSHA256','oldRelease','oldAppImage','oldBackupImage','targetAppImage','targetBackupImage','driverSourceCommit','driverSourceTree','rootFiles','rootControllerProofSHA256','officialProductProofSHA256','receiptTransportProofSHA256'},'bundle-acceptance-shape');need(a['format']==1 and a['kind']=='exact-root-controller-acceptance' and all(valid(a[k]) for k in set(a)-{'format','kind','rootFiles','oldAppImage','oldBackupImage','targetAppImage','targetBackupImage'}) and all(type(a[k])is str and re.fullmatch(r'sha256:[a-f0-9]{64}',a[k]) for k in ('oldAppImage','oldBackupImage','targetAppImage','targetBackupImage')) and a['oldRelease']!=a['targetProductCommit'],'bundle-acceptance-pins');need(set(a['rootFiles'])==set(ROLES.values()) and a['rootFiles']=={ROLES[k]:sha(b) for k,b in members.items()},'bundle-fixed-source-pins');need(m['format']==1 and m['acceptanceSHA256']==sha(acceptance_raw) and m['targetProductCommit']==a['targetProductCommit'] and m['targetProductTree']==a['targetProductTree'] and m['targetImageReceiptSHA256']==a['targetImageReceiptSHA256'] and m['targetSourceSHA256']==a['targetSourceSHA256'] and m['driverSourceCommit']==a['driverSourceCommit'] and m['driverSourceTree']==a['driverSourceTree'],'bundle-stage-binding');need(type(m['stagePath'])is str and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',m['stagePath']) and not re.fullmatch(r'/opt/phara/\.release\.[a-f0-9]{32}',m['stagePath']),'bundle-ordinary-stage');entries=m['entries'];need(type(entries)is dict and all(entries.get(path)=={'sha256':sha(members[k]),'bytes':len(members[k])} for k,path in ROLES.items()),'bundle-stage-root-member-binding');return {'format':1,'acceptanceSHA256':sha(acceptance_raw),'stageManifestSHA256':sha(manifest_raw),'targetRelease':a['targetProductCommit'],'stagePath':m['stagePath'],'files':{k+'.py':{'sha256':sha(b),'bytes':len(b)} for k,b in members.items()}}
def verify(acceptance_raw,manifest_raw,members,pins):
 need(type(pins)is dict and set(pins)=={'acceptanceSHA256','stageManifestSHA256','rootIndexSHA256'} and all(valid(v) for v in pins.values()),'bundle-external-pins');need(sha(acceptance_raw)==pins['acceptanceSHA256'] and sha(manifest_raw)==pins['stageManifestSHA256'],'bundle-independent-root-input-pins');idx=index_for(acceptance_raw,manifest_raw,members);need(sha(canon(idx))==pins['rootIndexSHA256'],'bundle-independent-index-pin');return idx
def closed_verify(acceptance_raw,manifest_raw,members):
 return verify(acceptance_raw,manifest_raw,members,{'acceptanceSHA256':REVIEWED_ACCEPTANCE_SHA256,'stageManifestSHA256':REVIEWED_STAGE_MANIFEST_SHA256,'rootIndexSHA256':REVIEWED_ROOT_INDEX_SHA256})
def checked_read(path,owner,mode,size):
 need(type(size)is int and 0<size<=MAX,'bundle-file-size-bound');s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and s.st_uid==s.st_gid==owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==mode and s.st_size==size,'bundle-file-metadata');fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  identity=lambda x:(x.st_dev,x.st_ino,x.st_uid,x.st_gid,x.st_mode,x.st_nlink,x.st_size,x.st_mtime_ns,x.st_ctime_ns);need(identity(os.fstat(fd))==identity(s),'bundle-file-open-race');b=os.read(fd,size+1);need(len(b)==size and identity(os.fstat(fd))==identity(s)==identity(path.lstat()),'bundle-file-read-race');return b
 finally:os.close(fd)
def check_parent(parent):
 s=parent.lstat();need(parent.resolve(strict=True)==parent and stat.S_ISDIR(s.st_mode) and s.st_uid==s.st_gid==0 and stat.S_IMODE(s.st_mode)==0o700,'bundle-root-private-parent');return s
def install_verified(parent,index,acceptance_raw,manifest_raw,members):
 # Root-only primitive. No caller path in production: closed_install fixes /root.
 need(os.geteuid()==0 and sys.platform=='linux','bundle-existing-root-required');ps=check_parent(parent);need(index==index_for(acceptance_raw,manifest_raw,members),'bundle-index-recheck');name='phara-paired-74-13-'+sha(canon(index));fd=os.open(parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:
  need((os.fstat(fd).st_dev,os.fstat(fd).st_ino)==(ps.st_dev,ps.st_ino),'bundle-parent-open-race');need(not os.path.lexists(parent/name),'bundle-directory-collision');os.mkdir(name,0o700,dir_fd=fd);d=os.open(name,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=fd)
  try:
   ds=os.fstat(d);need(ds.st_uid==ds.st_gid==0 and stat.S_IMODE(ds.st_mode)==0o700,'bundle-created-directory');files={**{k+'.py':v for k,v in members.items()},'acceptance.json':acceptance_raw,'stage-manifest.json':manifest_raw,'root-index.json':canon(index)}
   for n,b in files.items():
    leaf=os.open(n,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o400,dir_fd=d)
    try:
     with os.fdopen(leaf,'wb',closefd=False) as out:out.write(b);out.flush();os.fsync(leaf)
     os.fchmod(leaf,0o400);os.fsync(leaf)
    finally:os.close(leaf)
   os.fsync(d)
  finally:os.close(d)
  os.fsync(fd)
 finally:os.close(fd)
 dest=parent/name;check_parent(dest);need({x.name for x in dest.iterdir()}==set(files),'bundle-installed-inventory');need(all(checked_read(dest/n,0,0o400,len(b))==b for n,b in files.items()),'bundle-installed-exact-bytes');return dest

def closed_install(acceptance_raw,manifest_raw,members):
 idx=closed_verify(acceptance_raw,manifest_raw,members);return install_verified(TRUST_PARENT,idx,acceptance_raw,manifest_raw,members)
def closed_load(dest):
 # Load only fixed copied bytes under exact external pins; never import stage or
 # execute receipt adapter as root. No sys.path insertion or arbitrary module.
 need(os.geteuid()==0 and sys.platform=='linux' and dest.parent==TRUST_PARENT,'bundle-root-load-boundary');check_parent(dest);need(all(valid(p) for p in (REVIEWED_ACCEPTANCE_SHA256,REVIEWED_STAGE_MANIFEST_SHA256,REVIEWED_ROOT_INDEX_SHA256)),'bundle-production-admission-closed');need(dest.name=='phara-paired-74-13-'+REVIEWED_ROOT_INDEX_SHA256,'bundle-directory-index-binding');paths={k+'.py' for k in ROLES}|{'acceptance.json','stage-manifest.json','root-index.json'};need({x.name for x in dest.iterdir()}==paths,'bundle-load-inventory');read=lambda n:checked_read(dest/n,0,0o400,(dest/n).lstat().st_size);a=read('acceptance.json');m=read('stage-manifest.json');members={k:read(k+'.py') for k in ROLES};idx=closed_verify(a,m,members);need(read('root-index.json')==canon(idx),'bundle-root-index-drift');modules={}
 for role,raw in members.items():
  if role=='receipt':continue
  name='paired74_trusted_'+role;need(name not in sys.modules,'bundle-module-reuse');module=types.ModuleType(name);module.__file__=str(dest/(role+'.py'));sys.modules[name]=module;exec(compile(raw,module.__file__,'exec'),module.__dict__);modules[role]=module
 return modules,members['receipt'],idx
