"""Pure source fixture plan checks; no Docker, sudo, credentials or runtime."""
import contextlib
import io
import importlib.util
import json
import pathlib
import tempfile
import types
import unittest
spec=importlib.util.spec_from_file_location("combined_fixture",pathlib.Path(__file__).with_name("presence-managed-combined-hosted-review.py"))
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)

class TestFixtureSource(unittest.TestCase):
    def test_exact_compose_profiles_and_real_pin_failure(self):
        with tempfile.TemporaryDirectory() as d:
            f=object.__new__(m.Fixture);f.work=pathlib.Path(d).resolve();f.prefix="phara-presence-source-test";f.nonce="fixture"
            f.networks={k:"synthetic-"+k for k in ("owner","messenger-data","messenger-control","voice","presence")}
            f.exact_image=lambda gen:"fixture:"+gen;f.data=f.work/"app-data"
            f.owner_env=lambda on:{"PHARA_PRESENCE_PRIVATE_ENABLED":str(int(on))}
            f.messenger_env=lambda on,voice:{"PHARA_PRESENCE_DIRECT_ENABLED":str(int(on)),"PHARA_VOICE_REGULAR_DIRECT_REQUESTED":"true" if voice else "false"}
            def doc(on,wrong=False,voice=True):
                return json.loads(f.compose_service("target2",on,wrong,voice).read_text())
            active=doc(True);text=doc(False,voice=False);fail=doc(True,True)
            self.assertEqual(set(active["services"]),{"app","messenger"})
            self.assertEqual(set(active["services"]["app"]["networks"]),{"owner","presence"})
            self.assertEqual(set(active["services"]["messenger"]["networks"]),{"messenger-control","messenger-data","voice","presence"})
            self.assertEqual(set(text["services"]["messenger"]["networks"]),{"messenger-control","messenger-data"})
            self.assertTrue(all(not s.get("ports") for s in active["services"].values()))
            self.assertEqual(len(active["services"]["app"]["volumes"]),7)
            self.assertEqual(len(active["services"]["messenger"]["volumes"]),7)
            original=active["services"]["messenger"]["volumes"]
            broken=fail["services"]["messenger"]["volumes"]
            changed=[(a,b) for a,b in zip(original,broken) if a!=b]
            self.assertEqual(len(changed),1)
            self.assertTrue(changed[0][1]["source"].endswith("/wrong-owner-spki") or changed[0][1]["source"].endswith("\\wrong-owner-spki"))
            self.assertEqual(changed[0][0]["target"],changed[0][1]["target"])
    def test_presence_network_has_explicit_exact_gateway_only(self):
        f=object.__new__(m.Fixture);f.prefix="source-test";f.label="test=synthetic";f.networks={};commands=[]
        f.docker=lambda *args:commands.append(args)
        f.view=lambda kind,name,field:field==".Internal"
        f.create_networks()
        self.assertEqual(len(commands),5)
        presence=next(cmd for cmd in commands if cmd[-1]==m.PRESENCE_NET)
        self.assertIn("--internal",presence)
        self.assertEqual(presence[presence.index("--subnet")+1],m.PRESENCE_SUB)
        self.assertEqual(presence[presence.index("--gateway")+1],"172.30.250.1")
        self.assertTrue(all("--gateway" not in cmd for cmd in commands if cmd!=presence))
    def test_exact_adapter_network_receipt_and_sanitized_refusal(self):
        f=object.__new__(m.Fixture);f.adapter=m.load("receipt_adapter","presence-private-managed-adapter.py")
        f.ids={"app":"a"*64,"messenger":"b"*64}
        raw={"id":"c"*64,"name":m.PRESENCE_NET,"internal":True,"driver":"bridge","ipv6":False,
             "ipam":[{"Subnet":m.PRESENCE_SUB,"Gateway":"172.30.250.1"}],
             "labels":{"com.docker.compose.project":"phara","com.docker.compose.network":"presence-control"},
             "members":{f.ids["app"]:{"IPv4Address":"172.30.250.2/29","IPv6Address":""},f.ids["messenger"]:{"IPv4Address":"172.30.250.3/29","IPv6Address":""}}}
        self.assertEqual(f.network_proof(raw,True)["members"],sorted(f.ids.values()))
        for field,value,category in (("ipam",[{"Subnet":m.PRESENCE_SUB}],"network-subnet"),("labels",{},"network-label"),("members",{},"network-members")):
            broken={**raw,field:value}
            out=io.StringIO()
            with contextlib.redirect_stdout(out):
                with self.assertRaisesRegex(m.Refused,"^adapter-"+category+"$"):f.network_proof(broken,True)
            if category=="network-subnet":self.assertEqual(out.getvalue(),"IPAM exact booleans: count=1 subnet=1 gateway=0\n")
            else:self.assertEqual(out.getvalue(),"")
        with self.assertRaisesRegex(m.Refused,"^adapter-network-members$"):f.network_proof(raw,False)
        self.assertEqual(f.network_proof({**raw,"members":{}},False)["members"],[])
        def invalid(*_):raise f.adapter.Refused("not-a-known-reason")
        f.adapter.network_receipt=invalid
        with self.assertRaisesRegex(m.Refused,"^adapter-exact-adapter-refused$"):f.network_proof(raw,True)
    def test_wrong_pin_receipt_requires_failed_stopped_exact_pin_projection(self):
        f=object.__new__(m.Fixture);f.work=pathlib.Path("fixture")
        state={".State.Running":False,".State.ExitCode":1,".Mounts":[{"Type":"bind","Source":str(f.work/"messenger-keys"/"wrong-owner-spki"),"Destination":"/run/secrets/phara_presence_owner-spki","RW":False}]}
        f.view=lambda kind,ident,field:state[field]
        result=types.SimpleNamespace(returncode=1)
        log=types.SimpleNamespace(returncode=0,stdout=b"",stderr=b"2000/01/01 00:00:00 presence projection unavailable\n")
        f.docker=lambda *a,**kw:log
        out=io.StringIO()
        with contextlib.redirect_stdout(out):f.wrong_pin_receipt("fixture",result)
        self.assertEqual(out.getvalue(),"wrong-pin exact booleans: compose-failed=1 stopped=1 exit-nonzero=1 pin-mount=1 projection-refused=1\n")
        for field,badvalue in ((".State.Running",True),(".State.ExitCode",0),(".Mounts",[])):
            old=state[field];state[field]=badvalue
            with contextlib.redirect_stdout(io.StringIO()),self.assertRaisesRegex(m.Refused,"^wrong-pin-rejection$"):f.wrong_pin_receipt("fixture",result)
            state[field]=old
        with contextlib.redirect_stdout(io.StringIO()),self.assertRaisesRegex(m.Refused,"^wrong-pin-rejection$"):f.wrong_pin_receipt("fixture",types.SimpleNamespace(returncode=0))
        log.stderr=b"some unrelated startup error\n"
        with contextlib.redirect_stdout(io.StringIO()),self.assertRaisesRegex(m.Refused,"^wrong-pin-rejection$"):f.wrong_pin_receipt("fixture",result)
    def test_compiled_guard_not_ordinary_approval(self):
        root=pathlib.Path(__file__).resolve().parents[2]
        default=(root/"internal/platform/presence_managed_fixture_default.go").read_text()
        tagged=(root/"internal/platform/presence_managed_fixture_tagged.go").read_text()
        self.assertIn("return false",default);self.assertIn("//go:build phara_presence_managed_fixture",tagged)
        self.assertIn("/proc/net/route",tagged);self.assertIn("phara-fixture.invalid",tagged)
        self.assertIn("const ordinaryPresencePrivateListenerApproved = false",(root/"cmd/phara/presence_private_startup.go").read_text())
        self.assertIn("const ordinaryPresenceDirectStartupApproved = false",(root/"cmd/phara-messenger/presence_direct_startup.go").read_text())
        self.assertIn("APPROVED=False",(root/"deploy/presence-private-managed-adapter.py").read_text())
    def test_source_has_actual_failed_target_and_no_old_recovery(self):
        src=pathlib.Path(m.__file__).read_text()
        self.assertIn('("target1","target2",True)',src)
        self.assertIn("same-target-disabled-recovered-sticky",src)
        self.assertIn("actual current authenticated Voice and scoped Presence capability state",src)
        self.assertIn('self.messenger(target,True,wrong=fail)',src)
        self.assertIn('self.app(target,False);self.messenger(target,False)',src)
        self.assertIn('"--no-deps","--force-recreate","--no-build","--pull","never"',src)
if __name__=="__main__":unittest.main()
