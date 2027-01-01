"""Synthetic end-to-end binding protocol/fault test. No host paths, Docker,
root or DB actions; actual PG/media/packet/restore proofs are separate jobs.
Uses real binding, journal, marker converter and private socketpair broker.
"""
import copy,importlib.util,pathlib,sys,threading,time,types,unittest,unittest.mock as mock
HERE=pathlib.Path(__file__).resolve().parent
def load(name,p):
 s=importlib.util.spec_from_file_location(name,p);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
base=load('operator_fixture_journal',HERE/'test-paired-73-13-maintenance-adapter.py');a=base.m;contract=base.contract;fixture=base.fixtures;h=base.h
binding=load('operator_binding',HERE/'paired-73-13-operator-binding.py');broker=load('operator_broker',HERE/'paired-73-13-operator-root-broker.py');marker=load('operator_marker',HERE/'paired-73-13-operator-marker-driver.py')
PIN=h(2001);KEY=h(2002);ROOTPIN=h(2003)
class Environment:
 def __init__(self):
  self.case=base.AdapterTest();self.case.setUp();self.approval=copy.deepcopy(self.case.approved);self.now=int(time.time());self.approval['plan']['expiresAt']=self.now+3600;self.events=[];self.images={};self.receipts={};self.fail=None;self.gateway=False;self.sfu=False;self.held=False;self.deleted=False;self.pre=self.preflight();self.mods=self.modules()
 def preflight(self):
  e=self
  class Pre:
   def __init__(self):self.host=self;self.runner=self;self.stage=pathlib.Path('/opt/phara/.release.fixture');self.manifest=e.case.manifest;self.backup_only=types.SimpleNamespace(QuiescentCapture=object,preflight_receipt_transport=lambda p,i:e.receipt_preflight(),verify_receipt_preflight=lambda p,i,q:e.receipt_verify(q));self.promotion_candidate={};self.promotion=types.SimpleNamespace(promotion_approval=lambda r,c:{'fixture':'controller','postpoint':r['postpoint']},promote_verified=lambda p,j,r,s:j.update(r,'controller-promoted'))
   def lock(self):pass
   def verify_pins(self):return True
   def exact(self,*_):return True
   def verify_backup_helpers(self,w):return self.manifest['backupStacks'][w]
   def view(self,k,tag,expr):
    if expr=='.Id':return 'sha256:'+h(800 if tag.endswith(e.approval['plan']['targetRelease']) else 801)
    if expr=='.Config.User':return '10001:10001'
    return tag.split(':')[1]
   def image_pin(self,*_):return True
   def docker(self,*args,**kw):
    e.events.append('sql:'+args[-1]);
    if e.fail==args[-1]:raise RuntimeError('synthetic SQL refusal')
   def authorize_prepared(self,prepared,approved,now):return a.CombinedJournal(self.store).begin(prepared,approved)
   def stopped_evidence(self,r,which,schemas):
    if schemas==a.OLD:return {'barrier':True,'oldCatalogue':True}
    result={'schema':schemas,'exactCatalogue':True,'scopeVerified':True,'barrier':True}
    if schemas==a.TARGET:result['at']=e.now-1
    return result
  return Pre()
 def receipt_preflight(self):
  self.events.append('receipt-uid10001-preflight')
  if self.fail=='receipt-preflight':raise RuntimeError('synthetic receipt readability refusal')
  return h(3012)
 def receipt_verify(self,q):
  self.events.append('receipt-witness')
  if self.fail=='receipt-witness':raise RuntimeError('synthetic receipt identity drift')
  return q==h(3012)
 def modules(self):
  e=self
  class Store(base.MemoryStore):
   def __init__(self,lock):super().__init__(e.case.old,a.canonical(e.case.voice));self.promoted=True
   def replace(self,k,old,new):super().replace(k,old,new);e.events.append('phase:'+a.strict(new)['phase'] if k==a.JOURNAL else 'marker:'+k)
   def remove(self,k,old):super().remove(k,old);e.events.append('remove:'+k)
  class Render:
   def __init__(self,p,j):pass
   def preflight(self,p):return {'fixture':'render'}
  class Recipient:
   def __init__(self,*_):pass
   def generate(self,r,i):e.events.append('recipient');return {'fixture':'recipient'}
  class Ingress:
   def __init__(self,p,j,hold):self.j=j;self.hold=hold
   def drain(self,r,now):assert self.hold.readback()==r['holdIdentitySHA256'];e.events.append('drain');return self.j.writers_stopped(r,{'stopped':{k:e.case.old['anchors'][k]['id'] for k in a.WRITERS},'oldCatalogue':True,'barrier':True,'immutableAnchorsSHA256':e.approval['plan']['immutableAnchorsSHA256'],'at':e.now-10})
  class Capture:
   def __init__(self,p,j):pass
   def capture_pair(self,r,w,images,approval):e.events.append('capture:'+w);return {'fixture':w}
  class Receipts:
   @staticmethod
   def DurableReceipts(*_):return object()
   @staticmethod
   def capture_independent_pair(p,j,r,w,captured,restore,store):
    e.events.append('restore:'+w);status,restored=e.case.receipts(w);at=e.now-2 if w=='old' else e.now-1
    for i,k in enumerate(contract.KINDS,1):
     status[k]['point']=contract.datetime.fromtimestamp(at,contract.timezone.utc).strftime('%Y%m%dT%H%M%SZ')+status[k]['point'][-13:];restored[k]={**status[k],'isolatedRestoreVerified':True,'restoreProjectSHA256':h(4000+len(e.receipts)*10+i),'verifiedAt':e.now}
     if w=='target':status[k]['ciphertextSHA256']=h(5000+i);restored[k]['ciphertextSHA256']=status[k]['ciphertextSHA256']
    e.receipts[w]=(status,restored);return {'pairSHA256':a.sha(a.canonical(status)),'restoreSHA256':a.sha(a.canonical(restored))}
   @staticmethod
   def bind_pair_from_store(p,j,r,w,store,approval=None):
    s,t=e.receipts[w];return j.bind_prepoint(r,contract,p.manifest,s,t,e.now,approval,True,True) if w=='old' else j.bind_postpoint(r,contract,p.manifest,s,t,e.now,True,True)
  class Runtime:
   def __init__(self,p,j,*_):self.j=j
   def transition(self,r,plan):
    e.sfu=True;e.events.append('active-runtime');r=self.j.update(r,'target-runtime-verified',renderReceiptSHA256=h(91),baselineObservation={'fixture':True},releaseStateSHA256=h(93),releaseStateReceipt={'fixture':True});target=fixture.target(e.case.old);target['schema']=a.TARGET;n=fixture.transform(e.case.old,True,1500,target);voice=a.strict(fixture.voice(n));voice['messenger']=h(1510);raw=a.canonical(voice);n['voiceSHA']=a.sha(raw);health={'schema':a.TARGET,'scope':n['scope'],'incarnation':n['incarnation'],'baselineMessenger':h(1510),'directMembers':True,'board':True,'channelInfo':True,'voice':True,'additionalDeliveryDisabled':True};return self.j.prepare_conversion(r,a.canonical(n),raw,n['sources'],fixture.m,health),health
  class Gateway:
   def __init__(self,*_):pass
   def target_private_ready(self,*_):return True
   def caddy_stopped(self,r):return not e.gateway
   def start_exact_gateway(self,r):assert e.deleted and not e.gateway;e.gateway=True;e.events.append('gateway-start')
   def gateway_ready(self,*_):return e.gateway
   def stop_exact_gateway(self,*_):e.gateway=False;e.events.append('gateway-stop')
   def stop_exact_sfu(self,*_):e.sfu=False;e.events.append('sfu-stop')
  adapter=types.SimpleNamespace(SecureStore=Store,CombinedJournal=a.CombinedJournal,migration_commands=a.migration_commands)
  return types.SimpleNamespace(adapter=adapter,observation=types.SimpleNamespace(verify_original_verifier=lambda p:True,verify_promoted_observation=lambda p,j,r,hold:True),recipient=types.SimpleNamespace(measure_capacity=lambda p,r:{'fixture':True},Recipient=Recipient),render=types.SimpleNamespace(Render=Render),ingress=types.SimpleNamespace(Ingress=Ingress),capture=types.SimpleNamespace(capture_class=lambda *args:Capture),restore=types.SimpleNamespace(Restore=lambda *args:object()),receipts=Receipts,helper_promotion=types.SimpleNamespace(promote_verified=lambda j,r,p,s:j.update(r,'target-schema-verified',targetHelperStacksSHA256=h(22))),compose_promotion=types.SimpleNamespace(promote_verified=lambda j,r,p,renderer,receipt:(j.update(r,'compose-promoted'),{})),runtime=types.SimpleNamespace(Runtime=Runtime),release_state=types.SimpleNamespace(),broker=broker,marker=marker,gateway=types.SimpleNamespace(Gateway=Gateway))
 def transport(self):
  e=self
  class Root:
   def phase(self):return a.strict(e.pre.store.read(a.JOURNAL))['phase']
   def preflight(self):return ROOTPIN
   def keys(self):return KEY
   def prepare_stores(self):assert self.phase()=='approved-drain';e.events.append('stores');return True
   def apply(self):assert self.phase()=='hold-dispatched' and not e.held;e.held=True;e.events.append('hold');return PIN
   def readback(self):assert e.held and not e.deleted;return PIN
   def delete_exact(self,i):assert i==PIN and self.phase()=='hold-delete-dispatched' and e.held
   # Actual root transport mutation is represented by explicitly typed fake.
   def absent_exact(self,i):
    assert i==PIN
    if e.fail=='delete':return False
    if not e.deleted:e.deleted=True;e.events.append('hold-delete')
    return True
  return Root()
 def run(self):
  e=self
  class Operator:
   def confirm_exact(self,label,v,digest):assert digest==binding.sha(binding.canonical(v));e.events.append('confirm:'+label);return digest
  x,y=broker.channel();worker=threading.Thread(target=broker.serve,args=(x,self.transport()));worker.start();client=broker.Client(y)
  try:
   # Test-only mock of the deliberately closed acceptance and filesystem
   # setup. No production source constants, files, root or environment touched.
   with mock.patch.object(binding,'acceptance_gate',lambda _:None),mock.patch.object(binding,'prepare_directories',lambda *args:None):return binding.Driver(self.pre,self.mods,client,Operator(),{'fixture':True}).run(self.approval,binding.sha(binding.canonical(self.approval)))
  finally:client.close();worker.join(2);assert not worker.is_alive()
