"""Hosted-only assembled control-plane fault fixture. Actual closed launcher
process, immutable root copy, original FD9, privilege drop and typed private
socket. Every service/catalog/swap/hold/approval witness below is synthetic.
No legitimate approval or production acceptance can be inferred.
"""
import hashlib,importlib.util,json,os,pathlib,pwd,stat,sys,tempfile,time,types,unittest.mock as mock
HERE=pathlib.Path(__file__).parent;REPO=HERE.parent.parent
A='a'*64;B='b'*64;C='c'*64;D='d'*64;E='e'*64;F='f'*64
CASE=sys.argv[1] if len(sys.argv)==2 else None
assert CASE in ('pre-sql','post-sql') and sys.platform=='linux' and os.geteuid()==0 and os.environ.get('PHARA_ASSEMBLED_FIXTURE')=='1'
assert pathlib.Path('/opt/.phara-controller-fixture').read_bytes()==b'disposable-private-mount\n' and not pathlib.Path('/opt/phara').exists()
assert os.readlink('/proc/self/ns/mnt')!=os.environ['PHARA_HOST_MOUNT_NAMESPACE']
OWNER=int(os.environ['SUDO_UID']);USER=pwd.getpwuid(OWNER);assert OWNER>0 and USER.pw_gid>0
ROOT=pathlib.Path('/opt/phara');ROOT.mkdir(mode=0o700);os.chown(ROOT,OWNER,USER.pw_gid);STAGE=ROOT/'.release.reviewassembled';STAGE.mkdir(mode=0o700);os.chown(STAGE,OWNER,USER.pw_gid)
LOCK=ROOT/'.deploy.lock';LOCK.write_bytes(b'fixture-lock');LOCK.chmod(0o600);os.chown(LOCK,OWNER,USER.pw_gid)
try:os.fstat(9)
except OSError:pass
else:raise AssertionError('unexpected inherited FD9')
def load(name,path):
 s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
L=load('assembled_launcher',HERE/'paired-74-13-streamlined-final-launcher-review.py');BUNDLE=load('assembled_bundle_fixture',HERE/'paired-74-13-streamlined-root-bundle-review.py')
EVENTS=[];MARK=ROOT/'.fixture-journal';RESTORED=ROOT/'.fixture-old-recovered'
def owned_file(path,raw):
 for parent in reversed(path.parents):
  if parent==ROOT or ROOT in parent.parents:
   if not parent.exists():parent.mkdir(mode=0o700);os.chown(parent,OWNER,USER.pw_gid)
 path.write_bytes(raw);path.chmod(0o600);os.chown(path,OWNER,USER.pw_gid)
