"""Source-only invariant for a reviewed additive private Presence Compose overlay.

Accepts in-memory rendered configurations, not arbitrary commands/paths. Never
prints config/credentials. Actual Docker identities, host routes, markers and
readiness under the original deployment lock remain a separate operator gate.
"""
import copy
import ipaddress
import uuid

NETWORK = "presence-control"
NAME = "phara_presence-control"
OWNER_FILES = ("direct-request","direct-response","direct-peer-spki","peer-ca.pem","app-cert.pem","app-key.pem")
MESSENGER_FILES = ("direct-request","direct-response","owner-spki","owner-ca.pem","direct-client-cert.pem","direct-client-key.pem")
OWNER_AUTH = ("PHARA_PLATFORM_SCOPE","PHARA_PLATFORM_SIGNING_KEY_ID","PHARA_PLATFORM_PUBLIC_KEY","PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_ID","PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY","PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_UNTIL")
class Refused(ValueError):
    pass

def need(ok):
    if not ok:
        raise Refused("private presence topology refused")

def put_back(expected, new, key, value):
    need(key in new and new[key] == value)
    if key in expected:
        # Existing auth or config must already agree, not silently override.
        need(expected[key] == value)
    else:
        del new[key]

def readonly_mount(side,name):
    f = "phara_presence_" + name
    return {"type":"bind","source":f"/etc/phara/presence-control/{side}/{f}",
            "target":f"/run/secrets/{f}","read_only":True,"bind":{"create_host_path":False}}

def indexed_mounts(service):
    raw=service.get("volumes",[])
    need(type(raw) is list)
    items={}
    for m in raw:
        need(type(m) is dict and type(m.get("target")) is str and m["target"] not in items)
        items[m["target"]]=m
    return items

def guard(before, after, subnet, address, incarnation, enabled):
    """Raise a fixed generic refusal; never include rendered values in errors."""
    try:
        _guard(before,after,subnet,address,incarnation,enabled)
    except (ValueError,TypeError,KeyError,AttributeError) as e:
        if isinstance(e,Refused):
            raise
        raise Refused("private presence topology refused") from None

def _guard(before, after, subnet, address, incarnation, enabled):
    need(type(enabled) is bool and type(before) is dict and type(after) is dict)
    net=ipaddress.IPv4Network(subnet,strict=True);ip=ipaddress.IPv4Address(address)
    private=(ipaddress.IPv4Network("10.0.0.0/8"),ipaddress.IPv4Network("172.16.0.0/12"),ipaddress.IPv4Network("192.168.0.0/16"))
    need(str(net)==subnet and str(ip)==address and net.prefixlen==29 and any(net.subnet_of(n) for n in private))
    need(ip in net and ip not in (net.network_address,net.network_address+1,net.broadcast_address))
    need(str(uuid.UUID(incarnation))==incarnation)
    a=copy.deepcopy(before);b=copy.deepcopy(after)
    need(a.get("name")==b.get("name")=="phara")
    need(NETWORK not in a["networks"] and len(b["networks"])==len(a["networks"])+1)
    n=b["networks"].pop(NETWORK)
    need(n=={"name":NAME,"driver":"bridge","internal":True,"enable_ipv6":False,"ipam":{"config":[{"subnet":subnet,"gateway":str(net.network_address+1)}]}})
    for old in a["networks"].values():
        for item in (old or {}).get("ipam",{}).get("config",[]):
            if item.get("subnet"):
                prior=ipaddress.ip_network(item["subnet"],strict=True)
                need(prior.version!=4 or not net.overlaps(prior))
    # All unrelated rendered services, settings, Caddy/PG/SFU ports and mounts
    # must compare byte-semantically identical after removing the added scope.
    need(set(a["services"])==set(b["services"]))
    auth=a["services"]["messenger"]["environment"]
    flag="1" if enabled else "0"
    for side,files,extra_network in (("app",OWNER_FILES,{"ipv4_address":address}),("messenger",MESSENGER_FILES,None)):
        x=a["services"][side];y=b["services"][side]
        need(NETWORK not in x["networks"] and NETWORK in y["networks"])
        v=y["networks"].pop(NETWORK)
        need(v==extra_network or side=="messenger" and v=={})
        # Compose renders an implicit default app network as null, but the
        # explicit additive overlay renders the same optionless attachment as {}.
        # Only normalize this exact representation; missing networks, aliases,
        # addresses and all other service/network properties still fail closed.
        if side=="app" and "default" in x["networks"] and "default" in y["networks"]:
            if x["networks"]["default"] is None and y["networks"]["default"]=={}:
                y["networks"]["default"]=None
        e=x["environment"];f=y["environment"]
        put_back(e,f,"PHARA_PRESENCE_CONTROL_INCARNATION",incarnation)
        if side=="app":
            for k in ("PHARA_PRESENCE_PRIVATE_ENABLED","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED","PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED"):
                put_back(e,f,k,flag)
            put_back(e,f,"PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED","0")
            put_back(e,f,"PHARA_PRESENCE_CONTROL_LISTEN_IP",address)
            put_back(e,f,"PHARA_PRESENCE_CONTROL_SUBNET",subnet)
            for k in OWNER_AUTH:
                put_back(e,f,k,auth[k])
        else:
            for k in ("PHARA_PRESENCE_DIRECT_ENABLED","PHARA_PRESENCE_MEMBERS_ENABLED"):
                put_back(e,f,k,flag)
            d=y["depends_on"]
            need("app" not in x["depends_on"] and d.pop("app") in ({"condition":"service_healthy"},{"condition":"service_healthy","required":True}))
        old_mounts=indexed_mounts(x);new_mounts=indexed_mounts(y)
        for file in files:
            m=readonly_mount("owner" if side=="app" else side,file)
            need(m["target"] not in old_mounts and new_mounts.pop(m["target"])==m)
        need(old_mounts==new_mounts)
        x["volumes"]=old_mounts;y["volumes"]=new_mounts
    need(a==b)
