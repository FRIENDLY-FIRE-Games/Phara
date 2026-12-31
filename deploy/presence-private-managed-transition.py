"""Typed same-schema Presence/Voice continuation review (no production entry point).

This is a fixed state/command contract for an adapter under original FD9.
Evidence objects must be derived by the actual future live verifier, never
supplied as user authorization. This module does not read files, write markers,
execute commands, activate flags, or infer readiness.
"""
import copy
import hashlib
import ipaddress
import json
import re
import uuid

SCHEMA={"workspace":72,"messenger":10}
NETWORK="phara_presence-control"
VOICE_NETWORK="phara_voice-regular-control"
VOICE_MOUNT=["bind","","/etc/phara/voice-regular-direct/runtime","/run/phara-voice-regular-direct/runtime",False]
SERVICES={"app","messenger","platform","postgres","messenger-postgres","caddy","livekit"}
DURABLE={"postgres","messenger-postgres","caddy","livekit"}
VOICE_ANCHORS={"app","platform","postgres","messenger-postgres","caddy"}
SOURCE_PINS={"compose.yaml","compose.messenger.yaml","compose.voice-regular-direct.yaml","compose.presence-private.review.yaml","deploy/presence-private-managed-contract.py","deploy/presence-private-managed-transition.py","deploy/voice-regular-managed-executor.py","deploy/release-schema-gate.py","deploy/vps.sh","deploy/messenger-vps.sh","deploy/voice-pilot-guard.sh","deploy/presence-private-managed-adapter.py"}
PRESENCE_PINS={"compose.presence-private.review.yaml","deploy/presence-private-managed-contract.py","deploy/presence-private-managed-transition.py","deploy/presence-private-managed-adapter.py"}
FILES={
 "app":("app-cert.pem","app-key.pem","peer-ca.pem","direct-peer-spki","direct-request","direct-response"),
 "messenger":("owner-ca.pem","owner-spki","direct-client-cert.pem","direct-client-key.pem","direct-request","direct-response"),
}
HEX=re.compile("[a-f0-9]{64}")
IMAGE=re.compile("sha256:[a-f0-9]{64}")
class Refused(ValueError): pass
def need(ok):
    if not ok: raise Refused("presence continuation refused")
def canonical(v):
    return json.dumps(v,sort_keys=True,separators=(",",":"),ensure_ascii=True).encode("ascii")
def unique(items):
    result={}
    for k,v in items:
        need(k not in result)
        result[k]=v
    return result
def strict(raw):
    need(type(raw) is bytes and 0<len(raw)<=65536)
    try:
        v=json.loads(raw,object_pairs_hook=unique)
        need(type(v) is dict and canonical(v)==raw)
        return v
    except (ValueError,TypeError,UnicodeError):
        raise Refused("presence continuation refused") from None
def digest(raw):return hashlib.sha256(raw).hexdigest()
def valid(v,pattern=HEX):return type(v) is str and pattern.fullmatch(v) is not None
def uuid_ok(v):
    try:return type(v) is str and str(uuid.UUID(v))==v and uuid.UUID(v).int!=0
    except (ValueError,TypeError,AttributeError):return False
def schema_ok(v):return type(v) is dict and v==SCHEMA and all(type(x) is int for x in v.values())
def pins(v):
    need(type(v) is dict and set(v)==SOURCE_PINS and all(valid(x) for x in v.values()))
def presence_mounts(service):
    side="owner" if service=="app" else service
    return sorted(["bind","",f"/etc/phara/presence-control/{side}/phara_presence_{f}",f"/run/secrets/phara_presence_{f}",False] for f in FILES[service])
def check_addr(sub,addr):
    try:
        n=ipaddress.IPv4Network(sub,strict=True);a=ipaddress.IPv4Address(addr)
        allowed=[ipaddress.IPv4Network(s) for s in ("10.0.0.0/8","172.16.0.0/12","192.168.0.0/16")]
        need(str(n)==sub and str(a)==addr and n.prefixlen==29 and any(n.subnet_of(p) for p in allowed) and a in n and a not in (n.network_address,n.network_address+1,n.broadcast_address))
    except (ValueError,TypeError):raise Refused("presence continuation refused") from None
def mount_check(v):
    need(type(v) is list and len(v)<=48 and all(type(m) is list and len(m)==5 and m[0] in ("bind","volume") and all(type(s) is str for s in m[:4]) and m[2].startswith("/") and m[3].startswith("/") and type(m[4]) is bool for m in v))
    need(v==sorted(v) and len({m[3] for m in v})==len(v))
