"""Pure closed review for one maintenance window 72/11 -> 74/13.
Pins proven individual predecessor transitions; grouped hosted proof is separate.
No host IO, environment mutation, execution, admission or deployment.
"""
import hashlib,json,re
OLD={'workspace':72,'messenger':11};PARTIAL={'workspace':74,'messenger':11};TARGET={'workspace':74,'messenger':13}
HEX=re.compile('[a-f0-9]{64}');SOURCE='3d6dc3ef79267dac02a3fc2167fcd051635a60e7067571f04048d639875462d0'
APPROVALS={'PHARA_WORKSPACE_M073_APPROVAL':'be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78','PHARA_WORKSPACE_M074_APPROVAL':'f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149','PHARA_MESSENGER_M012_APPROVAL':'3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85','PHARA_MESSENGER_M013_APPROVAL':'247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd'}
WORKSPACE_TARGET_CATALOGUE='8b3b9fd57dd1b899de7371bf5d9112e042b20a68fc02a44a7988376c7c3feb86';PASSWORD_QUERY='cd6af58f019089bb3aec47f8d4e2579871b4382340b29b804e68aadf3f1e3d5c'
GROUPED_ACTUAL_REVIEW_SHA256=None
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def digest(v):return hashlib.sha256(canon(v)).hexdigest()
def migration_plan():
 return {'format':1,'kind':'grouped-74-13-review-only','oldSchema':OLD,'partialSchema':PARTIAL,'targetSchema':TARGET,'prepointCount':1,'postpointCount':1,'outageCount':1,'steps':[{'database':'workspace','transactionVersions':[73,74],'predecessor':72,'after':PARTIAL,'approvals':{k:v for k,v in APPROVALS.items() if 'WORKSPACE' in k}},{'database':'messenger','transactionVersions':[12,13],'predecessor':11,'after':TARGET,'approvals':{k:v for k,v in APPROVALS.items() if 'MESSENGER' in k}}],'intermediateStartupAllowed':False,'oldStartAfterAnySqlClaim':False,'automaticSqlRetry':False,'workspaceTargetReceiptCatalogueSHA256':WORKSPACE_TARGET_CATALOGUE,'passwordSettingsQuerySHA256':PASSWORD_QUERY,'individualProofs':{'72/11->73/13':'53115848479','73/13->74/13':'53121877197'},'reviewedRegistrySourceSHA256':SOURCE,'groupedActualProofAdmitted':False}
def grouped_proof_shape(proof):
 """Shape gate only. Trust must come from independently collected exact run.
 This function cannot attest caller digests or authorize production.
 """
 fields={'sourceSHA256','planSHA256','oldLedgerCatalogueAclSHA256','oldCaptureSHA256','oldIndependentRestoreSHA256','oldMediaSHA256','sameDatabaseIdentitySHA256','workspaceIntermediateOwnerCheckSHA256','workspace74Messenger11CheckSHA256','messengerIntermediateOwnerCheckSHA256','targetLedgerCatalogueAclSHA256','targetCaptureSHA256','targetIndependentRestoreSHA256','targetMediaSHA256','oldAfterSqlRefusalSHA256','transportCleanupSHA256','privateKeysContinuitySHA256','activeFlagsContinuitySHA256'}
 need(type(proof)is dict and set(proof)==fields and all(valid(x) for x in proof.values()),'actual-grouped-proof-shape');need(proof['planSHA256']==digest(migration_plan()),'exact-grouped-plan-binding');need(proof['oldCaptureSHA256']!=proof['targetCaptureSHA256'] and proof['oldIndependentRestoreSHA256']!=proof['targetIndependentRestoreSHA256'] and proof['oldMediaSHA256']!=proof['targetMediaSHA256'],'distinct-old-target-proofs');return digest(proof)
def reviewed_grouped_proof(proof):
 pin=grouped_proof_shape(proof);need(valid(GROUPED_ACTUAL_REVIEW_SHA256) and pin==GROUPED_ACTUAL_REVIEW_SHA256,'grouped-proof-not-independently-pinned');return pin
