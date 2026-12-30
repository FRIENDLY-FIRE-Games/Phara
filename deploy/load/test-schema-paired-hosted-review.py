import importlib.util,pathlib,sys,tempfile,unittest
from unittest.mock import patch,MagicMock
from types import SimpleNamespace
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
class HostedBuildOwner(unittest.TestCase):
    def test_exact_host_owner_and_volume_only_init(self):
        path=pathlib.Path(__file__).with_name('schema-paired-transition-hosted-review.py')
        spec=importlib.util.spec_from_file_location('hosted_build_owner',path)
        hosted=importlib.util.module_from_spec(spec);sys.modules[spec.name]=hosted;spec.loader.exec_module(hosted)
        fixture=hosted.Hosted.__new__(hosted.Hosted);fixture.cache=MagicMock();fixture.init_vol=MagicMock()
        p=fixture.cache;p.__truediv__.return_value=p;p.resolve.return_value=p;p.is_dir.return_value=True
        p.lstat.return_value=SimpleNamespace(st_uid=1001,st_gid=1002,st_mode=0o40700)
        with patch.object(hosted.os,'geteuid',return_value=1001,create=True),patch.object(hosted.os,'getegid',return_value=1002,create=True):
            self.assertEqual(fixture.build_user('synthetic-volume'),'1001:1002')
            fixture.init_vol.assert_called_once_with('synthetic-volume','chmod 755 /setup; chown 1001:1002 /setup')
            p.lstat.return_value.st_uid=0
            with self.assertRaises(hosted.local.Refused):fixture.build_user('synthetic-volume')
            fixture.init_vol.assert_called_once()
class RedactedDiagnostics(unittest.TestCase):
    def test_fixed_codes_never_return_raw_output(self):
        path=pathlib.Path(__file__).with_name('schema-paired-transition-local-review.py')
        spec=importlib.util.spec_from_file_location('paired_redaction',path);module=importlib.util.module_from_spec(spec);sys.modules[spec.name]=module;spec.loader.exec_module(module)
        p=SimpleNamespace(returncode=3,stderr=b'ERROR:  42601: opaque synthetic secret fixture',stdout=b'raw row')
        self.assertEqual(module.command_failure(p,'synthetic-sql'),'synthetic-sql-syntax')
        p.stderr=b'ERROR:  arbitrary password and data';self.assertEqual(module.command_failure(p,'synthetic-sql'),'synthetic-sql-failed')
        p.stderr=b'M069 catalog pin mismatch; opaque credential';self.assertEqual(module.command_failure(p,'synthetic-binary'),'synthetic-binary-catalog-pin')
        self.assertEqual(module.failure_code(ValueError('opaque credential')),'exact-fixture-error')
        self.assertEqual(module.failure_code(module.Refused('catalog-or-acl-check')),'catalog-or-acl-check')
        self.assertEqual(module.failure_code(module.Refused('raw value with space')),'exact-fixture-error')
if __name__=='__main__':unittest.main()
