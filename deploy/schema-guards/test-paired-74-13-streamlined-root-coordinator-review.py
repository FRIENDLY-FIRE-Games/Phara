"""Synthetic root coordinator fault tests: no Docker/SQL/nft/swap operations."""
import importlib.util,pathlib,sys,types,unittest,copy
import unittest.mock as mock
HERE=pathlib.Path(__file__).parent
s=importlib.util.spec_from_file_location('coordinator74',HERE/'paired-74-13-streamlined-root-coordinator-review.py');m=importlib.util.module_from_spec(s);sys.modules[s.name]=m;s.loader.exec_module(m);A='a'*64;B='b'*64;C='c'*64;D='d'*64
SOURCES={'compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','compose.presence-private.review.yaml','deploy/presence-private-managed-contract.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/release-schema-gate.py','deploy/vps.sh','deploy/messenger-vps.sh','deploy/voice-pilot-guard.sh','deploy/presence-private-managed-adapter.py'}
class Fixture:
 def __init__(self):
  self.events=[];self.owner=1001;self.fail=None;self.raw={n:n.encode() for n in SOURCES};self.pins={k:m.sha(v) for k,v in self.raw.items()};self.old={k:{'id':str(i)*64,'image':'sha256:'+A} for i,k in enumerate(('app','platform','messenger','postgres','messenger-postgres','caddy','livekit'),1)};self.old['livekit']['ports']={'7881/tcp':[{'HostIp':'192.168.0.2','HostPort':'7881'}]};self.new=copy.deepcopy(self.old)
  for k in ('app','platform','messenger'):self.new[k]['image']='sha256:'+B
  self.oldmarkers={k:{'schema':m.OLD,'release':A,'image':'sha256:'+A,'anchors':self.old,'sources':self.pins} for k in ('presence','voice')};self.target={k:{'schema':m.TARGET,'release':B,'image':'sha256:'+B,'anchors':self.new,'sources':self.pins} for k in ('presence','voice')};self.markers=self.target
  q=m.Coordinator.__new__(m.Coordinator);self.q=q;q.a={'oldRelease':A,'targetRelease':B,'actualPreflight':{'privateKeysSHA256':C},'targetSourceSHA256':m.digest(self.pins),'preparedSHA256':D};q.h=A;q.prepared={'oldPresence':self.oldmarkers['presence'],'oldVoice':self.oldmarkers['voice']};q.t=self;q.m=types.SimpleNamespace(root_hold=types.SimpleNamespace(read_fixed=self.read));q.swap=types.SimpleNamespace(restore_after_verified=self.restore,disabled=True,attempted=True);q.resources={'fixture':True};q.old_snapshot=None;q.target_snapshot={'sqlStarted':True,'targetMarkers':self.target};self.deleted=True;self.identity=D
 def lock(self):self.events.append('lock')
 def keys(self):return C
 def table_names(self):return {('inet','phara_hold_fixture')} if self.fail=='hold' else set()
 def read(self,p,*args,**kwargs):
  n=p.relative_to(m.ROOT).as_posix();
  if n in m.MARKERS:return b'bad' if self.fail=='marker' else m.canon(self.markers[m.MARKERS[n]])
  return self.raw[n]
 def docker_view(self,i,field):
  a=next(x for x in self.markers['presence']['anchors'].values() if x['id']==i)
  return {'.Image':a['image'],'.State.Running':self.fail!='running','.State.Health.Status':'healthy','.HostConfig.PortBindings':a.get('ports')}[field]
 def run(self,cmd):
  if 'psql' in cmd:
   self.events.append('ledger');return b'f\n' if self.fail=='ledger' else b't\n'
  if 'inspect' in cmd:return b'false\n' if self.fail!='discussion' else b''
  if 'ls' in cmd:self.events.append('scratch');return b'leftover' if self.fail=='scratch' else b''
  return b''
 def restore(self,witness):
  if witness() is True:self.events.append('swap-restored');return True
  raise AssertionError('unverified restore')
 def tls(self,*a,**kw):self.events.append('tls');return types.SimpleNamespace(returncode=1 if self.fail=='tls' else 0,stdout=b'')
class Tests(unittest.TestCase):
 def test_target_exact_runtime_and_root_scratch_before_swap(self):
  e=Fixture();r={'status':'target-ready-markers-cleared','schema':m.TARGET}
  with mock.patch.object(m.os.path,'lexists',return_value=False),mock.patch.object(m.subprocess,'run',e.tls):self.assertTrue(e.q.restore_resources_after_verified_health(A,r))
  self.assertEqual(e.events.count('ledger'),2);self.assertEqual(e.events.count('scratch'),3);self.assertLess(e.events.index('tls'),e.events.index('swap-restored'));self.assertEqual(e.events[-1],'swap-restored')
 def test_each_actual_final_fault_keeps_swap_and_refuses(self):
  r={'status':'target-ready-markers-cleared','schema':m.TARGET}
  for fail in ('hold','marker','ledger','discussion','scratch','tls','running'):
   e=Fixture();e.fail=fail
   with self.subTest(fail=fail),mock.patch.object(m.os.path,'lexists',return_value=False),mock.patch.object(m.subprocess,'run',e.tls):self.assertRaises(m.Refused,e.q.restore_resources_after_verified_health,A,r)
   self.assertNotIn('swap-restored',e.events)
 def test_partial_or_post_sql_old_recovery_never_restores(self):
  e=Fixture();r={'status':'target-ready-markers-cleared','schema':{'workspace':74,'messenger':11}};self.assertRaises(m.Refused,e.q.restore_resources_after_verified_health,A,r);e.q.old_snapshot={'sqlStarted':True};self.assertRaises(m.Refused,e.q.restore_resources_after_verified_health,A,{'status':'old-pre-sql-restored','schema':m.OLD});self.assertRaises(m.Refused,e.q.abort_before_outage_resources,e.q.a,A,e.q.resources);self.assertRaises(m.Refused,m.production);self.assertNotIn('swap-restored',e.events)
if __name__=='__main__':unittest.main()
