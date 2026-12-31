#!/usr/bin/env python3
"""Hosted-only real loopback SSH staged archive proof. No install or live keys.

Uses an existing unprivileged sshd and freshly generated synthetic identities
inside one private runner fixture. No production host, account or workflow.
"""
import contextlib
import importlib.util
import os
from pathlib import Path
import pwd
import re
import secrets
import struct
import shlex
import shutil
import socket
import subprocess
import tempfile
import time


def load(name,file):
    spec=importlib.util.spec_from_file_location(name,Path(__file__).with_name(file));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m

sender=load('stage_sender','archive-delta-ssh-review.py')
stage=sender.stage
delta=sender.delta
fixture=load('archive_fixture','test-archive-delta-review.py')


def require(ok,message):
    if not ok:raise AssertionError(message)


def private_write(path,data):
    fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
    with os.fdopen(fd,'wb') as f:f.write(data);f.flush();os.fsync(f.fileno())


def keygen(executable,path):
    subprocess.run([executable,'-q','-t','ed25519','-N','','-C','phara isolated fixture','-f',str(path)],check=True,timeout=10)
    require(path.is_file() and not path.is_symlink() and (path.stat().st_mode&0o777)==0o600,'fixture private key mode invalid')
    pub=path.with_suffix('.pub').read_bytes().split()
    require(len(pub)>=2 and pub[0]==b'ssh-ed25519' and re.fullmatch(rb'[A-Za-z0-9+/=]+',pub[1]),'fixture public key invalid')
    return b' '.join(pub[:2])


def available_port():
    with socket.socket(socket.AF_INET,socket.SOCK_STREAM) as sock:
        sock.bind(('127.0.0.1',0));port=sock.getsockname()[1]
    require(1024<port<=65535,'invalid high loopback port');return port


def owned_listeners(pid):
    # Inspect only sockets belonging to the exact owned daemon PID. Never scan
    # or connect to another listener/host; no unrelated endpoints are printed.
    inodes=set()
    fdroot=Path('/proc')/str(pid)/'fd'
    try:
        for path in fdroot.iterdir():
            try:value=os.readlink(path)
            except FileNotFoundError:continue
            hit=re.fullmatch(r'socket:\[([0-9]+)\]',value)
            if hit:inodes.add(hit[1])
    except FileNotFoundError:return []
    found=[]
    for suffix in ('tcp','tcp6'):
        for line in (Path('/proc/net')/suffix).read_text().splitlines()[1:]:
            parts=line.split()
            if len(parts)>9 and parts[3]=='0A' and parts[9] in inodes:
                found.append((suffix,parts[1]))
    return found


