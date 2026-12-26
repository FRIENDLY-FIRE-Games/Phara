#!/usr/bin/env python3
"""Pure synthetic messenger backup contract; no actual age, PostgreSQL, S3 or Docker."""
from contextlib import contextmanager, redirect_stdout
from datetime import datetime, timedelta, timezone
import importlib.util
import io
import json
import os
from pathlib import Path
import sys
import tarfile
import tempfile
import types
import unittest
from unittest.mock import patch

# The shared Linux production module imports fcntl. This unused shim only lets
# its pure archive/marker helpers be imported in the local Windows unit test.
if os.name=='nt':sys.modules.setdefault('fcntl',types.ModuleType('fcntl'))
spec=importlib.util.spec_from_file_location('messenger_backup',Path(__file__).with_name('messenger-backup.py'))
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
E=m.common.BackupError
SCOPE='00000000-0000-4000-8000-000000000001'
OTHER='00000000-0000-4000-8000-000000000002'
# Fixed synthetic key only, never production credentials.
KEY=bytes(range(1,33))
OTHER_KEY=bytes(range(33,65))
FIXTURE={'PHARA_PLATFORM_SCOPE':SCOPE,'PGHOST':'messenger-postgres','PGDATABASE':'messenger','PGUSER':'phara_messenger','PHARA_BACKUP_PREFIX':'fixture/messenger'}


def info(scope=SCOPE):
    return {'serverScope':scope,'schema':7,'postgresMajor':17,'capturedAt':datetime.now(timezone.utc).isoformat(),'counts':{t:i for i,t in enumerate(m.TABLES)}}


class Store:
    def __init__(self,corrupt=False):self.objects={};self.corrupt=corrupt;self.downloads=0
    def uri(self,point,suffix):return point+suffix
    def upload(self,path,uri):self.objects[uri]=Path(path).read_bytes()
    @contextmanager
    def download(self,uri):
        self.downloads+=1;raw=self.objects[uri]
        if self.corrupt and uri.endswith(m.common.OBJECT_SUFFIX):raw=raw+b'bad'
        yield io.BytesIO(raw)
    def marker(self,point,size=None):
        row=json.loads(self.objects[self.uri(point,m.common.MARKER_SUFFIX)])
        if size is not None:m.require(size==row['size'],'size mismatch')
        return row
    def points(self):return {p[:-len(m.common.MARKER_SUFFIX)]:json.loads(data)['size'] for p,data in self.objects.items() if p.endswith(m.common.MARKER_SUFFIX)}


def fake_dump(path,scope):path.write_bytes(b'fake PostgreSQL dump bytes');return info(scope)


@contextmanager
def fake_age(args,stdin=None,stdout=None,stderr=None):
    # Pass through test bytes; this deliberately does not pretend to test age.
    class Pipe(io.BytesIO):
        def close(self):
            if not self.closed:stdout.write(self.getvalue())
            super().close()
    yield types.SimpleNamespace(stdin=Pipe(),wait=lambda:0)


