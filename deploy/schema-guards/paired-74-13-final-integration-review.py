"""Closed source-only final c5 controller/integration review.
No CLI, root capability, marker mutation, migration, service operation or
production admission. The controller copies are staged review bytes only.
"""
import hashlib,json,pathlib,re,ast
HEX=re.compile('[a-f0-9]{64}');MANIFEST_SHA='0c0839f8356ed84937e674d8ddf500f2674ca80909e337c8b21e734805936b93';OLD={'workspace':72,'messenger':11};PARTIAL={'workspace':74,'messenger':11};TARGET={'workspace':74,'messenger':13};FINAL_OFFICIAL_REHEARSAL_SHA256='67c9e4621a4bbe4ea39f20a927e9197d5af3f55ab2f68125899cd6ce195ed40a';FINAL_RECEIPT_TRANSPORT_SHA256='0bf12a4ada1e2ae1599c8a59fad38791bdd18caa2d8cde27a7159cb344480b66';FINAL_ROOT_CONTROLLER_REHEARSAL_SHA256=None;FINAL_ROOT_CAPABILITY_SHA256=None
FILES={'deploy/release-schema-gate.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/messenger-vps.sh'}
class Refused(ValueError):pass
def need(ok,r):
 if not ok:raise Refused(r)
def sha(b):return hashlib.sha256(b).hexdigest()
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def valid(v):return type(v)is str and HEX.fullmatch(v) is not None
def unique(items):
 d={}
 for k,v in items:need(k not in d,'duplicate-json');d[k]=v
 return d

def load_review(root,git_read):
 root=pathlib.Path(root).resolve(strict=True);p=root/'deploy/schema-guards/paired-74-13-final-controller-source-review.json';raw=p.read_bytes();need(p.resolve(strict=True)==p and sha(raw)==MANIFEST_SHA,'exact-final-controller-review-manifest');m=json.loads(raw,object_pairs_hook=unique);need(m['oldSchema']==OLD and m['partialSchema']==PARTIAL and m['targetSchema']==TARGET and m['productionAdmission'] is False and m['actualControllerAccepted'] is False and m['finalOfficialRehearsalEvidenceSHA256'] is None,'closed-final-controller-review');need(set(m['controllers'])==FILES,'exact-controller-inventory');
 for name,x in m['controllers'].items():
  source=root/x['reviewSource'];need(source.resolve(strict=True)==source and source.is_file() and not source.is_symlink() and x['reviewSource']=='deploy/schema-guards/paired-74-13-promoted-controller/'+pathlib.Path(name).name,'controller-review-source');old=git_read(m['oldRelease'],name);target=git_read(m['targetRelease'],name);need(old==target and sha(old)==x['oldSourceSHA256'] and sha(source.read_bytes())==x['proposed74SHA256'],'old-controller-or-review-pin');
  if name.endswith('.py'):ast.parse(source.read_bytes())
 for checks in ('oldChecks','intermediateMessengerChecks','workspaceTargetChecks','messengerTargetChecks'):
  for name,x in m[checks].items():need(sha(git_read(m['targetRelease'],name))==x['sourceSHA256'],'exact-catalog-source')
 need([(s['kind'],s['version']) for s in m['steps']]==[('workspace',73),('workspace',74),('messenger',12),('messenger',13)],'exact-four-registered-steps');
 for step in m['steps']:need(sha(git_read(m['targetRelease'],step['path']))==step['sourceSHA256'] and valid(step['approval']),'migration-source-pin')
 for n,pin in m['targetComposeSourceSHA256'].items():need(sha(git_read(m['targetRelease'],n))==pin,'compose-source-pin')
 for n,pin in m['targetHelperFileSHA256'].items():need(sha(git_read(m['targetRelease'],'deploy/'+n))==pin,'helper-source-pin')
 return m