@contextlib.contextmanager
def ssh_fixture(root):
    sshd=Path('/usr/sbin/sshd');ssh=shutil.which('ssh');gen=shutil.which('ssh-keygen')
    require(sshd.is_file() and os.access(sshd,os.X_OK) and ssh and gen,'BLOCKED: existing OpenSSH server/client/keygen unavailable; no install permitted')
    require(os.geteuid()!=0,'unprivileged existing runner user required')
    user=pwd.getpwuid(os.geteuid()).pw_name
    require(re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_-]{0,63}',user),'existing runner account name unsupported')
    # StrictModes checks absolute authorized_keys ancestors. Keep ephemeral
    # SSH keys/config under the existing runner home temp, not world-writable
    # /tmp; the separate private stage fixture remains under /tmp by design.
    home=Path(pwd.getpwuid(os.geteuid()).pw_dir).resolve()
    runner_temp=Path(os.environ['RUNNER_TEMP']).resolve()
    require(runner_temp.is_dir() and runner_temp.is_relative_to(home),'existing runner temp outside account home; no StrictModes weakening')
    for directory in (runner_temp,*[p for p in runner_temp.parents if p.is_relative_to(home)]):
        st=directory.stat();require(st.st_uid in (0,os.geteuid()) and not st.st_mode&0o022,'unsafe existing SSH temp ancestor')
    with tempfile.TemporaryDirectory(prefix='phara-ssh-loopback-',dir=runner_temp) as ssh_tmp:
        temp=Path(ssh_tmp).resolve();require(temp.parent==runner_temp and temp.name.startswith('phara-ssh-loopback-'),'invalid private SSH fixture root')
        host=temp/'host';client=temp/'client';denied=temp/'denied'
        host_public=keygen(gen,host);client_public=keygen(gen,client);denied_public=keygen(gen,denied)
        port=available_port()
        auth=temp/'authorized_keys';known=temp/'known_hosts';wrong=temp/'wrong_hosts';conf=temp/'sshd_config';log=temp/'sshd.log'
        private_write(auth,b'from="127.0.0.1",restrict '+client_public+b'\n')
        prefix=f'[127.0.0.1]:{port} '.encode('ascii')
        private_write(known,prefix+host_public+b'\n');private_write(wrong,prefix+denied_public+b'\n')
        config=f'''Port {port}
    AddressFamily inet
    ListenAddress 127.0.0.1
    HostKey {host}
    HostKeyAlgorithms ssh-ed25519
    PubkeyAcceptedAlgorithms ssh-ed25519
    PidFile {temp/'sshd.pid'}
    AuthorizedKeysFile {auth}
    AuthenticationMethods publickey
    PubkeyAuthentication yes
    PasswordAuthentication no
    KbdInteractiveAuthentication no
    PermitRootLogin no
    PermitEmptyPasswords no
    AllowUsers {user}
    UsePAM no
    StrictModes yes
    PermitTTY no
    AllowTcpForwarding no
    AllowAgentForwarding no
    AllowStreamLocalForwarding no
    X11Forwarding no
    PermitTunnel no
    GatewayPorts no
    DisableForwarding yes
    PermitUserEnvironment no
    PermitUserRC no
    UseDNS no
    PrintMotd no
    PrintLastLog no
    Banner none
    LogLevel VERBOSE
    SetEnv PHARA_ARCHIVE_STAGE_FIXTURE=1
    '''
        private_write(conf,config.encode('ascii'))
        # Existing unprivileged sshd must accept the exact fixture config without
        # any runtime directory/account/system changes. Fail rather than sudo.
        checked=subprocess.run([str(sshd),'-t','-f',str(conf)],stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=10)
        if checked.returncode:
            print('BLOCKED: existing unprivileged sshd config preflight failed:',checked.stderr[-2048:].decode(errors='replace'))
            raise AssertionError('no sshd install or system change permitted')
        resolved=subprocess.run([str(sshd),'-T','-f',str(conf)],check=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=10).stdout.decode().splitlines()
        require(f'listenaddress 127.0.0.1:{port}' in resolved and all(x==f'listenaddress 127.0.0.1:{port}' for x in resolved if x.startswith('listenaddress ')),'sshd listener config differs')
        for expected in ('passwordauthentication no','kbdinteractiveauthentication no','permitrootlogin no','pubkeyauthentication yes','authenticationmethods publickey','disableforwarding yes','permittty no','setenv PHARA_ARCHIVE_STAGE_FIXTURE=1'):
            require(expected in resolved,'sshd resolved policy differs: '+expected)
        proc=None
        try:
            with log.open('xb') as output:
                proc=subprocess.Popen([str(sshd),'-D','-e','-f',str(conf)],stdin=subprocess.DEVNULL,stdout=output,stderr=output)
                expected=[('tcp',f'0100007F:{port:04X}')]
                for _ in range(50):
                    require(proc.poll() is None,'unprivileged fixture sshd exited')
                    actual=owned_listeners(proc.pid)
                    if actual:
                        require(actual==expected,'unexpected owned SSH listener');break
                    time.sleep(.1)
                else:raise AssertionError('owned loopback sshd listener not established')
                yield user,port,client,denied,known,wrong
        except BaseException:
            if log.exists():
                # Bounded synthetic daemon diagnostic; never key material or system logs.
                with log.open('rb') as diagnostic:
                    diagnostic.seek(max(0,log.stat().st_size-4096))
                    print('Fixture sshd diagnostic:',diagnostic.read(4096).decode(errors='replace'))
            raise
        finally:
            if proc is not None:
                if proc.poll() is None:proc.terminate()
                try:proc.wait(timeout=10)
                except subprocess.TimeoutExpired:proc.kill();proc.wait(timeout=10)
                require(proc.poll() is not None,'owned sshd cleanup failed')

    require(not temp.exists(),'owned synthetic SSH key directory cleanup failed')


