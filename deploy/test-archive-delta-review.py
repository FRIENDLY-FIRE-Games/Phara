#!/usr/bin/env python3
"""Focused synthetic actual protocol/receipt tests. No Docker or network."""
import gzip
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import random
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile
import threading
import unittest
from unittest.mock import patch

spec=importlib.util.spec_from_file_location('archive_delta',Path(__file__).with_name('archive-delta-review.py'))
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
SOURCE='a'*64
ARTIFACT='b'*64


def encoded(v):return json.dumps(v,separators=(',',':')).encode()


def stage_fixture(stage,source=SOURCE):
    rng=random.Random(741)
    shared=rng.randbytes(400000)
    for kind,name in m.NAMES:
        payload=shared+rng.randbytes(120000)
        config={'os':'linux','architecture':'amd64','config':{'User':'10001:10001','Labels':{m.ver.REVISION:source}},'rootfs':{'type':'layers','diff_ids':['sha256:'+hashlib.sha256(payload).hexdigest()]}}
        raw=encoded(config);config_name=hashlib.sha256(raw).hexdigest()+'.json'
        manifest=[{'RepoTags':[m.ver.REPOS[kind]+':'+source],'Config':config_name,'Layers':['layer/layer.tar']}]
        with (stage/name).open('xb') as f,gzip.GzipFile(fileobj=f,mode='wb',mtime=0) as zipped,tarfile.open(fileobj=zipped,mode='w|') as t:
            for n,data in ((config_name,raw),('layer/layer.tar',payload),('manifest.json',encoded(manifest))):
                info=tarfile.TarInfo(n);info.size=len(data);info.mtime=0;t.addfile(info,io.BytesIO(data))
    values={kind:m.ver.archive_hash(stage/name)[0] for kind,name in m.NAMES}
    m.ver.derive(stage,source,values['app'],values['backup'],'123','1','456',ARTIFACT)
    return m.sha((stage/m.ver.RECEIPT).read_bytes())


def protocol(sender,receiver):
    # Two local anonymous pipes, no TCP/listener or network.
    a_r,a_w=os.pipe();b_r,b_w=os.pipe();results={};errors={}
    def run(name,fn,read_fd,write_fd):
        try:
            with os.fdopen(read_fd,'rb',buffering=0) as reader,os.fdopen(write_fd,'wb',buffering=0) as writer:
                results[name]=fn(reader,writer)
        except BaseException as exc:errors[name]=exc
    threads=[threading.Thread(target=run,args=('sender',sender,b_r,a_w),daemon=True),threading.Thread(target=run,args=('receiver',receiver,a_r,b_w),daemon=True)]
    for t in threads:t.start()
    for t in threads:t.join(20)
    if any(t.is_alive() for t in threads):raise AssertionError('local protocol stalled')
    return results,errors


