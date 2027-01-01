#!/usr/bin/env python3
"""Synthetic archives and fake Docker API only; no Docker daemon or network."""
import gzip
import hashlib
import importlib.util
import io
import json
import os
import shutil
import subprocess
import sys
import time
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
    payload = b'synthetic layer payload'
    layer_sha = hashlib.sha256(payload).hexdigest()
    layer = 'blobs/sha256/'+layer_sha if style == 'oci' else 'layer/layer.tar'
    tag = m.REPOS[kind]+':'+COMMIT
    manifest = [{'RepoTags':[tag],'Config':name,'Layers':[layer]}]
    entries = [(name,raw),(layer,payload),('manifest.json',encoded(manifest))]
    if style == 'oci':
        config_ref = {'mediaType':'application/vnd.oci.image.config.v1+json','digest':'sha256:'+sha,'size':len(raw)}
        layer_ref = {'mediaType':'application/vnd.oci.image.layer.v1.tar','digest':'sha256:'+layer_sha,'size':len(payload)}
        manifest_doc = {'schemaVersion':2,'mediaType':m.OCI_MANIFEST,'config':config_ref,'layers':[layer_ref]}
        oci_raw=encoded(manifest_doc); oci_sha=hashlib.sha256(oci_raw).hexdigest()
        index_ref={'mediaType':m.OCI_MANIFEST,'digest':'sha256:'+oci_sha,'size':len(oci_raw),
                   'annotations':{'io.containerd.image.name':'docker.io/library/'+tag,'org.opencontainers.image.ref.name':COMMIT}}
        entries += [('blobs/sha256/'+oci_sha,oci_raw),('index.json',encoded({'schemaVersion':2,'manifests':[index_ref]}))]
    with tarfile.open(path,'w:gz') as f:
        for entry, content in (*entries,*extra):
            info=tarfile.TarInfo(entry);info.size=len(content);f.addfile(info,io.BytesIO(content))
    return m.archive_hash(path)[0]


