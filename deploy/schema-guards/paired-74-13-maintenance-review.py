"""Pure review-only 72/11 -> 73/13 maintenance contract. No execution entrypoint.

All evidence must be produced by an independently reviewed live verifier under
original deployment FD9, NOT user supplied values or self-asserted booleans.
Nothing here opens a connection, executes SQL, modifies a marker or activates.
"""
from dataclasses import dataclass, replace
from datetime import datetime, timezone
import hashlib, json, pathlib, re

HEX=re.compile(r'[a-f0-9]{64}')
IMAGE=re.compile(r'sha256:[a-f0-9]{64}')
POINT=re.compile(r'[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
SOURCE_SHA='b81ffd46b6a628a9ef964b2f31e490e64a43115a63944af71254f32047a9169a'
KINDS=('workspace','messenger')
OLD={'workspace':72,'messenger':11}
TARGET={'workspace':74,'messenger':13}
FLAGS={'PHARA_PRESENCE_ENABLED':'1','PHARA_PRESENCE_PRIVATE_ENABLED':'1',
       'PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED':'1','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED':'1',
       'PHARA_PRESENCE_DIRECT_ENABLED':'1','PHARA_PRESENCE_MEMBERS_ENABLED':'1',
       'PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED':'0','PHARA_VISUAL_BOARD_READ_ENABLED':'1',
       'PHARA_VISUAL_BOARD_COMMENTS_ENABLED':'1','PHARA_VISUAL_BOARD_LIVE_ENABLED':'1',
       'PHARA_MESSENGER_CHANNEL_INFO_ENABLED':'true','PHARA_VOICE_ENABLED':'false',
       'PHARA_VOICE_CANARY_REQUESTED':'false','PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED':'false',
       'PHARA_VOICE_REGULAR_DIRECT_REQUESTED':'true'}
class Refused(ValueError): pass
def need(ok,reason):
    if not ok: raise Refused(reason)
def canonical(v):return json.dumps(v,ensure_ascii=True,sort_keys=True,separators=(',',':')).encode('ascii')
def sha(v):return hashlib.sha256(v).hexdigest()
def valid(v,p=HEX):return type(v) is str and p.fullmatch(v) is not None
def unique(items):
    out={}
    for key,value in items:
        need(key not in out,'duplicate-json');out[key]=value
    return out

def load_source(root):
    """Authenticates this exact candidate manifest and source bytes, not a release."""
    root=pathlib.Path(root).resolve(strict=True)
    p=root/'deploy/schema-guards/paired-74-13-maintenance-review.json'
    raw=p.read_bytes();need(p.resolve(strict=True)==p and not p.is_symlink() and sha(raw)==SOURCE_SHA,'source-manifest-drift')
    m=json.loads(raw,object_pairs_hook=unique)
    need(m['oldSchema']==OLD and m['targetSchema']==TARGET,'wrong-pair')
    for name,pin in m['files'].items():
        path=root/name;need(path.resolve(strict=True)==path and path.is_file() and not path.is_symlink() and valid(pin) and sha(path.read_bytes())==pin,'source-file-drift')
    need([(s['kind'],s['version']) for s in m['steps']]==[('workspace',73),('workspace',74),('messenger',12),('messenger',13)],'wrong-migration-order')
    return m

def checks_match(m,phase,actual):
    names=m[phase];need(type(actual) is dict and actual=={name:m['checks'][name] for name in names},'exact-catalogue-or-acl-mismatch')

def pair(m,which,status,restored,scope,barrier,now):
    """Both independently restored points captured after exact writer barrier.
    Old and target are distinct receipts; never infer scope or elapsed time.
    """
    need(which in ('old','target') and valid(scope) and type(barrier) is int and type(now) is int and barrier<=now,'pair-boundary')
    schema=OLD if which=='old' else TARGET
    need(type(status) is dict and set(status)==set(KINDS) and type(restored) is dict and set(restored)==set(KINDS),'pair-shape')
    positions=[]
    base={'format','service','point','schema','postgresMajor','ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256'}
    for k in KINDS:
        s,t=status[k],restored[k]
        need(type(s) is dict and set(s)==base and type(t) is dict and set(t)==base|{'isolatedRestoreVerified','restoreProjectSHA256','verifiedAt'},'receipt-shape')
        need(all(s[n]==t[n] for n in base) and type(s['schema']) is int and s['schema']==schema[k] and type(s['format']) is int and s['format']==1 and s['service']==k and type(s['postgresMajor']) is int and s['postgresMajor']==17,'receipt-schema-or-pg')
        need(valid(s['point'],POINT) and all(valid(s[n]) for n in ('ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256')) and s['scopeSHA256']==scope and s['helperStackSHA256']==m['backupStacks'][which][k],'receipt-scope-or-stack')
        captured=int(datetime.strptime(s['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=timezone.utc).timestamp());positions.append(captured)
        need(barrier<=captured<=now and t['isolatedRestoreVerified'] is True and valid(t['restoreProjectSHA256']) and type(t['verifiedAt']) is int and captured<=t['verifiedAt']<=now and now-t['verifiedAt']<=3600,'stale-or-unrestored-point')
    need(max(positions)-min(positions)<=1800 and restored['workspace']['restoreProjectSHA256']!=restored['messenger']['restoreProjectSHA256'],'independent-pair-window')
    return sha(canonical(status)),sha(canonical(restored))

@dataclass(frozen=True)
class Review:
    plan:dict
    approval_sha:str
    phase:str='approved-drain'
    barrier:int=0
    sql_started:bool=False
    target_verified:bool=False
    prepoint:tuple=()
    postpoint:tuple=()


def begin(m,plan,approved,now,old_checks,observed):
    """Plan approval is external. A digest alone is not consent or evidence."""
    fields={'oldRelease','oldImage','targetRelease','targetImage','sourceSHA256','scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','privateConfigurationSHA256','activeFlagsSHA256','expiresAt'}
    need(type(plan) is dict and set(plan)==fields and valid(approved) and sha(canonical(plan))==approved,'approval-plan')
    need(all(valid(plan[n]) for n in fields-{'oldImage','targetImage','expiresAt'}) and valid(plan['oldImage'],IMAGE) and valid(plan['targetImage'],IMAGE) and plan['oldImage']!=plan['targetImage'] and plan['oldRelease']!=plan['targetRelease'] and plan['sourceSHA256']==SOURCE_SHA and type(now) is int and type(plan['expiresAt']) is int and 0<plan['expiresAt']-now<=3600,'plan-boundary')
    checks_match(m,'oldChecks',old_checks)
    need(type(observed) is dict and set(observed)=={'release','image','schema','scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','privateConfigurationSHA256','flags','presenceReadySchema','boardReady','channelInfoReady','voiceReady','roleScopeVerified','originalLockHeld','additionalDeliveryDisabled'},'old-observation-shape')
    need(observed['release']==plan['oldRelease'] and observed['image']==plan['oldImage'] and observed['schema']==OLD and observed['presenceReadySchema']==OLD,'old-release/readiness')
    need(all(observed[k]==plan[k] for k in ('scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','privateConfigurationSHA256')) and observed['flags']==FLAGS and sha(canonical(observed['flags']))==plan['activeFlagsSHA256'],'active-config-drift')
    need(all(observed[n] is True for n in ('boardReady','channelInfoReady','voiceReady','roleScopeVerified','originalLockHeld','additionalDeliveryDisabled')),'old-health-or-lock')
    return Review(dict(plan),approved)

def assert_plan(tx):
    need(isinstance(tx,Review) and sha(canonical(tx.plan))==tx.approval_sha,'immutable-plan-drift')

def quiesce(tx,now,old_checks,m,writer_barrier_proof):
    assert_plan(tx)
    need(tx.phase=='approved-drain' and now<tx.plan['expiresAt'] and writer_barrier_proof is True,'writer-barrier')
    checks_match(m,'oldChecks',old_checks)
    return replace(tx,phase='writers-stopped',barrier=now)

def bind_prepoint(tx,m,status,restored,now,approved_receipt,cleanup_verified,writer_barrier_proof):
    assert_plan(tx)
    need(tx.phase=='writers-stopped' and now<tx.plan['expiresAt'] and cleanup_verified is True and writer_barrier_proof is True,'prepoint-state')
    v=pair(m,'old',status,restored,tx.plan['scopeSHA256'],tx.barrier,now)
    # Separate external approval binds both actual independent encrypted receipts.
    need(valid(approved_receipt) and approved_receipt==sha(canonical({'planSHA256':tx.approval_sha,'pairSHA256':v[0],'restoreSHA256':v[1]})),'prepoint-approval')
    return replace(tx,phase='prepoint-approved',prepoint=v)

def before_sql(tx,now,writer_barrier_proof,old_checks,m):
    assert_plan(tx)
    need(tx.phase=='prepoint-approved' and now<tx.plan['expiresAt'] and writer_barrier_proof is True,'before-sql')
    checks_match(m,'oldChecks',old_checks)
    # Persist this returned phase before the first actual SQL dispatch.
    return replace(tx,phase='migration-started',sql_started=True)

def target_catalogue(tx,m,actual,intermediate,writer_barrier_proof):
    assert_plan(tx)
    need(tx.phase=='migration-started' and tx.sql_started and writer_barrier_proof is True,'target-catalogue-state')
    checks_match(m,'intermediateMessengerChecks',intermediate);checks_match(m,'targetChecks',actual)
    return replace(tx,phase='target-schema-verified',target_verified=True)

def bind_postpoint(tx,m,status,restored,now,after_migration,cleanup_verified,writer_barrier_proof):
    assert_plan(tx)
    need(tx.phase=='target-schema-verified' and tx.target_verified and cleanup_verified is True and writer_barrier_proof is True and type(after_migration) is int and after_migration>=tx.barrier,'postpoint-state')
    v=pair(m,'target',status,restored,tx.plan['scopeSHA256'],after_migration,now)
    need(v!=tx.prepoint,'reused-old-point');return replace(tx,phase='postpoint-verified',postpoint=v)

def complete(tx,observed):
    assert_plan(tx)
    need(tx.phase=='postpoint-verified' and tx.target_verified,'target-not-recoverable')
    need(type(observed) is dict and set(observed)=={'release','image','schema','scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','privateConfigurationSHA256','flags','presenceReadySchema','boardReady','channelInfoReady','voiceReady','roleScopeVerified','originalLockHeld','additionalDeliveryDisabled'},'target-observation-shape')
    need(observed['release']==tx.plan['targetRelease'] and observed['image']==tx.plan['targetImage'] and observed['schema']==TARGET and observed['presenceReadySchema']==TARGET,'target-release/readiness')
    need(all(observed[k]==tx.plan[k] for k in ('scopeSHA256','incarnationSHA256','immutableAnchorsSHA256','privateConfigurationSHA256')) and observed['flags']==FLAGS and sha(canonical(observed['flags']))==tx.plan['activeFlagsSHA256'],'target-config-drift')
    need(all(observed[n] is True for n in ('boardReady','channelInfoReady','voiceReady','roleScopeVerified','originalLockHeld','additionalDeliveryDisabled')),'target-health-or-lock')
    return replace(tx,phase='complete')

def failure(tx):
    assert_plan(tx)
    need(tx.phase not in ('complete','recovery-required'),'failure-state');return replace(tx,phase='recovery-required')

def recovery_choice(tx,actual_schema,exact_catalogue_verified):
    assert_plan(tx)
    need(tx.phase=='recovery-required','recovery-state')
    if not tx.sql_started and actual_schema==OLD and exact_catalogue_verified is True:return 'explicit-old-combined-recovery-review'
    if tx.sql_started and tx.target_verified and actual_schema==TARGET and exact_catalogue_verified is True:return 'explicit-target-only-combined-recovery-review'
    return 'explicit-paired-database-recovery-review'
