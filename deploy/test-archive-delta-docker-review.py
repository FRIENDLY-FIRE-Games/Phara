#!/usr/bin/env python3
"""Hosted-only exact archive delta -> original real Docker verifier fixture.

No network/registry/layers from outside, no container execution, no production
identities, no release scripts, no publication. Owned synthetic scratch tags.
"""
import hashlib
import importlib.util
import os
from pathlib import Path
import random
import secrets
import shutil
import struct
import subprocess
import tempfile


def load(name, file):
    spec=importlib.util.spec_from_file_location(name,Path(__file__).with_name(file))
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module);return module

m=load('delta','archive-delta-review.py')
fixture=load('delta_local_fixture','test-archive-delta-review.py')


def require(value,message):
    if not value:raise AssertionError(message)


def docker(*args):
    return subprocess.run(['docker',*args],check=True,stdout=subprocess.PIPE,timeout=120).stdout


def build_pair(stage,context,source,revision):
    hashes={}
    for kind,name in m.NAMES:
        tag=m.ver.REPOS[kind]+':'+source
        require(m.ver.inspect_image(tag) is None,'unexpected pre-existing fixture tag')
        (context/'changed').write_bytes((source+':'+kind+':'+revision).encode()*1024)
        docker('build','--network','none','--platform','linux/amd64','--provenance=false','--label',m.ver.REVISION+'='+source,'--tag',tag,str(context))
        path=stage/name
        # Exactly the proposed producer compression; the original verifier then
        # derives receipt from the actual Docker-save archive, not source guesses.
        with path.open('xb') as out,subprocess.Popen(['docker','image','save',tag],stdout=subprocess.PIPE) as saved:
            try:
                with subprocess.Popen(['gzip','-n','--rsyncable','-c'],stdin=saved.stdout,stdout=out) as compressed:
                    saved.stdout.close()
                    try:require(compressed.wait(timeout=120)==0,'actual fixture gzip failed')
                    except BaseException:
                        if compressed.poll() is None:compressed.kill();compressed.wait()
                        raise
                require(saved.wait(timeout=120)==0,'actual fixture Docker save failed')
            except BaseException:
                if saved.poll() is None:saved.kill();saved.wait()
                raise
        digest,size=m.ver.archive_hash(path)
        require(size<16<<20,'synthetic archive outside size bound')
        hashes[kind]=digest
    m.ver.derive(stage,source,hashes['app'],hashes['backup'],'1','1','1','a'*64)
    pin=m.sha((stage/m.ver.RECEIPT).read_bytes())
    records=m.ver.verified_receipt(stage,source)
    require(all(v['manifest'] is not None for v in records.values()),'actual OCI manifest descriptor absent')
    return pin,records


def prepare_receiver(root, name, source):
    dest=root/name;dest.mkdir(mode=0o700)
    shutil.copyfile(source/m.ver.RECEIPT,dest/m.ver.RECEIPT)
    return dest


def transfer(src,dst,source,pin,basis=None):
    results,errors=fixture.protocol(lambda r,w:m.sender(src,source,pin,r,w),lambda r,w:m.receiver(dst,source,pin,r,w,basis))
    require(not errors,'actual archive protocol failed: '+','.join(errors))
    require(results['receiver']==results['sender'],'actual protocol byte count disagreement')
    for kind,name in m.NAMES:
        require(m.ver.archive_hash(src/name)==m.ver.archive_hash(dst/name),'actual reconstructed full SHA/length mismatch')
    return results['sender']


def real_verify(stage,source,records):
    tags={kind:r['tag'] for kind,r in records.items()}
    # Tags were created exclusively by this fixture and verified absent before
    # creation; remove exact source fixture tags to exercise actual re-load.
    for kind,tag in tags.items():
        require(m.ver.matches_identity(records[kind],m.ver.inspect_image(tag)),'source daemon image identity mismatch')
        docker('image','rm','--no-prune',tag)
        require(m.ver.inspect_image(tag) is None,'fixture tag still present')
    operations=[]
    def observed(args,**kwargs):
        if args[:3]==['docker','image','load']:operations.append(Path(args[-1]).name)
        return subprocess.run(args,**kwargs)
    m.ver.ensure(stage,source,observed)
    require(operations==list(m.ver.ARCHIVES.values()),'actual missing pair not loaded exactly')
    m.ver.verify_present(stage,source,observed)
    for kind,tag in tags.items():
        require(m.ver.matches_identity(records[kind],m.ver.inspect_image(tag)),'actual loaded OCI/config identity mismatch')
    operations.clear();m.ver.ensure(stage,source,observed)
    require(not operations,'unchanged actual pair reloaded')
    return observed,operations