class LoopbackTransport(sender.SshTransport):
    def __init__(self,user,port,key,known,bootstrap,root,tamper=None):
        super().__init__('127.0.0.1',user,port,key,known,bootstrap)
        self.root=root;self.tamper=tamper;self.ops=[];self.last_ident=None
    def argv(self,op,ident,size=None):
        argv=super().argv(op,ident,size)
        # Only this synthetic fixture appends the explicit native temporary
        # root. Ordinary SshTransport cannot send any fixture path/flag.
        argv[-1]=shlex.join(sender.operation_args(self.bootstrap,op,ident,size)+['--fixture-root',str(self.root)])
        return argv
    def start(self,op,ident,size=None):
        self.ops.append(op);self.last_ident=ident
        if self.tamper==op:
            path=stage.stage_path(self.root,ident['token'])/'deploy/vps.sh';path.write_bytes(b'changed source')
        return subprocess.Popen(self.argv(op,ident,size),stdin=subprocess.PIPE,stdout=subprocess.PIPE)


def no_stage(root):require(not list(root.glob('.release-delta.*')),'fixture stage not cleaned')


def refused_connection(transport,ident,bundle,marker):
    env={**os.environ,'LC_ALL':'C'}
    proc=subprocess.run(transport.argv('prepare',ident,len(bundle)),input=bundle,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=20,env=env)
    require(proc.returncode==255 and not proc.stdout and marker in proc.stderr,'SSH authentication refusal not proven: '+proc.stderr[-1024:].decode(errors='replace'))
    no_stage(transport.root)


def bad_transfer(transport,artifact,source,pin,bundle,manifest,bundle_pin,mode):
    ident=stage.identity(secrets.token_hex(16),source,pin,manifest,bundle_pin)
    require(sender.control(transport,'prepare',ident,bundle)=={'prepared':True,**ident},'bad transfer stage prepare failed')
    with sender.bounded_process(transport.start('transfer',ident),20) as proc:
        proposed=delta.make_manifest(artifact,source,pin);delta.send_json(proc.stdin,proposed)
        request=delta.recv_json(proc.stdout);require(request['missing'] and request['missing'][0]==0,'unexpected cold missing list')
        if mode=='corrupt':
            size=proposed['archives'][0]['chunks'][0][0]
            delta.write_all(proc.stdin,struct.pack('!II',0,size));delta.write_all(proc.stdin,b'X'*size)
        proc.stdin.close()
        require(proc.stdout.read(1)==b'' and proc.wait(timeout=10)!=0,'corrupt/interrupted real SSH transfer accepted')
    path=stage.stage_path(transport.root,ident['token']);require(stage.state(path,ident,{'prepared'})['phase']=='prepared','failed SSH transfer advanced stage')
    require(not any((path/name).exists() for name in stage.ARCHIVES),'failed SSH transfer retained archive')
    require(sender.control(transport,'cleanup',ident)=={'cleaned':True,**ident},'failed SSH exact cleanup failed');no_stage(transport.root)


