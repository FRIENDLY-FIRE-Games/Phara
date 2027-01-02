"""Source-only exact 74/13 controller alignment; no host or Docker access."""
import hashlib,json,pathlib,subprocess,sys,unittest

ROOT=pathlib.Path(__file__).resolve().parents[1]
MANIFEST=ROOT/'deploy/schema-guards/verified-74-13-controller-promotion.json'
OLD_GATE=ROOT/'deploy/schema-guards/historical-72-11-release-schema-gate.py'
MANIFEST_SHA='6f3c6443d35f0ae456e1b8644ad130c129c6d04fc5a33635f7d86470ae939f62'
DISCUSSION=ROOT/'deploy/schema-guards/discussion-controller-successor/manifest.json'
DISCUSSION_SHA='a81a78f4c28703790733dd6cc29c909fb83a989c1d72531fdfc64ec8440c6490'
FILES={'deploy/messenger-vps.sh','deploy/presence-private-managed-transition.py','deploy/release-schema-gate.py','deploy/voice-regular-managed-executor.py'}

def sha(raw):return hashlib.sha256(raw).hexdigest()
class ExactPromotedController(unittest.TestCase):
    def test_exact_manifest_and_canonical_target_sources(self):
        raw=MANIFEST.read_bytes();self.assertEqual(sha(raw),MANIFEST_SHA)
        plan=json.loads(raw);self.assertEqual(plan['oldSchema'],{'workspace':72,'messenger':11});self.assertEqual(plan['targetSchema'],{'workspace':74,'messenger':13});self.assertEqual(set(plan['files']),FILES)
        successor_raw=DISCUSSION.read_bytes();self.assertEqual(sha(successor_raw),DISCUSSION_SHA);successor=json.loads(successor_raw);changes=successor['files'];self.assertEqual(set(changes),{'deploy/messenger-vps.sh','deploy/voice-regular-managed-executor.py','deploy/presence-private-managed-adapter.py'});self.assertEqual(successor['schema'],plan['targetSchema'])
        for name,entry in plan['files'].items():
            with self.subTest(name=name):
                self.assertEqual(set(entry),{'old','source','target'});self.assertEqual(entry['source'],'deploy/schema-guards/paired-74-13-promoted-controller/'+pathlib.Path(name).name);self.assertNotEqual(entry['old'],entry['target']);self.assertEqual(changes[name]['old'],entry['target']) if name in changes else self.assertEqual(sha((ROOT/name).read_bytes()),entry['target'])
        for name,change in changes.items():
            self.assertEqual(change['source'],'deploy/schema-guards/discussion-controller-successor/'+pathlib.Path(name).name);self.assertNotEqual(change['old'],change['new']);self.assertEqual(sha((ROOT/name).read_bytes()),change['new']);self.assertEqual(sha((ROOT/change['source']).read_bytes()),change['new'])
        self.assertEqual(sha(OLD_GATE.read_bytes()),plan['files']['deploy/release-schema-gate.py']['old'])
    def test_actual_fixed_gate_commands_and_historical_pin(self):
        gate=ROOT/'deploy/release-schema-gate.py'
        def read(path,op):return subprocess.check_output([sys.executable,'-B','-I',str(path),op],text=True).strip()
        self.assertEqual(json.loads(read(gate,'pin')),{'workspace':74,'messenger':13});self.assertEqual(read(gate,'workspace-label'),'M074');self.assertEqual(read(gate,'messenger-label'),'M013')
        for kind,n in (('workspace',74),('messenger',13)):
            query=read(gate,kind+'-sql');self.assertIn(f'generate_series(1,{n})',query);self.assertIn('array_agg(version ORDER BY version)',query);self.assertIn('current_user=',query);self.assertIn('session_user=',query)
        self.assertEqual(json.loads(read(OLD_GATE,'pin')),{'workspace':72,'messenger':11})
        self.assertNotEqual(subprocess.run([sys.executable,'-B','-I',str(gate),'future'],capture_output=True).returncode,0)

    def test_explicit_same_schema_dispatch_keeps_protection_and_artifacts(self):
        workflow=(ROOT/'.github/workflows/deploy-vps.yml').read_text()
        trigger=workflow.split('permissions:',1)[0]
        self.assertIn('same_schema_release:',trigger);self.assertIn('type: boolean',trigger);self.assertIn('default: false',trigger)
        deploy=workflow.split('  deploy:\n',1)[1].split('  cleanup-deployment-artifact:',1)[0]
        self.assertIn("github.repository == 'FRIENDLY-FIRE-Games/Phara' && github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch' && inputs.same_schema_release == true",deploy)
        self.assertIn('environment: production-deploy',deploy)
        self.assertLess(deploy.index('Verify exact post-maintenance 74/13 controller sources before SSH'),deploy.index('Verify the exact deployment artifact on a fresh runner'))
        self.assertIn('python3 -B -I deploy/test-controller-alignment-74-13.py',deploy)
        self.assertLess(deploy.index('Verify the exact deployment artifact on a fresh runner'),deploy.index('Deploy over SSH'))
        cleanup=workflow.split('  cleanup-deployment-artifact:',1)[1];self.assertIn('if: ${{ false }}',cleanup)

if __name__=='__main__':unittest.main()
