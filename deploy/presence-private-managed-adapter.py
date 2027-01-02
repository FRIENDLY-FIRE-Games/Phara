#!/usr/bin/env python3
"""Actual fixed host metadata/continuation adapter, review source only.

Scoped read source is approved after exact 72/10 private transport and
combined runtime review; each live operator action still requires its exact
protected transition and current actual readiness. No runtime
secrets are read or printed here. Only the original deployment lock is valid.
"""
import copy
import importlib.util
import ipaddress
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import time

ROOT=Path("/opt/phara")
PRIVATE=ROOT/".presence-private-managed"
ENV=PRIVATE/"presence.env"
FIRST_APPROVAL=PRIVATE/"first-approval.json"
MARKER={k:ROOT/(".presence-private."+k) for k in ("enabled","transition","rollback")}
APPROVED=True
PHASE="preflight"
PRESENCE_NET="phara_presence-control"
HEX=re.compile("[a-f0-9]{64}")
NONSECRET={
 "PHARA_PRESENCE_PRIVATE_ENABLED","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED",
 "PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED","PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED",
 "PHARA_PRESENCE_DIRECT_ENABLED","PHARA_PRESENCE_MEMBERS_ENABLED",
 "PHARA_PRESENCE_CONTROL_LISTEN_IP","PHARA_PRESENCE_CONTROL_SUBNET",
 "PHARA_PRESENCE_CONTROL_INCARNATION","PHARA_PLATFORM_SCOPE",
}
class Refused(ValueError):pass
def need(ok,name):
    if not ok:raise Refused(name)
def safe(e):return str(e) if isinstance(e,Refused) and re.fullmatch("[a-z0-9-]+",str(e)) else "exact-adapter-refused"
def phase(s):
    global PHASE
    PHASE=s
def module(path,name,owner):
    s=path.lstat()
    need(path.resolve(strict=True)==path and stat.S_ISREG(s.st_mode) and s.st_uid==owner and s.st_nlink==1 and not s.st_mode&0o022,"source-identity")
    spec=importlib.util.spec_from_file_location(name,path);obj=importlib.util.module_from_spec(spec);sys.modules[name]=obj;spec.loader.exec_module(obj);return obj
def filtered_env(raw,names=NONSECRET):
    need(type(raw) is bytes and len(raw)<=4096 and b"\r" not in raw and b"\x00" not in raw,"env-shape")
    try:
        # Docker Go template prints one final empty line; allow ONLY that.
        lines=raw.decode("ascii").splitlines()
        if lines and lines[-1]=="":lines.pop()
        out={}
        for line in lines:
            k,sep,v=line.partition("=")
            need(sep=="=" and k in names and k not in out and re.fullmatch("[a-zA-Z0-9./-]*",v),"env-field")
            out[k]=v
        return out
    except UnicodeError:raise Refused("env-shape") from None
def network_receipt(raw,app,mes,active,subnet,address):
    """Parse only bounded actual Docker inspect fields (no full inspect/env)."""
    need(type(raw) is dict and set(raw)=={"id","name","internal","driver","ipv6","ipam","labels","members"},"network-fields")
    need(type(raw["id"]) is str and HEX.fullmatch(raw["id"]) and raw["name"]==PRESENCE_NET and raw["internal"] is True and raw["driver"]=="bridge" and raw["ipv6"] is False,"network-identity")
    labels=raw["labels"];need(type(labels) is dict and labels.get("com.docker.compose.project")=="phara" and labels.get("com.docker.compose.network")=="presence-control","network-label")
    n=ipaddress.IPv4Network(subnet)
    need(type(raw["ipam"]) is list and len(raw["ipam"])==1 and raw["ipam"][0].get("Subnet")==subnet and raw["ipam"][0].get("Gateway")==str(n.network_address+1),"network-subnet")
    need(raw["members"] is None or type(raw["members"]) is dict,"network-members")
    members=raw["members"] or {};need(type(members) is dict and (set(members)<={app,mes} if active is None else set(members)==({app,mes} if active else set())),"network-members")
    if active is not False:
        for i in members:
            v=members[i];a=ipaddress.IPv4Interface(v["IPv4Address"])
            need(str(v.get("IPv6Address",""))=="" and a.network==n and str(a.ip)!="" and a.ip not in (n.network_address,n.network_address+1,n.broadcast_address),"network-member-address")
            if i==app:need(str(a.ip)==address,"app-private-ip")
    return {"id":raw["id"],"name":PRESENCE_NET,"internal":True,"driver":"bridge","ipv6":False,"subnet":subnet,"appIP":address,"members":sorted(members)}

