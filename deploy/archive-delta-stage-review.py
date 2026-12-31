#!/usr/bin/env python3
"""Fixed remote stage bootstrap; ordinary requires installed root-owned capability.

The hosted sender authenticates this exact source over the existing SSH key
and strict known-host check. Remote argv contains only bounded release identity
and digest fields. No network, credential lookup or ordinary mount here.
"""
import argparse
import contextlib
import errno
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import time

CAPABILITY_MARKER = '.archive-delta-enabled'
CAPABILITY_BYTES = b'PHARA_ARCHIVE_DELTA_V1\n'
TRANSITION = '.archive-delta-transition'
MAX_SOURCE = 16 << 20
MAX_FILES = 128
MAX_RECEIPT = 1 << 20
TTL = 45 * 60
STATE = 'phara-transfer-state.json'
MANIFEST = 'phara-transfer-source.json'
RECEIPT = 'phara-deploy-identities.json'
ARCHIVES = ('phara-image.tar.gz','phara-backup-image.tar.gz')
HEX = re.compile(r'[a-f0-9]{64}')
SOURCE = re.compile(r'(?:[a-f0-9]{40}|[a-f0-9]{64})')
TOKEN = re.compile(r'[a-f0-9]{32}')
DELTA_STAGE = re.compile(r'\.release\.[a-f0-9]{32}')
BASE_FILES = frozenset('''compose.yaml deploy/Caddyfile deploy/vps.sh deploy/prune-phara-images.py deploy/verify-deploy-images.py
compose.messenger.yaml deploy/workspace-postgres-topology.py deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/verify-platform.sh deploy/provision-messenger.sh deploy/messenger-vps.sh deploy/voice-pilot-guard.sh compose.voice-regular-direct.yaml compose.presence-private.review.yaml deploy/presence-private-managed-adapter.py deploy/presence-private-managed-contract.py deploy/presence-private-managed-transition.py deploy/voice-regular-managed-executor.py deploy/voice-regular-managed-contract.py deploy/voice-regular-ddns-runtime.py deploy/release-schema-gate.py deploy/schema-backup-receipt.py deploy/schema-maintenance-registry.py deploy/schema-maintenance-source.py deploy/schema-maintenance-runner.py deploy/release-schema-transition-review.py .env.messenger.example
deploy/backup.py deploy/messenger-backup.py deploy/messenger-backup.compose.yaml deploy/messenger-backup.env.example deploy/workspace-local-backup.py deploy/workspace-local-backup.compose.yaml
deploy/systemd/phara-messenger-backup.service deploy/systemd/phara-messenger-backup.timer deploy/systemd/phara-messenger-backup-status.service deploy/systemd/phara-messenger-backup-status.timer
deploy/archive-delta-review.py deploy/archive-delta-stage-review.py'''.split())
MIGRATION = re.compile(r'(?:cmd/phara/migrations/|internal/messenger/migrations/)[0-9]{3}_[a-zA-Z0-9_]+\.sql')
GUARD = re.compile(r'deploy/schema-guards/[a-zA-Z0-9_.-]+\.(?:sql|json)')
QUERY = re.compile(r'(?:internal/schema(?:71|72)/sql/[a-zA-Z0-9_-]+|internal/schema11/sql/messenger-(?:catalog11|acl11|quiet-catalog11))\.query')


class Invalid(Exception):pass


def require(ok,message):
    if not ok:raise Invalid(message)


def sha(raw):return hashlib.sha256(raw).hexdigest()


