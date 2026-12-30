"""Pure current M069 DDNS lifecycle contracts; no Docker, host or network."""
import importlib.util,json,hashlib,sys,unittest
from pathlib import Path
from unittest.mock import MagicMock,patch

def load(name,file):
 spec=importlib.util.spec_from_file_location(name,Path(__file__).with_name(file));m=importlib.util.module_from_spec(spec);sys.modules[name]=m;spec.loader.exec_module(m);return m
r=load('ddns_runtime_fixture','voice-regular-ddns-runtime.py')
c=load('ddns_legacy_marker','voice-regular-managed-contract.py')
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode()
def need(ok,code):
 if not ok:raise ValueError(code)
class Marker:
 def __init__(self,markers,name):self.markers,self.name=markers,name
 def unlink(self):del self.markers[self.name]
class Runtime(unittest.TestCase):
 def setUp(self):
  self.old={'release':'a'*64,'image':'sha256:'+'b'*64,'messenger':'9'*64,'messengerMounts':[],'schema':{'workspace':71,'messenger':9}, 'anchors':{s:{'id':str(i)*64,'image':'sha256:'+'a'*64,'mounts':[],'networks':['phara_default'],'ports':{}} for i,s in enumerate(sorted(c.ANCHORS),1)}}
  c.parse_enabled_marker(canonical(self.old));self.markers={'enabled':canonical(self.old)};self.m=MagicMock();m=self.m
  self.plan={'siteHost':'fixture.invalid','beforeIPv4':'8.8.8.8','afterIPv4':'1.1.1.1','beforeYAMLSHA':'a'*64,'afterYAMLSHA':'b'*64,'beforeConfigSHA':'c'*64,'afterConfigSHA':'d'*64}
  m.same_schema.side_effect=lambda old:old['schema'];m.need.side_effect=need;m.canonical.side_effect=canonical;m.strict.side_effect=json.loads;m.old_contract.side_effect=c.parse_enabled_marker
  m.markers.side_effect=lambda:list(self.markers);m.marker.side_effect=lambda n:Marker(self.markers,n);m.name.side_effect=lambda n:n;m.exists.side_effect=lambda n:n in self.markers
  m.smallfile.side_effect=lambda p,mode:self.markers[p.name];m.create.side_effect=lambda p,raw:self.markers.__setitem__(p.name,raw)
  m.replace_tx.side_effect=lambda a,b:self.markers.__setitem__('transition',canonical(b));m.move_marker.side_effect=lambda a,b,raw:self.markers.__setitem__(b,self.markers.pop(a))
  m.sha.side_effect=lambda p:hashlib.sha256(str(p).encode()).hexdigest();m.config.return_value=({}, {'PHARA_REGULAR_VOICE_CONTROL_IP':'192.0.2.2'})
  m.anchors.return_value=self.old['anchors'];m.current_messenger.side_effect=lambda rel,img,on:'8'*64 if on else '7'*64;m.sfu_check.return_value='6'*64;m.view.return_value=False;m.ids.side_effect=lambda name:'8'*64 if name=='messenger' else '6'*64
  self.local=patch.object(r,'local_config',return_value=({},b'{}'));self.local.start();self.addCleanup(self.local.stop)
  self.replace=patch.object(r,'replace_config');self.replace.start();self.addCleanup(self.replace.stop)
  self.sleep=patch.object(r.time,'sleep');self.sleep.start();self.addCleanup(self.sleep.stop)
 def test_valid_plan_rejects_reserved_and_same(self):
  self.assertEqual(r.plan(canonical(self.plan),self.m),self.plan)
  for ip in ('192.0.2.2',self.plan['beforeIPv4']):
   with self.assertRaises(ValueError):r.plan(canonical(dict(self.plan,afterIPv4=ip)),self.m)
 def test_ledger_failure_precedes_stopping_and_marker_write(self):
  self.m.ledger.side_effect=ValueError('fixture-ledger-drift')
  with self.assertRaises(ValueError):r.prepare(self.m,self.plan)
  self.assertEqual(self.markers,{'enabled':canonical(self.old)});self.m.halt.assert_not_called();self.m.create.assert_not_called()
 def test_same_release_preserves_legacy_enabled_shape(self):
  r.prepare(self.m,self.plan);self.assertEqual(list(self.markers),['transition']);tx=json.loads(self.markers['transition']);self.assertEqual(tx['schema'],{'workspace':71,'messenger':9});self.assertTrue(tx['sources'])
  self.assertEqual([x.args for x in self.m.halt.call_args_list],[('8'*64,'messenger'),('6'*64,'livekit')]);r.resume(self.m,self.plan)
  self.assertEqual(self.markers,{'enabled':canonical(self.old)});c.parse_enabled_marker(self.markers['enabled']);self.m.recreate.assert_called_once_with(self.old['release'],True)
 def test_source_drift_refuses_resume(self):
  r.prepare(self.m,self.plan);self.m.sha.side_effect=lambda p:'0'*64
  with self.assertRaises(ValueError):r.resume(self.m,self.plan)
  self.assertEqual(list(self.markers),['transition']);self.m.recreate.assert_not_called()
 def test_rollback_sticky_text_never_reopen(self):
  r.prepare(self.m,self.plan);self.m.CONFIG=Marker({'config':b'{}'},'config');self.m.smallfile.side_effect=lambda p,mode:b'{}' if p.name=='config' else self.markers[p.name]
  r.rollback(self.m,self.plan);self.assertEqual(list(self.markers),['rollback']);self.assertEqual(json.loads(self.markers['rollback'])['phase'],'recovery-required');self.m.recreate.assert_called_once_with(self.old['release'],False)
if __name__=='__main__':unittest.main()
