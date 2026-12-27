#!/usr/bin/env python3
"""Post-commit Phara image cleanup. Only the lock-holding deploy invokes this."""
import hashlib
import importlib.util
import json
import os
import re
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

COMMIT = re.compile(r"(?:[a-f0-9]{40}|[a-f0-9]{64})\Z")
CANONICAL = re.compile(r"phara(?:-backup)?:[a-f0-9]{40}(?:[a-f0-9]{24})?\Z")
IMAGE_ID = re.compile(r"sha256:[a-f0-9]{64}\Z")
CONTAINER_ID = re.compile(r"[a-f0-9]{64}\Z")
KEYS = ("PHARA_IMAGE", "PHARA_BACKUP_IMAGE", "PHARA_MESSENGER_BACKUP_IMAGE")
KEY_PATTERN = "|".join(KEYS)
START = re.compile(rf"^[ \t]*(?:export[ \t]+)?({KEY_PATTERN})(?![A-Za-z0-9_])")
ASSIGN = re.compile(rf"^[ \t]*(?:export[ \t]+)?({KEY_PATTERN})[ \t]*[:=][ \t]*(?:\"([^\"]*)\"|'([^']*)'|([^ \t#]+))(?:[ \t]+#.*)?[ \t]*$")
LITERAL_REF = re.compile(r"[A-Za-z0-9][A-Za-z0-9._:/-]*(?:@sha256:[a-f0-9]{64})?\Z")
PROVENANCE = ".phara-local-image-provenance.json"
TAG_TIME = re.compile(r"[1-9][0-9]{3}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]{1,9})?Z\Z")
MAX_PROVENANCE = 65536
MAX_PROVENANCE_ENTRIES = 128
ENV_FILES = (".env", ".backup.env", ".messenger.env", ".messenger-backup.env",
             ".workspace-backup.auth.env", ".messenger-backup.auth.env")


class UnsafeCleanup(Exception):
    pass


def configured_refs(root, commit, environ):
    values = {key: set() for key in KEYS}
    for filename in ENV_FILES:
        path = root / filename
        try:
            try:
                info = path.lstat()
            except FileNotFoundError:
                if filename == ".env":
                    raise UnsafeCleanup("missing deployment configuration")
                continue
            if stat.S_ISLNK(info.st_mode):
                raise UnsafeCleanup("linked image configuration")
            if not stat.S_ISREG(info.st_mode):
                raise UnsafeCleanup("nonregular image configuration")
            fd = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_NONBLOCK", 0))
            with os.fdopen(fd, "rb") as handle:
                actual = os.fstat(handle.fileno())
                if not stat.S_ISREG(actual.st_mode) or not os.path.samestat(info, actual):
                    raise UnsafeCleanup("image configuration identity changed")
                raw = handle.read(1048577)
            if len(raw) > 1048576:
                raise UnsafeCleanup("oversized image configuration")
            raw = raw.decode("utf-8")
        except (OSError, UnicodeError) as error:
            raise UnsafeCleanup("unreadable image configuration") from error
        seen = set()
        for line in raw.splitlines():
            if not START.match(line):
                continue
            match = ASSIGN.fullmatch(line)
            if not match or match[1] in seen:
                raise UnsafeCleanup("ambiguous image configuration")
            key = match[1]
            value = next(value for value in match.groups()[1:] if value is not None)
            if not LITERAL_REF.fullmatch(value):
                raise UnsafeCleanup("nonliteral image reference")
            seen.add(key)
            values[key].add(value)
        if filename == ".env" and "PHARA_IMAGE" not in seen:
            raise UnsafeCleanup("missing committed runtime image")
    if values["PHARA_IMAGE"] != {f"phara:{commit}"} or any(len(refs) > 1 for refs in values.values()):
        raise UnsafeCleanup("conflicting image configuration")
    for key in KEYS:
        if key in environ and environ[key] not in values[key]:
            raise UnsafeCleanup("unexpected image environment override")
    return frozenset().union(*values.values())


def docker(*args):
    try:
        return subprocess.run(["docker", *args], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              encoding="utf-8", check=True, timeout=60).stdout
    except (OSError, UnicodeError, subprocess.SubprocessError) as error:
        raise UnsafeCleanup("Docker command failed") from error


def image_id(run, ref):
    result = run("image", "inspect", "--format", "{{.Id}}", "--", ref).strip()
    if not IMAGE_ID.fullmatch(result):
        raise UnsafeCleanup("ambiguous image inspection")
    return result


