#!/usr/bin/env python3
"""Pure synthetic messenger backup contract; no actual age, PostgreSQL, S3 or Docker."""
from contextlib import contextmanager, redirect_stdout
from datetime import datetime, timedelta, timezone
import importlib.util
import io
import json
import os
import stat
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

    def test_authenticated_future_schema_is_refused_before_any_restore_io(self):
        point='20261226T120000Z-0123456789ab';store=Store()
        base={'format':m.FORMAT,'service':m.SERVICE,'serverScope':SCOPE,'point':point,
              'postgresMajor':17,'size':16,'sha256':'a'*64}
        for schema in (7,8,9,10,11,12,13):
            record={**base,'schema':schema};record['authTag']=m.marker_tag(record,KEY)
            store.objects[store.uri(point,m.common.MARKER_SUFFIX)]=m.common.json_bytes(record)
            with patch.dict(os.environ,{m.STORAGE_BACKEND_ENV:'local'},clear=True):self.assertEqual(m.marker_record(store,point,SCOPE,KEY),record)
            if schema in (10,11,12,13):
                with patch.dict(os.environ,{m.STORAGE_BACKEND_ENV:'s3'},clear=True),self.assertRaises(E):m.marker_record(store,point,SCOPE,KEY)
            value={**info(), 'schema':schema}
            if schema>=8:value['counts'].update({t:0 for t in m.ATTACHMENT_COUNTS})
            if schema>=9:value['counts'].update({t:0 for t in m.IMAGE_COUNTS})
            if schema>=11:value['counts'].update({t:0 for t in m.M011_DURABLE})
            if schema>=12:value['counts'].update({t:0 for t in m.M012_DURABLE})
            if schema==13:value['counts'].update({t:0 for t in m.M013_DURABLE})
            self.assertEqual(m.metadata(value,SCOPE),value)
            self.assertTrue(m.meta_expression(schema))
        for schema in (6,14,999,True):
            record={**base,'schema':schema};record['authTag']=m.marker_tag(record,KEY)
            store.objects[store.uri(point,m.common.MARKER_SUFFIX)]=m.common.json_bytes(record)
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query') as query,patch.object(m.subprocess,'run') as command,patch.object(m.common,'process') as child,self.assertRaises(E):
                m.restore(store,SCOPE,point,KEY)
            query.assert_not_called();command.assert_not_called();child.assert_not_called()
            self.assertEqual(store.downloads,0)
            with self.assertRaises(E):m.meta_expression(schema)
            with self.assertRaises(E):m.metadata({**info(),'schema':schema},SCOPE)
    def test_m011_exact_catalogue_inventory_and_retirement(self):
        root=Path(__file__).parent.parent/'internal'/'schema11'/'sql'
        self.assertEqual(m.M011_CATALOG,(root/'messenger-catalog11.query').read_text(encoding='utf-8'))
        self.assertEqual(m.M011_ACL,(root/'messenger-acl11.query').read_text(encoding='utf-8'))
        self.assertEqual(m.M010_CATALOG11,m.M010_CATALOG.replace('generate_series(1,10)','generate_series(1,11)'))
        self.assertEqual(m.M010_RETIRE11,m.M010_RETIRE.replace('generate_series(1,10)','generate_series(1,11)'))
        self.assertEqual(m.M010_RETIRE11,(root/'messenger-quiet-retire11.query').read_text(encoding='utf-8'))
        rows={**info(),'schema':11};rows['counts'].update({t:0 for t in m.ATTACHMENT_COUNTS+m.IMAGE_COUNTS+m.M011_DURABLE})
        self.assertEqual(m.metadata(rows,SCOPE),rows)
        for name in m.M011_DURABLE:
            self.assertIn(name,m.meta_expression(11));self.assertNotIn(name,m.meta_expression(10))
            bad={**rows,'counts':{k:v for k,v in rows['counts'].items() if k!=name}}
            with self.assertRaises(E):m.metadata(bad,SCOPE)
        items=m.M010_DURABLE+m.M011_DURABLE
        toc=''.join(f'{i*2+1}; 1259 42 TABLE public {name} phara_messenger\n{i*2+2}; 0 42 TABLE DATA public {name} phara_messenger\n' for i,name in enumerate(items))
        with patch.object(m.subprocess,'check_output',return_value=toc):m.verify_m011_dump_inventory(Path('synthetic'))
        for name in items:
            missing='\n'.join(line for line in toc.splitlines() if f'TABLE DATA public {name} ' not in line)+'\n'
            with patch.object(m.subprocess,'check_output',return_value=missing),self.assertRaises(E):m.verify_m011_dump_inventory(Path('synthetic'))
        with patch.dict(os.environ,{m.STORAGE_BACKEND_ENV:'local'},clear=True),patch.object(m,'m010_query',side_effect=['t',m.M011_PIN,'t',m.M010_PIN]) as query:
            m.verify_m011_catalog(SCOPE);self.assertEqual(query.call_count,4)
        for bad in (['t','0'*64,'t',m.M010_PIN],['t',m.M011_PIN,'f',m.M010_PIN],['t',m.M011_PIN,'t','0'*64]):
            with patch.dict(os.environ,{m.STORAGE_BACKEND_ENV:'local'},clear=True),patch.object(m,'m010_query',side_effect=bad),self.assertRaises(E):m.verify_m011_catalog(SCOPE)
        with patch.object(m,'verify_m011_catalog') as catalog,patch.object(m,'verify_m011_explicit_acl') as explicit,patch.object(m.subprocess,'run') as command:
            m.restore_m011(SCOPE);self.assertEqual(catalog.call_count,2);explicit.assert_called_once_with();self.assertEqual(command.call_args.kwargs['input'],(m.M010_RETIRE11+m.M011_RESTORE_ACL).encode('utf-8'))
            self.assertIn('--single-transaction',command.call_args.args[0]);self.assertTrue(command.call_args.kwargs['check'])
    def test_m011_acl_representation_repair_is_exact_and_fail_closed(self):
        sql=m.M011_RESTORE_ACL;target='public.messenger_channel_personal_preferences,public.messenger_channel_info_metadata'
        self.assertIn('LOCK TABLE '+target+' IN ACCESS EXCLUSIVE MODE;',sql)
        self.assertEqual(sql.count('REVOKE ALL ON '+target+' FROM PUBLIC;'),1)
        self.assertLess(sql.index('LOCK TABLE'),sql.index(m.M011_EFFECTIVE_ACL_PREDICATE));self.assertLess(sql.index(m.M011_EFFECTIVE_ACL_PREDICATE),sql.index('REVOKE ALL ON'));self.assertLess(sql.index('REVOKE ALL ON'),sql.index(m.M011_EXPLICIT_ACL_PREDICATE))
        self.assertIn('c.relacl IS NOT NULL',m.M011_EXPLICIT_ACL_PREDICATE)
        for predicate in (m.M011_EFFECTIVE_ACL_PREDICATE,m.M011_EXPLICIT_ACL_PREDICATE):
            self.assertIn('count(*)=2',predicate);self.assertIn('a.grantee<>c.relowner OR a.grantor<>c.relowner',predicate);self.assertIn("n.nspname='public'",predicate)
        self.assertNotIn('GRANT ',sql);self.assertNotIn('ALTER ',sql)
        with patch.object(m,'verify_m011_catalog',side_effect=E('effective foreign ACL refused')),patch.object(m,'verify_m011_explicit_acl') as explicit,patch.object(m.subprocess,'run') as command,self.assertRaises(E):
            m.restore_m011(SCOPE)
        explicit.assert_not_called();command.assert_not_called()
        for output in ('f','', 'unexpected'):
            with patch.object(m,'m010_query',return_value=output),self.assertRaises(E):m.verify_m011_explicit_acl('00000001-00000001-1')
        with patch.object(m,'m010_query',return_value='t') as query:
            m.verify_m011_explicit_acl('00000001-00000001-1');query.assert_called_once_with(m.M011_EXPLICIT_ACL,'00000001-00000001-1')
        events=[]
        with patch.object(m,'verify_m011_catalog',side_effect=lambda scope:events.append('effective')),patch.object(m,'verify_m011_explicit_acl',side_effect=lambda:events.append('explicit')),patch.object(m.subprocess,'run',side_effect=lambda *a,**kw:events.append('transaction')):
            m.restore_m011(SCOPE)
        self.assertEqual(events,['effective','transaction','effective','explicit'])
        self.assertNotIn('messenger_channel_info_metadata',m.M010_RETIRE)

    def test_m013_exact_catalogue_inventory_and_retirement(self):
        root=Path(__file__).parent.parent/'internal'/'schema13'/'sql'
        self.assertEqual(m.M013_CATALOG,(root/'messenger-catalog13.query').read_text(encoding='utf-8'))
        self.assertEqual(m.M013_ACL,(root/'messenger-acl13.query').read_text(encoding='utf-8'))
        self.assertEqual(m.M010_CATALOG13,(root/'messenger-quiet-catalog13.query').read_text(encoding='utf-8'))
        self.assertEqual(m.M013_RETIRE,m.M012_RETIRE.replace('generate_series(1,12)','generate_series(1,13)'))
        name=m.M013_DURABLE[0]
        self.assertIn(name,m.meta_expression(13));self.assertNotIn(name,m.meta_expression(12))
        row={**info(),'schema':13};row['counts'].update({t:0 for t in m.ATTACHMENT_COUNTS+m.IMAGE_COUNTS+m.M011_DURABLE+m.M012_DURABLE})
        with self.assertRaises(E):m.metadata(row,SCOPE)
        row['counts'][name]=3;self.assertEqual(m.metadata(row,SCOPE),row)
        toc=f'1; 1259 42 TABLE public {name} phara_messenger\n2; 0 42 TABLE DATA public {name} phara_messenger\n'
        with patch.object(m,'verify_m012_dump_inventory') as prior,patch.object(m.subprocess,'check_output',return_value=toc):
            m.verify_m013_dump_inventory(Path('synthetic'));prior.assert_called_once()
        for bad in (toc*2,toc.splitlines()[0]+'\n',toc.splitlines()[1]+'\n',''):
            with patch.object(m,'verify_m012_dump_inventory'),patch.object(m.subprocess,'check_output',return_value=bad),self.assertRaises(E):m.verify_m013_dump_inventory(Path('synthetic'))
        both=m.M012_PIN+'|'+m.M013_PIN
        with patch.dict(os.environ,{m.STORAGE_BACKEND_ENV:'local'},clear=True),patch.object(m,'m010_query',side_effect=['t',both,'t',m.M010_PIN]) as query:
            m.verify_m013_catalog(SCOPE);self.assertEqual(query.call_count,4)
        for bad in (['f'],['t','0'*64],['t',both,'f'],['t',both,'t','0'*64]):
            with patch.dict(os.environ,{m.STORAGE_BACKEND_ENV:'local'},clear=True),patch.object(m,'m010_query',side_effect=bad),self.assertRaises(E):m.verify_m013_catalog(SCOPE)
        with patch.object(m,'verify_m012_explicit_acl') as prior,patch.object(m,'m010_query',return_value='t') as query:
            m.verify_m013_explicit_acl('synthetic');prior.assert_called_once_with('synthetic');query.assert_called_once_with(m.M013_EXPLICIT_ACL,'synthetic')
        events=[]
        with patch.object(m,'verify_m013_catalog',side_effect=lambda scope:events.append('effective')),patch.object(m,'verify_m013_explicit_acl',side_effect=lambda:events.append('explicit')),patch.object(m.subprocess,'run',side_effect=lambda *a,**kw:events.append('transaction')) as command:
            m.restore_m013(SCOPE);self.assertIn('--single-transaction',command.call_args.args[0]);self.assertIn(m.M013_RETIRE.encode(),command.call_args.kwargs['input'])
        self.assertEqual(events,['effective','transaction','effective','explicit'])
        self.assertIn('LOCK TABLE public.'+name,m.M013_RESTORE_ACL)
        for prohibited in ('INSERT INTO','DELETE FROM','UPDATE public.','ALTER TABLE','GRANT '):self.assertNotIn(prohibited,m.M013_RESTORE_ACL)
        with patch.object(m,'verify_m013_catalog',side_effect=E('mismatch')),patch.object(m.subprocess,'run') as command,self.assertRaises(E):m.restore_m013(SCOPE)
        command.assert_not_called()

    def test_unknown_snapshot_does_not_prepare_or_rotate_old_points(self):
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only');store=object.__new__(m.LocalStore)
            with patch.object(m.LocalStore,'prepare') as prepare,patch.object(m,'dump_snapshot',side_effect=E('unknown schema')),self.assertRaises(E):m.create(store,SCOPE,recipients,KEY)
            prepare.assert_not_called()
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

    def test_schema8_attachment_inventory_and_legacy_schema7(self):
        data=info();self.assertEqual(m.metadata(data,SCOPE),data)
        self.assertNotIn('messenger_message_attachments',m.meta_expression(7))
        data8={**data,'schema':8,'counts':{**data['counts'],'messenger_message_attachments':2,'messenger_attachment_bytes':123}}
        self.assertEqual(m.metadata(data8,SCOPE),data8)
        self.assertIn('messenger_attachment_bytes',m.meta_expression(8))
        with self.assertRaises(E):m.metadata({**data,'schema':8},SCOPE)
        with self.assertRaises(E):m.metadata({**data8,'counts':{**data8['counts'],'messenger_attachment_bytes':(32<<20)+1}},SCOPE)
        with self.assertRaises(E):m.metadata({**data8,'counts':{**data8['counts'],'messenger_message_attachments':513}},SCOPE)
        with self.assertRaises(E):m.metadata({**data8,'schema':7},SCOPE)
        data9={**data8,'schema':9,'counts':{**data8['counts'],'messenger_attachment_images':1,'messenger_attachment_image_bytes':100}}
        self.assertEqual(m.metadata(data9,SCOPE),data9)
        self.assertIn("presentation='image'",m.meta_expression(9))
        self.assertNotIn('presentation',m.meta_expression(8))
        with self.assertRaises(E):m.metadata({**data9,'counts':{**data9['counts'],'messenger_attachment_images':3}},SCOPE)
        with self.assertRaises(E):m.metadata({**data9,'counts':{**data9['counts'],'messenger_attachment_image_bytes':124}},SCOPE)
        with self.assertRaises(E):m.metadata({**data8,'schema':9},SCOPE)

    def test_schema8_authenticated_archive_restore_inventory(self):
        self._authenticated_attachment_archive_restore(8)
        self._authenticated_attachment_archive_restore(9)

    def _authenticated_attachment_archive_restore(self, schema):
        data={**info(),'schema':schema,'counts':{**info()['counts'],'messenger_message_attachments':8,'messenger_attachment_bytes':32<<20}}
        if schema==9:data['counts'].update(messenger_attachment_images=1,messenger_attachment_image_bytes=4<<20)
        def dump(path,scope):path.write_bytes(b'fake maximum attachment inventory');return data.copy()
        with tempfile.TemporaryDirectory() as name:
            recipients=Path(name)/'recipients';recipients.write_text('fixture only');store=Store()
            with patch.object(m,'dump_snapshot',dump),patch.object(m.common,'process',fake_age),redirect_stdout(io.StringIO()):m.create(store,SCOPE,recipients,KEY)
            point=next(iter(store.points()));self.assertEqual(m.marker_record(store,point,SCOPE,KEY)['schema'],schema)
            @contextmanager
            def fake_decrypt(args,stdout=None,stderr=None):yield types.SimpleNamespace(stdout=io.BytesIO(Path(args[-1]).read_bytes()),wait=lambda:0)
            def fake_query(sql):
                if sql==m.EMPTY:return 't'
                if sql=='SHOW server_version_num':return '170012'
                self.assertIn('messenger_attachment_bytes',sql);self.assertEqual('messenger_attachment_image_bytes' in sql,schema==9);return json.dumps(data)
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query',side_effect=fake_query),patch.object(m.common,'process',fake_decrypt),patch.object(m.subprocess,'run') as command,redirect_stdout(io.StringIO()):
                m.restore(store,SCOPE,point,KEY);self.assertEqual(command.call_count,2)
            corrupt={**data,'counts':{**data['counts'],**({'messenger_attachment_image_bytes':(4<<20)-1} if schema==9 else {'messenger_attachment_bytes':(32<<20)-1})}}
            def mismatch(sql):
                if sql==m.EMPTY:return 't'
                if sql=='SHOW server_version_num':return '170012'
                return json.dumps(corrupt)
            with patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query',side_effect=mismatch),patch.object(m.common,'process',fake_decrypt),patch.object(m.subprocess,'run'),self.assertRaises(E):m.restore(store,SCOPE,point,KEY)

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



    def test_explicit_local_backend_and_mount_policy(self):
        local={k:v for k,v in FIXTURE.items() if k!='PHARA_BACKUP_PREFIX'}
        local[m.STORAGE_BACKEND_ENV]='local'
        with patch.dict(os.environ,local,clear=True):self.assertEqual(m.configuration(),SCOPE)
        for extra in ({m.STORAGE_BACKEND_ENV:'unknown'},{'PHARA_BACKUP_PREFIX':'fixture/messenger'},{'AWS_ACCESS_KEY_ID':'fixture'}):
            with patch.dict(os.environ,{**local,**extra},clear=True),self.assertRaises(E):m.configuration()
        with patch.dict(os.environ,FIXTURE,clear=True):self.assertEqual(m.storage_backend(),'s3')
        with patch.dict(os.environ,{**FIXTURE,m.STORAGE_BACKEND_ENV:'s3'},clear=True):self.assertEqual(m.configuration(),SCOPE)
        mount=f'88 12 8:1 /opt/phara/.messenger-backups {m.LOCAL_ROOT} rw - ext4 /dev/fixture rw'
        self.assertTrue(m.local_mount_valid(mount,write=True))
        self.assertFalse(m.local_mount_valid(mount,restore=True))
        ro=mount.replace(' rw -',' ro -')
        self.assertTrue(m.local_mount_valid(ro,restore=True))
        self.assertFalse(m.local_mount_valid(ro,write=True))
        for bad in (mount.replace('ext4','tmpfs'),mount.replace('ext4','overlay'),mount.replace(str(m.LOCAL_ROOT),'/other'),mount+'\n'+mount):
            self.assertFalse(m.local_mount_valid(bad))