def canonical(obj):return json.dumps(obj,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')


def parse(raw):
    def pairs(items):
        out={}
        for k,v in items:
            require(k not in out,'duplicate stage field');out[k]=v
        return out
    try:obj=json.loads(raw,object_pairs_hook=pairs)
    except (ValueError,TypeError,UnicodeError) as exc:raise Invalid('invalid stage JSON') from exc
    require(canonical(obj)==raw,'noncanonical stage JSON');return obj


def identity(token,source,receipt_pin,manifest_pin,bundle_pin):
    require(isinstance(token,str) and TOKEN.fullmatch(token) and isinstance(source,str) and SOURCE.fullmatch(source) and all(isinstance(x,str) and HEX.fullmatch(x) for x in (receipt_pin,manifest_pin,bundle_pin)),'invalid stage identity')
    return {'token':token,'sourceSha':source,'receiptSha256':receipt_pin,'manifestSha256':manifest_pin,'bundleSha256':bundle_pin}


def allowed(name):
    return isinstance(name,str) and (name in BASE_FILES or name==RECEIPT or MIGRATION.fullmatch(name) or GUARD.fullmatch(name) or QUERY.fullmatch(name)) and str(PurePosixPath(name))==name and '..' not in PurePosixPath(name).parts


def verify_manifest(raw,source,receipt_pin,manifest_pin):
    require(len(raw)<=MAX_SOURCE and sha(raw)==manifest_pin,'source manifest digest mismatch')
    obj=parse(raw)
    require(type(obj) is dict and set(obj)=={'version','sourceSha','receiptSha256','files'} and type(obj['version']) is int and obj['version']==1 and obj['sourceSha']==source and obj['receiptSha256']==receipt_pin and type(obj['files']) is dict and len(obj['files'])<=MAX_FILES and BASE_FILES|{RECEIPT}<=set(obj['files']),'invalid source manifest')
    total=0
    for name,row in obj['files'].items():
        require(allowed(name) and type(row) is list and len(row)==2 and type(row[0]) is int and 0<row[0]<=MAX_SOURCE and isinstance(row[1],str) and HEX.fullmatch(row[1]),'invalid source file manifest')
        total+=row[0];require(total<=MAX_SOURCE,'source bundle exceeds bound')
    require(obj['files'][RECEIPT][0]<=MAX_RECEIPT and obj['files'][RECEIPT][1]==receipt_pin,'receipt manifest mismatch')
    return obj


def make_bundle(files,source,receipt_pin):
    """Pure source packaging. Caller obtains exact authenticated Git blobs."""
    require(type(files) is dict and all(isinstance(v,bytes) for v in files.values()),'invalid source bundle files')
    manifest=canonical({'version':1,'sourceSha':source,'receiptSha256':receipt_pin,'files':{name:[len(raw),sha(raw)] for name,raw in files.items()}})
    manifest_pin=sha(manifest);verify_manifest(manifest,source,receipt_pin,manifest_pin)
    out=io.BytesIO()
    with tarfile.open(fileobj=out,mode='w',format=tarfile.USTAR_FORMAT) as tar:
        for name,raw in sorted({**files,MANIFEST:manifest}.items()):
            info=tarfile.TarInfo(name);info.size=len(raw);info.mode=0o600;info.mtime=0
            tar.addfile(info,io.BytesIO(raw))
    bundle=out.getvalue();require(0<len(bundle)<=MAX_SOURCE,'source tar exceeds bound')
    return bundle,manifest_pin,sha(bundle)


def private_directory(path):
    path=Path(path);require(os.name=='posix' and path.is_absolute() and path.resolve()==path,'invalid private stage path')
    st=path.lstat();require(stat.S_ISDIR(st.st_mode) and not path.is_symlink() and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o700,'invalid private stage ownership/mode');return path


def private_read(path,ceiling):
    st=path.lstat();require(stat.S_ISREG(st.st_mode) and not path.is_symlink() and st.st_nlink==1 and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o600 and 0<st.st_size<=ceiling,'invalid stage file identity')
    fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
    with os.fdopen(fd,'rb') as f:
        opened=os.fstat(f.fileno());require((opened.st_dev,opened.st_ino,opened.st_size)==(st.st_dev,st.st_ino,st.st_size),'stage file changed')
        raw=f.read(ceiling+1);require(len(raw)==st.st_size,'stage file length changed');return raw


def write_new(path,raw):
    fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW|os.O_CLOEXEC,0o600)
    with os.fdopen(fd,'wb') as f:f.write(raw);f.flush();os.fsync(f.fileno())