def write_durable(path,v):
 fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
 try:
  raw=L.canon(v);assert os.write(fd,raw)==len(raw);os.fsync(fd)
 finally:os.close(fd)
 d=os.open(path.parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:os.fsync(d)
 finally:os.close(d)
class Journal:
 def __init__(self,r):self.r=r;write_durable(MARK,r)
 def active(self):return json.loads(MARK.read_bytes())
 def exact(self,r):assert self.r==r and MARK.read_bytes()==L.canon(r)
class SyntheticRecovery:
 def __init__(self,modules,root):self.m=modules;self.root=root
 def observe_pre_sql(self,p,j,r,a,h):
  j.exact(r);assert not r['sqlStarted'];v=self.root.observe_recovery_hold(h,a['preparedSHA256'],D);assert v['state']=='exact-held';return {'authorizationSHA256':h,'schema':self.m.policy.OLD,'scopeSHA256':a['scopeSHA256'],'immutableAnchorsSHA256':a['immutableAnchorsSHA256'],'currentMarkersSHA256':A,'oldCatalogueAclSHA256':B,'exactOldContainerStateSHA256':C,'holdState':v['state'],'holdObservationSHA256':v['nativeObservationSHA256'],'writerState':'all-old-stopped'}
 def recover_verified_old(self,p,j,r,a,h,observed,decision,resources):
  # Synthetic old exact identities only. Real Driver.fail_closed and real
  # policy chose this branch; typed root broker independently validates scope.
  j.exact(r);assert decision=={'action':'auto-exact-pre-sql-old-recovery','allowOldStart':True,'allowSqlRetry':False};assert self.root.delete_recovery_hold(h,a['preparedSHA256'],D);assert self.root.verify_recovery_hold_absent(h,a['preparedSHA256']);receipt={'status':'old-pre-sql-restored','schema':self.m.policy.OLD,'authorizationSHA256':h,'originalJournalSHA256':L.digest(r),'oldRelease':a['oldRelease'],'oldCatalogueAclSHA256':B};write_durable(RESTORED,receipt);j.exact(r);MARK.unlink();d=os.open(ROOT,os.O_RDONLY|os.O_DIRECTORY);os.fsync(d);os.close(d);assert self.root.restore_resources_after_verified_health(h,receipt)
class SyntheticCoordinator:
 def __init__(self,mods,prepared,authorization,h,owner,receipt,now):
  self.a=authorization;self.h=h;self.mods=mods;assert owner==OWNER and os.geteuid()==0 and mods.session.verify_original_fd9(LOCK,owner);assert L.digest(authorization)==h and L.digest(prepared)==authorization['preparedSHA256'];self.target_snapshot=None;self.swap=types.SimpleNamespace(disabled=True,restoreAttempted=False)
 def preflight(self):EVENTS.append('root-preflight');return A
 def keys(self):EVENTS.append('root-keys');return B
 def prepare_approved_resources(self,a,h):assert a==self.a and h==self.h;EVENTS.append('root-resources');return {'authorizationSHA256':h,'swapReceiptSHA256':C,'receiptCopySHA256':a['actualPreflight']['transportAdapterSHA256'],'capacityProjectionSHA256':a['actualPreflight']['capacityProjectionSHA256']}
 def prepare_stores(self):EVENTS.append('root-stores');return True
 def apply(self):EVENTS.append('root-hold');return D
 def readback(self):return D
 def observe_recovery_hold(self,h,c,i):assert h==self.h and c==self.a['preparedSHA256'] and i==D;EVENTS.append('root-old-observe');return {'authorizationSHA256':h,'combinedApprovalSHA256':c,'identitySHA256':i,'state':'exact-held','nativeObservationSHA256':E}
 def delete_recovery_hold(self,h,c,i):assert h==self.h and c==self.a['preparedSHA256'] and i==D;EVENTS.append('root-old-hold-delete');return True
 def verify_recovery_hold_absent(self,h,c):assert h==self.h and c==self.a['preparedSHA256'];EVENTS.append('root-old-hold-absent');return True
 def restore_resources_after_verified_health(self,h,r):assert h==self.h and r['status']=='old-pre-sql-restored' and not MARK.exists() and RESTORED.read_bytes()==L.canon(r);EVENTS.append('root-old-resource-restore');self.swap.disabled=False;self.swap.restoreAttempted=True;return True

def synthetic_preflight(stage,entries,acceptance,rootmods,owner):
 assert os.geteuid()==os.getuid()==owner==OWNER and pathlib.Path.home()==pathlib.Path(USER.pw_dir) and pathlib.Path.cwd()==ROOT and rootmods.session.verify_original_fd9(LOCK,OWNER);assert L.verified_stage(stage,owner,entries);assert not os.path.exists(TRUST/'root-only-proof')
 # Exercise exact real driver fail_closed method with synthetic journal and
 # policy witnesses, without calling real migration/backup/service commands.
 dpath=L.CHILD['driver'];entry=entries[dpath];raw=L.file_bytes(stage/dpath,owner,0o600,entry['bytes'],L.MAX);assert L.sha(raw)==entry['sha256'];d=L.load_fixed('fixture_driver',raw,stage/dpath);policy=rootmods.state
 class FaultDriver(d.Driver):
  def run(self,prepared,a,h):
   d.admission(self.acceptance);now=int(time.time());s=policy.approve(a,h,now);resources=self.root.prepare_approved_resources(a,h);assert self.root.prepare_stores() and self.root.apply()==D and self.root.readback()==D;self.resources=resources;obs=a['actualPreflight'];s=policy.verified_transport(s,{'authorizationSHA256':h,'preparedSHA256':a['preparedSHA256'],'transportAdapterSHA256':obs['transportAdapterSHA256'],'recipientFingerprintSHA256':C,'probeImages':obs['backupImages'],'actualBindProbeSHA256':A,'onlineProbe':None},now);s=policy.start_outage(s,{'authorizationSHA256':h,'rootPreflightSHA256':A,'privateKeysSHA256':B,'renderReceiptSHA256':obs['renderReceiptSHA256'],'backupImages':obs['backupImages'],'actualNoSwapCapacitySHA256':obs['capacityProjectionSHA256'],'transportReceiptSHA256':s.transportReceiptSHA256},now);s=policy.writers_stopped(s,{'authorizationSHA256':h,'schema':policy.OLD,'scopeSHA256':a['scopeSHA256'],'immutableAnchorsSHA256':a['immutableAnchorsSHA256'],'barrierSHA256':A,'catalogueAclSHA256':B,'holdIdentitySHA256':D},now)
   if CASE=='post-sql':
    s=policy.pair(s,{'authorizationSHA256':h,'side':'old','schema':policy.OLD,'release':a['oldRelease'],'scopeSHA256':a['scopeSHA256'],'recipientFingerprintSHA256':C,'pairSHA256':A,'restoreSHA256':B,'durableReceiptSHA256':C,'cleanupSHA256':D,'barrierSHA256':s.oldBarrierSHA256},'old',now);s=policy.claim_sql(s,{'authorizationSHA256':h,'oldBarrierSHA256':s.oldBarrierSHA256,'pairSHA256':A,'restoreSHA256':B,'freshCatalogueAclSHA256':C,'freshHoldIdentitySHA256':D,'freshKeysSHA256':B},now)
   self.machine=types.SimpleNamespace(s=s);r={'fixtureOnly':True,'phase':'workspace-sql-dispatched' if s.sqlStarted else 'writers-stopped','sqlStarted':s.sqlStarted,'authorizationSHA256':h,'combinedApprovalSHA256':a['preparedSHA256'],'holdIdentitySHA256':D};self.j=Journal(r)
   try:raise RuntimeError('synthetic fault')
   except RuntimeError:self.fail_closed(a,h);raise
 d.Driver=FaultDriver;m=types.SimpleNamespace(policy=policy,driver=d,recovery=types.SimpleNamespace(Recovery=SyntheticRecovery));now=int(time.time());prepared={'plan':{'oldRelease':acceptance['oldRelease'],'targetRelease':acceptance['targetProductCommit'],'oldImage':acceptance['oldAppImage'],'targetImage':acceptance['targetAppImage'],'scopeSHA256':C,'incarnationSHA256':D,'immutableAnchorsSHA256':A,'privateConfigurationSHA256':B,'activeFlagsSHA256':C,'expiresAt':now+3600},'oldPresence':{'schema':policy.OLD,'image':acceptance['oldAppImage']},'oldVoice':{'schema':policy.OLD},'oldMessengerEnabledSHA256':A,'artifactSHA256':acceptance['targetImageReceiptSHA256'],'targetSourceSHA256':acceptance['targetSourceSHA256'],'controllerSHA256':D,'stage':str(stage),'ingressInterruption':True,'voiceInterruption':True};images={w:{k:{'tag':'phara-backup:'+acceptance['oldRelease' if w=='old' else 'targetProductCommit'],'image':acceptance['oldBackupImage' if w=='old' else 'targetBackupImage']} for k in ('workspace','messenger')} for w in ('old','target')};observed={'backupImages':images,'capacityProjectionSHA256':C,'renderReceiptSHA256':D,'transportAdapterSHA256':acceptance['rootFiles']['deploy/schema-backup-receipt.py']};assert rootmods.session.exact_accepted_product(acceptance,prepared,observed);return types.SimpleNamespace(),m,prepared,observed

def synthetic_loaded_bundle(mods):
 root=types.SimpleNamespace(**mods);root.session.drop_child=lambda owner:root.session.drop_identity(owner,USER.pw_name)
 def prepare(modules,acceptance,index,prepared,observed,owner,now,max_outage):
  assert owner==OWNER and os.geteuid()==0 and root.session.verify_original_fd9(LOCK,OWNER);assert index['stagePath']==prepared['stage'];assert root.session.exact_accepted_product(acceptance,prepared,observed);EVENTS.append('root-readonly');return modules.state.make_authorization(prepared,{**observed,'rootPreflightSHA256':A,'privateKeysSHA256':B,'swapPlan':{'mode':'none'}},now,max_outage)
 root.session.prepare_root_authorization=prepare
 class FixtureApproval:
  def request(self,a,now,seconds):assert seconds>0;EVENTS.append('fixture-approval-not-human');return L.digest(a)
 root.session.TerminalApproval=FixtureApproval;root.coordinator.Coordinator=SyntheticCoordinator

def run():
 global TRUST
 with tempfile.TemporaryDirectory(prefix='phara-assembled-root-trust-') as name:
  TRUST=pathlib.Path(name);(TRUST/'root-only-proof').write_bytes(b'fixture');L.TRUST=TRUST;receipt=pathlib.Path(os.environ['PHARA_ROOT_BUNDLE_RECEIPT']).read_bytes();assert L.sha(receipt)=='f075bb7d6a867146293646635fb9d86e628c4abcbaf033b228e26ab56a09c92f';members={k:receipt if k=='receipt' else (REPO/path).read_bytes() for k,path in BUNDLE.ROLES.items()};files={BUNDLE.ROLES[k]:b for k,b in members.items()};files.update({path:(REPO/path).read_bytes() for path in L.CHILD.values()});files.update({n:b'fixture-not-real-image' for n in L.PAYLOAD});files.update({'deploy/fixture-data-'+str(i)+'.txt':b'fixture' for i in range(20)})
  for n,b in files.items():owned_file(STAGE/n,b)
  entries={n:{'sha256':L.sha(b),'bytes':len(b),'mode':'0600','origin':'official-payload' if n in L.PAYLOAD else 'product' if n=='deploy/schema-backup-receipt.py' else 'driver'} for n,b in files.items()};accept={'format':1,'kind':'exact-root-controller-acceptance','targetProductCommit':B,'targetProductTree':C,'targetImageReceiptSHA256':D,'targetSourceSHA256':E,'oldRelease':A,'oldAppImage':'sha256:'+A,'oldBackupImage':'sha256:'+C,'targetAppImage':'sha256:'+B,'targetBackupImage':'sha256:'+D,'driverSourceCommit':F,'driverSourceTree':E,'rootFiles':{BUNDLE.ROLES[k]:L.sha(b) for k,b in members.items()},'rootControllerProofSHA256':A,'officialProductProofSHA256':B,'receiptTransportProofSHA256':C};a=L.canon(accept);full=L.canon({'format':1,'stagePath':str(STAGE),'targetRelease':B,'targetTree':C,'targetImageReceiptSHA256':D,'entries':entries});projection=L.canon({'format':1,'acceptanceSHA256':L.sha(a),'stagePath':str(STAGE),'targetProductCommit':B,'targetProductTree':C,'targetImageReceiptSHA256':D,'targetSourceSHA256':E,'driverSourceCommit':F,'driverSourceTree':E,'fullStageManifestSHA256':L.sha(full),'entries':{BUNDLE.ROLES[k]:{'sha256':L.sha(b),'bytes':len(b)} for k,b in members.items()}});idx=BUNDLE.index_for(a,projection,members);bundle_raw=(HERE/'paired-74-13-streamlined-root-bundle-review.py').read_bytes();controller=L.canon({'kind':'exact-final-controller-acceptance','acceptanceSHA256':L.sha(a),'fullStageManifestSHA256':L.sha(full),'actualControllerProofSHA256':A,'officialProductProofSHA256':B,'receiptTransportProofSHA256':C});L.REVIEWED_ACCEPTANCE_SHA256=L.sha(a);L.REVIEWED_ROOT_PROJECTION_SHA256=L.sha(projection);L.REVIEWED_ROOT_INDEX_SHA256=L.digest(idx);L.REVIEWED_ROOT_BUNDLE_SOURCE_SHA256=L.sha(bundle_raw);L.REVIEWED_FULL_STAGE_SHA256=L.sha(full);L.REVIEWED_CONTROLLER_ACCEPTANCE_SHA256=L.sha(controller);inputs=TRUST/('phara-paired-74-13-input-'+L.sha(full));inputs.mkdir(mode=0o700)
  for n,b in {'acceptance.json':a,'root-projection.json':projection,'full-stage.json':full,'root-bundle.py':bundle_raw,'controller-acceptance.json':controller}.items():path=inputs/n;path.write_bytes(b);path.chmod(0o400)
  original=L.load_fixed
  def trusted_load(role,raw,where):
   module=original(role,raw,where)
   if role=='trusted_bundle':
    module.TRUST_PARENT=TRUST;load_original=module.closed_load
    def loaded(dest):
     mods,receipt,index=load_original(dest);synthetic_loaded_bundle(mods);return mods,receipt,index
    module.closed_load=loaded
   return module
  L.load_fixed=trusted_load;L.child_preflight=synthetic_preflight
  with mock.patch.object(pwd,'getpwnam',lambda n:USER if n=='phara-deploy' else (_ for _ in ()).throw(KeyError(n))):
   try:L.launch();raise AssertionError('fixture fault reported success')
   except L.Refused as err:assert str(err)=='launcher-final-result-not-verified',str(err)
  assert EVENTS[:3]==['root-readonly','fixture-approval-not-human','root-resources'];assert EVENTS.count('fixture-approval-not-human')==1
  if CASE=='pre-sql':assert EVENTS==['root-readonly','fixture-approval-not-human','root-resources','root-stores','root-hold','root-old-observe','root-old-hold-delete','root-old-hold-absent','root-old-resource-restore'];assert not MARK.exists() and RESTORED.exists();assert json.loads(RESTORED.read_bytes())['schema']=={'workspace':72,'messenger':11}
  else:assert EVENTS==['root-readonly','fixture-approval-not-human','root-resources','root-stores','root-hold'];assert MARK.exists() and not RESTORED.exists() and json.loads(MARK.read_bytes())['sqlStarted'] is True
  try:os.fstat(9)
  except OSError:pass
  else:raise AssertionError('root FD9 not closed after failure')
  print('PASS assembled '+CASE+' fixture: actual launcher/fork/owner/FD9/private socket, synthetic '+('exact old recovery witness and resource restoration' if CASE=='pre-sql' else 'durable SQL claim sticky; no old start or retry')+'; no human approval or production acceptance',flush=True)
if __name__=='__main__':run()
