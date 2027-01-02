"""Source-only real Docker Compose rendering of the DND activation successor.

Reads only a checked-in Compose chain and synthetic nonsecret fixture files;
no Docker daemon, actual server env files, runtime changes or credentials.
"""
import copy
import hashlib
import importlib.util
import json
import os
import re
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT=Path(__file__).resolve().parents[1]
FLAG="PHARA_PRESENCE_DND_ENABLED"
BRIDGE_SHA="675a17e89a7d7b34dd4a594795800665ea55ee0e92b0448acaf682f3edccdf73"
LINE="      PHARA_PRESENCE_DND_ENABLED: ${PHARA_PRESENCE_DND_ENABLED:-0}\n"
PRESENCE_KEYS=("PHARA_PRESENCE_PRIVATE_ENABLED","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED",
 "PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED","PHARA_PRESENCE_DIRECT_ENABLED",
 "PHARA_PRESENCE_MEMBERS_ENABLED")
OPTIONAL={
 "app":("PHARA_QUIET_VIRGIN_OWNER_ENABLED","PHARA_WORKSPACE_ALERTS_ENABLED",
        "PHARA_QUIET_FENCE_DELIVERY_ENABLED","PHARA_MENTION_OWNER_ENABLED",
        "PHARA_WORKSPACE_QUIET_CONTROL_ENABLED","PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED"),
 "messenger":("PHARA_QUIET_VIRGIN_WRITER_ENABLED","PHARA_QUIET_FENCE_WRITER_ENABLED",
              "PHARA_MESSENGER_MENTION_RUNTIME_ENABLED","PHARA_CHANNEL_MENTIONS_ENABLED")
}
INC="755063a4-4f4f-4efb-9253-b642851683d6"
SUB="172.29.244.0/29"; IP="172.29.244.2"

# Existing reviewed private Presence topology, unchanged by this successor.
spec=importlib.util.spec_from_file_location("presence_contract",ROOT/"deploy/presence-private-managed-contract.py")
contract=importlib.util.module_from_spec(spec);spec.loader.exec_module(contract)

class Refused(ValueError): pass
def need(ok):
    if not ok: raise Refused("DND-only activation render refused")

def environment(service):
    value=service.get("environment",{})
    need(type(value) is dict)
    return value

def assert_activation_render(before,after,enabled):
    """Pure same-schema activation delta. Actual signed/live evidence is separate."""
    need(type(enabled) is bool and type(before) is dict and type(after) is dict)
    a=copy.deepcopy(before);b=copy.deepcopy(after)
    for model in (a,b):
        need(model["name"]=="phara")
        services=model["services"]
        need(environment(services["app"]).get("PHARA_PRESENCE_ENABLED")=="1")
        for side,flags in OPTIONAL.items():
            env=environment(services[side])
            need(all(env.get(k,"0") in ("0","false") for k in flags))
        for name,service in services.items():
            if name!="app":need(FLAG not in environment(service))
    # The previously deployed bridge intentionally has no Compose mapping.
    need(FLAG not in environment(a["services"]["app"]))
    need(environment(b["services"]["app"]).pop(FLAG,None)==("1" if enabled else "0"))
    need(a==b)  # all other env/config, network, volume, service, port and image fields