def fsync_dir(path):
    fd=os.open(path,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(fd)
    finally:os.close(fd)


def stage_path(root,token):
    require(TOKEN.fullmatch(token),'invalid stage token');root=Path(root)
    require(root.is_absolute() and root.resolve()==root and root.is_dir() and not root.is_symlink(),'invalid fixed deployment root')
    return root/('.release.'+token)


def capability_installed(root):
    """Explicit root-owned immutable marker + pre-created private cache.

    Absence is ordinary disabled. A malformed marker is not a fallback or
    permission. No capability file/directory is ever created here.
    """
    root=Path(root);require(root.is_absolute() and root.resolve()==root and root.is_dir() and not root.is_symlink(),'invalid fixed deployment root')
    marker=root/CAPABILITY_MARKER
    if not marker.exists() and not marker.is_symlink():return False
    st=marker.lstat();require(stat.S_ISREG(st.st_mode) and not marker.is_symlink() and st.st_uid==0 and stat.S_IMODE(st.st_mode)==0o444 and st.st_nlink==1 and st.st_size==len(CAPABILITY_BYTES),'invalid root-owned delta capability marker')
    fd=os.open(marker,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
    with os.fdopen(fd,'rb') as f:
        opened=os.fstat(f.fileno());require((opened.st_dev,opened.st_ino,opened.st_size)==(st.st_dev,st.st_ino,st.st_size),'delta capability marker changed')
        require(f.read(len(CAPABILITY_BYTES)+1)==CAPABILITY_BYTES,'delta capability content mismatch')
    private_directory(root/'.release-transfer-cache');return True


def delta_stages(root):
    # Existing whole-upload mktemp uses eight alphanumerics. Delta's exact
    # 32-hex name fits the existing managed Voice/Presence stage authority.
    return {p.name for p in root.glob('.release.*') if DELTA_STAGE.fullmatch(p.name)} | {p.name for p in root.glob('.release-delta.*')}


def require_no_unresolved(root):
    marker=root/TRANSITION
    require(not marker.exists() and not marker.is_symlink() and not delta_stages(root),'unresolved archive delta transition/stage; operator review required')


def capability(root):
    require_no_unresolved(root)
    return capability_installed(root)


@contextlib.contextmanager
def deploy_lock(root):
    """The same deployment mutex as vps.sh, never held over a slow upload."""
    import fcntl
    root=Path(root);fd=os.open(root/'.deploy.lock',os.O_RDWR|os.O_CREAT|os.O_NOFOLLOW|os.O_CLOEXEC,0o600)
    try:
        st=os.fstat(fd);require(stat.S_ISREG(st.st_mode) and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o600 and st.st_nlink==1 and st.st_size==0,'invalid deployment lock identity')
        fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
        named=(root/'.deploy.lock').lstat();require((named.st_dev,named.st_ino)==(st.st_dev,st.st_ino),'deployment lock path changed')
        yield fd
    finally:os.close(fd)


@contextlib.contextmanager
def inherited_lock9(root,fd):
    """Pass the same already-held original lock description, never reopen."""
    held=os.fstat(fd);named=(root/'.deploy.lock').lstat()
    require(stat.S_ISREG(held.st_mode) and (held.st_dev,held.st_ino)==(named.st_dev,named.st_ino),'inherited deployment lock identity mismatch')
    if fd==9:
        previous=os.get_inheritable(9);os.set_inheritable(9,True)
        try:yield
        finally:os.set_inheritable(9,previous)
        return
    try:os.fstat(9)
    except OSError as exc:require(exc.errno==errno.EBADF,'cannot prove inherited FD9 unused')
    else:raise Invalid('existing FD9 cannot be replaced')
    os.dup2(fd,9,inheritable=True)
    try:yield
    finally:os.close(9)


def transition_bytes(stage,ident):
    require(stage.name=='.release.'+ident['token'],'transition stage mismatch')
    return ('PHARA_ARCHIVE_DELTA_V1\nstage='+stage.name+'\nsource='+ident['sourceSha']+'\nreceipt='+ident['receiptSha256']+'\n').encode('ascii')


def check_transition(root,stage,ident):
    require(private_read(root/TRANSITION,512)==transition_bytes(stage,ident),'archive delta transition marker mismatch')


def safe_remove(stage):
    stage=private_directory(stage)
    require(DELTA_STAGE.fullmatch(stage.name) and shutil.rmtree.avoids_symlink_attacks,'unsafe stage cleanup')
    shutil.rmtree(stage);fsync_dir(stage.parent)


def read_bundle(stream,size,pin):
    require(type(size) is int and 0<size<=MAX_SOURCE,'invalid source bundle size')
    parts=bytearray()
    while len(parts)<size:
        data=stream.read(min(1<<20,size-len(parts)));require(data,'interrupted source bundle');parts.extend(data)
    require(stream.read(1)==b'' and sha(parts)==pin,'source bundle digest/EOF mismatch');return bytes(parts)


def prepare(root,ident,bundle):
    require(len(bundle)<=MAX_SOURCE and sha(bundle)==ident['bundleSha256'],'source bundle digest mismatch')
    with tarfile.open(fileobj=io.BytesIO(bundle),mode='r:') as tar:
        entries=tar.getmembers();names=[e.name for e in entries]
        require(0<len(entries)<=MAX_FILES+1 and len(names)==len(set(names)) and MANIFEST in names and all(e.isfile() and not e.issym() and not e.islnk() and 0<e.size<=MAX_SOURCE and (e.name==MANIFEST or allowed(e.name)) for e in entries),'unsafe source tar inventory')
        raw=tar.extractfile(MANIFEST).read(MAX_SOURCE+1)
        manifest=verify_manifest(raw,ident['sourceSha'],ident['receiptSha256'],ident['manifestSha256'])
        require(set(names)==set(manifest['files'])|{MANIFEST},'source tar file set mismatch')
        data={MANIFEST:raw}
        for name,(size,digest) in manifest['files'].items():
            member=tar.getmember(name);require(member.size==size,'source tar size mismatch')
            body=tar.extractfile(member).read(size+1);require(len(body)==size and sha(body)==digest,'source file digest mismatch');data[name]=body
    stage=stage_path(root,ident['token']);stage.mkdir(mode=0o700,exist_ok=False)
    try:
        private_directory(stage)
        for name,raw in data.items():
            dest=stage/name;dest.parent.mkdir(mode=0o700,parents=True,exist_ok=True)
            write_new(dest,raw)
        write_new(stage/'.transfer.lock',b'lock\n')
        write_new(stage/STATE,canonical({**ident,'created':int(time.time()),'phase':'prepared'}))
        fsync_dir(stage);fsync_dir(root)
        verify_source(stage,ident)
        return stage
    except BaseException:
        safe_remove(stage);raise


def verify_source(stage,ident,archives_allowed=False):
    private_directory(stage)
    raw=private_read(stage/MANIFEST,MAX_SOURCE)
    manifest=verify_manifest(raw,ident['sourceSha'],ident['receiptSha256'],ident['manifestSha256'])
    expected=set(manifest['files'])|{MANIFEST,STATE,'.transfer.lock'}
    if archives_allowed:expected.update(ARCHIVES)
    expected_dirs={str(p) for name in expected for p in PurePosixPath(name).parents if str(p)!='.'}
    actual=set();actual_dirs=set()
    for directory,dirs,files in os.walk(stage,followlinks=False):
        parent=Path(directory);private_directory(parent)
        for name in dirs:
            child=parent/name;private_directory(child);actual_dirs.add(child.relative_to(stage).as_posix())
        for name in files:
            child=parent/name;st=child.lstat()
            require(stat.S_ISREG(st.st_mode) and not child.is_symlink() and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o600 and st.st_nlink==1,'unexpected stage file identity')
            actual.add(child.relative_to(stage).as_posix())
    require(actual==expected and actual_dirs==expected_dirs,'unexpected stage inventory')
    for name,(size,digest) in manifest['files'].items():
        path=stage/name
        require(path.resolve()==path and path.is_relative_to(stage),'source path escaped stage')
        body=private_read(path,MAX_SOURCE);require(len(body)==size and sha(body)==digest,'staged source file changed')
    # Actual source-registered exact maintenance paths, not generic prefix allow.
    result=subprocess.run([sys.executable,'-B','-I',str(stage/'deploy/schema-maintenance-registry.py'),'--archive-paths'],cwd=stage,check=True,stdout=subprocess.PIPE,timeout=15)
    require(len(result.stdout)<=65536,'maintenance registry output too large')
    paths=result.stdout.decode('utf-8').splitlines()
    require(len(paths)==len(set(paths)) and all(MIGRATION.fullmatch(p) or GUARD.fullmatch(p) or QUERY.fullmatch(p) for p in paths) and set(paths)==set(manifest['files'])-BASE_FILES-{RECEIPT},'source registry file set mismatch')
    return manifest


@contextlib.contextmanager
def stage_lock(stage):
    private_directory(stage);import fcntl
    fd=os.open(stage/'.transfer.lock',os.O_RDWR|os.O_NOFOLLOW|os.O_CLOEXEC)
    try:
        st=os.fstat(fd);require(stat.S_ISREG(st.st_mode) and st.st_uid==os.geteuid() and stat.S_IMODE(st.st_mode)==0o600 and st.st_nlink==1 and st.st_size==5,'invalid stage lock')
        fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB);yield
    finally:os.close(fd)


def state(stage,ident,phases,allow_expired=False):
    obj=parse(private_read(stage/STATE,8192))
    require(type(obj) is dict and set(obj)==set(ident)|{'created','phase'} and all(obj[k]==v for k,v in ident.items()) and type(obj['created']) is int and obj['phase'] in phases,'stage state/identity mismatch')
    now=int(time.time());require(allow_expired or 0<=now-obj['created']<=TTL,'stage expired or future-dated')
    return obj


def advance(stage,old,phase):
    tmp=stage/('.state-'+phase);write_new(tmp,canonical({**old,'phase':phase}));os.replace(tmp,stage/STATE);fsync_dir(stage)


def load_delta(stage):
    spec=importlib.util.spec_from_file_location('archive_delta',stage/'deploy/archive-delta-review.py')
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module);return module