def containers(run):
    ids = run("container", "ls", "--all", "--no-trunc", "--format", "{{.ID}}").splitlines()
    if len(set(ids)) != len(ids) or any(not CONTAINER_ID.fullmatch(item) for item in ids):
        raise UnsafeCleanup("ambiguous container list")
    images = set()
    for cid in ids:
        result = run("container", "inspect", "--format", "{{.Image}}", "--", cid).strip()
        if not IMAGE_ID.fullmatch(result):
            raise UnsafeCleanup("ambiguous container inspection")
        images.add(result)
    return images


def listed_images(run):
    tags, unknown = {}, set()
    for line in run("image", "ls", "--all", "--no-trunc", "--format", "{{.Repository}}:{{.Tag}}\t{{.ID}}").splitlines():
        fields = line.split("\t")
        if len(fields) != 2 or not IMAGE_ID.fullmatch(fields[1]) or not fields[0] or any(c.isspace() for c in fields[0]):
            raise UnsafeCleanup("ambiguous image list")
        ref, iid = fields
        if ref != "<none>:<none>":
            if ref in tags and tags[ref] != iid:
                raise UnsafeCleanup("conflicting image tags")
            tags[ref] = iid
        if not CANONICAL.fullmatch(ref):
            unknown.add(iid)
    return tags, unknown


def read_provenance(root):
    path = root / PROVENANCE
    try:
        try:
            info = path.lstat()
        except FileNotFoundError:
            return {}
        if (not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or
                (os.name == "posix" and (info.st_uid != os.geteuid() or info.st_mode & 0o077))):
            raise UnsafeCleanup("unsafe local image provenance file")
        fd = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os,"O_NONBLOCK",0))
        with os.fdopen(fd,"rb") as handle:
            actual=os.fstat(handle.fileno())
            if (not os.path.samestat(info,actual) or not stat.S_ISREG(actual.st_mode) or actual.st_nlink!=1 or
                    (os.name=="posix" and (actual.st_uid!=os.geteuid() or actual.st_mode & 0o077))):
                raise UnsafeCleanup("local image provenance changed")
            raw=handle.read(MAX_PROVENANCE+1)
        if len(raw)>MAX_PROVENANCE:
            raise UnsafeCleanup("oversized local image provenance")
        def unique(pairs):
            obj={}
            for key,value in pairs:
                if key in obj: raise UnsafeCleanup("duplicate local image provenance key")
                obj[key]=value
            return obj
        data=json.loads(raw,object_pairs_hook=unique)
        if not isinstance(data,dict) or len(data)>MAX_PROVENANCE_ENTRIES:
            raise UnsafeCleanup("invalid local image provenance")
        for ref,row in data.items():
            if (not CANONICAL.fullmatch(ref) or not isinstance(row,dict) or set(row)!={"id","tagTime"} or
                    not isinstance(row["id"],str) or not IMAGE_ID.fullmatch(row["id"]) or
                    not isinstance(row["tagTime"],str) or not TAG_TIME.fullmatch(row["tagTime"])):
                raise UnsafeCleanup("invalid local image provenance entry")
        return data
    except (OSError,ValueError,TypeError) as error:
        raise UnsafeCleanup("unreadable local image provenance") from error


def write_provenance(root, entries, previous):
    if read_provenance(root)!=previous:
        raise UnsafeCleanup("local image provenance changed")
    raw=(json.dumps(entries,sort_keys=True,separators=(",",":"))+"\n").encode()
    if len(entries)>MAX_PROVENANCE_ENTRIES or len(raw)>MAX_PROVENANCE:
        raise UnsafeCleanup("local image provenance capacity reached")
    fd,temp=tempfile.mkstemp(prefix=".phara-local-image.",dir=root)
    try:
        with os.fdopen(fd,"wb") as stream:
            stream.write(raw);stream.flush();os.fsync(stream.fileno())
        os.replace(temp,root/PROVENANCE)
        if os.name=="posix":
            directory=os.open(root,os.O_RDONLY|getattr(os,"O_DIRECTORY",0))
            try:os.fsync(directory)
            finally:os.close(directory)
    except OSError as error:
        raise UnsafeCleanup("local image provenance write failed") from error
    finally:
        try:os.unlink(temp)
        except FileNotFoundError:pass


