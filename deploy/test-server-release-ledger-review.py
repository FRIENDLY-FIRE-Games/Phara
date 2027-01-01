import hashlib
import importlib.util
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

p=Path(__file__).with_name("server-release-ledger-review.py")
spec=importlib.util.spec_from_file_location("ledger",p)
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
A,B,C,D,E,F=[c*64 for c in "abcdef"]
OLD={"workspace":72,"messenger":11}
TARGET={"workspace":74,"messenger":13}
def legacy():
    return dict(sourceSHA256=A,installedImages={"app":"sha256:"+B,"backup":"sha256:"+C},
                databaseSchema=OLD,actualHealthSHA256=D,markerClearSHA256=E)
def receipt(source=B):
    return m.canonical({"format":2,"sourceSha":source,"artifact":{},"images":{
        kind:{"identity":{"id":"sha256:"+value,"revision":source},"manifest":{"digest":"sha256:"+manifest},"archiveSha256":value}
        for kind,value,manifest in (("app",D,E),("backup",F,C))}})+b"\n"
def approved_build(source,raw,expected):
    return dict(sourceSHA256=source,imageReceiptSHA256=hashlib.sha256(raw).hexdigest(),
                expectedSchema=expected,proofSHA256=E)
def actual(b):
    return dict(sourceSHA256=b["sourceSHA256"],metadataSHA256=m.digest(b),
                imageReceiptSHA256=b["imageReceiptSHA256"],installedImages={k:v["configID"] for k,v in b["images"].items()},
                databaseSchema=b["expectedSchema"],actualHealthSHA256=A,markerClearSHA256=C,controllerAcceptanceSHA256=E)
def build(state,v="1.0.15602",src=B):
    return m.register_built(state,v,src,receipt(src),TARGET,approved_build)

class Pure(unittest.TestCase):
    def setUp(self):self.state=m.legacy_state(legacy())
    def test_seed_not_deployed_and_build_does_not_move_active(self):
        self.assertIsNone(m.active_metadata(self.state)["version"])
        first=build(self.state)
        self.assertEqual(m.active_metadata(first),m.active_metadata(self.state))
        self.assertEqual(first["entries"][0]["built"]["tag"],"server-v1.0.15602")
        self.assertEqual(build(first),first)
        with self.assertRaises(m.Refused):build(first,src=C)
        with self.assertRaises(m.Refused):build(first,"1.0.15601")
        with self.assertRaises(m.Refused):build(first,"windows-v1.0.15603")
    def test_actual_deploy_strict_and_active_pointer(self):
        first=build(self.state)
        for key,bad in (("databaseSchema",{"workspace":73,"messenger":13}),
                        ("installedImages",{"app":"sha256:"+E,"backup":"sha256:"+F}),
                        ("metadataSHA256",A),("imageReceiptSHA256",B),("controllerAcceptanceSHA256","")):
            with self.subTest(key=key):
                with self.assertRaises(m.Refused):
                    m.commit_verified(first,"1.0.15602",lambda b:{**actual(b),key:bad})
        committed=m.commit_verified(first,"1.0.15602",actual)
        self.assertEqual(m.active_metadata(committed)["version"],"1.0.15602")
        self.assertEqual(m.active_metadata(committed)["databaseSchema"],TARGET)
        self.assertEqual(m.commit_verified(committed,"1.0.15602",actual),committed)
        self.assertEqual(m.commit_verified(committed,"1.0.15602",lambda b:{**actual(b),"actualHealthSHA256":B}),committed)
        with self.assertRaises(m.Refused):
            m.commit_verified(committed,"1.0.15602",lambda b:{**actual(b),"controllerAcceptanceSHA256":B})
        self.assertEqual(m.active_metadata(committed)["publicationState"],"not-recorded")
        second=build(committed,"1.0.15605",C)
        self.assertEqual(m.active_metadata(second)["version"],"1.0.15602")
        with self.assertRaises(m.Refused):m.commit_verified(second,"1.0.15602",actual)
        self.assertEqual(m.active_metadata(m.commit_verified(second,"1.0.15605",actual))["version"],"1.0.15605")
    def test_no_candidate_or_fixture_proof_and_tamper(self):
        with self.assertRaises(m.Refused):
            m.register_built(self.state,"1.0.15602",B,receipt(),TARGET,None)
        with self.assertRaises(m.Refused):
            m.register_built(self.state,"1.0.15602",B,receipt(),TARGET,lambda *_:{"sourceSHA256":A})
        first=build(self.state)
        with self.assertRaises(m.Refused):m.commit_verified(first,"1.0.15602",None)
        with self.assertRaises(m.Refused):m.commit_verified(first,"1.0.15602",lambda _:{"fixtureOnly":True})
        first["activeVersion"]="1.0.15602"
        with self.assertRaises(m.Refused):m.validate(first)
    def test_built_superseded_version_never_reused(self):
        first=build(self.state)
        second=build(first,"1.0.15604",C)
        self.assertIsNone(m.active_metadata(second)["version"])
        with self.assertRaises(m.Refused):build(second,"1.0.15602")
        with self.assertRaises(m.Refused):m.commit_verified(second,"1.0.15602",actual)
        self.assertEqual(m.active_metadata(m.commit_verified(second,"1.0.15604",actual))["version"],"1.0.15604")

