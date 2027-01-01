#!/usr/bin/env python3
"""Actual isolated Linux root→deploy delayed initial socket handshake, original
broker RPC timeout and sticky refusal, bounded pipe/TTY read, no /opt/phara.
Synthetic only: scaled deadlines and fake root Transport; exact launch/broker
source, real fork/UID/GID, original FD9 and subprocess environment normalization.
"""
import fcntl,hashlib,os,pathlib,pwd,re,socket,sys,tempfile,threading,time,types
from unittest.mock import patch
HERE=pathlib.Path(__file__).resolve().parent
class Refused(RuntimeError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def load(name,file,pin):
 p=HERE/file;b=p.read_bytes();need(hashlib.sha256(b).hexdigest()==pin,'fixture-source-pin');m=types.ModuleType(name);m.__file__=str(p);sys.modules[name]=m;exec(compile(b,str(p),'exec'),m.__dict__);return m

def main():
 need(sys.platform=='linux' and os.geteuid()==0 and sys.flags.isolated and os.environ.get('PHARA_OUTER_INITIAL_APPROVAL_SYNTHETIC')=='1' and not pathlib.Path('/opt/phara').exists(),'fixture-only-local-root');owner=int(os.environ['PHARA_BROKER_FIXTURE_UID']);u=pwd.getpwuid(owner);need(owner>0 and u.pw_gid>0,'fixture-nonroot')
 outer=load('fixture_outer','paired-73-13-outer-root-review.py','1df526a62d8f4c937ade8fe32ded0dd63557c454e5791ad1b596086cafb69e17');broker=load('fixture_broker','paired-73-13-operator-root-broker.py','95abe4357489c7de141990f83827d35452a49f3f23305f22466bbc48b8b3b5e5');launcher=load('fixture_launcher','paired-73-13-operator-launch.py','e5f4b27764330bff476c9bdc66f238a340c9e423572f159f83b6204fefd8f2e2');need((outer.INITIAL_APPROVAL_SECONDS,outer.BROKER_RPC_SECONDS)==(1800,45),'fixture-production-deadline-pins')
 # Actual original socket and Client, normal production values, no wait.
 facade=outer.InitialApprovalBroker(broker);p,c=facade.channel();need(p.gettimeout() is None and c.gettimeout()==1800,'fixture-original-initial-timeout');client=facade.Client(c);need(type(client)is broker.Client and c.gettimeout()==45,'fixture-original-rpc-timeout');client.stream.close();c.close();p.close()
 # Short-scaled actual original channel/Client, real outer facade. Fixture
 # alone scales child socket timeout; production pinned broker remains45.
 original_channel=broker.channel
 def scaled_channel():
  p,c=original_channel();need(c.gettimeout()==45,'fixture-legacy-channel-default');c.settimeout(.05);return p,c
 with patch.object(outer,'INITIAL_APPROVAL_SECONDS',.5),patch.object(outer,'BROKER_RPC_SECONDS',.05),patch.object(broker,'channel',scaled_channel):
  with tempfile.TemporaryDirectory(prefix='phara-initial-approval-fixture-',dir='/tmp') as tmp:
   t=pathlib.Path(tmp);need(t.parent==pathlib.Path('/tmp'),'fixture-temp');os.chown(t,owner,u.pw_gid);t.chmod(0o700);lock=t/'.deploy.lock';lock.write_bytes(b'fixture');lock.chmod(0o600);os.chown(lock,owner,u.pw_gid);launcher.ROOT=t;os.environ['HOME']='/root';alias=types.SimpleNamespace(pw_name='phara-deploy',pw_uid=owner,pw_gid=u.pw_gid,pw_dir=u.pw_dir);initgroups=os.initgroups
   def alias_init(name,gid):need(name=='phara-deploy' and gid==u.pw_gid,'fixture-alias-initgroups');initgroups(u.pw_name,gid)
   prepared={'plan':{'expiresAt':int(time.time())+3600},'oldPresence':{'schema':{'workspace':72,'messenger':11}},'oldVoice':{'schema':{'workspace':72,'messenger':11}},'oldMessengerEnabledSHA256':'a'*64,'artifactSHA256':'b'*64,'targetSourceSHA256':'c'*64,'controllerSHA256':'d'*64,'stage':'/opt/phara/.release.fixture','ingressInterruption':True,'voiceInterruption':True};digest=launcher.verify_prepared(prepared);events=[];acceptance={'fixture':True}
   def gate(a):need(a==acceptance,'fixture-acceptance')
   def prepare():
    need(os.getuid()==os.geteuid()==owner and os.environ['HOME']=='/root','fixture-actual-child-inherited-home');outer.normalize_child_environment(owner);need(pathlib.Path.home()==pathlib.Path(u.pw_dir),'fixture-child-clean-home');s=os.fstat(9);need((s.st_dev,s.st_ino)==(lock.stat().st_dev,lock.stat().st_ino),'fixture-child-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB);return prepared
   def confirm(label,v,d):
    need(label=='exact-paired-maintenance-and-interruption' and v==prepared and d==digest and os.environ['HOME']=='/root','fixture-root-exact-digest');time.sleep(.12);events.append('approval-after-legacy-timeout');return d
   class Transport:
    def __init__(self,hold,o,d,v):need(os.geteuid()==0 and o==owner and d==digest and v==prepared,'fixture-root-transport-exact')
    def preflight(self):events.append('preflight');return 'f'*64
   def run(v,d,c):
    need(v==prepared and d==digest and type(c)is broker.Client and c.sock.gettimeout()==.05 and pathlib.Path.home()==pathlib.Path(u.pw_dir),'fixture-restored-client-after-approval');need(c.preflight()=='f'*64,'fixture-exact-original-rpc');return {'status':'target-ready-markers-cleared'}
   with patch.object(pwd,'getpwuid',return_value=alias),patch.object(os,'initgroups',side_effect=alias_init):
    result=launcher.launch(types.SimpleNamespace(acceptance_gate=gate),outer.InitialApprovalBroker(broker),types.SimpleNamespace(Transport=Transport),None,acceptance,owner,prepare,run,confirm)
   need(result=={'status':'target-ready-markers-cleared'} and events==['approval-after-legacy-timeout','preflight'] and os.environ['HOME']=='/root','fixture-exact-delayed-handoff');print('PASS actual fork delayed initial approval beyond scaled legacy RPC timeout, exact digest, restored original Client RPC, inherited FD9, parent HOME unchanged',flush=True)
  # Actual socket timeout at initial deadline, no approval or RPC.
  with patch.object(outer,'INITIAL_APPROVAL_SECONDS',.12):
   facade=outer.InitialApprovalBroker(broker);p,c=facade.channel();t=time.monotonic()
   try:c.recv(1);raise Refused('fixture-initial-timeout-missing')
   except socket.timeout:need(.07<=time.monotonic()-t<1,'fixture-initial-timeout-bound')
   finally:p.close();c.close()
  # Actual legacy Client per-RPC timeout remains sticky after restore.
  facade=outer.InitialApprovalBroker(broker);p,c=facade.channel();cl=facade.Client(c);t=time.monotonic()
  try:
   try:cl.preflight();raise Refused('fixture-rpc-timeout-missing')
   except socket.timeout:need(cl.failed and .025<=time.monotonic()-t<.3,'fixture-rpc-timeout-restored')
   try:cl.preflight();raise Refused('fixture-rpc-retry')
   except broker.Refused:pass
  finally:cl.close();p.close()
  print('PASS actual bounded initial socket deadline, unchanged original RPC deadline and sticky refusal',flush=True)
  # Actual monotonic terminal read readiness/timeout with pipe, no secret echo.
  r,w=os.pipe();thread=threading.Thread(target=lambda:(time.sleep(.08),os.write(w,b'a'*64+b'\n')));thread.start()
  try:need(outer.bounded_terminal_line(r,.25)=='a'*64,'fixture-terminal-delayed-line');thread.join()
  finally:os.close(r);os.close(w)
  r,w=os.pipe();t=time.monotonic()
  try:
   try:outer.bounded_terminal_line(r,.04);raise Refused('fixture-terminal-timeout-missing')
   except outer.Refused:need(.02<=time.monotonic()-t<.3,'fixture-terminal-timeout-bound')
  finally:os.close(r);os.close(w)
 # Production human wait bounded below issued 3600s, no expiry bypass.
 with patch.object(outer.time,'time',return_value=1000):
  need(outer.initial_terminal_seconds({'plan':{'expiresAt':4600}})==1795,'fixture-plan-deadline');need(outer.initial_terminal_seconds({'plan':{'expiresAt':1100}})==95,'fixture-plan-short-bound')
  for v in (1000,4601):
   try:outer.initial_terminal_seconds({'plan':{'expiresAt':v}});raise Refused('fixture-expiry-not-refused')
   except outer.Refused:pass
 print('PASS actual bounded initial terminal readiness/timeout and issued-plan expiry',flush=True)
if __name__=='__main__':
 try:main()
 except Exception as e:sys.exit('FIXTURE_REFUSED '+(str(e) if isinstance(e,Refused) and re.fullmatch('fixture-[a-z0-9-]+',str(e)) else type(e).__name__))
