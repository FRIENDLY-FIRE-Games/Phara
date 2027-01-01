"""One reviewed operator sequence over actual paired maintenance adapters.
No CLI, no privilege acquisition, no production admission yet. The explicit
reviewed acceptance pin remains unset until actual new restore proof and
complete driver review; existing canonical SecureStore is unmodified.
"""
import hashlib,json,os,pathlib,re,stat,time
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');OLD={'workspace':72,'messenger':11};TARGET={'workspace':73,'messenger':13}
REVIEWED_ACCEPTANCE_SHA256=None
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def acceptance_gate(acceptance):
    # Deliberately closed; do not set from caller request or synthetic fixture
    # alone. Later reviewed source must pin exact successful actual new driver,
    # final target source and full operator review acceptance artifact.
    need(type(REVIEWED_ACCEPTANCE_SHA256) is str and HEX.fullmatch(REVIEWED_ACCEPTANCE_SHA256) and type(acceptance) is dict and sha(canonical(acceptance))==REVIEWED_ACCEPTANCE_SHA256,'reviewed-executable-operator-admission-unavailable')
def backup_images(p,prepared):
    p.host.lock();images={}
    for w in ('old','target'):
        release=prepared['plan'][w+'Release'];need(HEX.fullmatch(release),'operator-backup-release');tag='phara-backup:'+release;image=p.runner.view('image',tag,'.Id');need(type(image) is str and IMAGE.fullmatch(image),'operator-backup-image');p.runner.image_pin(tag,image);need(p.runner.view('image',tag,'.Config.User')=='10001:10001' and p.runner.view('image',tag,'(index .Config.Labels "org.opencontainers.image.revision")')==release,'operator-backup-artifact-identity');images[w]={k:{'tag':tag,'image':image} for k in ('workspace','messenger')}
    return images