def anchor_check(v):
    need(type(v) is dict and set(v)=={"id","image","mounts","networks","ports"} and valid(v["id"]) and valid(v["image"],IMAGE))
    mount_check(v["mounts"])
    n=v["networks"];need(type(n) is list and 0<len(n)<=8 and all(type(x) is str and re.fullmatch("[a-zA-Z0-9_.-]{1,128}",x) for x in n) and n==sorted(set(n)))
    need(type(v["ports"]) is dict)
    for k,bindings in v["ports"].items():
        need(re.fullmatch("[0-9]{1,5}/(?:tcp|udp)",k) and type(bindings) is list and 0<len(bindings)<=2)
        for b in bindings:need(type(b) is dict and set(b)=={"HostIp","HostPort"} and all(type(x) is str for x in b.values()) and re.fullmatch("[0-9]{1,5}",b["HostPort"]) and 0<int(b["HostPort"])<=65535)
def marker_check(r,active):
    need(type(r) is dict and set(r)=={"kind","version","release","image","schema","scope","incarnation","network","envSHA","sources","anchors","voiceSHA"})
    need(r["kind"]=="scoped-presence" and type(r["version"]) is int and r["version"]==1 and valid(r["release"]) and valid(r["image"],IMAGE) and schema_ok(r["schema"]) and uuid_ok(r["scope"]) and uuid_ok(r["incarnation"]) and valid(r["envSHA"]) and valid(r["voiceSHA"]))
    pins(r["sources"])
    a=r["anchors"];need(type(a) is dict and set(a)==SERVICES)
    for v in a.values():anchor_check(v)
    need(len({v["id"] for v in a.values()})==len(a))
    for k in ("app","messenger","platform"):need(a[k]["image"]==r["image"])
    for k in SERVICES-{"caddy","livekit"}:need(not a[k]["ports"])
    need(set(a["caddy"]["ports"])<={"80/tcp","443/tcp"} and set(a["livekit"]["ports"])=={"7881/tcp","7882/udp"})
    need(VOICE_NETWORK in a["messenger"]["networks"] and VOICE_MOUNT in a["messenger"]["mounts"])
    n=r["network"];need(type(n) is dict and set(n)=={"id","name","internal","driver","ipv6","subnet","appIP","members"})
    need(valid(n["id"]) and n["name"]==NETWORK and n["internal"] is True and n["driver"]=="bridge" and n["ipv6"] is False)
    check_addr(n["subnet"],n["appIP"])
    need(n["members"]==(sorted([a["app"]["id"],a["messenger"]["id"]]) if active else []))
    for service in SERVICES:
        related=[m for m in a[service]["mounts"] if m[3].startswith("/run/secrets/phara_presence_") or m[2].startswith("/etc/phara/presence-control/")]
        need((NETWORK in a[service]["networks"])==(active and service in FILES))
        need(related==(presence_mounts(service) if active and service in FILES else []))
def voice_check(r,raw):
    v=strict(raw)
    need(digest(raw)==r["voiceSHA"] and set(v)=={"release","image","schema","anchors","messenger","messengerMounts"} and v["release"]==r["release"] and v["image"]==r["image"] and schema_ok(v["schema"]) and valid(v["messenger"]) and v["messenger"] not in {r["anchors"][k]["id"] for k in VOICE_ANCHORS})
    need(set(v["anchors"])==VOICE_ANCHORS and all(v["anchors"][k]==r["anchors"][k] for k in VOICE_ANCHORS))
    mount_check(v["messengerMounts"])
    need(VOICE_MOUNT not in v["messengerMounts"] and sorted(v["messengerMounts"]+[VOICE_MOUNT])==r["anchors"]["messenger"]["mounts"])
def actual_check(record,raw_voice,evidence,active):
    """Validate shape and binding only; caller MUST derive evidence live."""
    marker_check(record,active);voice_check(record,raw_voice)
    need(type(evidence) is dict and set(evidence)=={"lock","catalog","normal","voice","presence","topology"} and all(evidence[k] is True for k in ("lock","catalog","normal","voice","topology")) and evidence["presence"] is active)