class Test(unittest.TestCase):
 def test_end_to_end_and_sticky_order(self):
  e=Environment();self.assertEqual(e.run()['status'],'target-ready-markers-cleared');self.assertLess(e.events.index('receipt-uid10001-preflight'),e.events.index('hold'));self.assertLess(e.events.index('receipt-witness'),e.events.index('drain'));self.assertEqual([x for x in e.events if x.startswith('sql:')],['sql:migrate','sql:messenger-migrate']);self.assertLess(e.events.index('restore:old'),e.events.index('sql:migrate'));self.assertLess(e.events.index('restore:target'),e.events.index('active-runtime'));self.assertLess(e.events.index('active-runtime'),e.events.index('hold-delete'));self.assertLess(e.events.index('hold-delete'),e.events.index('gateway-start'));self.assertEqual(e.events[-3:],['remove:'+a.PT,'remove:'+a.VT,'remove:'+a.JOURNAL]);self.assertEqual(set(e.pre.store.files),{a.PRESENCE,a.VOICE,'.messenger.enabled'})
 def test_receipt_readability_failure_refuses_before_journal_and_hold(self):
  e=Environment();e.fail='receipt-preflight';self.assertRaises(RuntimeError,e.run)
  for event in ('hold','drain','capture:old','sql:migrate','stores'):self.assertNotIn(event,e.events)
  self.assertFalse(hasattr(e.pre,'store'));self.assertEqual(e.events,['receipt-uid10001-preflight'])
 def test_receipt_witness_drift_refuses_before_hold_after_recipient(self):
  e=Environment();e.fail='receipt-witness';self.assertRaises(RuntimeError,e.run)
  for event in ('hold','drain','capture:old','sql:migrate'):self.assertNotIn(event,e.events)
  self.assertIn('receipt-uid10001-preflight',e.events);self.assertIn('receipt-witness',e.events)
 def test_second_sql_failure_never_reopens(self):
  e=Environment();e.fail='messenger-migrate';self.assertRaises(RuntimeError,e.run);self.assertEqual(a.strict(e.pre.store.read(a.JOURNAL))['phase'],'messenger-sql-dispatched');self.assertNotIn('hold-delete',e.events);self.assertFalse(e.gateway);self.assertIn(a.PT,e.pre.store.files)
 def test_ambiguous_hold_failure_stops_both_exact_fake_ingress(self):
  e=Environment();e.fail='delete';self.assertRaises(marker.Refused,e.run);self.assertFalse(e.gateway);self.assertFalse(e.sfu);self.assertIn('sfu-stop',e.events);self.assertIn(a.JOURNAL,e.pre.store.files)
if __name__=='__main__':unittest.main()
