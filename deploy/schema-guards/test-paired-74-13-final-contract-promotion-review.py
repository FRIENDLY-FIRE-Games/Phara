import importlib.util,pathlib,subprocess,sys,unittest,json,hashlib
HERE=pathlib.Path(__file__).parent;ROOT=HERE.parents[1];TARGET='c5d693a358b6bb33d6e3a6de71f78bc106147a8c91c770c4a1755544d0770505';sha=lambda b:hashlib.sha256(b).hexdigest()
def load(name,file):
 s=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(s);sys.modules[name]=m;s.loader.exec_module(m);return m
contract=load('contract74','paired-74-13-maintenance-review.py');promotion=load('promotion74','paired-74-13-controller-promotion-review.py')
def blob(n):return subprocess.check_output(['git','-c','safe.directory='+ROOT.as_posix(),'-C',str(ROOT),'show',TARGET+':'+n])
class Review(unittest.TestCase):
 def test_actual_final_manifest_git_bytes(self):
  raw=(HERE/'paired-74-13-maintenance-review.json').read_bytes();self.assertEqual(sha(raw),contract.SOURCE_SHA);m=json.loads(raw);self.assertEqual(m['targetSchema'],{'workspace':74,'messenger':13});self.assertEqual([(x['kind'],x['version']) for x in m['steps']],[('workspace',73),('workspace',74),('messenger',12),('messenger',13)])
  for n,pin in m['files'].items():self.assertEqual(sha(blob(n)),pin,n)
  for group in ('oldChecks','intermediateMessengerChecks','targetChecks'):
   proof={n:m['checks'][n] for n in m[group]};contract.checks_match(m,group,proof);bad=dict(proof);bad[next(iter(bad))]='wrong';self.assertRaises(contract.Refused,contract.checks_match,m,group,bad)
 def test_exact_promotion_projected_sources(self):
  stage=ROOT/'unused-synthetic-stage';r=json.loads((HERE/'paired-74-13-controller-promotion-review.json').read_bytes());
  def read(p):
   n=p.relative_to(stage).as_posix();return (ROOT/n).read_bytes() if n.startswith('deploy/schema-guards/') else blob(n)
  self.assertEqual(promotion.load_candidate(stage,read),r);old={n:x['old'] for n,x in r['files'].items()};projected=promotion.projected_sources(old,r);self.assertEqual(projected,{n:x['target'] for n,x in r['files'].items()});self.assertRaises(promotion.Refused,promotion.projected_sources,{**old,'deploy/release-schema-gate.py':'a'*64},r)
if __name__=='__main__':unittest.main()
