"""Synthetic end-to-end single approval over real journal and machine receipt
code. Actual PG/age/UID10001 transport proofs are independent isolated jobs;
this fixture supplies bounded synthetic helper outputs, not live authorization.
On Linux nonroot, an additional real isolated durable receipt fsync/readback
fixture runs under a temporary source root, never /opt/phara.
"""
import copy,importlib.util,os,pathlib,sys,tempfile,time,types,unittest,unittest.mock as mock
HERE=pathlib.Path(__file__).resolve().parent
def load(n,p):
 s=importlib.util.spec_from_file_location(n,p);m=importlib.util.module_from_spec(s);sys.modules[n]=m;s.loader.exec_module(m);return m
legacytest=load('streamlined_legacy_fixture',HERE/'test-paired-73-13-operator-binding-end-to-end.py');base=legacytest.base;a=legacytest.a;h=legacytest.h;policy=load('streamlined_policy',HERE/'paired-73-13-streamlined-review.py');machine=load('streamlined_machine',HERE/'paired-73-13-streamlined-machine-receipts.py');driver=load('streamlined_driver',HERE/'paired-73-13-streamlined-driver-review.py');receipts=load('streamlined_receipts',HERE/'paired-73-13-operator-receipts.py');legacy=legacytest.binding;ROOTPIN=legacytest.ROOTPIN;KEY=legacytest.KEY;PIN=legacytest.PIN
class MemoryReceipts:
 def __init__(self,*_):self.files={}
 def write(self,n,v):assert n not in self.files;self.files[n]=copy.deepcopy(v)
 def read(self,n):return copy.deepcopy(self.files[n])
class Fixture(legacytest.Environment):
 def __init__(self,store_factory=MemoryReceipts):
  super().__init__();self.store_factory=store_factory;self.pre.contract=base.contract;self.pre.exact=lambda *args:{'actual-catalogue':h(700)};self.pre.docker=self.docker;self.mods.policy=policy;self.mods.machine=machine;self.mods.legacy_binding=legacy;self.mods.receipts=types.SimpleNamespace(capture_independent_pair=receipts.capture_independent_pair,capture_binding=receipts.capture_binding,DurableReceipts=store_factory);self.mods.capture=types.SimpleNamespace(capture_class=lambda *args:self.Capture);self.mods.restore=types.SimpleNamespace(Restore=lambda *args:self.Isolated(self));self.mods.recipient.Recipient=lambda *args:self.Recipient(self);self.machine_store=None;self.root=self.Root(self);self.recovery=self.Recovery(self)
 def docker(self,*args,**kw):
  if args[-1] in ('migrate','messenger-migrate'):
   self.events.append('sql:'+args[-1]);
   if self.fail==args[-1]:raise RuntimeError('synthetic sql refusal')
   return b''
  if args[0] in ('container','network','volume') and len(args)>1 and args[1]=='ls':return b'leftover' if self.fail=='cleanup' else b''
  raise AssertionError('unexpected synthetic command')
 class Recipient:
  def __init__(self,e):self.e=e
  def generate(self,r,i):self.e.events.append('actual-recipient');return {'combinedApprovalSHA256':r['approvalSHA256'],'oldRelease':r['approved']['plan']['oldRelease'],'targetRelease':r['approved']['plan']['targetRelease'],'originalRecipientsSHA256':h(310),'maintenanceRecipientSHA256':h(311),'isolatedRecipientsSHA256':h(312)}
 @property
 def Capture(self):
  e=self
  class C:
   def __init__(self,p,j):pass
   def capture_pair(self,r,w,images,approval):
    e.events.append('capture:'+w)
    if e.fail=='capture:'+w:raise RuntimeError('synthetic capture refusal')
    status,_=e.case.receipts(w);at=e.now-2 if w=='old' else e.now-1
    for i,k in enumerate(base.contract.KINDS,1):
     status[k]['point']=base.contract.datetime.fromtimestamp(at,base.contract.timezone.utc).strftime('%Y%m%dT%H%M%SZ')+status[k]['point'][-13:]
     if w=='target':status[k]['ciphertextSHA256']=h(5000+i)
    return {'which':w,'combinedApprovalSHA256':r['approvalSHA256'],'backupImages':images,'status':status,'cipherStores':{k:{'device':1,'inode':i,'point':status[k]['point']} for i,k in enumerate(base.contract.KINDS,1)},'captureWindow':{'start':at,'end':at},'recipientApprovalSHA256':r['recipientApprovalSHA256']}
  return C
 class Isolated:
  def __init__(self,e):self.e=e
  def project(self,r,w,k):return 'phara-'+k+'-restore-fixture'+w
  def run_authenticated_restore(self,r,w,k,status,store,image):
   self.e.events.append('restore:'+w+':'+k);v={**status,'isolatedRestoreVerified':True,'restoreProjectSHA256':receipts.sha(self.project(r,w,k).encode()),'verifiedAt':int(time.time())}
   if self.e.fail=='tamper':v['scopeSHA256']=h(999)
   return receipts.canonical(v)+b'\n'
  def verify_restored_and_cleanup(self,*a):pass
 class Root:
  def __init__(self,e):self.e=e;self.inner=e.transport()
  def preflight(self):return ROOTPIN
  def keys(self):return KEY
  def prepare_approved_resources(self,a,d):
   self.e.events.append('approved-resources');assert d==policy.digest(a);return {'authorizationSHA256':d,'swapReceiptSHA256':h(700),'receiptCopySHA256':a['actualPreflight']['transportAdapterSHA256'],'capacityProjectionSHA256':a['actualPreflight']['capacityProjectionSHA256']}
  def prepare_stores(self):return self.inner.prepare_stores()
  def apply(self):return self.inner.apply()
  def readback(self):return self.inner.readback()
  def delete_exact(self,i):return self.inner.delete_exact(i)
  def absent_exact(self,i):return self.inner.absent_exact(i)
  def restore_resources_after_verified_health(self,d,r):assert r['status']=='target-ready-markers-cleared';self.e.events.append('restore-resources')
 class Recovery:
  def __init__(self,e):self.e=e
  def abort_before_outage(self,*a):self.e.events.append('abort-before-outage')
  def abort_preoutage_journal(self,*a):self.e.events.append('abort-preoutage-journal')
  def observe_pre_sql(self,p,j,r,auth,d):
   self.e.events.append('observe-old-recovery');return {'authorizationSHA256':d,'schema':policy.OLD,'scopeSHA256':auth['scopeSHA256'],'immutableAnchorsSHA256':auth['immutableAnchorsSHA256'],'currentMarkersSHA256':h(800),'oldCatalogueAclSHA256':h(801),'exactOldContainerStateSHA256':h(802),'holdState':'unknown' if self.e.fail=='ambiguous' else 'exact-held','holdObservationSHA256':h(803),'writerState':'all-old-stopped'}
  def recover_verified_old(self,p,j,r,auth,d,obs,decision,res):assert decision['allowOldStart'] and r['sqlStarted'] is False;self.e.events.append('auto-old-recovery')
 def authorization(self):
  images=legacy.backup_images(self.pre,self.approval);obs={'rootPreflightSHA256':ROOTPIN,'privateKeysSHA256':KEY,'backupImages':images,'capacityProjectionSHA256':h(702),'renderReceiptSHA256':policy.digest({'fixture':'render'}),'transportAdapterSHA256':self.pre.manifest['files']['deploy/schema-backup-receipt.py'],'swapPlan':{'mode':'none'}};return policy.make_authorization(self.approval,obs,self.now,1800)
 def run(self,bad=False):
  auth=self.authorization();digest=policy.digest(auth) if not bad else h(999);self.mods.receipts.DurableReceipts=self.store_factory;self.mods.adapter.SecureStore=self.mods.adapter.SecureStore;self.d=driver.Driver(self.pre,self.mods,self.root,self.recovery,{'fixture-only':True})
  with mock.patch.object(driver,'admission',lambda _:None),mock.patch.object(legacy,'prepare_directories',lambda *args:None):return self.d.run(self.approval,auth,digest)
