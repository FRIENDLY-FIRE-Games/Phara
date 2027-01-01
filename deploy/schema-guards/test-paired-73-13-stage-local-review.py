import importlib.util,pathlib,unittest,hashlib
HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('stage_local',HERE/'paired-73-13-stage-local-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Tests(unittest.TestCase):
 def test_no_secret_or_traversal_paths(self):
  for n in ('../foo','/opt/phara/.env','.env','.messenger.env','deploy/.secret','deploy/schema-guards/paired-73-13-../../key.py','C:/foo','internal/schema73/sql/../../evil.sql','deploy/schema-guards/paired-73-13-promoted-controller/foreign.py'):
   self.assertFalse(m.safe(n),n)
  self.assertTrue(m.safe('.env.messenger.example'));self.assertTrue(m.safe('cmd/phara/migrations/072_quiet_authority.sql'))
 def test_actual_exact_product_and_driver_git_blob_inventory(self):
  g=m.Git(HERE.parents[1]);plan=m.plan(g);self.assertEqual(len(plan),124);self.assertEqual(sum(v[2]=='driver-closed' for v in plan.values()),34)
  self.assertEqual(hashlib.sha256(plan['compose.messenger.yaml'][0]).hexdigest(),'8f656af54bb226f0fe348a6355c4dc7fad091c0ccf9788aff9b2cf6bf365789d');self.assertEqual(plan[m.BIND][0].count(m.CLOSED),1);self.assertEqual(plan['deploy/verify-deploy-images.py'][2],'product');self.assertTrue(all(m.safe(n) and not n.endswith('.env') for n in plan))
if __name__=='__main__':unittest.main()