def prepare_directories(p,j,r):
    j.exact(r);p.host.lock();need(r['phase']=='approved-drain' and not r['sqlStarted'] and HEX.fullmatch(r['approvalSHA256']),'operator-directory-phase');base=ROOT/'.schema-maintenance';owner=os.geteuid()
    if not os.path.lexists(base):os.mkdir(base,0o700)
    s=base.lstat();need(base.resolve(strict=True)==base and stat.S_ISDIR(s.st_mode) and s.st_uid==owner and stat.S_IMODE(s.st_mode)==0o700,'operator-owned-maintenance-directory');dest=base/('paired-'+r['approvalSHA256']);need(not os.path.lexists(dest),'operator-maintenance-directory-collision');os.mkdir(dest,0o700)
    for name in ('age-material','verified-receipts','retained-controllers'):os.mkdir(dest/name,0o700)
    fd=os.open(base,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(fd)
    finally:os.close(fd)
    fd=os.open(dest,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:os.fsync(fd)
    finally:os.close(fd)
    return dest
def store_class(base,p,adapter,observation,recipient_module,render_module,root_client,prepared,render_receipt,root_pin,key_pin,images,capacity,receipt_pin,acceptance):
    # Concrete read-only fresh observations; never a supplied readiness bool.
    class ReviewedStore(base):
        def verify_ready_for_drain(self,approval):
            self.lock();acceptance_gate(acceptance);need(approval==prepared and root_client.preflight()==root_pin and root_client.keys()==key_pin,'operator-preflight-root-drift');observation.verify_original_verifier(p);p.verify_pins();p.exact('oldChecks',OLD,prepared['oldPresence']['scope']);p.verify_backup_helpers('old');need(backup_images(p,prepared)==images,'operator-backup-image-drift');need(p.backup_only.verify_receipt_preflight(p,images,receipt_pin),'operator-receipt-preflight-drift');need(render_module.Render(p,None).preflight(prepared)==render_receipt,'operator-render-drift');actual=recipient_module.measure_capacity(p,{'phase':'approved-drain','sqlStarted':False,'approved':prepared});need(actual==capacity,'operator-capacity-drift');return True
        def verify_promoted(self,r):
            self.lock();acceptance_gate(acceptance);return observation.verify_promoted_observation(p,adapter.CombinedJournal(self),r,root_client)
    return ReviewedStore
class Driver:
    def __init__(self,preflight,modules,root_client,operator,acceptance):self.p=preflight;self.m=modules;self.root=root_client;self.operator=operator;self.acceptance=acceptance
    def confirm(self,label,value):
        digest=sha(canonical(value));need(self.operator.confirm_exact(label,value,digest)==digest,'operator-exact-approval-required');return digest
    def run(self,prepared,approved_sha):
        # Do not let a caller pass synthetic restore receipt, target health,
        # arbitrary argv, or a flag to bypass the real admission. This remains
        # unreachable until separately reviewed acceptance source is pinned.
        acceptance_gate(self.acceptance);p=self.p;m=self.m;p.host.lock();need(sha(canonical(prepared))==approved_sha,'operator-initial-approval');root_pin=self.root.preflight();key_pin=self.root.keys();images=backup_images(p,prepared);capacity=m.recipient.measure_capacity(p,{'phase':'approved-drain','sqlStarted':False,'approved':prepared});render_receipt=m.render.Render(p,None).preflight(prepared);need(all(type(x) is str and HEX.fullmatch(x) for x in (root_pin,key_pin)),'operator-root-preflight-digests');receipt_pin=p.backup_only.preflight_receipt_transport(p,images);need(type(receipt_pin) is str and HEX.fullmatch(receipt_pin),'operator-receipt-preflight-digest')
        # Exact pre-interruption user review covers root hold, images, bounded
        # storage, unchanged active features and planned outage. No root action.
        self.confirm('pre-interruption-exact-plan',{'combinedApprovalSHA256':approved_sha,'rootPreflightSHA256':root_pin,'privateKeysSHA256':key_pin,'backupImages':images,'capacity':capacity,'renderReceiptSHA256':sha(canonical(render_receipt)),'receiptTransportSHA256':receipt_pin})
        cls=store_class(m.adapter.SecureStore,p,m.adapter,m.observation,m.recipient,m.render,self.root,prepared,render_receipt,root_pin,key_pin,images,capacity,receipt_pin,self.acceptance);p.store=cls(p.host.lock);j=m.adapter.CombinedJournal(p.store);r=p.authorize_prepared(prepared,approved_sha,int(time.time()));r=j.update(r,'approved-drain',rootPreflightSHA256=root_pin,privateKeysSHA256=key_pin,capacitySHA256=sha(canonical(capacity)))
        prepare_directories(p,j,r);need(self.root.prepare_stores() is True,'operator-cipher-store-preparation');rec=m.recipient.Recipient(p,j,r);recipient_value=rec.generate(r,images['old']['workspace']);recipient_sha=self.confirm('dedicated-retained-recovery-recipient',recipient_value);r=j.update(r,'approved-drain',recipientApprovalSHA256=recipient_sha)
        need(p.backup_only.verify_receipt_preflight(p,images,receipt_pin),'operator-receipt-pre-interruption-drift');r=j.update(r,'hold-dispatched');hold_pin=self.root.apply();need(self.root.readback()==hold_pin,'operator-hold-readback');r=j.update(r,'hold-verified',holdIdentitySHA256=hold_pin);ingress=m.ingress.Ingress(p,j,self.root);r=ingress.drain(r,int(time.time()))
        cap_class=m.capture.capture_class(p.backup_only.QuiescentCapture,rec,recipient_sha);cap=cap_class(p,j);restore=m.restore.Restore(p,j,rec,recipient_sha,capacity);store=m.receipts.DurableReceipts(p,j,r)
        captured=cap.capture_pair(r,'old',images['old'],sha(canonical({'combinedApprovalSHA256':r['approvalSHA256'],'which':'old','backupImages':images['old']})));point=m.receipts.capture_independent_pair(p,j,r,'old',captured,restore,store);pre_sha=self.confirm('exact-independent-old-recovery-point',{'combinedApprovalSHA256':r['approvalSHA256'],'pairSHA256':point['pairSHA256'],'restoreSHA256':point['restoreSHA256']});r=m.receipts.bind_pair_from_store(p,j,r,'old',store,pre_sha)
        evidence=p.stopped_evidence(r,'oldChecks',OLD);r=j.migration_started(r,int(time.time()),evidence['barrier'],evidence['oldCatalogue']);r,cmd=j.claim_workspace(r,r['approved']['stage'],p.manifest);self.execute_migration(r,cmd);r=j.workspace_verified(r,p.stopped_evidence(r,'partialChecks',{'workspace':73,'messenger':11}));r,cmd=j.claim_messenger(r,r['approved']['stage'],p.manifest);self.execute_migration(r,cmd);r=j.target_verified(r,p.stopped_evidence(r,'targetChecks',TARGET))
        pins=p.manifest['backupStacks'];helper_approval={'combinedApprovalSHA256':r['approvalSHA256'],'targetRelease':r['approved']['plan']['targetRelease'],'artifactSHA256':r['approved']['artifactSHA256'],'oldStacks':pins['old'],'targetStacks':pins['target'],'prepointSHA256':r['prepoint']['pairSHA256'],'preRestoreSHA256':r['prepoint']['restoreSHA256']};helper_sha=self.confirm('exact-target-backup-helper-promotion',helper_approval);r=m.helper_promotion.promote_verified(j,r,p,helper_sha)
        captured=cap.capture_pair(r,'target',images['target'],sha(canonical({'combinedApprovalSHA256':r['approvalSHA256'],'which':'target','backupImages':images['target']})));m.receipts.capture_independent_pair(p,j,r,'target',captured,restore,store);r=m.receipts.bind_pair_from_store(p,j,r,'target',store)
        promotion_sha=self.confirm('exact-target-controller-promotion',p.promotion.promotion_approval(r,p.promotion_candidate));r=p.promotion.promote_verified(p,j,r,promotion_sha);renderer=m.render.Render(p,j);r,plan=m.compose_promotion.promote_verified(j,r,p,renderer,render_receipt);runtime=m.runtime.Runtime(p,j,ingress,m.render,m.adapter,self.root,m.broker.KeyWitness(self.root),m.release_state);r,health=runtime.transition(r,plan);r=m.marker.convert_held(j,r,health,self.root);return m.marker.reopen_and_clear(j,r,health,self.root,m.gateway.Gateway(p,j,ingress,self.root,health))
    def execute_migration(self,r,command):
        # Actual journal claim already persisted. Re-observe exact hold and
        # key witness before each of two approved fixed migrator invocations.
        need(r['phase'] in ('workspace-sql-dispatched','messenger-sql-dispatched') and r['sqlStarted'] is True and self.root.readback()==r['holdIdentitySHA256'] and self.root.keys()==r['privateKeysSHA256'],'operator-migration-witness');expected=self.m.adapter.migration_commands(r['approved']['stage'],r['approved']['plan']['targetRelease'],{**r,'phase':'migration-started'},self.p.manifest);index=0 if r['phase']=='workspace-sql-dispatched' else 1;argv=command['argv'];need(type(argv) is tuple and argv==expected['commands'][index] and command['env']==expected['env'] and argv[0]=='/usr/bin/docker','operator-fixed-migrator');self.p.runner.docker(*argv[1:],env=command['env'],timeout=600)
