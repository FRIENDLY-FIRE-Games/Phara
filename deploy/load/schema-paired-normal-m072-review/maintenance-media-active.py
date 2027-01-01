"""Hosted-only extension of the actual paired encrypted recovery rehearsal.
Runs ordinary product app/platform/Messenger and literal direct audio before
and after migrations against the SAME fixture DBs. Maintains one original
Caddy/SFU identity and keys, no published ports, no production paths/markers.
"""
import base64,hashlib,ipaddress,json,os,pathlib,re,secrets,shutil,subprocess,tempfile,time
HEX=re.compile('[a-f0-9]{64}');IMAGE=re.compile('sha256:[a-f0-9]{64}')
SFU='livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c'
CADDY='caddy:2.11.9-alpine';ORIGIN='https://127.0.0.1:19443';FLAGS=('PHARA_PRESENCE_ENABLED','PHARA_PRESENCE_PRIVATE_ENABLED','PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED','PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED','PHARA_VISUAL_BOARD_READ_ENABLED','PHARA_VISUAL_BOARD_COMMENTS_ENABLED','PHARA_VISUAL_BOARD_LIVE_ENABLED')
class IntegratedRefused(ValueError):
    pass
def need(ok,r):
    if not ok:raise IntegratedRefused(r)
def b64(raw):return base64.b64encode(raw).decode('ascii')
def canonical(r):return json.dumps(r,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
class Media:
    def __init__(self,f,base):
        need(os.environ.get('PHARA_PAIRED_MAINTENANCE_MEDIA_SYNTHETIC')=='1' and os.environ.get('GITHUB_ACTIONS')=='true' and os.environ.get('RUNNER_ENVIRONMENT')=='github-hosted','integrated-hosted-only')
        self.f=f;self.base=base;self.root=f.root;self.work=pathlib.Path('/tmp')/('phara-ordinary-media.'+secrets.token_hex(4));self.work.mkdir(mode=0o700);self.rootfiles=[];self.rootdirs=[];self.summaries={};self.product_ids={};self.old_anchor=None;self.tokens=[];self.live={};self.caddy=None;self.sfu=None
        self.browserhome=self.work/'browser-home';self.browserhome.mkdir(mode=0o700)
        self.secret={k:b64(secrets.token_bytes(32)) for k in ('auth','gateway','service','webhook')};self.platform_password=secrets.token_hex(32);self.sfu_key='fixture'+secrets.token_hex(12);self.sfu_secret=secrets.token_hex(32)
    def run(self,*a,data=None,timeout=60):
        p=subprocess.run(a,input=data,stdin=subprocess.DEVNULL if data is None else None,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout,check=False);need(p.returncode==0,'integrated-fixed-helper-failed');return p.stdout
    def docker(self,*args,**kw):return self.f.d(*args,**kw)
    def install(self,raw,name,uid,gid,mode):
        need(re.fullmatch(r'[a-zA-Z0-9_.-]+',name) and type(raw) is bytes and 0<len(raw)<=65536,'integrated-material')
        src=self.work/('input-'+secrets.token_hex(8));src.write_bytes(raw);src.chmod(0o600);dest=self.work/name
        self.run('/usr/bin/sudo','-n','/usr/bin/install','-o',str(uid),'-g',str(gid),'-m',mode,str(src),str(dest));src.unlink();self.rootfiles.append(dest);return dest
    def openssl(self,*args):return self.run('openssl',*args)
    def key_material(self):
        # Same actual private pair as independently verified mTLS probe.
        owner=self.f.keydirs['workspace'];messenger=self.f.keydirs['messenger'];ca=owner.parent/'ca';seed=self.openssl('pkey','-in',str(ca/'ticket.key'),'-outform','DER');need(seed[:16]==bytes.fromhex('302e020100300506032b657004220420') and len(seed)==48,'integrated-ticket-seed')
        self.secret['signing-seed']=b64(seed[-32:]);self.secret['signing-public']=b64((owner/'ticket-public').read_bytes())
        self.presence={}
        for role,root,mapping in [('owner',owner,{'app-cert.pem':'app.pem','app-key.pem':'app.key','peer-ca.pem':'ca.pem','direct-peer-spki':'direct.spki','direct-request':'direct-request','direct-response':'direct-response'}),('messenger',messenger,{'owner-ca.pem':'ca.pem','owner-spki':'app.spki','direct-client-cert.pem':'direct.pem','direct-client-key.pem':'direct.key','direct-request':'direct-request','direct-response':'direct-response'})]:
            args=[];pins={}
            for name,src in mapping.items():
                raw=(root/src).read_bytes();raw=b64(bytes.fromhex(raw.decode('ascii'))).encode('ascii') if name.endswith('spki') else b64(raw).encode('ascii') if name in ('direct-request','direct-response') else raw
                dest=self.install(raw,role+'-'+name,0,10001,'0440');args+=self.f.bind(dest,'/run/secrets/phara_presence_'+name);pins[name]=sha(raw)
            self.presence[role]=args
        # Same provider credentials mounted read-only across both ordinary
        # product runs, exact metadata expected by the untagged executable.
        runtime=self.work/'runtime';self.run('/usr/bin/sudo','-n','/usr/bin/install','-d','-o','0','-g','0','-m','0555',str(runtime));self.rootdirs.append(runtime)
        for name,raw,uid,gid,mode in [('settings.json',canonical({'sfuIPv4':self.sfu_ip}),0,0,'0444'),('sfu.key',self.sfu_key.encode('ascii'),10001,10001,'0400'),('sfu.secret',self.sfu_secret.encode('ascii'),10001,10001,'0400')]:
            src=self.work/('material-'+secrets.token_hex(8));src.write_bytes(raw);src.chmod(0o600);dest=runtime/name;self.run('/usr/bin/sudo','-n','/usr/bin/install','-o',str(uid),'-g',str(gid),'-m',mode,str(src),str(dest));src.unlink();self.rootfiles.append(dest)
        self.runtime=runtime
        for name in ('ca.key','ca.crt','tls.key','tls.csr','tls.crt','tls.ext'):need(not (self.work/name).exists(),'integrated-tls-collision')
        self.openssl('req','-x509','-newkey','rsa:2048','-nodes','-days','1','-subj','/CN=Phara-integrated-fixture-CA','-addext','basicConstraints=critical,CA:TRUE','-keyout',str(self.work/'ca.key'),'-out',str(self.work/'ca.crt'))
        self.openssl('req','-new','-newkey','rsa:2048','-nodes','-subj','/CN=127.0.0.1','-keyout',str(self.work/'tls.key'),'-out',str(self.work/'tls.csr'))
        (self.work/'tls.ext').write_text('subjectAltName=IP:127.0.0.1\nbasicConstraints=critical,CA:FALSE\nextendedKeyUsage=serverAuth\n',encoding='ascii')
        self.openssl('x509','-req','-in',str(self.work/'tls.csr'),'-CA',str(self.work/'ca.crt'),'-CAkey',str(self.work/'ca.key'),'-CAcreateserial','-days','1','-extfile',str(self.work/'tls.ext'),'-out',str(self.work/'tls.crt'))
        self.openssl('verify','-CAfile',str(self.work/'ca.crt'),'-verify_ip','127.0.0.1',str(self.work/'tls.crt'))
        for relative in ('.pki/nssdb','.local/share/pki/nssdb'):
            db=self.browserhome/relative;db.mkdir(parents=True,mode=0o700);self.run('certutil','-N','--empty-password','-d','sql:'+str(db));self.run('certutil','-A','-n','phara-integrated-fixture','-t','C,,','-i',str(self.work/'ca.crt'),'-d','sql:'+str(db));actual=self.run('certutil','-L','-n','phara-integrated-fixture','-a','-d','sql:'+str(db));expected=self.openssl('x509','-in',str(self.work/'ca.crt'),'-outform','DER');need(self.run('openssl','x509','-outform','DER',data=actual)==expected,'integrated-nss-ca')
        for name in ('ca.key','tls.csr','tls.ext','ca.srl'):(self.work/name).unlink()
        original=(self.f.old/'deploy/Caddyfile.messenger').read_bytes();need(original==(self.root/'deploy/Caddyfile.messenger').read_bytes() and original.startswith(b'{\n') and original.count(b'{$PHARA_SITE} {\n')==1,'integrated-gateway-source')
        self.caddy_tls_key=self.install((self.work/'tls.key').read_bytes(),'caddy-tls.key',0,0,'0400');(self.work/'tls.key').unlink()
        caddy=original.replace(b'{\n',b'{\n    default_sni 127.0.0.1\n    auto_https disable_redirects\n',1).replace(b'{$PHARA_SITE} {\n',b'{$PHARA_SITE} {\n    tls /fixture/tls.crt /fixture/tls.key\n',1);(self.work/'Caddyfile').write_bytes(caddy)
        config=f"""port: 7880
rtc:
  tcp_port: 7881
  udp_port: 7882
  use_external_ip: false
  node_ip: 127.0.0.1
  enable_loopback_candidate: true
  ips:
    includes: [127.0.0.1/32]
room:
  auto_create: false
  max_participants: 8
  empty_timeout: 60
  departure_timeout: 15
turn:
  enabled: false
keys:
  {self.sfu_key}: {self.sfu_secret}
logging:
  level: warn
""";(self.work/'sfu.yaml').write_text(config,encoding='ascii')
        for name in ('sfu.yaml','Caddyfile','tls.crt'):(self.work/name).chmod(0o444)
        self.fixed_key_digest=self.actual_key_digest()
    def actual_key_digest(self):
        pins={}
        for p in self.rootfiles:
            raw=self.run('/usr/bin/sudo','-n','/usr/bin/sha256sum','--',str(p)).decode('ascii').split()[0];need(HEX.fullmatch(raw),'integrated-key-file-digest');pins[str(p.relative_to(self.work))]=raw
        return sha(canonical({'files':pins,'environment':{k:sha(v.encode()) for k,v in self.secret.items()},'private-fixture':self.f.key_pin,'ca':sha((self.work/'ca.crt').read_bytes()),'cert':sha((self.work/'tls.crt').read_bytes()),'sfu-config':sha((self.work/'sfu.yaml').read_bytes()),'gateway-config':sha((self.work/'Caddyfile').read_bytes())}))
    def network(self,suffix,static=False):
        if not static:return self.f.net(suffix)
        used=[]
        for n in self.f.out('network','ls','--quiet','--no-trunc').splitlines():
            for item in self.f.inspect('network',n).get('IPAM',{}).get('Config') or []:
                if item.get('Subnet'):
                    p=ipaddress.ip_network(item['Subnet']);
                    if p.version==4:used.append(p)
        sub=next((p for p in (ipaddress.ip_network('10.252.'+str(i)+'.0/29') for i in range(256)) if not any(p.overlaps(n) for n in used)),None);need(sub is not None,'integrated-media-subnet')
        name=self.f.prefix+'-'+suffix;need(self.f.d('network','inspect',name,check=False).returncode!=0,'integrated-network-collision');self.f.network_action('create','--internal','--subnet',str(sub),'--gateway',str(sub.network_address+1),'--label',self.f.label,name);self.f.networks.append(name);return name
    def create(self,name,image,network,env=None,mounts=(),command=(),user='10001:10001',entrypoint=None,ip=None,alias=None,readonly=False):
        need(IMAGE.fullmatch(image) and name not in self.live,'integrated-fixed-container')
        a=['create','--name',self.f.prefix+'-'+name,'--label',self.f.label,'--network',network,'--user',user,'--memory','512m','--memory-swap','512m','--cpus','2','--cap-drop','ALL','--security-opt','no-new-privileges','--restart','no']
        if ip:a+=['--ip',ip]
        if alias:a+=['--network-alias',alias]
        if readonly:a+=['--read-only']
        for k,v in (env or {}).items():a+=['-e',k+'='+v]
        a+=list(mounts)
        if entrypoint:a+=['--entrypoint',entrypoint]
        i=self.f.out(*a,image,*command);self.f.containers.append(i);self.live[name]=i;v=self.f.inspect('container',i);need(v['Config']['Labels']['phara.local.paired.schema']==self.f.nonce and v['Image']==image and not v['HostConfig']['PortBindings'],'integrated-container-boundary');return i
    def attach(self,i,net,alias=None,ip=None):
        args=(['--alias',alias] if alias else [])+(['--ip',ip] if ip else [])+[net,i];self.f.network_action('connect',*args)
    def start(self,i):self.docker('start',i)
    def stop(self,i,remove=False):
        v=self.f.inspect('container',i);need(v['Config']['Labels']['phara.local.paired.schema']==self.f.nonce,'integrated-stop-label')
        if v['State']['Running']:self.docker('stop','-t','15',i,timeout=30)
        need(self.f.inspect('container',i)['State']['Running'] is False,'integrated-stop-confirmation')
        if remove:self.docker('container','rm',i)
    def ready(self,i,url='http://127.0.0.1:8080/readyz'):
        for _ in range(60):
            if self.docker('exec',i,'/usr/local/bin/phara','check',url,check=False).returncode==0:return
            need(self.f.inspect('container',i)['State']['Running'],'integrated-product-exited');time.sleep(.5)
        raise IntegratedRefused('integrated-readiness-timeout')
    def env(self,kind,pair,inc):
        need(kind in ('app','platform','messenger'),'integrated-service-role')
        cfg={'PHARA_BASE_URL':ORIGIN,'PHARA_PLATFORM_SCOPE':self.f.scope,'PHARA_PLATFORM_SIGNING_KEY_ID':'maintenance-fixture'}
        if kind in ('app','messenger'):cfg['PHARA_PLATFORM_PUBLIC_KEY']=self.secret['signing-public']
        if kind in ('platform','messenger'):cfg.update(PHARA_PLATFORM_SERVICE_KEY=self.secret['service'],PHARA_IDENTITY_WEBHOOK_KEY_ID='fixture-hook-v1',PHARA_IDENTITY_WEBHOOK_KEY=self.secret['webhook'])
        db=pair['messenger' if kind=='messenger' else 'workspace'];cfg.update(PGHOST=db['alias'],PGDATABASE=db['db'],PGUSER='phara_platform' if kind=='platform' else db['role'],PGPASSWORD=self.platform_password if kind=='platform' else self.f.password,PGSSLMODE='disable')
        if kind=='app':cfg.update({k:'1' for k in FLAGS});cfg.update(PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED='0',PHARA_PRESENCE_CONTROL_LISTEN_IP=self.f.control_ip,PHARA_PRESENCE_CONTROL_SUBNET=self.f.inspect('network',self.f.control)['IPAM']['Config'][0]['Subnet'],PHARA_PRESENCE_CONTROL_INCARNATION=inc,PHARA_AUTH_KEY=self.secret['auth'],PHARA_TASKS_ENABLED='1',PHARA_CLIENT_RELEASE_DIR='/fixture/releases')
        if kind=='platform':cfg.update(PHARA_PLATFORM_ADDR='0.0.0.0:8080',PHARA_PLATFORM_SIGNING_SEED=self.secret['signing-seed'],PHARA_GATEWAY_KEY=self.secret['gateway'])
        if kind=='messenger':cfg.update(PHARA_MESSENGER_ADDR='0.0.0.0:8080',PHARA_PRESENCE_DIRECT_ENABLED='1',PHARA_PRESENCE_MEMBERS_ENABLED='1',PHARA_PRESENCE_CONTROL_INCARNATION=inc,PHARA_MESSENGER_CHANNEL_INFO_ENABLED='true',PHARA_VOICE_ENABLED='false',PHARA_VOICE_CANARY_REQUESTED='false',PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED='false',PHARA_VOICE_REGULAR_DIRECT_REQUESTED='true')
        return cfg
    def setup(self,pair):
        self.appnet=self.network('media-app');self.msgnet=self.network('media-messenger');self.sfunet=self.network('media-sfu-control',True);self.medianet=self.network('media-sfu-media');s=self.f.inspect('network',self.sfunet)['IPAM']['Config'][0]['Subnet'];self.sfu_ip=str(ipaddress.ip_network(s).network_address+2);self.key_material()
        # Existing paired fixture owner and platform-reader grants remain exact;
        # add only a fresh synthetic LOGIN password for real platform process.
        self.f.d('exec',pair['workspace']['id'],'psql','-Xq','-v','ON_ERROR_STOP=1','-U','postgres','-d','phara','-c',"ALTER ROLE phara_platform PASSWORD '"+self.platform_password+"';")
        for i in range(3):
            account=self.f.query(pair['workspace'],"INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('integrated-media-"+str(i)+"@example.invalid',now(),decode('aa','hex')) RETURNING id;",False);need(re.fullmatch('[1-9][0-9]*',account),'integrated-account');token=secrets.token_urlsafe(32);need(re.fullmatch('[A-Za-z0-9_-]{43}',token),'integrated-session-token');self.tokens.append(token)
            self.f.query(pair['workspace'],"INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('"+sha(token.encode())+"','hex'),"+account+",clock_timestamp()+interval '2 hours',false);",False)
        self.releases=self.f.vol('media-empty-releases');self.caddydata=self.f.vol('media-caddy-data');self.caddyconfig=self.f.vol('media-caddy-config');self.f.init_vol(self.releases,'chmod 755 /setup')
        sfu_image=os.environ['PHARA_INTEGRATED_SFU_ID'];caddy_image=os.environ['PHARA_INTEGRATED_CADDY_ID'];need(IMAGE.fullmatch(sfu_image) and IMAGE.fullmatch(caddy_image),'integrated-image-pin')
        for image in (sfu_image,caddy_image):
            meta=self.f.inspect('image',image);need(meta['Id']==image and meta['Os']=='linux' and meta['Architecture']=='amd64','integrated-pulled-image-identity')
        digest=SFU.split('@',1)[1];need(any(x in ('livekit/livekit-server@'+digest,'docker.io/livekit/livekit-server@'+digest) for x in self.f.inspect('image',sfu_image)['RepoDigests']),'integrated-sfu-repo-digest')
        self.sfu=self.create('media-livekit',sfu_image,self.sfunet,mounts=self.f.bind(self.work/'sfu.yaml','/fixture/sfu.yaml'),command=('--config','/fixture/sfu.yaml'),ip=self.sfu_ip,readonly=True);self.attach(self.sfu,self.medianet)
        self.caddy=self.create('media-caddy',caddy_image,self.appnet,env={'PHARA_SITE':ORIGIN,'PHARA_GATEWAY_KEY':self.secret['gateway']},mounts=self.f.bind(self.work/'Caddyfile','/etc/caddy/Caddyfile')+self.f.bind(self.work/'tls.crt','/fixture/tls.crt')+self.f.bind(self.caddy_tls_key,'/fixture/tls.key')+self.f.volmount(self.caddydata,'/data')+self.f.volmount(self.caddyconfig,'/config'),user='0:0');self.attach(self.caddy,self.msgnet);self.attach(self.caddy,self.medianet)
    def anchor(self,i):
        v=self.f.inspect('container',i)
        # Docker Engine reports mount points from an unordered map; order is
        # not identity. Retain every field and exact multiplicity, canonicalize
        # only enumeration order before hashing the immutable anchor.
        mounts=v['Mounts'];need(type(mounts) is list and all(type(m) is dict and type(m.get('Destination')) is str for m in mounts),'integrated-anchor-mount-shape')
        need(len({m['Destination'] for m in mounts})==len(mounts),'integrated-anchor-mount-duplicate')
        return {'id':v['Id'],'image':v['Image'],'mounts':sorted(mounts,key=canonical),'networks':{n:self.f.inspect('network',n)['Id'] for n in sorted(v['NetworkSettings']['Networks'])},'ports':v['HostConfig']['PortBindings'] or {}}
    def browser(self,phase,app,messenger):
        s=self.f.inspect('container',self.sfu);c=self.f.inspect('container',self.caddy);need(s['State']['Running'] and c['State']['Running'] and set(s['NetworkSettings']['Networks'])=={self.sfunet,self.medianet} and set(c['NetworkSettings']['Networks'])=={self.appnet,self.msgnet,self.medianet},'integrated-sfu-network')
        for n,ids in ((self.sfunet,{self.sfu,messenger}),(self.medianet,{self.sfu,self.caddy}),(self.f.control,{app,messenger})):
            data=self.f.inspect('network',n);need(data['Internal'] is True and set(data['Containers'])==ids,'integrated-private-membership')
        addresses=[s['NetworkSettings']['Networks'][n]['IPAddress'] for n in (self.sfunet,self.medianet)];gateway=c['NetworkSettings']['Networks'][self.medianet]['IPAddress'];pid=s['State']['Pid'];need(type(pid) is int and pid>1,'integrated-sfu-pid')
        host=os.readlink('/proc/self/ns/net');ns=self.run('/usr/bin/sudo','-n','/usr/bin/readlink',f'/proc/{pid}/ns/net').decode().strip();need(re.fullmatch(r'net:\[[0-9]+\]',host) and re.fullmatch(r'net:\[[0-9]+\]',ns) and ns!=host,'integrated-namespace')
        env=dict(os.environ);env.update(PHARA_ORDINARY_MEDIA_SYNTHETIC='1',PHARA_ORDINARY_MEDIA_HOME=str(self.browserhome),PHARA_MEDIA_TOKENS_JSON=json.dumps(self.tokens),PHARA_MEDIA_CADDY_IP=gateway,PHARA_MEDIA_HOST_NETNS=host,PHARA_MEDIA_EXPECTED_NETNS=ns,PHARA_MEDIA_NETNS_UID=str(os.geteuid()),PHARA_MEDIA_NETNS_GID=str(os.getegid()),PHARA_MEDIA_NETNS_IPS=' '.join(addresses),PHARA_PAIRED_MEDIA_STAGE=phase)
        allowed='HOME,GITHUB_ACTIONS,RUNNER_ENVIRONMENT,PHARA_ORDINARY_MEDIA_SYNTHETIC,PHARA_ORDINARY_MEDIA_HOME,PHARA_MEDIA_TOKENS_JSON,PHARA_MEDIA_CADDY_IP,PHARA_MEDIA_HOST_NETNS,PHARA_MEDIA_EXPECTED_NETNS,PHARA_MEDIA_NETNS_UID,PHARA_MEDIA_NETNS_GID,PHARA_MEDIA_NETNS_IPS,PLAYWRIGHT_BROWSERS_PATH,PHARA_PAIRED_MEDIA_STAGE'
        node=shutil.which('node');need(node and pathlib.Path(node).is_absolute(),'integrated-node');review=pathlib.Path(os.environ['GITHUB_WORKSPACE']).resolve(strict=True);need(self.base.git(review,'rev-parse','HEAD')==self.base.git(self.root,'rev-parse','HEAD') and (review/'deploy/load/messenger-ordinary-media-browser.mjs').read_bytes()==(self.root/'deploy/load/messenger-ordinary-media-browser.mjs').read_bytes(),'integrated-browser-source')
        p=subprocess.run(['/usr/bin/sudo','-n','--preserve-env='+allowed,'/usr/bin/nsenter','--target',str(pid),'--net','--','/usr/bin/setpriv','--reuid',str(os.geteuid()),'--regid',str(os.getegid()),'--clear-groups','--bounding-set=-all','--inh-caps=-all','--ambient-caps=-all','--no-new-privs','--',node,str(review/'deploy/load/messenger-ordinary-media-browser.mjs')],env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=300,check=False)
        if p.returncode!=0:
            for line in (p.stdout+p.stderr)[-65536:].decode('utf-8','replace').splitlines():
                if line.startswith('Ordinary synthetic audio failed '):
                    try:e=json.loads(line[len('Ordinary synthetic audio failed '):]);label=e.get('stage');category=e.get('category');need(type(label) is str and re.fullmatch('[a-z0-9-]{1,60}',label) and type(category) is str and re.fullmatch('[A-Za-z0-9_-]{1,60}',category),'integrated-media-diagnostic');print('Integrated actual media refused '+phase+' stage='+label+' category='+category,flush=True)
                    except Exception:pass
            raise IntegratedRefused('integrated-real-media-failed')
        rows=[json.loads(line) for line in p.stdout.decode('utf-8').splitlines() if line.startswith('{"ordinary":true,')];need(len(rows)==1,'integrated-media-result');result=rows[0];need(result.get('https') is True and result.get('authenticatedDistinctAccounts')==3 and all(result.get(k) is True for k in ('legacyCookieDenied','outsiderDenied','wrongNonceDenied')) and result.get('toneOnsets')==3 and result.get('deviceCaptureAttempts')==0 and all(type(v) is int and v>0 for key in ('audioPackets','decodedAudioSamples') for v in result[key]) and len(result['audioPackets'])==len(result['decodedAudioSamples'])==2,'integrated-actual-audio-proof');return result
    def active(self,pair,phase,inc,app_data):
        need(phase in ('old','target') and phase not in self.summaries,'integrated-media-phase');need((phase=='old' and not self.f.sql_started) or (phase=='target' and self.f.sql_started and self.f.target_verified),'integrated-sticky-no-old-runtime')
        if phase=='old':
            need(self.f.last_marker is None and not self.f.marker.exists(),'integrated-old-marker')
            self.setup(pair)
        else:
            marker=json.loads(self.f.marker.read_bytes());need(self.f.marker.read_bytes()==self.f.last_marker and marker.get('phase')=='postpoint-verified' and marker.get('sqlStarted') is True and marker.get('targetVerified') is True,'integrated-target-postpoint-marker')
            need(self.actual_key_digest()==self.fixed_key_digest,'integrated-before-target-key-drift');need(self.old_anchor==sha(canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy),'keys':self.fixed_key_digest})),'integrated-before-target-ingress-drift')
        image=os.environ['PHARA_INTEGRATED_'+phase.upper()+'_IMAGE'];need(IMAGE.fullmatch(image),'integrated-product-image');meta=self.f.inspect('image',image);revision=self.base.git(self.f.old if phase=='old' else self.root,'rev-parse','HEAD');need(meta['Id']==image and meta['Config']['User']=='10001:10001' and meta['Config']['Labels']['org.opencontainers.image.revision']==revision and meta['Os']=='linux' and meta['Architecture']=='amd64','integrated-product-source-identity')
        # Durable synthetic journal claim before first runtime dispatch;
        # after SQL start only the verified target may ever enter this phase.
        self.f.state(phase+'-media-start-dispatched',ingress=sha(canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy)})))
        self.start(self.sfu)
        # Actual private SFU HTTP readiness with the pinned product utility.
        for _ in range(30):
            p=self.f.d(*self.f.common(self.sfunet),'--entrypoint','/usr/local/bin/phara',image,'check','http://'+self.sfu_ip+':7880/',check=False)
            if p.returncode==0:break
            time.sleep(.5)
        else:raise IntegratedRefused('integrated-sfu-ready')
        app=self.create('media-app-'+phase,image,pair['workspace']['net'],env=self.env('app',pair,inc),mounts=self.f.volmount(app_data,'/var/lib/phara')+self.f.volmount(self.releases,'/fixture/releases',True)+tuple(self.presence['owner']),command=('serve',));self.attach(app,self.appnet,alias='app');self.attach(app,self.f.control,alias='app',ip=self.f.control_ip)
        platform=self.create('media-platform-'+phase,image,pair['workspace']['net'],env=self.env('platform',pair,inc),entrypoint='/usr/local/bin/phara-platform',command=('serve',));self.attach(platform,self.msgnet,alias='platform')
        messenger=self.create('media-messenger-'+phase,image,pair['messenger']['net'],env=self.env('messenger',pair,inc),mounts=self.f.bind(self.runtime,'/run/phara-voice-regular-direct/runtime')+tuple(self.presence['messenger']),entrypoint='/usr/local/bin/phara-messenger',command=('serve',));self.attach(messenger,self.msgnet,alias='messenger');self.attach(messenger,self.sfunet);self.attach(messenger,self.f.control)
        self.start(app);self.ready(app);self.start(platform);self.ready(platform);self.start(messenger);self.ready(messenger)
        for role,i in [('owner',app),('messenger',messenger)]:self.docker('exec',i,'/usr/local/bin/phara','presence-private-file-metadata',role)
        self.docker('exec',messenger,'/usr/local/bin/phara','presence-private-local-state','enabled')
        self.start(self.caddy);self.product_ids[phase]=[app,platform,messenger];self.summaries[phase]=self.browser(phase,app,messenger)
        for i in (self.caddy,messenger,self.sfu):
            logs=self.base.invoke(['docker','logs',i],timeout=30,check=False);need(logs.returncode==0,'integrated-service-log-proof');raw=logs.stdout+logs.stderr
            need(re.search(rb'access_token=|phara_client_id=|join_request=|eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+',raw) is None and all(x.encode('ascii') not in raw for x in (*self.tokens,self.sfu_secret,self.secret['gateway'])),'integrated-log-credential-absence')
        self.f.state(phase+'-media-drain-dispatched',ingress=sha(canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy)})))
        for i,remove in ((self.caddy,False),(messenger,True),(self.sfu,False),(app,True),(platform,True)):self.stop(i,remove)
        self.f.barrier(pair)
        if phase=='old':self.old_anchor=sha(canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy),'keys':self.fixed_key_digest}))
        else:need(self.actual_key_digest()==self.fixed_key_digest and self.old_anchor==sha(canonical({'sfu':self.anchor(self.sfu),'caddy':self.anchor(self.caddy),'keys':self.fixed_key_digest})) and set(self.product_ids['old']).isdisjoint(self.product_ids['target']),'integrated-same-ingress-new-writers')
        print('PASS integrated '+phase+' actual ordinary audio, scoped private readiness, exact ingress stop and same durable DB barrier',flush=True)
    def cleanup(self):
        # Only the exact synthetic temp directory and files created above.
        need(self.work.parent==pathlib.Path('/tmp') and re.fullmatch(r'phara-ordinary-media\.[a-f0-9]{8}',self.work.name),'integrated-cleanup-boundary')
        for p in self.rootfiles:
            if p.exists():self.run('/usr/bin/sudo','-n','/usr/bin/rm','-f','--',str(p))
        for p in self.rootdirs:
            if p.exists():self.run('/usr/bin/sudo','-n','/usr/bin/rmdir','--',str(p))
        shutil.rmtree(self.work)
