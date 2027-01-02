#!/usr/bin/env python3
"""Synthetic workspace local-only recovery, exercising actual dir-fd publication."""
from contextlib import contextmanager, redirect_stdout
from datetime import datetime, timezone
import importlib.util
import hashlib
import re
import subprocess
import io
import os
from pathlib import Path
import tempfile
import types
import unittest
from unittest.mock import patch

spec=importlib.util.spec_from_file_location('workspace',Path(__file__).with_name('workspace-local-backup.py'))
w=importlib.util.module_from_spec(spec);spec.loader.exec_module(w)
E=w.common.BackupError
KEY=bytes(range(1,33))
ID='a'*43
ENV={'PHARA_WORKSPACE_BACKUP_PROJECT':'phara-workspace-backup','PGHOST':'postgres','PGPORT':'5432','PGDATABASE':'phara','PGUSER':'phara','PGPASSWORD':'synthetic'}


@contextmanager
def age(args,stdin=None,stdout=None):
    if '--encrypt' in args:
        class Pipe(io.BytesIO):
            def close(self):
                if not self.closed:stdout.write(self.getvalue())
                super().close()
        yield types.SimpleNamespace(stdin=Pipe(),wait=lambda:0)
    else:
        assert args[args.index('--identity')+1]=='-'
        with open(args[-1],'rb') as raw:yield types.SimpleNamespace(stdout=raw,wait=lambda:0)


def dump(path):
    path.write_bytes(b'synthetic database')
    return {'schema':64,'postgresMajor':17,'capturedAt':datetime.now(timezone.utc).isoformat()},[{'id':ID,'size':3}]


