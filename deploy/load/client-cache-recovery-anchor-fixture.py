"""TEST ONLY: bounded Linux fixture for a DB-restore recovery anchor.

No production path, service, CLI, bootstrap, real external witness or receipt.
No claim of power-loss/whole-host rollback protection. The independent
witness is synthetic input; the trusted provider is a separate future gate.
"""
from __future__ import annotations

import fcntl
import json
import os
import re
import stat
import subprocess
import sys
import tempfile
import uuid
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Callable

MAX_GENERATION = (1 << 53) - 1
MAX_BYTES = 4096
ANCHOR = "anchor-v1.json"
LOCK = "recovery.lock"
FLAGS = os.O_CLOEXEC | os.O_NOFOLLOW


class Refused(Exception):
    """Fixed redacted fixture refusal."""


def require(ok: bool) -> None:
    if not ok:
        raise Refused("recovery fixture unavailable")


def fresh() -> str:
    return str(uuid.uuid4())


def valid_id(value: object) -> bool:
    try:
        return isinstance(value, str) and str(uuid.UUID(value)) == value and uuid.UUID(value).int != 0
    except (ValueError, AttributeError):
        return False


@dataclass(frozen=True)
class Anchor:
    schema: int
    scope: str
    incarnation: str
    generation: int
    phase: str
    workspace: str
    messenger: str
    attempt: str

    def valid(self) -> bool:
        ids = (self.scope, self.incarnation, self.workspace, self.messenger, self.attempt)
        return (
            type(self.schema) is int and self.schema == 1
            and type(self.generation) is int and 1 <= self.generation <= MAX_GENERATION
            and self.phase in ("pending", "active")
            and all(valid_id(x) for x in ids) and len(set(ids)) == len(ids)
        )

    def encode(self) -> bytes:
        require(self.valid())
        return (json.dumps(asdict(self), sort_keys=True, separators=(",", ":"), ensure_ascii=True) + "\n").encode("ascii")

    @classmethod
    def decode(cls, raw: bytes) -> Anchor:
        try:
            require(0 < len(raw) <= MAX_BYTES)
            anchor = cls(**json.loads(raw))
            require(anchor.valid() and anchor.encode() == raw)
            return anchor
        except (TypeError, ValueError, UnicodeError, RecursionError):
            raise Refused("recovery fixture unavailable") from None


@dataclass(frozen=True)
class Echo:
    service: str
    scope: str
    incarnation: str
    generation: int
    lineage: str


def echoes(anchor: Anchor) -> tuple[Echo, Echo]:
    return (
        Echo("workspace", anchor.scope, anchor.incarnation, anchor.generation, anchor.workspace),
        Echo("messenger", anchor.scope, anchor.incarnation, anchor.generation, anchor.messenger),
    )


def matches(anchor: Anchor, actual: tuple[Echo, Echo]) -> bool:
    # Explicit strict types: bool/int equivalence must not authorize an echo.
    return type(actual) is tuple and len(actual) == 2 and all(
        type(item) is Echo and type(item.generation) is int and item == expected
        for item, expected in zip(actual, echoes(anchor))
    )


def owned_dir(path: Path) -> int:
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | FLAGS)
    try:
        info = os.fstat(fd)
        require(stat.S_ISDIR(info.st_mode) and info.st_uid == os.geteuid()
                and stat.S_IMODE(info.st_mode) == 0o700)
        return fd
    except BaseException:
        os.close(fd)
        raise


def same_inode(a: os.stat_result, b: os.stat_result) -> bool:
    return (a.st_dev, a.st_ino) == (b.st_dev, b.st_ino)


def owned_file(fd: int, directory: int) -> os.stat_result:
    info = os.fstat(fd)
    require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1
            and info.st_uid == os.geteuid() and stat.S_IMODE(info.st_mode) == 0o600
            and info.st_dev == os.fstat(directory).st_dev)
    return info


