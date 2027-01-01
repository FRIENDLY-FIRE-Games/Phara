"""Pure review-only successor authorization and failure contract. No production
entrypoint, IO, automatic approval, migration, marker or service action.
Actual trusted host adapters must supply the independently observed evidence;
these deterministic checks do not prove that a digest is factual by themselves.
"""
from dataclasses import dataclass,replace
import hashlib,json,re
HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');OLD={'workspace':72,'messenger':11};PARTIAL={'workspace':74,'messenger':11};TARGET={'workspace':74,'messenger':13};STEPS=('workspace-M073','workspace-M074','messenger-M012','messenger-M013');POLICY={'steps':list(STEPS),'transactionGroups':[list(STEPS[:2]),list(STEPS[2:])],'partialStartupAllowed':False,'preserveExistingFlags':True,'additionalDeliveryEnabled':False,'originalRecipientsUnchanged':True,'dedicatedRecipientRetained':True,'preSQLRecovery':'exact-old-identities-only','postSQLRecovery':'sticky-no-old-restart-or-retry','swap':'exact-temporary-plan-only','deleteBackupMaterial':False}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(v):return hashlib.sha256(v).hexdigest()
def digest(v):return sha(canon(v))
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
POLICY_BYTES=canon(POLICY)
def pins(v,names):return type(v)is dict and set(v)==set(names) and all(valid(x) for x in v.values())
def swap_plan(v):
 need(type(v)is dict and v.get('mode') in ('none','temporary-exact-file'),'swap-plan')
 if v['mode']=='none':need(set(v)=={'mode'},'swap-none-shape');return
 need(set(v)=={'mode','path','bytes','usedBytes','priority','availableMemoryBytes','resourceProjectionSHA256'} and v['path']=='/swap.img' and type(v['bytes'])is int and v['bytes']>0 and type(v['usedBytes'])is int and 0<=v['usedBytes']<=v['bytes'] and type(v['priority'])is int and (v['priority']==-2 or 0<=v['priority']<=32767) and type(v['availableMemoryBytes'])is int and v['availableMemoryBytes']-v['usedBytes']>=3*2**30 and valid(v['resourceProjectionSHA256']),'swap-exact-projection')
def image_plan(v,plan):
 need(type(v)is dict and set(v)=={'old','target'},'backup-image-sides')
 for w in ('old','target'):
  need(set(v[w])=={'workspace','messenger'},'backup-image-kinds')
  for x in v[w].values():need(type(x)is dict and set(x)=={'tag','image'} and x['tag']=='phara-backup:'+plan[w+'Release'] and type(x['image'])is str and IMAGE.fullmatch(x['image']),'backup-image-pin')