class Tests(unittest.TestCase):
 def test_single_actual_approval_then_machine_receipts(self):
  e=Fixture();out=e.run();self.assertEqual(out['status'],'target-ready-markers-cleared');self.assertEqual([x for x in e.events if x.startswith('sql:')],['sql:migrate','sql:messenger-migrate']);self.assertLess(e.events.index('receipt-uid10001-preflight'),e.events.index('drain'));self.assertLess(e.events.index('restore:old:messenger'),e.events.index('sql:migrate'));self.assertLess(e.events.index('restore:target:messenger'),e.events.index('active-runtime'));self.assertEqual(e.events[-1],'restore-resources');self.assertFalse(any(x.startswith('confirm:') for x in e.events))
 def test_wrong_single_approval_or_bad_transport_no_outage(self):
  e=Fixture();self.assertRaises(policy.Refused,e.run,True);self.assertEqual(e.events,[]);e=Fixture();e.fail='receipt-preflight';self.assertRaises(RuntimeError,e.run);self.assertNotIn('hold',e.events);self.assertIn('abort-before-outage',e.events)
 def test_actual_pre_sql_capture_failure_auto_old_recovery(self):
  e=Fixture();e.fail='capture:old';self.assertRaises(RuntimeError,e.run);self.assertIn('auto-old-recovery',e.events);self.assertFalse(any(x.startswith('sql:') for x in e.events));r=e.d.j.active();self.assertFalse(r['sqlStarted']);self.assertEqual(r['phase'],'writers-stopped')
 def test_tampered_restore_or_cleanup_refuses_before_sql(self):
  for fail in ('tamper','cleanup'):
   e=Fixture();e.fail=fail;self.assertRaises((receipts.Refused,machine.Refused),e.run);self.assertIn('auto-old-recovery',e.events);self.assertFalse(any(x.startswith('sql:') for x in e.events))
 def test_post_sql_failure_sticky_no_old_recovery(self):
  e=Fixture();e.fail='messenger-migrate';self.assertRaises(RuntimeError,e.run);r=e.d.j.active();self.assertTrue(r['sqlStarted']);self.assertEqual(r['phase'],'messenger-sql-dispatched');self.assertNotIn('auto-old-recovery',e.events);self.assertNotIn('hold-delete',e.events)
if __name__=='__main__':unittest.main()
