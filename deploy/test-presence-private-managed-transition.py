"""Pure evidence/command/state fixture. No production adapter or Docker calls."""
import copy
import importlib.util
import pathlib
import unittest
spec=importlib.util.spec_from_file_location("presence_transition",pathlib.Path(__file__).with_name("presence-private-managed-transition.py"))
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)

def h(n):return f"{n:064x}"
def image(n):return "sha256:"+h(n)
def evidence(active):
    return {"lock":True,"catalog":True,"normal":True,"voice":True,"presence":active,"topology":True}
def record(active=True):
    services={}
    for i,k in enumerate(sorted(m.SERVICES),1):
        services[k]={"id":h(i),"image":image(100 if k in ("app","messenger","platform") else 100+i),"mounts":[],"networks":["phara_default"],"ports":{}}
    services["messenger"]["networks"]=sorted(["phara_messenger-control","phara_messenger-data",m.VOICE_NETWORK])
    services["messenger"]["mounts"]=[m.VOICE_MOUNT]
    services["postgres"]["mounts"]=[["volume","phara_workspace-postgres-data-v2","/var/lib/docker/volumes/phara_workspace-postgres-data-v2/_data","/var/lib/postgresql/data",True]]
    services["caddy"]["ports"]={"443/tcp":[{"HostIp":"192.0.2.1","HostPort":"443"}]}
    services["livekit"]["ports"]={"7881/tcp":[{"HostIp":"192.0.2.1","HostPort":"7881"}],"7882/udp":[{"HostIp":"192.0.2.1","HostPort":"7882"}]}
    if active:
        for k in m.FILES:
            services[k]["networks"]=sorted(services[k]["networks"]+[m.NETWORK])
            services[k]["mounts"]=sorted(services[k]["mounts"]+m.presence_mounts(k))
    r={"kind":"scoped-presence","version":1,"release":h(200),"image":image(100),"schema":dict(m.SCHEMA),"scope":"181090e7-9e90-42de-9a52-ae064830139a","incarnation":"755063a4-4f4f-4efb-9253-b642851683d6",
       "network":{"id":h(300),"name":m.NETWORK,"internal":True,"driver":"bridge","ipv6":False,"subnet":"172.29.244.0/29","appIP":"172.29.244.2","members":sorted(services[k]["id"] for k in m.FILES) if active else []},
       "envSHA":h(400),"sources":{k:h(500+i) for i,k in enumerate(sorted(m.SOURCE_PINS))},"anchors":services,"voiceSHA":h(600)}
    r["envSHA"]=m.digest(m.enabled_env_receipt(r))
    return r
def voice(r):
    a=r["anchors"];v={"release":r["release"],"image":r["image"],"schema":r["schema"],"anchors":{k:a[k] for k in m.VOICE_ANCHORS},"messenger":h(700),"messengerMounts":[x for x in a["messenger"]["mounts"] if x!=m.VOICE_MOUNT]}
    raw=m.canonical(v);r["voiceSHA"]=m.digest(raw);return raw
def target(old):
    src=dict(old["sources"]);src["deploy/vps.sh"]=h(801)
    return {"release":h(800),"image":image(900),"schema":dict(m.SCHEMA),"sources":src,"artifactSHA":h(910),"artifactVerified":True,"stage":"/opt/phara/.release.fixture"}
def transform(old,active,recreated,target=None):
    r=copy.deepcopy(old)
    for k in m.FILES:
        a=r["anchors"][k];a["mounts"]=[x for x in a["mounts"] if x not in m.presence_mounts(k)]
        a["networks"]=[n for n in a["networks"] if n!=m.NETWORK]
        if active:
            a["mounts"]=sorted(a["mounts"]+m.presence_mounts(k));a["networks"]=sorted(a["networks"]+[m.NETWORK])
        a["id"]=h(recreated+(1 if k=="app" else 2))
    r["network"]["members"]=sorted(r["anchors"][k]["id"] for k in m.FILES) if active else []
    if target:
        for k in ("release","image","schema","sources"):r[k]=copy.deepcopy(target[k])
        for k in ("app","messenger","platform"):r["anchors"][k]["image"]=r["image"]
        r["anchors"]["platform"]["id"]=h(recreated+3)
    return r
def start():
    old=record();v=voice(old);t=target(old)
    return m.begin(m.canonical(old),v,old,evidence(True),m.enabled_env_receipt(old),t),old,t
def normal():
    tx,old,t=start();b=transform(old,False,1000);v=voice(b)
    return m.normalized(tx,b,v,evidence(False)),b,t
def text():
    tx,b,t=normal();new=transform(b,False,1100,t);v=voice(new)
    return m.text_committed(tx,new,v,evidence(False)),new,t

