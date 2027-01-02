"""Synthetic POSIX filesystem and intent checks; never /opt/phara or Docker."""
import importlib.util,os,pathlib,tempfile,time,unittest
spec=importlib.util.spec_from_file_location('dnd_activation',pathlib.Path(__file__).with_name('presence-dnd-activation.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class TestActivation(unittest.TestCase):
 def sample(self):
  return {'format':1,'intent':'enable-ordinary-workspace-dnd','bridge':m.BRIDGE,'target':'1'*64,'createdAt':1000,'artifactReceiptSHA256':'2'*64,'artifact':{'run':1,'buildAttempt':1,'id':2,'sha256':'3'*64},'envSHA256':'4'*64,'markerSHA256':{'presence':'5'*64,'voice':'6'*64},'backupImages':{k:{'tag':'phara-backup:'+'7'*64,'image':'sha256:'+'8'*64} for k in m.SCHEMA},'backupStatusSHA256':{k:'9'*64 for k in m.SCHEMA}}
 def test_actual_bridge_receipt_integer_intent_strict_match(self):
  actual={'run':'53259180740','buildAttempt':'1','id':'18449816946','sha256':'c03924686be5e67554cb6ed3802156d589cceaf07adf2df2cac6faef607d922f'};approved={'run':53259180740,'buildAttempt':1,'id':18449816946,'sha256':actual['sha256']}
  self.assertTrue(m.artifact_matches(actual,approved))
  for field in ('run','buildAttempt','id'):
   for bad in (approved[field],True,1.0,'0'+actual[field],'+'+actual[field],actual[field]+' ','0',str(approved[field]+1),None):
    wrong=dict(actual);wrong[field]=bad;self.assertFalse(m.artifact_matches(wrong,approved))
   for bad in (True,False,str(approved[field]),1.0,0,-1,None):
    wrong=dict(approved);wrong[field]=bad;self.assertFalse(m.artifact_matches(actual,wrong))
  for wrong in ({**actual,'extra':0},{k:v for k,v in actual.items() if k!='id'},{**actual,'sha256':'0'*64},{**actual,'sha256':True},None,[]):self.assertFalse(m.artifact_matches(wrong,approved))
  self.assertFalse(m.artifact_matches(actual,{**approved,'extra':0}))
 def test_exact_intent_digest_and_freshness(self):
  p=self.sample();raw=m.canon(p);self.assertEqual(m.plan(raw,m.sha(raw),1000),p)
  for key,val in [('intent','other'),('bridge','0'*64),('target',m.BRIDGE),('createdAt',99),('markerSHA256',{'voice':'a'*64}),('backupStatusSHA256',{'workspace':'a'*64})]:
   x=dict(p);x[key]=val;b=m.canon(x)
   with self.assertRaises((m.Refused,TypeError,KeyError)):m.plan(b,m.sha(b),1000)
  with self.assertRaises(m.Refused):m.plan(raw,'0'*64,1000)
  with self.assertRaises(m.Refused):m.plan(raw,m.sha(raw),1901)
 def test_exact_only_env_and_reject_later(self):
  raw=b'KEEP=synthetic\nPHARA_PRESENCE_DND_ENABLED=0\nOTHER="synthetic"\n';want=raw.replace(b'DND_ENABLED=0',b'DND_ENABLED=1')
  self.assertEqual(m.plan_workspace_env_optin(raw,[b'OTHER=unchanged\n']),want)
  self.assertEqual(m.plan_workspace_env_optin(b'KEEP=synthetic',[]), b'KEEP=synthetic\nPHARA_PRESENCE_DND_ENABLED=1\n')
  for invalid in [b'PHARA_PRESENCE_DND_ENABLED =0\n',b'PHARA_PRESENCE_DND_ENABLED=0\nPHARA_PRESENCE_DND_ENABLED=1\n',b'OTHER=${PHARA_PRESENCE_DND_ENABLED}\n',b'OTHER="continued\nPHARA_PRESENCE_DND_ENABLED=0\n']:
   with self.assertRaises(m.Refused):m.plan_workspace_env_optin(invalid,[])
  with self.assertRaises(m.Refused):m.plan_workspace_env_optin(raw,[b'PHARA_PRESENCE_DND_ENABLED=0\n'])
 def test_atomic_exact_bytes_mode_and_race(self):
  with tempfile.TemporaryDirectory(prefix='dnd-synthetic-') as name:
   p=pathlib.Path(name)/'.env';raw=b'OTHER=synthetic\n';p.write_bytes(raw);p.chmod(0o600);s,b=m.stable_file(p,0o600);self.assertEqual(b,raw)
   replacement=m.plan_workspace_env_optin(raw,[]);m.atomic_optin(p,s,raw,replacement);self.assertEqual(p.read_bytes(),replacement);self.assertEqual(p.stat().st_mode&0o777,0o600)
   with self.assertRaises(m.Refused):m.atomic_optin(p,s,raw,replacement)
   self.assertEqual(p.read_bytes(),replacement);self.assertEqual(list(p.parent.iterdir()),[p])
   p.chmod(0o664)
   with self.assertRaises(m.Refused):m.stable_file(p,0o600)
 def test_exact_raw_signed_pair_and_transformed_live_map(self):
  repo=pathlib.Path(__file__).resolve().parents[1];names=tuple(m.RAW_COMPOSE_PINS)
  raw={n:(repo/n).read_text(encoding='utf-8').encode() for n in names}
  # This worktree is the successor template: remove exactly its new single
  # app flag to recover the raw signed bridge Compose source, not a live file.
  line=b'      PHARA_PRESENCE_DND_ENABLED: ${PHARA_PRESENCE_DND_ENABLED:-0}\n';self.assertEqual(raw['compose.yaml'].count(line),1);raw['compose.yaml']=raw['compose.yaml'].replace(line,b'')
  selector=repo/'deploy/workspace-postgres-topology.py';self.assertEqual(m.sha(selector.read_text(encoding='utf-8').encode()),m.PINS['deploy/workspace-postgres-topology.py']);sp=importlib.util.spec_from_file_location('exact_selector',selector);t=importlib.util.module_from_spec(sp);sp.loader.exec_module(t)
  transformed=dict(zip(names,t.render(*(raw[n] for n in names))));self.assertEqual(m.sha(m.canon(m.exact_source_maps()[1])),m.SOURCE_MAP_SHA);m.verify_topology_pair(raw,transformed,t.render)
  with self.assertRaises(m.Refused):m.verify_topology_pair(raw,raw,t.render)
  with self.assertRaises(m.Refused):m.verify_topology_pair(transformed,transformed,t.render)
  with self.assertRaises(m.Refused):m.verify_topology_pair(raw,transformed,lambda *x:x)
 def test_symlink_and_hardlink_refused(self):
  with tempfile.TemporaryDirectory(prefix='dnd-synthetic-') as name:
   base=pathlib.Path(name);p=base/'original';p.write_bytes(b'OTHER=synthetic\n');p.chmod(0o600);q=base/'.env';q.symlink_to(p)
   with self.assertRaises(m.Refused):m.stable_file(q,0o600)
   q.unlink();os.link(p,q)
   with self.assertRaises(m.Refused):m.stable_file(q,0o600)
if __name__=='__main__':unittest.main()