def transfer(root,ident,reader,writer):
    stage=stage_path(root,ident['token'])
    with stage_lock(stage):
        old=state(stage,ident,{'prepared'});verify_source(stage,ident);delta=load_delta(stage)
        cache=root/'.release-transfer-cache'
        # Cache open/validation error alone permits full-byte cold fallback.
        # A receiver error after protocol start is never retried in same stage.
        with contextlib.ExitStack() as stack:
            basis=None
            if cache.exists() or cache.is_symlink():
                try:basis=stack.enter_context(delta.open_private_cache(cache))
                except (delta.Invalid,delta.ver.Invalid,OSError,ValueError,TypeError):basis=None
            delta.receiver(stage,ident['sourceSha'],ident['receiptSha256'],reader,writer,basis)
        verify_source(stage,ident,archives_allowed=True);delta.ver.verified_receipt(stage,ident['sourceSha'])
        advance(stage,old,'verified')


def finalize(root,ident,fixture=False):
    stage=stage_path(root,ident['token'])
    with stage_lock(stage):
        old=state(stage,ident,{'verified'});verify_source(stage,ident,archives_allowed=True);delta=load_delta(stage)
        delta.validate_receipt(stage,ident['sourceSha'],ident['receiptSha256']);delta.ver.verified_receipt(stage,ident['sourceSha'])
        # Keep the SAME original open lock description held through vps.
        # FD9 is inherited, no release/reacquire window for other operators.
        with deploy_lock(root) as fd, inherited_lock9(root,fd):
            require(fixture or capability_installed(root),'ordinary delta capability disabled')
            require(delta_stages(root)=={stage.name},'unresolved concurrent delta stage')
            write_new(root/TRANSITION,transition_bytes(stage,ident));fsync_dir(root)
            advance(stage,old,'committing')
            try:
                if fixture:
                    # Execute only the exact existing vps lock-adjacent guard
                    # while the original inherited FD9 and stage lock are held.
                    # No other vps source or service command is invoked.
                    text=(stage/'deploy/vps.sh').read_text()
                    guard=text.split('# BEGIN exact archive-delta transition guard (same existing deployment mutex)',1)[1].split('# END exact archive-delta transition guard',1)[0]
                    prefix='set -euo pipefail\numask 077\ncd -- "$1"\nstage="$2"\ncommit="$3"\nreceipt_sha="$4"\n'
                    subprocess.run(['/bin/bash','-ec',prefix+guard,'--',str(root),str(stage),ident['sourceSha'],ident['receiptSha256']],check=True,timeout=10,pass_fds=(9,))
                    if os.environ.get('PHARA_ARCHIVE_STAGE_FIXTURE_FAIL_AFTER_MARKER')=='1':raise Invalid('synthetic finalize uncertainty after exact marker')
                    advance(stage,old,'fixture-verified');return {'fixtureVerified':True,**ident}
                subprocess.run(['/bin/bash',str(stage/'deploy/vps.sh'),str(stage),ident['sourceSha'],ident['receiptSha256']],check=True,timeout=1800,stdout=sys.stderr,pass_fds=(9,))
            except BaseException:
                advance(stage,old,'uncertain');raise
            advance(stage,old,'committed')
        cache=root/'.release-transfer-cache'
        if cache.exists() and not cache.is_symlink():
            try:delta.retain_after_successful_release(cache,stage,ident['sourceSha'],ident['receiptSha256'])
            except (delta.Invalid,delta.ver.Invalid,OSError,ValueError):print('Archive cache promotion unavailable; release verification unchanged',file=sys.stderr)
        return {'committed':True,**ident}