class TestTransition(unittest.TestCase):
    def test_exact_staged_multi_overlay_sequence(self):
        tx,old,t=start()
        plan=m.normalization_plan(tx);self.assertEqual(plan["image"],"phara:"+old["release"])
        self.assertTrue(all("/opt/phara/compose.presence-private.review.yaml" not in p and "/opt/phara/compose.voice-regular-direct.yaml" in p for p in plan["commands"]))
        tx,b,t=normal();self.assertEqual(tx["phase"],"old-baseline-verified")
        tx,new,t=text();tx=m.reapplying(tx);plan=m.target_reapply_plan(tx)
        self.assertEqual([x[-1] for x in plan["commands"]],["app","messenger"])
        self.assertEqual(plan["image"],"phara:"+t["release"])
        for x in plan["commands"]:
            self.assertIn("/opt/phara/compose.voice-regular-direct.yaml",x);self.assertIn("/opt/phara/compose.presence-private.review.yaml",x)
            self.assertIn("--no-deps",x);self.assertIn("never",x)
        final=transform(new,True,1200);v=voice(final)
        self.assertEqual(m.committed(tx,final,v,evidence(True)),final)
    def test_canonical_gateway_derived_and_tamper_refused(self):
        r=record();raw=m.enabled_env_receipt(r)
        self.assertIn(b"PHARA_PRESENCE_CONTROL_GATEWAY=172.29.244.1\n",raw)
        m.check_env_receipt(r,raw)
        wrong=raw.replace(b"PHARA_PRESENCE_CONTROL_GATEWAY=172.29.244.1\n",b"PHARA_PRESENCE_CONTROL_GATEWAY=172.29.244.3\n")
        r["envSHA"]=m.digest(wrong)
        with self.assertRaises(m.Refused):m.check_env_receipt(r,wrong)
    def test_no_unsafe_marker_or_target(self):
        old=record();v=voice(old);t=target(old);raw=m.canonical(old);env=m.enabled_env_receipt(old)
        for modify in (
            lambda x:x.update(schema={"workspace":72,"messenger":11}),
            lambda x:x.update(schema={"workspace":73,"messenger":13}),
            lambda x:x.update(schema={"workspace":74,"messenger":12}),
            lambda x:x.update(schema={"workspace":75,"messenger":13}),
            lambda x:x.update(schema={"workspace":74.0,"messenger":13}),
            lambda x:x.update(schema={"workspace":74,"messenger":True}),
            lambda x:x.update(schema={"workspace":72,"messenger":10}),
            lambda x:x.update(schema={"workspace":72,"messenger":12}),
            lambda x:x.update(schema={"workspace":73,"messenger":11}),
            lambda x:x.update(schema={"workspace":72.0,"messenger":11}),
            lambda x:x.update(artifactVerified=False),
            lambda x:x.update(stage="/etc"),
            lambda x:x["sources"].update({"compose.presence-private.review.yaml":h(9999)}),
        ):
            b=copy.deepcopy(t);modify(b)
            with self.assertRaises(m.Refused):m.begin(raw,v,old,evidence(True),env,b)
        with self.assertRaises(m.Refused):m.begin(raw,v,old,evidence(True),env+b"PHARA_IMAGE=foreign\n",t)
        e=evidence(True);e["presence"]=False
        with self.assertRaises(m.Refused):m.begin(raw,v,old,e,env,t)
        with self.assertRaises(m.Refused):m.begin(raw+b"\n",v,old,evidence(True),env,t)
        with self.assertRaises(m.Refused):m.begin(raw,v+b"\n",old,evidence(True),env,t)
    def test_no_durable_drift_foreign_network_or_mount(self):
        tx,old,t=start()
        for modify in (
            lambda r:r["anchors"]["postgres"].update(id=h(9999)),
            lambda r:r["anchors"]["livekit"]["ports"].update({"7882/udp":[{"HostIp":"192.0.2.1","HostPort":"9999"}]}),
            lambda r:r["anchors"]["messenger"]["networks"].append("foreign"),
            lambda r:r["anchors"]["caddy"]["networks"].append(m.NETWORK),
            lambda r:r["anchors"]["app"]["mounts"].append(["bind","","/etc/phara/presence-control/owner/phara_presence_app-key.pem","/run/foreign",False]),
        ):
            b=transform(old,False,1000);modify(b);v=voice(b)
            with self.assertRaises(m.Refused):m.normalized(tx,b,v,evidence(False))
    def test_sticky_rollback_never_old_after_commit(self):
        tx,new,t=text();tx=m.reapplying(tx);r=m.recovery_required(tx)
        v=voice(new)
        self.assertEqual(m.recovery_baseline(r,new,v,evidence(False))["phase"],"recovery-required")
        self.assertEqual(m.recovery_plan(r,new,v,evidence(False))["image"],"phara:"+t["release"])
        _,old,_=normal();v=voice(old)
        with self.assertRaises(m.Refused):m.recovery_baseline(r,old,v,evidence(False))
        pre,old,_=start();pre=m.recovery_required(pre)
        with self.assertRaises(m.Refused):m.recovery_baseline(pre,old,voice(old),evidence(True))
    def test_failed_candidate_same_target_partial_rollback_plan(self):
        tx,new,t=text();tx=m.recovery_required(m.reapplying(tx))
        partial=transform(new,True,1200)
        # Example app reapply succeeded, Messenger remains baseline/failed.
        partial["anchors"]["messenger"]=copy.deepcopy(new["anchors"]["messenger"])
        obs={k:copy.deepcopy(partial[k]) for k in ("release","image","schema","sources","scope","incarnation","envSHA","anchors")}
        obs.update(networkID=new["network"]["id"],lock=True,catalog=True,identity=True)
        p=m.rollback_candidate_plan(tx,obs)
        self.assertEqual(p["image"],"phara:"+t["release"])
        self.assertEqual([x[-1] for x in p["commands"]],["app","messenger"])
        self.assertTrue(all("/opt/phara/compose.presence-private.review.yaml" not in x for x in p["commands"]))
        for modify in (
            lambda v:v.update(release=h(200)),
            lambda v:v.update(identity=False),
            lambda v:v["anchors"]["postgres"].update(id=h(9999)),
            lambda v:v["anchors"]["messenger"]["networks"].append("foreign"),
            lambda v:v["sources"].update({"deploy/vps.sh":h(9999)}),
        ):
            b=copy.deepcopy(obs);modify(b)
            with self.assertRaises(m.Refused):m.rollback_candidate_plan(tx,b)
    def test_failed_current_presence_after_reapply_stays_uncommitted(self):
        tx,new,_=text();tx=m.reapplying(tx);final=transform(new,True,1200);v=voice(final);e=evidence(True);e["presence"]=False
        with self.assertRaises(m.Refused):m.committed(tx,final,v,e)
        self.assertEqual(m.recovery_required(tx)["phase"],"recovery-required")

