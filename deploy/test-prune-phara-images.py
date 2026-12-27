#!/usr/bin/env python3
"""Synthetic Docker command contract; no real Docker or production config."""
import hashlib
import importlib.util
import types
import json
import os
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

spec = importlib.util.spec_from_file_location("prune_phara_images", Path(__file__).with_name("prune-phara-images.py"))
cleanup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cleanup)


def tag(prefix, digit, length=64): return f"{prefix}:{digit*length}"
def iid(digit): return f"sha256:{digit*64}"

CURRENT = tag("phara", "a")
COMMIT = "a" * 64
OLD_RUNTIME = tag("phara", "b", 40)
OLD_BACKUP = tag("phara-backup", "c")
CURRENT_BACKUP = tag("phara-backup", "a")
WORKSPACE_BACKUP = tag("phara-backup", "d")
MESSENGER_BACKUP = tag("phara-backup", "e")
STOPPED = tag("phara", "f")
ALIAS_CURRENT = tag("phara", "1")
ALIAS_BACKUP = tag("phara-backup", "2")
ALIAS_STOPPED = tag("phara-backup", "3")
ALIAS_UNRELATED = tag("phara", "4")
DIGEST_ALIAS = tag("phara-backup", "5")


class DockerFixture:
    def __init__(self):
        self.tags = {CURRENT:iid("a"), OLD_RUNTIME:iid("b"), OLD_BACKUP:iid("c"), CURRENT_BACKUP:iid("6"),
                     WORKSPACE_BACKUP:iid("d"), MESSENGER_BACKUP:iid("e"), STOPPED:iid("f"),
                     ALIAS_CURRENT:iid("a"), ALIAS_BACKUP:iid("d"), ALIAS_STOPPED:iid("f"),
                     ALIAS_UNRELATED:iid("4"), "unrelated:keep":iid("4"), DIGEST_ALIAS:iid("5"),
                     "phara:latest":iid("7"), "phara-backup:dev":iid("8"), "phara:ABC":iid("9"), "postgres:17":iid("0")}
        self.used = {"a"*64:iid("a"), "b"*64:iid("f"), "c"*64:iid("0")}
        self.driver = [["driver-type","io.containerd.snapshotter.v1"]]; self.descriptors = {}; self.tag_times = {}
        self.digests = {iid("5"): ["registry.example/other@"+iid("5")]}
        self.commands = []; self.removed = []; self.list_count = 0
        self.fail_inspect = None; self.fail_remove = None; self.malformed_images = False
        self.malformed_container = False; self.new_container = None; self.changed_config = False

    def __call__(self, *args):
        self.commands.append(args)
        if args[:2] == ("image", "ls"):
            assert args == ("image", "ls", "--all", "--no-trunc", "--format", "{{.Repository}}:{{.Tag}}\t{{.ID}}")
            if self.malformed_images: return "phara:broken\tbad-id\n"
            return "".join(f"{ref}\t{identity}\n" for ref,identity in self.tags.items())+f"<none>:<none>\t{iid('a')}\n<none>:<none>\t{iid('0')}\n"
        if args[:2] == ("container", "ls"):
            assert args == ("container", "ls", "--all", "--no-trunc", "--format", "{{.ID}}")
            self.list_count += 1
            if self.list_count == 2 and self.new_container:
                self.used["d"*64] = self.new_container
            if self.list_count == 2 and self.changed_config:
                self.tags[WORKSPACE_BACKUP] = iid("b")
            return "bad-container\n" if self.malformed_container else "\n".join(self.used)+"\n"
        if args[:2] == ("container", "inspect"):
            assert args[2:5] == ("--format", "{{.Image}}", "--")
            return self.used[args[5]]+"\n"
        if args == ("info", "--format", "{{json .DriverStatus}}"):
            return json.dumps(self.driver)
        if args[:2] == ("image", "inspect"):
            assert args[2] == "--format" and args[4] == "--"
            ref=args[5]
            if ref == self.fail_inspect or ref not in self.tags: raise cleanup.UnsafeCleanup("fixture inspection failure")
            identity = self.tags[ref]
            if args[3] == "{{.Id}}": return identity+"\n"
            if args[3] == "{{json .Descriptor}}":return json.dumps(self.descriptors.get(ref))
            if args[3] == "{{json .Metadata.LastTagTime}}":return json.dumps(self.tag_times.get(ref))
            assert args[3] == "{{.Id}}\t{{json .RepoTags}}\t{{json .RepoDigests}}"
            aliases = [name for name, value in self.tags.items() if value == identity]
            return f"{identity}\t{json.dumps(aliases)}\t{json.dumps(self.digests.get(identity, []))}\n"
        if args[:2] == ("image", "rm"):
            assert args[2:4] == ("--no-prune", "--") and len(args)==5
            ref=args[4]
            assert cleanup.CANONICAL.fullmatch(ref) and self.tags[ref] not in self.used.values()
            if ref == self.fail_remove: raise cleanup.UnsafeCleanup("fixture deletion denied")
            self.removed.append(ref); del self.tags[ref]; return "Untagged\n"
        raise AssertionError(f"Unapproved synthetic Docker operation: {args}")