def make_authorization(prepared,observed,now,max_outage):
 need(type(now)is int and type(max_outage)is int and 300<=max_outage<=3600,'outage-budget');need(type(prepared)is dict and set(prepared)=={'plan','oldPresence','oldVoice','oldMessengerEnabledSHA256','artifactSHA256','targetSourceSHA256','controllerSHA256','stage','ingressInterruption','voiceInterruption'} and prepared['oldPresence']['schema']==prepared['oldVoice']['schema']==OLD and prepared['ingressInterruption'] is True and prepared['voiceInterruption'] is True,'prepared-old-pair')
 plan=prepared['plan'];need(all(valid(plan[k]) for k in ('oldRelease','targetRelease','scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','privateConfigurationSHA256','activeFlagsSHA256')) and plan['oldRelease']!=plan['targetRelease'] and all(valid(prepared[k]) for k in ('oldMessengerEnabledSHA256','artifactSHA256','targetSourceSHA256','controllerSHA256')) and re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',prepared['stage']) and not re.fullmatch(r'/opt/phara/\.release\.[a-f0-9]{32}',prepared['stage']),'prepared-exact-source-scope');expires=plan['expiresAt'];need(type(expires)is int and now<expires<=now+3600 and max_outage<expires-now,'authorization-expiry-budget')
 need(type(observed)is dict and set(observed)=={'rootPreflightSHA256','privateKeysSHA256','backupImages','capacityProjectionSHA256','renderReceiptSHA256','transportAdapterSHA256','swapPlan'} and all(valid(observed[k]) for k in ('rootPreflightSHA256','privateKeysSHA256','capacityProjectionSHA256','renderReceiptSHA256','transportAdapterSHA256')),'actual-preapproval-evidence-shape');image_plan(observed['backupImages'],plan);swap_plan(observed['swapPlan'])
 return {'format':1,'kind':'single-numbered-maintenance-authorization','preparedSHA256':digest(prepared),'oldSchema':OLD,'targetSchema':TARGET,'oldRelease':plan['oldRelease'],'targetRelease':plan['targetRelease'],'scopeSHA256':plan['scopeSHA256'],'incarnationSHA256':plan['incarnationSHA256'],'immutableAnchorsSHA256':plan['immutableAnchorsSHA256'],'activeFlagsSHA256':plan['activeFlagsSHA256'],'artifactSHA256':prepared['artifactSHA256'],'targetSourceSHA256':prepared['targetSourceSHA256'],'controllerSHA256':prepared['controllerSHA256'],'stage':prepared['stage'],'actualPreflight':json.loads(canon(observed)),'issuedAt':now,'expiresAt':expires,'maxPlannedOutageSeconds':max_outage,'policy':json.loads(POLICY_BYTES)}
@dataclass(frozen=True)
class State:
 authorizationBytes:bytes
 singleOperatorApprovalSHA256:str
 approvedAt:int
 phase:str='authorized'
 transportReceiptSHA256:str|None=None
 recipientFingerprintSHA256:str|None=None
 outageStartedAt:int|None=None
 oldBarrierSHA256:str|None=None
 oldPairSHA256:str|None=None
 oldRestoreSHA256:str|None=None
 sqlStarted:bool=False
 workspacePartialSHA256:str|None=None
 targetPairSHA256:str|None=None
 targetRestoreSHA256:str|None=None
 def auth(self):return json.loads(self.authorizationBytes)
def approve(authorization,explicit_operator_digest,now):
 need(type(authorization)is dict and set(authorization)=={'format','kind','preparedSHA256','oldSchema','targetSchema','oldRelease','targetRelease','scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','activeFlagsSHA256','artifactSHA256','targetSourceSHA256','controllerSHA256','stage','actualPreflight','issuedAt','expiresAt','maxPlannedOutageSeconds','policy'} and authorization['kind']=='single-numbered-maintenance-authorization' and authorization['format']==1 and canon(authorization['policy'])==POLICY_BYTES and authorization['oldSchema']==OLD and authorization['targetSchema']==TARGET and valid(explicit_operator_digest) and digest(authorization)==explicit_operator_digest and type(now)is int and authorization['issuedAt']<=now<authorization['expiresAt'] and now+authorization['maxPlannedOutageSeconds']<authorization['expiresAt'],'single-human-exact-approval');need(all(valid(authorization[k]) for k in ('preparedSHA256','oldRelease','targetRelease','scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','activeFlagsSHA256','artifactSHA256','targetSourceSHA256','controllerSHA256')) and authorization['oldRelease']!=authorization['targetRelease'] and type(authorization['maxPlannedOutageSeconds'])is int and 300<=authorization['maxPlannedOutageSeconds']<=3600,'single-human-scope');obs=authorization['actualPreflight'];need(type(obs)is dict and set(obs)=={'rootPreflightSHA256','privateKeysSHA256','backupImages','capacityProjectionSHA256','renderReceiptSHA256','transportAdapterSHA256','swapPlan'} and all(valid(obs[k]) for k in ('rootPreflightSHA256','privateKeysSHA256','capacityProjectionSHA256','renderReceiptSHA256','transportAdapterSHA256')),'single-human-observed-scope');image_plan(obs['backupImages'],authorization);swap_plan(obs['swapPlan']);return State(canon(authorization),explicit_operator_digest,now)
def exact(s,when,phase):
 a=s.auth();need(digest(a)==s.singleOperatorApprovalSHA256 and s.phase==phase and type(when)is int and s.approvedAt<=when<a['expiresAt'],'authorization-phase-expiry');return a
def verified_transport(s,receipt,now):
 a=exact(s,now,'authorized');need(type(receipt)is dict and set(receipt)=={'authorizationSHA256','preparedSHA256','transportAdapterSHA256','recipientFingerprintSHA256','probeImages','actualBindProbeSHA256','onlineProbe'} and receipt['authorizationSHA256']==s.singleOperatorApprovalSHA256 and receipt['preparedSHA256']==a['preparedSHA256'] and receipt['transportAdapterSHA256']==a['actualPreflight']['transportAdapterSHA256'] and receipt['probeImages']==a['actualPreflight']['backupImages'] and all(valid(receipt[k]) for k in ('recipientFingerprintSHA256','actualBindProbeSHA256')),'actual-preoutage-transport-receipt');online=receipt['onlineProbe'];need(online is None or pins(online,('actualEncryptionProbeSHA256','actualRestoreProbeSHA256','cleanupSHA256')),'optional-online-probe-receipt');return replace(s,phase='transport-verified',transportReceiptSHA256=digest(receipt),recipientFingerprintSHA256=receipt['recipientFingerprintSHA256'])
def start_outage(s,fresh,now):
 a=exact(s,now,'transport-verified');need(now+a['maxPlannedOutageSeconds']<=a['expiresAt'] and type(fresh)is dict and set(fresh)=={'authorizationSHA256','rootPreflightSHA256','privateKeysSHA256','renderReceiptSHA256','backupImages','actualNoSwapCapacitySHA256','transportReceiptSHA256'} and fresh['authorizationSHA256']==s.singleOperatorApprovalSHA256 and fresh['transportReceiptSHA256']==s.transportReceiptSHA256 and fresh['actualNoSwapCapacitySHA256']==a['actualPreflight']['capacityProjectionSHA256'] and all(fresh[k]==a['actualPreflight'][k] for k in ('rootPreflightSHA256','privateKeysSHA256','renderReceiptSHA256','backupImages')),'fresh-preoutage-actual-binding');return replace(s,phase='draining',outageStartedAt=now)
def time_budget(s,now):
 a=s.auth();need(type(s.outageStartedAt)is int and s.outageStartedAt<=now<min(a['expiresAt'],s.outageStartedAt+a['maxPlannedOutageSeconds']),'planned-outage-budget-expired')
def writers_stopped(s,receipt,now):
 a=exact(s,now,'draining');time_budget(s,now);need(type(receipt)is dict and set(receipt)=={'authorizationSHA256','schema','scopeSHA256','immutableAnchorsSHA256','barrierSHA256','catalogueAclSHA256','holdIdentitySHA256'} and receipt['authorizationSHA256']==s.singleOperatorApprovalSHA256 and receipt['schema']==OLD and receipt['scopeSHA256']==a['scopeSHA256'] and receipt['immutableAnchorsSHA256']==a['immutableAnchorsSHA256'] and all(valid(receipt[k]) for k in ('barrierSHA256','catalogueAclSHA256','holdIdentitySHA256')),'actual-old-writer-barrier');return replace(s,phase='writers-stopped',oldBarrierSHA256=digest(receipt))
def pair(s,receipt,side,now):
 need(side in ('old','target'),'pair-side');a=exact(s,now,'writers-stopped' if side=='old' else 'target-verified');time_budget(s,now);need(type(receipt)is dict and set(receipt)=={'authorizationSHA256','side','schema','release','scopeSHA256','recipientFingerprintSHA256','pairSHA256','restoreSHA256','durableReceiptSHA256','cleanupSHA256','barrierSHA256'} and receipt['authorizationSHA256']==s.singleOperatorApprovalSHA256 and receipt['side']==side and receipt['schema']==(OLD if side=='old' else TARGET) and receipt['release']==a[side+'Release'] and receipt['scopeSHA256']==a['scopeSHA256'] and receipt['recipientFingerprintSHA256']==s.recipientFingerprintSHA256 and all(valid(receipt[k]) for k in ('pairSHA256','restoreSHA256','durableReceiptSHA256','cleanupSHA256','barrierSHA256')),'actual-durable-pair-restore-receipt')
 if side=='old':need(receipt['barrierSHA256']==s.oldBarrierSHA256,'old-pair-barrier');return replace(s,phase='old-prepoint-verified',oldPairSHA256=receipt['pairSHA256'],oldRestoreSHA256=receipt['restoreSHA256'])
 need(s.sqlStarted and receipt['pairSHA256']!=s.oldPairSHA256 and receipt['restoreSHA256']!=s.oldRestoreSHA256,'target-pair-distinct');return replace(s,phase='target-postpoint-verified',targetPairSHA256=receipt['pairSHA256'],targetRestoreSHA256=receipt['restoreSHA256'])
def claim_sql(s,fresh,now):
 a=exact(s,now,'old-prepoint-verified');time_budget(s,now);need(not s.sqlStarted and pins(fresh,('authorizationSHA256','oldBarrierSHA256','pairSHA256','restoreSHA256','freshCatalogueAclSHA256','freshHoldIdentitySHA256','freshKeysSHA256')) and fresh['authorizationSHA256']==s.singleOperatorApprovalSHA256 and fresh['oldBarrierSHA256']==s.oldBarrierSHA256 and fresh['pairSHA256']==s.oldPairSHA256 and fresh['restoreSHA256']==s.oldRestoreSHA256 and fresh['freshKeysSHA256']==a['actualPreflight']['privateKeysSHA256'],'sql-claim-exact-actual-prepoint');return replace(s,phase='sql-claimed',sqlStarted=True)
def workspace_verified(s,receipt,now):
 a=exact(s,now,'sql-claimed');time_budget(s,now);need(s.sqlStarted and type(receipt)is dict and set(receipt)=={'authorizationSHA256','schema','scopeSHA256','steps','actualLedgerCatalogueAclSHA256','retainedOldPrepointSHA256','writerBarrierSHA256','holdIdentitySHA256'} and receipt['authorizationSHA256']==s.singleOperatorApprovalSHA256 and receipt['schema']==PARTIAL and receipt['scopeSHA256']==a['scopeSHA256'] and receipt['steps']==list(STEPS[:2]) and receipt['retainedOldPrepointSHA256']==s.oldPairSHA256 and all(valid(receipt[k]) for k in ('actualLedgerCatalogueAclSHA256','writerBarrierSHA256','holdIdentitySHA256')),'actual-partial-74-11-no-startup-receipt');return replace(s,phase='workspace-verified',workspacePartialSHA256=digest(receipt))
def target_verified(s,receipt,now):
 a=exact(s,now,'workspace-verified');time_budget(s,now);need(s.sqlStarted and valid(s.workspacePartialSHA256) and type(receipt)is dict and set(receipt)=={'authorizationSHA256','schema','scopeSHA256','steps','actualLedgerCatalogueAclSHA256','retainedOldPrepointSHA256','retainedPartialCatalogueSHA256'} and receipt['authorizationSHA256']==s.singleOperatorApprovalSHA256 and receipt['schema']==TARGET and receipt['scopeSHA256']==a['scopeSHA256'] and receipt['steps']==list(STEPS) and valid(receipt['actualLedgerCatalogueAclSHA256']) and receipt['retainedOldPrepointSHA256']==s.oldPairSHA256 and receipt['retainedPartialCatalogueSHA256']==s.workspacePartialSHA256,'actual-target-exact-receipt');return replace(s,phase='target-verified')
def failure(s,observation=None):
 # No fall-through to old restart after durable first SQL claim. Old recovery
 # requires actual guarded observation of known stopped/partial old state and
 # exact original resources; no guessed hold or caller success boolean.
 if s.sqlStarted:return {'action':'sticky-post-sql-recovery-required','allowOldStart':False,'allowSqlRetry':False}
 if s.outageStartedAt is None:return {'action':'abort-before-outage-retain-probe-material','allowOldStart':False,'allowSqlRetry':False}
 a=s.auth();o=observation or {};fields={'authorizationSHA256','schema','scopeSHA256','immutableAnchorsSHA256','currentMarkersSHA256','oldCatalogueAclSHA256','exactOldContainerStateSHA256','holdState','holdObservationSHA256','writerState'}
 if s.phase in ('draining','writers-stopped','old-prepoint-verified') and set(o)==fields and o['authorizationSHA256']==s.singleOperatorApprovalSHA256 and o['schema']==OLD and o['scopeSHA256']==a['scopeSHA256'] and o['immutableAnchorsSHA256']==a['immutableAnchorsSHA256'] and all(valid(o[k]) for k in ('currentMarkersSHA256','oldCatalogueAclSHA256','exactOldContainerStateSHA256','holdObservationSHA256')) and o['writerState'] in ('all-old-running','known-partial-drain','all-old-stopped') and o['holdState'] in ('exact-held','confirmed-absent-before-hold') and (o['holdState']=='exact-held' or (s.phase=='draining' and o['writerState']=='all-old-running')):
  return {'action':'auto-exact-pre-sql-old-recovery','allowOldStart':o['holdState']=='exact-held','allowSqlRetry':False}
 return {'action':'sticky-pre-sql-ambiguous-recovery-required','allowOldStart':False,'allowSqlRetry':False}
