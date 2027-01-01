import importlib.util,pathlib,unittest
spec=importlib.util.spec_from_file_location('plan',pathlib.Path(__file__).with_name('paired-74-13-grouped-plan-review.py'));p=importlib.util.module_from_spec(spec);spec.loader.exec_module(p)
class Review(unittest.TestCase):
 def test_exact_groups(self):
  x=p.migration_plan();self.assertEqual([s['transactionVersions'] for s in x['steps']],[[73,74],[12,13]]);self.assertEqual(x['steps'][0]['after'],p.PARTIAL);self.assertEqual(x['steps'][1]['after'],p.TARGET);self.assertFalse(x['intermediateStartupAllowed']);self.assertFalse(x['oldStartAfterAnySqlClaim']);self.assertEqual((x['prepointCount'],x['postpointCount'],x['outageCount']),(1,1,1));self.assertEqual({k:v for s in x['steps'] for k,v in s['approvals'].items()},p.APPROVALS)
 def test_closed(self):
  with self.assertRaises(p.Refused):p.reviewed_grouped_proof({})
 def test_actual_baseline_result_pin_and_closed_scope(self):
  raw=p.canon(p.BASELINE_RESULT);self.assertEqual(len(raw),952);proof=p.baseline_fixture_receipt(raw);self.assertTrue(proof['result']['fixtureOnly']);self.assertFalse(proof['finalProductAccepted']);self.assertFalse(proof['productionAdmission']);self.assertNotEqual(proof['result']['oldPairSHA256'],proof['result']['targetPairSHA256']);self.assertIsNone(p.GROUPED_ACTUAL_REVIEW_SHA256)
  with self.assertRaises(p.Refused):p.baseline_fixture_receipt(raw.replace(b'240000',b'240001'))
if __name__=='__main__':unittest.main()