class CleanupTests(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory(prefix="phara-image-cleanup-fixture-")
        self.addCleanup(self.temp.cleanup)
        self.root=Path(self.temp.name)
        self.env={"PHARA_IMAGE":CURRENT}
        (self.root/".env").write_text(f"PHARA_IMAGE={CURRENT}\nPHARA_BACKUP_IMAGE={WORKSPACE_BACKUP}\n",encoding="utf-8")
        (self.root/".messenger-backup.env").write_text(f"export PHARA_MESSENGER_BACKUP_IMAGE = '{MESSENGER_BACKUP}' # literal\nOTHER_SECRET=fixture-only\n",encoding="utf-8")

    def run_prune(self, run=None):
        run=run or DockerFixture()
        count,error=cleanup.prune(COMMIT,self.root,run,self.env)
        return run,count,error

    def test_hosted_fixture_import_and_config_wiring_without_docker(self):
        fixture_spec=importlib.util.spec_from_file_location("hosted_image_fixture",Path(__file__).with_name("test-deploy-image-identities-docker.py"))
        fixture=importlib.util.module_from_spec(fixture_spec);fixture_spec.loader.exec_module(fixture)
        self.assertTrue(callable(fixture.prune.load_and_record));self.assertTrue(callable(fixture.prune.prune))
        tags={"app":CURRENT,"backup":CURRENT_BACKUP}
        fixture.write_fixture_configuration(self.root,tags)
        self.assertEqual((self.root/".env").read_text().splitlines(),["PHARA_IMAGE="+CURRENT,"PHARA_MESSENGER_BACKUP_IMAGE="+CURRENT_BACKUP])
        (self.root/".messenger-backup.env").unlink()
        self.assertEqual(cleanup.configured_refs(self.root,COMMIT,{}),{CURRENT,CURRENT_BACKUP})

    def test_only_old_unused_canonical_tags_removed(self):
        run,count,error=self.run_prune()
        self.assertIsNone(error); self.assertEqual(count,2)
        self.assertCountEqual(run.removed,[OLD_RUNTIME,OLD_BACKUP])
        for ref in [CURRENT,CURRENT_BACKUP,WORKSPACE_BACKUP,MESSENGER_BACKUP,STOPPED,ALIAS_CURRENT,ALIAS_BACKUP,ALIAS_STOPPED,ALIAS_UNRELATED,DIGEST_ALIAS,"unrelated:keep","phara:latest","phara-backup:dev","phara:ABC","postgres:17"]:
            self.assertIn(ref,run.tags)
        self.assertTrue(all("--no-prune" in args and "--force" not in args for args in run.commands if args[:2]==("image","rm")))

    def test_only_exact_generated_containerd_manifest_digest_is_not_protected(self):
        def generated(run, ref):
            repo,revision=ref.split(":");identity=run.tags[ref]
            run.digests[identity]=[repo+"@"+identity]
            run.tag_times[ref]="2026-12-27T07:29:17.481103977Z"
            run.descriptors[ref]={"digest":identity,"mediaType":"application/vnd.oci.image.manifest.v1+json","size":1315,
                                 "annotations":{"io.containerd.image.name":"docker.io/library/"+ref,"org.opencontainers.image.ref.name":revision}}
        run=DockerFixture();generated(run,OLD_RUNTIME);generated(run,OLD_BACKUP)
        def record(run,refs):
            prior=cleanup.read_provenance(self.root)
            cleanup.write_provenance(self.root,{ref:{"id":run.tags[ref],"tagTime":run.tag_times[ref]} for ref in refs},prior)
        record(run,[OLD_RUNTIME,OLD_BACKUP])
        _,count,error=self.run_prune(run);self.assertIsNone(error);self.assertEqual(count,2)
        self.assertCountEqual(run.removed,[OLD_RUNTIME,OLD_BACKUP]);self.assertEqual(cleanup.read_provenance(self.root),{})
        for case in ("unrecorded","retagged","classic","foreign-digest","multiple-digest","wrong-id","index-media","bad-size","wrong-name","wrong-revision","extra-alias","missing-descriptor","ambiguous-driver"):
            with self.subTest(case=case):
                run=DockerFixture();generated(run,OLD_RUNTIME);d=run.descriptors[OLD_RUNTIME]
                record(run,[] if case=="unrecorded" else [OLD_RUNTIME])
                if case=="unrecorded":pass
                elif case=="retagged":run.tag_times[OLD_RUNTIME]="2026-12-28T07:29:17.481103977Z"
                elif case=="classic":run.driver=[]
                elif case=="foreign-digest":run.digests[iid("b")]=["other@"+iid("b")]
                elif case=="multiple-digest":run.digests[iid("b")].append("other@"+iid("b"))
                elif case=="wrong-id":d["digest"]=iid("c")
                elif case=="index-media":d["mediaType"]="application/vnd.oci.image.index.v1+json"
                elif case=="bad-size":d["size"]=0
                elif case=="wrong-name":d["annotations"]["io.containerd.image.name"]="docker.io/library/other:"+OLD_RUNTIME.split(":")[1]
                elif case=="wrong-revision":d["annotations"]["org.opencontainers.image.ref.name"]="0"*40
                elif case=="extra-alias":run.tags[tag("phara","0")]=iid("b")
                elif case=="missing-descriptor":del run.descriptors[OLD_RUNTIME]
                else:run.driver.append(["driver-type","io.containerd.snapshotter.v1"])
                _,count,error=self.run_prune(run);self.assertIsNone(error);self.assertEqual(count,1)
                self.assertEqual(run.removed,[OLD_BACKUP]);self.assertIn(OLD_RUNTIME,run.tags)

    def test_provenance_records_only_observed_load_after_complete_verification(self):
        run=DockerFixture();stage=self.root/"stage";stage.mkdir()
        receipt=stage/"phara-deploy-identities.json"
        rows={}
        for kind,ref in (("app",OLD_RUNTIME),("backup",OLD_BACKUP)):
            repo,revision=ref.split(":");identity=run.tags[ref]
            run.digests[identity]=[repo+"@"+identity]
            run.tag_times[ref]="2026-12-27T07:29:17.481103977Z"
            run.descriptors[ref]={"digest":identity,"mediaType":"application/vnd.oci.image.manifest.v1+json","size":1315,
                                  "annotations":{"io.containerd.image.name":"docker.io/library/"+ref,"org.opencontainers.image.ref.name":revision}}
            rows[kind]={"tag":ref,"manifest":{"digest":identity}}
        raw=json.dumps({"images":rows}).encode();receipt.write_bytes(raw);sha=hashlib.sha256(raw).hexdigest()
        def runner(args,**kwargs):return types.SimpleNamespace(returncode=0)
        class Verifier:
            ARCHIVES={"app":"app.tar.gz","backup":"backup.tar.gz"}
            action="reuse"
            def ensure(self,stage,commit,observe):
                if self.action in ("load-app","fail-final"):observe(["docker","image","load","--input",str(stage/self.ARCHIVES["app"])])
                if self.action=="fail-final":raise RuntimeError("final verification failed")
        verifier=Verifier()
        cleanup.load_and_record(self.root,stage,COMMIT,sha,verifier,runner,run)
        self.assertEqual(cleanup.read_provenance(self.root),{})
        verifier.action="fail-final"
        with self.assertRaises(RuntimeError):cleanup.load_and_record(self.root,stage,COMMIT,sha,verifier,runner,run)
        self.assertEqual(cleanup.read_provenance(self.root),{})
        verifier.action="load-app";cleanup.load_and_record(self.root,stage,COMMIT,sha,verifier,runner,run)
        evidence=cleanup.read_provenance(self.root)
        self.assertEqual(evidence,{OLD_RUNTIME:{"id":iid("b"),"tagTime":run.tag_times[OLD_RUNTIME]}})
        verifier.action="reuse";cleanup.load_and_record(self.root,stage,COMMIT,sha,verifier,runner,run)
        self.assertEqual(cleanup.read_provenance(self.root),evidence)
        _,count,error=self.run_prune(run);self.assertIsNone(error);self.assertEqual(count,1)
        self.assertEqual(run.removed,[OLD_RUNTIME]);self.assertIn(OLD_BACKUP,run.tags);self.assertEqual(cleanup.read_provenance(self.root),{})

    def test_ambiguity_fails_closed_before_any_deletion(self):
        for scenario in ("invalid-list","invalid-container","inspect-failure","configured-missing","no-active"):
            with self.subTest(scenario=scenario):
                run=DockerFixture()
                if scenario=="invalid-list":run.malformed_images=True
                if scenario=="invalid-container":run.malformed_container=True
                if scenario=="inspect-failure":run.fail_inspect=OLD_RUNTIME
                if scenario=="configured-missing":del run.tags[WORKSPACE_BACKUP]
                if scenario=="no-active":del run.used["a"*64]
                _,count,error=self.run_prune(run)
                self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.removed,[])

    def test_literal_config_only_and_no_secret_output(self):
        for invalid in ["PHARA_BACKUP_IMAGE=${OTHER}\n","PHARA_BACKUP_IMAGE=$(docker image ls)\n","PHARA_BACKUP_IMAGE=\n",f"PHARA_BACKUP_IMAGE={OLD_BACKUP}\n",f"PHARA_IMAGE={OLD_RUNTIME}\n"]:
            with self.subTest(invalid=invalid):
                (self.root/".backup.env").write_text(invalid,encoding="utf-8")
                run,count,error=self.run_prune()
                self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.commands,[])
                self.assertNotIn(invalid.strip(),error)
        (self.root/".backup.env").unlink()
        self.env["PHARA_BACKUP_IMAGE"]=OLD_BACKUP
        run,count,error=self.run_prune()
        self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.commands,[])

    def test_unreadable_optional_config_is_not_treated_as_missing(self):
        original=Path.lstat
        def deny(path,*args,**kwargs):
            if path.name==".backup.env":raise PermissionError()
            return original(path,*args,**kwargs)
        with patch.object(Path,"lstat",deny):
            run,count,error=self.run_prune()
        self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.commands,[])

    def test_absence_or_duplicate_committed_image_cannot_delete(self):
        for text in ["PHARA_BACKUP_IMAGE=phara-backup:dev\n", f"PHARA_IMAGE={CURRENT}\nPHARA_IMAGE={CURRENT}\n"]:
            (self.root/".env").write_text(text,encoding="utf-8")
            run,count,error=self.run_prune();self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.commands,[])

    def test_late_container_or_changed_config_is_rechecked(self):
        run=DockerFixture();run.new_container=iid("c")
        _,count,error=self.run_prune(run);self.assertIsNone(error);self.assertEqual(count,1);self.assertEqual(run.removed,[OLD_RUNTIME])
        run=DockerFixture();run.changed_config=True
        _,count,error=self.run_prune(run);self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.removed,[])

    def test_nonforced_remove_failure_stops_and_reports_count(self):
        run=DockerFixture();run.fail_remove=OLD_RUNTIME
        _,count,error=self.run_prune(run);self.assertEqual(count,1);self.assertIsNotNone(error);self.assertEqual(run.removed,[OLD_BACKUP])

    def test_late_noncannonical_alias_keeps_image(self):
        class LateAlias(DockerFixture):
            def __call__(self,*args):
                if args[:2]==("container","ls") and self.list_count==1:self.tags["unrelated:newalias"]=iid("c")
                return super().__call__(*args)
        run,count,error=self.run_prune(LateAlias());self.assertIsNone(error);self.assertEqual(count,1);self.assertEqual(run.removed,[OLD_RUNTIME])
        self.assertIn(OLD_BACKUP,run.tags);self.assertIn("unrelated:newalias",run.tags)

    def test_standalone_without_inherited_lock_cannot_call_docker(self):
        result=subprocess.run([sys.executable,"-I",str(Path(cleanup.__file__).resolve()),COMMIT],cwd=self.root,capture_output=True,text=True)
        self.assertEqual(result.returncode,1);self.assertIn("deployment lock unavailable",result.stderr)
        self.assertNotIn("removed",result.stdout)

    @unittest.skipUnless(os.name=="posix","Linux inherited flock contract")
    def test_exact_inherited_deployment_lock(self):
        code="import importlib.util,sys; s=importlib.util.spec_from_file_location('fixture',sys.argv[1]); m=importlib.util.module_from_spec(s); s.loader.exec_module(m); m.inherited_lock()"
        command=['bash','-c','exec 9>.deploy.lock; flock -n 9; exec "$1" -B -c "$2" "$3"','fixture',sys.executable,code,str(Path(cleanup.__file__).resolve())]
        subprocess.run(command,cwd=self.root,check=True)

    def test_linked_config_is_never_read(self):
        try:(self.root/".backup.env").symlink_to(self.root/".env")
        except OSError:self.skipTest("host cannot create test symlink")
        run,count,error=self.run_prune();self.assertEqual(count,0);self.assertIsNotNone(error);self.assertEqual(run.commands,[])


if __name__ == "__main__": unittest.main()