def bad_transfer(root,src,source,pin,mode):
    dst=prepare_receiver(root,'bad-'+mode,src)
    manifest=m.make_manifest(src,source,pin)
    def send(r,w):
        m.send_json(w,manifest);request=m.recv_json(r)
        require(request['missing'] and request['missing'][0]==0,'unexpected cold missing index')
        if mode=='interrupt':return
        size=manifest['archives'][0]['chunks'][0][0]
        m.write_all(w,struct.pack('!II',0,size));m.write_all(w,b'X'*size)
    _,errors=fixture.protocol(send,lambda r,w:m.receiver(dst,source,pin,r,w))
    require(isinstance(errors.get('receiver'),m.Invalid),'corrupt/interrupted actual archive was accepted')
    require({p.name for p in dst.iterdir()}=={m.ver.RECEIPT},'invalid transfer retained archive or temporary file')


def main():
    require(os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('CI')=='true' and os.environ.get('PHARA_ARCHIVE_DELTA_HOSTED')=='1','requires explicit hosted review-only gate')
    require(os.environ.get('GITHUB_REF')=='refs/heads/review/deploy-archive-delta-hosted' and os.environ.get('GITHUB_SHA')==os.environ.get('PHARA_REVIEW_SHA'),'exact named review source required')
    actual=subprocess.check_output(['git','rev-parse','HEAD'],text=True).strip()
    require(actual==os.environ['PHARA_REVIEW_SHA'],'review checkout changed')
    require(os.name=='posix' and os.geteuid()!=0,'unprivileged POSIX fixture required')
    require(not os.environ.get('DOCKER_HOST') and not os.environ.get('DOCKER_CONTEXT'),'custom daemon route prohibited')
    base=Path(os.environ['RUNNER_TEMP']).resolve();require(base.is_dir(),'missing runner temp')
    old_source,new_source=secrets.token_hex(20),secrets.token_hex(20)
    require(old_source!=new_source,'fixture source collision')
    tags=[repo+':'+source for source in (old_source,new_source) for repo in m.ver.REPOS.values()]
    for tag in tags:require(m.ver.inspect_image(tag) is None,'fixture tag already exists')
    with tempfile.TemporaryDirectory(prefix='phara-archive-delta-',dir=base) as tmp:
        root=Path(tmp).resolve();require(root.parent==base and root.name.startswith('phara-archive-delta-'),'invalid temporary root')
        context=root/'context';context.mkdir(mode=0o700)
        (context/'Dockerfile').write_text('FROM scratch\nCOPY common /common\nCOPY changed /changed\nUSER 10001:10001\n')
        (context/'common').write_bytes(random.Random(741).randbytes(2<<20))
        old=root/'old';new=root/'new';cache=root/'cache'
        for p in (old,new,cache):p.mkdir(mode=0o700)
        try:
            old_pin,old_records=build_pair(old,context,old_source,'old')
            new_pin,new_records=build_pair(new,context,new_source,'new')
            old_dst=prepare_receiver(root,'cold',old)
            cold=transfer(old,old_dst,old_source,old_pin)
            require(cold==sum(r['archiveBytes'] for r in old_records.values()),'cold transfer did not send full pair')
            real_verify(old_dst,old_source,old_records)
            # Synthetic successful original verifier only: not a real release.
            m.retain_after_successful_release(cache,old_dst,old_source,old_pin)
            new_dst=prepare_receiver(root,'warm',new)
            with m.open_private_cache(cache) as basis:
                require(basis is not None,'verified prior cache absent')
                warm=transfer(new,new_dst,new_source,new_pin,basis)
            total=sum(r['archiveBytes'] for r in new_records.values())
            require(0<warm<total,'actual changed OCI archive pair had no reusable exact chunks')
            observed,operations=real_verify(new_dst,new_source,new_records)
            for mode in ('corrupt','interrupt'):bad_transfer(root,new,new_source,new_pin,mode)
            require(not operations,'invalid transfer caused daemon import')
            # Actual divergent tag remains a hard refusal, not an image restore.
            docker('image','tag',new_records['backup']['tag'],new_records['app']['tag'])
            try:m.ver.ensure(new_dst,new_source,observed)
            except m.ver.Invalid as exc:require(str(exc)=='existing deployment image identity mismatch','unexpected identity rejection')
            else:raise AssertionError('divergent actual daemon tag accepted')
            require(not operations,'divergent daemon tag was overwritten')
            print(f'PASS actual OCI archive cold={cold} warm={warm} total={total}; full SHA, original load/reuse/drift, corrupt/interruption')
        finally:
            # Exact tags proved absent initially, no container/prune/global reset.
            for tag in tags:
                if m.ver.inspect_image(tag) is not None:docker('image','rm','--no-prune',tag)
            for tag in tags:require(m.ver.inspect_image(tag) is None,'owned fixture tag cleanup failed')
    require(not root.exists(),'owned fixture directory cleanup failed')
    print('PASS exact hosted fixture cleanup')


if __name__=='__main__':main()
