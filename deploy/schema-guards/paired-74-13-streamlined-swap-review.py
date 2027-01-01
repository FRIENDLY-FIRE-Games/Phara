"""Root exact swap resource witness for future reviewed controller assembly.
No CLI, no admission, no invocation on import. Existing root lock and exact
single approval must precede any operation; never run through Docker. Actual
resource restoration requires independent root health plus cleanup observation.
"""
import hashlib,json,os,pathlib,re,stat,subprocess
HEX=re.compile('[a-f0-9]{64}');SWAP_PATH='/swap.img';SWAP=pathlib.Path(SWAP_PATH);MIN=3*2**30
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def digest(v):return hashlib.sha256(canon(v)).hexdigest()
def parse_swaps(raw):
 need(type(raw)is str and len(raw)<4096,'swap-table-size');rows=raw.splitlines();need(rows and rows[0].split()==['Filename','Type','Size','Used','Priority'],'swap-table-header');out=[]
 for row in rows[1:]:
  x=row.split();need(len(x)==5 and x[0]==SWAP_PATH and x[1]=='file' and all(re.fullmatch(r'[0-9]{1,14}',z) for z in x[2:4]) and re.fullmatch(r'-?[0-9]{1,5}',x[4]),'swap-other-resource');size,used,priority=map(int,x[2:]);need(size>0 and 0<=used<=size and (priority == -2 or 0<=priority<=32767),'swap-table-bounds');out.append({'path':x[0],'bytes':size*1024,'usedBytes':used*1024,'priority':priority})
 need(len(out)<=1,'swap-multiple-resources');return out
def file_identity():
 s=SWAP.lstat();need(SWAP.resolve(strict=True)==SWAP and stat.S_ISREG(s.st_mode) and s.st_uid==s.st_gid==0 and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600 and s.st_size>0,'swap-file-identity');return {'device':s.st_dev,'inode':s.st_ino,'fileBytes':s.st_size,'mode':stat.S_IMODE(s.st_mode),'uid':s.st_uid,'gid':s.st_gid}
def observe():
 swaps=parse_swaps(pathlib.Path('/proc/swaps').read_text(encoding='ascii'));mem=re.search(r'^MemAvailable:\s+([0-9]{1,14}) kB$',pathlib.Path('/proc/meminfo').read_text(encoding='ascii'),re.M);need(mem is not None,'swap-memory-observation');return swaps,int(mem.group(1))*1024
def projection(identity,capacity):need(valid(capacity),'swap-capacity-pin');return digest({'file':identity,'capacityProjectionSHA256':capacity})
def plan(capacity):
 swaps,mem=observe();need(valid(capacity),'swap-capacity-pin')
 if not swaps:need(mem>=MIN,'swap-memory-headroom');return {'mode':'none'}
 x=swaps[0];ident=file_identity();need(ident['fileBytes']>=x['bytes'] and mem-x['usedBytes']>=MIN,'swap-memory-headroom');return {'mode':'temporary-exact-file',**x,'availableMemoryBytes':mem,'resourceProjectionSHA256':projection(ident,capacity)}
def before(approved,capacity,swaps,mem,identity=None):
 if approved=={'mode':'none'}:need(swaps==[] and mem>=MIN,'swap-none-drift');return None
 need(type(approved)is dict and approved.get('mode')=='temporary-exact-file' and len(swaps)==1 and type(identity)is dict and projection(identity,capacity)==approved['resourceProjectionSHA256'],'swap-approved-file-drift');x=swaps[0];need(x['path']==approved['path']==SWAP_PATH and x['bytes']==approved['bytes'] and x['priority']==approved['priority'] and x['usedBytes']<=approved['usedBytes'] and identity['fileBytes']>=x['bytes'] and mem-x['usedBytes']>=MIN,'swap-approved-resource-drift');return identity
class SwapResource:
 def __init__(self,authorization,explicit_operator_digest,policy,lock,now):
  need(os.geteuid()==0,'swap-root-required');self.lock=lock;self.lock();self.s=policy.approve(authorization,explicit_operator_digest,now);self.a=self.s.auth();self.h=explicit_operator_digest;self.approved=self.a['actualPreflight']['swapPlan'];self.capacity=self.a['actualPreflight']['capacityProjectionSHA256'];self.identity=None;self.attempted=False;self.disabled=False;self.restoreAttempted=False
 def on_command(self):
  p=self.approved['priority'];need(p==-2 or 0<=p<=32767,'swap-restore-priority');return ['/usr/sbin/swapon','--',SWAP_PATH] if p==-2 else ['/usr/sbin/swapon','--priority',str(p),'--',SWAP_PATH]
 def fixed(self,argv):
  self.lock();need(argv==['/usr/sbin/swapoff','--',SWAP_PATH] or argv==self.on_command(),'swap-fixed-command');p=subprocess.run(argv,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60,env={'PATH':'/usr/bin:/usr/sbin:/bin','LANG':'C'},check=False);need(p.returncode==0 and not p.stdout,'swap-command-refused')
 def prepare(self):
  self.lock();need(not self.attempted,'swap-no-retry');self.attempted=True;swaps,mem=observe();self.identity=before(self.approved,self.capacity,swaps,mem,file_identity() if swaps else None)
  if self.identity is not None:self.fixed(['/usr/sbin/swapoff','--',SWAP_PATH])
  actual,memory=observe();need(actual==[] and memory>=MIN and (self.identity is None or file_identity()==self.identity),'swap-no-plaintext-headroom');self.disabled=True;return digest({'authorizationSHA256':self.h,'plan':self.approved,'identity':self.identity,'actualNoSwap':True})
 def restore_after_verified(self,root_verified):
  self.lock();need(self.disabled and not self.restoreAttempted,'swap-resource-restore-phase');# Callback is supplied only by future pinned root coordinator, not child or socket.
  need(root_verified() is True,'swap-independent-health-cleanup-refused');self.restoreAttempted=True;swaps,_=observe();need(swaps==[],'swap-unexpected-active-resource');
  if self.identity is not None:
   need(file_identity()==self.identity,'swap-restore-file-drift');self.fixed(self.on_command());actual,_=observe();need(len(actual)==1 and actual[0]['path']==self.approved['path'] and actual[0]['bytes']==self.approved['bytes'] and actual[0]['priority']==self.approved['priority'] and file_identity()==self.identity,'swap-restore-observation')
  self.disabled=False;return True
