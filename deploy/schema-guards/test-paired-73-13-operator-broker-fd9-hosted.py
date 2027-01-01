#!/usr/bin/env python3
"""Actual hosted fork, privilege drop and original flock/socketpair proof.
Synthetic directory and fake hold transport only; no Docker, nft or real path.
Real packet hold and DB/media/restore proofs are separate hosted jobs.
"""
import fcntl,importlib.util,os,pathlib,pwd,re,stat,sys,tempfile
HERE=pathlib.Path(__file__).resolve().parent
def load(name):
 s=importlib.util.spec_from_file_location(name,HERE/(name+'.py'));m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
launcher=load('paired-73-13-operator-launch');broker=load('paired-73-13-operator-root-broker');binding=load('paired-73-13-operator-binding')
P='a'*64;K='b'*64
def need(ok,r):
 if not ok:raise RuntimeError(r)
def main():
 need(os.geteuid()==0 and os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted' and os.environ.get('PHARA_BROKER_FD9_SYNTHETIC')=='1' and not pathlib.Path('/opt/phara').exists(),'fixture-hosted-root-only');owner=int(os.environ['PHARA_BROKER_FIXTURE_UID']);need(owner>0,'fixture-nonroot-owner');user=pwd.getpwuid(owner);need(user.pw_gid>0,'fixture-nonroot-group');
 with tempfile.TemporaryDirectory(prefix='phara-broker-fd9-',dir='/tmp') as tmp:
  root=pathlib.Path(tmp);need(root.parent==pathlib.Path('/tmp') and re.fullmatch('phara-broker-fd9-[a-zA-Z0-9_]+',root.name),'fixture-path-boundary');os.chown(root,owner,user.pw_gid);root.chmod(0o700);lock=root/'.deploy.lock';lock.write_bytes(b'fixture');lock.chmod(0o600);os.chown(lock,owner,user.pw_gid);launcher.ROOT=root;launcher.root_lock(owner);a=os.fstat(9);need((a.st_dev,a.st_ino)==(lock.stat().st_dev,lock.stat().st_ino),'fixture-root-original-fd9')
  # Independent open description cannot acquire same lock while original held.
  fd=os.open(lock,os.O_RDWR|os.O_NOFOLLOW)
  try:
   try:fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB);raise RuntimeError('fixture-independent-lock-not-refused')
   except BlockingIOError:pass
  finally:os.close(fd)
  parent,child=broker.channel();pid=os.fork()
  if pid==0:
   parent.close();status=1
   try:
    os.initgroups(user.pw_name,user.pw_gid);os.setgid(user.pw_gid);os.setuid(owner);need(os.getuid()==os.geteuid()==owner and os.getgid()==os.getegid()==user.pw_gid,'fixture-actual-privilege-drop');b=os.fstat(9);need((a.st_dev,a.st_ino)==(b.st_dev,b.st_ino),'fixture-inherited-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
    client=broker.Client(child);need(client.preflight()==P and client.keys()==K and client.prepare_stores() is True and client.apply()==P and client.readback()==P,'fixture-typed-broker');client.delete_exact(P);need(client.absent_exact(P) is True,'fixture-owned-delete');client.close();status=0
   except Exception:pass
   finally:os._exit(status)
  child.close();events=[]
  class Transport:
   def exact(self):need(os.geteuid()==0 and (os.fstat(9).st_dev,os.fstat(9).st_ino)==(a.st_dev,a.st_ino),'fixture-root-original-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
   def preflight(self):self.exact();events.append('preflight');return P
   def keys(self):self.exact();events.append('keys');return K
   def prepare_stores(self):self.exact();events.append('prepare_stores');return True
   def apply(self):self.exact();events.append('apply');return P
   def readback(self):self.exact();events.append('readback');return P
   def delete_exact(self,i):self.exact();need(i==P,'fixture-delete-identity');events.append('delete')
   def absent_exact(self,i):self.exact();events.append('absent');return i==P
  try:broker.serve(parent,Transport());_,status=os.waitpid(pid,0);need(os.WIFEXITED(status) and os.WEXITSTATUS(status)==0,'fixture-child-refused');need(events==['preflight','keys','prepare_stores','apply','readback','delete','absent'],'fixture-exact-broker-sequence')
  finally:parent.close();os.close(9)
  try:binding.acceptance_gate({'synthetic':True});raise RuntimeError('fixture-admission-open')
  except binding.Refused:pass
 print('PASS actual isolated root/deploy UID drop, inherited original FD9, independent lock refused, private typed socketpair, production admission closed')
if __name__=='__main__':
 try:main()
 except Exception as e:sys.exit('isolated broker FD9 fixture refused: '+str(e) if isinstance(e,RuntimeError) and re.fullmatch('fixture-[a-z0-9-]+',str(e)) else 'isolated broker FD9 fixture refused')