class Host:
    def __init__(self,stage,release,origin,receipt_sha):
        self.owner=os.geteuid();self.stage=Path(stage);self.release=release;self.origin=origin;self.receipt_sha=receipt_sha
        need(self.owner>0 and Path.cwd()==ROOT and ROOT.resolve(strict=True)==ROOT and self.stage.parent==ROOT and re.fullmatch(r"\.release\.[A-Za-z0-9]+",self.stage.name) and HEX.fullmatch(release) and HEX.fullmatch(receipt_sha),"arguments")
        self.v=module(self.stage/"deploy/voice-regular-managed-executor.py","presence_voice_executor",self.owner)
        self.t=module(self.stage/"deploy/presence-private-managed-transition.py","presence_transition",self.owner)
        self.c=module(self.stage/"deploy/presence-private-managed-contract.py","presence_render_contract",self.owner)
        v=self.v;v.ROOT=ROOT;v.OWNER=self.owner;v.STAGE=self.stage;v.OVERLAY=self.stage/"compose.voice-regular-direct.yaml"
        v.directory(ROOT);v.directory(self.stage,0o700);v.directory(PRIVATE,0o700)
        self.lock();v.select_workspace()
        need(not any(v.exists(x) for x in (".voice-pilot.enabled",".voice-pilot.transition",".voice-pilot.rollback",".schema-maintenance.transition",".schema-maintenance.recovery",".messenger.transition")) and v.exists(".messenger.enabled"),"other-mode")
        need(v.schema_gate().ordinary_pin()==self.t.SCHEMA,"target-schema")
    def lock(self):
        # Same exact Voice executor authority and inherited original lock. This
        # Presence continuation is already scoped by its own stage/receipt.
        self.v.lock(True,self.stage,self.release,self.receipt_sha)
    def sources(self,base):
        return {k:self.v.sha(base/k) for k in sorted(self.t.SOURCE_PINS)}
    def markers(self):
        return [k for k,p in MARKER.items() if os.path.lexists(p)]
    def raw_env(self):
        return self.v.smallfile(ENV,0o400)
    def read_voice(self):
        need(self.v.markers()==["enabled"],"voice-mode")
        raw=self.v.smallfile(self.v.marker("enabled"),0o600)
        self.v.old_contract(raw)
        return raw
    def env(self,i):
        # Fixed allowlist template, no full .Config.Env JSON or secrets.
        cond=" ".join('(eq (index (split . "=") 0) "'+k+'")' for k in sorted(NONSECRET))
        fmt="{{range .Config.Env}}{{if or "+cond+"}}{{println .}}{{end}}{{end}}"
        return filtered_env(self.v.docker("container","inspect","--format",fmt,i).stdout)
    def net(self,app,mes,active,expected):
        v=self.v;ident=v.net_id(PRESENCE_NET);need(ident is not None,"private-network-missing")
        raw={"id":ident,"name":v.view("network",ident,".Name"),"internal":v.view("network",ident,".Internal"),
             "driver":v.view("network",ident,".Driver"),"ipv6":v.view("network",ident,".EnableIPv6"),
             "ipam":v.view("network",ident,".IPAM.Config"),"labels":v.view("network",ident,".Labels"),"members":v.view("network",ident,".Containers")}
        n=network_receipt(raw,app,mes,active,expected["subnet"],expected["appIP"])
        for i in (app,mes):
            nets=v.nets(i)
            if active is not None:need((PRESENCE_NET in nets)==active,"container-private-network")
            if PRESENCE_NET in nets:need(nets[PRESENCE_NET]["NetworkID"]==ident,"container-network-id")
        return n
    def identity(self):
        # Exact owner runtime role/ledger and current open owner scope,
        # only nonsecret UUID metadata; no user or credential row.
        v=self.v;i=v.ids("postgres");v.check_id(i,"postgres");v.healthy(i)
        q="""SELECT p.server_scope::text||'|'||e.incarnation::text FROM public.phara_platform_config p CROSS JOIN public.phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' AND current_database()='phara' AND current_user='phara' AND session_user='phara' AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))"""
        raw=v.docker("exec","-e","PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000",i,"psql","-X","-w","-q","-At","-v","ON_ERROR_STOP=1","-U","phara","-d","phara","-c",q).stdout
        parts=raw.decode("ascii").strip().split("|")
        need(len(parts)==2 and all(self.t.uuid_ok(x) for x in parts),"owner-identity")
        return tuple(parts)
    def anchor(self,i,service,ready=True):
        v=self.v;v.check_id(i,service)
        if ready:
            v.live(i)
            if service not in ("caddy","livekit"):v.healthy(i)
        return {"id":i,"image":v.view("container",i,".Image"),"mounts":[list(x) for x in v.mounts(i)],"networks":sorted(v.nets(i)),"ports":v.ports(i)}
    def collect(self,reference,active,release):
        phase("collect");v=self.v;t=self.t
        v.stored_release(release);image=v.image_id(release);v.image_check(release,image);v.ledger()
        _,cfg=v.config(self.origin)
        a=v.anchors();mes=v.ids("messenger");v.check_id(mes,"messenger");v.healthy(mes)
        need(v.env_voice(mes)==v.EXPECTED,"voice-flags")
        sfu=v.sfu_check(cfg);a["messenger"]=self.anchor(mes,"messenger");a["livekit"]=self.anchor(sfu,"livekit")
        v.private_config(mes,sfu,cfg);v.local_health(mes,cfg["PHARA_REGULAR_VOICE_CONTROL_IP"]);v.site_health(cfg)
        # Ordinary app/Messenger readyz checks actually validate full current
        # schema72 owner and Messenger catalog/ACL (not just numerical ledger).
        app=a["app"]["id"];v.docker("exec",app,"/usr/local/bin/phara","check","http://127.0.0.1:8080/readyz")
        scope,inc=self.identity()
        need((scope,inc)==(reference["scope"],reference["incarnation"]),"owner-scope-incarnation")
        for i in (app,mes):
            need(v.view("container",i,".Config.Image")=="phara:"+release and v.view("container",i,".Image")==image,"product-container-image")
        aa,mm=self.env(app),self.env(mes)
        flag="1" if active else "0"
        for k in ("PHARA_PRESENCE_PRIVATE_ENABLED","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED","PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED"):
            need(aa.get(k,"0")==flag,"owner-presence-flag")
        for k in ("PHARA_PRESENCE_DIRECT_ENABLED","PHARA_PRESENCE_MEMBERS_ENABLED"):
            need(mm.get(k,"0")==flag,"messenger-presence-flag")
        need(aa.get("PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED","0")=="0" and mm.get("PHARA_PLATFORM_SCOPE")==scope,"scope-or-audience")
        if active:
            need(aa.get("PHARA_PLATFORM_SCOPE")==scope and aa.get("PHARA_PRESENCE_CONTROL_INCARNATION")==inc and mm.get("PHARA_PRESENCE_CONTROL_INCARNATION")==inc and aa.get("PHARA_PRESENCE_CONTROL_LISTEN_IP")==reference["network"]["appIP"] and aa.get("PHARA_PRESENCE_CONTROL_SUBNET")==reference["network"]["subnet"],"private-config")
            for role,i in (("owner",app),("messenger",mes)):
                v.docker("exec",i,"/usr/local/bin/phara","presence-private-file-metadata",role)
        else:
            need(all(not env.get(k) for env in (aa,mm) for k in ("PHARA_PRESENCE_CONTROL_LISTEN_IP","PHARA_PRESENCE_CONTROL_SUBNET","PHARA_PRESENCE_CONTROL_INCARNATION")),"disabled-private-config-drift")
        v.docker("exec",mes,"/usr/local/bin/phara","presence-private-local-state","enabled" if active else "disabled")
        r={"kind":"scoped-presence","version":1,"release":release,"image":image,"schema":dict(t.SCHEMA),"scope":scope,"incarnation":inc,"network":self.net(app,mes,active,reference["network"]),"envSHA":t.digest(self.raw_env()),"sources":self.sources(ROOT),"anchors":a,"voiceSHA":t.digest(self.read_voice())}
        t.marker_check(r,active);t.check_env_receipt(r,self.raw_env())
        return r,{"lock":True,"catalog":True,"normal":True,"voice":True,"presence":active,"topology":True}
    def target(self):
        phase("artifact")
        v=self.v;t=self.t
        need(v.sha(self.stage/"phara-deploy-identities.json")==self.receipt_sha,"artifact-receipt")
        v.exact_file(self.stage/"deploy/verify-deploy-images.py")
        v.run("/usr/bin/python3","-B","-I",str(self.stage/"deploy/verify-deploy-images.py"),"verify-present",str(self.stage),self.release,timeout=180)
        image=v.image_id(self.release);v.image_check(self.release,image)
        return {"release":self.release,"image":image,"schema":dict(t.SCHEMA),"sources":self.sources(self.stage),"artifactSHA":self.receipt_sha,"artifactVerified":True,"stage":str(self.stage)}
    def render(self,release,base,presence):
        # Render only fixed reviewed options; output may contain ordinary
        # Compose env, stays bounded in-process and is never printed.
        plan=self.t._compose_recreate_plan(release,str(base),presence)
        cmd=plan["commands"][0];prefix=cmd[:cmd.index("up")]
        env=dict(self.v.DIRECT);env["PHARA_IMAGE"]=plan["image"];env["PHARA_MESSENGER_CHANNEL_INFO_ENABLED"]=self.v.channel_info_setting();env["PHARA_MESSENGER_DISCUSSIONS_ENABLED"]=self.v.discussion_setting()
        p=subprocess.run(prefix+["config","--format","json"],cwd=ROOT,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60)
        need(p.returncode==0 and 0<len(p.stdout)<=2097152,"compose-render")
        return json.loads(p.stdout,object_pairs_hook=self.t.unique)
    def render_guard(self,release,base,old):
        a=self.render(release,base,False);b=self.render(release,base,True)
        self.c.guard(a,b,old["network"]["subnet"],old["network"]["appIP"],old["incarnation"],True)
    def inspect_current(self,already=False):
        # Before ordinary image import: current live evidence and fixed
        # staged source/receipt SHA only, never infer target image present.
        need(self.markers()==["enabled"],"presence-marker")
        raw=self.v.smallfile(MARKER["enabled"],0o600);old=self.t.strict(raw)
        need((old["release"]==self.release) is already,"release-identity")
        actual,e=self.collect(old,True,old["release"])
        result=self.t.active_marker(raw,self.read_voice(),actual,e,self.raw_env())
        need(self.v.sha(self.stage/"phara-deploy-identities.json")==self.receipt_sha,"artifact-receipt")
        target_sources=self.sources(self.stage)
        need(all(target_sources[k]==result["sources"][k] for k in self.t.PRESENCE_PINS),"presence-source-transition")
        if already:need(target_sources==result["sources"],"committed-source-drift")
        self.render_guard(result["release"],ROOT,result)
        self.render_guard(self.release,self.stage,result)
        return result
    def preflight(self):
        need(self.markers()==["enabled"],"presence-marker")
        raw=self.v.smallfile(MARKER["enabled"],0o600);old=self.t.strict(raw)
        actual,e=self.collect(old,True,old["release"]);voice=self.read_voice()
        target=self.target()
        self.render_guard(old["release"],ROOT,old);self.render_guard(self.release,self.stage,old)
        return self.t.begin(raw,voice,actual,e,self.raw_env(),target)
    def first_baseline(self):
        """Real readonly first install preflight; no invented enabled record."""
        phase("first-baseline");v=self.v;t=self.t
        need(self.markers()==[],"first-marker-present")
        marked,stages=v.archive_delta_pending()
        need(not marked and not stages,"first-archive-transition")
        target=self.target();scope,inc=self.identity();raw_env=self.raw_env()
        env=filtered_env(raw_env,NONSECRET|{"PHARA_PRESENCE_CONTROL_GATEWAY"})
        reference={"scope":scope,"incarnation":inc,"network":{"subnet":env.get("PHARA_PRESENCE_CONTROL_SUBNET"),"appIP":env.get("PHARA_PRESENCE_CONTROL_LISTEN_IP")}}
        # Already-created, exact labelled empty internal network only. No
        # provisioning, secrets, file changes or recreation in this preflight.
        t.check_addr(reference["network"]["subnet"],reference["network"]["appIP"])
        base,e=self.collect(reference,False,self.release);voice=self.read_voice()
        t.first_preflight(base,voice,e,raw_env,target,self.markers())
        self.render_guard(self.release,ROOT,base);self.render_guard(self.release,self.stage,base)
        return base,e,voice,raw_env,target
    def inspect_first(self):
        base,_,_,_,target=self.first_baseline()
        # Fixed nonsecret hashes needed to bind an operator's explicit consent.
        print(self.t.canonical({"release":base["release"],"image":base["image"],"artifactSHA":target["artifactSHA"],"baselineSHA":self.t.digest(self.t.canonical(base))}).decode("ascii"))
    def read_first_approval(self):
        # Root-controlled, exact fixed path. Deploy user cannot create a
        # root-owned approval. No argument/body/env supplied receipt.
        p=FIRST_APPROVAL;s=p.lstat()
        def admitted(x):
            return stat.S_ISREG(x.st_mode) and x.st_uid==0 and x.st_gid==os.getegid() and stat.S_IMODE(x.st_mode)==0o440 and x.st_nlink==1 and 0<x.st_size<=4096
        need(p.resolve(strict=True)==p and admitted(s),"first-approval-file")
        fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
        try:
            a=os.fstat(fd);need(admitted(a) and (a.st_dev,a.st_ino,a.st_size)==(s.st_dev,s.st_ino,s.st_size),"first-approval-race")
            with os.fdopen(fd,"rb",closefd=False) as f:raw=f.read(4097)
            b=os.fstat(fd);need(admitted(b) and (b.st_dev,b.st_ino,b.st_size,b.st_mtime_ns)==(a.st_dev,a.st_ino,a.st_size,a.st_mtime_ns) and len(raw)==a.st_size,"first-approval-race")
            return raw
        finally:os.close(fd)
    def first_tx(self,kind):
        need(self.markers()==[kind],"first-marker")
        marked,stages=self.v.archive_delta_pending();need(not marked and not stages,"first-archive-transition")
        raw=self.v.smallfile(MARKER[kind],0o600);tx=self.t.strict(raw);self.t.first_check(tx)
        need(tx["target"]==self.target(),"first-target-binding")
        need(tx["authority"]["kind"]=="acknowledged-interruption","first-approval-kind")
        used=PRIVATE/("first-used-"+tx["nonce"]+".json")
        need(self.v.smallfile(used,0o600)==self.t.canonical({"nonce":tx["nonce"],"approvalSHA":tx["authority"]["sha"],"baselineSHA":self.t.digest(self.t.canonical(tx["baseline"]))}),"first-used-receipt")
        return raw,tx
    def activate_first(self):
        need(APPROVED,"presence-execution-not-approved")
        t=self.t;v=self.v;base,e,voice,env,target=self.first_baseline()
        approval=self.read_first_approval()
        tx=t.first_begin_interruption(base,voice,e,env,target,self.markers(),approval,int(time.time()*1000))
        raw=t.canonical(tx);used=PRIVATE/("first-used-"+tx["nonce"]+".json")
        # One-use receipt first; crash here consumes nonce without touching
        # services. Never delete or overwrite a consumed approval.
        v.create(used,t.canonical({"nonce":tx["nonce"],"approvalSHA":tx["authority"]["sha"],"baselineSHA":t.digest(t.canonical(base))}))
        fd=os.open(PRIVATE,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
        try:os.fsync(fd)
        finally:os.close(fd)
        v.create(MARKER["transition"],raw);v.sync_dir()
        # Re-read complete same disabled baseline and still-fresh protected
        # approval immediately before first potentially interrupting recreate.
        current,ce=self.collect(base,False,self.release)
        n,plan=t.first_applying_interruption(tx,current,self.read_voice(),ce,self.raw_env(),self.read_first_approval(),int(time.time()*1000))
        nxt=t.canonical(n);self.replace(MARKER["transition"],raw,nxt)
        phase("first-applying")
        self.run_plan(plan)
        observed,oe=self.collect(base,True,self.release)
        newvoice=self.reanchor_voice(observed,voice)
        committed=t.first_committed(n,observed,newvoice,oe)
        self.replace(v.marker("enabled"),voice,newvoice)
        v.create(MARKER["enabled"],t.canonical(committed));v.sync_dir()
        need(v.smallfile(MARKER["transition"],0o600)==nxt,"first-transition-drift")
        MARKER["transition"].unlink();v.sync_dir()
        print("Verified first scoped Presence activation; interruption acknowledged")
    def recover_first(self):
        need(APPROVED,"presence-execution-not-approved")
        v=self.v;t=self.t;phase("first-recovery")
        markers=self.markers();need(markers in (["transition"],["rollback"]),"first-recovery-marker")
        kind=markers[0];raw,tx=self.first_tx(kind);base=tx["baseline"]
        # A pre-apply crash never needs to recreate. Verify exact unchanged
        # baseline and leave the sticky marker for explicit operator review.
        if tx["phase"]=="first-disabled-verified":
            observed,e=self.collect(base,False,self.release)
            need(observed==base,"first-preapply-drift");t.actual_check(observed,self.read_voice(),e,False)
            print("Verified unchanged first disabled baseline; marker retained");return
        if kind=="transition":
            if tx["phase"]=="first-applying":
                tx=t.first_failure(tx);n=t.canonical(tx);self.replace(MARKER["transition"],raw,n);raw=n
            need(tx["phase"]=="first-recovery-required" and not os.path.lexists(MARKER["rollback"]),"first-recovery-state")
            os.rename(MARKER["transition"],MARKER["rollback"]);v.sync_dir()
        need(tx["phase"]=="first-recovery-required","first-recovery-state")
        observed=self.rollback_observation(base)
        plan=t.first_candidate_recovery_plan(tx,observed)
        voice=self.read_voice();self.run_plan(plan)
        final,e=self.collect(base,False,self.release);newvoice=self.reanchor_voice(final,voice)
        t.first_recovered(tx,final,newvoice,e);self.replace(v.marker("enabled"),voice,newvoice)
        need(v.smallfile(MARKER["rollback"],0o600)==raw,"first-recovery-drift")
        print("Verified same-target disabled first Presence baseline; rollback marker retained")
    def replace(self,path,old,new):
        v=self.v;need(v.smallfile(path,0o600)==old,"marker-drift")
        tmp=ROOT/(".presence-marker-"+os.urandom(16).hex());v.create(tmp,new)
        try:
            need(v.smallfile(path,0o600)==old,"marker-drift")
            os.replace(tmp,path);v.sync_dir()
        finally:
            if os.path.lexists(tmp):tmp.unlink()
    def transition(self):
        need(self.markers()==["transition"],"presence-transition")
        raw=self.v.smallfile(MARKER["transition"],0o600);tx=self.t.strict(raw)
        need(tx.get("kind")=="presence-continuation" and tx["target"]["release"]==self.release and tx["target"]["stage"]==str(self.stage) and tx["target"]["artifactSHA"]==self.receipt_sha,"transition-binding")
        return raw,tx
    def run_plan(self,plan):
        # Only internally generated fixed command plan. Never a caller argv.
        need(APPROVED,"presence-execution-not-approved")
        for cmd in plan["commands"]:
            need(cmd[0]=="/usr/bin/docker" and cmd[-1] in ("app","messenger"),"command-plan")
            env=dict(self.v.DIRECT);env["PHARA_IMAGE"]=plan["image"];env["PHARA_MESSENGER_CHANNEL_INFO_ENABLED"]=self.v.channel_info_setting();env["PHARA_MESSENGER_DISCUSSIONS_ENABLED"]=self.v.discussion_setting()
            p=subprocess.run(cmd,cwd=ROOT,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=150)
            need(p.returncode==0,"presence-recreate")
    def reanchor_voice(self,observed,oldvoice):
        # Calculate exact new canonical Voice anchor and text baseline mounts;
        # prior historical text container ID retained, actual current messenger
        # independently verified by local SFU health and exact enabled image.
        t=self.t;v=self.v;voice=t.strict(oldvoice);new=dict(voice)
        need(voice["release"]==observed["release"] and voice["image"]==observed["image"] and voice["schema"]==t.SCHEMA,"voice-anchor-release")
        new["anchors"]={k:observed["anchors"][k] for k in t.VOICE_ANCHORS}
        mounts=observed["anchors"]["messenger"]["mounts"]
        need(t.VOICE_MOUNT in mounts,"voice-anchor-mount")
        new["messengerMounts"]=[m for m in mounts if m!=t.VOICE_MOUNT]
        raw=t.canonical(new);v.old_contract(raw);observed["voiceSHA"]=t.digest(raw)
        return raw
    def normalize(self):
        need(APPROVED,"presence-execution-not-approved")
        tx=self.preflight();t=self.t;v=self.v
        raw=t.canonical(tx);voice=self.read_voice()
        v.create(MARKER["transition"],raw);v.sync_dir()
        need(v.smallfile(MARKER["enabled"],0o600)==t.canonical(tx["old"]),"enabled-marker-drift")
        MARKER["enabled"].unlink();v.sync_dir()
        self.run_plan(t.normalization_plan(tx))
        observed,e=self.collect(tx["old"],False,tx["old"]["release"])
        newvoice=self.reanchor_voice(observed,voice)
        n=t.normalized(tx,observed,newvoice,e)
        self.replace(v.marker("enabled"),voice,newvoice);self.replace(MARKER["transition"],raw,t.canonical(n))
    def record_target(self):
        need(APPROVED,"presence-execution-not-approved")
        raw,tx=self.transition();t=self.t
        observed,e=self.collect(tx["baseline"],False,self.release)
        n=t.text_committed(tx,observed,self.read_voice(),e)
        self.replace(MARKER["transition"],raw,t.canonical(n))
    def reapply(self):
        need(APPROVED,"presence-execution-not-approved")
        raw,tx=self.transition();t=self.t;v=self.v
        n=t.reapplying(tx);next_raw=t.canonical(n)
        self.replace(MARKER["transition"],raw,next_raw)
        voice=self.read_voice();self.render_guard(self.release,ROOT,n["targetText"]);self.run_plan(t.target_reapply_plan(n))
        observed,e=self.collect(n["targetText"],True,self.release)
        newvoice=self.reanchor_voice(observed,voice)
        committed=t.committed(n,observed,newvoice,e)
        self.replace(v.marker("enabled"),voice,newvoice)
        v.create(MARKER["enabled"],t.canonical(committed));v.sync_dir()
        need(v.smallfile(MARKER["transition"],0o600)==next_raw,"transition-drift")
        MARKER["transition"].unlink();v.sync_dir()
    def mark_failure(self):
        need(APPROVED,"presence-execution-not-approved")
        raw,tx=self.transition();n=self.t.recovery_required(tx)
        self.replace(MARKER["transition"],raw,self.t.canonical(n))
        need(not os.path.lexists(MARKER["rollback"]),"rollback-marker-present")
        os.rename(MARKER["transition"],MARKER["rollback"]);self.v.sync_dir()
        # A partial candidate MUST be independently inspected (including
        # stopped/unhealthy exact identities) before rollback_candidate_plan.
        # No unhealthy fallback or generic old-image operation here.

    def recover_target(self):
        need(APPROVED,"presence-execution-not-approved")
        need(self.markers()==["rollback"],"rollback-marker")
        v=self.v;t=self.t;raw=v.smallfile(MARKER["rollback"],0o600);tx=t.strict(raw)
        need(tx.get("kind")=="presence-continuation" and tx["target"]["release"]==self.release and tx["target"]["stage"]==str(self.stage) and tx["target"]["artifactSHA"]==self.receipt_sha and tx["targetText"] is not None,"rollback-binding")
        base=tx["targetText"];observed=self.rollback_observation(base)
        plan=t.rollback_candidate_plan(tx,observed)
        voice=self.read_voice();self.run_plan(plan)
        final,e=self.collect(base,False,self.release);newvoice=self.reanchor_voice(final,voice)
        t.recovery_baseline(tx,final,newvoice,e);self.replace(v.marker("enabled"),voice,newvoice)
        need(v.smallfile(MARKER["rollback"],0o600)==raw,"rollback-marker-drift")
        print("Verified same-target disabled Presence baseline; rollback marker retained")

    def rollback_observation(self,base):
        v=self.v;t=self.t;v.stored_release(self.release);image=v.image_id(self.release);v.image_check(self.release,image);v.ledger()
        _,cfg=v.config(self.origin);sfu=v.sfu_check(cfg);a={}
        for service in sorted(t.SERVICES):
            i=v.ids(service);need(i is not None,"candidate-container-missing")
            a[service]=self.anchor(i,service,ready=service not in ("app","messenger"))
            if service in ("app","messenger"):need(v.view("container",i,".Config.Image")=="phara:"+self.release and a[service]["image"]==image,"candidate-image")
        need(a["livekit"]["id"]==sfu,"candidate-sfu")
        scope,inc=self.identity();n=self.net(a["app"]["id"],a["messenger"]["id"],None,base["network"])
        observed={"release":self.release,"image":image,"schema":dict(t.SCHEMA),"sources":self.sources(ROOT),"scope":scope,"incarnation":inc,"networkID":n["id"],"envSHA":t.digest(self.raw_env()),"anchors":a,"lock":True,"catalog":True,"identity":True}
        t.check_env_receipt(base,self.raw_env())
        return observed

def main():
    if sys.argv[1:]==["supported"]:
        sys.exit(0 if APPROVED else 1)
    need(len(sys.argv)==6 and sys.argv[1] in ("inspect-current","verify-current","check","normalize","record-target","reapply","mark-failure","recover-target","inspect-first","activate-first","recover-first"),"arguments")
    action,stage,release,origin,receipt=sys.argv[1:]
    if action not in ("inspect-current","verify-current","check","inspect-first"):need(APPROVED,"presence-execution-not-approved")
    host=Host(stage,release,origin,receipt)
    if action=="inspect-current":host.inspect_current();print("Exact current Presence/Voice and staged source preflight (no image import)")
    elif action=="verify-current":host.inspect_current(already=True);host.target();print("Exact already committed Presence/Voice release verified")
    elif action=="check":host.preflight();print("Exact current Presence, Voice and staged same-schema artifact verified")
    elif action=="normalize":host.normalize()
    elif action=="record-target":host.record_target()
    elif action=="reapply":host.reapply()
    elif action=="mark-failure":host.mark_failure()
    elif action=="inspect-first":host.inspect_first()
    elif action=="activate-first":host.activate_first()
    elif action=="recover-first":host.recover_first()
    else:host.recover_target()
if __name__=="__main__":
    try:main()
    except Exception as e:sys.exit("Presence continuation refused/incomplete: "+PHASE+":"+safe(e))