def plan_workspace_env_optin(base_raw,later_raw):
    """Pure nonlogging plan: exactly one canonical literal key, no file writes."""
    pattern=re.compile(rb"^[ \t]*(?:export[ \t]+)?PHARA_PRESENCE_DND_ENABLED(?=[ \t:=]|$)")
    assignment=re.compile(rb"^[ \t]*(?:export[ \t]+)?[A-Za-z_][A-Za-z0-9_]*[ \t]*[:=][ \t]*(.*)$")
    def lines(raw):
        need(type(raw) is bytes and 0<len(raw)<=65536 and all(v>=32 or v in (9,10) for v in raw))
        try:raw.decode("utf-8")
        except UnicodeError:raise Refused("DND-only activation env refused") from None
        result=raw.splitlines(keepends=True)
        for line in result:
            physical=line.rstrip(b"\n");trimmed=physical.strip(b" \t")
            if not trimmed or trimmed.startswith(b"#"):continue
            match=assignment.fullmatch(physical);need(match is not None)
            v=match[1]
            # Do not interpret multiline/continued values or edit another
            # setting that incorporates this feature key by interpolation.
            if v.startswith((b"'",b'"')):
                q=v[:1];quoted=re.escape(q)+rb"(?:\\.|[^"+re.escape(q)+rb"\\])*"+re.escape(q)+rb"(?:[ \t]+#.*)?[ \t]*"
                need(re.fullmatch(quoted,v) is not None)
            else:need(not v.rstrip(b" \t").endswith(b"\\"))
            need(pattern.match(physical) or b"PHARA_PRESENCE_DND_ENABLED" not in physical)
        return result
    def matches(raw):
        return [i for i,line in enumerate(lines(raw)) if pattern.match(line.rstrip(b"\n"))]
    for raw in later_raw:need(not matches(raw))
    raw_lines=lines(base_raw);found=matches(base_raw);need(len(found)<=1)
    if found:
        i=found[0];line=raw_lines[i]
        newline=b"\n" if line.endswith(b"\n") else b""
        need(line.rstrip(b"\n") in (b"PHARA_PRESENCE_DND_ENABLED=0",b"PHARA_PRESENCE_DND_ENABLED=1"))
        raw_lines[i]=b"PHARA_PRESENCE_DND_ENABLED=1"+newline
        return b"".join(raw_lines)
    return base_raw+(b"" if base_raw.endswith(b"\n") else b"\n")+b"PHARA_PRESENCE_DND_ENABLED=1\n"

def synthetic_env_files(root):
    dummy="synthetic-review-nonsecret"
    base={"POSTGRES_PASSWORD":dummy,"PHARA_AUTH_KEY":dummy,
          "PHARA_PRESENCE_ENABLED":"1","PHARA_IMAGE":"phara:synthetic-review",
          "PHARA_BASE_URL":"http://127.0.0.1:8080"}
    mes={k:dummy for k in ("PHARA_PLATFORM_DB_PASSWORD","PHARA_PLATFORM_SIGNING_KEY_ID",
       "PHARA_PLATFORM_SIGNING_SEED","PHARA_GATEWAY_KEY","PHARA_PLATFORM_SERVICE_KEY",
       "PHARA_IDENTITY_WEBHOOK_KEY_ID","PHARA_IDENTITY_WEBHOOK_KEY",
       "PHARA_MESSENGER_BOOTSTRAP_PASSWORD","PHARA_MESSENGER_DB_PASSWORD",
       "PHARA_PLATFORM_PUBLIC_KEY")}
    mes["PHARA_PLATFORM_SCOPE"]="97d831a2-65f7-41bb-949f-0cab4a9f56f7"
    voice={"PHARA_REGULAR_VOICE_HOST_LAN_IPV4":"192.0.2.10",
           "PHARA_REGULAR_VOICE_CONTROL_IP":"172.29.245.2",
           "PHARA_REGULAR_VOICE_MEDIA_IP":"172.29.245.10",
           "PHARA_REGULAR_VOICE_CONTROL_SUBNET":"172.29.245.0/29",
           "PHARA_REGULAR_VOICE_MEDIA_SUBNET":"172.29.245.8/29"}
    presence={k:"1" for k in PRESENCE_KEYS}
    presence.update(PHARA_PRESENCE_CONTROL_LISTEN_IP=IP,PHARA_PRESENCE_CONTROL_SUBNET=SUB,
                    PHARA_PRESENCE_CONTROL_GATEWAY="172.29.244.1",PHARA_PRESENCE_CONTROL_INCARNATION=INC)
    def write(name,values):
        path=root/name
        path.write_text("".join(f"{k}={v}\n" for k,v in values.items()),encoding="ascii")
        return str(path)
    return base,write("messenger.env",mes),write("voice.env",voice),write("presence.env",presence)