class ProtocolTests(unittest.TestCase):
    def setUp(self):
        base=Path(__file__).resolve().parents[1]/'.build';base.mkdir(exist_ok=True)
        self.temp=tempfile.TemporaryDirectory(prefix='archive-delta-test-',dir=base)
        self.root=Path(self.temp.name).resolve();self.assertEqual(self.root.parent,base.resolve());self.addCleanup(self.temp.cleanup)
        self.source=self.root/'source';self.source.mkdir(mode=0o700);self.pin=stage_fixture(self.source)
        self.stage=self.root/'receiver';self.stage.mkdir(mode=0o700);shutil.copyfile(self.source/m.ver.RECEIPT,self.stage/m.ver.RECEIPT)
    def assert_clean(self):
        self.assertEqual({p.name for p in self.stage.iterdir()},{m.ver.RECEIPT})
    def transfer(self,basis=None,sender=None):
        return protocol(sender or (lambda r,w:m.sender(self.source,SOURCE,self.pin,r,w)),lambda r,w:m.receiver(self.stage,SOURCE,self.pin,r,w,basis))
    def assert_exact(self):
        self.assertEqual(m.ver.verified_receipt(self.source,SOURCE),m.ver.verified_receipt(self.stage,SOURCE))
        for _,name in m.NAMES:self.assertEqual((self.stage/name).read_bytes(),(self.source/name).read_bytes())
    def test_cold_full_transfer(self):
        result,errors=self.transfer();self.assertEqual(errors,{})
        expected=sum((self.source/name).stat().st_size for _,name in m.NAMES)
        self.assertEqual(result,{'sender':expected,'receiver':expected});self.assert_exact()
    def test_warm_exact_verified_basis_zero_payload(self):
        with m.verified_basis_from_stage(self.source,SOURCE,self.pin) as basis:
            result,errors=self.transfer(basis)
        self.assertEqual(errors,{});self.assertEqual(result,{'sender':0,'receiver':0});self.assert_exact()
    def bad_sender(self,mutation,frame=None):
        man=m.make_manifest(self.source,SOURCE,self.pin);mutation(man)
        def send(r,w):
            m.send_json(w,man)
            if frame is None:return
            req=m.recv_json(r);frame(req,w,man)
        return send
    def test_wrong_receipt_and_source_refused(self):
        for field,value in (('receiptSha256','f'*64),('sourceSha','f'*64),('artifact',{'bad':1})):
            with self.subTest(field=field):
                _,errors=self.transfer(sender=self.bad_sender(lambda x:x.__setitem__(field,value)))
                self.assertIsInstance(errors.get('receiver'),m.Invalid);self.assert_clean()
    def test_oversize_or_bad_chunk_refused_before_frames(self):
        for value in (m.MAX_CHUNK+1,0,True):
            with self.subTest(value=value):
                _,errors=self.transfer(sender=self.bad_sender(lambda x:x['archives'][0]['chunks'][0].__setitem__(0,value)))
                self.assertIsInstance(errors.get('receiver'),m.Invalid);self.assert_clean()
    def test_duplicate_out_of_range_missing_indices(self):
        for missing in ([0,0],[1,0],[-1],[3],[True]):
            with self.assertRaises(m.Invalid):m.check_missing({'manifestSha256':'a'*64,'missing':missing},'a'*64,3)
    def test_interrupted_or_bad_frame_refused(self):
        def interrupt(req,w,man):pass
        def wrong_index(req,w,man):m.write_all(w,struct.pack('!II',req['missing'][0]+1,man['archives'][0]['chunks'][0][0]))
        def wrong_digest(req,w,man):
            size=man['archives'][0]['chunks'][0][0];m.write_all(w,struct.pack('!II',0,size));m.write_all(w,b'X'*size)
        for frame in (interrupt,wrong_index,wrong_digest):
            with self.subTest(frame=frame.__name__):
                _,errors=self.transfer(sender=self.bad_sender(lambda _:None,frame));self.assertIsInstance(errors.get('receiver'),m.Invalid);self.assert_clean()
    def test_extra_frame_and_full_outer_hash_mismatch(self):
        for mode in ('extra','trailing','corrupt'):
            corrupt=mode=='corrupt'
            man=m.make_manifest(self.source,SOURCE,self.pin)
            first_name=m.NAMES[0][1];first_size=man['archives'][0]['chunks'][0][0]
            replacement=b'Y'*first_size
            if corrupt:man['archives'][0]['chunks'][0][1]=m.sha(replacement)
            def send(r,w):
                m.send_json(w,man);req=m.recv_json(r);receipt=m.validate_receipt(self.source,SOURCE,self.pin);flat=m.validate_manifest(man,receipt,SOURCE,self.pin)
                for i in req['missing']:
                    _,name,offset,size,_=flat[i]
                    with (self.source/name).open('rb') as f:f.seek(offset);body=f.read(size)
                    if corrupt and i==0:body=replacement
                    m.write_all(w,struct.pack('!II',i,size));m.write_all(w,body)
                m.write_all(w,struct.pack('!II',0 if mode=='extra' else m.END,0))
                if mode=='trailing':m.write_all(w,b'extra')
                w.flush()
            _,errors=self.transfer(sender=send);self.assertIsInstance(errors.get('receiver'),m.Invalid);self.assert_clean()
    def test_cache_mutation_after_index_refuses(self):
        old=self.root/'prior';old.mkdir(mode=0o700)
        for name in (m.ver.RECEIPT,*m.ver.ARCHIVES.values()):shutil.copyfile(self.source/name,old/name)
        with m.verified_basis_from_stage(old,SOURCE,self.pin) as basis:
            original=m.basis_index
            def corrupt(streams,sizes):
                index=original(streams,sizes)
                # Separate prior fixture; sender source stays immutable.
                path=old/m.NAMES[0][1]
                with path.open('r+b') as f:f.seek(0);first=f.read(1);f.seek(0);f.write(bytes([first[0]^255]));f.flush()
                return index
            with patch.object(m,'basis_index',corrupt):
                _,errors=self.transfer(basis)
            self.assertIsInstance(errors.get('receiver'),m.Invalid)
            self.assertIn('chunk digest mismatch',str(errors['receiver']));self.assert_clean()
    def test_existing_final_archive_refused_without_overwrite(self):
        name=m.NAMES[0][1];(self.stage/name).write_bytes(b'do not replace')
        _,errors=self.transfer();self.assertIsInstance(errors.get('receiver'),m.Invalid);self.assertEqual((self.stage/name).read_bytes(),b'do not replace')
    @unittest.skipUnless(os.name=='posix','POSIX cache ownership/mode/lock require actual Linux runner')
    def test_private_cache_cold_warm_and_unsafe_inventory(self):
        cache=self.root/'cache';cache.mkdir(mode=0o700)
        with m.open_private_cache(cache) as basis:self.assertIsNone(basis)
        m.retain_after_successful_release(cache,self.source,SOURCE,self.pin)
        with m.open_private_cache(cache) as basis:
            result,errors=self.transfer(basis)
        self.assertEqual(errors,{});self.assertEqual(result,{'sender':0,'receiver':0});self.assert_exact()
        # Complete atomic rollover, retained inventory exactly one old basis.
        m.retain_after_successful_release(cache,self.source,SOURCE,self.pin)
        self.assertEqual({p.name for p in cache.iterdir()},{'.lock','basis'})
        marker=cache/'basis'/'receipt.sha256';old_time=marker.stat().st_mtime
        os.utime(marker,(old_time-8*86400,old_time-8*86400))
        with self.assertRaises(m.Invalid):
            with m.open_private_cache(cache):pass
        os.utime(marker,(old_time,old_time))
        marker.chmod(0o644)
        with self.assertRaises(m.Invalid):
            with m.open_private_cache(cache):pass
        marker.chmod(0o600)
        name=m.NAMES[0][1];archive=cache/'basis'/name;bad=self.root/'linked'
        os.link(archive,bad)
        with self.assertRaises(m.Invalid):
            with m.open_private_cache(cache):pass
        bad.unlink()
        (cache/'basis'/'unknown').write_bytes(b'x')
        with self.assertRaises(m.Invalid):
            with m.open_private_cache(cache):pass
        (cache/'basis'/'unknown').unlink()
        # Fixed-name symlink is rejected even when target valid.
        archive.rename(self.root/'temp')
        archive.symlink_to(self.root/'temp')
        with self.assertRaises(m.Invalid):
            with m.open_private_cache(cache):pass
        archive.unlink();(self.root/'temp').rename(archive)
        (cache/'.next-interrupted').mkdir(mode=0o700)
        with self.assertRaises(m.Invalid):
            with m.open_private_cache(cache):pass

    @unittest.skipUnless(os.name=='posix','POSIX kernel lock and nofollow require actual Linux runner')
    def test_private_cache_contention_and_lock_nofollow(self):
        cache=self.root/'cache-lock';cache.mkdir(mode=0o700)
        lock=cache/'.lock'
        with m.cache_lock(cache):
            child="""import fcntl, os, sys
f = os.open(sys.argv[1], os.O_RDWR | os.O_NOFOLLOW)
try:
    fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
except BlockingIOError:
    sys.exit(0)
else:
    sys.exit(1)
"""
            result=subprocess.run([sys.executable,'-c',child,str(lock)],timeout=5,check=False)
            self.assertEqual(result.returncode,0)
            with self.assertRaises(BlockingIOError):
                with m.cache_lock(cache):pass
        with m.cache_lock(cache):pass
        # Same exact name, wrong mode or extra hardlink must fail.
        lock.chmod(0o644)
        with self.assertRaises(m.Invalid):
            with m.cache_lock(cache):pass
        lock.chmod(0o600)
        alias=self.root/'lock-alias';os.link(lock,alias)
        with self.assertRaises(m.Invalid):
            with m.cache_lock(cache):pass
        alias.unlink();lock.unlink()
        foreign=self.root/'lock-target';foreign.write_bytes(b'untouched');foreign.chmod(0o600)
        lock.symlink_to(foreign)
        with self.assertRaises(OSError):
            with m.cache_lock(cache):pass
        self.assertEqual(foreign.read_bytes(),b'untouched')
        lock.unlink()
        with m.cache_lock(cache):pass

if __name__=='__main__':unittest.main()
