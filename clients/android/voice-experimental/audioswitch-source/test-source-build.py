"""Pure synthetic guard tests only. No Gradle, network, SDK or device access."""
import importlib.util
import io
import pathlib
import tempfile
import unittest
from unittest.mock import patch
import zipfile

ROOT = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("source_build", ROOT / "source-build.py")
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)


def class_jar(extra=None):
    data = io.BytesIO()
    with zipfile.ZipFile(data, "w") as archive:
        for name in ("AudioSwitch", "AbstractAudioSwitch", "CommDeviceAudioSwitch", "BuildConfig"):
            archive.writestr(zipfile.ZipInfo(f"com/twilio/audioswitch/{name}.class", (2026,1,1,0,0,0)), b"synthetic-only-class-placeholder")
        if extra:
            archive.writestr(extra, b"synthetic")
    return data.getvalue()


def aar(path, *, changed=False, extra=None, reverse=False, extra_class=None):
    records = [("AndroidManifest.xml", b"fixture-v2" if changed else b"fixture"), ("classes.jar", class_jar(extra_class)), ("R.txt", b"")]
    if extra:
        records.append((extra, b"fixture"))
    if reverse:
        records.reverse()
    with zipfile.ZipFile(path, "w") as archive:
        for name, value in records:
            info = zipfile.ZipInfo(name, (2026, 1, 1 if reverse else 2, 0, 0, 0))
            archive.writestr(info, value)


