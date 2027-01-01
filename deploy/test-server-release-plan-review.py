import importlib.util,pathlib,unittest
p=pathlib.Path(__file__).with_name('server-release-plan-review.py');s=importlib.util.spec_from_file_location('server_release',p);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);A='a'*64;B='b'*64;C='c'*64
class Tests(unittest.TestCase):
 def fixture(self):
  r={'format':2,'sourceSha':A,'artifact':{},'images':{k:{'identity':{'id':'sha256:'+B,'revision':A},'manifest':{'digest':'sha256:'+C},'archiveSha256':B} for k in ('app','backup')}};return m.canon(r)+b'\n',{'stream':'server','version':m.LEGACY_SEED,'provenance':'reviewed-legacy-seed'}
 def test_explicit_independent_stream_and_source(self):
  r,p=self.fixture();v=m.prepare('1.0.15602',p,A,r);self.assertEqual(v['tag'],'server-v1.0.15602');self.assertEqual(v['state'],'built-not-deployed');self.assertNotIn('databaseSchema',v)
  for bad in ('1.0.15601','1.0.73','windows-v1.0.15602','1.0.015602'):
   self.assertRaises(m.Refused,m.prepare,bad,p,A,r)
  self.assertRaises(m.Refused,m.prepare,'1.0.15602',{**p,'stream':'android'},A,r);self.assertRaises(m.Refused,m.prepare,'1.0.15602',p,B,r)
 def test_actual_deploy_proof_schema_distinct(self):
  r,p=self.fixture();v=m.prepare('1.0.15602',p,A,r);a={'sourceSHA256':A,'metadataSHA256':m.sha(m.canon(v)),'imageReceiptSHA256':v['imageReceiptSHA256'],'installedImages':{'app':'sha256:'+C,'backup':'sha256:'+B},'actualHealthSHA256':A,'databaseSchema':{'workspace':73,'messenger':13},'markerClearSHA256':C};out=m.verified_deployment(v,a);self.assertEqual(out['version'],'1.0.15602');self.assertEqual(out['actualDeployment']['databaseSchema'],{'workspace':73,'messenger':13});self.assertFalse(out['publishAllowedByThisPurePlan']);self.assertRaises(m.Refused,m.verified_deployment,v,{**a,'installedImages':{'app':'sha256:'+A,'backup':'sha256:'+B}})
if __name__=='__main__':unittest.main()
