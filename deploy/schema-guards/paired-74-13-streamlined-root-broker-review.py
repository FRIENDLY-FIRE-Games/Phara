"""One-approval typed root socket boundary, review only.
No CLI/listener/privilege acquisition or shell dispatch. The root coordinator
must independently derive actual journal, file, firewall and resource evidence;
this socket boundary only restricts requests. Production entry remains closed.
"""
import hashlib,json,re,socket,time
HEX=re.compile('[a-f0-9]{64}');MAX=2048;TARGET={'workspace':74,'messenger':13};OLD={'workspace':72,'messenger':11};REVIEWED_ROOT_SESSION_SHA256=None
OPS={'preflight','keys','prepare_resources','prepare_stores','apply','readback','delete_exact','absent_exact','observe_recovery_hold','delete_recovery_hold','verify_recovery_hold_absent','restore_resources','abort_before_outage_resources','finish'}
ONCE={'prepare_resources','prepare_stores','apply','delete_exact','delete_recovery_hold','restore_resources','abort_before_outage_resources'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def digest(v):return hashlib.sha256(canon(v)).hexdigest()
def unique(items):
 out={}
 for k,v in items:need(k not in out,'root-broker-duplicate-json');out[k]=v
 return out
def read(stream):
 raw=stream.readline(MAX+1);need(type(raw)is bytes and 0<len(raw)<=MAX and raw.endswith(b'\n'),'root-broker-frame-bound');v=json.loads(raw,object_pairs_hook=unique);need(type(v)is dict and canon(v)+b'\n'==raw,'root-broker-canonical');return v
def write(stream,v):
 raw=canon(v)+b'\n';need(len(raw)<=MAX,'root-broker-frame-bound');stream.write(raw);stream.flush()
def channel():
 a,b=socket.socketpair();a.settimeout(None);b.settimeout(45);return a,b

def exact_resources(v,a,h):
 need(type(v)is dict and set(v)=={'authorizationSHA256','swapReceiptSHA256','receiptCopySHA256','capacityProjectionSHA256'} and v['authorizationSHA256']==h and valid(v['swapReceiptSHA256']) and v['receiptCopySHA256']==a['actualPreflight']['transportAdapterSHA256'] and v['capacityProjectionSHA256']==a['actualPreflight']['capacityProjectionSHA256'],'root-broker-resource-receipt');return v
def exact_result(v,h):
 need(type(v)is dict,'root-broker-health-receipt');
 if v.get('status')=='target-ready-markers-cleared':need(v=={'status':'target-ready-markers-cleared','schema':TARGET},'root-broker-target-health-shape')
 else:need(set(v)=={'status','schema','authorizationSHA256','originalJournalSHA256','oldRelease','oldCatalogueAclSHA256'} and v['status']=='old-pre-sql-restored' and v['schema']==OLD and v['authorizationSHA256']==h and all(valid(v[k]) for k in ('originalJournalSHA256','oldRelease','oldCatalogueAclSHA256')),'root-broker-old-health-shape')
 return v
class RootSession:
 def __init__(self,policy,coordinator,authorization,explicit_operator_digest,now):
  # Root receives the exact human-approved authorization independently, not
  # from a child request. Policy verifies current expiry and complete scope.
  self.state=policy.approve(authorization,explicit_operator_digest,now);self.a=self.state.auth();self.h=explicit_operator_digest;self.c=coordinator;self.used=set();self.resources=None;self.finished=False
 def handle(self,op,args):
  need(not self.finished and op in OPS and type(args)is dict,'root-broker-operation');need(op not in ONCE or op not in self.used,'root-broker-duplicate-operation');
  if op in ONCE:self.used.add(op) # refuse any implicit retry after an attempted action
  h=self.h;a=self.a;c=self.c;combined=a['preparedSHA256']
  if op in ('preflight','keys','prepare_resources','prepare_stores','apply','readback','verify_recovery_hold_absent','abort_before_outage_resources','finish'):need(args=={},'root-broker-no-arguments')
  elif op in ('delete_exact','absent_exact','delete_recovery_hold'):need(set(args)=={'identity'} and valid(args['identity']),'root-broker-exact-hold-id')
  elif op=='observe_recovery_hold':need(set(args)=={'identity'} and (args['identity'] is None or valid(args['identity'])),'root-broker-observe-hold-shape')
  elif op=='restore_resources':need(set(args)=={'receipt'},'root-broker-restore-shape');exact_result(args['receipt'],h)
  if op=='preflight':v=c.preflight();need(v==a['actualPreflight']['rootPreflightSHA256'],'root-broker-preflight-drift');return v
  if op=='keys':v=c.keys();need(v==a['actualPreflight']['privateKeysSHA256'],'root-broker-key-drift');return v
  if op=='prepare_resources':self.resources=exact_resources(c.prepare_approved_resources(a,h),a,h);return self.resources
  if op=='finish':self.finished=True;return True
  if op=='abort_before_outage_resources':need(c.abort_before_outage_resources(a,h,self.resources) is True,'root-broker-abort-refusal');return True
  need(self.resources is not None,'root-broker-resources-not-prepared')
  if op=='prepare_stores':need(c.prepare_stores() is True,'root-broker-stores-refusal');return True
  if op=='apply':need('prepare_stores' in self.used,'root-broker-stores-not-prepared');v=c.apply();need(valid(v),'root-broker-hold-id');return v
  if op=='readback':v=c.readback();need(valid(v),'root-broker-hold-id');return v
  if op=='delete_exact':c.delete_exact(args['identity']);return True
  if op=='absent_exact':need(c.absent_exact(args['identity']) is True,'root-broker-target-absence');return True
  if op=='observe_recovery_hold':
   v=c.observe_recovery_hold(h,combined,args['identity']);need(type(v)is dict and set(v)=={'authorizationSHA256','combinedApprovalSHA256','state','identitySHA256','nativeObservationSHA256'} and v['authorizationSHA256']==h and v['combinedApprovalSHA256']==combined and v['identitySHA256']==args['identity'] and valid(v['nativeObservationSHA256']) and v['state']==('exact-held' if args['identity'] is not None else 'confirmed-absent-before-hold'),'root-broker-recovery-hold-witness');return v
  if op=='delete_recovery_hold':need(c.delete_recovery_hold(h,combined,args['identity']) is True,'root-broker-old-hold-delete');return True
  if op=='verify_recovery_hold_absent':need(c.verify_recovery_hold_absent(h,combined) is True,'root-broker-old-hold-absence');return True
  if op=='restore_resources':need(c.restore_resources_after_verified_health(h,args['receipt']) is True,'root-broker-resource-restore');return True
  raise Refused('root-broker-unknown-operation')

def serve_review(sock,session):
 """Closed review-only anonymous socket; synthetic coordinator tests only."""
 seq=0
 with sock,sock.makefile('rwb',buffering=0) as stream:
  while True:
   try:
    q=read(stream);seq+=1;need(set(q)=={'seq','op','authorizationSHA256','args'} and type(q['seq'])is int and q['seq']==seq and q['authorizationSHA256']==session.h,'root-broker-scope-sequence');v=session.handle(q['op'],q['args']);write(stream,{'seq':seq,'ok':True,'result':v});
    if q['op']=='finish':return
   except Exception:
    # Stickiness on malformed request or failure. No raw root errors/keys.
    try:write(stream,{'seq':seq,'ok':False,'result':'root-transport-refused'})
    except Exception:pass
    return

class Client:
 """Fixed post-approval RPC only. Never retries or supplies authorization to root."""
 def __init__(self,sock,authorization,explicit_operator_digest):
  need(type(authorization)is dict and digest(authorization)==explicit_operator_digest and valid(authorization.get('preparedSHA256')),'root-client-authorization');self.sock=sock;self.sock.settimeout(45);self.stream=sock.makefile('rwb',buffering=0);self.h=explicit_operator_digest;self.a=authorization;self.seq=0;self.failed=False;self.closed=False
 def scope(self,a,h):need(a==self.a and h==self.h,'root-client-scope')
 def combined(self,h,c):need(h==self.h and c==self.a['preparedSHA256'],'root-client-combined-scope')
 def call(self,op,args={}):
  need(not self.failed and not self.closed and op in OPS,'root-client-sticky-refusal');self.seq+=1
  try:
   write(self.stream,{'seq':self.seq,'op':op,'authorizationSHA256':self.h,'args':args});q=read(self.stream);need(set(q)=={'seq','ok','result'} and type(q['seq'])is int and q['seq']==self.seq and q['ok'] is True,'root-client-refused');v=q['result']
   if op in ('preflight','keys','apply','readback'):need(valid(v),'root-client-digest-result')
   elif op=='prepare_resources':exact_resources(v,self.a,self.h)
   elif op=='observe_recovery_hold':need(type(v)is dict and set(v)=={'authorizationSHA256','combinedApprovalSHA256','state','identitySHA256','nativeObservationSHA256'} and v['authorizationSHA256']==self.h and v['combinedApprovalSHA256']==self.a['preparedSHA256'] and v['identitySHA256']==args['identity'] and valid(v['nativeObservationSHA256']) and v['state']==('exact-held' if args['identity'] is not None else 'confirmed-absent-before-hold'),'root-client-recovery-observation')
   else:need(v is True,'root-client-bool-result')
   return v
  except Exception:self.failed=True;raise
 def preflight(self):return self.call('preflight')
 def keys(self):return self.call('keys')
 def prepare_approved_resources(self,a,h):self.scope(a,h);return self.call('prepare_resources')
 def prepare_stores(self):return self.call('prepare_stores')
 def apply(self):return self.call('apply')
 def readback(self):return self.call('readback')
 def delete_exact(self,i):need(valid(i),'root-client-hold-id');self.call('delete_exact',{'identity':i})
 def absent_exact(self,i):need(valid(i),'root-client-hold-id');return self.call('absent_exact',{'identity':i})
 def observe_recovery_hold(self,h,c,i):self.combined(h,c);need(i is None or valid(i),'root-client-hold-id');return self.call('observe_recovery_hold',{'identity':i})
 def delete_recovery_hold(self,h,c,i):self.combined(h,c);need(valid(i),'root-client-hold-id');return self.call('delete_recovery_hold',{'identity':i})
 def verify_recovery_hold_absent(self,h,c):self.combined(h,c);return self.call('verify_recovery_hold_absent')
 def restore_resources_after_verified_health(self,h,r):need(h==self.h,'root-client-resource-scope');exact_result(r,h);return self.call('restore_resources',{'receipt':r})
 def abort_before_outage_resources(self,a,h,resources):self.scope(a,h);return self.call('abort_before_outage_resources')
 def close(self):
  try:
   if not self.failed and not self.closed:self.call('finish')
  finally:self.closed=True;self.stream.close();self.sock.close()
class KeyWitness:
 def __init__(self,client):self.client=client
 def readback(self):return self.client.keys()

def serve_production(*unused):
 need(valid(REVIEWED_ROOT_SESSION_SHA256),'production-root-broker-admission-closed');raise Refused('actual-root-coordinator-not-implemented')
