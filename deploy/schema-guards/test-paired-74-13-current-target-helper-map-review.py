import ast,hashlib,json,pathlib,subprocess,unittest
HERE=pathlib.Path(__file__).parent;ROOT=HERE.parents[1];PIN='fe6619dfb63c53069158fbac82c4d5f1dab613ccab10f87366222f2de9b07a68';sha=lambda b:hashlib.sha256(b).hexdigest()
class Review(unittest.TestCase):
 def test_exact_current_target_only_review_delta(self):
  raw=(HERE/'paired-74-13-current-target-helper-map-review.json').read_bytes();self.assertEqual(sha(raw),PIN);m=json.loads(raw);self.assertEqual(m['oldSchema'],{'workspace':72,'messenger':11});self.assertEqual(m['targetSchema'],{'workspace':74,'messenger':13});self.assertFalse(m['productionAdmission']);self.assertFalse(m['currentPreflightAdapterIntegrated']);self.assertFalse(m['rootCoordinatorIntegrated']);self.assertEqual(len(m['helpers']),11)
  for role,r in m['helpers'].items():
   source=subprocess.check_output(['git','-c','safe.directory='+ROOT.as_posix(),'-C',str(ROOT),'show','HEAD:'+r['predecessorSource']]);self.assertEqual(sha(source),r['predecessorSHA256']);new=(ROOT/r['reviewSource']).read_bytes();self.assertEqual(sha(new),r['reviewSHA256']);ast.parse(new)
   expected=source
   if 'exact-current-target-schema' in r['changes']:
    self.assertEqual(expected.count(b"{'workspace':73,'messenger':13}"),1);expected=expected.replace(b"{'workspace':73,'messenger':13}",b"{'workspace':74,'messenger':13}")
   if 'exact-reviewed-target-release-state-module' in r['changes']:
    self.assertEqual(expected.count(b'paired-73-13-operator-release-state.py'),1);expected=expected.replace(b'paired-73-13-operator-release-state.py',b'paired-74-13-operator-release-state-review.py')
   self.assertEqual(new,expected,role)
if __name__=='__main__':unittest.main()
