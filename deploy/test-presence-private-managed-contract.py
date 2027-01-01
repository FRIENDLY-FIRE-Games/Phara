"""Pure source-only tests; no Docker, files containing secrets, or networking."""
import copy
import importlib.util
import pathlib
import unittest

spec=importlib.util.spec_from_file_location("contract",pathlib.Path(__file__).with_name("presence-private-managed-contract.py"))
c=importlib.util.module_from_spec(spec);spec.loader.exec_module(c)
SUB="172.29.244.0/29";IP="172.29.244.2";INC="755063a4-4f4f-4efb-9253-b642851683d6"

def pair(enabled):
    # Synthetic placeholders only, not service keys or actual site identity.
    auth={k:"synthetic" for k in c.OWNER_AUTH}
    auth["PHARA_PLATFORM_SCOPE"]=INC
    old={"name":"phara","networks":{"default":{"name":"phara_default"},"messenger-control":{"internal":True},"messenger-data":{"internal":True},"voice-regular-control":{"internal":True}},
        "services":{
            "app":{"networks":{"default":None},"environment":{"PHARA_PRESENCE_ENABLED":"1"},"volumes":[{"type":"volume","target":"/var/lib/phara","source":"app-data"}]},
            "messenger":{"networks":{"messenger-control":None,"messenger-data":None,"voice-regular-control":None},"environment":auth|{"PHARA_VOICE_REGULAR_DIRECT_REQUESTED":"true"},"volumes":[{"type":"volume","target":"/run/phara-messenger-space","source":"attachment-space"}],"depends_on":{"messenger-migrate":{"condition":"service_completed_successfully","required":True}}},
            "caddy":{"ports":[{"target":443,"published":"443"}]},"livekit":{"ports":[{"target":7881,"published":"7881"}]},"postgres":{"volumes":[{"type":"volume","target":"/var/lib/postgresql/data","source":"postgres-data"}]}}}
    new=copy.deepcopy(old)
    new["networks"][c.NETWORK]={"name":c.NAME,"driver":"bridge","internal":True,"enable_ipv6":False,"ipam":{"config":[{"subnet":SUB,"gateway":"172.29.244.1"}]}}
    for side,files in (("app",c.OWNER_FILES),("messenger",c.MESSENGER_FILES)):
        s=new["services"][side];s["networks"][c.NETWORK]={"ipv4_address":IP} if side=="app" else None
        e=s["environment"];e["PHARA_PRESENCE_CONTROL_INCARNATION"]=INC
        if side=="app":
            e.update(auth);e.update({"PHARA_PRESENCE_CONTROL_LISTEN_IP":IP,"PHARA_PRESENCE_CONTROL_SUBNET":SUB,"PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED":"0"})
            flags=("PHARA_PRESENCE_PRIVATE_ENABLED","PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED","PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED")
        else:
            s["depends_on"]["app"]={"condition":"service_healthy","required":True}
            flags=("PHARA_PRESENCE_DIRECT_ENABLED","PHARA_PRESENCE_MEMBERS_ENABLED")
        for k in flags:e[k]="1" if enabled else "0"
        s["volumes"]+=[c.readonly_mount("owner" if side=="app" else side,f) for f in files]
    return old,new

class TestContract(unittest.TestCase):
    def test_exact_disabled_and_enabled_shapes(self):
        for on in (False,True):
            a,b=pair(on);c.guard(a,b,SUB,IP,INC,on)
    def test_no_extra_port_service_mount_audience_or_voice_drift(self):
        def deny(f):
            a,b=pair(True);f(b)
            with self.assertRaises(c.Refused):c.guard(a,b,SUB,IP,INC,True)
        for f in (
            lambda b:b["services"]["caddy"].update(networks={c.NETWORK:None}),
            lambda b:b["services"]["messenger"]["networks"].pop("voice-regular-control"),
            lambda b:b["services"]["app"].update(ports=[{"target":8443,"published":"8443"}]),
            lambda b:b["services"]["messenger"]["volumes"][-1].update(read_only=False),
            lambda b:b["services"]["app"]["environment"].update(PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED="1"),
            lambda b:b["services"]["app"]["environment"].update(PHARA_PLATFORM_PUBLIC_KEY="different"),
            lambda b:b["networks"][c.NETWORK].update(internal=False),
            lambda b:b["networks"][c.NETWORK]["ipam"]["config"][0].pop("gateway"),
            lambda b:b["networks"][c.NETWORK]["ipam"]["config"][0].update(gateway="172.29.244.3"),
            lambda b:b["services"]["postgres"]["volumes"][0].update(source="foreign"),
            lambda b:b["services"]["messenger"]["environment"].update(PHARA_PRESENCE_MEMBERS_ENABLED="0"),
        ):deny(f)
    def test_implicit_default_app_attachment_rendering(self):
        for on in (False,True):
            a,b=pair(on)
            b["services"]["app"]["networks"]["default"]={}
            c.guard(a,b,SUB,IP,INC,on)
            self.assertEqual(b["services"]["app"]["networks"]["default"],{})
        for change in (None,{"aliases":["new-alias"]},{"ipv4_address":"172.20.0.99"}):
            a,b=pair(True)
            if change is None:del b["services"]["app"]["networks"]["default"]
            else:b["services"]["app"]["networks"]["default"]=change
            with self.assertRaises(c.Refused):c.guard(a,b,SUB,IP,INC,True)
        a,b=pair(True)
        b["services"]["messenger"]["networks"]["messenger-control"]={}
        with self.assertRaises(c.Refused):c.guard(a,b,SUB,IP,INC,True)
    def test_bad_address_and_explicit_overlap(self):
        a,b=pair(True)
        for ip in ("0.0.0.0","172.29.244.1","172.29.244.7","172.29.245.2"):
            with self.assertRaises(c.Refused):c.guard(a,b,SUB,ip,INC,True)
        a["networks"]["default"]["ipam"]={"config":[{"subnet":"172.29.244.0/24"}]}
        b["networks"]["default"]=a["networks"]["default"]
        with self.assertRaises(c.Refused):c.guard(a,b,SUB,IP,INC,True)
if __name__=="__main__":unittest.main()
