import importlib.util,pathlib,subprocess,unittest
HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('pin',HERE/'paired-73-13-outer-pin-only-review.py');m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Tests(unittest.TestCase):
 def test_exact_reviewed_source_delta(self):
  root=HERE.parents[1].as_posix();raw=subprocess.check_output(['git','-c','safe.directory='+root,'-C',root,'show',m.SOURCE_COMMIT+':'+m.SOURCE_PATH]);p={k:'a'*64 for k in m.KEYS.values()};out=m.pin_only(raw,p);self.assertEqual(len(out)-len(raw),186);self.assertRaises(m.Refused,m.pin_only,raw+b'foreign',p)
 def test_external_proposal_hashes(self):
  a=m.canon({'fixture':1});ap=m.sha(a);x=m.canon({'acceptancePin':ap,'rootTrust':'EXTERNAL_ROOT_BUNDLE_REQUIRED'})+b'\n';sp=m.sha(x);r=m.canon({'acceptanceSHA256':ap,'stageManifestSHA256':sp});p=m.canon({'status':'PROPOSED_ONLY_NOT_ADMITTED','outerAcceptanceSHA256':ap,'outerStageManifestSHA256':sp,'outerRootBundleSHA256':m.sha(r)})+b'\n';self.assertEqual(m.verify_proposal(p,a,x,r,m.sha(p))['outerAcceptanceSHA256'],ap);self.assertRaises(m.Refused,m.verify_proposal,p,a,x,r,'0'*64)
if __name__=='__main__':unittest.main()
