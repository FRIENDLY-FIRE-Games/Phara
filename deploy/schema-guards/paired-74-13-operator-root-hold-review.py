"""Root-side bounded hold/key witness source for reviewed one-operation broker.
No CLI, no generic subprocess or shell dispatch, no live execution on import.
Only fixed nft table creation/read/delete after sticky journal observation.
"""
import hashlib,ipaddress,json,os,pathlib,re,stat,subprocess
ROOT=pathlib.Path('/opt/phara');HEX=re.compile('[a-f0-9]{64}');JOURNAL='.schema-maintenance.transition';PT='.presence-private.transition';VT='.voice-regular.transition'
KEYS=tuple('/etc/phara/presence-control/'+role+'/phara_presence_'+name for role,names in (('owner',('direct-request','direct-response','direct-peer-spki','peer-ca.pem','app-cert.pem','app-key.pem')),('messenger',('direct-request','direct-response','owner-spki','owner-ca.pem','direct-client-cert.pem','direct-client-key.pem'))) for name in names)+('/etc/phara/voice-regular-direct/livekit.yaml','/etc/phara/voice-regular-direct/keys.yaml','/etc/phara/voice-regular-direct/runtime/settings.json','/etc/phara/voice-regular-direct/runtime/sfu.key','/etc/phara/voice-regular-direct/runtime/sfu.secret')
class Refused(ValueError):pass
def need(ok,r):
    if not ok:raise Refused(r)
def canonical(v):return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')
def sha(raw):return hashlib.sha256(raw).hexdigest()
def unique(items):
    d={}
    for k,v in items:need(k not in d,'root-duplicate-json');d[k]=v
    return d
def read_fixed(path,owner,mode=None,limit=262144):
    s=path.lstat();need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and not path.is_symlink() and s.st_uid in owner and s.st_nlink==1 and not s.st_mode&0o022 and (mode is None or stat.S_IMODE(s.st_mode)==mode) and 0<s.st_size<=limit,'root-fixed-file');fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
    try:
        a=os.fstat(fd);need((a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),'root-file-race');raw=os.read(fd,s.st_size+1);need(len(raw)==s.st_size,'root-file-size');return raw
    finally:os.close(fd)