class SourceBuildTest(unittest.TestCase):
    def test_inventory_targets_actual_tasks_without_blanket_self_artifact_resolution(self):
        source = (ROOT / "build.gradle").read_text(encoding="utf-8")
        sdk = (ROOT.parent / "build.gradle.kts").read_text(encoding="utf-8")
        for text, required, aapt2 in (
            (source, {"releaseCompileClasspath", "releaseRuntimeClasspath", "kotlinCompilerClasspath", "pharaAapt2Inventory", "pharaLintInventory"}, "7.4.1-8841542"),
            (sdk, {"debugCompileClasspath", "debugRuntimeClasspath", "debugUnitTestCompileClasspath", "debugUnitTestRuntimeClasspath", "kotlinCompilerClasspath", "pharaAapt2Inventory"}, "8.13.2-14304508"),
        ):
            line = next(line for line in text.splitlines() if "required = " in line)
            import re
            self.assertEqual(set(re.findall(r"['\"]([A-Za-z0-9]+)['\"]", line)), required)
            self.assertIn(f"com.android.tools.build:aapt2:{aapt2}:linux", text)
            self.assertIn("configuration.incoming.artifactView", text)
            self.assertIn("ProjectComponentIdentifier", text)
            self.assertIn("id.projectPath", text)
            self.assertIn("lenient(false)", text)
            self.assertIn("lockAllConfigurations()", text)
            self.assertIn("LockMode.STRICT", text)
            self.assertNotIn("configuration.resolve()", text)
            self.assertNotIn("debugAndroidTestCompileClasspath", text)
        # Inventory fix cannot replace strict actual target builds with a green review.
        workflow = (ROOT.parents[3] / ".github/workflows/android-voice-sdk-experiment.yml").read_text(encoding="utf-8")
        shell = (ROOT / "run-source-build.sh").read_text(encoding="utf-8")
        self.assertIn("--offline --dependency-verification strict testDebugUnitTest assembleDebug", workflow)
        self.assertIn("--offline --dependency-verification strict --rerun-tasks", shell)
        self.assertIn("assembleRelease", shell)

    def test_lint_supplement_preserves_reviewed_pins_and_lock_scope(self):
        def artifact(name, digit="a"):
            return f'<artifact name="{name}"><sha256 value="{digit*64}"/><sha512 value="{"b"*128}"/></artifact>'
        def component(group,name,version,entries):
            return f'<component group="{group}" name="{name}" version="{version}">{entries}</component>'
        def metadata(entries):
            return f'<verification-metadata xmlns="https://schema.gradle.org/dependency-verification"><configuration><verify-metadata>true</verify-metadata><verify-signatures>false</verify-signatures></configuration><components>{entries}</components></verification-metadata>'
        baseline=component("example","lib","1",artifact("lib-1.jar"))
        lint=component("com.android.tools.lint","lint-gradle","30.4.1",artifact("lint-gradle-30.4.1.jar")+artifact("lint-gradle-30.4.1.pom"))
        old_lock="example:lib:1=releaseCompileClasspath\nempty=androidApis\n"
        new_lock=old_lock+"com.android.tools.lint:lint-gradle:30.4.1=pharaLintInventory\n"
        with tempfile.TemporaryDirectory() as temp:
            p=pathlib.Path(temp); old=p/"old.xml";new=p/"new.xml";ol=p/"old.lock";nl=p/"new.lock"
            old.write_text(metadata(baseline));new.write_text(metadata(baseline+lint));ol.write_text(old_lock);nl.write_text(new_lock)
            m.verify_lint_supplement(old,new,ol,nl)
            for changed in (metadata(lint), metadata(baseline.replace("a"*64,"c"*64)+lint), metadata(baseline)):
                new.write_text(changed)
                with self.assertRaises(ValueError): m.verify_lint_supplement(old,new,ol,nl)
            new.write_text(metadata(baseline+lint))
            for changed in (new_lock.replace("releaseCompileClasspath","runtimeClasspath"),new_lock+"another:tool:1=runtimeClasspath\n",old_lock):
                nl.write_text(changed)
                with self.assertRaises(ValueError): m.verify_lint_supplement(old,new,ol,nl)

    def test_dual_checksum_metadata_rejects_permissive_trust_and_missing_pins(self):
        digest256 = "a" * 64
        digest512 = "b" * 128
        metadata = f'<verification-metadata xmlns="https://schema.gradle.org/dependency-verification"><configuration><verify-metadata>true</verify-metadata><verify-signatures>false</verify-signatures></configuration><components><component group="example" name="lib" version="1"><artifact name="lib-1.jar"><sha256 value="{digest256}"/><sha512 value="{digest512}"/></artifact></component></components></verification-metadata>'
        variants = [
            metadata.replace("</configuration>", '<trusted-keys><trusted-key id="abc" group=".*" regex="true"/></trusted-keys></configuration>'),
            metadata.replace("</configuration>", '<trusted-artifacts><trust group=".*" regex="true"/></trusted-artifacts></configuration>'),
            metadata.replace("</configuration>", '<ignored-keys><ignored-key id="abc"/></ignored-keys></configuration>'),
            metadata.replace("<verify-metadata>true", "<verify-metadata>false"),
            metadata.replace("<verify-signatures>false", "<verify-signatures>true"),
            metadata.replace(f'<sha512 value="{digest512}"/>', ""),
            metadata.replace(f'<sha256 value="{digest256}"/>', '<pgp value="abc"/>'),
            metadata.replace(f'<sha256 value="{digest256}"/>', f'<sha256 value="{digest256}"><also-trust value="{digest256}"/></sha256>'),
            metadata.replace("</component>", f'<artifact name="lib-1.jar"><sha256 value="{digest256}"/><sha512 value="{digest512}"/></artifact></component>'),
        ]
        with tempfile.TemporaryDirectory() as temp:
            path = pathlib.Path(temp) / "verification-metadata.xml"
            path.write_text(metadata, encoding="utf-8")
            m.verify_metadata(path)
            for variant in variants:
                path.write_text(variant, encoding="utf-8")
                with self.assertRaises((ValueError, m.ET.ParseError)):
                    m.verify_metadata(path)

    def test_exact_audited_manifest(self):
        self.assertEqual(len(m.manifest()), 37)
        self.assertEqual(m.digest((ROOT / "source-manifest.sha256").read_bytes()), m.SOURCE_MANIFEST)
        self.assertEqual(sum(name.endswith(".kt") for name in m.manifest()), 27)
        with tempfile.TemporaryDirectory() as temp:
            p = pathlib.Path(temp)
            (p / "source-manifest.sha256").write_bytes(b"not reviewed")
            with patch.object(m, "ROOT", p), self.assertRaisesRegex(ValueError, "manifest drift"):
                m.manifest()

    def test_source_stage_only_audited_files_and_commit_tree(self):
        with tempfile.TemporaryDirectory() as temp:
            p = pathlib.Path(temp)
            template = p / "template"; template.mkdir()
            for name in m.TOOLS:
                (template / name).write_text("synthetic reviewed template")
            data = {"audioswitch/src/main/AndroidManifest.xml": b"manifest", "audioswitch/src/main/java/A.kt": b"source", "audioswitch/consumer-rules.pro": b"rules", "LICENSE.txt": b"license", "build.gradle": b"upstream-not-copied"}
            expected = {name: m.digest(value) for name, value in data.items()}
            objects = {f"{i:040x}": value for i, value in enumerate(data.values())}
            rows = b"".join(f"100644 blob {oid}\t{name}\0".encode() for (name, _), oid in zip(data.items(), objects))
            def fake_git(repo, *args):
                if args[0] == "rev-parse":
                    return (m.TREE if args[1].endswith("^{tree}") else m.COMMIT).encode()
                if args[0] == "ls-tree":
                    return rows
                return objects[args[2]]
            with patch.object(m, "ROOT", template), patch.object(m, "manifest", return_value=expected), patch.object(m, "git", side_effect=fake_git):
                m.stage(p, p / "target")
                self.assertEqual((p / "target/src/main/java/A.kt").read_bytes(), b"source")
                self.assertEqual((p / "target/build.gradle").read_text(), "synthetic reviewed template")
                with self.assertRaises(ValueError):
                    m.stage(p, p / "target")
                # An added source path is not tolerated, even if the known paths match.
                rows += b"100644 blob " + b"f" * 40 + b"\taudioswitch/src/main/java/extra.kt\0"
                with self.assertRaisesRegex(ValueError, "inventory mismatch"):
                    m.stage(p, p / "extra")
            with patch.object(m, "ROOT", template), patch.object(m, "manifest", return_value=expected), patch.object(m, "git", return_value=b"wrong"):
                with self.assertRaisesRegex(ValueError, "commit drift"):
                    m.stage(p, p / "wrong")

    def test_reproducibility_normalizes_only_outer_zip_metadata(self):
        with tempfile.TemporaryDirectory() as temp:
            p = pathlib.Path(temp)
            license_path = p / "LICENSE.txt"; license_path.write_bytes(b"synthetic license")
            template = p / "template"; template.mkdir()
            a = p / "first.aar"; b = p / "second.aar"
            aar(a); aar(b, reverse=True)
            self.assertNotEqual(a.read_bytes(), b.read_bytes())
            # Nested classes.jar timestamp is the same in these synthetic fixtures.
            with patch.object(m, "ROOT", template), patch.object(m, "manifest", return_value={"LICENSE.txt": m.digest(license_path.read_bytes())}):
                pins = p / "pins.txt"
                m.package(a, b, license_path, p / "repo1", pins)
                original = pins.read_bytes()
                m.package(b, a, license_path, p / "repo2", pins)
                self.assertEqual(pins.read_bytes(), original)
                reviewed = p / "audioswitch.reviewed.sha256"; reviewed.write_bytes(original)
                m.package(a, b, license_path, p / "repo3", pins)
                reviewed.write_bytes(b"wrong")
                with self.assertRaisesRegex(ValueError, "pin drift"):
                    m.package(a, b, license_path, p / "repo4", pins)
                reviewed.unlink()
                aar(b, changed=True)
                with self.assertRaisesRegex(ValueError, "member bytes"):
                    m.package(a, b, license_path, p / "repo5", pins)

    def test_unsafe_aar_or_nested_class_inventory_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            p = pathlib.Path(temp)
            for i, name in enumerate(("../evil", "libs/extra.jar", "jni/x/lib.so", "assets/payload")):
                a = p / f"bad{i}.aar"; aar(a, extra=name)
                with self.assertRaises(ValueError):
                    m.archive_files(a)
            a = p / "foreign-class.aar"; aar(a, extra_class="foreign/Injected.class")
            with self.assertRaisesRegex(ValueError, "class/package"):
                m.archive_files(a)

    def test_toolchain_inventory_cannot_auto_accept_drift(self):
        with tempfile.TemporaryDirectory() as temp:
            p = pathlib.Path(temp); j = p / "jdk"; sdk = p / "sdk"; root = p / "review"; root.mkdir()
            rows = {j / "release": b'JAVA_VERSION="11.0.99"\n', j / "bin/java": b"synthetic", j / "bin/javac": b"synthetic", j / "lib/modules": b"synthetic", sdk / "platforms/android-31/android.jar": b"synthetic", sdk / "platforms/android-31/source.properties": b"AndroidVersion.ApiLevel=31\n", sdk / "build-tools/30.0.3/source.properties": b"Pkg.Revision=30.0.3\n", **{sdk / "build-tools/30.0.3" / x: b"synthetic" for x in ("aapt2", "aidl", "zipalign")}}
            for name, value in rows.items():
                name.parent.mkdir(parents=True, exist_ok=True); name.write_bytes(value)
            with patch.object(m, "ROOT", root):
                output = p / "toolchain.txt"; m.toolchain(j, sdk, output)
                (root / "toolchain.reviewed.sha256").write_bytes(output.read_bytes())
                m.toolchain(j, sdk, output)
                (j / "lib/modules").write_bytes(b"changed")
                with self.assertRaisesRegex(ValueError, "pin drift"):
                    m.toolchain(j, sdk, output)


if __name__ == "__main__":
    unittest.main()
