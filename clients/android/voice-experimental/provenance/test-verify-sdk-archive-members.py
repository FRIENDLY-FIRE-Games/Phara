import importlib.util, tempfile, pathlib, hashlib, zipfile, unittest
spec=importlib.util.spec_from_file_location('sdkproof',pathlib.Path(__file__).with_name('verify-sdk-archive-members.py')); module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
class Tests(unittest.TestCase):
    def test_exact_member(self):
        with tempfile.TemporaryDirectory() as d:
            p=pathlib.Path(d)/'archive.zip'; pins={'aapt2':hashlib.sha256(b'fixture').hexdigest()}
            with zipfile.ZipFile(p,'w') as z:z.writestr('android/aapt2',b'fixture')
            self.assertEqual(module.verify_members(p,pins)['aapt2']['size'],7)
            with self.assertRaises(ValueError):module.verify_members(p,{'aapt2':'0'*64})
            with zipfile.ZipFile(p,'a') as z:z.writestr('another/aapt2',b'fixture')
            with self.assertRaises(ValueError):module.verify_members(p,pins)
    def test_wrong_path(self):
        with tempfile.TemporaryDirectory() as d:
            p=pathlib.Path(d)/'archive.zip'
            with zipfile.ZipFile(p,'w') as z:z.writestr('../aapt2',b'fixture')
            with self.assertRaises(ValueError):module.verify_members(p,{'aapt2':hashlib.sha256(b'fixture').hexdigest()})
if __name__=='__main__': unittest.main()
