"""Successor actual machine receipt binding. No CLI, no admission, no operator
prompt or generic auto-confirm. Consumes existing authenticated helper/restore
outputs through the existing durable store, rechecks actual catalog/cleanup,
and binds typed machine records to one independently approved authorization.
The old multi-prompt journal methods remain unchanged.
"""
import hashlib,json,re,time
HEX=re.compile('[a-f0-9]{64}');KINDS=('workspace','messenger');OLD={'workspace':72,'messenger':11};TARGET={'workspace':73,'messenger':13}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(b):return hashlib.sha256(b).hexdigest()
def digest(v):return sha(canon(v))
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
class Machine:
 def __init__(self,preflight,journal,modules,policy_state):self.p=preflight;self.j=journal;self.m=modules;self.s=policy_state
 def exact(self,r):
  self.j.exact(r);a=self.s.auth();need(r.get('singleOperatorApprovalSHA256')==self.s.singleOperatorApprovalSHA256 and r.get('streamlinedAuthorization')==a and digest(a)==self.s.singleOperatorApprovalSHA256 and r['approvalSHA256']==a['preparedSHA256'] and r['approved']['plan']['scopeSHA256']==a['scopeSHA256'] and r['approved']['plan']['oldRelease']==a['oldRelease'] and r['approved']['plan']['targetRelease']==a['targetRelease'],'machine-human-scope')
 def bind_initial(self,r):
  self.j.exact(r);a=self.s.auth();need(self.s.phase=='authorized' and r['phase']=='approved-drain' and r['sqlStarted'] is False and r['approvalSHA256']==a['preparedSHA256'] and 'singleOperatorApprovalSHA256' not in r,'machine-initial-scope');return self.j.update(r,'approved-drain',singleOperatorApprovalSHA256=self.s.singleOperatorApprovalSHA256,streamlinedAuthorization=a,machineReceipts={})
 def add(self,r,label,value,phase=None,**fields):
  self.exact(r);need(label in ('recipient','transport','outage','oldBarrier','oldPrepoint','sqlClaim','targetVerified','targetPostpoint','helperPromotion','controllerPromotion') and type(value)is dict and label not in r['machineReceipts'],'machine-receipt-once');entry={'kind':label,'authorizationSHA256':self.s.singleOperatorApprovalSHA256,'receiptSHA256':digest(value)};receipts={**r['machineReceipts'],label:entry};return self.j.update(r,phase or r['phase'],machineReceipts=receipts,**fields)
 def recipient(self,r,recipient,backup):
  self.exact(r);a=self.s.auth();need(r['phase']=='approved-drain' and not r['sqlStarted'],'machine-recipient-phase');v=recipient.generate(r,backup);need(set(v)=={'combinedApprovalSHA256','oldRelease','targetRelease','originalRecipientsSHA256','maintenanceRecipientSHA256','isolatedRecipientsSHA256'} and v['combinedApprovalSHA256']==r['approvalSHA256'] and v['oldRelease']==a['oldRelease'] and v['targetRelease']==a['targetRelease'] and all(valid(v[k]) for k in ('originalRecipientsSHA256','maintenanceRecipientSHA256','isolatedRecipientsSHA256')),'machine-recipient-actual');pin=digest(v);r=self.add(r,'recipient',v,recipientApprovalSHA256=pin,recipientMachineReceiptSHA256=pin,recipientFingerprintSHA256=v['maintenanceRecipientSHA256']);return r,pin
 def transport(self,r,images,receipt_pin,now,online=None):
  self.exact(r);need(r['phase']=='approved-drain' and self.p.backup_only.verify_receipt_preflight(self.p,images,receipt_pin),'machine-real-transport-witness');a=self.s.auth();v={'authorizationSHA256':self.s.singleOperatorApprovalSHA256,'preparedSHA256':a['preparedSHA256'],'transportAdapterSHA256':a['actualPreflight']['transportAdapterSHA256'],'recipientFingerprintSHA256':r['recipientFingerprintSHA256'],'probeImages':images,'actualBindProbeSHA256':receipt_pin,'onlineProbe':online};self.s=self.m.policy.verified_transport(self.s,v,now);return self.add(r,'transport',v,receiptTransportSHA256=receipt_pin,transportMachineReceiptSHA256=digest(v))
 def outage(self,r,fresh,now):
  self.exact(r);need(r['phase']=='approved-drain' and not r['sqlStarted'],'machine-outage-phase');self.s=self.m.policy.start_outage(self.s,fresh,now);return self.add(r,'outage',fresh,outageStartedAt=now)
 def old_barrier(self,r,hold,now):
  self.exact(r);need(r['phase']=='writers-stopped' and not r['sqlStarted'] and hold.readback()==r['holdIdentitySHA256'],'machine-old-barrier-hold');proof=self.p.stopped_evidence(r,'oldChecks',OLD);need(proof['barrier'] is True and proof['oldCatalogue'] is True,'machine-old-barrier-actual');a=self.s.auth();catalog=self.p.exact('oldChecks',OLD,r['approved']['oldPresence']['scope']);v={'authorizationSHA256':self.s.singleOperatorApprovalSHA256,'schema':OLD,'scopeSHA256':a['scopeSHA256'],'immutableAnchorsSHA256':a['immutableAnchorsSHA256'],'barrierSHA256':digest({'actual':proof,'barrierAt':r['barrierAt'],'hold':r['holdIdentitySHA256']}),'catalogueAclSHA256':digest(catalog),'holdIdentitySHA256':r['holdIdentitySHA256']};self.s=self.m.policy.writers_stopped(self.s,v,now);return self.add(r,'oldBarrier',v,oldMachineBarrierSHA256=self.s.oldBarrierSHA256)
 def cleanup(self,r,side,restored,isolated):
  self.exact(r);observed={}
  for k in KINDS:
   project=isolated.project(r,side,k);need(type(project)is str and re.fullmatch('phara-'+k+'-restore-[a-z0-9]{6,32}',project) and sha(project.encode('ascii'))==restored[k]['restoreProjectSHA256'],'machine-cleanup-project-binding');label='label=com.docker.compose.project='+project;results=[]
   for command in (('container','ls','--all','--quiet','--filter',label),('network','ls','--quiet','--filter',label),('volume','ls','--quiet','--filter',label)):
    raw=self.p.runner.docker(*command,timeout=30);need(raw==b'','machine-isolated-cleanup-remains');results.append(sha(raw))
   observed[k]={'projectSHA256':sha(project.encode('ascii')),'observedEmptySHA256s':results}
  return digest(observed)
 def actual_pair(self,r,side,captured,isolated,store):
  self.exact(r);need(side in ('old','target') and r['phase']==('writers-stopped' if side=='old' else 'target-schema-verified'),'machine-pair-phase');# Existing actual helper output, exact project and cleanup, durable write/readback.
  self.m.receipts.capture_independent_pair(self.p,self.j,r,side,captured,isolated,store);now=int(time.time());value=store.read(side+'.json');need(set(value)=={'capture','captureSHA256','restored','pairSHA256','restoreSHA256','approvalSHA256'} and value['approvalSHA256']==r['approvalSHA256'] and self.m.receipts.capture_binding(r,side,value['capture'])==value['captureSHA256'],'machine-durable-receipt-binding');checks='oldChecks' if side=='old' else 'targetChecks';schemas=OLD if side=='old' else TARGET;proof=self.p.stopped_evidence(r,checks,schemas);need(proof['barrier'] is True,'machine-pair-barrier');barrier=r['barrierAt'] if side=='old' else r['targetAt'];pair=self.p.contract.pair(self.p.manifest,side,value['capture']['status'],value['restored'],r['approved']['plan']['scopeSHA256'],barrier,now);need(pair==(value['pairSHA256'],value['restoreSHA256']),'machine-pair-digest');clean=self.cleanup(r,side,value['restored'],isolated);a=self.s.auth();v={'authorizationSHA256':self.s.singleOperatorApprovalSHA256,'side':side,'schema':schemas,'release':a[side+'Release'],'scopeSHA256':a['scopeSHA256'],'recipientFingerprintSHA256':r['recipientFingerprintSHA256'],'pairSHA256':pair[0],'restoreSHA256':pair[1],'durableReceiptSHA256':digest(value),'cleanupSHA256':clean,'barrierSHA256':self.s.oldBarrierSHA256 if side=='old' else digest({'actual':proof,'barrierAt':barrier})};self.s=self.m.policy.pair(self.s,v,side,now)
  # This is deliberately not legacy bind_prepoint(operator_approval_digest).
  # Single approved policy and exact actual durable receipt are separate facts.
  field='prepoint' if side=='old' else 'postpoint';label='oldPrepoint' if side=='old' else 'targetPostpoint';phase='prepoint-verified' if side=='old' else 'postpoint-verified';point={'pairSHA256':pair[0],'restoreSHA256':pair[1],'machineReceiptAuthorizationSHA256':digest(v)};return self.add(r,label,v,phase,**{field:point})
 def claim_sql(self,r,hold,now):
  self.exact(r);need(r['phase']=='prepoint-verified' and r['sqlStarted'] is False and hold.readback()==r['holdIdentitySHA256'],'machine-sql-before-claim');proof=self.p.stopped_evidence(r,'oldChecks',OLD);need(proof['barrier'] is True and proof['oldCatalogue'] is True,'machine-fresh-old-barrier');catalog=self.p.exact('oldChecks',OLD,r['approved']['oldPresence']['scope']);fresh={'authorizationSHA256':self.s.singleOperatorApprovalSHA256,'oldBarrierSHA256':self.s.oldBarrierSHA256,'pairSHA256':r['prepoint']['pairSHA256'],'restoreSHA256':r['prepoint']['restoreSHA256'],'freshCatalogueAclSHA256':digest(catalog),'freshHoldIdentitySHA256':hold.readback(),'freshKeysSHA256':hold.keys()};self.s=self.m.policy.claim_sql(self.s,fresh,now);r=self.add(r,'sqlClaim',fresh);return self.j.migration_started(r,now,proof['barrier'],proof['oldCatalogue'])
 def target_verified(self,r,now):
  self.exact(r);need(r['phase']=='target-schema-verified' and r['sqlStarted'] is True and r['targetVerified'] is True,'machine-target-phase');actual=self.p.exact('targetChecks',TARGET,r['approved']['oldPresence']['scope']);v={'authorizationSHA256':self.s.singleOperatorApprovalSHA256,'schema':TARGET,'scopeSHA256':r['approved']['plan']['scopeSHA256'],'steps':list(self.m.policy.STEPS),'actualLedgerCatalogueAclSHA256':digest(actual),'retainedOldPrepointSHA256':r['prepoint']['pairSHA256']};self.s=self.m.policy.target_verified(self.s,v,now);return self.add(r,'targetVerified',v)
 def helper(self,r,pins):
  self.exact(r);need(r['phase']=='target-schema-verified' and r['sqlStarted'] and r['prepoint'],'machine-helper-phase');v={'combinedApprovalSHA256':r['approvalSHA256'],'targetRelease':r['approved']['plan']['targetRelease'],'artifactSHA256':r['approved']['artifactSHA256'],'oldStacks':pins['old'],'targetStacks':pins['target'],'prepointSHA256':r['prepoint']['pairSHA256'],'preRestoreSHA256':r['prepoint']['restoreSHA256']};pin=digest(v);return self.add(r,'helperPromotion',v),pin
 def controller(self,r):
  self.exact(r);need(r['phase']=='postpoint-verified' and r['postpoint'] and self.s.phase=='target-postpoint-verified','machine-controller-phase');v=self.p.promotion.promotion_approval(r,self.p.promotion_candidate);pin=digest(v);return self.add(r,'controllerPromotion',v),pin
