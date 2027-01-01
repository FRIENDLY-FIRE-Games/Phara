#!/usr/bin/env python3
"""Disposable real-file test of independent v1 mirror publication."""
import base64
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
PUBLISH = ROOT/"deploy/publish-client-platform-release.sh"
LEGACY = ROOT/"deploy/publish-client-release.sh"
FILES = {"windows":"Phara-Setup.exe","android":"Phara.apk"}
FLOOR = 15601

class PlatformPublish(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.work = Path(self.temp.name)
        self.root = self.work/"mirror"
        self.root.mkdir()
        (self.root/"builds").mkdir()
        old = self.work/"legacy"
        old.mkdir()
        self.previous = {kind:self.make_asset(old,kind,FLOOR,kind.encode()+b" legacy") for kind in FILES}
        self.put(old/"latest.json",self.previous)
        self.invoke(LEGACY,old,f"1.0.{FLOOR}",self.root)
        self.original = self.catalog()

    def put(self,p,obj):
        p.write_text(json.dumps(obj))

    def make_asset(self,stage,kind,build,data,delta=False):
        (stage/FILES[kind]).write_bytes(data)
        signature = base64.b64encode(b"a"*256).decode()
        meta = dict(platform=kind,version=f"1.0.{build}",build=build,size=len(data),
                    sha256=hashlib.sha256(data).hexdigest(),signature=signature)
        if delta:
            raw = len(data).to_bytes(4,"big")+hashlib.sha256(data).digest()
            meta["delta"] = dict(version=1,map=base64.b64encode(raw).decode(),signature=signature)
        return meta

    def stage(self,kind,build,data=None):
        stage = Path(tempfile.mkdtemp(dir=self.work))
        meta = self.make_asset(stage,kind,build,data or f"{kind} {build}".encode(),kind=="windows")
        self.put(stage/"latest.json",{kind:meta})
        return stage,meta

    def invoke(self,script,*args,ok=True):
        result = subprocess.run(["bash",str(script),*map(str,args)],capture_output=True,text=True,timeout=30)
        self.assertEqual(result.returncode == 0,ok,result.stdout+result.stderr)
        return result

    def publish(self,stage,meta,ok=True):
        return self.invoke(PUBLISH,stage,meta["platform"],meta["version"],self.root,ok=ok)

    def catalog(self):
        return json.loads((self.root/"latest.json").read_bytes())

    def assert_active(self,kind,meta):
        self.assertEqual(self.catalog()[kind],meta)
        directory = self.root/"builds"/meta["version"]
        asset = directory/FILES[kind]
        self.assertEqual(directory.stat().st_mode & 0o777, 0o755)
        self.assertEqual(asset.stat().st_mode & 0o777, 0o644)
        data = asset.read_bytes()
        self.assertEqual(hashlib.sha256(data).hexdigest(),meta["sha256"])

    def test_split_both_order_and_equal_numeric_build(self):
        w,mw = self.stage("windows",15603)
        self.publish(w,mw)
        self.assert_active("windows",mw)
        self.assert_active("android",self.original["android"])
        a,ma = self.stage("android",15602)
        self.publish(a,ma)
        self.assert_active("android",ma)
        self.assert_active("windows",mw)
        a2,ma2 = self.stage("android",15603)
        self.publish(a2,ma2)
        self.assert_active("android",ma2)
        self.assert_active("windows",mw)
        self.publish(w,mw)
        self.assertTrue((self.root/".independent-client-streams").is_file())
        self.assertTrue((self.root/"builds"/f"1.0.{FLOOR}"/"latest.json").is_file())
        legacy = self.work/"new-paired"
        legacy.mkdir()
        paired = {kind:self.make_asset(legacy,kind,15604,b"paired") for kind in FILES}
        self.put(legacy/"latest.json",paired)
        self.invoke(LEGACY,legacy,"1.0.15604",self.root,ok=False)
        self.assertEqual(self.catalog(),{"windows":mw,"android":ma2})

    def test_rollback_tamper_missing_and_immutable(self):
        a,ma = self.stage("android",15605)
        self.publish(a,ma)
        before = (self.root/"latest.json").read_bytes()
        old,mo = self.stage("android",15604)
        self.publish(old,mo,ok=False)
        changed,mc = self.stage("android",15605,b"new signed content")
        self.publish(changed,mc,ok=False)
        w,mw = self.stage("windows",15602)
        (w/FILES["windows"]).write_bytes(b"tamper")
        self.publish(w,mw,ok=False)
        self.assertEqual((self.root/"latest.json").read_bytes(),before)
        self.assert_active("windows",self.original["windows"])
        self.assert_active("android",ma)

    def test_partial_identity_resume_no_unbound_claim_and_symlink(self):
        w,mw = self.stage("windows",15602)
        target = self.root/"builds"/mw["version"]
        target.mkdir(mode=0o755)
        (target/FILES["windows"]).write_bytes((w/FILES["windows"]).read_bytes())
        self.publish(w,mw,ok=False)
        (target/FILES["windows"]).unlink()
        self.put(target/"windows.json",mw)
        self.publish(w,mw)
        self.assert_active("windows",mw)
        a,ma = self.stage("android",15603)
        target = self.root/"builds"/ma["version"]
        target.symlink_to(w,target_is_directory=True)
        self.publish(a,ma,ok=False)
        self.assertTrue(target.is_symlink())
        self.assert_active("android",self.original["android"])

    def test_concurrent_distinct_platform_updates(self):
        w,mw = self.stage("windows",15607)
        a,ma = self.stage("android",15603)
        processes = [subprocess.Popen(["bash",str(PUBLISH),str(stage),m["platform"],m["version"],str(self.root)],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True) for stage,m in [(w,mw),(a,ma)]]
        for p in processes:
            out,err = p.communicate(timeout=30)
            self.assertEqual(p.returncode,0,out+err)
        self.assert_active("windows",mw)
        self.assert_active("android",ma)

    def test_reject_invalid_catalog_and_current_sibling(self):
        w,mw = self.stage("windows",15602)
        self.put(w/"latest.json",{"windows":mw,"android":self.original["android"]})
        self.publish(w,mw,ok=False)
        self.put(w/"latest.json",{"windows":mw})
        asset = self.root/"builds"/f"1.0.{FLOOR}"/FILES["android"]
        asset.write_bytes(b"corrupted sibling")
        self.publish(w,mw,ok=False)
        self.assertEqual(self.catalog(),self.original)
        self.assertFalse((self.root/".independent-client-streams").exists())

if __name__ == "__main__":
    unittest.main()
