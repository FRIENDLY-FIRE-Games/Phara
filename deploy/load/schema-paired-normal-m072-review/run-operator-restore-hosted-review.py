#!/usr/bin/env python3
"""Actual hosted adapter: reuse exact verified old/target paired fixture,
additional independent new operator restore using real recipient/cipher binds.
All identities synthetic. Never runs at /opt/phara or with live credentials.
"""
import importlib.util,json,os,pathlib,re,secrets,shutil,signal,subprocess,sys,time,traceback
HERE=pathlib.Path(__file__).resolve().parent;ROOT=HERE.parents[2];GUARDS=ROOT/'deploy/schema-guards'
def load(name,p):
 s=importlib.util.spec_from_file_location(name,p);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
r=load('operator_rehearsal_base',HERE/'run-maintenance-paired-hosted-review.py');base=r.base;need=r.need;sha=r.sha;canonical=r.canonical;recipient=load('operator_recipient',GUARDS/'paired-73-13-operator-recipient.py');restore=load('operator_restore',GUARDS/'paired-73-13-operator-isolated-restore.py');receipts=load('operator_receipts',GUARDS/'paired-73-13-operator-receipts.py');capture=load('operator_capture',GUARDS/'paired-73-13-operator-capture.py')
class Journal:
 def __init__(self,f,record):self.f=f;self.record=record
 def exact(self,r):need(self.record==r,'operator-fixture-journal');self.f.guard_scope()
class Adapter:
 def __init__(self,f,pair,w,root,helpers):self.f=f;self.pair=pair;self.w=w;self.root=root;self.helpers=helpers;self.stage=ROOT;self.host=self;self.runner=self;self.manifest=f.source_manifest;self.contract=r.contract
 def lock(self):self.f.guard_scope()
 def docker(self,*args,**kw):
  self.lock()
  if any(type(x) is str and 'restore-attachment-root-missing' in x for x in args):
   result=self.f.d(*args,check=False,**kw)
   if result.returncode:
    for line in result.stderr.decode('ascii','replace').splitlines():
     if line in ('restore-attachment-root-missing','restore-attachment-file-shape'):print('OPERATOR_ATTACHMENT_DIAG '+line,flush=True)
    raise base.Refused('operator-fixture-attachment-byte-proof-refused')
   return result.stdout
  if '/opt/phara/schema-backup-receipt.py' not in args or 'restore' not in args:return self.f.d(*args,**kw).stdout
  # Only synthetic actual authenticated restore: execute the identical pinned
  # helper run() with its normal canonical output, merely add bounded failure
  # frame labels. Never expose exception messages, command argv, DB/key paths.
  a=list(args);i=a.index('/opt/phara/schema-backup-receipt.py');need(a[i-1]=='fixture' and a[i+2]=='restore' and len(a)==i+5 and a[i-3]=='-ec','operator-fixture-restore-command-shape')
  wrapper="""import importlib.util,json,pathlib,re,sys,traceback
p=sys.argv[1];s=importlib.util.spec_from_file_location('receipt',p);m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
try:sys.stdout.buffer.write(m.canonical(m.run(*sys.argv[2:]))+b'\\n')
except Exception as e:
 allowed={'schema-backup-receipt.py','workspace-local-backup.py','messenger-backup.py','backup.py'}
 frames=[pathlib.Path(x.filename).name+':'+x.name+':'+str(x.lineno) for x in traceback.extract_tb(e.__traceback__) if pathlib.Path(x.filename).name in allowed and re.fullmatch('[A-Za-z0-9_<>]+',x.name)]
 print('OPERATOR_RESTORE_DIAG frames='+','.join(frames[-8:]),file=sys.stderr,flush=True);sys.exit(1)
"""
  original=a[i-2];need(original.endswith('exec python3 -I "$@"'),'operator-fixture-restore-route-guard');a[i-2]=original[:-len('exec python3 -I "$@"')]+'exec python3 -I -c '+__import__('shlex').quote(wrapper)+' "$@"'
  result=self.f.d(*a,check=False,**kw)
  if result.returncode:
   for line in result.stderr.decode('ascii','replace').splitlines():
    if re.fullmatch(r'OPERATOR_RESTORE_DIAG frames=[A-Za-z0-9_.:<>,]{0,800}',line):print(line,flush=True)
   raise base.Refused('operator-fixture-authenticated-restore-refused')
  return result.stdout
 def view(self,k,i,expr):return json.loads(self.docker(k,'inspect','--format','{{json '+expr+'}}',i))
 def image_pin(self,tag,image):need(tag==self.f.backup_tag and image==base.BACKUP and self.view('image',tag,'.Id')==image,'operator-fixture-image-pin')
 def read_source(self,p):need(p.resolve(strict=True)==p and p.is_file() and not p.is_symlink() and (p.is_relative_to(self.f.oproot) or p.is_relative_to(ROOT)),'operator-fixture-source-boundary');return p.read_bytes()
 def db_query(self,k,raw,role):return self.f.query(self.pair[k],raw,role=role)
 def verify_backup_helpers(self,w):
  need(w==self.w,'operator-fixture-helper-side');value={k:sha(canonical({logical:sha(self.read_source(self.f.oproot/'deploy'/name)) for logical,name in files.items()})) for k,files in restore.HELPERS.items()};need(value==self.manifest['backupStacks'][w],'operator-fixture-helper-pin');return value
 def stopped_evidence(self,record,which,schemas):
  self.f.barrier(self.pair);self.f.exact(self.pair,which,schemas);return {'barrier':True}
