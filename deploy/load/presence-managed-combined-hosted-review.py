"""Genuine disposable local process matrix for combined Presence+Voice.

Hosted Linux only, pinned bases/cache, no public/host ports/network egress or
production path, no real data/keys. Actual tagged ordinary binaries, PG72/10,
Platform role, pinned LiveKit and Caddy private TLS. The synthetic lifecycle
uses actual containers and candidate network parser, NOT literal production
host/FD9/public-ingress execution. Production mutation approval stays false.
"""
import base64,hashlib,importlib.util,ipaddress,json,os,pathlib,re,secrets,shutil,subprocess,sys,tempfile,time,uuid

ROOT=pathlib.Path(__file__).resolve().parents[2]
GO="golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e"
PG="postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934"
SFU="livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c"
CADDY="caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0"
SCHEMA_PINS={"PHARA_WORKSPACE_M069_APPROVAL":"205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3","PHARA_WORKSPACE_M070_APPROVAL":"86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675","PHARA_WORKSPACE_M071_APPROVAL":"41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01","PHARA_WORKSPACE_M072_APPROVAL":"31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02","PHARA_MESSENGER_M010_APPROVAL":"548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec"}
PRESENCE_NET="phara_presence-control";PRESENCE_SUB="172.30.250.0/29";APP_IP="172.30.250.2"
VOICE_SUB="172.30.250.8/29";SFU_IP="172.30.250.10"
PHASE="initial"
class Refused(ValueError):pass
def need(ok,reason="exact-fixture-refused"):
    if not ok:raise Refused(reason)
def step(name):
    global PHASE
    PHASE=name;print("combined fixture phase: "+name,flush=True)
