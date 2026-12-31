"""One disposable hosted real Compose renderer + Docker network parser gate.
No application deployment, real keys, external media, host ports or prod data.
This is not a full app/Voice continuation acceptance, which remains gated.
"""
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import uuid

REPO=Path(__file__).resolve().parents[2]
NET="phara_presence-control"
SUB="172.30.250.0/29"
IP="172.30.250.2"
GO="golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e"
class Refused(ValueError):pass
def need(ok):
    if not ok:raise Refused("exact fixture refused")
def run(argv,ok=True):
    p=subprocess.run(argv,cwd=REPO,env={"PATH":"/usr/bin:/bin","HOME":str(Path.home()),"LANG":"C","DOCKER_HOST":"unix:///var/run/docker.sock"},stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60)
    if ok:need(p.returncode==0)
    return p
def docker(*args,ok=True):return run(["/usr/bin/docker",*args],ok)
def view(kind,name,template):
    return json.loads(docker(kind,"inspect","--format","{{json "+template+"}}",name).stdout)
def load(name,file):
    spec=importlib.util.spec_from_file_location(name,REPO/"deploy"/file);m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
def main():
    need(os.environ.get("GITHUB_ACTIONS")=="true" and os.environ.get("RUNNER_ENVIRONMENT")=="github-hosted" and os.environ.get("RUNNER_OS")=="Linux" and os.uname().machine=="x86_64" and os.environ.get("PHARA_PRESENCE_ADAPTER_SYNTHETIC")=="1")
    need(not os.environ.get("DOCKER_HOST") and not os.environ.get("DOCKER_CONTEXT") and docker("context","show").stdout==b"default\n" and docker("context","inspect","default","--format","{{.Endpoints.docker.Host}}").stdout==b"unix:///var/run/docker.sock\n")
    sha=run(["git","rev-parse","HEAD"]).stdout.decode().strip()
    need(re.fullmatch("[a-f0-9]{64}",sha) and sha==os.environ.get("PHARA_PRESENCE_ADAPTER_EXPECTED_SHA") and not run(["git","status","--porcelain","--untracked-files=all"]).stdout)
    need(Path(os.environ["RUNNER_TEMP"]).resolve()==Path("/home/runner/work/_temp"))
    need(view("image",GO,".Os")=="linux" and view("image",GO,".Architecture")=="amd64" and any(x.endswith("@"+GO.split("@")[1]) for x in view("image",GO,".RepoDigests")))
    a=load("actual_adapter","presence-private-managed-adapter.py");c=load("actual_contract","presence-private-managed-contract.py")
    need(a.APPROVED is False and docker("network","inspect",NET,ok=False).returncode!=0)
    nonce=uuid.uuid4().hex;label="phara.presence.adapter="+nonce
    names=["phara-presence-adapter-"+nonce+"-"+x for x in ("app","messenger","foreign")]
    created=False
    try:
        # Compose config only: synthetic values, no actual mounts or services.
        with tempfile.TemporaryDirectory(prefix="presence-adapter-",dir=os.environ["RUNNER_TEMP"]) as d:
            base=Path(d)/"base.env";presence=Path(d)/"presence.env"
            vals={k:"synthetic" for k in ("POSTGRES_PASSWORD","PHARA_AUTH_KEY","PHARA_PLATFORM_DB_PASSWORD","PHARA_PLATFORM_SIGNING_KEY_ID","PHARA_PLATFORM_SIGNING_SEED","PHARA_PLATFORM_PUBLIC_KEY","PHARA_GATEWAY_KEY","PHARA_PLATFORM_SERVICE_KEY","PHARA_IDENTITY_WEBHOOK_KEY_ID","PHARA_IDENTITY_WEBHOOK_KEY","PHARA_MESSENGER_BOOTSTRAP_PASSWORD","PHARA_MESSENGER_DB_PASSWORD")}
            vals.update(PHARA_PLATFORM_SCOPE="181090e7-9e90-42de-9a52-ae064830139a",PHARA_REGULAR_VOICE_HOST_LAN_IPV4="192.0.2.1",PHARA_REGULAR_VOICE_CONTROL_IP="172.30.248.2",PHARA_REGULAR_VOICE_MEDIA_IP="172.30.248.10",PHARA_REGULAR_VOICE_CONTROL_SUBNET="172.30.248.0/29",PHARA_REGULAR_VOICE_MEDIA_SUBNET="172.30.248.8/29",PHARA_IMAGE="phara:"+sha)
            base.write_text("".join(f"{k}={v}\n" for k,v in sorted(vals.items())))
            inc="755063a4-4f4f-4efb-9253-b642851683d6"
            for flag in (False,True):
                e={"PHARA_PRESENCE_CONTROL_SUBNET":SUB,"PHARA_PRESENCE_CONTROL_LISTEN_IP":IP,"PHARA_PRESENCE_CONTROL_INCARNATION":inc}
                for k in ("PHARA_PRESENCE_PRIVATE_ENABLED","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED","PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED","PHARA_PRESENCE_DIRECT_ENABLED","PHARA_PRESENCE_MEMBERS_ENABLED"):e[k]="1" if flag else "0"
                presence.write_text("".join(f"{k}={v}\n" for k,v in sorted(e.items())))
                cmd=["compose","--project-name","phara","--project-directory",str(REPO),"--env-file",str(base)]
                files=["--file",str(REPO/"compose.yaml"),"--file",str(REPO/"compose.messenger.yaml"),"--file",str(REPO/"compose.voice-regular-direct.yaml"),"--profile","voice-regular-direct"]
                before=json.loads(docker(*(cmd+files+["config","--format","json"])).stdout)
                after=json.loads(docker(*(cmd+["--env-file",str(presence)]+files+["--file",str(REPO/"compose.presence-private.review.yaml"),"config","--format","json"])).stdout)
                c.guard(before,after,SUB,IP,inc,flag)
        print("PASS actual Compose renderer default-OFF and additive scoped overlay",flush=True)
        docker("network","create","--internal","--driver","bridge","--subnet",SUB,"--label",label,"--label","com.docker.compose.project=phara","--label","com.docker.compose.network=presence-control",NET);created=True
        ids=[]
        for i,name in enumerate(names):
            p=docker("run","-d","--name",name,"--label",label,"--pull","never","--network",NET,"--ip","172.30.250."+str(i+2),"--user","10001:10001","--read-only","--cap-drop","ALL","--security-opt","no-new-privileges","--memory","64m","--pids-limit","16","--entrypoint","/bin/sleep",GO,"90")
            ident=p.stdout.decode().strip();need(re.fullmatch("[a-f0-9]{64}",ident))
            need(not view("container",ident,".HostConfig.PortBindings") and view("container",ident,".HostConfig.CapDrop")==["ALL"] and view("container",ident,".HostConfig.ReadonlyRootfs") is True and "no-new-privileges" in view("container",ident,".HostConfig.SecurityOpt"))
            routes=docker("exec",ident,"cat","/proc/net/route").stdout.decode("ascii").splitlines()
            need(all(line.split()[1]!="00000000" for line in routes[1:] if len(line.split())>=2))
            ids.append(ident)
            raw={"id":view("network",NET,".Id"),"name":view("network",NET,".Name"),"internal":view("network",NET,".Internal"),"driver":view("network",NET,".Driver"),"ipv6":view("network",NET,".EnableIPv6"),"ipam":view("network",NET,".IPAM.Config"),"labels":view("network",NET,".Labels"),"members":view("network",NET,".Containers")}
            if i==1:
                result=a.network_receipt(raw,ids[0],ids[1],True,SUB,IP);need(result["members"]==sorted(ids))
            if i==2:
                try:a.network_receipt(raw,ids[0],ids[1],True,SUB,IP)
                except a.Refused:pass
                else:raise Refused("foreign network member accepted")
        print("PASS actual internal Docker network metadata and foreign member refusal",flush=True)
    finally:
        for name in names:
            p=docker("container","inspect","--format",'{{index .Config.Labels "phara.presence.adapter"}}',name,ok=False)
            if p.returncode==0 and p.stdout.decode().strip()==nonce:docker("rm","-f",name)
        if created:
            need(view("network",NET,".Labels").get("phara.presence.adapter")==nonce);docker("network","rm",NET)
        need(not docker("ps","-aq","--filter","label="+label).stdout and not docker("network","ls","-q","--filter","label="+label).stdout)
        print("PASS exact labelled fixture cleanup (containers=0 networks=0)",flush=True)
if __name__=="__main__":
    try:main()
    except Exception:sys.exit("Presence adapter hosted fixture refused/incomplete")