def main():
    require(os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('CI')=='true' and os.environ.get('PHARA_ARCHIVE_SSH_LOOPBACK')=='1','explicit hosted isolated SSH fixture required')
    require(os.environ.get('GITHUB_REF')=='refs/heads/review/deploy-archive-delta-ssh-loopback' and os.environ.get('GITHUB_SHA')==os.environ.get('PHARA_REVIEW_SHA'),'exact named review source required')
    source=subprocess.check_output(['git','rev-parse','HEAD'],text=True).strip();require(source==os.environ['PHARA_REVIEW_SHA'] and not subprocess.check_output(['git','status','--porcelain']),'review checkout changed')
    repo=Path.cwd().resolve()
    # This exact native /tmp prefix is accepted only by fixture-only remote CLI.
    with tempfile.TemporaryDirectory(prefix='phara-archive-stage-fixture-',dir='/tmp') as tmp:
        root=Path(tmp).resolve();require(root.parent==Path('/tmp') and root.name.startswith('phara-archive-stage-fixture-'),'invalid temporary fixture root')
        deploy=root/'deployment-root';deploy.mkdir(mode=0o700);artifact=root/'artifact';artifact.mkdir(mode=0o700)
        pin=fixture.stage_fixture(artifact,source)
        bundle,manifest,bundle_pin,bootstrap=sender.make_git_bundle(repo,artifact,source,pin)
        with ssh_fixture(root) as (user,port,key,denied,known,wrong):
            def transport(tamper=None):return LoopbackTransport(user,port,key,known,bootstrap,deploy,tamper)
            def run(t,check=lambda:source):return sender.orchestrate(t,artifact,source,pin,bundle,manifest,bundle_pin,check,fixture=True)
            ident=stage.identity('a'*32,source,pin,manifest,bundle_pin)
            refused_connection(LoopbackTransport(user,port,key,wrong,bootstrap,deploy),ident,bundle,b'Host key verification failed')
            refused_connection(LoopbackTransport(user,port,denied,known,bootstrap,deploy),ident,bundle,b'Permission denied (publickey)')
            t=transport();cold=run(t);require(t.ops==['prepare','transfer','finalize','cleanup'],'cold SSH phase mismatch')
            total=sum((artifact/name).stat().st_size for _,name in delta.NAMES);require(cold==total,'cold SSH did not send exact pair');no_stage(deploy)
            for mode in ('interrupt','corrupt'):bad_transfer(transport(),artifact,source,pin,bundle,manifest,bundle_pin,mode)
            cache=deploy/'.release-transfer-cache';cache.mkdir(mode=0o700)
            delta.retain_after_successful_release(cache,artifact,source,pin)
            t=transport();warm=run(t);require(warm==0 and t.ops==['prepare','transfer','finalize','cleanup'],'warm SSH exact reuse failed');no_stage(deploy)
            # Unsafe cache falls cold before any stage finalization, not bypass.
            extra=cache/'unexpected';extra.write_bytes(b'fixture');extra.chmod(0o600)
            t=transport();require(run(t)==total,'unsafe cache did not fall cold');no_stage(deploy);extra.unlink()
            t=transport();values=iter([source,'f'*64])
            try:run(t,lambda:next(values))
            except sender.PrewriteFailure as exc:require(not exc.safe_full_fallback and t.ops==['prepare','transfer','cleanup'],'superseded SSH source allowed fallback/finalize')
            else:raise AssertionError('superseded source reached finalization')
            no_stage(deploy)
            t=transport('transfer')
            try:run(t)
            except sender.PrewriteFailure as exc:require(exc.safe_full_fallback and t.ops==['prepare','transfer','cleanup'],'prewrite SSH cleanup/fallback mismatch')
            else:raise AssertionError('tampered source reached finalization')
            no_stage(deploy)
            t=transport('finalize')
            try:run(t)
            except sender.UncertainRelease:require(t.ops==['prepare','transfer','finalize'],'finalize uncertainty retried or cleaned')
            else:raise AssertionError('tampered finalize accepted')
            path=stage.stage_path(deploy,t.last_ident['token']);require(stage.state(path,t.last_ident,{'verified'})['phase']=='verified','uncertain fixture stage not retained')
            # Explicit fixture operator cleanup only, never automatic fallback.
            require(sender.control(t,'cleanup',t.last_ident)=={'cleaned':True,**t.last_ident},'uncertain fixture cleanup failed');no_stage(deploy)
            print(f'PASS genuine pinned loopback SSH cold={cold} warm={warm} source={len(bundle)}; host/identity refusal, corruption/interruption, unsafe cache, superseded/prewrite/finalize boundaries')
    require(not root.exists(),'owned SSH fixture root cleanup failed')
    print('PASS exact loopback daemon/key/stage cleanup')


if __name__=='__main__':main()
