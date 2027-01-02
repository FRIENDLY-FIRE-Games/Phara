"""Read-only Compose rendering for paired numbered maintenance. No up/exec.
The ordinary same-schema ChannelInfo guard stays unchanged. Exact active old
and target config and voice-only baseline difference must all compare first.
Rendered secrets stay in process and are never emitted or serialized.
"""
import copy,hashlib,json,pathlib,re,subprocess
ROOT='/opt/phara';HEX=re.compile('[a-f0-9]{64}');VOICE_MOUNT='/run/phara-voice-regular-direct/runtime'
VOICE_FLAGS={'PHARA_VOICE_ENABLED':'false','PHARA_VOICE_CANARY_REQUESTED':'false','PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED':'false','PHARA_VOICE_REGULAR_DIRECT_REQUESTED':'true'}
DISCUSSIONS_ENV='PHARA_MESSENGER_DISCUSSIONS_ENABLED'
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(v):return hashlib.sha256(canonical(v)).hexdigest()
def prefix(stage,active):
    need(type(stage) is str and (stage==ROOT or re.fullmatch(r'/opt/phara/\.release\.[A-Za-z0-9]+',stage)),'render-stage')
    a=['/usr/bin/docker','compose','--project-name','phara','--project-directory',ROOT,'--env-file',ROOT+'/.env','--env-file',ROOT+'/.messenger.env']
    if active:a+=['--env-file',ROOT+'/.voice-regular-managed/regular-direct.env']
    a+=['--env-file',ROOT+'/.presence-private-managed/presence.env','--file',stage+'/compose.yaml','--file',stage+'/compose.messenger.yaml']
    if active:a+=['--file',stage+'/compose.voice-regular-direct.yaml','--profile','voice-regular-direct']
    return a+['--file',stage+'/compose.presence-private.review.yaml']
def render_command(stage,active):return prefix(stage,active)+['config','--format','json']
def check_flags(config,flags,active):
    s=config['services'];need(config['name']=='phara','render-project')
    for key,value in flags.items():
        if key in VOICE_FLAGS:
            if active:need(s['messenger']['environment'].get(key)==value,'render-voice-flag')
            else:need(s['messenger']['environment'].get(key,'false')=='false','baseline-voice-off')
        else:
            service='app' if key.startswith('PHARA_VISUAL_BOARD') or key.endswith('_PROVIDER_ENABLED') or key in ('PHARA_PRESENCE_ENABLED','PHARA_PRESENCE_PRIVATE_ENABLED') else 'messenger'
            need(s[service]['environment'].get(key)==value,'render-active-flag')
    for name in ('app','messenger','platform','postgres','messenger-postgres','workspace-postgres'):
        if name in s:need(not s[name].get('ports'),'render-public-writer')
def compare_active(old,target,oldrelease,newrelease):
    a,b=copy.deepcopy(old),copy.deepcopy(target);need(set(a['services'])==set(b['services']),'render-service-shape')
    # Only the reviewed additive OFF setting is normalized; every other
    # service/port/mount/env/net change must still fail the complete equality.
    oldenv=a['services']['messenger']['environment'];newenv=b['services']['messenger']['environment']
    need(DISCUSSIONS_ENV not in oldenv and newenv.get(DISCUSSIONS_ENV)=='false','render-discussions-off-delta')
    del newenv[DISCUSSIONS_ENV]
    names=[]
    for k,item in a['services'].items():
        if item.get('image')=='phara:'+oldrelease:
            need(b['services'][k]['image']=='phara:'+newrelease,'render-target-image');b['services'][k]['image']=item['image'];names.append(k)
    need(set(names)>={'app','messenger','platform','migrate','messenger-migrate'} and a==b,'render-unexpected-active-change')