class BackupTest(unittest.TestCase):
    def setUp(self):
        # Pure tests exercise archive/marker mechanics in an ordinary disposable
        # fixture, not the Linux container mount preflight or real plaintext.
        scratch=tempfile.TemporaryDirectory();self.addCleanup(scratch.cleanup)
        mocked=patch.object(m,'scratch_dir',return_value=Path(scratch.name));mocked.start();self.addCleanup(mocked.stop)

    def test_exact_key_and_non_swappable_mount_contract(self):
        with patch.dict(os.environ,{m.AUTH_KEY_ENV:KEY.hex()},clear=True):
            self.assertEqual(m.auth_key(),KEY);self.assertNotIn(m.AUTH_KEY_ENV,os.environ)
        for raw in ('','0'*64,'aa'*31,'zz'*32,'AA'*32,'aa'*33):
            with patch.dict(os.environ,{m.AUTH_KEY_ENV:raw},clear=True),self.assertRaises(E):m.auth_key()
        good=f'16 1 0:2 / {m.SCRATCH} rw,nosuid,nodev,noexec - tmpfs tmpfs rw,size=262144k,noswap'
        self.assertTrue(m.scratch_mount_valid(good))
        for bad in (good.replace(',noswap',''),good.replace('tmpfs tmpfs','overlay overlay'),good.replace(',noexec',''),good.replace(str(m.SCRATCH),'/tmp'),good+'\n'+good):
            self.assertFalse(m.scratch_mount_valid(bad))

    def test_ready_record_authenticates_all_fields_before_restore(self):
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only');store=Store()
            with patch.object(m,'dump_snapshot',fake_dump),patch.object(m.common,'process',fake_age),redirect_stdout(io.StringIO()):m.create(store,SCOPE,recipients,KEY)
            point=next(iter(store.points()));uri=store.uri(point,m.common.MARKER_SUFFIX);original=json.loads(store.objects[uri])
            self.assertEqual(m.marker_record(store,point,SCOPE,KEY),original)
            with self.assertRaises(E):m.marker_record(store,point,SCOPE,OTHER_KEY)
            changes={'point':'20261226T120000Z-0123456789ab','size':original['size']+1,'sha256':'f'*64,'serverScope':OTHER,'schema':8,'postgresMajor':18,'format':1,'service':'workspace','authTag':'f'*64,'extra':'unexpected'}
            for field,value in changes.items():
                forged={**original,field:value};store.objects[uri]=m.common.json_bytes(forged)
                with self.assertRaises(E):m.marker_record(store,point,SCOPE,KEY)
            unsigned=dict(original);unsigned.pop('authTag');store.objects[uri]=m.common.json_bytes(unsigned)
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query') as query,patch.object(m.subprocess,'run') as command,self.assertRaises(E):
                m.restore(store,SCOPE,point,KEY)
            query.assert_not_called();command.assert_not_called()

    def test_scratch_failure_never_creates_dump_or_marker(self):
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only');store=Store()
            with patch.object(m,'scratch_dir',side_effect=E('scratch failed')),patch.object(m,'dump_snapshot') as dump,self.assertRaises(E):
                m.create(store,SCOPE,recipients,KEY)
            dump.assert_not_called();self.assertEqual(store.objects,{})
            with patch.object(m,'dump_snapshot',fake_dump),patch.object(m.shutil,'disk_usage',return_value=types.SimpleNamespace(free=0)),patch.object(m.common,'process') as age,self.assertRaises(E):
                m.create(store,SCOPE,recipients,KEY)
            age.assert_not_called();self.assertEqual(store.objects,{})

    def test_scoped_database_and_dedicated_prefix(self):
        with patch.dict(os.environ,{**FIXTURE,'PGHOSTADDR':'elsewhere','PGSERVICE':'bad'},clear=True):
            self.assertEqual(m.configuration(),SCOPE);self.assertNotIn('PGHOSTADDR',os.environ);self.assertNotIn('PGSERVICE',os.environ)
        for key,bad in [('PGHOST','postgres'),('PGDATABASE','phara'),('PGUSER','phara'),('PHARA_BACKUP_PREFIX','fixture'),('PHARA_PLATFORM_SCOPE',OTHER+'x')]:
            with patch.dict(os.environ,{**FIXTURE,key:bad},clear=True),self.assertRaises(E):m.configuration()

    def test_metadata_and_exact_archive(self):
        with tempfile.TemporaryDirectory() as name:
            root=Path(name);dump=root/'source.dump';dump.write_bytes(b'fixture');stage=root/'out';stage.mkdir()
            data=info();data.update(point='20261226T120000Z-0123456789ab')
            stream=io.BytesIO();m.write_tar(stream,dump,data);raw=stream.getvalue()
            marker={'point':data['point'],'size':len(raw)+10,'schema':7,'postgresMajor':17,'serverScope':SCOPE}
            parsed=m.unpack_tar(io.BytesIO(raw),stage,marker,SCOPE);self.assertEqual(parsed['counts'],data['counts']);self.assertEqual((stage/m.common.DATABASE).read_bytes(),b'fixture')
            with self.assertRaises(E):m.metadata(info(OTHER),SCOPE)
            with self.assertRaises(E):m.metadata({**info(),'counts':{'messenger_messages':'1'}},SCOPE)
            for path,type_ in [('../database.dump',tarfile.REGTYPE),('database.dump',tarfile.SYMTYPE),('unexpected',tarfile.REGTYPE)]:
                buffer=io.BytesIO()
                with tarfile.open(fileobj=buffer,mode='w') as archive:
                    entry=tarfile.TarInfo(path);entry.type=type_;entry.size=1;archive.addfile(entry,io.BytesIO(b'x'))
                with self.assertRaises(E):m.unpack_tar(io.BytesIO(buffer.getvalue()),stage,marker,SCOPE)
            # A different authenticated point/identity must not restore the dump.
            other=root/'other';other.mkdir()
            with self.assertRaises(E):m.unpack_tar(io.BytesIO(raw),other,{**marker,'schema':8},SCOPE)

    def test_publish_marker_only_after_encrypted_download_verification(self):
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only')
            with patch.object(m,'dump_snapshot',fake_dump),patch.object(m.common,'process',fake_age),redirect_stdout(io.StringIO()):
                good=Store();m.create(good,SCOPE,recipients,KEY)
                points=good.points();self.assertEqual(len(points),1);point=next(iter(points));record=m.marker_record(good,point,SCOPE,KEY,points[point]);self.assertEqual(record['service'],'messenger');self.assertEqual(record['schema'],7)
                with self.assertRaises(E):m.marker_record(good,point,OTHER,KEY)
                bad=Store(corrupt=True)
                with self.assertRaises(E):m.create(bad,SCOPE,recipients,KEY)
                self.assertEqual(bad.points(),{})

    def test_status_and_restore_guard(self):
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only');store=Store()
            with patch.object(m,'dump_snapshot',fake_dump),patch.object(m.common,'process',fake_age),redirect_stdout(io.StringIO()):m.create(store,SCOPE,recipients,KEY)
            point=next(iter(store.points()))
            meta={'serverScope':SCOPE,'schema':7,'postgresMajor':17}
            with patch.object(m,'query',return_value=json.dumps(meta)),redirect_stdout(io.StringIO()):m.status(store,SCOPE,KEY)
            with patch.object(m,'query',return_value=json.dumps({**meta,'schema':8})),self.assertRaises(E):m.status(store,SCOPE,KEY)
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara'},clear=True),self.assertRaises(E):m.restore(store,SCOPE,point,KEY)
            downloads=store.downloads
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query',return_value='f'),self.assertRaises(E):m.restore(store,SCOPE,point,KEY)
            self.assertEqual(store.downloads,downloads)


    def test_isolated_restore_orders_checksum_manifest_and_atomic_inventory(self):
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only');store=Store()
            with patch.object(m,'dump_snapshot',fake_dump),patch.object(m.common,'process',fake_age),redirect_stdout(io.StringIO()):m.create(store,SCOPE,recipients,KEY)
            point=next(iter(store.points()))
            @contextmanager
            def fake_decrypt(args,stdout=None,stderr=None):
                yield types.SimpleNamespace(stdout=io.BytesIO(Path(args[-1]).read_bytes()),wait=lambda:0)
            def fake_query(sql):
                if sql==m.EMPTY:return 't'
                if sql=='SHOW server_version_num':return '170012'
                return json.dumps(info())
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query',side_effect=fake_query),patch.object(m.common,'process',fake_decrypt),patch.object(m.subprocess,'run') as command,redirect_stdout(io.StringIO()):
                m.restore(store,SCOPE,point,KEY)
                self.assertEqual(command.call_count,2)
                self.assertIn('--list',command.call_args_list[0].args[0]);self.assertIn('--single-transaction',command.call_args_list[1].args[0]);self.assertIn('--dbname=messenger',command.call_args_list[1].args[0])
                store.corrupt=True;command.reset_mock()
                with self.assertRaises(E):m.restore(store,SCOPE,point,KEY)
                command.assert_not_called()
                # A storage-only writer replaces ciphertext with identical size;
                # the authentic marker cannot be updated to match it.
                store.corrupt=False;uri=store.uri(point,m.common.OBJECT_SUFFIX)
                raw=store.objects[uri];store.objects[uri]=bytes([raw[0]^1])+raw[1:]
                with self.assertRaises(E):m.restore(store,SCOPE,point,KEY)
                command.assert_not_called()



if __name__=='__main__':unittest.main()
