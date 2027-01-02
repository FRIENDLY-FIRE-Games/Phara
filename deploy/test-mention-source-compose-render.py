"""Local Docker Compose config-only proof; no daemon, credentials or host mutations."""
import importlib.util,json,os,pathlib,re,subprocess,tempfile
root=pathlib.Path(__file__).resolve().parents[1]
sp=importlib.util.spec_from_file_location('contract',root/'deploy/mention-source-compose-contract.py');c=importlib.util.module_from_spec(sp);sp.loader.exec_module(c)
base=['compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','compose.presence-private.review.yaml'];extra='compose.mention-source.review.yaml'
raw='\n'.join((root/f).read_text(encoding='utf-8') for f in base+[extra]);keys=set(re.findall(r'\$\{([A-Z0-9_]+):\?',raw))
values={k:'synthetic-fixture-only' for k in keys};values.update({'PHARA_IMAGE':'phara:synthetic','PHARA_PLATFORM_SCOPE':'755063a4-4f4f-4efb-9253-b642851683d6','PHARA_PRESENCE_CONTROL_INCARNATION':'755063a4-4f4f-4efb-9253-b642851683d6','PHARA_PRESENCE_CONTROL_LISTEN_IP':'172.28.245.2','PHARA_PRESENCE_CONTROL_GATEWAY':'172.28.245.1','PHARA_PRESENCE_CONTROL_SUBNET':'172.28.245.0/29','PHARA_REGULAR_VOICE_CONTROL_IP':'172.28.246.2','PHARA_REGULAR_VOICE_CONTROL_SUBNET':'172.28.246.0/29','PHARA_REGULAR_VOICE_MEDIA_IP':'172.28.247.2','PHARA_REGULAR_VOICE_MEDIA_SUBNET':'172.28.247.0/29','PHARA_REGULAR_VOICE_HOST_LAN_IPV4':'192.168.253.2','PHARA_MENTION_SOURCE_OWNER_IP':'172.28.244.2','PHARA_MENTION_SOURCE_WRITER_IP':'172.28.244.3','PHARA_MENTION_SOURCE_SUBNET':'172.28.244.0/29','PHARA_MENTION_SOURCE_GATEWAY':'172.28.244.1','PHARA_MENTION_AUDIENCE_KEY_ID':'mention-source-fixture','PHARA_PRESENCE_ENABLED':'1','PHARA_PRESENCE_PRIVATE_ENABLED':'1','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED':'1','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED':'1','PHARA_PRESENCE_DIRECT_ENABLED':'1','PHARA_PRESENCE_MEMBERS_ENABLED':'1','PHARA_PRESENCE_DND_ENABLED':'1','PHARA_MESSENGER_DISCUSSIONS_ENABLED':'true'})
env={k:v for k,v in os.environ.items() if k.upper() in {'PATH','SYSTEMROOT','WINDIR','COMSPEC','HOME','USERPROFILE','APPDATA','LOCALAPPDATA','TEMP','TMP','PATHEXT'}}
def render(envfile,files,raw=False):
    args=['docker','compose','--project-directory',str(root),'--project-name','phara','--env-file',str(envfile),'--profile','voice-regular-direct']
    for f in files:args+=['-f',str(root/f)]
    args+=['config','--format','json']
    if raw:args+=['--no-interpolate']
    result=subprocess.run(args,env=env,cwd=root,check=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=30)
    return json.loads(result.stdout)
# Docker Compose 2.31 Windows removes create_host_path:false from rendered
# bind dictionaries, even though its uninterpolated model includes it. Only
# this known renderer quirk is adapted locally, never production contract.
def review_mounts(model,uninterpolated):
    for side in ('app','messenger'):
        raw={m['target']:m for m in uninterpolated['services'][side].get('volumes',[])}
        for m in model['services'][side].get('volumes',[]):
            if m['target'].startswith('/run/secrets/phara_mention_'):
                proof=raw[m['target']];assert proof['bind']['create_host_path'] is False
                if m.get('bind',{}).get('create_host_path') is not False:
                    assert 'create_host_path' not in m.get('bind',{});m['bind']={'create_host_path':False}
with tempfile.TemporaryDirectory(prefix='.mention-compose-review-',dir=root) as work:
    p=pathlib.Path(work)/'fixture.env';p.write_text(''.join(f'{k}={v}\n' for k,v in sorted(values.items())),encoding='utf-8')
    base_model=render(p,base)
    for enabled in (False,True):
        extra_values=values|({'PHARA_MENTION_SOURCE_OWNER_ENABLED':'1','PHARA_MESSENGER_MENTION_SOURCE_ENABLED':'1'} if enabled else {})
        p.write_text(''.join(f'{k}={v}\n' for k,v in sorted(extra_values.items())),encoding='utf-8')
        model=render(p,base+[extra]);raw_model=render(p,base+[extra],True);review_mounts(model,raw_model)
        c.guard(base_model,model,values['PHARA_MENTION_SOURCE_SUBNET'],values['PHARA_MENTION_SOURCE_OWNER_IP'],values['PHARA_MENTION_SOURCE_WRITER_IP'],values['PHARA_MENTION_AUDIENCE_KEY_ID'],enabled)
print('PASS exact signed-base Compose render, source OFF/ON, existing Presence DNS, DND/Discussion/Voice unchanged; config only')