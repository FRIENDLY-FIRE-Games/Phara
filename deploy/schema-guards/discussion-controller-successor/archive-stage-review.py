#!/usr/bin/env python3
"""Review-only fixed a4313 archive staging. Copies public artifacts, never loads images."""
import fcntl,hashlib,os,stat,sys
from pathlib import Path
ROOT=Path('/opt/phara');SOURCE=ROOT/'.release.DiscussionArchivesA4313';OLD=ROOT/'.release.DiscussionOldA4313';NEW=ROOT/'.release.DiscussionNewA4313';DND=ROOT/'.release.dndbridge'
FILES={'phara-image.tar.gz':(38258398,'15a8e14a4c16d3e61df11494c2a0545001181ea5ee8329a192366cbfba5b877c'),'phara-backup-image.tar.gz':(204627882,'3692d8b6e5223981c9fd09c45c4078e33ae7d4dd7ee5eb041f8fc4f199a59705'),'phara-deploy-identities.json':(3129,'04b5053fbc6da31d15395444ccaea1a2ff8edff488fac07998158656affe6fef')}
class Refused(ValueError):pass
def need(ok):
 if not ok:raise Refused('exact archive staging refused')
def directory(p):
 s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISDIR(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o700 and s.st_dev==ROOT.lstat().st_dev);return s
def lock():
 p=ROOT/'.deploy.lock';s=p.lstat();a=os.fstat(9);need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and s.st_size==0 and (s.st_dev,s.st_ino)==(a.st_dev,a.st_ino));fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
 fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
 try:
  try:fcntl.flock(fd,fcntl.LOCK_EX|fcntl.LOCK_NB)
  except BlockingIOError:return
  need(False)
 finally:os.close(fd)
def exact(p,size):
 parent=directory(p.parent);s=p.lstat();need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and s.st_dev==parent.st_dev and s.st_size==size);return s
def fingerprint(s):return (s.st_dev,s.st_ino,s.st_size,s.st_mtime_ns,s.st_ctime_ns)
def stream(src,dst,size,want):
 h=hashlib.sha256();n=0
 while True:
  block=src.read(1024*1024)
  if not block:break
  n+=len(block);need(n<=size);h.update(block)
  if dst is not None:need(dst.write(block)==len(block))
 need(n==size and h.hexdigest()==want)
def verify(p,spec,dst=None):
 size,want=spec;s=exact(p,size);fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
 try:
  need(fingerprint(os.fstat(fd))==fingerprint(s))
  with os.fdopen(fd,'rb',closefd=False) as src:stream(src,dst,size,want)
  need(fingerprint(os.fstat(fd))==fingerprint(s) and fingerprint(exact(p,size))==fingerprint(s));return (s.st_dev,s.st_ino)
 finally:os.close(fd)
def sync(p):
 fd=os.open(p,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW|os.O_CLOEXEC)
 try:os.fsync(fd)
 finally:os.close(fd)
def copy(source,dest,spec):
 # Existing target is never overwritten, even if partial. An independently
 # exact regular pre-existing copy is admitted without writing it again.
 if os.path.lexists(dest):return verify(dest,spec)
 directory(dest.parent);fd=os.open(dest,os.O_CREAT|os.O_EXCL|os.O_WRONLY|os.O_NOFOLLOW|os.O_CLOEXEC,0o600)
 try:
  os.fchmod(fd,0o600)
  with os.fdopen(fd,'wb',closefd=False) as out:verify(source,spec,out);out.flush();os.fsync(fd)
 finally:os.close(fd)
 sync(dest.parent);return verify(dest,spec)
def targets(mode):
 need(mode in ('m013','grouped'));return (OLD,NEW) if mode=='m013' else (OLD,NEW,DND)
def stage(mode):
 need(sys.platform=='linux' and os.geteuid()>0 and Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT);lock();destinations=targets(mode)
 for p in (SOURCE,*destinations):directory(p)
 # Reject any missing/corrupt source or existing incompatible destination
 # before the first copy. No new directories, hardlinks or symlinks.
 identities=set()
 for p in (SOURCE,*destinations):
  for name,spec in FILES.items():
   if p!=SOURCE and not os.path.lexists(p/name):continue
   ident=verify(p/name,spec);need(ident not in identities);identities.add(ident)
 for p in destinations:
  for name,spec in FILES.items():
   if not os.path.lexists(p/name):
    ident=copy(SOURCE/name,p/name,spec);need(ident not in identities);identities.add(ident)
 lock();need(len(identities)==len(FILES)*(len(destinations)+1))
if __name__=='__main__':
 try:
  need(len(sys.argv)==2);stage(sys.argv[1]);print('DISCUSSION_ARCHIVE_STAGES_VERIFIED',flush=True)
 except Exception:sys.exit('DISCUSSION_ARCHIVE_STAGE_REFUSED; preserve existing inputs, no automatic retry')
