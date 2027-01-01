"""Closed review-only pre-SQL old recovery coordinator. Uses actual original
owner-side controllers under original FD9. A distinct reviewed root coordinator
must verify native hold/absence and resource restoration. No CLI/admission.
No old start after SQL claim, replacement containers, retries or backup deletion.
"""
import hashlib,json,re,time,pathlib,os,stat
ROOT=pathlib.Path('/opt/phara');OLD={'workspace':72,'messenger':11};START=('platform','app','livekit','messenger');SERVICES=START+('caddy','postgres','messenger-postgres');DRAIN=('caddy','messenger','livekit','app','platform');PHASES=('approved-drain','hold-dispatched','hold-verified','ingress-drain-dispatched','writers-stopped','prepoint-verified');J='.schema-maintenance.transition';PT='.presence-private.transition';VT='.voice-regular.transition';P='.presence-private.enabled';V='.voice-regular.enabled'
HEX=re.compile('[a-f0-9]{64}');BLOCKERS=('.schema-maintenance.recovery','.presence-private.rollback','.voice-regular.rollback','.voice-pilot.enabled','.voice-pilot.transition','.voice-pilot.rollback','.messenger.transition')
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def digest(v):return sha(canon(v))
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None

def writer_state(states):
 need(type(states)is dict and set(states)==set(SERVICES) and all(type(x)is bool for x in states.values()) and states['postgres'] and states['messenger-postgres'],'exact-original-db-running');stopped=[k for k in DRAIN if not states[k]]
 # An interrupted drain must match the prefix of the actual fixed stop order.
 # Unknown process state, Caddy running with a stopped writer, and nonprefix
 # partial drains are not eligible for automatic old recovery.
 need(stopped==list(DRAIN[:len(stopped)]),'old-drain-not-exact-prefix');return 'all-old-running' if not stopped else ('all-old-stopped' if len(stopped)==len(DRAIN) else 'known-partial-drain')
