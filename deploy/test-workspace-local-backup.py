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
        with w.shared.LocalStore(write=True,root=self.store) as store,patch.object(w.common,'dump_snapshot',dump),patch.object(w.common,'process',age),redirect_stdout(io.StringIO()):
            w.create(store,KEY)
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
        with w.shared.LocalStore(write=True,root=self.store) as store,patch.object(w.common,'dump_snapshot',dump),patch.object(w,'LIMIT',10),patch.object(w.common,'write_archive') as encrypt,self.assertRaises(E):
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
    def test_failed_acl_reapply_never_returns_success(self):
        with patch.object(w.subprocess,'run',side_effect=subprocess.CalledProcessError(1,['psql'])) as command,self.assertRaises(subprocess.CalledProcessError):
            w.restore_known_acl(67)
        command.assert_called_once()
if __name__=='__main__':unittest.main()
