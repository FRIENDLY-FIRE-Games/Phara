"""Narrow pure parser tests, plus actual hosted Docker fixture entry point."""
import copy
import importlib.util
import pathlib
import unittest
spec=importlib.util.spec_from_file_location("presence_adapter",pathlib.Path(__file__).with_name("presence-private-managed-adapter.py"))
a=importlib.util.module_from_spec(spec);spec.loader.exec_module(a)
APP="a"*64;MES="b"*64
NET={"id":"c"*64,"name":"phara_presence-control","internal":True,"driver":"bridge","ipv6":False,"ipam":[{"Subnet":"172.30.250.0/29","Gateway":"172.30.250.1"}],"labels":{"com.docker.compose.project":"phara","com.docker.compose.network":"presence-control"},"members":{APP:{"IPv4Address":"172.30.250.2/29","IPv6Address":""},MES:{"IPv4Address":"172.30.250.3/29","IPv6Address":""}}}
class TestAdapter(unittest.TestCase):
    def test_exact_filtered_env(self):
        raw=b"PHARA_PRESENCE_MEMBERS_ENABLED=1\nPHARA_PRESENCE_CONTROL_LISTEN_IP=172.30.250.2\n\n"
        self.assertEqual(a.filtered_env(raw)["PHARA_PRESENCE_MEMBERS_ENABLED"],"1")
        for b in (raw+b"\n",raw+b"PHARA_PRESENCE_MEMBERS_ENABLED=0\n",raw+b"PGPASSWORD=x\n",b"PHARA_PRESENCE_MEMBERS_ENABLED=$(x)\n"):
            with self.assertRaises(a.Refused):a.filtered_env(b)
    def test_exact_active_partial_disabled_network(self):
        self.assertEqual(a.network_receipt(NET,APP,MES,True,"172.30.250.0/29","172.30.250.2")["members"],[APP,MES])
        v=copy.deepcopy(NET);v["members"].pop(MES)
        self.assertEqual(a.network_receipt(v,APP,MES,None,"172.30.250.0/29","172.30.250.2")["members"],[APP])
        with self.assertRaises(a.Refused):a.network_receipt(v,APP,MES,True,"172.30.250.0/29","172.30.250.2")
        v["members"]={};self.assertEqual(a.network_receipt(v,APP,MES,False,"172.30.250.0/29","172.30.250.2")["members"],[])
    def test_foreign_network_members_labels_address(self):
        for f in (lambda r:r.update(internal=False),lambda r:r["labels"].update({"com.docker.compose.project":"other"}),lambda r:r["members"].update({"d"*64:{"IPv4Address":"172.30.250.4/29"}}),lambda r:r["members"][APP].update(IPv4Address="172.30.250.4/29")):
            v=copy.deepcopy(NET);f(v)
            with self.assertRaises(a.Refused):a.network_receipt(v,APP,MES,True,"172.30.250.0/29","172.30.250.2")
    def test_channel_info_uses_same_managed_private_config_in_render_and_recreate(self):
        path=pathlib.Path(__file__).with_name('presence-private-managed-adapter.py')
        text=path.read_text();line='env["PHARA_MESSENGER_CHANNEL_INFO_ENABLED"]=self.v.channel_info_setting()'
        self.assertEqual(text.count(line),2)
        for start,end in (("def render(","def render_guard("),("def run_plan(","def reanchor_voice(")):
            self.assertIn(line,text.split(start,1)[1].split(end,1)[0])
    def test_source_hook_pre_stop_and_staged_assets(self):
        root=pathlib.Path(__file__).resolve().parents[1]
        deploy=(root/"deploy/vps.sh").read_text()
        start=deploy.index('if [[ "$MESSENGER_MODE" == enabled ]]; then',deploy.index("require_messenger_schema_pre_stop()"))
        tail=deploy[start:]
        order=[tail.index(x) for x in ("require_workspace_schema_pre_stop","require_messenger_schema_pre_stop","messenger_backup_run status","presence_op normalize","managed_voice_op drain","stop app platform messenger")]
        self.assertEqual(order,sorted(order))
        end=[tail.index(x) for x in ("messenger_install_files", "managed_voice_op finish","presence_op record-target","presence_op reapply","prune-phara-images.py")]
        self.assertEqual(end,sorted(end))
        for file in ("deploy/messenger-vps.sh",".github/workflows/deploy-vps.yml","deploy/test-messenger-vps.sh"):
            src=(root/file).read_text()
            for asset in ("deploy/vps.sh","compose.presence-private.review.yaml","deploy/presence-private-managed-adapter.py","deploy/presence-private-managed-transition.py","deploy/presence-private-managed-contract.py"):
                self.assertIn(asset,src)
        self.assertIn('presence-private-managed-adapter.py" supported',deploy)
    def test_reviewed_source_no_arbitrary_plan(self):
        self.assertIs(a.APPROVED,True)
        dummy=object.__new__(a.Host)
        with self.assertRaises(a.Refused):dummy.run_plan({"commands":[["/bin/false","app"]]})
class TestFirstAdapter(unittest.TestCase):
    def test_first_mutations_require_actual_baseline_and_approval(self):
        self.assertIs(a.APPROVED,True)
        dummy=object.__new__(a.Host);dummy.v=object();dummy.t=object()
        class MissingApproval(a.Refused):pass
        dummy.first_baseline=lambda:(None,None,None,None,None)
        def missing():raise MissingApproval("first-approval-file")
        dummy.read_first_approval=missing
        with self.assertRaises(MissingApproval):dummy.activate_first()
        dummy.markers=lambda:[]
        with self.assertRaises(a.Refused):dummy.recover_first()
    def test_first_marker_and_archive_preflight_refuse(self):
        class Fake:
            def archive_delta_pending(self):return True,set()
        dummy=object.__new__(a.Host);dummy.v=Fake();dummy.t=object()
        dummy.markers=lambda:["transition"]
        with self.assertRaises(a.Refused):dummy.first_baseline()
        dummy.markers=lambda:[]
        with self.assertRaises(a.Refused):dummy.first_baseline()
if __name__=="__main__":unittest.main()
