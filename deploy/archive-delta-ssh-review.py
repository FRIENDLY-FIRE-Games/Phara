#!/usr/bin/env python3
"""Dormant hosted sender for the fixed verified archive stage protocol.

No ordinary workflow calls this. Existing SSH credentials are supplied only as
file paths by a future reviewed workflow; this code never generates or reads
credential material. Remote ordinary stage hard-OFF remains in stage source.
"""
import base64
import contextlib
import importlib.util
import os
from pathlib import Path
import re
import secrets
import shlex
import stat
import subprocess
import sys
import threading


def load(name,file):
    spec=importlib.util.spec_from_file_location(name,Path(__file__).with_name(file));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m

stage=load('delta_stage','archive-delta-stage-review.py')
delta=load('delta_protocol','archive-delta-review.py')
MAX_CONTROL=8192
MAX_BOOTSTRAP=32<<10


class PrewriteFailure(Exception):
    """No finalization issued. Fallback only after exact cleanup proof."""
    def __init__(self,message,safe_full_fallback=False):
        super().__init__(message);self.safe_full_fallback=safe_full_fallback


class UncertainRelease(Exception):
    """Finalize issued; never automatic fallback/redeploy."""


def require(ok,message):
    if not ok:raise stage.Invalid(message)


def command(repo,*args):
    return subprocess.run(['git','-C',str(repo),*args],check=True,stdout=subprocess.PIPE,timeout=15).stdout


def git_blob(repo,source,name):
    require(stage.allowed(name),'unregistered source path')
    row=command(repo,'ls-tree',source,'--',name).decode('utf-8').strip().split('\t')
    require(len(row)==2 and row[1]==name and row[0].split()[0] in ('100644','100755') and row[0].split()[1]=='blob','source is not exact regular Git blob')
    raw=command(repo,'cat-file','blob',source+':'+name)
    require(0<len(raw)<=stage.MAX_SOURCE,'source blob outside bound');return raw


def producer_archive(image,destination):
    """Proposed exact producer command; only future approved build calls it."""
    require(re.fullmatch(r'(?:phara|phara-backup):(?:[a-f0-9]{40}|[a-f0-9]{64})',image),'invalid producer image tag')
    dest=Path(destination);expected='phara-backup-image.tar.gz' if image.startswith('phara-backup:') else 'phara-image.tar.gz'
    require(dest.name==expected and dest.parent.is_absolute() and dest.parent.resolve()==dest.parent and dest.parent.is_dir() and not dest.exists() and not dest.is_symlink(),'invalid producer output path')
    created=False
    try:
        with dest.open('xb') as out:
            created=True
            with subprocess.Popen(['docker','image','save',image],stdout=subprocess.PIPE) as saved:
                try:
                    with subprocess.Popen(['gzip','-n','--rsyncable','-c'],stdin=saved.stdout,stdout=out) as compressed:
                        saved.stdout.close()
                        try:require(compressed.wait(timeout=600)==0,'producer gzip failed')
                        except BaseException:
                            if compressed.poll() is None:compressed.kill();compressed.wait()
                            raise
                    require(saved.wait(timeout=600)==0,'producer Docker save failed')
                except BaseException:
                    if saved.poll() is None:saved.kill();saved.wait()
                    raise
        return delta.ver.archive_hash(dest)
    except BaseException:
        if created and dest.exists() and dest.is_file() and not dest.is_symlink():dest.unlink()
        raise


def make_git_bundle(repo,artifact_stage,source,receipt_pin):
    repo=Path(repo).resolve();artifact_stage=Path(artifact_stage)
    require(stage.SOURCE.fullmatch(source) and command(repo,'rev-parse','HEAD').decode().strip()==source and not command(repo,'status','--porcelain'),'source checkout not exact clean commit')
    delta.validate_receipt(artifact_stage,source,receipt_pin);delta.ver.verified_receipt(artifact_stage,source)
    paths=subprocess.run([sys.executable,'-B','-I',str(repo/'deploy/schema-maintenance-registry.py'),'--archive-paths'],cwd=repo,check=True,stdout=subprocess.PIPE,timeout=15).stdout.decode('utf-8').splitlines()
    require(len(paths)==len(set(paths)) and all(stage.allowed(name) and name not in stage.BASE_FILES and name!=stage.RECEIPT for name in paths),'invalid source registry paths')
    files={name:git_blob(repo,source,name) for name in stage.BASE_FILES|set(paths)}
    files[stage.RECEIPT]=(artifact_stage/stage.RECEIPT).read_bytes()
    bundle,manifest_pin,bundle_pin=stage.make_bundle(files,source,receipt_pin)
    # The embedded bootstrapping program is the same exact Git blob transferred.
    bootstrap=files['deploy/archive-delta-stage-review.py']
    return bundle,manifest_pin,bundle_pin,bootstrap