class FakeDocker:
    def __init__(self, records):
        self.records=records;self.images={};self.calls=[];self.fail_list=False;self.wrong_after_load=False;self.containerd=False;self.descriptors={}
    def __call__(self,args,**kwargs):
        self.calls.append(args)
        op=args[2]
        if op=='inspect':
            tag=args[-1]
            if args[-2]=='{{json .Descriptor}}':
                return types.SimpleNamespace(returncode=0,stdout=encoded(self.descriptors.get(tag))) if tag in self.images else types.SimpleNamespace(returncode=1,stdout=b'')
            return types.SimpleNamespace(returncode=0,stdout=encoded(self.images[tag])) if tag in self.images else types.SimpleNamespace(returncode=1,stdout=b'')
        if op=='ls':
            return types.SimpleNamespace(returncode=1 if self.fail_list else 0,stdout=b'')
        if op=='load':
            kind=next(k for k,v in m.ARCHIVES.items() if Path(args[-1]).name==v)
            row=self.records[kind];self.images[row['tag']]=dict(row['identity'])
            if self.containerd:
                self.images[row['tag']]['id']=row['manifest']['digest']
                self.descriptors[row['tag']]=dict(row['manifest'])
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
    def test_verification_only_requires_exact_present_pair(self):
        records=self.derive();docker=FakeDocker(records);docker.images={v['tag']:v['identity'] for v in records.values()}
        m.verify_present(self.stage,COMMIT,docker);self.assertEqual(docker.loads(),[])
        for kind in records:
            row=records[kind];del docker.images[row['tag']]
            with self.assertRaisesRegex(m.Invalid,'current deployment image identity mismatch'):m.verify_present(self.stage,COMMIT,docker)
            self.assertEqual(docker.loads(),[])
            docker.images[row['tag']]={**row['identity'],'id':'sha256:'+'f'*64}
            with self.assertRaisesRegex(m.Invalid,'current deployment image identity mismatch'):m.verify_present(self.stage,COMMIT,docker)
            self.assertEqual(docker.loads(),[]);docker.images[row['tag']]=row['identity']

    def test_current_rebuild_preserves_exact_archive_proof(self):
        records=self.derive();docker=FakeDocker(records);docker.images={v['tag']:v['identity'] for v in records.values()}
        original={kind:(self.stage/name).read_bytes() for kind,name in m.ARCHIVES.items()}
        pin=hashlib.sha256((self.stage/m.RECEIPT).read_bytes()).hexdigest()
        for name in m.ARCHIVES.values():(self.stage/name).unlink()
        # Ordinary verification still rejects a receipt without its exact archives.
        with self.assertRaises(m.Invalid):m.verify_present(self.stage,COMMIT,docker)
        called=[]
        def save(tag,path,expect,deadline):
            kind=next(k for k,v in records.items() if v['tag']==tag)
            called.append(kind);self.assertEqual(expect,records[kind]);path.write_bytes(original[kind])
        m.rebuild_present(self.stage,COMMIT,pin,docker,save)
        self.assertEqual(called,['app','backup']);self.assertEqual(docker.loads(),[])
        m.verify_present(self.stage,COMMIT,docker)
        with self.assertRaisesRegex(m.Invalid,'path already exists'):m.rebuild_present(self.stage,COMMIT,pin,docker,save)
        self.assertEqual(called,['app','backup'])

    def test_current_rebuild_rejects_pair_and_pin_before_saving(self):
        records=self.derive();docker=FakeDocker(records);docker.images={v['tag']:v['identity'] for v in records.values()}
        pin=hashlib.sha256((self.stage/m.RECEIPT).read_bytes()).hexdigest()
        for name in m.ARCHIVES.values():(self.stage/name).unlink()
        def forbidden(*args):self.fail('save prohibited')
        with self.assertRaisesRegex(m.Invalid,'receipt digest mismatch'):m.rebuild_present(self.stage,COMMIT,'f'*64,docker,forbidden)
        self.assertFalse(docker.calls)
        row=records['backup'];tag=row['tag'];docker.images[tag]={**row['identity'],'id':'sha256:'+'f'*64}
        with self.assertRaisesRegex(m.Invalid,'current deployment image identity mismatch'):m.rebuild_present(self.stage,COMMIT,pin,docker,forbidden)
        del docker.images[tag]
        with self.assertRaises(m.Invalid):m.rebuild_present(self.stage,COMMIT,pin,docker,forbidden)
        self.assertEqual(docker.loads(),[])

    def test_current_rebuild_different_serialization_is_not_verification(self):
        records=self.derive();docker=FakeDocker(records);docker.images={v['tag']:v['identity'] for v in records.values()}
        pin=hashlib.sha256((self.stage/m.RECEIPT).read_bytes()).hexdigest()
        original=(self.stage/m.ARCHIVES['app']).read_bytes()
        for name in m.ARCHIVES.values():(self.stage/name).unlink()
        called=[]
        def other_bytes(tag,path,expect,deadline):
            called.append(tag);path.write_bytes(original[:-1]+bytes([original[-1]^1]))
        with self.assertRaises(m.RebuildMismatch):m.rebuild_present(self.stage,COMMIT,pin,docker,other_bytes)
        self.assertEqual(called,[records['app']['tag']]);self.assertEqual(docker.loads(),[])
        with self.assertRaises(m.Invalid):m.verify_present(self.stage,COMMIT,docker)
    @unittest.skipUnless(os.name=='posix' and shutil.which('gzip'),'real POSIX stream and gzip required')
    def test_real_bounded_local_save_stream(self):
        tag='phara:'+COMMIT
        payload=gzip.decompress((self.stage/m.ARCHIVES['app']).read_bytes())
        reference=subprocess.run(['gzip'],input=payload,stdout=subprocess.PIPE,check=True).stdout
        expected={'archiveBytes':len(reference),'archiveSha256':hashlib.sha256(reference).hexdigest()}
        children=[]
        def fixture_popen(argv,**kwargs):
            if argv==['docker','image','save',tag]:
                # No daemon: substitute only the archive producer, retaining
                # actual subprocess, pipes/selectors, gzip, byte limit and reap.
                argv=[sys.executable,'-c','import sys;sys.stdout.buffer.write(bytes.fromhex(sys.argv[1]))',payload.hex()]
            else:self.assertEqual(argv,['gzip'])
            p=subprocess.Popen(argv,**kwargs);children.append(p);return p
        path=self.stage/'reconstructed.tar.gz'
        m._local_save(tag,path,expected,time.monotonic()+10,fixture_popen)
        self.assertEqual(path.read_bytes(),reference);self.assertTrue(all(c.poll()==0 for c in children))
        for name,record in [('wrong-digest',{**expected,'archiveSha256':'f'*64}),('byte-ceiling',{**expected,'archiveBytes':1})]:
            children.clear()
            with self.subTest(case=name),self.assertRaises(m.RebuildMismatch):
                m._local_save(tag,self.stage/name,record,time.monotonic()+10,fixture_popen)
            self.assertTrue(all(c.poll() is not None for c in children))

    @unittest.skipUnless(os.name=='posix' and shutil.which('bash'),'actual Bash retry decision required')
    def test_retry_workflow_acks_exact_success_or_safe_fallback_only(self):
        workflow=(Path(__file__).parent.parent/'.github/workflows/deploy-vps.yml').read_text()
        piece=workflow.split('          # A failed-job retry reuses',1)[1].split('          tar -cf - "${release_paths[@]}" -C "$RUNNER_TEMP" phara-image.tar.gz',1)[0]
        # YAML strips exactly ten spaces; heredoc lines must remain valid Bash.
        script='\n'.join(line[10:] for line in piece.splitlines()[1:] if line.strip())+'\nprintf "FULL_TRANSFER\\n"\n'
        fixture='''set -euo pipefail
GITHUB_SHA=fixture-main; GITHUB_REPOSITORY=FRIENDLY-FIRE-Games/Phara
receipt_sha=fixture-receipt; VPS_HOST=fixture-host; release_paths=(fixture-source); ssh_args=()
PHARA_ARCHIVE_MODE=full; PHARA_ARCHIVE_DELTA_ENABLED=0; BUILD_ATTEMPT=1; GITHUB_RUN_ATTEMPT="$ATTEMPT"
tar(){ printf 'source+receipt'; return "$TAR_RC"; }
ssh(){ cat >/dev/null; printf '%s\\n' "$MOCK_OUTPUT"; return "$SSH_RC"; }
gh(){ printf '%s\\n' "$CURRENT_MAIN"; }
'''
        ok='Current official release verified; no deployment changes performed.\nPHARA_CURRENT_REBUILD_STAGE_CLEANED'
        fallback='PHARA_CURRENT_REBUILD_SAFE_FALLBACK\nPHARA_CURRENT_REBUILD_STAGE_CLEANED'
        cases=[('exact-success',2,0,0,ok,'fixture-main',0,False),
               ('exact-fallback',2,0,10,fallback,'fixture-main',0,True),
               ('uncertain-ssh',2,0,255,fallback,'fixture-main',1,False),
               ('unknown-exit10',2,0,10,'PHARA_CURRENT_REBUILD_STAGE_CLEANED','fixture-main',1,False),
               ('missing-cleanup',2,0,10,'PHARA_CURRENT_REBUILD_SAFE_FALLBACK','fixture-main',1,False),
               ('tar-failed',2,1,10,fallback,'fixture-main',1,False),
               ('superseded',2,0,10,fallback,'other-main',1,False),
               ('first-attempt',1,0,255,'','fixture-main',0,True)]
        for name,attempt,tar,ssh,output,main,code,full in cases:
            env={**os.environ,'RUNNER_TEMP':str(self.stage),'ATTEMPT':str(attempt),'TAR_RC':str(tar),'SSH_RC':str(ssh),'MOCK_OUTPUT':output,'CURRENT_MAIN':main}
            r=subprocess.run(['bash','-ec',fixture+script],env=env,capture_output=True,timeout=10)
            with self.subTest(case=name):
                self.assertEqual(r.returncode,code,r.stderr)
                self.assertEqual(b'FULL_TRANSFER' in r.stdout,full,r.stdout)
    def test_exact_pair_reused_without_load(self):
        records=self.derive();docker=FakeDocker(records);docker.images={v['tag']:v['identity'] for v in records.values()}
        m.ensure(self.stage,COMMIT,docker);self.assertEqual(docker.loads(),[])
        self.assertEqual(len([a for a in docker.calls if a[2]=='inspect']),4)
    def test_containerd_exact_manifest_address_reuse_and_load(self):
        # Both source archives use a modern OCI index, independently hashed.
        self.backup=archive(self.stage/m.ARCHIVES['backup'],'backup','oci')
        records=self.derive();docker=FakeDocker(records);docker.containerd=True
        m.ensure(self.stage,COMMIT,docker);self.assertEqual(len(docker.loads()),2)
        for row in records.values():
            self.assertNotEqual(row['manifest']['digest'],row['identity']['id'])
            self.assertEqual(docker.images[row['tag']]['id'],row['manifest']['digest'])
        docker.calls=[];m.ensure(self.stage,COMMIT,docker);self.assertEqual(docker.loads(),[])
        row=records['app'];tag=row['tag']
        for field,bad in [('digest','sha256:'+'f'*64),('size',999),('mediaType','application/vnd.oci.image.index.v1+json')]:
            docker.descriptors[tag]={**row['manifest'],field:bad}
            with self.assertRaisesRegex(m.Invalid,'existing deployment image identity mismatch'):m.ensure(self.stage,COMMIT,docker)
            self.assertEqual(docker.loads(),[])
        docker.descriptors.pop(tag)
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
        docker.descriptors[tag]={**row['manifest']}
        # Exact descriptor alone is not enough if ID or ordered diff IDs differ.
        docker.images[tag]['id']='sha256:'+'f'*64
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)
        docker.images[tag]['id']=row['manifest']['digest'];docker.images[tag]['diffIds']=['sha256:'+'e'*64]
        with self.assertRaises(m.Invalid):m.ensure(self.stage,COMMIT,docker)

    def test_oci_manifest_reference_must_bind_config_and_layer_bytes(self):
        path=self.stage/m.ARCHIVES['app']
        with tarfile.open(path,'r:gz') as archive:
            members={entry.name:archive.extractfile(entry).read() for entry in archive}
        index=json.loads(members['index.json']);ref=index['manifests'][0]
        manifest_path=m.blob_path(ref['digest']);doc=json.loads(members[manifest_path])
        for case in ('missing-index','bad-index','multiple-index','manifest-digest','descriptor-size','wrong-config','wrong-layer','layer-content'):
            changed=dict(members);edited_index=json.loads(members['index.json']);edited_doc=json.loads(members[manifest_path])
            if case=='missing-index': del changed['index.json']
            elif case=='bad-index': changed['index.json']=b'null'
            elif case=='multiple-index':
                edited_index['manifests'].append(edited_index['manifests'][0]);changed['index.json']=encoded(edited_index)
            elif case=='manifest-digest': changed[manifest_path]+=b' '
            elif case=='descriptor-size':
                edited_index['manifests'][0]['size']+=1;changed['index.json']=encoded(edited_index)
            elif case in ('wrong-config','wrong-layer'):
                if case=='wrong-config':edited_doc['config']['digest']='sha256:'+'e'*64
                else:edited_doc['layers'][0]['digest']='sha256:'+'e'*64
                new=encoded(edited_doc); digest='sha256:'+hashlib.sha256(new).hexdigest()
                del changed[manifest_path];changed[m.blob_path(digest)]=new
                edited_index['manifests'][0].update(digest=digest,size=len(new));changed['index.json']=encoded(edited_index)
            else:changed[m.blob_path(doc['layers'][0]['digest'])]+=b'x'
            with tarfile.open(path,'w:gz') as archive:
                for name,data in changed.items():
                    info=tarfile.TarInfo(name);info.size=len(data);archive.addfile(info,io.BytesIO(data))
            with self.subTest(case=case),self.assertRaises(m.Invalid):
                m.derive_image(path,'app',COMMIT,m.archive_hash(path)[0])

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