def compare_baseline(active,baseline):
    a,b=copy.deepcopy(active),copy.deepcopy(baseline);s=a['services'];m=s['messenger'];n=b['services']['messenger'];need(set(s)-set(b['services'])=={'livekit'},'baseline-service-delta');s.pop('livekit')
    need(m['environment'].get(DISCUSSIONS_ENV)=='false' and n['environment'].get(DISCUSSIONS_ENV)=='false','baseline-discussions-off')
    for k in ('voice-regular-control','voice-regular-media'):need(k in a['networks'] and k not in b['networks'],'baseline-voice-network');a['networks'].pop(k)
    need(m['networks'].pop('voice-regular-control') in ({},None),'baseline-messenger-network')
    for k,v in VOICE_FLAGS.items():need(m['environment'].pop(k)==v and k not in n['environment'],'baseline-voice-flag')
    mount=[x for x in m['volumes'] if x['target']==VOICE_MOUNT];need(mount==[{'type':'bind','source':'/etc/phara/voice-regular-direct/runtime','target':VOICE_MOUNT,'read_only':True,'bind':{'create_host_path':False}}],'baseline-voice-mount');m['volumes'].remove(mount[0]);need(a==b,'baseline-unrelated-change')

def receipt(old,baseline,target,approval,flags):
    p=approval['plan'];need(all(HEX.fullmatch(p[k]) for k in ('oldRelease','targetRelease')) and p['oldRelease']!=p['targetRelease'] and flags['PHARA_MESSENGER_CHANNEL_INFO_ENABLED']=='true' and flags['PHARA_VOICE_REGULAR_DIRECT_REQUESTED']=='true','render-approved-flags')
    check_flags(old,flags,True);check_flags(target,flags,True);check_flags(baseline,flags,False);compare_active(old,target,p['oldRelease'],p['targetRelease']);compare_baseline(target,baseline)
    # No raw config or dictionary hash of individual secrets. Binds only
    # complete rendered configs to exact approved operation, kept private.
    return {'format':1,'combinedApprovalSHA256':sha(approval),'oldConfigSHA256':sha(old),'targetConfigSHA256':sha(target),'baselineConfigSHA256':sha(baseline),'targetSourceSHA256':approval['targetSourceSHA256'],'dispatchAllowed':False}