def remote_program(bootstrap):
    require(isinstance(bootstrap,bytes) and 0<len(bootstrap)<=MAX_BOOTSTRAP,'bootstrap source outside bound')
    encoded=base64.b64encode(bootstrap).decode('ascii')
    return "import base64;exec(compile(base64.b64decode('"+encoded+"'),'<exact-stage-bootstrap>','exec'))"


def operation_args(bootstrap,op,ident,size=None):
    require(op in ('capability','prepare','transfer','finalize','cleanup'),'invalid remote operation')
    stage.identity(ident['token'],ident['sourceSha'],ident['receiptSha256'],ident['manifestSha256'],ident['bundleSha256'])
    args=['python3','-I','-c',remote_program(bootstrap),op,ident['token'],ident['sourceSha'],ident['receiptSha256'],ident['manifestSha256'],ident['bundleSha256']]
    if op=='prepare':
        require(type(size) is int and 0<size<=stage.MAX_SOURCE,'invalid source bundle size');args+=['--size',str(size)]
    else:require(size is None,'unexpected operation size')
    return args


class SshTransport:
    """Fixed existing SSH boundary. No arbitrary option, command or path input."""
    def __init__(self,host,user,port,key,known_hosts,bootstrap):
        require(isinstance(host,str) and re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9.-]{0,252}',host) and isinstance(user,str) and re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_-]{0,63}',user) and type(port) is int and 0<port<=65535,'invalid reviewed SSH identity')
        self.key=Path(key);self.known=Path(known_hosts)
        for path in (self.key,self.known):
            require(path.is_absolute() and path.resolve()==path and not path.is_symlink(),'invalid SSH credential location')
            st=path.lstat();require(stat.S_ISREG(st.st_mode) and st.st_nlink==1 and os.name=='posix' and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o600,'invalid existing protected SSH credential file')
        self.host=host;self.user=user;self.port=port;self.bootstrap=bootstrap
    def argv(self,op,ident,size=None):
        remote=shlex.join(operation_args(self.bootstrap,op,ident,size))
        return ['ssh','-F','/dev/null','-T','-p',str(self.port),'-l',self.user,'-i',str(self.key),'-o','BatchMode=yes','-o','IdentitiesOnly=yes','-o','StrictHostKeyChecking=yes','-o','UserKnownHostsFile='+str(self.known),'-o','GlobalKnownHostsFile=/dev/null','-o','ConnectTimeout=15','-o','ServerAliveInterval=20','-o','ServerAliveCountMax=3','-o','ForwardAgent=no','-o','IdentityAgent=none','-o','ProxyCommand=none','-o','ProxyJump=none','-o','PermitLocalCommand=no','-o','ClearAllForwardings=yes','--',self.host,remote]
    def start(self,op,ident,size=None):
        return subprocess.Popen(self.argv(op,ident,size),stdin=subprocess.PIPE,stdout=subprocess.PIPE)


@contextlib.contextmanager
def bounded_process(process,timeout):
    def stop():
        try:
            if process.poll() is None:process.kill()
        except ProcessLookupError:pass
    timer=threading.Timer(timeout,stop);timer.daemon=True;timer.start()
    try:yield process
    finally:
        timer.cancel()
        try:
            stop();process.wait(timeout=10)
        finally:
            for stream in (process.stdin,process.stdout):
                if stream is not None and not stream.closed:
                    try:stream.close()
                    except OSError:pass