def enabled_env_receipt(record):
    """Fixed nonsecret file bytes, never arbitrary shell/Compose overrides."""
    check_addr(record["network"]["subnet"],record["network"]["appIP"])
    network=ipaddress.IPv4Network(record["network"]["subnet"],strict=True)
    env={
        "PHARA_PRESENCE_CONTROL_GATEWAY":str(network.network_address+1),
        "PHARA_PRESENCE_CONTROL_LISTEN_IP":record["network"]["appIP"],
        "PHARA_PRESENCE_CONTROL_SUBNET":record["network"]["subnet"],
        "PHARA_PRESENCE_CONTROL_INCARNATION":record["incarnation"],
        "PHARA_PRESENCE_PRIVATE_ENABLED":"1",
        "PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED":"1",
        "PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED":"1",
        "PHARA_PRESENCE_DIRECT_ENABLED":"1",
        "PHARA_PRESENCE_MEMBERS_ENABLED":"1",
    }
    return "".join(f"{k}={env[k]}\n" for k in sorted(env)).encode("ascii")
def check_env_receipt(record,raw):
    need(type(raw) is bytes and raw==enabled_env_receipt(record) and digest(raw)==record["envSHA"])
def active_marker(raw,raw_voice,observed,evidence,raw_env):
    v=strict(raw)
    need(v==observed)
    actual_check(v,raw_voice,evidence,True);check_env_receipt(v,raw_env)
    return copy.deepcopy(v)
def begin(raw,raw_voice,observed,evidence,raw_env,target):
    old=active_marker(raw,raw_voice,observed,evidence,raw_env)
    need(type(target) is dict and set(target)=={"release","image","schema","sources","artifactSHA","artifactVerified","stage"} and valid(target["release"]) and target["release"]!=old["release"] and valid(target["image"],IMAGE) and schema_ok(target["schema"]) and valid(target["artifactSHA"]) and target["artifactVerified"] is True and type(target["stage"]) is str and re.fullmatch(r"/opt/phara/\.release\.[A-Za-z0-9]+",target["stage"]))
    pins(target["sources"])
    # Do not silently change the approved Presence overlay/contract itself.
    need(all(target["sources"][k]==old["sources"][k] for k in PRESENCE_PINS))
    return {"kind":"presence-continuation","phase":"pre-stop-verified","old":old,"target":copy.deepcopy(target),"baseline":None,"targetText":None}
def stable(a,b,services):
    need(all(a["anchors"][k]==b["anchors"][k] for k in services))
def identity(a,b):
    need(all(a[k]==b[k] for k in ("scope","incarnation","envSHA","schema")) and all(a["network"][k]==b["network"][k] for k in ("id","name","internal","driver","ipv6","subnet","appIP")))
def topology_transform(a,b,from_active,to_active):
    identity(a,b)
    for k in ("app","messenger"):
        x=copy.deepcopy(a["anchors"][k]);y=copy.deepcopy(b["anchors"][k])
        for item,enabled in ((x,from_active),(y,to_active)):
            if enabled:
                for m in presence_mounts(k):item["mounts"].remove(m)
                item["networks"].remove(NETWORK)
            item.pop("id");item.pop("image")
        need(x==y)
def normalized(tx,observed,raw_voice,evidence):
    need(tx["phase"]=="pre-stop-verified")
    old=tx["old"];actual_check(observed,raw_voice,evidence,False)
    need(all(observed[k]==old[k] for k in ("release","image","sources")))
    stable(old,observed,DURABLE|{"platform"})
    topology_transform(old,observed,True,False)
    need(all(observed["anchors"][k]["id"]!=old["anchors"][k]["id"] for k in ("app","messenger")))
    return dict(tx,phase="old-baseline-verified",baseline=copy.deepcopy(observed))
def text_committed(tx,observed,raw_voice,evidence):
    need(tx["phase"]=="old-baseline-verified")
    old=tx["baseline"];target=tx["target"];actual_check(observed,raw_voice,evidence,False)
    need(all(observed[k]==target[k] for k in ("release","image","schema","sources")))
    stable(old,observed,DURABLE)
    topology_transform(old,observed,False,False)
    a=old["anchors"]["platform"];b=observed["anchors"]["platform"]
    need(all(a[k]==b[k] for k in ("mounts","networks","ports")))
    return dict(tx,phase="target-text-committed",targetText=copy.deepcopy(observed))
def reapplying(tx):
    need(tx["phase"]=="target-text-committed" and tx["targetText"] is not None)
    return dict(tx,phase="target-reapplying")
def committed(tx,observed,raw_voice,evidence):
    need(tx["phase"]=="target-reapplying")
    old=tx["targetText"];actual_check(observed,raw_voice,evidence,True)
    need(all(observed[k]==old[k] for k in ("release","image","schema","sources")))
    stable(old,observed,DURABLE|{"platform"})
    topology_transform(old,observed,False,True)
    need(all(observed["anchors"][k]["id"]!=old["anchors"][k]["id"] for k in ("app","messenger")))
    # Return exact new enabled record only after actual current evidence.
    return copy.deepcopy(observed)
