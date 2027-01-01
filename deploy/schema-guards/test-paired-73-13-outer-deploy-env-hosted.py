#!/usr/bin/env python3
"""Actual isolated Linux root→nonroot fork HOME fixture, never /opt/phara.
Synthetic alias only for local disposable UID's account name; actual UID/GID,
real home, inherited flock FD9 and subprocess environments are observed.
"""
import fcntl,hashlib,importlib.util,os,pathlib,pwd,re,stat,sys,tempfile,types
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent;ROOT=HERE.parents[1]
class Refused(RuntimeError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def load(name,b,p):
 m=types.ModuleType(name);m.__file__=str(p);sys.modules[name]=m;exec(compile(b,str(p),'exec'),m.__dict__);return m
def source(path,pin):
 b=path.read_bytes();need(hashlib.sha256(b).hexdigest()==pin,'fixture-source-pin');return b

def main():
 need(sys.platform=='linux' and os.geteuid()==0 and sys.flags.isolated and os.environ.get('PHARA_OUTER_DEPLOY_ENV_SYNTHETIC')=='1' and not pathlib.Path('/opt/phara').exists(),'fixture-only-local-root');owner=int(os.environ['PHARA_BROKER_FIXTURE_UID']);u=pwd.getpwuid(owner);need(owner>0 and u.pw_gid>0,'fixture-nonroot');home=pathlib.Path(u.pw_dir);need(home.is_dir() and home.resolve()==home and home.stat().st_uid==owner and not home.stat().st_mode&0o022,'fixture-real-home')
 op=HERE/'paired-73-13-outer-root-review.py';outer=load('fixture_outer',source(op,'19ef81416bdcb5aa6c883d225a15d4105f854cfed477291e279b48c7fc960d26'),op);vp=ROOT/'deploy/voice-regular-managed-executor.py';voice_raw=source(vp,'31534e9bae998e7414667a60455dc10a2ff52d237d6a761552b04ee9c2ac4130');rp=ROOT/'deploy/schema-maintenance-runner.py';runner_raw=source(rp,'2534bfc4ece189986263578344dcb0a51c30462b509842414d943f471cb997bf')
 with tempfile.TemporaryDirectory(prefix='phara-deployenv-fixture-',dir='/tmp') as tmp:
  t=pathlib.Path(tmp);need(t.parent==pathlib.Path('/tmp'),'fixture-temp');os.chown(t,owner,u.pw_gid);t.chmod(0o700);lock=t/'lock';lock.write_bytes(b'fixture');lock.chmod(0o600);os.chown(lock,owner,u.pw_gid);fd=os.open(lock,os.O_RDWR|os.O_NOFOLLOW);fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
  if fd!=9:os.dup2(fd,9,inheritable=True);os.close(fd)
  else:os.set_inheritable(9,True)
  a=os.fstat(9);os.environ['HOME']='/root';pid=os.fork()
  if pid==0:
   status=1
   try:
    os.initgroups(u.pw_name,u.pw_gid);os.setgid(u.pw_gid);os.setuid(owner);need(os.getuid()==os.geteuid()==owner and os.getgid()==os.getegid()==u.pw_gid,'fixture-actual-drop');os.environ.update({'HOME':'/root','USER':'root','LOGNAME':'root','SUDO_USER':'fixture-contamination','SUDO_UID':'0','DOCKER_CONFIG':'/root/.docker','PYTHONPATH':'/root/fixture','OTHER_PRIVATE_FIXTURE':'not-for-output'});need(pathlib.Path.home()==pathlib.Path('/root'),'fixture-inherited-root-home');wrong=load('fixture_voice_wrong',voice_raw,vp);need(wrong.DIRECT['HOME']=='/root','fixture-wrong-actual-voice-import')
    # Only alias the fixture account name to avoid creating a Linux user.
    alias=types.SimpleNamespace(pw_name='phara-deploy',pw_uid=owner,pw_gid=u.pw_gid,pw_dir=u.pw_dir)
    with patch.object(pwd,'getpwuid',return_value=alias):need(outer.normalize_child_environment(owner),'fixture-normalize')
    need(pathlib.Path.home()==home and os.environ['HOME']==str(home) and set(os.environ)=={'PATH','HOME','USER','LOGNAME','LANG','LC_ALL','DOCKER_HOST'},'fixture-clean-environment');b=os.fstat(9);need((a.st_dev,a.st_ino)==(b.st_dev,b.st_ino),'fixture-inherited-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
    voice=load('fixture_voice_correct',voice_raw,vp);runner=load('fixture_runner_correct',runner_raw,rp);voice.ROOT=t;runner.ROOT=t;need(voice.DIRECT['HOME']==str(home),'fixture-voice-direct-home');probe='import pathlib,os;assert pathlib.Path.home()==pathlib.Path(os.environ["HOME"]);assert os.environ["HOME"]!="/root";assert os.environ["DOCKER_HOST"]=="unix:///var/run/docker.sock";assert "DOCKER_CONFIG" not in os.environ;print("PASS actual subprocess HOME")';out=voice.run('/usr/bin/python3','-IB','-c',probe).stdout;need(out==b'PASS actual subprocess HOME\n','fixture-voice-subprocess');out=runner.run(['/usr/bin/python3','-IB','-c',probe+';os.fstat(9)']);need(out==b'PASS actual subprocess HOME\n','fixture-runner-subprocess-fd9');status=0
   except Exception as e:
    # only fixture fixed labels or class; never environment/path/user contents
    label=str(e) if isinstance(e,Refused) and re.fullmatch('fixture-[a-z0-9-]+',str(e)) else type(e).__name__;print('FIXTURE_REFUSED '+label,flush=True)
   finally:os._exit(status)
  _,status=os.waitpid(pid,0);os.close(9);need(os.WIFEXITED(status) and os.WEXITSTATUS(status)==0,'fixture-child-refused');need(os.environ['HOME']=='/root','fixture-parent-home-preserved')
 print('PASS actual isolated root-to-deploy UID/GID drop, wrong inherited HOME reproduced, normalized real passwd HOME before voice and runner imports, exact subprocess HOME/FD9, root env unchanged',flush=True)
if __name__=='__main__':
 try:main()
 except Exception as e:sys.exit('FIXTURE_REFUSED '+(str(e) if isinstance(e,Refused) and re.fullmatch('fixture-[a-z0-9-]+',str(e)) else type(e).__name__))
