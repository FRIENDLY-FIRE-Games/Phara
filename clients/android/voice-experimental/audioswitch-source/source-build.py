#!/usr/bin/env python3
"""Only exact audited source bytes enter a separate no-publication Gradle build."""
import argparse
import hashlib
import io
import pathlib
import re
import subprocess
import zipfile
import xml.etree.ElementTree as ET

ROOT = pathlib.Path(__file__).resolve().parent
COMMIT = "039a35aefab7747c557242fa216c9ea11743b604"
TREE = "1c312d7cd1ef5fb46bf0faae0e0785701e63ed25"
SOURCE_MANIFEST = "7da98a664d5bc3791b1a28bce66cb7689669181941eee94da45b5ee3cb3387be"
SOURCE_PREFIX = "audioswitch/src/main/"
VERSION = COMMIT
NAME = f"audioswitch-{VERSION}"
LIMIT = 32 * 1024 * 1024
TOOLS = ("settings.gradle", "build.gradle", "gradle.properties")
REVIEW = ("gradle/verification-metadata.xml", "gradle.lockfile", "toolchain.reviewed.sha256")
OPTIONAL_KEYS = ("gradle/verification-keyring.keys", "gradle/verification-keyring.gpg")
AAR_FILES = {"AndroidManifest.xml", "classes.jar", "R.txt", "public.txt", "proguard.txt", "consumer-rules.pro", "META-INF/com/android/build/gradle/aar-metadata.properties"}
POM = f'''<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="http://maven.apache.org/POM/4.0.0 https://maven.apache.org/xsd/maven-4.0.0.xsd">
  <modelVersion>4.0.0</modelVersion><groupId>com.github.davidliu</groupId><artifactId>audioswitch</artifactId><version>{VERSION}</version><packaging>aar</packaging>
  <name>Phara reviewed source build of AudioSwitch</name><url>https://github.com/davidliu/audioswitch/tree/{COMMIT}</url>
  <licenses><license><name>Apache-2.0</name><url>https://www.apache.org/licenses/LICENSE-2.0</url></license></licenses>
  <scm><url>https://github.com/davidliu/audioswitch/tree/{COMMIT}</url><tag>{COMMIT}</tag></scm>
  <dependencies><dependency><groupId>androidx.annotation</groupId><artifactId>annotation</artifactId><version>1.3.0</version></dependency></dependencies>
</project>
'''.encode()