def control(transport,op,ident,bundle=None):
    payload=bundle if bundle is not None else b''
    thread=None
    try:
        with bounded_process(transport.start(op,ident,len(payload) if op=='prepare' else None),1900 if op=='finalize' else 120) as process:
            errors=[]
            def write():
                try:
                    delta.write_all(process.stdin,payload);process.stdin.close()
                except BaseException as exc:errors.append(exc)
            thread=threading.Thread(target=write,daemon=True);thread.start()
            raw=process.stdout.read(MAX_CONTROL+1)
            require(0<len(raw)<=MAX_CONTROL,'remote stage control output outside bound')
            thread.join(10);require(not thread.is_alive() and not errors,'stage control input interrupted')
            require(process.wait(timeout=10)==0 and raw.endswith(b'\n'),'stage control process failed')
            return stage.parse(raw[:-1])
    finally:
        if thread is not None:thread.join(10)


def duplex(transport,ident,artifact_stage):
    # Existing ordinary job has a 30-minute bound; stop a slow prewrite
    # transfer before that deadline rather than begin a second long upload.
    with bounded_process(transport.start('transfer',ident),20*60) as process:
        sent=delta.sender(artifact_stage,ident['sourceSha'],ident['receiptSha256'],process.stdout,process.stdin)
        require(process.stdout.read(1)==b'' and process.wait(timeout=10)==0,'stage receiver did not commit verified marker')
        return sent


def current_main_sha():
    # Same official read-only check as the existing hosted deployment workflow.
    raw=subprocess.run(['gh','api','--method','GET','repos/FRIENDLY-FIRE-Games/Phara/git/ref/heads/main','--jq','.object.sha'],check=True,stdout=subprocess.PIPE,timeout=15).stdout.decode('ascii').strip()
    require(stage.SOURCE.fullmatch(raw),'invalid current main response');return raw


def capability_probe(transport,source,receipt_pin,manifest_pin,bundle_pin):
    ident=stage.identity(secrets.token_hex(16),source,receipt_pin,manifest_pin,bundle_pin)
    reply=control(transport,'capability',ident)
    require(type(reply) is dict and set(reply)==set(ident)|{'deltaReady','version'} and all(reply[k]==v for k,v in ident.items()) and type(reply['deltaReady']) is bool and type(reply['version']) is int and reply['version']==1,'invalid archive delta capability response')
    return reply['deltaReady']


def orchestrate(transport,artifact_stage,source,receipt_pin,bundle,manifest_pin,bundle_pin,main_check,fixture=False):
    """Verified stage orchestration; live caller must use current_main_sha.

    No production call registered. Only prewrite failures permit full fallback
    after exact cleanup and a fresh independent current-main check. Once the
    finalization SSH operation is issued, any uncertainty is terminal.
    """
    if not fixture:require(main_check is current_main_sha,'live stage requires actual current-main check')
    ident=stage.identity(secrets.token_hex(16),source,receipt_pin,manifest_pin,bundle_pin)
    prepare_issued=False;superseded=False
    try:
        require(main_check()==source,'source no longer current main before staging')
        prepare_issued=True
        require(control(transport,'prepare',ident,bundle)=={'prepared':True,**ident},'stage prepare acknowledgment mismatch')
        sent=duplex(transport,ident,artifact_stage)
        superseded=main_check()!=source
        require(not superseded,'source no longer current main after transfer')
    except BaseException as exc:
        if not prepare_issued:raise PrewriteFailure('prewrite source check failed; no stage operation issued') from exc
        # Prepare may have succeeded but response lost. Cleanup only exact
        # token and identity; if its outcome is ambiguous, do not auto-fallback.
        try:
            require(control(transport,'cleanup',ident)=={'cleaned':True,**ident},'stage cleanup acknowledgment mismatch')
        except BaseException as cleanup_error:
            raise PrewriteFailure('prewrite stage failed; exact cleanup unconfirmed, stop for review') from cleanup_error
        raise PrewriteFailure('prewrite stage failed; cleaned exact stage; no release finalization',safe_full_fallback=not superseded) from exc
    try:
        expected={'fixtureVerified':True,**ident} if fixture else {'committed':True,**ident}
        require(control(transport,'finalize',ident)==expected,'stage finalization acknowledgment mismatch')
    except BaseException as exc:
        raise UncertainRelease('finalization issued; retain stage and inspect, never automatic fallback') from exc
    try:require(control(transport,'cleanup',ident)=={'cleaned':True,**ident},'stage cleanup acknowledgment mismatch')
    except BaseException as exc:raise UncertainRelease('finalization acknowledged; cleanup unconfirmed, do not redeploy') from exc
    return sent