class Recovery:
 def __init__(self,modules,root):self.m=modules;self.root=root
 def bound(self,p,j,r,a,h,extra=False):
  p.host.lock();j.exact(r);need(r.get('sqlStarted') is False and r.get('targetVerified') is False and r.get('targetMarkers') is None and r.get('postpoint') is None and r['phase'] in PHASES+(('pre-sql-recovery-dispatched',) if extra else ()),'pre-sql-recovery-phase');need(valid(h) and digest(a)==h and r.get('singleOperatorApprovalSHA256')==h and r.get('streamlinedAuthorization')==a and r['approvalSHA256']==a['preparedSHA256'] and digest(r['approved'])==a['preparedSHA256'],'old-recovery-authorization');old=r['approved']['oldPresence'];need(old['schema']==r['approved']['oldVoice']['schema']==OLD and j.s.read(P)==canon(old) and j.s.read(V)==canon(r['approved']['oldVoice']) and sha(j.s.read('.messenger.enabled'))==r['approved']['oldMessengerEnabledSHA256'] and not any(j.s.exists(n) for n in BLOCKERS),'old-recovery-markers');return old
 def identity(self,p,j,r,a,h,extra=False):
  old=self.bound(p,j,r,a,h,extra);host=p.host;v=host.v;p.verify_pins();need(host.sources(ROOT)==old['sources'] and p.private_configuration(old)==r['approved']['plan']['privateConfigurationSHA256'] and self.root.keys()==a['actualPreflight']['privateKeysSHA256'],'old-recovery-source-keys');checks=p.exact('oldChecks',OLD,old['scope']);need(type(checks)is dict and bool(checks),'old-recovery-exact-catalog');need(host.identity()==(old['scope'],old['incarnation']),'old-recovery-scope-incarnation');need(v.net_id('phara_presence-control')==old['network']['id'],'old-recovery-private-network');flags={**p.flag_env(old['anchors']['app']['id'],self.m.observation.OWNER_FLAGS),**p.flag_env(old['anchors']['messenger']['id'],self.m.observation.MESSENGER_FLAGS)};need(flags==p.contract.FLAGS and digest(flags)==a['activeFlagsSHA256'] and p.flag_env(old['anchors']['messenger']['id'],('PHARA_MESSENGER_DISCUSSIONS_ENABLED',))=={},'old-recovery-active-flags');states={}
  for k in SERVICES:
   i=v.ids(k);v.check_id(i,k);need(i==old['anchors'][k]['id'] and host.anchor(i,k,ready=False)==old['anchors'][k],'old-recovery-original-anchor');x=v.view('container',i,'.State.Running');need(type(x)is bool,'old-recovery-running-state');states[k]=x
  ingress=self.m.ingress.Ingress(p,j,self.root);need(ingress.ids()=={old['anchors'][k]['id'] for k in SERVICES if states[k]},'old-recovery-unknown-running-project');return old,checks,states
 def hold_observed(self,r,a,h):
  # Root implementation must derive this from real native readback and actual
  # firewall/no-bypass inspection, never simply echo expected values.
  x=self.root.observe_recovery_hold(h,r['approvalSHA256'],r.get('holdIdentitySHA256'));need(type(x)is dict and set(x)=={'authorizationSHA256','combinedApprovalSHA256','state','identitySHA256','nativeObservationSHA256'} and x['authorizationSHA256']==h and x['combinedApprovalSHA256']==r['approvalSHA256'] and valid(x['nativeObservationSHA256']),'root-recovery-hold-witness');state=x['state'];need((state=='exact-held' and valid(r.get('holdIdentitySHA256')) and x['identitySHA256']==r['holdIdentitySHA256']) or (state=='confirmed-absent-before-hold' and r['phase'] in ('approved-drain','hold-dispatched','pre-sql-recovery-dispatched') and r.get('holdIdentitySHA256') is None and x['identitySHA256'] is None),'root-recovery-hold-state');return x
 def observe_pre_sql(self,p,j,r,a,h):
  old,checks,states=self.identity(p,j,r,a,h);state=writer_state(states);hold=self.hold_observed(r,a,h);need(hold['state']=='exact-held' or state=='all-old-running','old-recovery-unheld-writer');return {'authorizationSHA256':h,'schema':OLD,'scopeSHA256':a['scopeSHA256'],'immutableAnchorsSHA256':a['immutableAnchorsSHA256'],'currentMarkersSHA256':digest(r),'oldCatalogueAclSHA256':digest(checks),'exactOldContainerStateSHA256':digest(states),'holdState':hold['state'],'holdObservationSHA256':digest(hold),'writerState':state}
 def archive(self,p,j,r,name,value):
  j.exact(r);p.host.lock();need(name in ('pre-sql-recovery-original-journal.json','pre-sql-recovery-verified.json') and valid(r['approvalSHA256']) and os.geteuid()>0 and pathlib.Path.cwd()==ROOT,'old-recovery-archive-boundary');d=ROOT/'.schema-maintenance'/('paired-'+r['approvalSHA256'])/'verified-receipts'
  for q in (ROOT/'.schema-maintenance',d.parent,d):
   s=q.lstat();need(q.resolve(strict=True)==q and stat.S_ISDIR(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o700,'old-recovery-archive-directory')
  raw=canon(value);fd=os.open(d/name,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
  try:
   os.fchmod(fd,0o600)
   with os.fdopen(fd,'wb',closefd=False) as f:f.write(raw);f.flush();os.fsync(f.fileno())
  finally:os.close(fd)
  fd=os.open(d,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
  try:os.fsync(fd)
  finally:os.close(fd)
  need((d/name).read_bytes()==raw,'old-recovery-archive-readback');return sha(raw)
 def private_ready(self,p,j,r,a,h,old):
  v=p.host.v;ids={k:old['anchors'][k]['id'] for k in SERVICES};_,cfg=v.config(p.host.origin)
  for _ in range(35):
   self.bound(p,j,r,a,h,True);need(self.hold_observed(r,a,h)['state']=='exact-held','old-recovery-hold-before-ready')
   try:
    for k in ('platform','app','messenger'):p.host.anchor(ids[k],k);v.docker('exec',ids[k],'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
    for role,k in (('owner','app'),('messenger','messenger')):v.docker('exec',ids[k],'/usr/local/bin/phara','presence-private-file-metadata',role)
    v.docker('exec',ids['messenger'],'/usr/local/bin/phara','presence-private-local-state','enabled');need(p.host.net(ids['app'],ids['messenger'],True,old['network'])==old['network'] and v.sfu_check(cfg)==ids['livekit'],'old-recovery-private-topology');v.private_config(ids['messenger'],ids['livekit'],cfg);v.local_health(ids['messenger'],cfg['PHARA_REGULAR_VOICE_CONTROL_IP']);return cfg
   except Exception:time.sleep(2)
  raise Refused('old-recovery-private-not-ready')
 def recover_verified_old(self,p,j,r,a,h,observed,decision,resources):
  need(self.observe_pre_sql(p,j,r,a,h)==observed and decision=={'action':'auto-exact-pre-sql-old-recovery','allowOldStart':observed['holdState']=='exact-held','allowSqlRetry':False},'old-recovery-observation-changed');old,_,states=self.identity(p,j,r,a,h);hold=self.hold_observed(r,a,h);original=self.archive(p,j,r,'pre-sql-recovery-original-journal.json',r);r=j.update(r,'pre-sql-recovery-dispatched',recoveryOriginalJournalSHA256=original,recoveryStartedAt=int(time.time()));v=p.host.v
  try:
   if hold['state']=='exact-held':
    for k in START:
     self.bound(p,j,r,a,h,True);need(self.hold_observed(r,a,h)['state']=='exact-held','old-recovery-hold-before-start');i=old['anchors'][k]['id'];need(p.host.anchor(i,k,ready=False)==old['anchors'][k] and v.view('container',i,'.State.Running') is states[k],'old-recovery-before-start-state');
     if not states[k]:v.docker('container','start',i,timeout=30);need(v.view('container',i,'.State.Running') is True,'old-recovery-start-not-observed')
    cfg=self.private_ready(p,j,r,a,h,old);self.bound(p,j,r,a,h,True);need(self.root.delete_recovery_hold(h,r['approvalSHA256'],hold['identitySHA256']) is True,'old-recovery-hold-delete');i=old['anchors']['caddy']['id'];need(p.host.anchor(i,'caddy',ready=False)==old['anchors']['caddy'] and v.view('container',i,'.State.Running') is states['caddy'],'old-recovery-caddy-state');
    if not states['caddy']:v.docker('container','start',i,timeout=30)
   else:need(all(states.values()),'old-recovery-unheld-state');_,cfg=v.config(p.host.origin)
   v.site_health(cfg);self.finalize(p,j,r,a,h,resources,original)
  except (Exception,KeyboardInterrupt):
   # If actual hold deletion occurred, close only original public containers;
   # root is responsible for a bound hold witness, no generic nft operation.
   if hold['state']=='exact-held':
    for k in ('caddy','livekit'):
     try:
      self.bound(p,j,r,a,h,True);i=old['anchors'][k]['id'];need(p.host.anchor(i,k,ready=False)==old['anchors'][k],'old-recovery-close-anchor')
      if v.view('container',i,'.State.Running') is True:v.docker('container','stop','--time','15',i,timeout=30)
     except Exception:pass
   raise
 def finalize(self,p,j,r,a,h,resources,original):
  old,checks,states=self.identity(p,j,r,a,h,True);need(all(states.values()),'old-recovery-final-running');v=p.host.v;_,cfg=v.config(p.host.origin)
  for k in ('app','platform','messenger'):p.host.anchor(old['anchors'][k]['id'],k);v.docker('exec',old['anchors'][k]['id'],'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
  v.docker('exec',old['anchors']['messenger']['id'],'/usr/local/bin/phara','presence-private-local-state','enabled');v.site_health(cfg);need(self.root.verify_recovery_hold_absent(h,r['approvalSHA256']) is True,'old-recovery-final-hold-absence');result={'status':'old-pre-sql-restored','schema':OLD,'authorizationSHA256':h,'originalJournalSHA256':original,'oldRelease':old['release'],'oldCatalogueAclSHA256':digest(checks)};self.archive(p,j,r,'pre-sql-recovery-verified.json',result);j.exact(r)
  for n,b in ((PT,j.component(r,'presence')),(VT,j.component(r,'voice')),(J,canon(r))):j.s.remove(n,b)
  self.root.restore_resources_after_verified_health(h,result)
 def abort_preoutage_journal(self,p,j,r,a,h,resources):
  observed=self.observe_pre_sql(p,j,r,a,h);need(observed['writerState']=='all-old-running' and observed['holdState']=='confirmed-absent-before-hold','preoutage-not-untouched');self.recover_verified_old(p,j,r,a,h,observed,{'action':'auto-exact-pre-sql-old-recovery','allowOldStart':False,'allowSqlRetry':False},resources)
 def abort_before_outage(self,a,h,resources):self.root.abort_before_outage_resources(a,h,resources)
