"""Pure exact M075 managed maintenance review; no host or SQL execution.
Evidence comes from later separately reviewed authentic runtime/backup verifiers.
This module is not a production runner and cannot authorize itself.
"""
import copy,hashlib,json,re
from datetime import datetime,timezone
HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}');POINT=re.compile('[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}')
OLD={'workspace':74,'messenger':13};TARGET={'workspace':75,'messenger':13};OLD_RELEASE='d989e0e113542c5d21bbdda0e2f3a493c2dbea39a7c3e96c28eef56921b1274d';OLD_IMAGE='sha256:ff637d4e3197165532b7f897b670cfec7486cef93ec01de7cca89341c91d5a4b';OLD_BACKUP='sha256:3b00fbc6e34d97246db9e557445801c137fddbf074a28600524aad7679336554';PRESENCE='3453fecdcebb0110451ed4ccc10fc9a8580db97b4bf7ddd12eb9b7865f9b57c6';VOICE='f57263c4a840d96968cd79ee96c1e779a4c0970765b78060b4b772aafb01f5f2';OLD_MAP='54a25a7def6578eec59b4ecddfd481ddd3856e7060422cada85f0dff3b7f319c';M075='608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df'
WRITERS={'app','platform','messenger'};DURABLE={'postgres','messenger-postgres','caddy','livekit'};SERVICES=WRITERS|DURABLE;KINDS={'workspace','messenger'}
class Refused(ValueError):pass
def need(ok):
 if not ok:raise Refused('exact managed M075 transition refused')
