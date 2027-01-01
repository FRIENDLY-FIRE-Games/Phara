"""Closed typed root coordinator over reviewed actual hold/resource primitives.
No CLI, no admission or privilege acquisition; loaded only by future pinned
root-owned bundle. Never takes arbitrary command or filesystem arguments.
"""
import hashlib,json,os,pathlib,re,stat,subprocess,sys
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');MAX=1<<20;OLD={'workspace':72,'messenger':11};TARGET={'workspace':74,'messenger':13};TRANSITIONS=('.schema-maintenance.transition','.presence-private.transition','.voice-regular.transition');MARKERS={'.presence-private.enabled':'presence','.voice-regular.enabled':'voice'};REVIEWED_ROOT_CONTROLLER_PROOF_SHA256=None
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def digest(v):return sha(canon(v))
def ordinary_stage(name):return type(name)is str and re.fullmatch(r'\.release\.[A-Za-z0-9]+',name) and not re.fullmatch(r'\.release\.[a-f0-9]{32}',name)
def install_receipt_transport(stage,entry,raw,rootmod):
 # Only the authenticated, nonsecret public receipt Python source is copied;
 # no private bundle, stage chmod, credentials, or arbitrary path. /run is
 # root-controlled and indexed by the exact stage and receipt source digest.
 need(os.geteuid()==0 and sys.platform=='linux' and stage.parent==ROOT and ordinary_stage(stage.name),'outer-receipt-root-stage')
 need(type(entry)is dict and type(raw)is bytes and 0<len(raw)<=MAX and type(entry['bytes'])is int and entry['bytes']==len(raw) and valid(entry['sha256']) and sha(raw)==entry['sha256'],'outer-receipt-exact-stage-source')
 parent=pathlib.Path('/run');ps=parent.lstat();need(parent.resolve(strict=True)==parent and stat.S_ISDIR(ps.st_mode) and ps.st_uid==0 and ps.st_gid==0 and not ps.st_mode&0o022,'outer-receipt-parent')
 name='phara-paired-receipt-'+sha(canon({'stage':str(stage),'sha256':entry['sha256']}));leaf='schema-backup-receipt.py';dest=parent/name
 # New directory starts private, then root-only writes one ordinary file.
 # Never reuse, remove, overwrite or broaden any pre-existing object.
 fd=os.open(parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
 try:
  actual=os.fstat(fd);need((actual.st_dev,actual.st_ino)==(ps.st_dev,ps.st_ino),'outer-receipt-parent-race')
  need(not os.path.lexists(dest),'outer-receipt-collision');os.mkdir(name,0o700,dir_fd=fd)
  child=os.open(name,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=fd)
  try:
   ds=os.fstat(child);need(ds.st_uid==0 and ds.st_gid==0 and stat.S_IMODE(ds.st_mode)==0o700,'outer-receipt-new-directory')
   file_fd=os.open(leaf,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600,dir_fd=child)
   try:
    with os.fdopen(file_fd,'wb',closefd=False) as out:out.write(raw);out.flush();os.fsync(file_fd)
    fs=os.fstat(file_fd);need(stat.S_ISREG(fs.st_mode) and fs.st_uid==0 and fs.st_gid==0 and fs.st_nlink==1 and fs.st_size==len(raw),'outer-receipt-new-file')
    os.fchmod(file_fd,0o444);os.fsync(file_fd)
   finally:os.close(file_fd)
   # Search-only for the deployed child, no listing or mutation; the exact
   # single file is public source and is rehashed before every child bind.
   os.fchmod(child,0o711);os.fsync(child)
  finally:os.close(child)
  os.fsync(fd)
 finally:os.close(fd)
 ds=dest.lstat();p=dest/leaf;fs=p.lstat()
 need(dest.resolve(strict=True)==dest and ds.st_uid==0 and ds.st_gid==0 and stat.S_IMODE(ds.st_mode)==0o711 and p.resolve(strict=True)==p and stat.S_ISREG(fs.st_mode) and fs.st_uid==0 and fs.st_gid==0 and fs.st_nlink==1 and stat.S_IMODE(fs.st_mode)==0o444 and fs.st_size==len(raw),'outer-receipt-copy-metadata')
 need(sha(rootmod.read_fixed(p,{0},0o444,MAX))==entry['sha256'],'outer-receipt-copy-bytes')
 return True

class Coordinator:
 def __init__(self,modules,prepared,authorization,explicit_operator_digest,owner,receipt_raw,now):
  # Root independently verifies actual approved authorization. The child never
  # supplies prepared data or consent via subsequent typed RPC messages.
  need(os.geteuid()==0 and sys.platform=='linux','coordinator-existing-root-required');self.m=modules;self.state=modules.state.approve(authorization,explicit_operator_digest,now);self.a=self.state.auth();self.h=explicit_operator_digest;need(digest(prepared)==self.a['preparedSHA256'] and prepared['stage']==self.a['stage'],'coordinator-prepared-binding');self.prepared=prepared;self.stage=pathlib.Path(prepared['stage']);self.raw=receipt_raw;need(type(receipt_raw)is bytes and 0<len(receipt_raw)<=MAX and sha(receipt_raw)==self.a['actualPreflight']['transportAdapterSHA256'],'coordinator-receipt-source-pin');self.t=modules.root_hold.Transport(modules.hold,owner,self.a['preparedSHA256'],prepared);self.recovery=modules.recovery_hold.Hold(self.t,modules.root_hold,self.a,self.h);self.swap=modules.swap.SwapResource(self.a,self.h,modules.state,self.t.lock,now);self.resources=None;self.target_snapshot=None;self.old_snapshot=None;self.prepared_resources_attempted=False
 def scope(self,a,h):need(a==self.a and h==self.h and digest(a)==h,'coordinator-operator-scope')
 def preflight(self):return self.t.preflight()
 def keys(self):return self.t.keys()
 def prepare_approved_resources(self,a,h):
  self.scope(a,h);self.t.lock();need(not self.prepared_resources_attempted and self.preflight()==a['actualPreflight']['rootPreflightSHA256'] and self.keys()==a['actualPreflight']['privateKeysSHA256'] and not any(os.path.lexists(ROOT/n) for n in TRANSITIONS),'coordinator-resources-before-mutation');self.prepared_resources_attempted=True;pin=a['actualPreflight']['transportAdapterSHA256'];source=self.stage/'deploy/schema-backup-receipt.py';need(self.m.root_hold.read_fixed(source,{self.t.owner},0o600,MAX)==self.raw,'coordinator-actual-staged-receipt');need(install_receipt_transport(self.stage,{'sha256':pin,'bytes':len(self.raw)},self.raw,self.m.root_hold) is True,'coordinator-root-receipt-copy');swap=self.swap.prepare();need(valid(swap),'coordinator-swap-witness');self.resources={'authorizationSHA256':h,'swapReceiptSHA256':swap,'receiptCopySHA256':pin,'capacityProjectionSHA256':a['actualPreflight']['capacityProjectionSHA256']};return self.resources
 def prepare_stores(self):need(self.resources is not None,'coordinator-no-resources');return self.t.prepare_stores()
 def apply(self):need(self.resources is not None,'coordinator-no-resources');return self.t.apply()
 def readback(self):return self.t.readback()
 def delete_exact(self,i):
  r=self.t.record();need(r.get('singleOperatorApprovalSHA256')==self.h and r.get('streamlinedAuthorization')==self.a and r['sqlStarted'] is True and self.target_snapshot is None,'coordinator-target-hold-binding');self.t.delete_exact(i);self.target_snapshot=r
 def absent_exact(self,i):return self.t.absent_exact(i)
 def observe_recovery_hold(self,h,c,i):return self.recovery.observe_recovery_hold(h,c,i)
 def delete_recovery_hold(self,h,c,i):return self.recovery.delete_recovery_hold(h,c,i)
 def verify_recovery_hold_absent(self,h,c):
  r=self.t.record();need(r.get('singleOperatorApprovalSHA256')==h==self.h and r['approvalSHA256']==c and not r['sqlStarted'],'coordinator-old-recovery-binding');need(self.recovery.verify_recovery_hold_absent(h,c) is True,'coordinator-old-recovery-hold');self.old_snapshot=r;return True
 def exact_runtime(self,markers,schema):
  # All fixed identities / source bytes / ledgers checked independently. The
  # child result is never itself evidence of health or a cleared barrier.
  self.t.lock();need(schema in (OLD,TARGET) and self.keys()==self.a['actualPreflight']['privateKeysSHA256'],'coordinator-final-keys');p=markers['presence'];v=markers['voice'];old=self.prepared['oldPresence']['anchors'];anchors=p['anchors'];need(p['schema']==v['schema']==schema and p['release']==v['release']==self.a['oldRelease' if schema==OLD else 'targetRelease'] and p['image']==v['image'],'coordinator-final-schema-release');need(all(anchors[k]==old[k] for k in ('postgres','messenger-postgres','caddy','livekit')) and (schema!=OLD or anchors==old),'coordinator-final-original-anchors');need(not any(os.path.lexists(ROOT/n) for n in TRANSITIONS),'coordinator-final-markers-not-cleared');need(not any(n.startswith('phara_hold_') for _,n in self.t.table_names()),'coordinator-final-hold-present')
  for n,k in MARKERS.items():need(self.m.root_hold.read_fixed(ROOT/n,{self.t.owner},0o600)==canon(markers[k]),'coordinator-final-marker-byte-drift')
  pins=p['sources'];need(type(pins)is dict and pins and all(valid(h) for h in pins.values()) and (schema==OLD and pins==self.prepared['oldPresence']['sources'] or schema==TARGET and digest(pins)==self.a['targetSourceSHA256']),'coordinator-final-source-binding')
  # Fixed allowlist from reviewed root hold (not an arbitrary caller path).
  expected={'compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','compose.presence-private.review.yaml','deploy/presence-private-managed-contract.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/release-schema-gate.py','deploy/vps.sh','deploy/messenger-vps.sh','deploy/voice-pilot-guard.sh','deploy/presence-private-managed-adapter.py'};need(set(pins)==expected,'coordinator-final-source-inventory')
  for n,h in pins.items():need(sha(self.m.root_hold.read_fixed(ROOT/n,{self.t.owner},limit=MAX))==h,'coordinator-final-source-byte-drift')
  for k in ('app','platform','messenger','postgres','messenger-postgres','caddy','livekit'):
   i=anchors[k]['id'];need(self.t.docker_view(i,'.Image')==anchors[k]['image'] and self.t.docker_view(i,'.State.Running') is True,'coordinator-final-container-identity');
   if k in ('app','platform','messenger','postgres','messenger-postgres'):need(self.t.docker_view(i,'.State.Health.Status')=='healthy','coordinator-final-container-health')
   if k in ('app','platform','messenger'):need(anchors[k]['image']==p['image'],'coordinator-final-app-image');self.t.run(['/usr/bin/docker','exec',i,'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz'])
  for k,db,role,table,version in (('postgres','phara','phara','phara_schema_migrations',schema['workspace']),('messenger-postgres','messenger','phara_messenger_bootstrap','messenger_schema_migrations',schema['messenger'])):
   q=f"SELECT current_database()='{db}' AND current_user='{role}' AND session_user='{role}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{version})) FROM public.{table});";raw=self.t.run(['/usr/bin/docker','exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000',anchors[k]['id'],'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',role,'-d',db,'-c',q]);need(raw in (b't',b't\n'),'coordinator-final-exact-ledger')
  self.t.run(['/usr/bin/docker','exec',anchors['messenger']['id'],'/usr/local/bin/phara','presence-private-local-state','enabled']);need(self.t.docker_view(anchors['livekit']['id'],'.HostConfig.PortBindings')==anchors['livekit']['ports'],'coordinator-final-sfu-binding');
  if schema==TARGET:
   f='{{range .Config.Env}}{{if eq . "PHARA_MESSENGER_DISCUSSIONS_ENABLED=false"}}false{{end}}{{end}}';need(self.t.run(['/usr/bin/docker','container','inspect','--format',f,anchors['messenger']['id']]) in (b'false',b'false\n'),'coordinator-final-discussions-off')
  # Exact local TLS through Caddy, public DNS/other routes are not an authority.
  cmd=['/usr/bin/curl','--disable','--fail','--silent','--max-time','10','--output','/dev/null','--resolve','phara.friendlyfire.games:443:127.0.0.1','https://phara.friendlyfire.games/readyz'];q=subprocess.run(cmd,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15,env={'PATH':'/usr/bin:/usr/sbin:/bin','LANG':'C'},check=False);need(q.returncode==0 and q.stdout==b'','coordinator-final-local-tls');return True
 def clean_scratch(self):
  self.t.lock();
  for cmd in (('container','ls','--all','--quiet'),('network','ls','--quiet'),('volume','ls','--quiet')):need(self.t.run(['/usr/bin/docker',*cmd,'--filter','label=phara.paired.restore'])==b'','coordinator-plaintext-scratch-remains')
  return True
 def restore_resources_after_verified_health(self,h,receipt):
  need(h==self.h and type(receipt)is dict and self.resources is not None,'coordinator-resource-recovery-scope');
  if receipt.get('status')=='target-ready-markers-cleared':need(receipt=={'status':'target-ready-markers-cleared','schema':TARGET} and self.target_snapshot is not None and self.target_snapshot['sqlStarted'] is True and self.t.deleted,'coordinator-final-target-snapshot');markers=self.target_snapshot['targetMarkers'];schema=TARGET
  else:
   r=self.old_snapshot;need(r is not None and r['sqlStarted'] is False and receipt.get('status')=='old-pre-sql-restored' and receipt.get('schema')==OLD and receipt.get('authorizationSHA256')==h and receipt.get('oldRelease')==self.a['oldRelease'] and receipt.get('originalJournalSHA256')==r.get('recoveryOriginalJournalSHA256'),'coordinator-final-old-snapshot');archive=ROOT/'.schema-maintenance'/('paired-'+self.a['preparedSHA256'])/'verified-receipts'/'pre-sql-recovery-verified.json';need(self.m.root_hold.read_fixed(archive,{self.t.owner},0o600)==canon(receipt),'coordinator-final-old-durable-receipt');markers={'presence':self.prepared['oldPresence'],'voice':self.prepared['oldVoice']};schema=OLD
  return self.swap.restore_after_verified(lambda:self.exact_runtime(markers,schema) and self.clean_scratch())
 def abort_before_outage_resources(self,a,h,resources):
  self.scope(a,h);self.t.lock();need(self.target_snapshot is None and self.old_snapshot is None and self.t.identity is None and not self.t.deleted,'coordinator-abort-after-outage');markers={'presence':self.prepared['oldPresence'],'voice':self.prepared['oldVoice']};need(self.exact_runtime(markers,OLD) and self.clean_scratch(),'coordinator-abort-old-health');
  if self.swap.disabled:return self.swap.restore_after_verified(lambda:self.exact_runtime(markers,OLD) and self.clean_scratch())
  need(not self.swap.attempted,'coordinator-ambiguous-swap-attempt');return True

def production(*unused):need(valid(REVIEWED_ROOT_CONTROLLER_PROOF_SHA256),'coordinator-production-admission-closed');raise Refused('root-capability-and-exact-final-launcher-required')
