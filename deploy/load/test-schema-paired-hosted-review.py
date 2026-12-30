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
        self.assertEqual(module.failure_code(ValueError('opaque credential')),'python-value-error')
        self.assertEqual(module.failure_code(TypeError('opaque credential')),'python-type-error')
        self.assertEqual(module.failure_code(KeyError('opaque credential')),'python-key-error')
        self.assertEqual(module.failure_code(module.Refused('catalog-or-acl-check')),'catalog-or-acl-check')
        self.assertEqual(module.failure_code(module.Refused('raw value with space')),'python-value-error')
    def test_acl_diagnostics_do_not_emit_raw_acl_or_change_equality(self):
        path=pathlib.Path(__file__).with_name('schema-paired-transition-local-review.py')
        spec=importlib.util.spec_from_file_location('paired_acl_diagnostic',path);module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
        source='relation|phara_board_references|private-owner|{opaque-acl-secret}'
        restored='relation|phara_board_references|other-owner|<default>'
        value=module.acl_mismatch_summary(source,restored)
        self.assertIn('relation:phara_board_references=explicit/default',value)
        self.assertNotIn('private-owner',value);self.assertNotIn('opaque-acl-secret',value);self.assertNotIn('other-owner',value)
        self.assertEqual(module.acl_mismatch_summary(source,source),'ACL differing identifiers 0; ')
        lines='\n'.join('relation|phara_test_'+str(i)+'|owner|secret' for i in range(20))
        value=module.acl_mismatch_summary(lines,'');self.assertIn('identifiers 20;',value);self.assertEqual(value.count('relation:'),12)
        self.assertNotIn('secret',value)
        self.assertNotEqual(module.sha(source.encode()),module.sha(restored.encode()))
class PairAdapterContracts(unittest.TestCase):
    def test_service_stack_matches_real_receipt_and_no_attribute_shadow(self):
        path=pathlib.Path(__file__).with_name('schema-paired-transition-local-review.py')
        spec=importlib.util.spec_from_file_location('paired_adapter_contract',path);module=importlib.util.module_from_spec(spec);sys.modules[spec.name]=module;spec.loader.exec_module(module)
        receipt_path=path.parents[1]/'schema-backup-receipt.py'
        spec=importlib.util.spec_from_file_location('paired_actual_receipt',receipt_path);receipt=importlib.util.module_from_spec(spec);sys.modules[spec.name]=receipt;spec.loader.exec_module(receipt)
        with tempfile.TemporaryDirectory() as td:
            root=pathlib.Path(td).resolve();entries={}
            for name in ('backup.py','messenger-backup.py','workspace-local-backup.py'):
                (root/name).write_bytes(name.encode());entries[name]={'path':name,'sha256':module.sha(name.encode())}
            fixture=module.Fixture(root,root,root,{})
            self.assertTrue(callable(fixture.helper_mounts));self.assertEqual(fixture.helpers,[])
            self.assertFalse(set(vars(fixture)) & {name for name in dir(type(fixture)) if callable(getattr(type(fixture),name))})
            with patch.object(module,'source',side_effect=lambda r,e:(r/e['path']).read_bytes()):
                for kind in module.KINDS:
                    mounts,stack=fixture.helper_mounts(root,entries,kind)
                    self.assertEqual(stack,receipt.stack_digest(kind,root))
                    for n in entries:self.assertTrue(any('target=/opt/phara/'+n+',readonly' in item for item in mounts))
                point='20261230T000000Z-0123456789ab';fixture.d=MagicMock(return_value=SimpleNamespace(stdout=point.encode()+b'\n'))
                fixture.phase='old-capture-workspace';resources={'scratch':'scratch','data':'data','cipher':'cipher','recipients':'recipients'}
                db={'kind':'workspace','id':'synthetic','net':'internal','db':'phara','role':'phara'}
                self.assertEqual(fixture.backup(db,resources,root,entries,'create'),point)
                self.assertEqual(fixture.phase,'old-capture-workspace')
if __name__=='__main__':unittest.main()