class TestFirstActivation(unittest.TestCase):
    now=1000000
    nonce="e0f05ccb-e420-4a81-91b5-f765397b1158"
    def baseline(self):
        b=record(False);v=voice(b);t=target(b)
        for k in ("release","image","schema","sources"):t[k]=copy.deepcopy(b[k])
        return b,v,t,m.enabled_env_receipt(b)
    def idle(self,b):
        return {"scope":b["scope"],"incarnation":b["incarnation"],"release":b["release"],"messenger":b["anchors"]["messenger"]["id"],"sfu":b["anchors"]["livekit"]["id"],"nonce":self.nonce,"admissionClosed":True,"controllerKnown":True,"sfuKnown":True,"sessions":0,"pending":0,"revocations":0,"participants":0,"observedAt":self.now,"expiresAt":self.now+1000,"proofSHA":h(903)}
    def approval(self,b,t):
        return {"kind":"presence-first-interruption-v1","nonce":self.nonce,"release":b["release"],"image":b["image"],"artifactSHA":t["artifactSHA"],"baselineSHA":m.digest(m.canonical(b)),"acknowledgement":"active-calls-may-disconnect","issuedAt":self.now-500,"expiresAt":self.now+1000}
    def test_idle_unknown_and_active_never_pass(self):
        b,v,t,env=self.baseline();idle=self.idle(b)
        tx=m.first_begin(b,v,evidence(False),env,t,[],self.nonce,idle,self.now)
        for key in ("sessions","pending","revocations","participants"):
            bad=dict(idle,**{key:1})
            with self.assertRaises(m.Refused):m.first_begin(b,v,evidence(False),env,t,[],self.nonce,bad,self.now)
        for key in ("admissionClosed","controllerKnown","sfuKnown"):
            bad=dict(idle,**{key:False})
            with self.assertRaises(m.Refused):m.first_applying(tx,b,v,evidence(False),env,bad,self.now)
        for key in ("messenger","sfu","proofSHA","nonce","incarnation"):
            bad=dict(idle,**{key:h(999)})
            with self.assertRaises(m.Refused):m.first_applying(tx,b,v,evidence(False),env,bad,self.now)
        with self.assertRaises(m.Refused):m.first_applying(tx,b,v,evidence(False),env,idle,self.now+1000)
        a,plan=m.first_applying(tx,b,v,evidence(False),env,idle,self.now+1)
        self.assertEqual(a["authority"]["kind"],"idle-closure");self.assertEqual([x[-1] for x in plan["commands"]],["app","messenger"])
    def test_explicit_interruption_same_target_and_recovery(self):
        b,v,t,env=self.baseline();approval=m.canonical(self.approval(b,t))
        tx=m.first_begin_interruption(b,v,evidence(False),env,t,[],approval,self.now)
        self.assertEqual(tx["authority"]["kind"],"acknowledged-interruption")
        a,plan=m.first_applying_interruption(tx,b,v,evidence(False),env,approval,self.now+1)
        self.assertEqual(plan["image"],"phara:"+b["release"])
        self.assertEqual([x[-1] for x in plan["commands"]],["app","messenger"])
        for cmd in plan["commands"]:self.assertIn("--no-deps",cmd);self.assertIn("never",cmd)
        final=transform(b,True,1200);newvoice=voice(final)
        self.assertEqual(m.first_committed(a,final,newvoice,evidence(True)),final)
        with self.assertRaises(m.Refused):m.first_committed(a,final,newvoice,evidence(False))
        for k in ("postgres","platform","caddy","livekit","messenger-postgres"):
            bad=copy.deepcopy(final);bad["anchors"][k]["id"]=h(9999);badvoice=voice(bad)
            with self.assertRaises(m.Refused):m.first_committed(a,bad,badvoice,evidence(True))
        failed=m.first_failure(a);partial=transform(b,True,1300);partial["anchors"]["messenger"]=copy.deepcopy(b["anchors"]["messenger"])
        obs={k:copy.deepcopy(partial[k]) for k in ("release","image","schema","sources","scope","incarnation","envSHA","anchors")}
        obs.update(networkID=b["network"]["id"],lock=True,catalog=True,identity=True)
        rollback=m.first_candidate_recovery_plan(failed,obs)
        self.assertEqual(rollback["image"],"phara:"+b["release"])
        self.assertTrue(all("/opt/phara/compose.presence-private.review.yaml" not in x for x in rollback["commands"]))
        broken=copy.deepcopy(obs);broken["anchors"].pop("postgres")
        with self.assertRaises(m.Refused):m.first_candidate_recovery_plan(failed,broken)
        broken=copy.deepcopy(obs);broken["release"]=h(9999)
        with self.assertRaises(m.Refused):m.first_candidate_recovery_plan(failed,broken)
        recovered=transform(b,False,1400);rv=voice(recovered)
        self.assertEqual(m.first_recovered(failed,recovered,rv,evidence(False)),failed)
    def test_no_missing_or_changed_approval_or_baseline(self):
        b,v,t,env=self.baseline();p=self.approval(b,t);raw=m.canonical(p)
        for key in ("release","image","artifactSHA","baselineSHA","acknowledgement","nonce"):
            bad=dict(p,**{key:"invalid"})
            with self.assertRaises(m.Refused):m.first_begin_interruption(b,v,evidence(False),env,t,[],m.canonical(bad),self.now)
        for bad in (b"",raw+b"\n",m.canonical(dict(p,expiresAt=self.now)),m.canonical(dict(p,issuedAt=self.now+1)),m.canonical(dict(p,expiresAt=self.now+300001))):
            with self.assertRaises(m.Refused):m.first_begin_interruption(b,v,evidence(False),env,t,[],bad,self.now)
        for markers in (["enabled"],["transition"],["rollback"]):
            with self.assertRaises(m.Refused):m.first_begin_interruption(b,v,evidence(False),env,t,markers,raw,self.now)
        for change in (dict(t,release=h(999)),dict(t,artifactVerified=False),dict(t,stage="/tmp/foreign")):
            with self.assertRaises(m.Refused):m.first_begin_interruption(b,v,evidence(False),env,change,[],raw,self.now)
        tx=m.first_begin_interruption(b,v,evidence(False),env,t,[],raw,self.now)
        altered=dict(p,nonce="e0f05ccb-e420-4a81-91b5-f765397b1159")
        with self.assertRaises(m.Refused):m.first_applying_interruption(tx,b,v,evidence(False),env,m.canonical(altered),self.now)
        with self.assertRaises(m.Refused):m.first_applying(tx,b,v,evidence(False),env,self.idle(b),self.now)
        changed=copy.deepcopy(b);changed["anchors"]["app"]["id"]=h(8888);cv=voice(changed)
        with self.assertRaises(m.Refused):m.first_applying_interruption(tx,changed,cv,evidence(False),env,raw,self.now)
        with self.assertRaises(m.Refused):m.first_applying_interruption(tx,b,v,evidence(False),env,raw,self.now+1000)
if __name__=="__main__":unittest.main()