class Filesystem(unittest.TestCase):
    def setUp(self):
        # Only disposable directories within this source worktree. Windows
        # DrvFS does not implement these required POSIX modes; hosted Linux
        # acceptance must run the full filesystem test with no skips.
        self.temp=tempfile.TemporaryDirectory(prefix=".server-ledger-test-",dir=p.parent)
        self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name)
        os.chmod(self.root,0o700)
        if self.root.stat().st_mode & 0o777 != 0o700:
            self.skipTest("filesystem does not implement private POSIX modes")
        self.dir=os.open(self.root,os.O_DIRECTORY|os.O_NOFOLLOW)
        self.addCleanup(os.close,self.dir)
        self.lock=os.open("deploy.lock",os.O_CREAT|os.O_EXCL|os.O_RDWR,0o600,dir_fd=self.dir)
        self.addCleanup(os.close,self.lock)
        m.fcntl.flock(self.lock,m.fcntl.LOCK_EX|m.fcntl.LOCK_NB)
        self.store=m.LedgerStore(self.dir,self.lock,self.dir,"deploy.lock",os.geteuid())
    def test_atomic_durable_active_with_failed_rename(self):
        self.store.bootstrap(legacy)
        self.store.allocate("1.0.15602",B,receipt(),TARGET,approved_build)
        before=self.store.read()
        with mock.patch.object(m.os,"replace",side_effect=OSError("synthetic pointer rename failure")):
            with self.assertRaises(OSError):self.store.activate("1.0.15602",actual)
        self.assertEqual(self.store.read(),before)
        self.assertIsNone(m.active_metadata(before)["version"])
        self.assertFalse(any(x.suffix==".next" for x in self.root.iterdir()))
        deployed=self.store.activate("1.0.15602",actual)
        self.assertEqual(m.active_metadata(deployed)["version"],"1.0.15602")
        self.assertEqual((self.root/m.NAME).stat().st_mode & 0o777,0o600)
        self.assertEqual(m.LedgerStore(self.dir,self.lock,self.dir,"deploy.lock",os.geteuid()).read(),deployed)
        with self.assertRaises(m.Refused):self.store.bootstrap(legacy)
    def test_symlink_hardlink_drift_and_lock_identity_refused(self):
        self.store.bootstrap(legacy)
        target=self.root/m.NAME
        link=self.root/"other"
        os.link(target,link)
        with self.assertRaises(m.Refused):self.store.read()
        link.unlink()
        data=target.read_bytes()
        target.unlink();link.write_bytes(data);target.symlink_to(link.name)
        with self.assertRaises(OSError):self.store.read()
        target.unlink();link.unlink()
        (self.root/"deploy.lock").rename(self.root/"prior.lock")
        (self.root/"deploy.lock").write_text("replacement")
        with self.assertRaises(m.Refused):self.store.read()

if __name__=="__main__":unittest.main()
