"""Closed successor single-approval machine receipt orchestrator. Actual old
controllers/gates retained; no CLI or executable production admission. The
separate trusted root coordinator must implement approved resource preparation,
read-only preapproval handshake, actual hold and exact old recovery. No fallback
to the old human confirm callback or caller-supplied synthetic restore receipts.
"""
import hashlib,json,re,time
OLD={'workspace':72,'messenger':11};TARGET={'workspace':74,'messenger':13};PARTIAL={'workspace':74,'messenger':11};HEX=re.compile('[a-f0-9]{64}');REVIEWED_STREAMLINED_ACCEPTANCE_SHA256=None
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def digest(v):return hashlib.sha256(canon(v)).hexdigest()
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def admission(acceptance):need(valid(REVIEWED_STREAMLINED_ACCEPTANCE_SHA256) and type(acceptance)is dict and digest(acceptance)==REVIEWED_STREAMLINED_ACCEPTANCE_SHA256,'streamlined-production-admission-closed')

def store_class(base,p,m,root,prepared,actual,receipt_pin,acceptance):
 class Store(base):
  def verify_ready_for_drain(self,approval):
   self.lock();admission(acceptance);need(approval==prepared and root.preflight()==actual['rootPreflightSHA256'] and root.keys()==actual['privateKeysSHA256'],'streamlined-root-preflight-drift');m.observation.verify_original_verifier(p);p.verify_pins();p.exact('oldChecks',OLD,prepared['oldPresence']['scope']);p.verify_backup_helpers('old');need(m.binding.backup_images(p,prepared)==actual['backupImages'] and p.backup_only.verify_receipt_preflight(p,actual['backupImages'],receipt_pin),'streamlined-image-transport-drift');need(m.render.Render(p,None).preflight(prepared)==actual['render'] and m.recipient.measure_capacity(p,{'phase':'approved-drain','sqlStarted':False,'approved':prepared})==actual['capacity'],'streamlined-render-capacity-drift');return True
  def verify_promoted(self,r):
   self.lock();admission(acceptance);return m.observation.verify_promoted_observation(p,m.adapter.CombinedJournal(self),r,root)
 return Store