def json_read(raw):return json.loads(raw,object_pairs_hook=unique)
class Transport:
    def __init__(self,hold_module,owner,approval,prepared):
        need(os.geteuid()==0 and ROOT.resolve(strict=True)==ROOT and type(owner) is int and owner>0 and ROOT.stat().st_uid==owner and HEX.fullmatch(approval),'root-hold-boundary');self.m=hold_module;self.owner=owner;self.approval=approval;need(type(prepared) is dict and sha(canonical(prepared))==approval and prepared['oldPresence']['schema']=={'workspace':72,'messenger':11} and prepared['ingressInterruption'] is True and prepared['voiceInterruption'] is True,'root-prepared-approval');self.prepared=prepared;self.initial=None;self.identity=None;self.candidate=None;self.deleted=False;self.lock()
    def lock(self):
        import fcntl
        p=ROOT/'.deploy.lock';s=p.lstat();a=os.fstat(9);need(p.resolve(strict=True)==p and stat.S_ISREG(s.st_mode) and s.st_uid==self.owner and s.st_nlink==1 and stat.S_IMODE(s.st_mode)==0o600 and (s.st_dev,s.st_ino)==(a.st_dev,a.st_ino),'root-original-fd9');fcntl.flock(9,fcntl.LOCK_EX|fcntl.LOCK_NB)
    def record(self):
        self.lock();raw=read_fixed(ROOT/JOURNAL,{self.owner},0o600);r=json_read(raw);need(canonical(r)==raw and r['approvalSHA256']==self.approval and sha(canonical(r['approved']))==self.approval,'root-journal-approval')
        for path,role in ((PT,'presence'),(VT,'voice')):need(read_fixed(ROOT/path,{self.owner},0o600)==canonical({'kind':'paired-numbered-maintenance-v1','component':role,'approvalSHA256':self.approval}),'root-component-marker')
        return r
    def run(self,argv,data=None):
        # Private fixed invocation paths only; all argv built inside methods.
        self.lock();need(argv[0] in ('/usr/sbin/nft','/usr/sbin/iptables','/usr/sbin/iptables-legacy-save','/usr/sbin/ip','/usr/sbin/tc','/usr/bin/docker'),'root-fixed-command');p=subprocess.run(argv,input=data,stdin=subprocess.DEVNULL if data is None else None,stdout=subprocess.PIPE,stderr=subprocess.PIPE,env={'PATH':'/usr/bin:/usr/sbin:/bin','LANG':'C','DOCKER_HOST':'unix:///var/run/docker.sock'},timeout=15,check=False);need(p.returncode==0 and len(p.stdout)<=8*1024*1024,'root-fixed-command-failed');return p.stdout
    def table_names(self):
        rows=json_read(self.run(['/usr/sbin/nft','-j','list','tables']))['nftables'];return {(x['table']['family'],x['table']['name']) for x in rows if 'table' in x}
    def docker_view(self,i,expr):
        need(HEX.fullmatch(i),'root-fixed-container-id');return json_read(self.run(['/usr/bin/docker','container','inspect','--format','{{json '+expr+'}}',i]))
    def actual_backend(self,r):
        anchors=r['approved']['oldPresence']['anchors'];s=anchors['livekit'];i=s['id'];need(self.docker_view(i,'.Image')==s['image'] and self.docker_view(i,'.HostConfig.PortBindings')==s['ports'],'root-sfu-bindings');lan=s['ports']['7881/tcp'][0]['HostIp'];need(ipaddress.IPv4Address(lan).is_private,'root-lan')
        need(b'(nf_tables)' in self.run(['/usr/sbin/iptables','--version']),'root-iptables-backend');legacy=self.run(['/usr/sbin/iptables-legacy-save']);need(not any(l.startswith(b'-A ') for l in legacy.splitlines()),'root-legacy-rules-present')
        rules=json_read(self.run(['/usr/sbin/nft','-j','list','ruleset']))['nftables'];need(not any('flowtable' in row for row in rules),'root-flowtable-present')
        for row in rules:
            if 'chain' in row:
                c=row['chain'];need(c.get('hook')!='ingress' and not(c.get('hook')=='prerouting' and (type(c.get('prio')) is not int or c['prio']<=-310)),'root-early-hook-present')
        addresses=json_read(self.run(['/usr/sbin/ip','-j','address','show']));ifs=[v['ifname'] for v in addresses for a in v.get('addr_info',[]) if a.get('family')=='inet' and a.get('local')==lan];need(len(ifs)==1 and re.fullmatch('[a-zA-Z0-9_.-]{1,15}',ifs[0]),'root-lan-interface')
        links=json_read(self.run(['/usr/sbin/ip','-j','-details','link','show','dev',ifs[0]]));need(len(links)==1 and not links[0].get('xdp'),'root-xdp-present')
        for direction in ('ingress','egress'):need(json_read(self.run(['/usr/sbin/tc','-j','filter','show','dev',ifs[0],direction]))==[],'root-tc-filter-present')
        routes=json_read(self.run(['/usr/sbin/ip','-j','route','show','table','all']));need(any(x.get('type')=='local' and x.get('dst')==lan for x in routes),'root-lan-route');need(not any(x[1].startswith('phara_hold_') for x in self.table_names()),'root-hold-collision')
        # These are actual conservative host observations, not user-provided
        # booleans. Actual disposable packet proof additionally required by
        # the reviewed operation. Unknown alternative routing refuses.
        backend={k:True for k in ('linux','rootfulDocker','localUnixSocket','nftSupported','ipv4DNATAfterPriorityMinus310','noOtherPublicSFUBinding','tableAbsent','noForwardingBypass')};socket_path=pathlib.Path('/var/run/docker.sock');need(stat.S_ISSOCK(socket_path.stat().st_mode),'root-local-docker-socket');sec=json_read(self.run(['/usr/bin/docker','info','--format','{{json .SecurityOptions}}']));need(isinstance(sec,list) and not any('rootless' in str(x).lower() for x in sec),'root-rootful-docker');return self.m.plan(self.approval,lan,s['ports'],backend)
    def keys(self):
        self.lock();v={}
        for name in KEYS:
            path=pathlib.Path(name);mode=stat.S_IMODE(path.lstat().st_mode);secret=name.endswith(('keys.yaml','sfu.key','sfu.secret','direct-request','direct-response','app-key.pem','direct-client-key.pem'));need(not secret or not mode&0o007,'root-private-key-world-access');raw=read_fixed(path,{0,10001},limit=65536);v[name]=sha(raw)
        return sha(canonical(v))
    def preflight(self):
        self.lock();need(self.identity is None and not self.deleted,'root-preflight-closed');candidate=self.actual_backend({'approved':self.prepared});key=self.keys();proof={'approvalSHA256':self.approval,'holdDesiredSHA256':candidate['desiredSHA256'],'privateKeysSHA256':key};digest=sha(canonical(proof));need(self.initial is None or self.initial==digest,'root-preflight-drift');self.initial=digest;return digest
    def prepare_stores(self):
        r=self.record();need(r['phase']=='approved-drain' and not r['sqlStarted'] and self.initial is not None and r.get('rootPreflightSHA256')==self.initial,'root-store-preparation-phase');base=ROOT/'.schema-maintenance'/('paired-'+self.approval)
        # Never chown through a mutable deploy-owned path. Traverse fixed
        # directories with O_NOFOLLOW and create/chown each new leaf by fd.
        owner=self.owner;rootfd=os.open(ROOT,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
        def directory(parent,name):
            child=os.open(name,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=parent)
            try:
                s=os.fstat(child);entry=os.stat(name,dir_fd=parent,follow_symlinks=False);need(stat.S_ISDIR(s.st_mode) and s.st_uid==owner and stat.S_IMODE(s.st_mode)==0o700 and (s.st_dev,s.st_ino)==(entry.st_dev,entry.st_ino),'root-store-owner-parent');return child
            except BaseException:os.close(child);raise
        try:
            fs=os.fstat(rootfd);rs=ROOT.lstat();need(fs.st_uid==owner and (fs.st_dev,fs.st_ino)==(rs.st_dev,rs.st_ino),'root-store-base-boundary');parent=directory(rootfd,'.schema-maintenance')
            try:
                fd=directory(parent,'paired-'+self.approval)
                try:
                    for name in ('old-workspace','old-messenger','target-workspace','target-messenger'):
                        # mkdirat refuses any predecessor/symlink; never remove
                        # or reuse partial material after a refusal.
                        os.mkdir(name,0o700,dir_fd=fd);leaf=os.open(name,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=fd)
                        try:
                            x=os.fstat(leaf);entry=os.stat(name,dir_fd=fd,follow_symlinks=False);need(x.st_uid==x.st_gid==0 and stat.S_IMODE(x.st_mode)==0o700 and (x.st_dev,x.st_ino)==(entry.st_dev,entry.st_ino),'root-store-new-leaf');os.fchown(leaf,10001,10001);os.fchmod(leaf,0o700);os.fsync(leaf);x=os.fstat(leaf);entry=os.stat(name,dir_fd=fd,follow_symlinks=False);need(x.st_uid==x.st_gid==10001 and stat.S_IMODE(x.st_mode)==0o700 and (x.st_dev,x.st_ino)==(entry.st_dev,entry.st_ino),'root-store-metadata')
                        finally:os.close(leaf)
                    x=os.fstat(fd);ps=base.lstat();need(base.resolve(strict=True)==base and (x.st_dev,x.st_ino)==(ps.st_dev,ps.st_ino),'root-store-parent-drift');os.fsync(fd)
                finally:os.close(fd)
                os.fsync(parent)
            finally:os.close(parent)
        finally:os.close(rootfd)
        return True
    def apply(self):
        r=self.record();need(r['phase']=='hold-dispatched' and not r['sqlStarted'] and self.identity is None and r['approved']['ingressInterruption'] is True and r['approved']['voiceInterruption'] is True,'root-hold-dispatch-phase');need(r.get('privateKeysSHA256')==self.keys() and r.get('rootPreflightSHA256')==self.initial and self.preflight()==self.initial,'root-private-keys-before-hold');self.candidate=self.actual_backend(r);self.run(['/usr/sbin/nft','-f','-'],self.candidate['transaction'].encode('ascii'));proof=self.observe();self.identity=proof['identitySHA256'];return self.identity
    def observe(self):
        need(self.candidate is not None,'root-hold-not-initialized');name=self.candidate['desired']['table'];return self.m.nft_readback(self.candidate,json_read(self.run(['/usr/sbin/nft','-j','-a','list','table','inet',name])))
    def readback(self):
        self.record();need(self.identity is not None and not self.deleted,'root-hold-state');proof=self.observe();need(proof['identitySHA256']==self.identity,'root-hold-identity-drift');return self.identity
    def verify_target_runtime(self,r):
        # Independent final root-side runtime witness. Preserve original DB,
        # Caddy and SFU anchors; no startup, arbitrary query or host mutation.
        target=r['targetMarkers']['presence'];old=r['approved']['oldPresence']['anchors'];anchors=target['anchors']
        need(target['schema']=={'workspace':74,'messenger':13} and all(anchors[k]==old[k] for k in ('postgres','messenger-postgres','caddy','livekit')),'root-target-original-durable-anchors')
        for k,db,role,table,version in (('postgres','phara','phara','phara_schema_migrations',74),('messenger-postgres','messenger','phara_messenger_bootstrap','messenger_schema_migrations',13)):
            a=anchors[k];i=a['id'];need(self.docker_view(i,'.Image')==a['image'] and self.docker_view(i,'.State.Running') is True and self.docker_view(i,'.State.Health.Status')=='healthy','root-target-db-anchor')
            q=f"SELECT current_database()='{db}' AND current_user='{role}' AND session_user='{role}' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,{version})) FROM public.{table});"
            raw=self.run(['/usr/bin/docker','exec','-e','PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000',i,'psql','-X','-w','-q','-At','-v','ON_ERROR_STOP=1','-U',role,'-d',db,'-c',q]);need(raw in (b't',b't\n'),'root-target-exact-ledger')
        for k in ('app','platform','messenger'):
            a=anchors[k];i=a['id'];need(self.docker_view(i,'.Image')==target['image']==a['image'] and self.docker_view(i,'.State.Running') is True and self.docker_view(i,'.State.Health.Status')=='healthy','root-target-private-ready-anchor');self.run(['/usr/bin/docker','exec',i,'/usr/local/bin/phara','check','http://127.0.0.1:8080/readyz'])
        for k,running in (('livekit',True),('caddy',False)):
            a=anchors[k];i=a['id'];need(self.docker_view(i,'.Image')==a['image'] and self.docker_view(i,'.State.Running') is running,'root-target-ingress-media-anchor')
        self.run(['/usr/bin/docker','exec',anchors['messenger']['id'],'/usr/local/bin/phara','presence-private-local-state','enabled']);return True
    def delete_exact(self,identity):
        r=self.record();need(r['phase']=='hold-delete-dispatched' and r['sqlStarted'] is True and r['targetVerified'] is True and r['prepoint'] and r['postpoint'] and identity==self.identity==r['holdIdentitySHA256'] and self.readback()==identity,'root-hold-delete-phase')
        for path,k in (('.voice-regular.enabled','voice'),('.presence-private.enabled','presence')):need(read_fixed(ROOT/path,{self.owner},0o600)==canonical(r['targetMarkers'][k]),'root-target-marker-drift')
        target=r['targetMarkers']['presence'];v=r['targetMarkers']['voice'];sources=target['sources'];expected={'compose.yaml','compose.messenger.yaml','compose.voice-regular-direct.yaml','compose.presence-private.review.yaml','deploy/presence-private-managed-contract.py','deploy/presence-private-managed-transition.py','deploy/voice-regular-managed-executor.py','deploy/release-schema-gate.py','deploy/vps.sh','deploy/messenger-vps.sh','deploy/voice-pilot-guard.sh','deploy/presence-private-managed-adapter.py'}
        need(target['schema']==v['schema']=={'workspace':74,'messenger':13} and target['release']==v['release']==r['approved']['plan']['targetRelease'] and target['image']==v['image']==r['approved']['plan']['targetImage'] and set(sources)==expected and sha(canonical(sources))==r['approved']['targetSourceSHA256'] and r['privateKeysSHA256']==self.keys(),'root-target-source-and-keys')
        for name,pin in sources.items():need(sha(read_fixed(ROOT/name,{self.owner},limit=1024*1024))==pin,'root-promoted-source-drift')
        need(self.verify_target_runtime(r) is True and self.readback()==identity,'root-target-final-runtime-and-hold')
        name=self.candidate['desired']['table'];self.run(['/usr/sbin/nft','delete','table','inet',name]);need(('inet',name) not in self.table_names(),'root-hold-delete-unconfirmed');self.deleted=True
    def absent_exact(self,identity):
        self.record();return self.deleted and identity==self.identity and ('inet',self.candidate['desired']['table']) not in self.table_names()
