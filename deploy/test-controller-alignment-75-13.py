"""Source-only exact 75/13 controller alignment; no host or Docker access."""
import hashlib,json,pathlib,subprocess,sys,unittest

ROOT=pathlib.Path(__file__).resolve().parents[1]
MANIFEST=ROOT/'deploy/schema-guards/calendar-75-13-controller-successor/manifest.json'
OLD_GATE=ROOT/'deploy/schema-guards/historical-72-11-release-schema-gate.py'
MANIFEST_SHA='fb98936df2f92eecc4ae31e99670c2b4abfe5fece72d95eb999083917c73dac8'
DISCUSSION=ROOT/'deploy/schema-guards/discussion-controller-successor/manifest.json'
DISCUSSION_SHA='a81a78f4c28703790733dd6cc29c909fb83a989c1d72531fdfc64ec8440c6490'
FILES={'deploy/messenger-vps.sh','deploy/presence-private-managed-transition.py','deploy/release-schema-gate.py','deploy/voice-regular-managed-executor.py'}

def sha(raw):return hashlib.sha256(raw).hexdigest()
class ExactPromotedController(unittest.TestCase):
    def test_exact_manifest_and_canonical_target_sources(self):
        raw=MANIFEST.read_bytes();self.assertEqual(sha(raw),MANIFEST_SHA)
        plan=json.loads(raw);self.assertEqual(plan['oldSchema'],{'workspace':74,'messenger':13});self.assertEqual(plan['targetSchema'],{'workspace':75,'messenger':13})
        for name,entry in plan['files'].items():
            with self.subTest(name=name):
                self.assertEqual(sha((ROOT/name).read_bytes()),entry['new']);self.assertEqual(sha((ROOT/entry['source']).read_bytes()),entry['new']);self.assertEqual(plan['newSourceMap'][name],entry['new']);self.assertEqual(plan['oldSourceMap'][name],entry['old']);self.assertNotEqual(entry['old'],entry['new'])
        for name,pin in plan['rawNewSourceMap'].items():self.assertEqual(sha((ROOT/name).read_bytes()),pin)
        self.assertIn('schema75.OwnerVersion',(ROOT/'cmd/phara/migrate_voice_owner_default.go').read_text())

    def test_actual_fixed_gate_commands_and_historical_pin(self):
        gate=ROOT/'deploy/release-schema-gate.py'
        def read(path,op):return subprocess.check_output([sys.executable,'-B','-I',str(path),op],text=True).strip()
        self.assertEqual(json.loads(read(gate,'pin')),{'workspace':75,'messenger':13});self.assertEqual(read(gate,'workspace-label'),'M075');self.assertEqual(read(gate,'messenger-label'),'M013')
        for kind,n in (('workspace',75),('messenger',13)):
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
        self.assertLess(deploy.index('Verify exact post-maintenance 75/13 controller sources before SSH'),deploy.index('Verify the exact deployment artifact on a fresh runner'))
        self.assertIn('python3 -B -I deploy/test-controller-alignment-75-13.py',deploy)
        self.assertLess(deploy.index('Verify the exact deployment artifact on a fresh runner'),deploy.index('Deploy over SSH'))
        cleanup=workflow.split('  cleanup-deployment-artifact:',1)[1];self.assertIn('if: ${{ false }}',cleanup)

if __name__=='__main__':unittest.main()