def local_manifest_evidence(run, ref, expected, aliases, digests):
    """Corroborate the exact own manifest alias; provenance is separate."""
    if not CANONICAL.fullmatch(ref) or set(aliases) != {ref}:
        return None
    repo, revision = ref.split(":", 1)
    if digests != [repo + "@" + expected]:
        return None
    try:
        driver = json.loads(run("info", "--format", "{{json .DriverStatus}}"))
        if (not isinstance(driver, list) or not all(isinstance(item,list) and len(item)==2 and
                all(isinstance(value,str) for value in item) for item in driver) or
                [value for key,value in driver if key=="driver-type"] != ["io.containerd.snapshotter.v1"]):
            return None
        descriptor = json.loads(run("image", "inspect", "--format", "{{json .Descriptor}}", "--", ref))
        if not (isinstance(descriptor, dict) and descriptor.get("digest") == expected and
                descriptor.get("mediaType") == "application/vnd.oci.image.manifest.v1+json" and
                type(descriptor.get("size")) is int and 0 < descriptor["size"] <= 1048576 and
                descriptor.get("annotations") == {"io.containerd.image.name": "docker.io/library/" + ref,
                                                  "org.opencontainers.image.ref.name": revision}):
            return None
        tag_time=json.loads(run("image","inspect","--format","{{json .Metadata.LastTagTime}}","--",ref))
        if not isinstance(tag_time,str) or not TAG_TIME.fullmatch(tag_time):
            return None
        return {"id":expected,"tagTime":tag_time}
    except (ValueError, TypeError, UnsafeCleanup):
        return None


def load_and_record(root,stage,commit,receipt_sha,verifier,runner=subprocess.run,run=docker):
    """Execute the unchanged strict verifier; record only actual successful loads.

    The caller holds the deployment lock and has authenticated the receipt SHA
    independently. The verifier still checks archive hashes, both image identities
    and final state. A reused or unrecorded tag cannot gain local provenance.
    """
    receipt=stage/"phara-deploy-identities.json"
    with receipt.open("rb") as stream:raw=stream.read(1048577)
    if len(raw)>1048576 or not IMAGE_ID.fullmatch("sha256:"+receipt_sha) or hashlib.sha256(raw).hexdigest()!=receipt_sha:
        raise UnsafeCleanup("deployment identity receipt mismatch")
    loaded=set()
    expected_paths={str(stage/name):kind for kind,name in verifier.ARCHIVES.items()}
    def observe(args,**kwargs):
        result=runner(args,**kwargs)
        if (result.returncode==0 and len(args)==5 and args[:4]==["docker","image","load","--input"] and
                args[4] in expected_paths):
            loaded.add(expected_paths[args[4]])
        return result
    verifier.ensure(stage,commit,observe)
    if not loaded:return
    try:
        with receipt.open("rb") as stream:after=stream.read(1048577)
        if after!=raw:raise UnsafeCleanup("deployment identity receipt changed")
        rows=json.loads(raw)["images"]
        previous=read_provenance(root);entries=dict(previous)
        for kind in loaded:
            record=rows[kind];manifest=record["manifest"];ref=record["tag"]
            if manifest is None:continue
            expected=manifest["digest"]
            tags,digests=tag_aliases(run,ref,expected)
            evidence=local_manifest_evidence(run,ref,expected,tags,digests)
            if evidence is not None:entries[ref]=evidence
        if entries!=previous:write_provenance(root,entries,previous)
    except (OSError,ValueError,TypeError,KeyError,UnsafeCleanup):
        print("Warning: local image load provenance unavailable; digest aliases remain protected.",file=sys.stderr)


def tag_aliases(run, ref, expected):
    fields = run("image", "inspect", "--format", "{{.Id}}\t{{json .RepoTags}}\t{{json .RepoDigests}}", "--", ref).strip().split("\t")
    try:
        if len(fields) != 3 or fields[0] != expected:
            raise ValueError()
        tags = json.loads(fields[1]); digests = json.loads(fields[2])
        if not isinstance(tags, list) or not all(isinstance(item, str) for item in tags) or ref not in tags or len(set(tags)) != len(tags):
            raise ValueError()
        if digests is not None and (not isinstance(digests, list) or not all(isinstance(item, str) for item in digests)):
            raise ValueError()
        return set(tags), digests or []
    except (ValueError, TypeError) as error:
        raise UnsafeCleanup("ambiguous image aliases") from error


def inspected_tag(run,ref,expected,provenance=None):
    tags,digests=tag_aliases(run,ref,expected)
    record=(provenance or {}).get(ref)
    generated=record is not None and record==local_manifest_evidence(run,ref,expected,tags,digests)
    return tags,bool(digests) and not generated


def protected_images(run, refs, current, expected=None):
    used = containers(run)
    configured = {ref: image_id(run, ref) for ref in refs}
    if configured[current] not in used or (expected is not None and configured != expected):
        raise UnsafeCleanup("active/configured image identity changed")
    return used | set(configured.values()), configured