def render(base_path,root,flag,private,uninterpolated=False,discussions=False):
    base,mes,voice,presence=synthetic_env_files(root)
    if discussions:
        # Synthetic only: model the already reviewed M013 flag in its proper
        # private Messenger env, never in ordinary Workspace env.
        with open(mes,'a',encoding='ascii') as out:out.write('PHARA_MESSENGER_DISCUSSIONS_ENABLED=true\n')
    if flag is not None: base[FLAG]=flag
    env_file=root/"workspace.env"
    env_file.write_text("".join(f"{k}={v}\n" for k,v in base.items()),encoding="ascii")
    args=["docker","compose","--project-name","phara","--project-directory",str(ROOT),
          "--env-file",str(env_file),"--env-file",mes,"--env-file",voice]
    if private:args+=["--env-file",presence]
    args+=["--file",str(base_path),"--file",str(ROOT/"compose.messenger.yaml"),
           "--file",str(ROOT/"compose.voice-regular-direct.yaml"),"--profile","voice-regular-direct"]
    if private:args+=["--file",str(ROOT/"compose.presence-private.review.yaml")]
    # Preserve only CLI execution requirements, never ambient PHARA_* / PG*.
    allowed={"path","systemroot","windir","temp","tmp","userprofile","home","appdata","localappdata","lang"}
    env={k:v for k,v in os.environ.items() if k.lower() in allowed}
    out=subprocess.run(args+["config"]+(["--no-interpolate"] if uninterpolated else [])+["--format","json"],cwd=ROOT,env=env,
        stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=60)
    if out.returncode!=0: raise Refused("synthetic Compose rendering refused")
    return json.loads(out.stdout)