def recovery_required(tx):
    need(tx["phase"] in ("pre-stop-verified","old-baseline-verified","target-text-committed","target-reapplying"))
    # Before target commit, never assume old eligible after any ambiguous
    # staged text write. Adapter must establish exact active source/ledger.
    # After commit, ONLY verified same-target disabled baseline is eligible.
    return dict(tx,phase="recovery-required")
def recovery_baseline(tx,observed,raw_voice,evidence):
    need(tx["phase"]=="recovery-required")
    baseline=tx["targetText"] or tx["baseline"]
    # No baseline means stop/recovery was ambiguous; no automatic recovery.
    need(baseline is not None)
    actual_check(observed,raw_voice,evidence,False)
    need(all(observed[k]==baseline[k] for k in ("release","image","schema","sources")))
    stable(baseline,observed,DURABLE|{"platform"})
    topology_transform(baseline,observed,False,False)
    # Sticky rollback remains. An explicit verified next operation is required.
    return copy.deepcopy(tx)
def _compose_recreate_plan(release,stage,presence):
    """Fixed reviewed argv only, never executed here. No SFU/PG/Platform/Caddy."""
    need(valid(release) and type(stage) is str and (stage=="/opt/phara" or re.fullmatch(r"/opt/phara/\.release\.[A-Za-z0-9]+",stage)) and type(presence) is bool)
    args=["/usr/bin/docker","compose","--project-name","phara","--project-directory","/opt/phara","--env-file","/opt/phara/.env","--env-file","/opt/phara/.messenger.env","--env-file","/opt/phara/.voice-regular-managed/regular-direct.env"]
    if presence:args+=["--env-file","/opt/phara/.presence-private-managed/presence.env"]
    args+=["--file",stage+"/compose.yaml","--file",stage+"/compose.messenger.yaml","--file",stage+"/compose.voice-regular-direct.yaml","--profile","voice-regular-direct"]
    if presence:args+=["--file",stage+"/compose.presence-private.review.yaml"]
    fixed=args+["up","-d","--wait","--wait-timeout","90","--no-deps","--force-recreate","--no-build","--pull","never"]
    return {"image":"phara:"+release,"commands":[fixed+["app"],fixed+["messenger"]]}

def normalization_plan(tx):
    need(tx["phase"]=="pre-stop-verified")
    return _compose_recreate_plan(tx["old"]["release"],"/opt/phara",False)
def target_reapply_plan(tx):
    need(tx["phase"]=="target-reapplying")
    return _compose_recreate_plan(tx["target"]["release"],"/opt/phara",True)
def recovery_plan(tx,observed_disabled,raw_voice,evidence):
    # This method only describes an already verified baseline retry, never
    # repairs ambiguous partial state on a caller's assertion.
    recovery_baseline(tx,observed_disabled,raw_voice,evidence)
    base=tx["targetText"] or tx["baseline"]
    return _compose_recreate_plan(base["release"],"/opt/phara",False)

def rollback_candidate_plan(tx,observed):
    """Same-target disabled baseline plan after a failed optional reapply.

    Candidate may be unhealthy, so no successful readiness is fabricated.
    Future adapter must independently verify immutable identity, labels,
    source+ledger, original lock, and exact old/new topology before calling.
    Missing/foreign containers or source ambiguity require operator recovery.
    """
    need(tx["phase"]=="recovery-required" and tx["targetText"] is not None)
    base=tx["targetText"]
    need(type(observed) is dict and set(observed)=={"release","image","schema","sources","scope","incarnation","networkID","envSHA","anchors","lock","catalog","identity"})
    need(all(observed[k] is True for k in ("lock","catalog","identity")))
    need(all(observed[k]==base[k] for k in ("release","image","schema","sources","scope","incarnation","envSHA")) and observed["networkID"]==base["network"]["id"])
    a=observed["anchors"];need(type(a) is dict and set(a)==SERVICES)
    for v in a.values():anchor_check(v)
    need(len({v["id"] for v in a.values()})==len(a))
    stable(base,observed,DURABLE|{"platform"})
    for k in ("app","messenger"):
        x=copy.deepcopy(a[k]);b=copy.deepcopy(base["anchors"][k])
        need(x["image"]==base["image"])
        allowed=copy.deepcopy(b)
        allowed["mounts"]=sorted(allowed["mounts"]+presence_mounts(k))
        allowed["networks"]=sorted(allowed["networks"]+[NETWORK])
        for item in (x,b,allowed):item.pop("id")
        need(x==b or x==allowed)
    return _compose_recreate_plan(base["release"],"/opt/phara",False)
