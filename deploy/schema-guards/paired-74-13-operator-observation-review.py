"""Read-only concrete successor observation for the existing paired driver.
Requires original FD9, exact staged artifacts and actual host/runner methods.
No runtime restart, marker write, caller attestation or SecureStore override.
"""
import hashlib,json,pathlib,re,importlib.util
ROOT=pathlib.Path('/opt/phara');OLD_VERIFIER='fec7c11e5a2605120ac3e596c6c9706f31846f5fdd56e67ab740caa3dd8519ae';STAGED_VERIFIER='d208b3948ad26cad411aa0ad6f7e63196f164197814e9a83b20da7ed73b01e24'
TARGET={'workspace':74,'messenger':13};PRESENCE='.presence-private.enabled';VOICE='.voice-regular.enabled'
SERVICES=('app','platform','messenger','postgres','messenger-postgres','caddy','livekit')
OWNER_FLAGS=('PHARA_PRESENCE_ENABLED','PHARA_PRESENCE_PRIVATE_ENABLED','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED','PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED','PHARA_VISUAL_BOARD_READ_ENABLED','PHARA_VISUAL_BOARD_COMMENTS_ENABLED','PHARA_VISUAL_BOARD_LIVE_ENABLED')
MESSENGER_FLAGS=('PHARA_PRESENCE_DIRECT_ENABLED','PHARA_PRESENCE_MEMBERS_ENABLED','PHARA_MESSENGER_CHANNEL_INFO_ENABLED','PHARA_VOICE_ENABLED','PHARA_VOICE_CANARY_REQUESTED','PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED','PHARA_VOICE_REGULAR_DIRECT_REQUESTED')
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def verify_original_verifier(preflight):
    # Known installed historical commit a2e13550, staged current e18d3d62.
    # Distinct exact sources, never accept arbitrary bytes or silently replace.
    preflight.host.lock();need(sha(preflight.read_source(ROOT/'deploy/verify-deploy-images.py'))==OLD_VERIFIER and sha(preflight.read_source(preflight.stage/'deploy/verify-deploy-images.py'))==STAGED_VERIFIER,'actual-old-and-staged-verifier-pin');return True

def verify_promoted_observation(preflight,journal,record,hold):
    journal.exact(record);h=preflight.host;h.lock();v=h.v;need(record['phase'] in ('conversion-prepared','target-markers-committed-held','gateway-start-dispatched') and record['sqlStarted'] is True and record['targetVerified'] is True and record['prepoint'] and record['postpoint'],'promoted-phase')
    # Exact staged artifact identity and immutable review bundle, old source
    # provenance and new promoted bytes. Existing verifier must still succeed.
    verify_original_verifier(preflight);artifact=h.target();preflight.verify_pins();candidate=preflight.promotion.load_candidate(preflight.stage,preflight.read_source);need(candidate==preflight.promotion_candidate,'promoted-candidate-drift')
    target=record['targetMarkers']['presence'];voice=record['targetMarkers']['voice'];expected=target['sources'];need(artifact['artifactVerified'] is True and artifact['release']==target['release']==record['approved']['plan']['targetRelease'] and artifact['image']==target['image']==record['approved']['plan']['targetImage'] and artifact['artifactSHA']==record['approved']['artifactSHA256'],'exact-target-artifact-drift');need(h.sources(ROOT)==expected and sha(canonical(expected))==record['approved']['targetSourceSHA256'],'promoted-installed-source-drift')
    need(all(sha(preflight.read_source(ROOT/n))==candidate['files'][n]['target'] for n in candidate['files']),'promoted-controller-drift')
    state_path=preflight.stage/'deploy/schema-guards/paired-74-13-operator-release-state-review.py';spec=importlib.util.spec_from_file_location('paired_operator_release_state_observation',state_path);state=importlib.util.module_from_spec(spec);spec.loader.exec_module(state);need(state.observe(preflight,record) is True,'release-state-current-observation');preflight.exact('targetChecks',TARGET,target['scope']);preflight.verify_backup_helpers('target');need(h.identity()==(target['scope'],target['incarnation']),'target-owner-scope-incarnation')
    # Exact current app/platform/Messenger image/health and durable database /
    # ingress identities from actual Docker, not target-marker assertions.
    ids={k:v.ids(k) for k in SERVICES};anchors={k:h.anchor(ids[k],k,ready=(k!='caddy')) for k in SERVICES};need(anchors==target['anchors'],'target-runtime-anchor-drift')
    for k in ('app','platform','messenger'):
        i=ids[k];need(v.view('container',i,'.Image')==target['image'] and v.view('container',i,'.Config.Image')=='phara:'+target['release'],'target-runtime-image-drift');v.docker('exec',i,'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz')
    flags={**preflight.flag_env(ids['app'],OWNER_FLAGS),**preflight.flag_env(ids['messenger'],MESSENGER_FLAGS)};need(flags==preflight.contract.FLAGS,'target-active-feature-flag-drift')
    # Do not silently enable Discussions or new quiet delivery after schema.
    discussion=preflight.flag_env(ids['messenger'],('PHARA_MESSENGER_DISCUSSIONS_ENABLED',));need(discussion=={'PHARA_MESSENGER_DISCUSSIONS_ENABLED':'false'},'target-discussions-not-disabled')
    for role,k in (('owner','app'),('messenger','messenger')):v.docker('exec',ids[k],'/usr/local/bin/phara','presence-private-file-metadata',role)
    v.docker('exec',ids['messenger'],'/usr/local/bin/phara','presence-private-local-state','enabled');need(h.net(ids['app'],ids['messenger'],True,target['network'])==target['network'] and sha(h.raw_env())==target['envSHA'],'target-private-network-env-drift')
    _,cfg=v.config(h.origin);need(v.sfu_check(cfg)==ids['livekit'],'target-sfu-identity');v.private_config(ids['messenger'],ids['livekit'],cfg);v.local_health(ids['messenger'],cfg['PHARA_REGULAR_VOICE_CONTROL_IP'])
    # The distinct voice-disabled baseline ID is durable prior observation,
    # never guessed from active Messenger identity. Require its exact proof.
    baseline=record.get('baselineObservation');need(type(baseline) is dict and set(baseline)=={'messenger','image','mounts','schema','scope','incarnation'} and baseline=={'messenger':voice['messenger'],'image':target['image'],'mounts':voice['messengerMounts'],'schema':TARGET,'scope':target['scope'],'incarnation':target['incarnation']},'target-baseline-observation-missing-or-drift')
    expected_records=(record['approved']['oldVoice'],record['approved']['oldPresence']) if record['phase']=='conversion-prepared' else (voice,target)
    need(journal.s.read(VOICE)==canonical(expected_records[0]) and journal.s.read(PRESENCE)==canonical(expected_records[1]),'target-marker-observation-drift')
    running=v.view('container',ids['caddy'],'.State.Running');need(type(running) is bool,'gateway-state')
    if record['phase']=='gateway-start-dispatched':need(running and hold.absent_exact(record['holdIdentitySHA256']) is True,'gateway-final-state');v.site_health(cfg)
    else:
        pin=record.get('holdIdentitySHA256');need(type(pin) is str and re.fullmatch('[a-f0-9]{64}',pin) and not running and hold.readback()==pin,'gateway-held-state')
    return True