class Operator(r.Rehearsal):
 def __init__(self,*args):super().__init__(*args);self.oproot=None;self.oprecipient=None;self.oprec=None;self.opvol=None;self.opstatus={};self.opcompleted=set();self.opdirs=[]
 def guard_scope(self):
  need(os.environ.get('PHARA_OPERATOR_RESTORE_SYNTHETIC')=='1' and os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and not pathlib.Path('/opt/phara').exists() and self.oproot is not None and self.oproot.resolve(strict=True)==self.oproot and self.oproot.parent==self.tmp,'operator-fixture-host-boundary')
 def record(self,pair,w,resources,phase):
  return {'approvalSHA256':self.opapproval,'phase':phase,'sqlStarted':w=='target','targetVerified':w=='target','recipientApprovalSHA256':self.oprec.get('recipientApprovalSHA256') if self.oprec else None,'approved':{'plan':{'oldRelease':base.git(self.old,'rev-parse','HEAD'),'targetRelease':base.git(ROOT,'rev-parse','HEAD'),'scopeSHA256':sha(r.SCOPE.encode())},'oldPresence':{'scope':r.SCOPE,'anchors':{'postgres':{'image':base.PG},'messenger-postgres':{'image':base.PG},'app':{'mounts':[['volume',resources['workspace']['data'],'fixture','/var/lib/phara',True]]}}}}}
 def setup_recipient(self,pair,resources,root,helpers):
  self.phase='operator-recipient-root-and-record';self.oproot=self.tmp/'operator-review-root';self.oproot.mkdir(mode=0o700);(self.oproot/'deploy').mkdir(mode=0o755);self.backup_tag='phara-backup:'+base.git(ROOT,'rev-parse','HEAD');self.opapproval=secrets.token_hex(32);record=self.record(pair,'old',resources,'approved-drain');parent=self.oproot/'.schema-maintenance'/('paired-'+self.opapproval);parent.mkdir(parents=True,mode=0o700);(self.oproot/'.schema-maintenance').chmod(0o700);(parent/'age-material').mkdir(mode=0o700)
  self.phase='operator-recipient-original-copy';raw=self.d(*self.common(), '--read-only',*self.volmount(resources['workspace']['recipients'],'/recipients',True),'--entrypoint','cat',base.BACKUP,'/recipients/recipients.txt').stdout;need(raw.endswith(b'\n') and len(raw)<4096,'operator-fixture-original-recipients');self.original_recipients=raw;orig=self.oproot/'.backup.recipients';orig.write_bytes(raw);orig.chmod(0o600)
  recipient.ROOT=self.oproot;restore.ROOT=self.oproot;adapter=Adapter(self,pair,'old',root,helpers);journal=Journal(self,record);cwd=pathlib.Path.cwd();os.chdir(self.oproot)
  try:
   self.phase='operator-recipient-generated-identity';obj=recipient.Recipient(adapter,journal,record);proof=obj.generate(record,{'tag':self.backup_tag,'image':base.BACKUP});pin=sha(canonical(proof));copy,_,_=obj.verify(record,{'tag':self.backup_tag,'image':base.BACKUP},pin);self.oprec={'recipientApprovalSHA256':pin,'copy':copy,'proof':proof}
  finally:os.chdir(cwd)
  self.phase='operator-recipient-volume-copy';need(orig.read_bytes()==raw,'operator-fixture-original-recipients-mutated');self.opvol=self.vol('operator-maintenance-recipients');self.init_vol(self.opvol,'chmod 700 /setup; chown 10001:10001 /setup');self.d(*self.common(),'--read-only',*self.bind(copy,'/copy'),*self.volmount(self.opvol,'/recipients'),'--entrypoint','sh',base.BACKUP,'-ec','umask 077; cat /copy > /recipients/recipients.txt')
  # Actual Compose merger: only exact recipients target is replaced for the
  # service in each separately pinned overlay. No live Compose file or daemon.
  self.phase='operator-recipient-compose-render'
  for k,svc in [('workspace','workspace-backup'),('messenger','messenger-local-backup')]:
   source=self.oproot/(k+'-fixture.compose.yaml');source.write_text('services:\n  '+svc+':\n    image: '+self.backup_tag+'\n    volumes:\n      - type: bind\n        source: '+str(orig)+'\n        target: /run/phara-backup/recipients.txt\n        read_only: true\n');name,digest=capture.PINS[k];over=GUARDS/name;need(sha(over.read_bytes())==digest,'operator-fixture-overlay-pin');env={**os.environ,'PHARA_PAIRED_RECIPIENT_COPY':str(copy)};p=subprocess.run(['docker','compose','--project-name','phara-operator-render','--file',str(source),'--file',str(over),'config','--format','json'],env=env,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=30);need(p.returncode==0,'operator-fixture-compose-render');d=json.loads(p.stdout);mount=d['services'][svc]['volumes'];need(len(mount)==1 and mount[0]['source']==str(copy) and mount[0]['target']=='/run/phara-backup/recipients.txt' and mount[0]['read_only'] is True and mount[0].get('bind') in ({},{'create_host_path':False}) and copy.is_file(),'operator-fixture-capture-copy-mount')
  print('PASS dedicated generated age recipient and exact Compose copy overlays; original recipients unchanged',flush=True)
 def backup(self,db,res,root,helpers,operation,point=None):
  actual={**res,'recipients':self.opvol} if operation=='create' and self.opvol else res
  v=super().backup(db,actual,root,helpers,operation,point)
  if operation=='status' and self.opvol:self.opstatus[db['kind']]=v
  return v
 def copy_bind(self,resources,w,k):
  path=self.oproot/'.schema-maintenance'/('paired-'+self.opapproval)/(w+'-'+k);need(not path.exists() and path.parent.is_relative_to(self.oproot),'operator-fixture-cipher-path');p=subprocess.run(['/usr/bin/sudo','-n','/usr/bin/install','-d','-m','0700','-o','10001','-g','10001',str(path)],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15);need(p.returncode==0,'operator-fixture-cipher-init');self.opdirs.append(path);self.d(*self.common(),'--read-only',*self.volmount(resources[k]['cipher'],'/source',True),*self.bind(path,'/paired',False),'--entrypoint','sh',base.BACKUP,'-ec','cp -a /source/. /paired/');s=path.lstat();need(s.st_uid==10001 and path.resolve(strict=True)==path,'operator-fixture-cipher-owner');return {'device':s.st_dev,'inode':s.st_ino,'point':self.opstatus[k]['point']}
 def verified_pair(self,pair,resources,root,helpers,suffix,schemas,catalogs,which):
  if self.oproot is None:self.setup_recipient(pair,resources,root,helpers)
  self.opstatus={};result=super().verified_pair(pair,resources,root,helpers,suffix,schemas,catalogs,which);need(set(self.opstatus)==set(r.KINDS),'operator-fixture-status-pair')
  # Existing independently restored pair remains available for inherited
  # exact checks; tested new wrapper independently decrypts same actual points.
  for k,files in restore.HELPERS.items():
   for logical,name in files.items():
    p=self.oproot/'deploy'/name;raw=base.source(root,helpers[logical]);p.write_bytes(raw);p.chmod(0o644)
  for k,name in [('workspace','.workspace-backup.auth.env'),('messenger','.messenger-backup.auth.env')]:
   p=self.oproot/name;var='PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY' if k=='workspace' else 'PHARA_MESSENGER_BACKUP_AUTH_KEY';p.write_text(var+'='+self.hmac[k]+'\n');p.chmod(0o600)
  record=self.record(pair,which,resources,'writers-stopped' if which=='old' else 'target-schema-verified');adapter=Adapter(self,pair,which,root,helpers);journal=Journal(self,record);stores={k:self.copy_bind(resources,which,k) for k in r.KINDS};capture_value={'which':which,'combinedApprovalSHA256':self.opapproval,'recipientApprovalSHA256':self.oprec['recipientApprovalSHA256'],'backupImages':{k:{'tag':self.backup_tag,'image':base.BACKUP} for k in r.KINDS},'status':self.opstatus,'cipherStores':stores,'captureWindow':{}};receipts.capture_binding(record,which,capture_value)
  cwd=pathlib.Path.cwd();os.chdir(self.oproot)
  try:
   recipient_obj=recipient.Recipient(adapter,journal,record);driver=restore.Restore(adapter,journal,recipient_obj,self.oprec['recipientApprovalSHA256'],{'pgTmpfsBytes':536870912,'scratchTmpfsBytes':268435456,'attachmentTmpfsBytes':2147483648});restored={}
   for k in r.KINDS:
    self.phase='operator-'+which+'-actual-'+k;restored[k]=receipts.observe_restore(adapter,journal,record,which,capture_value,k,driver);need((which,k) in driver.completed,'operator-fixture-cleanup');self.opcompleted.add((which,k))
   need(restored['workspace']['restoreProjectSHA256']!=restored['messenger']['restoreProjectSHA256'],'operator-fixture-independent-projects');print('PASS operator '+which+' actual isolated PG roles, dedicated age decrypt, cipher/auth bind, durable rows/catalogue/ACL/attachments and exact cleanup',flush=True)
  finally:os.chdir(cwd)
  return result
 def run(self):
  result=super().run();need(self.opcompleted=={(w,k) for w in ('old','target') for k in r.KINDS} and (self.oproot/'.backup.recipients').read_bytes()==self.original_recipients,'operator-fixture-complete');result['operatorActualRestores']=4;result['dedicatedRecipientFingerprint']=self.oprec['proof']['maintenanceRecipientSHA256'];result['originalRecipientUnchanged']=True;return result
 def cleanup(self):
  try:
   if self.oproot:
    for path in self.opdirs:
     need(path.is_relative_to(self.oproot) and path.resolve(strict=True)==path,'operator-fixture-cleanup-path');self.d(*self.common(),'--read-only',*self.bind(path,'/paired',False),'--entrypoint','sh',base.BACKUP,'-ec','find /paired -mindepth 1 -depth -delete');p=subprocess.run(['/usr/bin/sudo','-n','/usr/bin/rmdir','--',str(path)],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15);need(p.returncode==0,'operator-fixture-cipher-cleanup')
    shutil.rmtree(self.oproot)
  finally:super().cleanup()