def canon(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(x):return hashlib.sha256(x).hexdigest()
def hex64(x):return type(x) is str and bool(HEX.fullmatch(x))
def image(x):return type(x) is str and bool(IMAGE.fullmatch(x))
def pin(x,target):return type(x) is dict and x==target and all(type(v) is int for v in x.values())
def keys(x,names):return type(x) is dict and set(x)==set(names)
def anchor_set(anchors,expected_image):
 need(keys(anchors,SERVICES) and all(keys(a,{'id','image','mounts','networks','ports'}) and hex64(a['id']) and image(a['image']) and type(a['mounts']) is list and type(a['networks']) is list and a['networks']==sorted(set(a['networks'])) and type(a['ports']) is dict for a in anchors.values()))
 need(len({a['id'] for a in anchors.values()})==7 and all(anchors[k]['image']==expected_image for k in WRITERS))
def network_shape(n,anchors):
 need(keys(n,{'id','name','internal','driver','ipv6','subnet','appIP','members'}) and hex64(n['id']) and n['name']=='phara_presence-control' and n['internal'] is True and n['driver']=='bridge' and n['ipv6'] is False and type(n['subnet']) is str and type(n['appIP']) is str and n['members']==sorted([anchors['app']['id'],anchors['messenger']['id']]))
def stack_hashes(helpers):
 names={'deploy/backup.py','deploy/messenger-backup.py','deploy/workspace-local-backup.py'};need(keys(helpers,names) and all(hex64(h) for h in helpers.values()));h={path.split('/')[-1]:v for path,v in helpers.items()};return {'workspace':sha(canon(h)),'messenger':sha(canon({k:h[k] for k in ('backup.py','messenger-backup.py')}))}
def approve(plan,approval,manifest,actual,now):
 # This pure validation cannot issue authority. Caller independently obtains
 # exact signed target artifact, live old proofs and user approval.
 required={'oldRelease','oldImage','oldBackup','targetRelease','targetImage','targetBackup','targetArtifactReceiptSHA256','oldSchema','targetSchema','oldPresenceSHA256','oldVoiceSHA256','oldSourceMapSHA256','targetSourceMapSHA256','registeredMigrationManifestSHA256','backupCompatibilityProofSHA256','migrationSQLSHA256','migrationApprovalSHA256','expiresAt'}
 need(keys(plan,required) and plan['oldRelease']==OLD_RELEASE and plan['oldImage']==OLD_IMAGE and plan['oldBackup']==OLD_BACKUP and pin(plan['oldSchema'],OLD) and pin(plan['targetSchema'],TARGET))
 need(plan['oldPresenceSHA256']==PRESENCE and plan['oldVoiceSHA256']==VOICE and plan['oldSourceMapSHA256']==OLD_MAP and plan['oldSourceMapSHA256']==manifest['oldSourceMapSHA'] and plan['targetSourceMapSHA256']==manifest['newSourceMapSHA'] and plan['migrationSQLSHA256']==plan['migrationApprovalSHA256']==M075)
 need(hex64(plan['targetRelease']) and plan['targetRelease']!=OLD_RELEASE and image(plan['targetImage']) and plan['targetImage']!=OLD_IMAGE and image(plan['targetBackup']) and plan['targetBackup']!=OLD_BACKUP and all(hex64(plan[k]) for k in ('targetArtifactReceiptSHA256','registeredMigrationManifestSHA256','backupCompatibilityProofSHA256')))
 need(type(now) is int and type(plan['expiresAt']) is int and 0<plan['expiresAt']-now<=3600 and hex64(approval) and sha(canon(plan))==approval)
 need(keys(actual,{'oldPresence','oldVoice','oldSourceMap','oldImage','oldBackup','schema','targetArtifactVerified','registeredMigrationVerified','backupCompatibilityVerified','liveHealthVerified','features','anchors','scopeSHA256','presenceNetwork','presenceIncarnation'}))
 need(actual['oldPresence']==PRESENCE and actual['oldVoice']==VOICE and actual['oldSourceMap']==OLD_MAP and actual['oldImage']==OLD_IMAGE and actual['oldBackup']==OLD_BACKUP and pin(actual['schema'],OLD) and hex64(actual['scopeSHA256']))
 need(all(actual[k] is True for k in ('targetArtifactVerified','registeredMigrationVerified','backupCompatibilityVerified','liveHealthVerified')))
 need(actual['features']=={'presence':True,'voice':True,'channelInfo':True,'discussions':True,'dnd':True,'board':True,'optionalDelivery':False})
 anchors=actual['anchors'];anchor_set(anchors,OLD_IMAGE);network_shape(actual['presenceNetwork'],anchors);need(type(actual['presenceIncarnation']) is str and re.fullmatch('[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}',actual['presenceIncarnation']))
 return {'plan':copy.deepcopy(plan),'approval':approval,'phase':'approved','sqlDispatched':False,'targetVerified':False,'oldAnchors':copy.deepcopy(anchors),'oldPresenceNetwork':copy.deepcopy(actual['presenceNetwork']),'presenceIncarnation':actual['presenceIncarnation'],'scopeSHA256':actual['scopeSHA256'],'prepointSHA256':None,'postpointSHA256':None}
def guard(tx,phase,now):
 need(tx['phase']==phase and type(now) is int)
 if not tx['sqlDispatched']:need(now<tx['plan']['expiresAt'])
def change(tx,phase,**fields):return {**copy.deepcopy(tx),'phase':phase,**fields}
def fenced(tx,now,*,actual_old,original_markers,source_map,rollback_ready):
 guard(tx,'approved',now);need(pin(actual_old,OLD) and original_markers=={'presence':PRESENCE,'voice':VOICE} and source_map==OLD_MAP and rollback_ready is True)
 return change(tx,'fenced')
def drained(tx,now,*,stopped,durable,workspace_writers,messenger_writers):
 guard(tx,'fenced',now);need(stopped=={k:tx['oldAnchors'][k]['id'] for k in WRITERS|{'livekit'}} and durable=={k:tx['oldAnchors'][k]['id'] for k in DURABLE-{'livekit'}} and type(workspace_writers) is int and type(messenger_writers) is int and workspace_writers==messenger_writers==0)
 return change(tx,'writers-stopped',drainedAt=now)
def pair_proof(status,restored,schema,stacks,scope,window,now,min_capture=None):
 need(keys(status,KINDS) and keys(restored,KINDS) and keys(stacks,KINDS) and keys(window,{'start','end'}) and all(type(v) is int for v in window.values()) and 0<=window['end']-window['start']<=1800 and 0<=now-window['end']<86400 and hex64(scope))
 if min_capture is not None:need(window['start']>=min_capture)
 base={'format','service','point','schema','postgresMajor','ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256'}
 for k in KINDS:
  a,b=status[k],restored[k];need(keys(a,base) and keys(b,base|{'isolatedRestoreVerified','restoreProjectSHA256','verifiedAt'}) and all(a[n]==b[n] for n in base))
  need(a['format']==1 and a['service']==k and type(a['schema']) is int and a['schema']==schema[k] and type(a['postgresMajor']) is int and a['postgresMajor']>=17 and bool(POINT.fullmatch(a['point'])) and all(hex64(a[n]) for n in ('ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256')) and a['helperStackSHA256']==stacks[k] and a['scopeSHA256']==scope)
  captured=int(datetime.strptime(a['point'].split('-')[0],'%Y%m%dT%H%M%SZ').replace(tzinfo=timezone.utc).timestamp());need(window['start']<=captured<=window['end'] and type(b['verifiedAt']) is int and captured<=b['verifiedAt']<=now and now-b['verifiedAt']<=86400 and b['isolatedRestoreVerified'] is True and hex64(b['restoreProjectSHA256']))
 need(restored['workspace']['restoreProjectSHA256']!=restored['messenger']['restoreProjectSHA256'])
 return sha(canon({'status':status,'restored':restored,'captureWindow':window}))
def prepoint(tx,manifest,now,*,status,restored,window):
 guard(tx,'writers-stopped',now);proof=pair_proof(status,restored,OLD,stack_hashes(manifest['oldHelpers']),tx['scopeSHA256'],window,now,tx['drainedAt']);return change(tx,'prepoint-verified',prepointSHA256=proof)
def before_sql(tx,now,*,exact_old_schema,workspace_writers,messenger_writers,prepoint_still_verified):
 guard(tx,'prepoint-verified',now);need(pin(exact_old_schema,OLD) and type(workspace_writers) is int and type(messenger_writers) is int and workspace_writers==messenger_writers==0 and prepoint_still_verified is True and hex64(tx['prepointSHA256']))
 # Persist sqlDispatched=true DURABLY before dispatch. One Workspace migration;
 # no Messenger SQL, no old fallback even if dispatch never commits ledger75.
 return change(tx,'sql-dispatched',sqlDispatched=True),{'service':'migrate','approvalEnv':'PHARA_WORKSPACE_M075_APPROVAL','approvalValue':M075,'image':'phara:'+tx['plan']['targetRelease'],'noDeps':True,'build':False,'pull':'never'}
def target_schema_verified(tx,now,*,schema,exact_owner_catalog_acl,exact_messenger_catalog_acl,scope):
 guard(tx,'sql-dispatched',now);need(pin(schema,TARGET) and exact_owner_catalog_acl is True and exact_messenger_catalog_acl is True and scope==tx['scopeSHA256']);return change(tx,'target-schema-verified',targetVerified=True)
def runtime(tx,manifest,now,*,schema,source_map,anchors,writer_images,features,voice_verified,presence_verified,https_ready,scope,presence_network,presence_incarnation,target_marker_hashes):
 guard(tx,'target-schema-verified',now);need(pin(schema,TARGET) and source_map==manifest['newSourceMapSHA'] and source_map==tx['plan']['targetSourceMapSHA256'] and scope==tx['scopeSHA256'])
 anchor_set(anchors,tx['plan']['targetImage']);need(all(anchors[k]==tx['oldAnchors'][k] for k in DURABLE) and all(anchors[k]['id']!=tx['oldAnchors'][k]['id'] and all(anchors[k][field]==tx['oldAnchors'][k][field] for field in ('mounts','networks','ports')) for k in WRITERS));need(writer_images=={k:tx['plan']['targetImage'] for k in WRITERS})
 network_shape(presence_network,anchors);need(all(presence_network[k]==tx['oldPresenceNetwork'][k] for k in presence_network if k!='members') and presence_incarnation==tx['presenceIncarnation'] and keys(target_marker_hashes,{'presence','voice'}) and all(hex64(v) for v in target_marker_hashes.values()) and target_marker_hashes['presence']!=PRESENCE and target_marker_hashes['voice']!=VOICE)
 need(features=={'presence':True,'voice':True,'channelInfo':True,'discussions':True,'dnd':True,'board':True,'optionalDelivery':False} and voice_verified is True and presence_verified is True and https_ready is True)
 return change(tx,'target-runtime-verified',targetAnchors=copy.deepcopy(anchors),targetMarkerHashes=copy.deepcopy(target_marker_hashes))
def postpoint(tx,manifest,now,*,status,restored,window):
 guard(tx,'target-runtime-verified',now);proof=pair_proof(status,restored,TARGET,stack_hashes(manifest['proposedHelpers']),tx['scopeSHA256'],window,now);return change(tx,'postpoint-verified',postpointSHA256=proof)
def commit(tx,now,*,target_marker_pair_rebound,source_map,actual_schema,postpoint_still_verified):
 guard(tx,'postpoint-verified',now);need(target_marker_pair_rebound==tx['targetMarkerHashes'] and source_map==tx['plan']['targetSourceMapSHA256'] and pin(actual_schema,TARGET) and postpoint_still_verified is True and hex64(tx['postpointSHA256']));return change(tx,'committed')
def failure(tx):
 need(tx['phase'] not in ('committed','recovery-required'));return change(tx,'recovery-required',failedPhase=tx['phase'])
def recovery_choice(tx,*,actual_schema,exact_old_catalog_acl,exact_old_anchors_and_sources,exact_target_catalog_acl):
 need(tx['phase']=='recovery-required')
 if not tx['sqlDispatched'] and pin(actual_schema,OLD) and exact_old_catalog_acl is True and exact_old_anchors_and_sources is True:return 'explicit-original-same-containers-recovery-only'
 if tx['sqlDispatched'] and tx['targetVerified'] and pin(actual_schema,TARGET) and exact_target_catalog_acl is True:return 'explicit-same-target-no-old-image'
 return 'sticky-separate-review-no-restart-no-automatic-restore'
