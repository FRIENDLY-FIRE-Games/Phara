#!/usr/bin/env python3
"""Synthetic workspace local-only recovery, exercising actual dir-fd publication."""
from contextlib import contextmanager, redirect_stdout
from datetime import datetime, timezone
import importlib.util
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
            self.assertIn('--single-transaction',command.call_args.args[0])
            with self.assertRaises(E):w.restore(store,point,KEY)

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


if __name__=='__main__':unittest.main()
