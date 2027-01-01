"""Review-only root/deploy process handoff under one original FD9.
No CLI/no privilege acquisition. Explicit executable acceptance remains closed
in binding module. Caller must be exact trusted root wrapper source, not a
user-writable dynamic import or arbitrary external command.
"""
import hashlib,json,os,pathlib,re,socket,stat,sys
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');MAX=262144
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(items):
    out={}
    for k,v in items:need(k not in out,'launch-duplicate-json');out[k]=v
    return out
def read(stream):
    raw=stream.readline(MAX+1);need(type(raw) is bytes and 0<len(raw)<=MAX and raw.endswith(b'\n'),'launch-frame-bound');v=json.loads(raw,object_pairs_hook=unique);need(type(v) is dict and canonical(v)+b'\n'==raw,'launch-canonical-frame');return v
def write(stream,v):
    raw=canonical(v)+b'\n';need(len(raw)<=MAX,'launch-frame-bound');stream.write(raw);stream.flush()
def verify_prepared(value):
    need(type(value) is dict and set(value)=={'plan','oldPresence','oldVoice','oldMessengerEnabledSHA256','artifactSHA256','targetSourceSHA256','controllerSHA256','stage','ingressInterruption','voiceInterruption'} and value['oldPresence']['schema']==value['oldVoice']['schema']=={'workspace':72,'messenger':11} and value['ingressInterruption'] is True and value['voiceInterruption'] is True and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',value['stage']),'launch-exact-prepared-shape');return sha(canonical(value))
def root_lock(owner):
    import fcntl
    need(os.geteuid()==0 and ROOT.resolve(strict=True)==ROOT and ROOT.stat().st_uid==owner and type(owner) is int and owner>0,'launch-root-host-owner');p=ROOT/'.deploy.lock';s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600,'launch-original-lock-file')
    try:existing=os.fstat(9)
    except OSError:existing=None
    if existing is not None:
        need((existing.st_dev,existing.st_ino)==(s.st_dev,s.st_ino),'launch-other-fd9-refused');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB);os.set_inheritable(9,True);return
    fd=os.open(p,os.O_RDWR|os.O_NOFOLLOW)
    try:
        a=os.fstat(fd);need((a.st_dev,a.st_ino)==(s.st_dev,s.st_ino),'launch-lock-inode');fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
        if fd!=9:os.dup2(fd,9,inheritable=True)
        else:os.set_inheritable(9,True)
    finally:
        if fd!=9:os.close(fd)
def launch(binding,broker,root_hold,hold_module,acceptance,owner,prepare_child,run_child,confirm_root):
    # Closed by source-reviewed acceptance pin until entire actual operation
    # is reviewed. No direct sudo command or production callable in root shell.
    binding.acceptance_gate(acceptance);need(sys.platform=='linux' and os.geteuid()==0,'launch-linux-root-only');root_lock(owner)
    import pwd
    user=pwd.getpwuid(owner);need(user.pw_uid==owner and user.pw_gid>0 and user.pw_name=='phara-deploy','launch-exact-deploy-owner');parent,child=broker.channel();pid=os.fork()
    if pid==0:
        parent.close();status=1
        try:
            os.initgroups(user.pw_name,user.pw_gid);os.setgid(user.pw_gid);os.setuid(owner);need(os.geteuid()==owner and os.getuid()==owner and os.getegid()==user.pw_gid,'launch-drop-privileges');os.chdir(ROOT);prepared=prepare_child();digest=verify_prepared(prepared)
            with child.makefile('rwb',buffering=0) as stream:
                write(stream,{'prepared':prepared,'approvalSHA256':digest});decision=read(stream);need(decision=={'approvalSHA256':digest,'approved':True},'launch-root-approval-refused')
            client=broker.Client(child)
            try:result=run_child(prepared,digest,client);need(type(result) is dict and result.get('status')=='target-ready-markers-cleared','launch-child-result');status=0
            finally:client.close()
        except Exception:pass
        finally:os._exit(status)
    child.close()
    try:
        with parent.makefile('rwb',buffering=0) as stream:
            msg=read(stream);need(set(msg)=={'prepared','approvalSHA256'},'launch-prepared-frame');prepared=msg['prepared'];digest=verify_prepared(prepared);need(digest==msg['approvalSHA256'] and confirm_root('exact-paired-maintenance-and-interruption',prepared,digest)==digest,'launch-explicit-root-approval');write(stream,{'approvalSHA256':digest,'approved':True})
        transport=root_hold.Transport(hold_module,owner,digest,prepared);broker.serve(parent,transport)
    finally:
        parent.close();_,status=os.waitpid(pid,0);os.close(9)
    need(os.WIFEXITED(status) and os.WEXITSTATUS(status)==0,'launch-sticky-recovery-required');return {'status':'target-ready-markers-cleared'}