class TestDNDActivation(unittest.TestCase):
    def test_literal_workspace_env_plan_preserves_other_bytes(self):
        later=[b"OTHER=synthetic\n",b"VOICE=synthetic\n",b"PRESENCE=synthetic\n"]
        source=b"# placeholder\nPHARA_AUTH_KEY=synthetic\nPHARA_PRESENCE_DND_ENABLED=0\nKEEP=unchanged\n"
        self.assertEqual(plan_workspace_env_optin(source,later),source.replace(b"DND_ENABLED=0",b"DND_ENABLED=1"))
        self.assertEqual(plan_workspace_env_optin(b"KEEP=unchanged",later),b"KEEP=unchanged\nPHARA_PRESENCE_DND_ENABLED=1\n")
        active=plan_workspace_env_optin(source,later)
        self.assertEqual(plan_workspace_env_optin(active,later),active)
        for ambiguous in (b"export PHARA_PRESENCE_DND_ENABLED=0\n",b"PHARA_PRESENCE_DND_ENABLED : 0\n",
                          b"PHARA_PRESENCE_DND_ENABLED=0 #comment\n",b"PHARA_PRESENCE_DND_ENABLED=0\nPHARA_PRESENCE_DND_ENABLED=1\n"):
            with self.assertRaises(Refused):plan_workspace_env_optin(ambiguous,later)
        with self.assertRaises(Refused):plan_workspace_env_optin(source,later+[b"PHARA_PRESENCE_DND_ENABLED=0\n"])
        for invalid in (b"SECRET='synthetic\nPHARA_PRESENCE_DND_ENABLED=0\n'\n",
                        b"OTHER=${PHARA_PRESENCE_DND_ENABLED}\n",b"SECRET=continued\\\nPHARA_PRESENCE_DND_ENABLED=0\n"):
            with self.assertRaises(Refused):plan_workspace_env_optin(invalid,later)

    def test_exact_bridge_default_optin_managed_presence(self):
        successor=ROOT/"compose.yaml"
        raw=successor.read_text(encoding="utf-8")
        self.assertEqual(raw.count(LINE),1)
        bridge=raw.replace(LINE,"")
        self.assertEqual(hashlib.sha256(bridge.encode()).hexdigest(),BRIDGE_SHA)
        # Unique project-local fixture; exact temporary directory only.
        with tempfile.TemporaryDirectory(prefix=".dnd-render-",dir=ROOT/"deploy") as temp:
            root=Path(temp);old=root/"bridge.compose.yaml";old.write_text(bridge,encoding="utf-8",newline="\n")
            old_normal=render(old,root,"1",False)
            old_private=render(old,root,"1",True)
            default_normal=render(successor,root,None,False)
            default_private=render(successor,root,None,True)
            active_normal=render(successor,root,"1",False)
            active_private=render(successor,root,"1",True)
            for before,after,enabled in (
                (old_normal,default_normal,False),(old_private,default_private,False),
                (old_normal,active_normal,True),(old_private,active_private,True)):
                assert_activation_render(before,after,enabled)
            # Ordinary same-schema normalization and managed reapply both
            # preserve the same owner DND flag; old and new exact Presence
            # contract continues admitting only additive private topology.
            pairs=((old_normal,old_private),(default_normal,default_private),(active_normal,active_private))
            if os.name=="nt":
                # Windows Compose 2.31 interpolated JSON omits explicit false
                # bind options. Check exact same source with --no-interpolate,
                # but never normalize or claim the production Linux guard.
                raw_private=render(successor,root,"1",True,uninterpolated=True)
                def mounts(model):
                    return [m for side in ("app","messenger") for m in model["services"][side]["volumes"]
                            if m["target"].startswith("/run/secrets/phara_presence_")]
                raw_mounts=mounts(raw_private);self.assertEqual(len(raw_mounts),12)
                self.assertTrue(all(m["bind"].get("create_host_path") is False for m in raw_mounts))
                if all(m.get("bind")=={} for m in mounts(active_private)):
                    self.assertTrue(all(m.get("bind")=={} for _,b in pairs for m in mounts(b)))
                    print("Windows canonical renderer omits false bind option; unchanged raw protected mount and exact real activation delta verified. Live Linux guard remains required.")
                else:
                    for a,b in pairs:contract.guard(a,b,SUB,IP,INC,True)
            else:
                for a,b in pairs:contract.guard(a,b,SUB,IP,INC,True)
            for change in (
                lambda x: x["services"]["app"]["environment"].update(PHARA_WORKSPACE_ALERTS_ENABLED="1"),
                lambda x: x["services"]["messenger"]["environment"].update(PHARA_MESSENGER_MENTION_RUNTIME_ENABLED="1"),
                lambda x: x["services"]["app"]["environment"].update(PHARA_PRESENCE_ENABLED="0"),
                lambda x: x["services"]["messenger"]["environment"].update(PHARA_PRESENCE_DND_ENABLED="1"),
                lambda x: x["services"]["app"].update(image="foreign")):
                changed=copy.deepcopy(active_private);change(changed)
                with self.assertRaises(Refused):assert_activation_render(old_private,changed,True)

    def test_combined_successor_preserves_m013_during_dnd_flag_change(self):
        successor=ROOT/"compose.yaml";raw=successor.read_text(encoding="utf-8")
        self.assertEqual(raw.count(LINE),1)
        bridge=raw.replace(LINE,"");self.assertEqual(hashlib.sha256(bridge.encode()).hexdigest(),BRIDGE_SHA)
        with tempfile.TemporaryDirectory(prefix=".dnd-combined-render-",dir=ROOT/"deploy") as temp:
            root=Path(temp);old=root/"bridge.compose.yaml";old.write_text(bridge,encoding="utf-8",newline="\n")
            for private in (False,True):
                before=render(old,root,"1",private,discussions=True)
                after=render(successor,root,"1",private,discussions=True)
                assert_activation_render(before,after,True)
                for model in (before,after):
                    self.assertEqual(environment(model["services"]["messenger"])["PHARA_MESSENGER_DISCUSSIONS_ENABLED"],"true")
                    self.assertNotIn("PHARA_MESSENGER_DISCUSSIONS_ENABLED",environment(model["services"]["app"]))
                changed=copy.deepcopy(after);environment(changed["services"]["messenger"])["PHARA_MESSENGER_DISCUSSIONS_ENABLED"]="false"
                with self.assertRaises(Refused):assert_activation_render(before,changed,True)

if __name__=="__main__":unittest.main()