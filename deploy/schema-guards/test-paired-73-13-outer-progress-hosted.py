#!/usr/bin/env python3
"""Actual isolated Linux post-fork progress thread; no /opt/phara, no driver,
no services. Capture only static status and elapsed liveness on actual pipe.
"""
import hashlib,os,pathlib,pwd,re,sys,threading,time,types
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent
class Refused(RuntimeError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def main():
 need(sys.platform=='linux' and os.geteuid()==0 and sys.flags.isolated and os.environ.get('PHARA_OUTER_PROGRESS_SYNTHETIC')=='1' and not pathlib.Path('/opt/phara').exists(),'fixture-only-local-root');owner=int(os.environ['PHARA_BROKER_FIXTURE_UID']);u=pwd.getpwuid(owner);need(owner>0 and u.pw_gid>0,'fixture-nonroot');p=HERE/'paired-73-13-outer-root-review.py';b=p.read_bytes();need(hashlib.sha256(b).hexdigest()=='bf7db7e0cc93a2b33dfade10b01f2bcb7cbd22813680e7052a78d21b6709745b','fixture-exact-source');m=types.ModuleType('fixture_outer');m.__file__=str(p);exec(compile(b,str(p),'exec'),m.__dict__);need(m.PROGRESS_INTERVAL_SECONDS==10 and threading.active_count()==1,'fixture-no-root-thread')
 r,w=os.pipe();pid=os.fork()
 if pid==0:
  status=1
  try:
   os.close(r);os.dup2(w,2);os.close(w);os.initgroups(u.pw_name,u.pw_gid);os.setgid(u.pw_gid);os.setuid(owner);need(os.geteuid()==owner and threading.active_count()==1,'fixture-child-before-thread');m.emit_status('stage-checks');m.emit_status('PRIVATE_FIXTURE_SECRET');m.emit_status('working','PRIVATE_FIXTURE_SECRET');m.PROGRESS_INTERVAL_SECONDS=.04;progress=m.Progress('readonly');progress.start();time.sleep(.11);progress.set('approval-wait');time.sleep(.11);progress.set('working');progress.stop();need(not progress.thread.is_alive(),'fixture-clean-progress-stop');time.sleep(.09);need(threading.active_count()==1,'fixture-no-thread-leak')
   # Failure to start a diagnostic thread cannot stop maintenance.
   with patch.object(m.threading,'Thread',side_effect=RuntimeError('PRIVATE_FIXTURE_SECRET')):q=m.Progress('preinterrupt');q.start();q.stop();need(q.thread is None,'fixture-thread-failure-nonfatal')
   status=0
  except Exception as e:os.write(2,('FIXTURE_REFUSED '+type(e).__name__+'\n').encode('ascii'))
  finally:os._exit(status)
 os.close(w);chunks=[]
 while b:=os.read(r,4096):chunks.append(b)
 os.close(r);_,status=os.waitpid(pid,0);need(os.WIFEXITED(status) and os.WEXITSTATUS(status)==0,'fixture-child-refused');text=b''.join(chunks).decode('ascii');lines=text.splitlines();need('PRIVATE_FIXTURE_SECRET' not in text and all(x.startswith('[Phara] ') for x in lines),'fixture-only-public-status');need(sum('Still running (elapsed' in x for x in lines)>=3 and any('Read-only preflight' in x for x in lines) and any('Waiting for your actual exact approval' in x for x in lines) and any('Initial approval received' in x for x in lines),'fixture-progress-states');need(lines[-1]=='[Phara] '+m.PROGRESS_TEXT['preinterrupt'] and threading.active_count()==1,'fixture-clean-stop-parent-thread');print('PASS actual isolated post-fork nonroot heartbeat, fixed public statuses only, waiting/continuing, clean stop and nonfatal thread failure; root parent no thread')
if __name__=='__main__':
 try:main()
 except Exception as e:sys.exit('FIXTURE_REFUSED '+(str(e) if isinstance(e,Refused) and re.fullmatch('fixture-[a-z0-9-]+',str(e)) else type(e).__name__))
