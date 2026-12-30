import importlib.util,pathlib,sys,tempfile,unittest
from unittest.mock import patch
spec=importlib.util.spec_from_file_location('fixture_identity',pathlib.Path(__file__).with_name('schema-paired-hosted-backup-identity.py'))
m=importlib.util.module_from_spec(spec);sys.modules[spec.name]=m;spec.loader.exec_module(m)

class BackupRecipe(unittest.TestCase):
    def test_only_exact_official_base_changed(self):
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td);(root/'deploy').mkdir();p=root/'deploy/backup.Dockerfile'
            raw=b'FROM postgres:17.12\n\nRUN apt-get update\nUSER 10001:10001\n';p.write_bytes(raw)
            with patch.object(m,'git',return_value='a'*40):
                original,pinned=m.recipe_bytes(root)
                self.assertEqual(original,raw)
                self.assertEqual(pinned,raw.replace(b'FROM postgres:17.12\n',b'FROM postgres:17.12@'+m.PG_REF.split('@')[1].encode()+b'\n',1))
                p.write_bytes(raw.replace(b'postgres:17.12',b'postgres:latest'))
                with self.assertRaises(ValueError):m.recipe_bytes(root)
    def test_hosted_guard_rejects_non_hosted(self):
        with patch.dict(m.os.environ,{'GITHUB_ACTIONS':'false','RUNNER_ENVIRONMENT':'local'},clear=True):
            with self.assertRaises(ValueError):m.hosted()
if __name__=='__main__':unittest.main()