class TestWorkspace(unittest.TestCase):
    def setUp(self):
        tmp=tempfile.TemporaryDirectory();self.addCleanup(tmp.cleanup);root=Path(tmp.name)
        self.store=root/'store';self.store.mkdir(mode=0o700)
        self.scratch=root/'scratch';self.scratch.mkdir()
        self.data=root/'data';self.data.mkdir();(self.data/'attachments').mkdir()
        (self.data/'attachments'/ID).write_bytes(b'xyz')
        self.target=root/'restore-data';self.target.mkdir()
        self.recipients=root/'recipients';self.recipients.write_text('fixture')
        for obj,name,value in [(w,'ROOT',self.store),(w,'DATA',self.data),(w,'RECIPIENTS',self.recipients),
                               (w.shared,'LOCAL_FLOOR',0)]:
            p=patch.object(obj,name,value);p.start();self.addCleanup(p.stop)
        for obj,name,value in [(w.shared,'local_mount_valid',True),(w.shared,'scratch_dir',self.scratch)]:
            p=patch.object(obj,name,return_value=value);p.start();self.addCleanup(p.stop)

    def publish(self):
        with w.shared.LocalStore(write=True,root=self.store) as store,patch.object(w.shared,'query',return_value='64') as query,patch.object(w.common,'dump_snapshot',dump),patch.object(w.common,'process',age),redirect_stdout(io.StringIO()):
            w.create(store,KEY)
            query.assert_called_once_with('SELECT max(version) FROM phara_schema_migrations')
            point=next(iter(store.points()))
            self.assertEqual(w.marker(store,point,KEY)['schema'],64)
            with self.assertRaises(E):w.create(store,KEY)
            return point

    def test_create_status_restore_and_isolation(self):
        point=self.publish()
        def query(sql):
            if sql==w.shared.EMPTY:return 't'
            if sql=='SHOW server_version_num':return '170012'
            if sql.startswith('SELECT max(version)'):return '64'
            if 'to_regclass' in sql:return 't'
            if 'SELECT id' in sql:return ID+' 3'
            raise AssertionError(sql)
        with w.shared.LocalStore(root=self.store) as store,patch.object(w.shared,'query',query),redirect_stdout(io.StringIO()):
            w.status(store,KEY)
            with patch.object(w.shared,'query',return_value='65'),self.assertRaises(E):w.status(store,KEY)
        with w.shared.LocalStore(restore=True,root=self.store) as store,patch.object(w,'DATA',self.target),patch.object(w.shared,'query',query),patch.object(w.common,'process',age),patch.object(w.subprocess,'run') as command,redirect_stdout(io.StringIO()):
            w.restore(store,point,KEY)
            self.assertEqual((self.target/'attachments'/ID).read_bytes(),b'xyz')
            self.assertEqual(len(command.call_args_list),3)
            self.assertEqual(command.call_args_list[1].args[0][0],'pg_restore')
            self.assertIn('--single-transaction',command.call_args_list[1].args[0])
            self.assertEqual(command.call_args.args[0][0],'psql')
            self.assertIn('--single-transaction',command.call_args.args[0])
            self.assertNotIn(b'REVOKE EXECUTE',command.call_args.kwargs['input'])
            with self.assertRaises(E):w.restore(store,point,KEY)

    def test_acl_failure_never_prints_restore_success(self):
        point=self.publish(); output=io.StringIO()
        def query(sql):
            if sql==w.shared.EMPTY:return 't'
            if sql=='SHOW server_version_num':return '170012'
            raise AssertionError(sql)
        failed=subprocess.CalledProcessError(1,['psql'])
        with w.shared.LocalStore(restore=True,root=self.store) as store,patch.object(w,'DATA',self.target),patch.object(w.shared,'query',query),patch.object(w.common,'process',age),patch.object(w.subprocess,'run',side_effect=[None,None,failed]) as command,redirect_stdout(output),self.assertRaises(subprocess.CalledProcessError):
            w.restore(store,point,KEY)
        self.assertEqual(len(command.call_args_list),3)
        self.assertEqual(output.getvalue(),'')
        self.assertEqual((self.target/'attachments'/ID).read_bytes(),b'xyz') # isolated failed target only
    def test_bad_key_ciphertext_never_restored(self):
        point=self.publish()
        with w.shared.LocalStore(root=self.store) as store,self.assertRaises(E):w.marker(store,point,b'Z'*32)
        path=self.store/(point+w.common.OBJECT_SUFFIX);raw=path.read_bytes();path.write_bytes(b'X'+raw[1:])
        with w.shared.LocalStore(restore=True,root=self.store) as store,patch.object(w,'DATA',self.target),patch.object(w.shared,'query',side_effect=['t','170012']),patch.object(w.common,'process') as decrypt,self.assertRaises(E):
            w.restore(store,point,KEY)
        decrypt.assert_not_called();self.assertFalse((self.target/'attachments').exists())

    def test_config_and_capacity(self):
        with patch.dict(os.environ,{**ENV,w.KEY_ENV:KEY.hex()},clear=True):
            w.configure('create');self.assertEqual(w.key_from_env(),KEY)
            self.assertNotIn(w.KEY_ENV,os.environ);self.assertIn('read_only=on',os.environ['PGOPTIONS'])
            with self.assertRaises(E):w.configure('restore')
        with patch.dict(os.environ,{**ENV,'PHARA_WORKSPACE_BACKUP_PROJECT':'phara-workspace-restore-abcdef','PGHOST':'restore-postgres'},clear=True):
            w.configure('restore')
            self.assertNotIn('PGOPTIONS',os.environ)
        with w.shared.LocalStore(write=True,root=self.store) as store,patch.object(w.shared,'query',return_value='64'),patch.object(w.common,'dump_snapshot',dump),patch.object(w,'LIMIT',10),patch.object(w.common,'write_archive') as encrypt,self.assertRaises(E):
            w.create(store,KEY)
        encrypt.assert_not_called();self.assertEqual(list(self.store.iterdir()),[])



