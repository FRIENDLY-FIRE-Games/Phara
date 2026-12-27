#!/usr/bin/env python3
"""Synthetic archives and fake Docker API only; no Docker daemon or network."""
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import tarfile
import tempfile
import types
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location('image_identity', Path(__file__).with_name('verify-deploy-images.py'))
m = importlib.util.module_from_spec(spec); spec.loader.exec_module(m)
COMMIT = 'a' * 40


def encoded(value):
    return json.dumps(value, separators=(',', ':')).encode()


def archive(path, kind, style='oci', change=None, extra=()):
    diff = 'sha256:' + 'b'*64
    config = {'os':'linux','architecture':'amd64','config':{'User':'10001:10001','Labels':{m.REVISION:COMMIT}},
              'rootfs':{'type':'layers','diff_ids':[diff]}}
    if change:
        change(config)
    raw = encoded(config); sha = hashlib.sha256(raw).hexdigest()
    name = 'blobs/sha256/'+sha if style == 'oci' else sha+'.json'
    layer = 'blobs/sha256/'+'c'*64 if style == 'oci' else 'layer/layer.tar'
    manifest = [{'RepoTags':[m.REPOS[kind]+':'+COMMIT],'Config':name,'Layers':[layer]}]
    with tarfile.open(path,'w:gz') as f:
        # Both manifest-after-config and legacy shape are exercised.
        for entry, content in ((name,raw),(layer,b'synthetic layer payload'),('manifest.json',encoded(manifest)),*extra):
            info=tarfile.TarInfo(entry);info.size=len(content);f.addfile(info,io.BytesIO(content))
    return m.archive_hash(path)[0]


class FakeDocker:
    def __init__(self, records):
        self.records=records;self.images={};self.calls=[];self.fail_list=False;self.wrong_after_load=False
    def __call__(self,args,**kwargs):
        self.calls.append(args)
        op=args[2]
        if op=='inspect':
            tag=args[-1]
            return types.SimpleNamespace(returncode=0,stdout=encoded(self.images[tag])) if tag in self.images else types.SimpleNamespace(returncode=1,stdout=b'')
        if op=='ls':
            return types.SimpleNamespace(returncode=1 if self.fail_list else 0,stdout=b'')
        if op=='load':
            kind=next(k for k,v in m.ARCHIVES.items() if Path(args[-1]).name==v)
            row=self.records[kind];self.images[row['tag']]=dict(row['identity'])
            if self.wrong_after_load:self.images[row['tag']]['revision']='wrong'
            return types.SimpleNamespace(returncode=0,stdout=b'')
        raise AssertionError('unexpected command')
    def loads(self):return [a for a in self.calls if a[2]=='load']


class ImageTests(unittest.TestCase):
    def setUp(self):
        root=tempfile.TemporaryDirectory();self.addCleanup(root.cleanup);self.stage=Path(root.name)
        self.app=archive(self.stage/m.ARCHIVES['app'],'app','oci')
        self.backup=archive(self.stage/m.ARCHIVES['backup'],'backup','legacy')
    def derive(self):
        m.derive(self.stage,COMMIT,self.app,self.backup,'123','1','456','d'*64)
        return m.verified_receipt(self.stage,COMMIT)
    def test_exact_pair_reused_without_load(self):
        records=self.derive();docker=FakeDocker(records);docker.images={v['tag']:v['identity'] for v in records.values()}
        m.ensure(self.stage,COMMIT,docker);self.assertEqual(docker.loads(),[])
        self.assertEqual(len([a for a in docker.calls if a[2]=='inspect']),4)
    def test_only_missing_verified_after_load(self):
        records=self.derive();docker=FakeDocker(records);docker.images[records['app']['tag']]=records['app']['identity']
        m.ensure(self.stage,COMMIT,docker);self.assertEqual(len(docker.loads()),1)
        self.assertEqual(Path(docker.loads()[0][-1]).name,m.ARCHIVES['backup'])
    def test_mismatch_refuses_entire_pair_before_load(self):
        records=self.derive()
        for key,bad in [('id','sha256:'+'f'*64),('diffIds',['sha256:'+'e'*64]),('revision','b'*40),('user','root')]:
            docker=FakeDocker(records);row=records['backup'];docker.images[row['tag']]={**row['identity'],key:bad}
            with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
            self.assertEqual(docker.loads(),[])
    def test_unknown_daemon_error_not_absence(self):
        records=self.derive();docker=FakeDocker(records);docker.fail_list=True
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
        self.assertEqual(docker.loads(),[])
    def test_post_load_mismatch_refused(self):
        records=self.derive();docker=FakeDocker(records);docker.wrong_after_load=True
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
    def test_archive_or_receipt_tampering_before_docker(self):
        records=self.derive();docker=FakeDocker(records)
        path=self.stage/m.ARCHIVES['app'];raw=path.read_bytes();path.write_bytes(raw[:-1]+bytes([raw[-1]^1]))
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
        self.assertFalse(docker.calls);path.write_bytes(raw)
        receipt=self.stage/m.RECEIPT;value=json.loads(receipt.read_bytes());value['sourceSha']='b'*40;receipt.write_bytes(encoded(value))
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
        self.assertFalse(docker.calls)
    def test_bad_config_platform_user_label_diff_and_duplicate_path(self):
        cases=[lambda c:c.update(os='windows'),lambda c:c['config'].update(User='root'),
               lambda c:c['config']['Labels'].update({m.REVISION:'b'*40}),lambda c:c['rootfs'].update(diff_ids=[])]
        path=self.stage/m.ARCHIVES['app']
        for fn in cases:
            digest=archive(path,'app',change=fn)
            with self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,digest)
        for extra in ((('manifest.json',b'[]'),),(('../escape',b'x'),),):
            digest=archive(path,'app',extra=extra)
            with self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,digest)
    def test_mismatched_config_name_and_link_rejected(self):
        path=self.stage/m.ARCHIVES['app']
        config=encoded({'os':'linux','architecture':'amd64','config':{'User':'10001:10001','Labels':{m.REVISION:COMMIT}},'rootfs':{'type':'layers','diff_ids':['sha256:'+'b'*64]}})
        false='blobs/sha256/'+'f'*64;layer='layer.tar'
        manifest=encoded([{'RepoTags':['phara:'+COMMIT],'Config':false,'Layers':[layer]}])
        with tarfile.open(path,'w:gz') as f:
            for name,data in ((false,config),(layer,b'x'),('manifest.json',manifest)):
                info=tarfile.TarInfo(name);info.size=len(data);f.addfile(info,io.BytesIO(data))
        with self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,m.archive_hash(path)[0])
        with tarfile.open(path,'w:gz') as f:
            link=tarfile.TarInfo('bad');link.type=tarfile.SYMTYPE;link.linkname='/etc/passwd';f.addfile(link)
        with self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,m.archive_hash(path)[0])

    def test_bounded_stream_and_digest(self):
        path=self.stage/m.ARCHIVES['app']
        with self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,'f'*64)
        with patch.object(m,'MAX_TAR_BYTES',10),self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,self.app)
        with patch.object(m,'MAX_MEMBERS',1),self.assertRaises(m.Invalid):m.derive_image(path,'app',COMMIT,self.app)


if __name__=='__main__':unittest.main()