def cleanup(root,ident):
    stage=stage_path(root,ident['token'])
    with stage_lock(stage):
        old=state(stage,ident,{'prepared','verified','fixture-verified','committed'},allow_expired=True)
        # No cleanup of committing/uncertain state: explicit operator recovery.
        if old['phase'] in ('fixture-verified','committed'):
            with deploy_lock(root):
                check_transition(root,stage,ident)
                safe_remove(stage)
                check_transition(root,stage,ident)
                (root/TRANSITION).unlink();fsync_dir(root)
        else:
            require(not (root/TRANSITION).exists() and not (root/TRANSITION).is_symlink(),'unresolved transition; prewrite cleanup refused')
            safe_remove(stage)


def main():
    p=argparse.ArgumentParser();p.add_argument('op',choices=('capability','prepare','transfer','finalize','cleanup'))
    for name in ('token','source','receipt_pin','manifest_pin','bundle_pin'):p.add_argument(name)
    p.add_argument('--size',type=int);p.add_argument('--fixture-root',type=Path)
    args=p.parse_args();ident=identity(args.token,args.source,args.receipt_pin,args.manifest_pin,args.bundle_pin)
    os.umask(0o077);sys.dont_write_bytecode=True
    if args.fixture_root is not None:
        root=private_directory(args.fixture_root)
        require(os.environ.get('PHARA_ARCHIVE_STAGE_FIXTURE')=='1' and root.parent.parent==Path('/tmp') and root.parent.name.startswith('phara-archive-stage-fixture-') and root.name=='deployment-root','fixture-only root denied')
        fixture=True
    else:root=Path('/opt/phara');fixture=False
    if args.op=='capability':
        require(not fixture,'fixture does not advertise ordinary capability')
        print(canonical({'deltaReady':capability(root),'version':1,**ident}).decode(),flush=True);return
    if not fixture and args.op!='cleanup':require(capability_installed(root),'ordinary delta capability disabled')
    if args.op=='prepare':
        bundle=read_bundle(sys.stdin.buffer,args.size,ident['bundleSha256'])
        with deploy_lock(root):
            require(fixture or capability_installed(root),'ordinary delta capability disabled')
            require_no_unresolved(root)
            prepare(root,ident,bundle)
        print(canonical({'prepared':True,**ident}).decode(),flush=True)
    elif args.op=='transfer':transfer(root,ident,sys.stdin.buffer,sys.stdout.buffer)
    elif args.op=='finalize':print(canonical(finalize(root,ident,fixture)).decode(),flush=True)
    else:cleanup(root,ident);print(canonical({'cleaned':True,**ident}).decode(),flush=True)


if __name__=='__main__':main()