def exact_phase_plan(m):
 need(m['targetSchema']==TARGET and m['partialSchema']==PARTIAL and m['productionAdmission'] is False,'review-only-plan');return {'kind':'single-root-operator-session-review-only','oldRelease':m['oldRelease'],'targetRelease':m['targetRelease'],'targetTree':m['targetTree'],'imageReceiptSHA256':m['targetImageReceiptSHA256'],'metadataSHA256':m['metadataSHA256'],'oldSchema':OLD,'partialSchema':PARTIAL,'targetSchema':TARGET,'transactionGroups':[['workspace-M073','workspace-M074'],['messenger-M012','messenger-M013']],'preserveExistingFlags':True,'additionalDeliveryEnabled':False,'originalRecipientsUnchanged':True,'oneExplicitHumanApproval':True,'additionalMachineReceiptsAreNotHumanApprovals':True,'rootCapability':'not-available','productionAdmission':False,'phaseSequence':['read-only-exact-final-preflight','single-explicit-root-approval','approved-resources-and-real-receipt-transport-before-drain','exact-native-hold','fixed-old-ingress-writer-drain','actual-old-encrypted-pair-and-independent-restore','durable-first-sql-claim','workspace-atomic-72-to-74','exact-partial-74-11-no-startup','messenger-atomic-11-to-13','exact-final-catalog-74-13','target-helper-promotion','actual-target-encrypted-pair-and-independent-restore','exact-controller-and-compose-promotion','target-private-readiness-under-hold','exact-paired-marker-conversion','root-hold-removal-and-caddy-last','exact-healthy-final-receipt-marker-clear-resource-restoration'],'preSQLFailure':'automatic-exact-old-identities-recovery-only-if-complete-observation','postSQLFailure':'sticky-no-old-start-no-sql-retry','unknownFailure':'sticky-refuse','requiresFinalOfficialRehearsal':True,'requiresActualRootControllerAndTransportRehearsal':True,'requiresLegitimateRootSession':True}

def production_admission(*unused):
 need(all(valid(x) for x in (FINAL_OFFICIAL_REHEARSAL_SHA256,FINAL_ROOT_CONTROLLER_REHEARSAL_SHA256,FINAL_ROOT_CAPABILITY_SHA256)),'production-admission-closed');raise Refused('actual-operator-admission-not-implemented')

# Separately witnessed actual isolated receipts. Exact scope, not a live/host
# acceptance. The source manifest stays immutable and closed; these external
# evidence pins are deliberately distinct from root capability/admission.
OFFICIAL_FIXTURE={'runId':53157551642,'attempt':1,'jobId':164610487925,'ciSourceSHA256':'2d109e71b2319f12e4cd9911e8b2a0d8557e78c3561fc4097427d19ba2539818','terminalSHA256':FINAL_OFFICIAL_REHEARSAL_SHA256,'terminalBytes':1215}
TRANSPORT_FIXTURE={'runId':53158569908,'attempt':1,'jobId':164613667965,'ciSourceSHA256':'5dbfd11ed5ab357943639fa6f48434359dd5b18be398a1d4000d04b2d6931ae7','terminalSHA256':FINAL_RECEIPT_TRANSPORT_SHA256,'terminalLines':10,'receiptAdapterSHA256':'f075bb7d6a867146293646635fb9d86e628c4abcbaf033b228e26ab56a09c92f'}
def official_fixture_receipt(raw,m):
 need(type(raw)is bytes and len(raw)==OFFICIAL_FIXTURE['terminalBytes'] and sha(raw)==FINAL_OFFICIAL_REHEARSAL_SHA256,'exact-final-official-fixture-bytes');r=json.loads(raw,object_pairs_hook=unique);need(r['fixtureOnly'] is True and r['officialSource']==m['targetRelease'] and r['officialApp']==m['targetImages']['app']['configID'] and r['officialBackup']==m['targetImages']['backup']['configID'] and r['schema']==TARGET and r['sameIngressIdentityAndKeys'] is True and r['oldPairSHA256']!=r['targetPairSHA256'] and r['oldRestoreSHA256']!=r['targetRestoreSHA256'],'official-fixture-scope');return {'evidence':OFFICIAL_FIXTURE,'result':r,'controllerAccepted':False,'productionAdmission':False}
def transport_fixture_receipt(raw,m):
 need(type(raw)is bytes and sha(raw)==FINAL_RECEIPT_TRANSPORT_SHA256 and len(raw.splitlines())==TRANSPORT_FIXTURE['terminalLines'] and m['targetHelperFileSHA256']['schema-backup-receipt.py']==TRANSPORT_FIXTURE['receiptAdapterSHA256'],'exact-final-transport-fixture-bytes');return {'evidence':TRANSPORT_FIXTURE,'controllerAccepted':False,'productionAdmission':False}