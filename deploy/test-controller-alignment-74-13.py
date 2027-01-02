"""Source-only exact 74/13 controller alignment; no host or Docker access."""
import hashlib,json,pathlib,subprocess,sys,unittest

ROOT=pathlib.Path(__file__).resolve().parents[1]
MANIFEST=ROOT/'deploy/schema-guards/verified-74-13-controller-promotion.json'
OLD_GATE=ROOT/'deploy/schema-guards/historical-72-11-release-schema-gate.py'
MANIFEST_SHA='6f3c6443d35f0ae456e1b8644ad130c129c6d04fc5a33635f7d86470ae939f62'
FILES={'deploy/messenger-vps.sh','deploy/presence-private-managed-transition.py','deploy/release-schema-gate.py','deploy/voice-regular-managed-executor.py'}

def sha(raw):return hashlib.sha256(raw).hexdigest()
class ExactPromotedController(unittest.TestCase):
    def test_exact_manifest_and_canonical_target_sources(self):
        raw=MANIFEST.read_bytes();self.assertEqual(sha(raw),MANIFEST_SHA)
        plan=json.loads(raw);self.assertEqual(plan['oldSchema'],{'workspace':72,'messenger':11});self.assertEqual(plan['targetSchema'],{'workspace':74,'messenger':13});self.assertEqual(set(plan['files']),FILES)
        for name,entry in plan['files'].items():
            with self.subTest(name=name):
                self.assertEqual(set(entry),{'old','source','target'});self.assertEqual(entry['source'],'deploy/schema-guards/paired-74-13-promoted-controller/'+pathlib.Path(name).name);self.assertNotEqual(entry['old'],entry['target']);self.assertEqual(sha((ROOT/name).read_bytes()),entry['target'])
        self.assertEqual(sha(OLD_GATE.read_bytes()),plan['files']['deploy/release-schema-gate.py']['old'])
    def test_actual_fixed_gate_commands_and_historical_pin(self):
        gate=ROOT/'deploy/release-schema-gate.py'
        def read(path,op):return subprocess.check_output([sys.executable,'-B','-I',str(path),op],text=True).strip()
        self.assertEqual(json.loads(read(gate,'pin')),{'workspace':74,'messenger':13});self.assertEqual(read(gate,'workspace-label'),'M074');self.assertEqual(read(gate,'messenger-label'),'M013')
        for kind,n in (('workspace',74),('messenger',13)):
            query=read(gate,kind+'-sql');self.assertIn(f'generate_series(1,{n})',query);self.assertIn('array_agg(version ORDER BY version)',query);self.assertIn('current_user=',query);self.assertIn('session_user=',query)
        self.assertEqual(json.loads(read(OLD_GATE,'pin')),{'workspace':72,'messenger':11})
        self.assertNotEqual(subprocess.run([sys.executable,'-B','-I',str(gate),'future'],capture_output=True).returncode,0)

if __name__=='__main__':unittest.main()