def prune(commit, root, run, environ):
    """Complete read-only preflight, then remove exact old tags without force/pruning parents."""
    removed = 0
    try:
        if not COMMIT.fullmatch(commit):
            raise UnsafeCleanup("invalid deployed revision")
        current = f"phara:{commit}"
        refs = configured_refs(root, commit, environ)
        try:provenance=read_provenance(root)
        except UnsafeCleanup:provenance={}
        keep = refs | {current, f"phara-backup:{commit}"}
        tags, protected = listed_images(run)
        used, configured = protected_images(run, refs, current)
        protected.update(used)
        if tags.get(current) != configured[current]:
            raise UnsafeCleanup("committed image is not the inspected tag")
        for ref, iid in tags.items():
            if ref in keep:
                protected.add(iid)
        candidates = []
        for ref, iid in sorted(tags.items()):
            if not CANONICAL.fullmatch(ref) or iid in protected:
                continue
            aliases, digests = inspected_tag(run, ref, iid, provenance)
            if aliases != {tag for tag, identity in tags.items() if identity == iid}:
                raise UnsafeCleanup("image alias list changed")
            if digests or any(not CANONICAL.fullmatch(alias) or alias in keep for alias in aliases):
                protected.add(iid)
            else:
                candidates.append((ref, iid))
        # Every candidate was fully inspected above before any deletion. Recheck
        # live container IDs, configured references and alias identity before each
        # non-forced removal; Docker itself refuses deletion of in-use images.
        for ref, iid in candidates:
            if iid in protected:
                continue
            if configured_refs(root, commit, environ) != refs:
                raise UnsafeCleanup("image configuration changed during cleanup")
            used, _ = protected_images(run, refs, current, configured)
            if iid in used:
                continue
            aliases, digests = inspected_tag(run, ref, iid, provenance)
            if digests or any(not CANONICAL.fullmatch(alias) or alias in keep for alias in aliases):
                continue
            if ref in provenance:
                # Consume the exact proof before deleting the tag. A crash or
                # later external re-pull cannot resurrect this permission.
                updated=dict(provenance);del updated[ref];write_provenance(root,updated,provenance);provenance=updated
            run("image", "rm", "--no-prune", "--", ref)
            removed += 1
    except UnsafeCleanup as error:
        return removed, str(error)
    return removed, None


def free_bytes(run):
    try:
        root = Path(run("info", "--format", "{{.DockerRootDir}}").strip())
        if not root.is_absolute():
            return None
        statfs = os.statvfs(root)
        return statfs.f_bavail * statfs.f_frsize
    except (OSError, ValueError, UnsafeCleanup):
        return None


def inherited_lock():
    # The child inherits the open-file description already locked by vps.sh.
    # Refuse standalone execution or an unrelated lock file descriptor.
    import fcntl
    info = Path(".deploy.lock").lstat()
    fd = os.fstat(9)
    if not stat.S_ISREG(info.st_mode) or not os.path.samestat(info, fd):
        raise UnsafeCleanup("deployment lock not inherited")
    fcntl.flock(9, fcntl.LOCK_EX | fcntl.LOCK_NB)


def main():
    try:
        if len(sys.argv) not in (2,5):
            raise UnsafeCleanup("expected deployed revision")
        inherited_lock()
        if len(sys.argv)==5:
            if sys.argv[1]!="ensure-local" or not COMMIT.fullmatch(sys.argv[3]):
                raise UnsafeCleanup("invalid local image load arguments")
            stage=Path(sys.argv[2])
            spec=importlib.util.spec_from_file_location("verified_images",stage/"deploy/verify-deploy-images.py")
            verifier=importlib.util.module_from_spec(spec);spec.loader.exec_module(verifier)
            try:
                load_and_record(Path("."),stage,sys.argv[3],sys.argv[4],verifier)
            except (verifier.Invalid, UnsafeCleanup, OSError, ValueError, TypeError, KeyError, subprocess.SubprocessError) as error:
                print("Deployment image identity refused: "+(str(error) if isinstance(error,(verifier.Invalid,UnsafeCleanup)) else "invalid or unavailable input"),file=sys.stderr)
                return 1
            return 0
    except (OSError, ImportError, UnsafeCleanup):
        print("Phara image cleanup skipped: deployment lock unavailable.", file=sys.stderr)
        return 1
    before = free_bytes(docker)
    removed, error = prune(sys.argv[1], Path("."), docker, os.environ)
    after = free_bytes(docker)
    delta = "unavailable" if before is None or after is None else f"{after-before:+d} bytes"
    print(f"Phara image cleanup: removed {removed} obsolete tags; observed Docker filesystem free-space change: {delta}.")
    if error:
        print(f"Phara image cleanup stopped safely: {error}.", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
