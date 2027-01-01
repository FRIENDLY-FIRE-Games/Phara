import importlib.util,json,os,pathlib,tempfile,unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('legacy',pathlib.Path(__file__).with_name('verify-sdk-legacy-row.py'))
v=importlib.util.module_from_spec(spec);spec.loader.exec_module(v)
class Tests(unittest.TestCase):
    def test_exact_signed_coverage(self):
        manifest=v.m.load_manifest();prior=v.c.validated(manifest,v.c.read_pinned())
        v.signed_proofs(manifest,prior)
        with self.assertRaises(ValueError):v.signed_proofs(manifest,{**prior,'verified':False})
    def test_only_exact_selected_row(self):
        manifest=v.m.load_manifest();seen=[]
        def google(row):
            seen.append(row['artifact'])
            return {**row,'officialDirectBytesVerified':True,'publisherSignatureVerified':False}
        def fetch(url,path,*args,**kwargs):
            seen.append(url.rsplit('/',1)[1]);path.write_bytes(b'fixture')
        with tempfile.TemporaryDirectory() as d,patch.dict(os.environ,{'RUNNER_TEMP':d}),patch.object(v.m,'require_compiler_hosted'),patch.object(v.m,'google_proof',google),patch.object(v.m.source,'fetch',fetch):
            root=pathlib.Path(d)
            for name,(category,index) in v.ROWS.items():
                target=root/(name+'.json');v.proof(manifest,name,target)
                self.assertEqual(json.loads(target.read_text())['evidence']['artifact'],manifest[category][index]['artifact'])
            self.assertEqual(seen,[manifest[category][index]['artifact'] for category,index in v.ROWS.values()])
            with self.assertRaises(ValueError):v.proof(manifest,'unknown',root/'wrong.json')
if __name__=='__main__':unittest.main()