class Driver:
 def __init__(self,preflight,modules,root_coordinator,recovery_coordinator,acceptance):self.p=preflight;self.m=modules;self.root=root_coordinator;self.recovery=recovery_coordinator;self.acceptance=acceptance;self.j=None;self.machine=None;self.resources=None
 def now(self):return int(time.time())
 def run(self,prepared,authorization,explicit_operator_digest):
  admission(self.acceptance);p=self.p;m=self.m;p.host.lock();state=m.policy.approve(authorization,explicit_operator_digest,self.now());a=state.auth();need(digest(prepared)==a['preparedSHA256'],'streamlined-prepared-scope');actual_approved=a['actualPreflight'];need(self.root.preflight()==actual_approved['rootPreflightSHA256'] and self.root.keys()==actual_approved['privateKeysSHA256'],'streamlined-preapproval-root-drift');images=m.binding.backup_images(p,prepared);render=m.render.Render(p,None).preflight(prepared);need(images==actual_approved['backupImages'] and digest(render)==actual_approved['renderReceiptSHA256'] and p.manifest['files']['deploy/schema-backup-receipt.py']==actual_approved['transportAdapterSHA256'],'streamlined-preapproval-product-drift')
  # Root coordinator is a NEW reviewed typed boundary, not the legacy broker.
  # It verifies the actual single approval independently, then installs exact
  # public receipt transport and temporary exact swap plan, no service mutation.
  try:
   self.resources=self.root.prepare_approved_resources(authorization,explicit_operator_digest);need(type(self.resources)is dict and set(self.resources)=={'authorizationSHA256','swapReceiptSHA256','receiptCopySHA256','capacityProjectionSHA256'} and self.resources['authorizationSHA256']==explicit_operator_digest and self.resources['receiptCopySHA256']==actual_approved['transportAdapterSHA256'] and self.resources['capacityProjectionSHA256']==actual_approved['capacityProjectionSHA256'] and valid(self.resources['swapReceiptSHA256']),'streamlined-root-resource-actual-receipt');capacity=m.recipient.measure_capacity(p,{'phase':'approved-drain','sqlStarted':False,'approved':prepared});need(digest(capacity)==actual_approved['capacityProjectionSHA256'],'streamlined-actual-capacity-projection-drift');receipt_pin=p.backup_only.preflight_receipt_transport(p,images);need(valid(receipt_pin),'streamlined-real-transport-pin');actual={'rootPreflightSHA256':actual_approved['rootPreflightSHA256'],'privateKeysSHA256':actual_approved['privateKeysSHA256'],'backupImages':images,'render':render,'capacity':capacity};p.store=store_class(m.adapter.SecureStore,p,m,self.root,prepared,actual,receipt_pin,self.acceptance)(p.host.lock);self.j=m.adapter.CombinedJournal(p.store);r=p.authorize_prepared(prepared,a['preparedSHA256'],self.now());self.machine=m.machine.Machine(p,self.j,m,state);r=self.machine.bind_initial(r);r=self.j.update(r,'approved-drain',rootPreflightSHA256=actual['rootPreflightSHA256'],privateKeysSHA256=actual['privateKeysSHA256'],capacitySHA256=digest(capacity),singleApprovedResourcesSHA256=digest(self.resources))
   m.binding.prepare_directories(p,self.j,r);need(self.root.prepare_stores() is True,'streamlined-exact-root-cipher-stores');recipient=m.recipient.Recipient(p,self.j,r);r,recipient_pin=self.machine.recipient(r,recipient,images['old']['workspace']);r=self.machine.transport(r,images,receipt_pin,self.now(),online=None)
   # Actual transport and fresh preflight completed while writers still live.
   need(p.backup_only.verify_receipt_preflight(p,images,receipt_pin),'streamlined-fresh-transport-drift');need(m.recipient.measure_capacity(p,{'phase':'approved-drain','sqlStarted':False,'approved':prepared})==capacity,'streamlined-fresh-capacity-drift');need(m.render.Render(p,self.j).preoutage(r,render)==render,'streamlined-fresh-render-drift');fresh={'authorizationSHA256':explicit_operator_digest,'rootPreflightSHA256':self.root.preflight(),'privateKeysSHA256':self.root.keys(),'renderReceiptSHA256':digest(render),'backupImages':m.binding.backup_images(p,prepared),'actualNoSwapCapacitySHA256':digest(capacity),'transportReceiptSHA256':self.machine.s.transportReceiptSHA256};r=self.machine.outage(r,fresh,self.now());r=self.j.update(r,'hold-dispatched');hold=self.root.apply();need(self.root.readback()==hold,'streamlined-actual-hold');r=self.j.update(r,'hold-verified',holdIdentitySHA256=hold);ingress=m.ingress.Ingress(p,self.j,self.root);r=ingress.drain(r,self.now());r=self.machine.old_barrier(r,self.root,self.now())
   cap=m.capture.capture_class(p.backup_only.QuiescentCapture,recipient,recipient_pin)(p,self.j);restore=m.restore.Restore(p,self.j,recipient,recipient_pin,capacity);store=m.receipts.DurableReceipts(p,self.j,r);captured=cap.capture_pair(r,'old',images['old'],digest({'combinedApprovalSHA256':r['approvalSHA256'],'which':'old','backupImages':images['old']}));r=self.machine.actual_pair(r,'old',captured,restore,store);r=self.machine.claim_sql(r,self.root,self.now());r,cmd=self.j.claim_workspace(r,r['approved']['stage'],p.manifest);self.execute_migration(r,cmd);r=self.j.workspace_verified(r,p.stopped_evidence(r,'partialChecks',PARTIAL));r=self.machine.workspace_verified(r,self.root,self.now());r,cmd=self.j.claim_messenger(r,r['approved']['stage'],p.manifest);self.execute_migration(r,cmd);r=self.j.target_verified(r,p.stopped_evidence(r,'targetChecks',TARGET));r=self.machine.target_verified(r,self.now())
   r,helper_pin=self.machine.helper(r,p.manifest['backupStacks']);r=m.helper_promotion.promote_verified(self.j,r,p,helper_pin);captured=cap.capture_pair(r,'target',images['target'],digest({'combinedApprovalSHA256':r['approvalSHA256'],'which':'target','backupImages':images['target']}));r=self.machine.actual_pair(r,'target',captured,restore,store);r,promote_pin=self.machine.controller(r);r=p.promotion.promote_verified(p,self.j,r,promote_pin);renderer=m.render.Render(p,self.j);r,plan=m.compose_promotion.promote_verified(self.j,r,p,renderer,render);runtime=m.runtime.Runtime(p,self.j,ingress,m.render,m.adapter,self.root,m.broker.KeyWitness(self.root),m.release_state);r,health=runtime.transition(r,plan);r=m.marker.convert_held(self.j,r,health,self.root);result=m.marker.reopen_and_clear(self.j,r,health,self.root,m.gateway.Gateway(p,self.j,ingress,self.root,health));need(result=={'status':'target-ready-markers-cleared','schema':TARGET},'streamlined-final-target');self.root.restore_resources_after_verified_health(explicit_operator_digest,result);return result
  except (Exception,KeyboardInterrupt):
   # Actual durable journal is authoritative. Never rely on stale in-memory
   # state to allow old startup after a SQL claim, even if a callback failed.
   self.fail_closed(authorization,explicit_operator_digest);raise
 def execute_migration(self,r,command):
  need(r['phase'] in ('workspace-sql-dispatched','messenger-sql-dispatched') and r['sqlStarted'] is True and self.root.readback()==r['holdIdentitySHA256'] and self.root.keys()==r['privateKeysSHA256'],'streamlined-migration-witness');expected=self.m.adapter.migration_commands(r['approved']['stage'],r['approved']['plan']['targetRelease'],{**r,'phase':'migration-started'},self.p.manifest);index=0 if r['phase']=='workspace-sql-dispatched' else 1;argv=command['argv'];need(type(argv)is tuple and argv==expected['commands'][index] and command['env']==expected['env'] and argv[0]=='/usr/bin/docker','streamlined-fixed-migrator');self.p.runner.docker(*argv[1:],env=command['env'],timeout=600)
 def fail_closed(self,authorization,explicit_operator_digest):
  # Do not infer absence from an exception reading the journal. Actual recovery
  # coordinator independently observes exact current markers/SQL/old IDs/hold.
  # It is a separately reviewed typed adapter; ambiguous observations remain
  # sticky, no arbitrary root shell or bypass. Old recovery is never called
  # after any actual SQL claim, or when durable observation is unavailable.
  if self.j is None:
   self.recovery.abort_before_outage(authorization,explicit_operator_digest,self.resources);return
  try:r=self.j.active();self.j.exact(r)
  except Exception:return # uncertain marker: preserve all state for review
  if r.get('sqlStarted') is not False:return # sticky after SQL, no auto old start/SQL retry
  if self.machine is None:return # exact journal exists but single authorization not yet bound
  observed=self.recovery.observe_pre_sql(self.p,self.j,r,authorization,explicit_operator_digest);decision=self.m.policy.failure(self.machine.s,observed)
  if decision['action']=='abort-before-outage-retain-probe-material':self.recovery.abort_preoutage_journal(self.p,self.j,r,authorization,explicit_operator_digest,self.resources)
  elif decision['action']=='auto-exact-pre-sql-old-recovery':self.recovery.recover_verified_old(self.p,self.j,r,authorization,explicit_operator_digest,observed,decision,self.resources)
  # Otherwise preserve sticky marker and all encrypted resources. No fallback.