def require(value, message):
    if not value:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def sha_file(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify_metadata(path):
    # Generated inventories are not approved automatically. Strict build files
    # must contain explicit strong checksum pins for every listed artifact,
    # with no wildcard/trusted/ignored bypass or alternate accepted digest.
    raw = path.read_bytes()
    require(0 < len(raw) <= 4 * 1024 * 1024 and b"<!DOCTYPE" not in raw and b"<!ENTITY" not in raw, "invalid verification metadata size/type")
    ns = "{https://schema.gradle.org/dependency-verification}"
    root = ET.fromstring(raw)
    require(root.tag == ns + "verification-metadata", "invalid verification root")
    require([child.tag for child in root] == [ns + "configuration", ns + "components"], "unexpected verification sections")
    config, components = tuple(root)
    require(not config.attrib and {child.tag for child in config} == {ns + "verify-metadata", ns + "verify-signatures"} and len(config) == 2, "permissive verification policy")
    for child in config:
        require(not child.attrib and len(child) == 0, "permissive verification policy")
    require(config.find(ns + "verify-metadata").text.strip() == "true" and config.find(ns + "verify-signatures").text.strip() == "false", "explicit checksum verification required")
    require(not components.attrib, "unexpected component attributes")
    names = set()
    coordinates = set()
    for component in components:
        require(component.tag == ns + "component" and set(component.attrib) == {"group", "name", "version"} and len(component) > 0, "invalid verification component")
        coordinate = tuple(component.attrib[k] for k in ("group", "name", "version"))
        require(all(re.fullmatch(r"[A-Za-z0-9._+-]+", item) and ".." not in item for item in coordinate) and coordinate not in coordinates, "invalid/duplicate verification coordinate")
        coordinates.add(coordinate)
        for artifact in component:
            require(artifact.tag == ns + "artifact" and set(artifact.attrib) == {"name"}, "invalid verification artifact")
            name = artifact.attrib["name"]
            require(re.fullmatch(r"[A-Za-z0-9._+-]+", name) and ".." not in name and (coordinate, name) not in names, "invalid/duplicate verification artifact")
            names.add((coordinate, name))
            require(len(artifact) == 2 and {c.tag for c in artifact} == {ns + "sha256", ns + "sha512"}, "every artifact requires exact SHA256 and SHA512")
            for checksum in artifact:
                width = 64 if checksum.tag == ns + "sha256" else 128
                require(len(checksum) == 0 and set(checksum.attrib) <= {"value", "origin", "reason"} and re.fullmatch(rf"[a-f0-9]{{{width}}}", checksum.attrib.get("value", "")), "invalid or alternate checksum")
    require(bool(names), "empty verification inventory")
    print(f"Explicit strong checksum metadata guard passed for {len(names)} artifacts; provenance review remains independent")


def verify_lint_supplement(baseline, candidate, baseline_lock, candidate_lock):
    """Only exact new detached lint closure can extend the reviewed inventory."""
    verify_metadata(baseline)
    verify_metadata(candidate)
    ns = "{https://schema.gradle.org/dependency-verification}"
    def rows(path):
        return {
            (c.attrib["group"], c.attrib["name"], c.attrib["version"], a.attrib["name"]):
            tuple(sorted((x.tag, x.attrib["value"]) for x in a))
            for c in ET.fromstring(path.read_bytes()).find(ns + "components") for a in c
        }
    before, after = rows(baseline), rows(candidate)
    require(all(after.get(k) == v for k, v in before.items()), "supplement changed or removed reviewed artifact pin")
    lint = ("com.android.tools.lint", "lint-gradle", "30.4.1")
    require(all((*lint, "lint-gradle-30.4.1." + suffix) in after for suffix in ("jar", "pom")), "exact lint tool inventory missing")
    def locks(path):
        output = {}
        for line in path.read_text().splitlines():
            if not line or line.startswith("#"):
                continue
            coordinate, separator, configurations = line.partition("=")
            require(separator and coordinate not in output and (coordinate == "empty" or re.fullmatch(r"[A-Za-z0-9._+-]+:[A-Za-z0-9._+-]+:[A-Za-z0-9._+-]+", coordinate)), "unsafe lock inventory")
            values = configurations.split(",")
            require(all(re.fullmatch(r"[A-Za-z0-9._+-]+", value) for value in values) and len(values) == len(set(values)), "invalid lock configurations")
            output[coordinate] = set(values)
        return output
    old, new = locks(baseline_lock), locks(candidate_lock)
    require(all(new.get(k, set()) - {"pharaLintInventory"} == v for k, v in old.items()), "supplement changed reviewed lock scope")
    require(all(v == {"pharaLintInventory"} for k, v in new.items() if k not in old), "supplement added unrelated lock scope")
    require("pharaLintInventory" in new.get(":".join(lint), set()), "exact lint lock missing")
    require(len(after) > len(before), "empty lint supplement")
    print(f"Reviewed {len(before)} artifact pins preserved; {len(after)-len(before)} new lint closure pins require independent review")


def manifest():
    content = (ROOT / "source-manifest.sha256").read_bytes()
    require(digest(content) == SOURCE_MANIFEST, "reviewed source manifest drift")
    result = {}
    for line in content.decode("ascii").splitlines():
        match = re.fullmatch(r"([0-9a-f]{64})  ([A-Za-z0-9_./-]+)", line)
        require(match, "invalid source manifest row")
        name = match[2]
        require(not pathlib.PurePosixPath(name).is_absolute() and ".." not in name.split("/") and "//" not in name and name not in result, "unsafe source path")
        result[name] = match[1]
    require(len(result) == 37 and sum(p.endswith(".kt") for p in result) == 27, "reviewed source inventory drift")
    return result


def git(repo, *args):
    return subprocess.check_output(["git", "-C", str(repo), *args])


def stage(repo, target):
    require(not target.exists(), "fresh staging directory required")
    expected = manifest()
    require(git(repo, "rev-parse", f"{COMMIT}^{{commit}}").decode().strip() == COMMIT, "upstream commit drift")
    require(git(repo, "rev-parse", f"{COMMIT}^{{tree}}").decode().strip() == TREE, "upstream tree drift")
    files = {}
    for entry in git(repo, "ls-tree", "-r", "-z", COMMIT).split(b"\0"):
        if not entry:
            continue
        meta, raw_path = entry.split(b"\t", 1)
        mode, kind, object_id = meta.decode().split()
        name = raw_path.decode("utf-8")
        if name in expected or name.startswith(SOURCE_PREFIX):
            require(mode == "100644" and kind == "blob", "unexpected source file type")
            files[name] = object_id
    require(set(files) == set(expected), "upstream source inventory mismatch")
    content = {}
    for name, pin in expected.items():
        data = git(repo, "cat-file", "blob", files[name])
        require(digest(data) == pin, "upstream source byte mismatch")
        content[name] = data
    target.mkdir(parents=False)
    for name, data in content.items():
        if name.startswith(SOURCE_PREFIX):
            dest = target / name.removeprefix("audioswitch/")
        elif name in ("audioswitch/consumer-rules.pro", "audioswitch/proguard-rules.pro"):
            dest = target / pathlib.PurePosixPath(name).name
        elif name == "LICENSE.txt":
            dest = target / name
        else:
            continue  # audit original build scripts, never execute them
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_bytes(data)
    present = [name for name in REVIEW if (ROOT / name).is_file()]
    require(len(present) in (0, len(REVIEW)), "partial independent source dependency review")
    require(not any((ROOT / x).exists() for x in OPTIONAL_KEYS), "checksum-only inventory must not include a keyring")
    if present:
        verify_metadata(ROOT / REVIEW[0])
    for name in (*TOOLS, *present):
        path = ROOT / name
        require(path.is_file() and not path.is_symlink() and path.stat().st_size > 0, "invalid reviewed build input")
        dest = target / name
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_bytes(path.read_bytes())
    print("Verified exact upstream commit/tree and 37 audited source blobs; original build scripts not copied")


def toolchain(java_home, sdk, output):
    files = {
        "jdk/release": java_home / "release", "jdk/bin/java": java_home / "bin/java", "jdk/bin/javac": java_home / "bin/javac", "jdk/lib/modules": java_home / "lib/modules",
        **{f"sdk/platforms/android-31/{name}": sdk / "platforms/android-31" / name for name in ("android.jar", "source.properties")},
        **{f"sdk/build-tools/30.0.3/{name}": sdk / "build-tools/30.0.3" / name for name in ("source.properties", "aapt2", "aidl", "zipalign")},
    }
    require(all(p.is_file() for p in files.values()), "required exact hosted toolchain missing")
    require(re.search(r'^JAVA_VERSION="11\.', (java_home / "release").read_text(), re.M), "JDK11 required")
    require(re.search(r'^AndroidVersion.ApiLevel\s*=\s*31\s*$', (sdk / "platforms/android-31/source.properties").read_text(), re.M), "Android platform31 required")
    require(re.search(r'^Pkg.Revision\s*=\s*30\.0\.3\s*$', (sdk / "build-tools/30.0.3/source.properties").read_text(), re.M), "Android build tools30.0.3 required")
    content = "".join(f"{sha_file(path)}  {name}\n" for name, path in sorted(files.items())).encode()
    output.write_bytes(content)
    pin = ROOT / "toolchain.reviewed.sha256"
    if pin.exists():
        require(pin.read_bytes() == content, "reviewed hosted JDK/SDK pin drift")
    print("Hosted exact JDK/SDK inventory recorded; no automatic trust")


def archive_files(path):
    require(path.is_file() and path.stat().st_size <= LIMIT, "missing/oversized source AAR")
    result = {}
    seen = set()
    total = 0
    with zipfile.ZipFile(path) as archive:
        require(len(archive.infolist()) <= 32, "source AAR inventory cap")
        for entry in archive.infolist():
            name = entry.filename
            require(name not in seen and not name.startswith("/") and ".." not in name.split("/") and "\\" not in name and "//" not in name and not (entry.flag_bits & 1), "unsafe source AAR entry")
            seen.add(name)
            if entry.is_dir():
                require(any(f.startswith(name) for f in AAR_FILES) and (entry.external_attr >> 16 & 0o170000) in (0, 0o040000), "unexpected source AAR directory")
                continue
            require(name in AAR_FILES and (entry.external_attr >> 16 & 0o170000) in (0, 0o100000) and entry.file_size <= LIMIT, "unexpected source AAR payload")
            total += entry.file_size
            require(total <= LIMIT, "source AAR payload cap")
            result[name] = archive.read(entry)
    require({"AndroidManifest.xml", "classes.jar"} <= result.keys() and result["classes.jar"], "incomplete source AAR")
    # No native code or extra package can silently enter this source-only dependency.
    with zipfile.ZipFile(io.BytesIO(result["classes.jar"])) as classes:
        names = set()
        size = 0
        required = {"com/twilio/audioswitch/AudioSwitch.class", "com/twilio/audioswitch/AbstractAudioSwitch.class", "com/twilio/audioswitch/CommDeviceAudioSwitch.class", "com/twilio/audioswitch/BuildConfig.class"}
        require(len(classes.infolist()) <= 1024, "source classes inventory cap")
        for entry in classes.infolist():
            name = entry.filename
            require(name not in names and not name.startswith("/") and ".." not in name.split("/") and "\\" not in name and "//" not in name and not (entry.flag_bits & 1), "unsafe source classes entry")
            names.add(name)
            if entry.is_dir():
                require((entry.external_attr >> 16 & 0o170000) in (0, 0o040000), "invalid source classes directory")
                continue
            require((entry.external_attr >> 16 & 0o170000) in (0, 0o100000), "invalid source classes entry type")
            require(name.startswith("com/twilio/audioswitch/") and name.endswith(".class") or name.startswith("META-INF/") and (name.endswith(".kotlin_module") or name == "META-INF/MANIFEST.MF"), "unexpected class/package payload")
            size += entry.file_size
            require(size <= LIMIT, "source classes size cap")
        require(required <= names, "required audited source classes absent")
    return result


def package(first, second, license_path, repo, pins):
    one, two = archive_files(first), archive_files(second)
    require(one == two, "independent offline builds differ in AAR member bytes; review required")
    license_bytes = license_path.read_bytes()
    require(digest(license_bytes) == manifest()["LICENSE.txt"], "source license mismatch")
    one["META-INF/LICENSE.txt"] = license_bytes
    target = repo / "com/github/davidliu/audioswitch" / VERSION
    target.mkdir(parents=True, exist_ok=False)
    aar = target / f"{NAME}.aar"
    with zipfile.ZipFile(aar, "x", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as output:
        for name, data in sorted(one.items()):
            info = zipfile.ZipInfo(name, (1980, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            output.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
    pom = target / f"{NAME}.pom"
    pom.write_bytes(POM)
    content = "".join(f"{sha_file(path)}  {path.name}\n" for path in (aar, pom)).encode()
    pins.write_bytes(content)
    approved = ROOT.parent / "audioswitch.reviewed.sha256"
    if approved.exists():
        require(approved.read_bytes() == content, "reviewed source-built AAR/POM pin drift")
    print("Reproduced exact AAR member bytes twice; canonical source-built AAR/POM staged, not JitPack binary")


def main():
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="command", required=True)
    for name, args in [("stage", ("repo", "target")), ("toolchain", ("java_home", "sdk", "output")), ("package", ("first", "second", "license_path", "repo", "pins")), ("verify-metadata", ("path",)), ("verify-lint-supplement", ("baseline", "candidate", "baseline_lock", "candidate_lock"))]:
        command = commands.add_parser(name)
        for arg in args:
            command.add_argument(arg, type=pathlib.Path)
    args = vars(parser.parse_args())
    operations = {"stage": stage, "toolchain": toolchain, "package": package, "verify-metadata": verify_metadata, "verify-lint-supplement": verify_lint_supplement}
    operations[args.pop("command")](**args)


if __name__ == "__main__":
    main()
