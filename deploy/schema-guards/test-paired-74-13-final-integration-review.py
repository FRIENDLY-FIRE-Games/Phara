import importlib.util,pathlib,subprocess,unittest,ast
HERE=pathlib.Path(__file__).parent;ROOT=HERE.parents[1];p=HERE/'paired-74-13-final-integration-review.py';s=importlib.util.spec_from_file_location('review',p);m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
def read(commit,name):return subprocess.check_output(['git','-c','safe.directory='+ROOT.as_posix(),'-C',str(ROOT),'show',commit+':'+name])
def module(name):
 s=importlib.util.spec_from_file_location(name,HERE/'paired-74-13-promoted-controller'/name);v=importlib.util.module_from_spec(s);s.loader.exec_module(v);return v
class Review(unittest.TestCase):
 def test_exact_git_source_and_closed_manifest(self):
  r=m.load_review(ROOT,read);p=m.exact_phase_plan(r);self.assertEqual(p['transactionGroups'],[['workspace-M073','workspace-M074'],['messenger-M012','messenger-M013']]);self.assertEqual(p['partialSchema'],m.PARTIAL);self.assertFalse(p['productionAdmission']);self.assertEqual(p['rootCapability'],'not-available');self.assertEqual(p['postSQLFailure'],'sticky-no-old-start-no-sql-retry');self.assertLess(p['phaseSequence'].index('actual-old-encrypted-pair-and-independent-restore'),p['phaseSequence'].index('durable-first-sql-claim'));self.assertLess(p['phaseSequence'].index('actual-target-encrypted-pair-and-independent-restore'),p['phaseSequence'].index('exact-controller-and-compose-promotion'));self.assertRaises(m.Refused,m.production_admission)
 def test_promoted_ordinary_gate_strict_74_13(self):
  gate=module('release-schema-gate.py');transition=module('presence-private-managed-transition.py');self.assertEqual(gate.ordinary_pin(),m.TARGET);self.assertTrue(gate.same_schema(m.TARGET,m.TARGET));self.assertTrue(transition.schema_ok(m.TARGET));self.assertIn('generate_series(1,74)',gate.sql('workspace'));self.assertIn('generate_series(1,13)',gate.sql('messenger'))
  for other in (m.OLD,{'workspace':73,'messenger':13},m.PARTIAL,{'workspace':75,'messenger':13}):self.assertFalse(gate.same_schema(other,m.TARGET));self.assertFalse(gate.same_schema(m.TARGET,other));self.assertFalse(transition.schema_ok(other))
  self.assertEqual(gate.enabled_pin({}),{'workspace':69,'messenger':9})
if __name__=='__main__':unittest.main()