class Render:
    def __init__(self,preflight,journal):self.p=preflight;self.j=journal;self.h=preflight.host
    def collect(self,stage,release,active,flags):
        self.h.lock();self.p.verify_pins();need(stage in (ROOT,str(self.p.stage)) and HEX.fullmatch(release),'render-source-identity')
        # Read-only config rendering, not the ordinary guarded runtime setup.
        # Explicitly carry the approved true ChannelInfo bit. No environment
        # file edits and no generic shell path, argv or subprocess caller.
        env=dict(self.h.v.DIRECT);env['PHARA_IMAGE']='phara:'+release;env['PHARA_MESSENGER_CHANNEL_INFO_ENABLED']=flags['PHARA_MESSENGER_CHANNEL_INFO_ENABLED']
        if stage!=ROOT:env[DISCUSSIONS_ENV]='false'
        p=subprocess.run(render_command(stage,active),cwd=ROOT,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60)
        need(p.returncode==0 and 0<len(p.stdout)<=2097152,'render-failed');return json.loads(p.stdout,object_pairs_hook=self.h.t.unique)
    def preflight(self,approval):
        self.h.lock();flags=self.p.contract.FLAGS;need(self.h.v.channel_info_setting()==flags['PHARA_MESSENGER_CHANNEL_INFO_ENABLED'],'ordinary-channel-info-readiness')
        old=self.collect(ROOT,approval['plan']['oldRelease'],True,flags);new=self.collect(approval['stage'],approval['plan']['targetRelease'],True,flags);baseline=self.collect(approval['stage'],approval['plan']['targetRelease'],False,flags)
        return receipt(old,baseline,new,approval,flags)
    def preoutage(self,r,prior):
        # The ordinary ChannelInfo entry point intentionally refuses whenever
        # a schema-maintenance journal exists. This separate read-only proof is
        # only for this exact already-authorized old 72/11 maintenance record.
        # It does not open the ordinary guard, mutate flags or start a service.
        self.h.lock();need(self.j is not None,'render-preoutage-journal-required');self.j.exact(r)
        a=r['approved'];auth=r.get('streamlinedAuthorization');flags=self.p.contract.FLAGS
        need(r['phase']=='approved-drain' and r['sqlStarted'] is False and r['targetVerified'] is False and r.get('holdIdentitySHA256') is None and r.get('prepoint') is None and r.get('postpoint') is None,'render-preoutage-phase')
        need(type(auth) is dict and HEX.fullmatch(r.get('singleOperatorApprovalSHA256','')) and sha(auth)==r['singleOperatorApprovalSHA256'] and auth['preparedSHA256']==r['approvalSHA256']==sha(a) and auth['oldSchema']==a['oldPresence']['schema']==a['oldVoice']['schema']=={'workspace':72,'messenger':11},'render-preoutage-authorization')
        receipts=r.get('machineReceipts');need(type(receipts) is dict and set(receipts)=={'recipient','transport'} and receipts['transport']['kind']=='transport' and receipts['transport']['authorizationSHA256']==r['singleOperatorApprovalSHA256'] and receipts['transport']['receiptSHA256']==r['transportMachineReceiptSHA256'] and HEX.fullmatch(r['receiptTransportSHA256']),'render-preoutage-transport')
        need(prior['combinedApprovalSHA256']==r['approvalSHA256'] and sha(prior)==auth['actualPreflight']['renderReceiptSHA256'],'render-preoutage-prior')
        raw=self.h.v.smallfile(pathlib.Path(ROOT)/'.messenger.env',0o600);need(len(raw)<=16384,'render-preoutage-channel-info-size')
        try: lines=raw.decode('ascii').splitlines()
        except UnicodeError: raise Refused('render-preoutage-channel-info-config') from None
        key='PHARA_MESSENGER_CHANNEL_INFO_ENABLED';values=[line[len(key)+1:] for line in lines if line.startswith(key+'=')]
        need(values==[flags[key]]==['true'],'render-preoutage-channel-info-config')
        # Actual old app + Messenger role/ledger/catalogue/scope, still live:
        # exact() is the maintenance-specific read-only authority, not the
        # ordinary same-schema entry point that must refuse a transition.
        self.p.exact('oldChecks',{'workspace':72,'messenger':11},a['oldPresence']['scope'])
        need(self.p.flag_env(a['oldPresence']['anchors']['messenger']['id'],(key,))=={key:'true'},'render-preoutage-channel-info-live')
        old=self.collect(ROOT,a['plan']['oldRelease'],True,flags);new=self.collect(a['stage'],a['plan']['targetRelease'],True,flags);baseline=self.collect(a['stage'],a['plan']['targetRelease'],False,flags)
        need(receipt(old,baseline,new,a,flags)==prior,'render-preoutage-config-drift');self.j.exact(r)
        return prior
    def target(self,r,prior):
        self.j.exact(r);need(r['phase']=='controller-promoted' and r['sqlStarted'] is True and r['targetVerified'] is True and r['postpoint'] and prior['combinedApprovalSHA256']==r['approvalSHA256'],'render-target-phase')
        approval=r['approved'];flags=self.p.contract.FLAGS;old=self.collect(ROOT,approval['plan']['oldRelease'],True,flags);new=self.collect(approval['stage'],approval['plan']['targetRelease'],True,flags);baseline=self.collect(approval['stage'],approval['plan']['targetRelease'],False,flags)
        need(receipt(old,baseline,new,approval,flags)==prior,'render-config-drift')
        self.p.exact('targetChecks',{'workspace':74,'messenger':13},approval['oldPresence']['scope']);self.p.verify_backup_helpers('target')
        return {'receipt':prior,'baselinePrefix':prefix(approval['stage'],False),'activePrefix':prefix(approval['stage'],True),'dispatchAllowed':False}
