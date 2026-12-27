#!/usr/bin/env python3
"""Post-commit Phara image cleanup. Only the lock-holding deploy invokes this."""
import json
import os
import re
import stat
import subprocess
import sys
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


def inspected_tag(run, ref, expected):
    fields = run("image", "inspect", "--format", "{{.Id}}\t{{json .RepoTags}}\t{{json .RepoDigests}}", "--", ref).strip().split("\t")
    try:
        if len(fields) != 3 or fields[0] != expected:
            raise ValueError()
        tags = json.loads(fields[1]); digests = json.loads(fields[2])
        if not isinstance(tags, list) or not all(isinstance(item, str) for item in tags) or ref not in tags or len(set(tags)) != len(tags):
            raise ValueError()
        if digests is not None and (not isinstance(digests, list) or not all(isinstance(item, str) for item in digests)):
            raise ValueError()
        return set(tags), bool(digests)
    except (ValueError, TypeError) as error:
        raise UnsafeCleanup("ambiguous image aliases") from error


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
            aliases, digests = inspected_tag(run, ref, iid)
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
            aliases, digests = inspected_tag(run, ref, iid)
            if digests or any(not CANONICAL.fullmatch(alias) or alias in keep for alias in aliases):
                continue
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
        if len(sys.argv) != 2:
            raise UnsafeCleanup("expected deployed revision")
        inherited_lock()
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