class TestWorkspaceRestoreACLPolicy(unittest.TestCase):
    def test_exact_m066_body_identity_and_static_revoke(self):
        migration=(Path(__file__).parent.parent/'cmd/phara/migrations/066_account_deactivation_revoke.sql').read_text(encoding='utf-8')
        body=re.search(r'LANGUAGE plpgsql AS \$\$(.*?)\$\$;',migration,re.S).group(1).encode('utf-8')
        self.assertEqual(hashlib.sha256(body).hexdigest(),w.M066_BODY_SHA256)
        self.assertIn(w.M066_BODY_SHA256,w.RESTORE_ACL_M066)
        self.assertEqual(re.findall(r'^REVOKE[^\n]+',w.RESTORE_ACL_M066,re.M),['REVOKE EXECUTE ON FUNCTION public.phara_account_deactivation_revoke() FROM PUBLIC;'])
        self.assertNotRegex(w.RESTORE_ACL_CONTEXT+w.RESTORE_ACL_LEGACY+w.RESTORE_ACL_M066,r'(?im)^\s*(GRANT\b|ALTER DEFAULT PRIVILEGES|ALTER ROLE|CREATE ROLE|DROP\b)')
    def test_reviewed_schema_selection_and_bounded_psql_transaction(self):
        with patch.object(w.subprocess,'run') as command:
            for schema in (49,65,66,67,68,69):
                w.restore_known_acl(schema)
                args=command.call_args.args[0];sql=command.call_args.kwargs['input'].decode()
                self.assertIn('--single-transaction',args);self.assertIn('--dbname=phara',args)
                self.assertIn('--set=workspace_schema='+str(schema),args)
                self.assertIn('SET LOCAL search_path=pg_catalog',sql)
                self.assertEqual('REVOKE EXECUTE' in sql,schema>=66)
                self.assertEqual('rank schema68 function metadata mismatch' in sql,schema in (68,69))
                self.assertTrue(command.call_args.kwargs['check'])
                self.assertEqual(command.call_args.kwargs['stderr'],subprocess.DEVNULL)
            command.reset_mock()
            for schema in (48,70,False,'67',None):
                with self.assertRaises(E):w.restore_known_acl(schema)
            command.assert_not_called()
    def test_unreviewed_restore_rejected_before_target_access(self):
        with patch.object(w,'marker',return_value={'schema':70}),patch.object(w.shared,'query') as query,patch.object(w.common,'process') as process,self.assertRaises(E):
            w.restore(None,'not-read',KEY)
        query.assert_not_called();process.assert_not_called()
    def test_rank68_exact_policy_and_unknown_schema_refusal(self):
        review=(Path(__file__).parent/'load/workspace-ranked-restore-acl-68-review.sql').read_text(encoding='utf-8')
        self.assertEqual(w.RESTORE_ACL_RANK68.strip(),review.strip())
        self.assertEqual(w.MAX_REVIEWED_RESTORE_SCHEMA,68)
        self.assertEqual(re.findall(r'^REVOKE[^\n]+',w.RESTORE_ACL_RANK68,re.M),[
          'REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_visible(text[]) FROM PUBLIC;',
          'REVOKE EXECUTE ON FUNCTION public.phara_rank_rail_revision() FROM PUBLIC;',
          'REVOKE EXECUTE ON FUNCTION public.phara_rank_tree_sync() FROM PUBLIC;',
          'REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_status() FROM PUBLIC;',
          'REVOKE EXECUTE ON FUNCTION public.phara_rank_kanban_sync() FROM PUBLIC;'])
        self.assertNotRegex(w.RESTORE_ACL_RANK68,r'(?im)^\s*(GRANT\b|ALTER DEFAULT PRIVILEGES|ALTER ROLE|CREATE ROLE|DROP\b)')
    def test_exact_voice69_extension_and_readonly_capture(self):
        review=(Path(__file__).parent/'workspace-voice-m069-review-backup.py').read_text(encoding='utf-8')
        proven=re.search(r'VOICE_M069_RESTORE=r"""(.*?)"""',review,re.S).group(1)
        self.assertEqual(w.VOICE_M069_RESTORE,proven)
        self.assertIn('205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3',w.VOICE_M069_RESTORE)
        self.assertIn("state='revoked' WHERE state IN ('prepared','approved','claimed')",w.VOICE_M069_RESTORE)
        self.assertIn('DELETE FROM public.phara_web_sessions',w.VOICE_M069_RESTORE)
        self.assertNotRegex(w.VOICE_M069_RESTORE,r'(?im)^\s*(GRANT\b|ALTER DEFAULT PRIVILEGES|ALTER ROLE|CREATE ROLE|DROP\b)')
        with patch.object(w.shared,'query',side_effect=[w.VOICE_M069_CATALOG_PIN,'t']) as query:
            w.verify_voice_m069_capture(69)
            self.assertEqual(query.call_count,2)
            self.assertEqual(query.call_args_list[0].args[0],w.VOICE_M069_CATALOG_QUERY)
            self.assertEqual(query.call_args_list[1].args[0],w.VOICE_M069_OWNER_ACL_QUERY)
        with patch.object(w.shared,'query',return_value='wrong') as query,self.assertRaises(E):
            w.verify_voice_m069_capture(69)
        query.assert_called_once()
        with patch.object(w.shared,'query',side_effect=[w.VOICE_M069_CATALOG_PIN,'f']),self.assertRaises(E):
            w.verify_voice_m069_capture(69)
        with patch.object(w.shared,'query') as query:
            w.verify_voice_m069_capture(68)
            with self.assertRaises(E):w.verify_voice_m069_capture(70)
        query.assert_not_called()
    def test_grouped_capture_schema_guard_precedes_dump_and_rechecks_snapshot(self):
        query_sql='SELECT max(version) FROM phara_schema_migrations'
        for schema in ('48','70','76',''):
            with self.subTest(schema=schema),patch.object(w.shared,'query',return_value=schema) as query,patch.object(w.common,'dump_snapshot') as legacy,patch.object(w.common,'process') as target,self.assertRaises(E):
                w.m071_dump_snapshot(Path('unused'))
            query.assert_called_once_with(query_sql)
            legacy.assert_not_called();target.assert_not_called()
        for schema in (65,70,71,72):
            with self.subTest(snapshot=schema),patch.object(w.shared,'query',return_value='64'),patch.object(w.common,'dump_snapshot',return_value=({'schema':schema},[])) as legacy,self.assertRaises(E):
                w.m071_dump_snapshot(Path('unused'))
            legacy.assert_called_once_with(Path('unused'))
        with patch.object(w.shared,'query',return_value='64'),patch.object(w.common,'dump_snapshot',return_value=({'schema':64},[])) as legacy:
            self.assertEqual(w.m071_dump_snapshot(Path('unused')),({'schema':64},[]))
        legacy.assert_called_once_with(Path('unused'))
        # Both registered target paths require the exported snapshot to match
        # the initial ledger observation exactly, before any catalog/dump.
        for initial,captured in (('71',72),('72',71),('72',73),('72',70),('74',73),('73',74),('75',74),('74',75)):
            @contextmanager
            def process(*args,**kwargs):
                yield types.SimpleNamespace(stdin=io.StringIO(),stdout=io.StringIO('{"schema":%d,"snapshot":"fixture"}\n'%captured))
            with self.subTest(initial=initial,captured=captured),patch.object(w.shared,'query',return_value=initial) as query,patch.object(w,'m071_pins'),patch.object(w.common,'process',side_effect=process) as target,patch.object(w.common,'dump_snapshot') as legacy,patch.object(w,'verify_m071_catalog') as old,patch.object(w,'verify_m072_catalog') as new,patch.object(w.subprocess,'run') as command,self.assertRaisesRegex(E,'workspace target changed inside snapshot'):
                w.m071_dump_snapshot(Path('unused'))
            query.assert_called_once_with(query_sql);target.assert_called_once();legacy.assert_not_called();old.assert_not_called();new.assert_not_called();command.assert_not_called()

    def test_grouped_exact_capture_catalog_and_acl(self):
        pins=w.m071_pins()
        self.assertEqual(pins,{'schema':71,'voice':w.VOICE_M069_CATALOG_PIN,
            'presence':'86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675',
            'board':'41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01'})
        expected=['t',pins['voice'],pins['presence'],pins['board'],'t','t','t','t']
        with patch.object(w,'m071_query',side_effect=expected) as query:
            w.verify_voice_m069_capture(71)
        self.assertEqual(query.call_count,8)
        self.assertIn("current_database()='phara'",query.call_args_list[0].args[0])
        self.assertEqual([call.args[0] for call in query.call_args_list[1:]],
            [w.VOICE_M069_CATALOG_QUERY,w.M071_PRESENCE_CATALOG,w.M071_BOARD_CATALOG,w.M071_RANK_ACL,w.M071_VOICE_ACL,w.M071_PRESENCE_ACL,w.M071_BOARD_ACL])
        for index in range(len(expected)):
            bad=expected.copy();bad[index]='wrong'
            with self.subTest(index=index),patch.object(w,'m071_query',side_effect=bad) as query,self.assertRaises(E):
                w.verify_voice_m069_capture(71)
            self.assertEqual(query.call_count,index+1)

    def test_m074_exact_capture_and_restore_contract(self):
        pins=w.m071_pins()
        expected=[w.M073_PIN,pins['voice'],pins['board'],'t','t','t','t','t']
        for index in range(len(expected)):
            bad=expected.copy();bad[index]='wrong'
            with patch.object(w,'m071_query',side_effect=bad),self.assertRaises(E):
                w.verify_m074_catalog()
        with patch.object(w,'m071_query',side_effect=expected) as query:
            w.verify_m074_catalog()
            self.assertEqual(query.call_count,8)
        with patch.object(w,'verify_m074_catalog') as verify,patch.object(w.subprocess,'run') as command:
            w.restore_known_acl(74)
            self.assertEqual(verify.call_args_list[0].kwargs,{'acl':False})
            self.assertEqual(verify.call_args_list[1].kwargs,{})
            args=command.call_args.args[0];sql=command.call_args.kwargs['input'].decode()
            self.assertIn('--set=workspace_schema=74',args)
            self.assertIn('generate_series(1,74)',sql)
            self.assertIn('retired_at=GREATEST',sql)
        with patch.object(w,'verify_m074_catalog',side_effect=E('catalog mismatch')),patch.object(w.subprocess,'run') as command,self.assertRaises(E):
            w.restore_known_acl(74)
        command.assert_not_called()
        for name,value in [('owner-catalog74.query',w.M074_CATALOG),('historical-target74-acl.query',w.M074_RANK_ACL),('voice-target74-acl.query',w.M074_VOICE_ACL),('board-target74-acl.query',w.M074_BOARD_ACL),('auth-settings74.query',w.M074_PASSWORD_POLICY)]:
            self.assertEqual((Path(__file__).resolve().parents[1]/'internal/schema74/sql'/name).read_text(encoding='utf-8'),value)

    def test_m075_capture_and_restore_require_reviewed_calendar_catalog(self):
        pins=w.m071_pins();pin='c'*64
        with patch.object(w,'M075_CALENDAR_PIN',''),patch.object(w,'m071_query',return_value='') as query,self.assertRaises(E):
            w.verify_m075_catalog()
        query.assert_not_called()
        expected=[pin,'t',w.M073_PIN,pins['voice'],pins['board'],'t','t','t','t','t']
        with patch.object(w,'M075_CALENDAR_PIN',pin):
            for index in range(len(expected)):
                bad=expected.copy();bad[index]='wrong'
                with patch.object(w,'m071_query',side_effect=bad),self.assertRaises(E):
                    w.verify_m075_catalog()
            with patch.object(w,'m071_query',side_effect=expected) as query:
                w.verify_m075_catalog()
            self.assertEqual(query.call_count,len(expected))
        with patch.object(w,'verify_m075_catalog') as verify,patch.object(w.subprocess,'run') as command:
            w.restore_known_acl(75)
        self.assertEqual([call.kwargs for call in verify.call_args_list],[{'acl':False},{}])
        sql=command.call_args.kwargs['input'].decode()
        self.assertIn('--set=workspace_schema=75',command.call_args.args[0])
        self.assertIn('generate_series(1,75)',sql);self.assertNotIn('generate_series(1,74)',sql)
        root=Path(__file__).resolve().parents[1]/'internal/schema75'
        for name,value in [('owner-catalog75.query',w.M075_CATALOG),('historical-target75-acl.query',w.M075_RANK_ACL),('voice-target75-acl.query',w.M075_VOICE_ACL),('board-target75-acl.query',w.M075_BOARD_ACL),('auth-settings75.query',w.M074_PASSWORD_POLICY),('calendar-catalog75.query',w.M075_CALENDAR_CATALOG),('calendar-sequences75.query',w.M075_SEQUENCE_CATALOG)]:
            self.assertEqual((root/'sql'/name).read_text(encoding='utf-8').strip(),value.strip())
        self.assertIn('const CatalogPin = "'+w.M075_CALENDAR_PIN+'"',(root/'schema.go').read_text(encoding='utf-8'))
        migration=(root/'sql/075_calendar.sql').read_text(encoding='utf-8')
        created=[line.split()[2].removeprefix('public.') for line in migration.splitlines() if line.startswith('CREATE TABLE ')]
        self.assertEqual(sorted(created),sorted(w.M075_TABLES))

    def test_m075_dump_requires_identity_sequence_and_state(self):
        tables=[f'{i+1}; 1259 {i+1} TABLE public {name} phara' for i,name in enumerate(w.M075_TABLES)]
        data=[f'{i+20}; 0 {i+1} TABLE DATA public {name} phara' for i,name in enumerate(w.M075_TABLES)]
        seq=[f'{i+40}; 1259 {i+40} SEQUENCE public {name} phara' for i,name in enumerate(w.M075_SEQUENCES)]
        state=[f'{i+50}; 0 0 SEQUENCE SET public {name} phara' for i,name in enumerate(w.M075_SEQUENCES)]
        entries=tables+data+seq+state
        with patch.object(w,'verify_m074_dump_inventory'):
            with patch.object(w.subprocess,'check_output',return_value='\n'.join(entries)):
                w.verify_m075_dump_inventory(Path('synthetic'))
            for line in seq+state:
                with patch.object(w.subprocess,'check_output',return_value='\n'.join(x for x in entries if x!=line)),self.assertRaises(E):
                    w.verify_m075_dump_inventory(Path('synthetic'))
                with patch.object(w.subprocess,'check_output',return_value='\n'.join(entries+[line])),self.assertRaises(E):
                    w.verify_m075_dump_inventory(Path('synthetic'))
    def test_grouped_exact_restore_checks_before_and_after_transaction(self):
        with patch.object(w,'verify_m071_catalog') as verify,patch.object(w.subprocess,'run') as command:
            w.restore_known_acl(71)
        self.assertEqual(verify.call_args_list[0].kwargs,{'acl':False})
        self.assertEqual(verify.call_args_list[1].kwargs,{})
        self.assertEqual(verify.call_count,2);command.assert_called_once()
        args=command.call_args.args[0];sql=command.call_args.kwargs['input'].decode()
        self.assertIn('--single-transaction',args);self.assertIn('--dbname=phara',args);self.assertIn('--set=workspace_schema=71',args)
        self.assertTrue(command.call_args.kwargs['check'])
        self.assertIn('REVOKE ALL ON TABLE public.phara_board_references FROM PUBLIC',sql)
        self.assertIn(w.M071_RETIRE,sql)
        with patch.object(w,'verify_m071_catalog',side_effect=E('catalog mismatch')),patch.object(w.subprocess,'run') as command,self.assertRaises(E):
            w.restore_known_acl(71)
        command.assert_not_called()
        with patch.object(w,'verify_m071_catalog',side_effect=[None,E('ACL mismatch')]),patch.object(w.subprocess,'run') as command,self.assertRaises(E):
            w.restore_known_acl(71)
        command.assert_called_once()

    def test_failed_acl_reapply_never_returns_success(self):
        with patch.object(w.subprocess,'run',side_effect=subprocess.CalledProcessError(1,['psql'])) as command,self.assertRaises(subprocess.CalledProcessError):
            w.restore_known_acl(67)
        command.assert_called_once()
if __name__=='__main__':unittest.main()