def b64(x):return base64.b64encode(x).decode("ascii")
def digest(p):
    h=hashlib.sha256()
    with p.open("rb") as f:
        for chunk in iter(lambda:f.read(1048576),b""):h.update(chunk)
    return h.hexdigest()
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,ROOT/"deploy"/file);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
class Fixture:
    def __init__(self):
        need(os.environ.get("GITHUB_ACTIONS")=="true" and os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and os.environ.get("RUNNER_OS")=="Linux" and os.uname().machine=="x86_64" and os.environ.get("PHARA_PRESENCE_COMBINED_SYNTHETIC")=="1")
        need(not os.environ.get("DOCKER_HOST") and not os.environ.get("DOCKER_CONTEXT"))
        self.env={"PATH":"/usr/bin:/bin","HOME":str(pathlib.Path.home()),"LANG":"C","DOCKER_HOST":"unix:///var/run/docker.sock"}
        self.sha=self.run(["git","rev-parse","HEAD"]).stdout.decode().strip()
        need(re.fullmatch("[a-f0-9]{64}",self.sha) and self.sha==os.environ.get("PHARA_PRESENCE_COMBINED_EXPECTED_SHA") and not self.run(["git","status","--porcelain","--untracked-files=all"]).stdout)
        need(self.docker("context","show").stdout==b"default\n" and self.docker("context","inspect","default","--format","{{.Endpoints.docker.Host}}").stdout==b"unix:///var/run/docker.sock\n")
        self.tmp=pathlib.Path(os.environ["RUNNER_TEMP"]).resolve();need(self.tmp==pathlib.Path("/home/runner/work/_temp"))
        self.mod=pathlib.Path(os.environ["PHARA_PRESENCE_COMBINED_GOMODCACHE"]).resolve();self.cache=pathlib.Path(os.environ["PHARA_PRESENCE_COMBINED_GOCACHE"]).resolve()
        need(self.mod.is_dir() and self.cache.is_dir() and self.mod.parent==self.tmp and self.cache.parent==self.tmp and self.mod!=self.cache)
        self.nonce=uuid.uuid4().hex;self.prefix="phara-presence-combined-"+self.nonce;self.label="phara.presence.combined="+self.nonce
        self.work=pathlib.Path(tempfile.mkdtemp(prefix=self.prefix+".",dir=self.tmp));need(self.work.parent==self.tmp and self.work.resolve()==self.work)
        self.ids={};self.images={};self.networks={};self.routes=set();self.adapter=load("fixture_adapter","presence-private-managed-adapter.py");need(self.adapter.APPROVED is False)
        self.uid=os.getuid();self.gid=os.getgid();need(self.uid>0)
        self.secret={k:b64(secrets.token_bytes(32)) for k in ("auth","service","gateway","webhook","request","response")}
        self.dbpass={"owner":secrets.token_urlsafe(24),"messenger":secrets.token_urlsafe(24),"platform":secrets.token_urlsafe(24),"bootstrap":secrets.token_urlsafe(24)}
        self.sfu_key=secrets.token_urlsafe(16);self.sfu_secret=secrets.token_urlsafe(32)
        self.base="https://phara-fixture.invalid"
    def run(self,argv,ok=True,timeout=90,stdin=None,env=None):
        p=subprocess.run(argv,cwd=ROOT,env=self.env if env is None else env,stdin=subprocess.DEVNULL if stdin is None else None,input=stdin,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=timeout)
        if ok and p.returncode!=0:
            tool=pathlib.Path(argv[0]).name
            op=argv[1] if len(argv)>1 else ""
            safeops={"docker":{"run","create","start","build","save","inspect","network","exec","compose","rm","image","ps","stop","context","container"},"openssl":{"genpkey","req","x509","verify","pkey"},"sudo":{"-n"},"git":{"rev-parse","status"}}
            raise Refused("command-"+tool+"-"+op if tool in safeops and op in safeops[tool] else "bounded-command")
        return p
    def docker(self,*args,**kw):return self.run(["/usr/bin/docker",*args],**kw)
    def view(self,kind,name,field):return json.loads(self.docker(kind,"inspect","--format","{{json "+field+"}}",name).stdout)
    def env_args(self,e):return [item for k,v in sorted(e.items()) for item in ("-e",k+"="+str(v))]
    def pins(self):
        for image in (GO,PG,SFU,CADDY):
            need(self.view("image",image,".Os")=="linux" and self.view("image",image,".Architecture")=="amd64" and any(x.endswith("@"+image.split("@")[1]) for x in self.view("image",image,".RepoDigests")))
        need(self.docker("network","inspect",PRESENCE_NET,ok=False).returncode!=0)
        planned=[ipaddress.ip_network(x) for x in (PRESENCE_SUB,VOICE_SUB)]
        for n in self.docker("network","ls","-q").stdout.decode().splitlines():
            for d in self.view("network",n,".IPAM.Config") or []:
                if d.get("Subnet"):
                    r=ipaddress.ip_network(d["Subnet"]);need(r.version!=4 or all(not r.overlaps(p) for p in planned))
    def create_networks(self):
        for key,sub in (("voice",VOICE_SUB),("presence",PRESENCE_SUB),("owner",None),("messenger-data",None),("messenger-control",None)):
            name=PRESENCE_NET if key=="presence" else self.prefix+"-"+key
            args=["network","create","--internal","--driver","bridge","--label",self.label]
            if key=="presence":args+=["--label","com.docker.compose.project=phara","--label","com.docker.compose.network=presence-control"]
            if sub:args+=["--subnet",sub]
            if key=="presence":args+=["--gateway",str(ipaddress.IPv4Network(PRESENCE_SUB).network_address+1)]
            self.docker(*args,name);self.networks[key]=name
            need(self.view("network",name,".Internal") is True and self.view("network",name,".EnableIPv6") is False)
    def root_install(self,src,dst,uid,gid,mode):
        # Authorized hosted fixture only: exact new scratch child; no /etc
        # or /opt path and no other user files. Root only to set synthetic UID.
        need(dst.parent.resolve().is_relative_to(self.work) and not dst.exists() and src.resolve().is_relative_to(self.work))
        self.run(["sudo","-n","install","-o",str(uid),"-g",str(gid),"-m",mode,str(src),str(dst)])
    def keys(self):
        raw=self.work/"raw";raw.mkdir(mode=0o700)
        owner=self.work/"owner-keys";owner.mkdir(mode=0o700)
        mes=self.work/"messenger-keys";mes.mkdir(mode=0o700)
        voice=self.work/"voice-keys";voice.mkdir(mode=0o755)
        site=self.work/"site-keys";site.mkdir(mode=0o755)
        sfu=self.work/"sfu-keys";sfu.mkdir(mode=0o755)
        def ossl(*args):return self.run(["openssl",*args]).stdout
        def k(name):
            p=raw/(name+".key");ossl("genpkey","-algorithm","ED25519","-out",str(p));return p
        def authority(name):
            ca=k(name);cert=raw/(name+".pem")
            ossl("req","-new","-x509","-key",str(ca),"-out",str(cert),"-days","2","-subj","/CN=Disposable "+name,"-addext","basicConstraints=critical,CA:TRUE","-addext","keyUsage=critical,keyCertSign,cRLSign")
            return ca,cert
        ca,cap=authority("presence-ca");siteca,sitecap=authority("site-ca")
        def leaf(name,purpose,dns=None,authority_key=ca,authority_cert=cap):
            key=k(name);cert=raw/(name+".pem");csr=raw/(name+".csr");ext=raw/(name+".ext")
            ext.write_text("basicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature\nextendedKeyUsage="+purpose+"\n"+("subjectAltName=DNS:"+dns+"\n" if dns else ""))
            ossl("req","-new","-key",str(key),"-out",str(csr),"-subj","/CN="+name)
            ossl("x509","-req","-in",str(csr),"-CA",str(authority_cert),"-CAkey",str(authority_key),"-set_serial",str({"app":2,"messenger":3,"site":4}[name]),"-out",str(cert),"-days","1","-extfile",str(ext))
            args=["verify","-purpose","sslclient" if purpose=="clientAuth" else "sslserver","-CAfile",str(authority_cert)]
            if dns:args+=["-verify_hostname",dns]
            ossl(*args,str(cert))
            return key,cert
        ak,ac=leaf("app","serverAuth","app");mk,mc=leaf("messenger","clientAuth");sk,sc=leaf("site","serverAuth","phara-fixture.invalid",siteca,sitecap)
        signing=k("signing");seed=ossl("pkey","-in",str(signing),"-outform","DER");pub=ossl("pkey","-in",str(signing),"-pubout","-outform","DER")
        need(seed[:16]==bytes.fromhex("302e020100300506032b657004220420") and len(seed)==48 and pub[:12]==bytes.fromhex("302a300506032b6570032100") and len(pub)==44)
        self.secret["signing-seed"]=b64(seed[-32:]);self.secret["public"]=b64(pub[-32:])
        def pin(k):return b64(hashlib.sha256(ossl("pkey","-in",str(k),"-pubout","-outform","DER")).digest())
        def content(name,v):
            p=raw/name;p.write_text(v);return p
        req=content("request",self.secret["request"]);res=content("response",self.secret["response"])
        for dst,files in ((owner,{"app-cert.pem":ac,"app-key.pem":ak,"peer-ca.pem":cap,"direct-peer-spki":content("peer-pin",pin(mk)),"direct-request":req,"direct-response":res}),(mes,{"owner-ca.pem":cap,"owner-spki":content("owner-pin",pin(ak)),"direct-client-cert.pem":mc,"direct-client-key.pem":mk,"direct-request":req,"direct-response":res})):
            for name,src in files.items():self.root_install(src,dst/("phara_presence_"+name),0,10001,"0440")
        self.root_install(content("wrong-pin",b64(secrets.token_bytes(32))),mes/"wrong-owner-spki",0,10001,"0440")
        self.root_install(content("voice-settings",json.dumps({"sfuIPv4":SFU_IP},separators=(",",":"))),voice/"settings.json",0,0,"0444")
        self.root_install(content("sfu-key",self.sfu_key),voice/"sfu.key",10001,10001,"0400")
        self.root_install(content("sfu-secret",self.sfu_secret),voice/"sfu.secret",10001,10001,"0400")
        self.run(["sudo","-n","chown","0:0",str(voice)]);self.run(["sudo","-n","chmod","0555",str(voice)])
        self.root_install(content("sfu-keys-yaml",self.sfu_key+": "+self.sfu_secret+"\n"),sfu/"keys.yaml",10001,10001,"0400")
        sfucfg=f"port: 7880\nbind_addresses: [\"{SFU_IP}\"]\nkey_file: /run/phara-voice/keys.yaml\nrtc:\n  tcp_port: 7881\n  udp_port: 7882\n  use_external_ip: false\n  node_ip: \"{SFU_IP}\"\nroom:\n  auto_create: false\nturn:\n  enabled: false\nlogging:\n  level: warn\n"
        self.root_install(content("sfu-config",sfucfg),sfu/"livekit.yaml",0,10001,"0440")
        for name,src in (("site.pem",sc),("site.key",sk),("ca.pem",sitecap)):self.root_install(src,site/name,0,10001,"0440")
        caddyfile="{\n auto_https disable_redirects\n}\nhttps://phara-fixture.invalid:8443 {\n tls /fixture/site.pem /fixture/site.key\n reverse_proxy app:8080\n}\n"
        self.root_install(content("caddy-config",caddyfile),site/"Caddyfile",0,10001,"0440")
        self.data=self.work/"app-data";self.run(["sudo","-n","install","-d","-o","10001","-g","10001","-m","0750",str(self.data)])
    def build(self):
        b=self.work/"build";b.mkdir(mode=0o700)
        args=["run","--rm","--pull","never","--network","none","--read-only","--user",f"{self.uid}:{self.gid}","--cap-drop","ALL","--security-opt","no-new-privileges","--cpus","2","--memory","2g","--pids-limit","256","--label",self.label,"--tmpfs","/tmp:rw,nosuid,nodev,size=1073741824,mode=1777","--mount",f"type=bind,source={ROOT},target=/src,readonly","--mount",f"type=bind,source={self.mod},target=/gomod,readonly","--mount",f"type=bind,source={self.cache},target=/gobuild","--mount",f"type=bind,source={b},target=/out","-e","HOME=/tmp","-e","GOTOOLCHAIN=local","-e","GOPROXY=off","-e","GOSUMDB=off","-e","GOFLAGS=-mod=readonly","-e","CGO_ENABLED=0","-e","GOMAXPROCS=2","-e","GOMODCACHE=/gomod","-e","GOCACHE=/gobuild","-w","/src","--entrypoint","sh",GO,"-ec","for c in phara phara-messenger phara-platform; do go build -buildvcs=false -trimpath -tags phara_presence_managed_fixture -o /out/$c ./cmd/$c; done"]
        self.docker(*args,timeout=240)
        # Actual app HTTP readiness/API; fixture static sentinels deliberately
        # not production web assets, no user UI claim.
        w=b/"web";w.mkdir(mode=0o755);(w/"messenger").mkdir(mode=0o755);w.chmod(0o755);(w/"messenger").chmod(0o755)
        for f in ("index.html","app.css","app.js","emoji-catalog.json","phara-icon.svg","workspace-shell-worker.js","messenger/index.html","messenger/app.js","messenger/voice-shell.js","messenger/voice-panel.css","messenger/voice-social.css","messenger/messenger.css","messenger/message-actions.css"):
            (w/f).write_text("disposable fixture static sentinel");(w/f).chmod(0o644)
        (b/"Dockerfile").write_text("FROM scratch\nCOPY phara phara-messenger phara-platform /usr/local/bin/\nCOPY web /app/web/dist\nUSER 10001:10001\nWORKDIR /app\nENTRYPOINT [\"/usr/local/bin/phara\"]\n")
        for gen in ("old","target1","target2"):
            tag=self.prefix+":"+gen
            self.docker("build","--network","none","--pull=false","--label",self.label,"--label","org.opencontainers.image.revision="+self.sha,"--label","phara.fixture.generation="+gen,"-t",tag,str(b),timeout=120)
            ident=self.view("image",tag,".Id");labels=self.view("image",tag,".Config.Labels")
            need(re.fullmatch("sha256:[a-f0-9]{64}",ident) and labels["org.opencontainers.image.revision"]==self.sha and labels["phara.fixture.generation"]==gen and labels["phara.presence.combined"]==self.nonce)
            # Exact synthetic staged image archive receipt; not official
            # production artifact/authentication or protected CI claim.
            archive=self.work/(gen+".tar");self.docker("save","-o",str(archive),tag,timeout=120)
            self.images[gen]={"tag":tag,"id":ident,"sha":digest(archive)}
        need(len({x["id"] for x in self.images.values()})==3)
    def guard(self,i,nets):
        need(self.view("container",i,".Id")==i and self.view("container",i,".Config.Labels")["phara.presence.combined"]==self.nonce and not self.view("container",i,".HostConfig.PortBindings") and self.view("container",i,".HostConfig.CapDrop")==["ALL"],"container-identity-label-ports-caps")
        need(self.view("container",i,".HostConfig.ReadonlyRootfs") is True and self.view("container",i,".HostConfig.Privileged") is False and self.view("container",i,".HostConfig.PublishAllPorts") is False and not self.view("container",i,".HostConfig.Devices") and not self.view("container",i,".HostConfig.VolumesFrom") and self.view("container",i,".Config.User") in ("10001:10001","999:999"),"container-security-metadata")
        need(set(self.view("container",i,".NetworkSettings.Networks"))=={self.networks[n] for n in nets},"container-network-membership")
        for n in nets:need(self.view("network",self.networks[n],".Internal") is True,"container-network-internal")
    def namespace_route(self,i):
        if i in self.routes:return
        # The target is exact synthetic container ID, no host network and no
        # additional attached network. Check its actual shared namespace.
        need(self.view("container",i,".Config.Labels")["phara.presence.combined"]==self.nonce)
        cmd=["run","--rm","--pull","never","--network","container:"+i,"--label",self.label,"--user","10001:10001","--read-only","--cap-drop","ALL","--security-opt","no-new-privileges","--memory","64m","--entrypoint","cat",GO]
        raw=self.docker(*cmd,"/proc/net/route").stdout.decode("ascii")
        need(all(f[1]!="00000000" for f in (line.split() for line in raw.splitlines()[1:]) if len(f)>=2))
        p=self.docker(*cmd,"/proc/net/ipv6_route",ok=False)
        if p.returncode==0:
            need(all(not(f[0]=="0"*32 and f[1]=="00" and f[9]!="lo") for f in (line.split() for line in p.stdout.decode("ascii").splitlines()) if len(f)>=10))
        self.routes.add(i)
    def create(self,key,image,nets,alias,env,extra,args,user="10001:10001",ip=None,entry=None,record=True):
        name=self.prefix+"-"+key
        opts=["create","--name",name,"--label",self.label,"--pull","never","--network",self.networks[nets[0]],"--network-alias",alias,"--user",user,"--cap-drop","ALL","--security-opt","no-new-privileges","--read-only","--memory","768m","--pids-limit","128","--tmpfs","/tmp:rw,nosuid,nodev,size=67108864,mode=1777"]
        if ip and nets[0] in ip:opts+=["--ip",ip[nets[0]]]
        if entry:opts+=["--entrypoint",entry]
        i=self.docker(*opts,*self.env_args(env),*extra,image,*args).stdout.decode().strip();need(re.fullmatch("[a-f0-9]{64}",i))
        for n in nets[1:]:
            a=["network","connect","--alias",alias]
            if ip and n in ip:a+=["--ip",ip[n]]
            self.docker(*a,self.networks[n],i)
        self.guard(i,nets)
        if record:self.ids[key]=i
        return i
    def replace(self,key):
        if key in self.ids:
            i=self.ids.pop(key);need(self.view("container",i,".Config.Labels")["phara.presence.combined"]==self.nonce);self.docker("rm","-f",i)
    def wait(self,key,path="readyz",attempts=50):
        i=self.ids[key]
        for _ in range(attempts):
            if self.docker("exec",i,"/usr/local/bin/phara","check","http://127.0.0.1:8080/"+path,ok=False).returncode==0:return
            need(self.view("container",i,".State.Running") is True);time.sleep(.4)
        raise Refused("actual-readiness-missing")
    def once(self,key,gen,nets,env,args,entry,extra=()):
        i=self.create(key,self.images[gen]["tag"],nets,key,env,list(extra),args,entry=entry,record=False)
        try:
            p=self.docker("start","-a",i,ok=False,timeout=90);need(p.returncode==0 and self.view("container",i,".State.ExitCode")==0)
            return p.stdout
        finally:self.docker("rm","-f",i)
    def pg(self):
        for key,network,alias,bootstrap in (("postgres","owner","owner-postgres","phara_cluster_admin"),("messenger-postgres","messenger-data","messenger-postgres","phara_messenger_bootstrap")):
            extra=["--tmpfs","/var/lib/postgresql/data:rw,nosuid,nodev,size=536870912,uid=999,gid=999,mode=0700","--tmpfs","/var/run/postgresql:rw,nosuid,nodev,size=16777216,uid=999,gid=999,mode=0750"]
            i=self.create(key,PG,[network],alias,{"POSTGRES_DB":"postgres","POSTGRES_USER":bootstrap,"POSTGRES_PASSWORD":self.dbpass["bootstrap"]},extra,[],user="999:999")
            self.docker("start",i)
            for _ in range(50):
                if self.docker("exec",i,"pg_isready","-h","127.0.0.1","-U",bootstrap,"-d","postgres",ok=False).returncode==0:break
                time.sleep(.4)
            self.docker("exec",i,"pg_isready","-h","127.0.0.1","-U",bootstrap,"-d","postgres")
        def sql(k,u,d,q):return self.docker("exec",self.ids[k],"psql","-Xq","-v","ON_ERROR_STOP=1","-U",u,"-d",d,"-c",q).stdout
        sql("postgres","phara_cluster_admin","postgres","CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '"+self.dbpass["owner"]+"'")
        sql("postgres","phara_cluster_admin","postgres","CREATE DATABASE phara OWNER phara")
        sql("messenger-postgres","phara_messenger_bootstrap","postgres","CREATE ROLE phara_messenger LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD '"+self.dbpass["messenger"]+"'")
        sql("messenger-postgres","phara_messenger_bootstrap","postgres","CREATE DATABASE messenger OWNER phara_messenger_bootstrap")
        sql("messenger-postgres","phara_messenger_bootstrap","postgres","REVOKE ALL ON DATABASE messenger FROM PUBLIC; GRANT CONNECT ON DATABASE messenger TO phara_messenger")
        sql("messenger-postgres","phara_messenger_bootstrap","messenger","REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO phara_messenger")
        actual=self.once("owner-migrate","old",["owner"],self.owner_env(False)|SCHEMA_PINS,["migrate"],"/usr/local/bin/phara")
        self.docker("exec","-i","-e","PGUSER=phara_cluster_admin","-e","PGDATABASE=phara","-e","PGHOST=/var/run/postgresql","-e","PHARA_PLATFORM_DB_PASSWORD="+self.dbpass["platform"],self.ids["postgres"],"sh","-s",stdin=(ROOT/"deploy/provision-platform.sh").read_bytes())
        q="SELECT server_scope::text||'|'||incarnation::text FROM phara_platform_config CROSS JOIN phara_presence_review_epoch WHERE phara_platform_config.singleton AND phara_presence_review_epoch.singleton AND phase='open'"
        raw=self.docker("exec",self.ids["postgres"],"psql","-XqAt","-v","ON_ERROR_STOP=1","-U","phara","-d","phara","-c",q).stdout.decode().strip()
        self.scope,self.inc=raw.split("|");need(str(uuid.UUID(self.scope))==self.scope and str(uuid.UUID(self.inc))==self.inc)
        self.once("messenger-migrate","old",["messenger-data"],self.messenger_env(False)|SCHEMA_PINS,["migrate"],"/usr/local/bin/phara-messenger")
    def db(self,kind):
        if kind=="owner":host,db,user="owner-postgres","phara","phara"
        elif kind=="platform":host,db,user="owner-postgres","phara","phara_platform"
        else:host,db,user="messenger-postgres","messenger","phara_messenger"
        return {"PGHOST":host,"PGDATABASE":db,"PGUSER":user,"PGPASSWORD":self.dbpass[kind],"PGPORT":"5432","PGSSLMODE":"disable"}
    def synthetic(self):
        return {"PHARA_LOCAL_SYNTHETIC":"1","PHARA_PRESENCE_MANAGED_FIXTURE":"1","PHARA_BASE_URL":self.base}
    def common_platform(self):
        return {"PHARA_PLATFORM_SCOPE":self.scope,"PHARA_PLATFORM_SIGNING_KEY_ID":"fixture-signing","PHARA_PLATFORM_PUBLIC_KEY":self.secret["public"],"PHARA_PLATFORM_SERVICE_KEY":self.secret["service"],"PHARA_IDENTITY_WEBHOOK_KEY_ID":"fixture-webhook","PHARA_IDENTITY_WEBHOOK_KEY":self.secret["webhook"]}
    def owner_env(self,presence):
        e=self.db("owner")|self.synthetic()|{"PHARA_AUTH_KEY":self.secret["auth"],"PHARA_ADDR":":8080","PHARA_DATA_DIR":"/var/lib/phara","PHARA_PRESENCE_ENABLED":"1","PHARA_TASKS_ENABLED":"0"}
        if presence:e.update(self.common_platform()|{"PHARA_PRESENCE_PRIVATE_ENABLED":"1","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED":"1","PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED":"1","PHARA_PRESENCE_CONTROL_LISTEN_IP":APP_IP,"PHARA_PRESENCE_CONTROL_SUBNET":PRESENCE_SUB,"PHARA_PRESENCE_CONTROL_INCARNATION":self.inc})
        return e
    def messenger_env(self,presence,voice=True):
        e=self.db("messenger")|self.synthetic()|self.common_platform()|{"PHARA_MESSENGER_ADDR":"0.0.0.0:8080","PHARA_VOICE_ENABLED":"false","PHARA_VOICE_CANARY_REQUESTED":"false","PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED":"false","PHARA_VOICE_REGULAR_DIRECT_REQUESTED":"true" if voice else "false"}
        if presence:e.update({"PHARA_PRESENCE_DIRECT_ENABLED":"1","PHARA_PRESENCE_MEMBERS_ENABLED":"1","PHARA_PRESENCE_CONTROL_INCARNATION":self.inc})
        return e
    def bind(self,src,target,ro=True):
        return ["--mount",f"type=bind,source={src},target={target}"+(",readonly" if ro else "")]
    def presence_mounts(self,role,wrong=False):
        root=self.work/("owner-keys" if role=="app" else "messenger-keys")
        names=("app-cert.pem","app-key.pem","peer-ca.pem","direct-peer-spki","direct-request","direct-response") if role=="app" else ("owner-ca.pem","owner-spki","direct-client-cert.pem","direct-client-key.pem","direct-request","direct-response")
        out=[]
        for n in names:
            src=root/("wrong-owner-spki" if wrong and n=="owner-spki" else "phara_presence_"+n)
            out+=self.bind(src,"/run/secrets/phara_presence_"+n)
        return out
    def exact_image(self,gen):
        rec=self.images[gen]
        need(self.view("image",rec["tag"],".Id")==rec["id"] and self.view("image",rec["tag"],".Config.Labels")["phara.fixture.generation"]==gen)
        return rec["tag"]
    def compose_service(self,gen,presence,wrong=False,voice=True):
        # Actual Compose recreation with the same fixed app->Messenger
        # --no-deps/force-recreate/no-build/pull-never sequence as the source
        # adapter. Fixture-only external internal networks and scratch mounts,
        # no production /opt or /etc path, no published ports.
        image=self.exact_image(gen)
        def mounts(args):
            out=[]
            need(len(args)%2==0)
            for i in range(0,len(args),2):
                need(args[i]=="--mount")
                v=dict(x.split("=",1) if "=" in x else (x,True) for x in args[i+1].split(","))
                need(v["type"]=="bind" and pathlib.Path(v["source"]).resolve().is_relative_to(self.work))
                out.append({"type":"bind","source":v["source"],"target":v["target"],"read_only":bool(v.get("readonly")),"bind":{"create_host_path":False}})
            return out
        an=["owner"]+(["presence"] if presence else [])
        mn=["messenger-control","messenger-data"]+(["voice"] if voice else [])+(["presence"] if presence else [])
        services={}
        for name,nets,env,extra in (("app",an,self.owner_env(presence),self.bind(self.data,"/var/lib/phara",False)+(self.presence_mounts("app") if presence else [])),("messenger",mn,self.messenger_env(presence,voice),(self.bind(self.work/"voice-keys","/run/phara-voice-regular-direct/runtime") if voice else [])+(self.presence_mounts("messenger",wrong) if presence else []))):
            net={n:{"aliases":[name]} for n in nets}
            if name=="app" and presence:net["presence"]["ipv4_address"]=APP_IP
            services[name]={"image":image,"container_name":self.prefix+"-"+name,"entrypoint":["/usr/local/bin/phara" if name=="app" else "/usr/local/bin/phara-messenger"],"command":["serve"],"environment":env,"networks":net,"volumes":mounts(extra),"labels":{"phara.presence.combined":self.nonce},"user":"10001:10001","read_only":True,"cap_drop":["ALL"],"security_opt":["no-new-privileges:true"],"mem_limit":"768m","pids_limit":128,"tmpfs":["/tmp:rw,nosuid,nodev,size=67108864,mode=1777"],"healthcheck":{"test":["CMD","/usr/local/bin/phara","check","http://127.0.0.1:8080/readyz"],"interval":"2s","timeout":"4s","retries":15}}
        doc={"name":self.prefix,"services":services,"networks":{n:{"external":True,"name":self.networks[n]} for n in set(an+mn)}}
        f=self.work/"combined-compose.json";f.write_text(json.dumps(doc,sort_keys=True));return f
    def wrong_pin_receipt(self,i,p):
        # Only exact synthetic state/metadata; logs are not emitted. The
        # known constructor failure must be present, not any unrelated exit.
        failed=p.returncode!=0
        stopped=self.view("container",i,".State.Running") is False
        exit_nonzero=self.view("container",i,".State.ExitCode")!=0
        mounts=self.view("container",i,".Mounts")
        pin=[m for m in mounts if m.get("Destination")=="/run/secrets/phara_presence_owner-spki"]
        pin_exact=len(pin)==1 and pin[0].get("Type")=="bind" and pin[0].get("Source")==str(self.work/"messenger-keys"/"wrong-owner-spki") and pin[0].get("RW") is False
        logs=self.docker("logs","--tail","30",i,ok=False)
        projection_refused=logs.returncode==0 and any(line.endswith(b" presence projection unavailable") for line in (logs.stdout+logs.stderr).splitlines())
        print("wrong-pin exact booleans: compose-failed="+str(int(failed))+" stopped="+str(int(stopped))+" exit-nonzero="+str(int(exit_nonzero))+" pin-mount="+str(int(pin_exact))+" projection-refused="+str(int(projection_refused)),flush=True)
        need(failed and stopped and exit_nonzero and pin_exact and projection_refused,"wrong-pin-rejection")
    def compose_recreate(self,key,gen,presence,wrong=False,voice=True):
        step("recreate-"+gen+"-"+key+"-"+("wrong-pin" if wrong else "presence" if presence else "voice" if voice else "text"))
        f=self.compose_service(gen,presence,wrong,voice);cmd=["compose","--project-name",self.prefix,"--project-directory",str(self.work),"--file",str(f)]
        before=json.loads(self.docker(*cmd,"config","--format","json").stdout)
        need(set(before["services"])=={"app","messenger"} and all(not v.get("ports") for v in before["services"].values()))
        old=self.ids.get(key)
        p=self.docker(*cmd,"up","-d","--wait","--wait-timeout","40","--no-deps","--force-recreate","--no-build","--pull","never",key,ok=False,timeout=70)
        rows=self.docker("container","ls","--all","--no-trunc","--filter","label="+self.label,"--filter","label=com.docker.compose.service="+key,"--format","{{.ID}}").stdout.decode().splitlines()
        need(len(rows)==1 and rows[0]!=old and re.fullmatch("[a-f0-9]{64}",rows[0]),"recreate-exact-container")
        i=rows[0];self.ids[key]=i
        nets=(["owner"] if key=="app" else ["messenger-control","messenger-data"]+(["voice"] if voice else []))+(["presence"] if presence else [])
        if wrong:self.wrong_pin_receipt(i,p)
        self.guard(i,nets);need(self.view("container",i,".Image")==self.images[gen]["id"],"recreate-exact-image")
        if wrong:
            print("PASS wrong-pin constructor denied under exact container guards",flush=True)
        else:
            if p.returncode!=0:
                p=self.docker("logs","--tail","30",i,ok=False);logs=p.stdout+p.stderr
                known=((b"web assets:","web-assets"),(b"private presence-control release not approved","private-approval"),(b"member presence-control release not approved","member-approval"),(b"presence-control listener unavailable","private-bind"),(b"private presence-control input unavailable","private-metadata"),(b"voice disabled:","voice-startup-disabled"),(b"messenger schema not ready","messenger-schema"),(b"presence requires approved","owner-presence-schema"))
                raise Refused(key+"-"+next((tag for text,tag in known if text in logs),"compose-start"))
            self.wait(key)
    def app(self,gen,presence):
        self.compose_recreate("app",gen,presence)
    def platform(self,gen):
        self.replace("platform");e=self.db("platform")|self.synthetic()|self.common_platform()|{"PHARA_PLATFORM_SIGNING_SEED":self.secret["signing-seed"],"PHARA_GATEWAY_KEY":self.secret["gateway"],"PHARA_PLATFORM_ADDR":"0.0.0.0:8080"}
        i=self.create("platform",self.images[gen]["tag"],["owner","messenger-control"],"platform",e,[],["serve"],entry="/usr/local/bin/phara-platform")
        self.docker("start",i);self.wait("platform")
    def messenger(self,gen,presence,wrong=False,voice=True):
        self.compose_recreate("messenger",gen,presence,wrong,voice)
    def fixed(self):
        i=self.create("livekit",SFU,["voice"],"livekit",{},self.bind(self.work/"sfu-keys","/run/phara-voice"),["--config","/run/phara-voice/livekit.yaml"],ip={"voice":SFU_IP})
        self.docker("start",i);self.wait_sfu("old")
        extra=self.bind(self.work/"site-keys","/fixture")+["--tmpfs","/data:rw,nosuid,nodev,size=16777216,uid=10001,gid=10001,mode=0700","--tmpfs","/config:rw,nosuid,nodev,size=16777216,uid=10001,gid=10001,mode=0700"]
        i=self.create("caddy",CADDY,["owner"],"phara-fixture.invalid",{},extra,["run","--config","/fixture/Caddyfile","--adapter","caddyfile"],entry="/usr/bin/caddy")
        self.docker("start",i)
    def wait_sfu(self,gen):
        for attempt in range(12):
            try:
                self.once("sfu-probe",gen,["voice"],{},["check","http://"+SFU_IP+":7880/"],"/usr/local/bin/phara")
                return
            except Refused:
                if attempt==11:raise
                time.sleep(.5)
    def network_proof(self,raw,presence):
        # Only known constant refusal codes from the actual candidate parser;
        # never print raw Docker metadata or arbitrary exception messages.
        try:
            return self.adapter.network_receipt(raw,self.ids["app"],self.ids["messenger"],presence,PRESENCE_SUB,APP_IP)
        except self.adapter.Refused as e:
            category=self.adapter.safe(e)
            if category not in {"network-fields","network-identity","network-label","network-subnet","network-members","network-member-address","app-private-ip"}:
                category="exact-adapter-refused"
            if category=="network-subnet":
                ipam=raw.get("ipam") if type(raw) is dict else None
                one=type(ipam) is list and len(ipam)==1
                row=ipam[0] if one and type(ipam[0]) is dict else {}
                count_exact=one
                subnet_exact=row.get("Subnet")==PRESENCE_SUB
                gateway_exact=row.get("Gateway")==str(ipaddress.IPv4Network(PRESENCE_SUB).network_address+1)
                print("IPAM exact booleans: count="+str(int(count_exact))+" subnet="+str(int(subnet_exact))+" gateway="+str(int(gateway_exact)),flush=True)
            raise Refused("adapter-"+category) from None
    def prove(self,gen,presence,voice=True):
        proof="proof-"+gen+"-"+("presence" if presence else "voice" if voice else "text")
        step(proof+"-ready")
        for key in ("app","messenger","platform"):self.wait(key)
        step(proof+"-namespace")
        for key in ("app","messenger","platform","postgres","messenger-postgres","caddy")+(("livekit",) if voice else ()):
            self.namespace_route(self.ids[key])
        step(proof+"-file-metadata")
        for key in ("app","messenger"):
            i=self.ids[key];need(self.view("container",i,".Image")==self.images[gen]["id"])
            if presence:self.docker("exec",i,"/usr/local/bin/phara","presence-private-file-metadata","owner" if key=="app" else key)
        step(proof+"-private-state")
        self.docker("exec",self.ids["messenger"],"/usr/local/bin/phara","presence-private-local-state","enabled" if presence else "disabled")
        # Actual authorized Platform service -> Messenger capability, genuine
        # normal regular Voice controller + independently authenticated Presence.
        step(proof+"-current-capability")
        e=self.db("owner")|self.synthetic()|{"PHARA_PLATFORM_SIGNING_KEY_ID":"fixture-signing","PHARA_PLATFORM_SIGNING_SEED":self.secret["signing-seed"]}
        out=self.once("capability-probe",gen,["owner","messenger-control"],e,["presence-managed-fixture-proof",("enabled" if presence else "disabled") if voice else "text"],"/usr/local/bin/phara")
        need(out==b"PASS actual current authenticated Voice and scoped Presence capability state\n")
        step(proof+"-private-https")
        for attempt in range(6):
            try:
                self.once("https-probe",gen,["owner"],{"SSL_CERT_FILE":"/fixture/ca.pem"},["check","https://phara-fixture.invalid:8443/readyz"],"/usr/local/bin/phara",self.bind(self.work/"site-keys"/"ca.pem","/fixture/ca.pem"))
                break
            except Refused:
                if attempt==5:raise
                time.sleep(.5)
        step(proof+"-network-receipt")
        n=self.networks["presence"];raw={"id":self.view("network",n,".Id"),"name":self.view("network",n,".Name"),"internal":self.view("network",n,".Internal"),"driver":self.view("network",n,".Driver"),"ipv6":self.view("network",n,".EnableIPv6"),"ipam":self.view("network",n,".IPAM.Config"),"labels":self.view("network",n,".Labels"),"members":self.view("network",n,".Containers")}
        self.network_proof(raw,presence)
        print("PASS "+proof+" complete",flush=True)
    def anchors(self,keys):
        out={}
        for k in keys:
            i=self.ids[k];nets=self.view("container",i,".NetworkSettings.Networks")
            # A stopped/restarted SFU gets a new ephemeral endpoint ID; the
            # immutable container/image, actual network ID/static address,
            # mounts and port bindings must remain exact.
            out[k]={"id":i,"image":self.view("container",i,".Image"),"mounts":self.view("container",i,".Mounts"),"networks":{n:{f:v.get(f) for f in ("NetworkID","IPAddress","IPPrefixLen","GlobalIPv6Address")} for n,v in nets.items()},"ports":self.view("container",i,".HostConfig.PortBindings")}
        return out
    def sql(self,key,user,db,q):
        return self.docker("exec",self.ids[key],"psql","-XqAt","-v","ON_ERROR_STOP=1","-U",user,"-d",db,"-c",q).stdout.decode().strip()
    def seed_durable(self):
        aid=self.sql("postgres","phara","phara","SELECT id FROM phara_accounts WHERE email='presence-managed-fixture@fixture.invalid'")
        need(re.fullmatch("[1-9][0-9]*",aid));self.account_id=aid
        self.sql("messenger-postgres","phara_messenger","messenger","INSERT INTO messenger_navigation_preferences(account_id,version) VALUES("+aid+",17)")
    def data_fingerprint(self):
        # No row printed. Synthetic durable current owner session and
        # Messenger navigation record are preserved across target changes.
        q="SELECT count(*)::text||'|'||COALESCE(encode(sha256(convert_to(string_agg(jsonb_build_array(a.id,s.platform_session_id,s.platform_session_epoch,s.expires_at)::text,'|' ORDER BY a.id,s.platform_session_id),'UTF8')),'hex'),'') FROM phara_accounts a JOIN phara_web_sessions s ON s.account_id=a.id WHERE a.email='presence-managed-fixture@fixture.invalid'"
        o=self.sql("postgres","phara","phara",q);need(re.fullmatch("1\|[a-f0-9]{64}",o))
        m=self.sql("messenger-postgres","phara_messenger","messenger","SELECT version FROM messenger_navigation_preferences WHERE account_id="+self.account_id)
        need(m=="17")
        return o,m
    def journal(self,phase,old,target,anchors):
        # Synthetic run-specific recovery journal, never /opt/phara marker.
        # Durable target identity and existing baseline proof are bound before
        # recreation; failed optional target retains explicit sticky state.
        r={"phase":phase,"old":self.images[old],"target":self.images[target],"source":self.sha,"schema":{"workspace":72,"messenger":10},"durable":anchors}
        raw=json.dumps(r,sort_keys=True,separators=(",",":")).encode()
        final=self.work/"fixture-transition.json";tmp=self.work/("fixture-transition-"+uuid.uuid4().hex)
        with tmp.open("xb") as f:f.write(raw);f.flush();os.fsync(f.fileno())
        os.replace(tmp,final)
        fd=os.open(self.work,os.O_RDONLY|os.O_DIRECTORY)
        try:os.fsync(fd)
        finally:os.close(fd)
        return raw
    def matrix(self):
        step("old-app-start");self.app("old",True)
        step("old-platform-start");self.platform("old")
        step("old-sfu-caddy-start");self.fixed()
        step("old-messenger-start");self.messenger("old",True)
        step("old-current-capability");self.prove("old",True)
        durable=("postgres","messenger-postgres","caddy","livekit");anchors=self.anchors(durable)
        self.seed_durable();data=self.data_fingerprint()
        for old,target,fail in (("old","target1",False),("target1","target2",True)):
            step("normalize-"+old);p=self.ids["platform"]
            self.journal("pre-stop-verified",old,target,anchors)
            self.app(old,False);self.messenger(old,False);self.prove(old,False)
            need(self.anchors(durable)==anchors and self.ids["platform"]==p and self.data_fingerprint()==data)
            self.journal("old-baseline-verified",old,target,anchors)
            step("target-baseline-"+target)
            need(digest(self.work/(target+".tar"))==self.images[target]["sha"])
            self.exact_image(target)
            # Mirror actual normal Voice drain/text commit/restart using the
            # same pinned SFU container; Presence stays disabled on text.
            for k in ("messenger","livekit"):
                i=self.ids[k];need(self.view("container",i,".Config.Labels")["phara.presence.combined"]==self.nonce);self.docker("stop","-t","10",i)
            self.app(target,False);self.platform(target);self.messenger(target,False,voice=False);self.prove(target,False,voice=False)
            need(self.view("container",self.ids["livekit"],".State.Running") is False)
            self.docker("start",self.ids["livekit"]);self.routes.discard(self.ids["livekit"]);self.wait_sfu(target)
            self.messenger(target,False);self.prove(target,False)
            need(self.anchors(durable)==anchors and self.data_fingerprint()==data);p=self.ids["platform"]
            self.journal("target-text-voice-committed",old,target,anchors)
            step("reapply-"+target)
            self.journal("target-reapplying",old,target,anchors)
            self.app(target,True);self.messenger(target,True,wrong=fail)
            if not fail:
                self.prove(target,True)
                self.journal("target-active-verified",old,target,anchors)
                (self.work/"fixture-transition.json").unlink()
            else:
                step("same-target-disabled-recovery")
                self.journal("target-reapply-failed-sticky",old,target,anchors)
                self.app(target,False);self.messenger(target,False);self.prove(target,False)
                need(all(self.view("container",self.ids[k],".Image")==self.images[target]["id"] for k in ("app","messenger")))
                raw=self.journal("same-target-disabled-recovered-sticky",old,target,anchors)
                need((self.work/"fixture-transition.json").read_bytes()==raw)
            need(self.anchors(durable)==anchors and self.ids["platform"]==p and self.data_fingerprint()==data)
        print("PASS genuine private Voice/Presence app/Messenger target1 continuation and target2 failed-pin same-target disabled recovery",flush=True)
    def cleanup(self):
        # Exact labels only, no prune or unrelated resources.
        for i in self.docker("ps","-aq","--filter","label="+self.label).stdout.decode().splitlines():
            need(self.view("container",i,".Config.Labels")["phara.presence.combined"]==self.nonce);self.docker("rm","-f",i)
        for i in self.docker("network","ls","-q","--filter","label="+self.label).stdout.decode().splitlines():
            need(self.view("network",i,".Labels")["phara.presence.combined"]==self.nonce);self.docker("network","rm",i)
        for tag in [self.prefix+":"+g for g in ("old","target1","target2")]:
            p=self.docker("image","inspect","--format",'{{index .Config.Labels "phara.presence.combined"}}',tag,ok=False)
            if p.returncode==0:need(p.stdout.decode().strip()==self.nonce);self.docker("image","rm",tag)
        need(not self.docker("ps","-aq","--filter","label="+self.label).stdout and not self.docker("network","ls","-q","--filter","label="+self.label).stdout)
        need(self.work.parent==self.tmp and self.work.resolve()==self.work and self.work.name.startswith(self.prefix+"."))
        self.run(["sudo","-n","chown","-R",str(self.uid)+":"+str(self.gid),str(self.work)])
        self.run(["chmod","-R","u+rwX",str(self.work)]);shutil.rmtree(self.work)
        print("PASS exact combined fixture cleanup (containers=0 networks=0)",flush=True)
def main():
    f=Fixture()
    try:
        step("pins");f.pins();step("build");f.build();step("synthetic-keys");f.keys();step("networks");f.create_networks();step("registered-postgres");f.pg();step("actual-process-matrix");f.matrix()
    finally:f.cleanup()
if __name__=="__main__":
    try:main()
    except Exception as e:
        reason=str(e) if isinstance(e,Refused) and re.fullmatch("[a-z0-9-]+",str(e)) else "fixture-"+type(e).__name__
        sys.exit("Combined presence fixture refused/incomplete at "+PHASE+":"+reason)
