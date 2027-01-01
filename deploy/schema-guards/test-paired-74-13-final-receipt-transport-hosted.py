#!/usr/bin/env python3
"""Actual synthetic bind-mode regression on a fresh isolated hosted Linux runner.
No application containers, databases, keys, live network, source stage, or
production paths. Root is used only for the disposable permission fixture.
"""
import argparse,hashlib,importlib.util,json,os,pathlib,re,secrets,stat,subprocess,sys,tempfile,types
HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[1]
PIN='f075bb7d6a867146293646635fb9d86e628c4abcbaf033b228e26ab56a09c92f'
OLD='e18d3d6276430d857f4da5ea544a117c699c8311bf9115a0125b35cc63cd0e06'
TARGET='c5d693a358b6bb33d6e3a6de71f78bc106147a8c91c770c4a1755544d0770505'
def need(ok,r):
    if not ok:raise RuntimeError(r)
def run(*a,check=True):
    p=subprocess.run(a,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60,check=False)
    if check:need(p.returncode==0,'synthetic-fixed-command-refused')
    return p
def docker(*a,check=True):return run('/usr/bin/docker',*a,check=check)
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,HERE/file);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
def main():
    need(sys.platform=='linux' and os.geteuid()==0 and os.getegid()==0 and os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('PHARA_RECEIPT_TRANSPORT_SYNTHETIC')=='1','hosted-root-synthetic-only')
    need(not os.path.lexists('/opt/phara') and not any(os.environ.get(k) for k in ('DOCKER_HOST','DOCKER_CONTEXT','SSH_AUTH_SOCK')),'no-production-or-foreign-context')
    need(docker('context','show').stdout.strip()==b'default' and docker('context','inspect','default','--format','{{.Endpoints.docker.Host}}').stdout.strip()==b'unix:///var/run/docker.sock' and not docker('ps','-q').stdout.strip(),'fresh-local-daemon')
    p=argparse.ArgumentParser()
    p.add_argument('--old-image',required=True);p.add_argument('--target-image',required=True);a=p.parse_args()
    ids={'old':a.old_image,'target':a.target_image}
    for v in ids.values():need(re.fullmatch('sha256:[a-f0-9]{64}',v) is not None,'image-id')
    need(ids['old']!=ids['target'] and ids['target']=='sha256:ead7ce1e76fa66a71eab376b5a3aabf196e15d670ce2dad1518ad9d6335d1686','independent-exact-official-target-image')
    b=load('receipt_transport_actual','paired-73-13-backup-only.py');outer=load('receipt_outer_actual','paired-73-13-outer-root-review.py')
    need(outer.REVIEWED_ROOT_ACCEPTANCE_SHA256 is None and outer.REVIEWED_STAGE_MANIFEST_SHA256 is None and outer.REVIEWED_ROOT_BUNDLE_SHA256 is None,'production-admission-closed')
    raw=run('/usr/bin/git','-c','safe.directory='+str(ROOT),'-C',str(ROOT),'show',TARGET+':deploy/schema-backup-receipt.py').stdout
    need(len(raw)==5978 and hashlib.sha256(raw).hexdigest()==PIN,'exact-receipt-source')
    versions={'old':OLD,'target':TARGET}
    images={}
    class Runner:
        def image_pin(self,tag,image):
            need(docker('image','inspect','--format','{{.Id}}',tag).stdout.decode().strip()==image,'image-tag-drift')
        def view(self,k,i,key):
            need(k=='image' and i in ids.values() and key in ('.Config.User','.Config.Volumes'),'fixture-image-view')
            return json.loads(docker('image','inspect','--format','{{json '+key+'}}',i).stdout)
        def docker(self,*args,**kwargs):
            need(args[0]=='run' and '--network' in args and args[args.index('--network')+1]=='none' and '--read-only' in args and '--user' in args and args[args.index('--user')+1]=='10001:10001' and not any(x in args for x in ('--env-file','-e','--privileged','--cap-add')),'fixture-only-probe-command')
            return docker(*args).stdout
    runner=Runner()
    for side,revision in versions.items():
        tag='phara-backup:'+revision;image=ids[side]
        runner.image_pin(tag,image)
        need(docker('image','inspect','--format','{{index .Config.Labels "org.opencontainers.image.revision"}}',image).stdout.decode().strip()==revision and runner.view('image',image,'.Config.User')=='10001:10001','reviewed-image-identity')
        images[side]={k:{'tag':tag,'image':image} for k in ('workspace','messenger')}
    # No actual /opt/phara stage is created. The stage identifier only drives
    # the exact root transport path; the old file is a disposable UID1001 inode.
    stage=pathlib.Path('/opt/phara/.release.fixture'+secrets.token_hex(8))
    entry={'bytes':len(raw),'sha256':PIN};path=b.receipt_path(str(stage),PIN)
    old_dir=pathlib.Path(tempfile.mkdtemp(prefix='phara-receipt-mode-fixture-',dir='/run'))
    old_path=old_dir/'schema-backup-receipt.py';created=None;old_inode=None;success=False
    try:
        os.chmod(old_dir,0o711)
        fd=os.open(old_path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
        try:
            with os.fdopen(fd,'wb',closefd=False) as out:out.write(raw);out.flush();os.fsync(fd)
            os.fchown(fd,1001,1001);os.fchmod(fd,0o600);os.fsync(fd);st=os.fstat(fd);old_inode=(st.st_dev,st.st_ino)
        finally:os.close(fd)
        def read_source(p):
            need(p==stage/b.RECEIPT_SOURCE,'fixture-source-path')
            fd=os.open(old_path,os.O_RDONLY|os.O_NOFOLLOW)
            try:
                s=os.fstat(fd);need((s.st_dev,s.st_ino)==old_inode and s.st_uid==1001 and s.st_gid==1001 and stat.S_IMODE(s.st_mode)==0o600,'fixture-original-mode')
                with os.fdopen(fd,'rb',closefd=False) as f:return f.read(1<<20)
            finally:os.close(fd)
        host=types.SimpleNamespace(stage=stage,manifest={'files':{b.RECEIPT_SOURCE:PIN}},read_source=read_source,host=types.SimpleNamespace(lock=lambda:None),runner=runner)
        need(outer.install_receipt_transport(stage,entry,raw) is True,'actual-root-copy')
        st=path.lstat();created=(st.st_dev,st.st_ino)
        identity=b.receipt_identity(host)
        # Reproduce the original failing bind under both exact UID10001 backup
        # images. The only command difference is old source inode mode/owner.
        for image in ids.values():
            command=list(b.receipt_probe_command(identity,image))
            i=command.index('--mount')+1
            command[i]='type=bind,source='+str(old_path)+',target=/opt/phara/schema-backup-receipt.py,readonly'
            result=docker(*command,check=False)
            need(result.returncode!=0 and result.returncode not in (125,126,127) and (b'PermissionError' in result.stderr or b'Errno 13' in result.stderr),'fixture-original-bind-failure-not-permission')
        print('PASS old UID1001:1001 0600 receipt bind denied to UID10001 in both exact backup images',flush=True)
        # The real deploy UID may read and independently authenticate the
        # root-owned transport but cannot write either file or parent.
        pid=os.fork()
        if pid==0:
            try:
                os.setgroups([]);os.setgid(1001);os.setuid(1001)
                need(b.receipt_identity(host)==identity and not os.access(path,os.W_OK) and not os.access(path.parent,os.W_OK),'fixture-child-boundary')
            except BaseException:os._exit(1)
            os._exit(0)
        _,result=os.waitpid(pid,0);need(os.WIFEXITED(result) and os.WEXITSTATUS(result)==0,'actual-deploy-child-read-only-validation')
        pin=b.preflight_receipt_transport(host,images)
        need(b.verify_receipt_preflight(host,images,pin) and b.verified_receipt(host)==identity,'actual-new-copy-witness')
        print('PASS root-owned 0444 exact read-only bind read/hash/compile by UID10001 in both pinned images; actual UID1001 witness recheck',flush=True)
        try:outer.install_receipt_transport(stage,entry,raw)
        except outer.Refused:pass
        else:raise RuntimeError('fixture-copy-collision-admitted')
        # Mutations below are exclusively inside this disposable root-owned
        # fixture and are rejected by the same live-read-only verifier.
        os.chmod(path,0o644)
        try:b.verified_receipt(host)
        except b.Refused:pass
        else:raise RuntimeError('fixture-writable-copy-admitted')
        os.chmod(path,0o444)
        link=path.parent/'fixture-hardlink';os.link(path,link)
        try:
            try:b.verified_receipt(host)
            except b.Refused:pass
            else:raise RuntimeError('fixture-hardlink-admitted')
        finally:link.unlink()
        need(b.verified_receipt(host)==identity and (old_path.lstat().st_dev,old_path.lstat().st_ino)==old_inode and stat.S_IMODE(old_path.lstat().st_mode)==0o600 and hashlib.sha256(old_path.read_bytes()).hexdigest()==PIN,'fixture-old-stage-unchanged')
        print('PASS exact collision, writable copy, hardlink refusal; original 0600 staged inode and bytes unchanged',flush=True)
        success=True
    finally:
        if created is not None:
            s=path.lstat();need((s.st_dev,s.st_ino)==created and path.resolve(strict=True)==path and path.parent.parent==pathlib.Path('/run'),'fixture-owned-copy-cleanup')
            path.unlink();path.parent.rmdir()
        if old_inode is not None:
            s=old_path.lstat();need((s.st_dev,s.st_ino)==old_inode and old_path.parent==old_dir and old_dir.parent==pathlib.Path('/run'),'fixture-owned-old-cleanup')
            old_path.unlink()
        old_dir.rmdir()
    need(success and not os.path.lexists(path.parent) and not os.path.lexists(old_dir) and not docker('ps','-q').stdout.strip(),'fixture-cleanup')
    print('PASS disposable receipt transport fixture cleanup; no production action',flush=True)
if __name__=='__main__':main()