class LockedFixture:
    """Holds the stable exclusive inode lock for the entire fixture transition.

    This is test-only; there are no database, routing, authorization or
    credential-writing privileges here. Untrusted processes must never have
    host authority-directory access in a real implementation.
    """

    def __init__(self, root: Path, *, genesis: bool = False):
        require(sys.platform == "linux")
        # Only an explicitly owned fresh test root under the OS temp directory.
        root = Path(root)
        base = Path(tempfile.gettempdir()).resolve(strict=True)
        require(root.is_absolute() and root.parent == base
                and re.fullmatch(r"phara-recovery-fixture-[a-zA-Z0-9_]{8}", root.name) is not None
                and root == root.resolve(strict=True))
        # Narrow supported test filesystem only. Do not silently substitute
        # tmpfs, overlay, SMB/NFS, Windows mounts or an unknown durability model.
        try:
            fs = subprocess.check_output(
                ["/usr/bin/findmnt", "--noheadings", "--output", "FSTYPE", "--target", str(root)],
                timeout=3, stderr=subprocess.DEVNULL,
            ).strip()
            require(fs == b"ext4")
        except (OSError, subprocess.SubprocessError):
            raise Refused("recovery fixture unavailable") from None
        self.root, self.genesis = root, genesis
        self.root_fd = self.dir_fd = self.lock_fd = -1

    def __enter__(self) -> LockedFixture:
        try:
            self.root_fd = owned_dir(self.root)
            if self.genesis:
                # Explicit genesis only. Existing directory or lock is refusal.
                os.mkdir("authority", 0o700, dir_fd=self.root_fd)
                os.fsync(self.root_fd)
            self.dir_fd = os.open("authority", os.O_RDONLY | os.O_DIRECTORY | FLAGS, dir_fd=self.root_fd)
            info = os.fstat(self.dir_fd)
            require(info.st_uid == os.geteuid() and stat.S_IMODE(info.st_mode) == 0o700
                    and info.st_dev == os.fstat(self.root_fd).st_dev)
            flags = os.O_RDWR | FLAGS
            if self.genesis:
                flags |= os.O_CREAT | os.O_EXCL
            self.lock_fd = os.open(LOCK, flags, 0o600, dir_fd=self.dir_fd)
            owned_file(self.lock_fd, self.dir_fd)
            fcntl.flock(self.lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            self._stable()
            if self.genesis:
                os.fsync(self.lock_fd)
                os.fsync(self.dir_fd)
            return self
        except (OSError, Refused, ValueError):
            self.__exit__(None, None, None)
            raise Refused("recovery fixture unavailable") from None

    def __exit__(self, *_: object) -> None:
        # Keep the lock held until all operations and file descriptions close.
        for fd in (self.dir_fd, self.root_fd, self.lock_fd):
            if fd >= 0:
                os.close(fd)
        self.root_fd = self.dir_fd = self.lock_fd = -1

    def _stable(self) -> None:
        require(min(self.root_fd, self.dir_fd, self.lock_fd) >= 0)
        for fd in (self.root_fd, self.dir_fd):
            info = os.fstat(fd)
            require(stat.S_ISDIR(info.st_mode) and info.st_uid == os.geteuid()
                    and stat.S_IMODE(info.st_mode) == 0o700)
        require(same_inode(os.fstat(self.root_fd), os.stat(self.root, follow_symlinks=False)))
        require(same_inode(os.fstat(self.dir_fd), os.stat("authority", dir_fd=self.root_fd, follow_symlinks=False)))
        require(same_inode(owned_file(self.lock_fd, self.dir_fd),
                           os.stat(LOCK, dir_fd=self.dir_fd, follow_symlinks=False)))

    def read(self) -> Anchor:
        try:
            self._stable()
            fd = os.open(ANCHOR, os.O_RDONLY | FLAGS, dir_fd=self.dir_fd)
            try:
                info = owned_file(fd, self.dir_fd)
                require(0 < info.st_size <= MAX_BYTES)
                raw = b""
                while len(raw) <= MAX_BYTES:
                    chunk = os.read(fd, MAX_BYTES + 1 - len(raw))
                    if not chunk:
                        break
                    raw += chunk
                require(len(raw) == info.st_size
                        and same_inode(info, os.stat(ANCHOR, dir_fd=self.dir_fd, follow_symlinks=False)))
                self._stable()
                return Anchor.decode(raw)
            finally:
                os.close(fd)
        except (OSError, Refused, ValueError):
            raise Refused("recovery fixture unavailable") from None

    def _commit(self, expected: Anchor | None, desired: Anchor,
                fault: Callable[[str], None] = lambda _: None) -> Anchor:
        require(desired.valid())
        if expected is None:
            require(self.genesis)
            try:
                os.stat(ANCHOR, dir_fd=self.dir_fd, follow_symlinks=False)
            except FileNotFoundError:
                pass
            else:
                raise Refused("recovery fixture unavailable")
        else:
            require(self.read() == expected)
        self._stable()
        stage = ".stage-" + fresh()
        fd = -1
        renamed = False
        try:
            fd = os.open(stage, os.O_CREAT | os.O_EXCL | os.O_WRONLY | FLAGS, 0o600, dir_fd=self.dir_fd)
            owned_file(fd, self.dir_fd)
            raw = desired.encode()
            n = 0
            while n < len(raw):
                written = os.write(fd, raw[n:])
                require(written > 0)
                n += written
            fault("after-write")
            os.fsync(fd)
            fault("after-file-fsync")
            self._stable()
            if expected is not None:
                require(self.read() == expected)
            os.replace(stage, ANCHOR, src_dir_fd=self.dir_fd, dst_dir_fd=self.dir_fd)
            renamed = True
            fault("after-rename")
            os.fsync(self.dir_fd)
            fault("after-directory-fsync")
            require(self.read() == desired)
            return desired
        except (OSError, Refused, ValueError):
            # No implicit repair or activation: even a successfully renamed
            # but unconfirmed state must be reconciled with independent witness.
            raise Refused("recovery fixture unavailable") from None
        finally:
            if fd >= 0:
                try:
                    if not renamed and same_inode(os.fstat(fd), os.stat(stage, dir_fd=self.dir_fd, follow_symlinks=False)):
                        os.unlink(stage, dir_fd=self.dir_fd)
                except FileNotFoundError:
                    pass
                finally:
                    os.close(fd)

    def bootstrap(self, scope: str, incarnation: str) -> Anchor:
        require(self.genesis)
        # Genesis starts pending. Even a fresh local fixture cannot self-activate.
        return self._commit(None, Anchor(1, scope, incarnation, 1, "pending", fresh(), fresh(), fresh()))

    def begin(self, expected: Anchor, *, fault: Callable[[str], None] = lambda _: None) -> Anchor:
        require(expected.valid() and expected.generation < MAX_GENERATION)
        return self._commit(expected, Anchor(1, expected.scope, expected.incarnation,
                            expected.generation + 1, "pending", fresh(), fresh(), fresh()), fault)

    def activate(self, expected: Anchor, actual: tuple[Echo, Echo], *, fault: Callable[[str], None] = lambda _: None) -> Anchor:
        # This models only the narrow file state machine. An actual coordinator
        # must independently prove session invalidation, deletion history,
        # exact target routing and real external authority before calling it.
        require(expected.phase == "pending" and matches(expected, actual))
        return self._commit(expected, Anchor(1, expected.scope, expected.incarnation,
                            expected.generation, "active", expected.workspace, expected.messenger, expected.attempt), fault)


def admit(root: Path, actual: Callable[[], tuple[Echo, Echo]], witness: Callable[[], Anchor | None]) -> bool:
    """Pure synthetic boundary; deny unless independent exact ACTIVE witness.

    The caller of production code may *not* supply its own witness. This test
    has no real external provider, no private records and no offline fallback.
    """
    try:
        with LockedFixture(root) as lock:
            first = lock.read()
            observed = witness()
            require(first.phase == "active" and type(observed) is Anchor and observed == first and matches(first, actual()))
            # Keep the same stable exclusive lock; obtain fresh independent
            # observations, not the original echo or witness objects cached here.
            actual_again = actual()
            observed_again = witness()
            return matches(first, actual_again) and type(observed_again) is Anchor and observed_again == first and lock.read() == first
    except Exception:
        # Adapter/SQLite/witness errors cannot become a positive authorization.
        return False
