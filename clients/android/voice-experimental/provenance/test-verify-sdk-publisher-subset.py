import copy,importlib.util,pathlib,unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('sdkproof',pathlib.Path(__file__).with_name('verify-sdk-publisher-subset.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Tests(unittest.TestCase):
    def test_exact_manifest_and_scope(self):
        x=m.load_manifest();self.assertEqual(len(x['artifacts']),55);self.assertEqual(len(x['directMavenLegacy']),2);self.assertEqual(len(x['directGoogleLegacy']),3)
        self.assertEqual(len(x['keys']),12);self.assertEqual(sum(r['size'] for r in x['artifacts']),117539556)
    def test_fail_closed_scope(self):
        x=m.load_manifest()
        for mutate in (lambda y:y['artifacts'][0].update(hashAlgorithm=2),lambda y:y['artifacts'][0].update(url='https://example.com/a.jar'),lambda y:y['artifacts'][0].update(group='unreviewed'),lambda y:y['keys'][next(iter(y['keys']))].update(primary='0'*40),lambda y:y['directMavenLegacy'][0].update(reason='signature-verified'),lambda y:y['directGoogleLegacy'][0].update(size=999999),lambda y:y['artifacts'].append(y['artifacts'][0]),lambda y:y['directMavenLegacy'][0].update(url='https://repo.maven.apache.org/other.jar')):
            y=copy.deepcopy(x);mutate(y)
            with self.assertRaises(ValueError):m.validate(y)
    def test_local_binary_proof_rejected(self):
        with patch.dict(m.os.environ,{'RUNNER_ENVIRONMENT':'self-hosted'}):
            with self.assertRaises(ValueError):m.proof(m.load_manifest(),pathlib.Path('never-written.json'))
if __name__=='__main__':unittest.main()