def safe_diagnostic(e):
 # Only source-owned filenames/functions and numeric line numbers; no locals,
 # exception strings, generated paths, key material, subprocess output.
 allowed={'run-operator-restore-hosted-review.py','paired-73-13-operator-recipient.py','paired-73-13-operator-isolated-restore.py','paired-73-13-operator-receipts.py','paired-73-13-operator-capture.py'}
 frames=[pathlib.Path(x.filename).name+':'+x.name+':'+str(x.lineno) for x in traceback.extract_tb(e.__traceback__) if pathlib.Path(x.filename).name in allowed and re.fullmatch('[A-Za-z0-9_<>]+',x.name)]
 key=e.args[0] if isinstance(e,KeyError) and len(e.args)==1 and type(e.args[0]) is str and e.args[0] in {'workspace','messenger','data','recipients','bind','create_host_path','services','volumes','read_only','source','target','tag','image','approvalSHA256','plan','oldRelease','targetRelease','backupStacks','files','point','scopeSHA256'} else 'none'
 # Source-owned restore refusals use fixed labels, never raw subprocess
 # output. Emit only known pattern from this exact custom exception type.
 label=str(e) if isinstance(e,restore.Refused) and re.fullmatch('restore-[a-z0-9-]{1,70}',str(e)) else 'none'
 print('Operator fixture safe diagnostic key='+key+' check='+label+' frames='+','.join(frames[-8:]),flush=True)
if __name__=='__main__':
 need(os.environ.get('PHARA_OPERATOR_RESTORE_SYNTHETIC')=='1','operator-fixture-explicit');r.Rehearsal=Operator
 def interrupted(*_):raise KeyboardInterrupt
 signal.signal(signal.SIGTERM,interrupted)
 try:r.main()
 except Exception as e:safe_diagnostic(e);sys.exit('Operator isolated restore fixture refused/incomplete: '+base.failure_code(e))