@unittest.skipUnless(sys.platform.startswith('linux'),'Linux directory-fd/no-follow/flock contract')
class LocalStoreTest(unittest.TestCase):
    def setUp(self):
        tmp=tempfile.TemporaryDirectory();self.addCleanup(tmp.cleanup);self.root=Path(tmp.name)/'persistent';self.root.mkdir(mode=0o700)
        self.work=Path(tmp.name)/'scratch';self.work.mkdir()
        for name,value in [('LOCAL_ROOT',self.root),('LOCAL_FLOOR',0),('local_mount_valid',True),('scratch_dir',self.work)]:
            mock=patch.object(m,name,return_value=value) if name in ('local_mount_valid','scratch_dir') else patch.object(m,name,value)
            mock.start();self.addCleanup(mock.stop)

    def upload(self,store,point,data=b'fixture encrypted bytes',marker=True):
        path=self.work/'data';path.write_bytes(data);uri=store.uri(point,m.common.OBJECT_SUFFIX);store.upload(path,uri)
        if marker:
            record={'format':m.FORMAT,'service':m.SERVICE,'serverScope':SCOPE,'point':point,'schema':7,'postgresMajor':17,
                    'size':len(data),'sha256':m.hashlib.sha256(data).hexdigest()}
            record['authTag']=m.marker_tag(record,KEY);path.write_bytes(m.common.json_bytes(record));store.upload(path,store.uri(point,m.common.MARKER_SUFFIX))
        return uri

    def test_atomic_no_replace_private_file_and_lock(self):
        point='20261226T120000Z-0123456789ab'
        with m.LocalStore(write=True) as store:
            uri=self.upload(store,point);self.assertEqual(stat.S_IMODE((self.root/uri).stat().st_mode),0o600)
            self.assertEqual(list(store.points()),[point]);self.assertEqual((self.root/uri).read_bytes(),b'fixture encrypted bytes')
            with self.assertRaises((BlockingIOError,OSError)):m.LocalStore()
            with self.assertRaises(FileExistsError):self.upload(store,point,b'new bytes')
            self.assertEqual((self.root/uri).read_bytes(),b'fixture encrypted bytes')
            self.assertFalse(any(m.LOCAL_TEMP.fullmatch(n.name) for n in self.root.iterdir()))
            with self.assertRaises(E):store.download('../secret').__enter__()
            with self.assertRaises(E):store.uri('../escape',m.common.OBJECT_SUFFIX)
        with m.LocalStore() as store:
            with self.assertRaises(E):self.upload(store,'20261226T120001Z-0123456789ab')

    def test_retention_orphan_and_crash_staging_cleanup(self):
        with m.LocalStore(write=True) as store:
            points=[]
            for i in range(9):
                point=f'20261226T1200{i:02d}Z-0123456789ab';points.append(point)
                store.prepare(SCOPE,KEY);self.upload(store,point);store.rotate(SCOPE,KEY,point)
            self.assertEqual(list(store.points()),list(reversed(points[-m.LOCAL_KEEP:])))
            self.assertEqual(len(list(self.root.iterdir())),m.LOCAL_KEEP*2)
            orphan='20261226T120010Z-0123456789ab';uri=self.upload(store,orphan,marker=False)
            temp=self.root/('.pending-'+'a'*24);os.link(self.root/uri,temp)
            self.assertEqual((self.root/uri).stat().st_nlink,2)
            store.prepare(SCOPE,KEY)
            self.assertFalse((self.root/uri).exists());self.assertFalse(temp.exists())
            self.assertEqual(len(store.points()),m.LOCAL_KEEP)

    def test_reject_links_modes_missing_ciphertext_and_corruption(self):
        point='20261226T120000Z-0123456789ab'
        with m.LocalStore(write=True) as store:
            uri=self.upload(store,point);record=m.marker_record(store,point,SCOPE,KEY)
            file=self.root/uri;file.chmod(0o644)
            with self.assertRaises(E):store.points()
            file.chmod(0o600);file.write_bytes(b'X'+file.read_bytes()[1:])
            with self.assertRaises(E):store.verify_ciphertext(point,record)
            link=self.work/'linked';os.link(file,link)
            with self.assertRaises(E):store.points()
            link.unlink();file.unlink()
            outside=self.work/'outside';outside.write_bytes(b'unchanged');outside.chmod(0o600)
            file.symlink_to(outside)
            with self.assertRaises(E):store.points()
            with self.assertRaises(OSError):store.download(uri).__enter__()
            file.unlink()
            with self.assertRaises(E):store.points()
            self.assertEqual(outside.read_bytes(),b'unchanged')
            marker=self.root/store.uri(point,m.common.MARKER_SUFFIX);marker.unlink()
            unexpected=self.root/'unexpected';unexpected.write_bytes(b'x')
            with self.assertRaises(E):store.prepare(SCOPE,KEY)

    def test_disk_reserve_and_authenticated_rotation(self):
        with m.LocalStore(write=True) as store:
            point='20261226T120000Z-0123456789ab';uri=self.upload(store,point)
            with patch.object(m.os,'fstatvfs',return_value=types.SimpleNamespace(f_bavail=0,f_frsize=4096)),self.assertRaises(E):
                store.prepare(SCOPE,KEY)
            self.assertTrue((self.root/uri).is_file())
            marker=self.root/store.uri(point,m.common.MARKER_SUFFIX);record=json.loads(marker.read_bytes());record['authTag']='0'*64;marker.write_bytes(m.common.json_bytes(record))
            with self.assertRaises(E):store.prepare(SCOPE,KEY)
            self.assertTrue((self.root/uri).is_file());self.assertTrue(marker.is_file())

    def test_actual_local_files_restore_entrypoint(self):
        recipients=self.work/'recipients';recipients.write_text('fixture only')
        with m.LocalStore(write=True) as store,patch.object(m,'dump_snapshot',fake_dump),patch.object(m.common,'process',fake_age),redirect_stdout(io.StringIO()):
            m.create(store,SCOPE,recipients,KEY);point=next(iter(store.points()))
        # Pure synthetic bytes and SQL command mocks: no real PostgreSQL or age.
        @contextmanager
        def fake_decrypt(args,stdout=None,stderr=None):
            yield types.SimpleNamespace(stdout=io.BytesIO(Path(args[-1]).read_bytes()),wait=lambda:0)
        def fake_query(sql):
            if sql==m.EMPTY:return 't'
            if sql=='SHOW server_version_num':return '170012'
            return json.dumps(info())
        with m.LocalStore(restore=True) as store,patch.dict(os.environ,{'PHARA_MESSENGER_RESTORE_PROJECT':'phara-messenger-restore-abcdef'},clear=True),patch.object(m,'query',side_effect=fake_query),patch.object(m.common,'process',fake_decrypt),patch.object(m.subprocess,'run') as command,redirect_stdout(io.StringIO()):
            m.status(store,SCOPE,KEY);m.restore(store,SCOPE,point,KEY)
            self.assertEqual(command.call_count,2);self.assertIn('--single-transaction',command.call_args_list[1].args[0])
            self.assertEqual(len(store.points()),1)



    def test_interrupted_rotation_preserves_only_healthy_older_point(self):
        points=[f'20261226T1200{i:02d}Z-0123456789ab' for i in range(m.LOCAL_KEEP+1)]
        with m.LocalStore(write=True) as store:
            for point in points:self.upload(store,point)
            # Crash after committing the next marker, before retention. Older
            # point remains the sole healthy one; newer ciphertext is corrupted.
            for point in points[1:]:
                path=self.root/store.uri(point,m.common.OBJECT_SUFFIX)
                path.write_bytes(b'X'+path.read_bytes()[1:])
            with self.assertRaises(E):store.prepare(SCOPE,KEY)
            self.assertEqual(list(store.points()),list(reversed(points)))
            store.verify_ciphertext(points[0],m.marker_record(store,points[0],SCOPE,KEY))
            # Low disk also cannot replace a committed object, create staging
            # output or remove the only authenticated healthy copy.
            with patch.object(m.os,'fstatvfs',return_value=types.SimpleNamespace(f_bavail=0,f_frsize=4096)),self.assertRaises(E):
                self.upload(store,points[0],data=b'other bytes')
            self.assertEqual(len(store.points()),m.LOCAL_KEEP+1)
            self.assertFalse(any(m.LOCAL_TEMP.fullmatch(n.name) for n in self.root.iterdir()))
            store.verify_ciphertext(points[0],m.marker_record(store,points[0],SCOPE,KEY))

if __name__=='__main__':unittest.main()
