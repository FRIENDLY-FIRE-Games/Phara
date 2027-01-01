"""Real Linux process/SQLite fixture; only owned temporary synthetic records."""
import importlib.util
import multiprocessing as mp
import os
import shutil
import sqlite3
import sys
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

MODULE = Path(__file__).with_name("client-cache-recovery-anchor-fixture.py")
spec = importlib.util.spec_from_file_location("recovery_anchor_fixture", MODULE)
fixture = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = fixture
spec.loader.exec_module(fixture)
Anchor, Echo, Refused, LockedFixture = fixture.Anchor, fixture.Echo, fixture.Refused, fixture.LockedFixture
echoes, fresh, admit = fixture.echoes, fixture.fresh, fixture.admit

CTX = mp.get_context("fork")


def dbwrite(path, echo):
    with closing(sqlite3.connect(path)) as db, db:
        db.execute("CREATE TABLE IF NOT EXISTS binding (service, scope, incarnation, generation, lineage)")
        db.execute("DELETE FROM binding")
        db.execute("INSERT INTO binding VALUES (?, ?, ?, ?, ?)",
                   (echo.service, echo.scope, echo.incarnation, echo.generation, echo.lineage))


def dbread(path):
    # Never create or silently initialize a missing fixture database.
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("SELECT service,scope,incarnation,generation,lineage FROM binding").fetchall()
        if len(rows) != 1:
            raise Refused("fixture echo unavailable")
        return Echo(*rows[0])


def process_attempt(root, expected, pipe):
    try:
        with LockedFixture(root) as lock:
            pipe.send(("began", lock.begin(expected)))
    except Refused:
        pipe.send(("refused", None))
    finally:
        pipe.close()


def process_crash(root, expected, fault_stage):
    def fault(stage):
        if stage == fault_stage:
            os._exit(73)
    with LockedFixture(root) as lock:
        lock.begin(expected, fault=fault)
    os._exit(74)


def process_activation_crash(root, expected, fault_stage):
    def fault(stage):
        if stage == fault_stage:
            os._exit(73)
    with LockedFixture(root) as lock:
        actual = tuple(dbread(root / name) for name in ("workspace.db", "messenger.db"))
        lock.activate(expected, actual, fault=fault)
    os._exit(74)


@unittest.skipUnless(sys.platform == "linux", "actual Linux POSIX fixture required")
class AnchorFixtureTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="phara-recovery-fixture-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.ws, self.ms = self.root / "workspace.db", self.root / "messenger.db"
        self.anchorfile = self.root / "authority" / fixture.ANCHOR
        self.lockfile = self.root / "authority" / fixture.LOCK
        with LockedFixture(self.root, genesis=True) as lock:
            pending = lock.bootstrap(fresh(), fresh())
            self.write(pending)
            self.active = lock.activate(pending, self.read())
        self.witness = self.active

    def write(self, anchor):
        for path, echo in zip((self.ws, self.ms), echoes(anchor)):
            dbwrite(path, echo)

    def read(self):
        return dbread(self.ws), dbread(self.ms)

    def admitted(self):
        return admit(self.root, self.read, lambda: self.witness)

    def assert_anchor(self, expected):
        with LockedFixture(self.root) as lock:
            self.assertEqual(lock.read(), expected)

    def child(self, target, args):
        proc = CTX.Process(target=target, args=args)
        proc.start()
        self.addCleanup(lambda: self.stop(proc))
        return proc

    @staticmethod
    def stop(proc):
        if proc.is_alive():
            proc.kill()
        proc.join(5)

    def result(self, proc, pipe):
        self.assertTrue(pipe.poll(5))
        value = pipe.recv()
        proc.join(5)
        self.assertEqual(proc.exitcode, 0)
        pipe.close()
        return value

    def test_exact_fresh_witness_and_echoes_twice(self):
        self.assertTrue(self.admitted())
        self.witness = None
        self.assertFalse(self.admitted())
        self.witness = self.active
        count = 0

        def changed():
            nonlocal count
            count += 1
            return self.active if count == 1 else None
        self.assertFalse(admit(self.root, self.read, changed))
        count = 0

        def changed_echo():
            nonlocal count
            count += 1
            correct = self.read()
            return correct if count == 1 else correct[::-1]
        self.assertFalse(admit(self.root, changed_echo, lambda: self.active))
        self.assertTrue(self.admitted())

        def unavailable():
            raise sqlite3.OperationalError("synthetic adapter outage")
        self.assertFalse(admit(self.root, unavailable, lambda: self.active))
        self.assertFalse(admit(self.root, self.read, unavailable))
        self.ms.unlink()
        self.assertFalse(self.admitted())
        self.assertFalse(self.ms.exists())

    def test_real_process_lock_cas_and_stale_worker(self):
        # The same stable lock protects the entire simulated restore window, not
        # just the rename. Competing process cannot activate even matching old CAS.
        recv, send = CTX.Pipe(False)
        with LockedFixture(self.root) as lock:
            pending = lock.begin(self.active)
            proc = self.child(process_attempt, (self.root, pending, send))
            send.close()
            self.assertEqual(self.result(proc, recv), ("refused", None))
            self.write(pending)
            active = lock.activate(pending, self.read())
        self.witness = active
        self.assertTrue(self.admitted())
        # Two actual independent processes race using the exact same active CAS.
        pairs = [CTX.Pipe(False), CTX.Pipe(False)]
        procs = [self.child(process_attempt, (self.root, active, pair[1])) for pair in pairs]
        for _, send in pairs:
            send.close()
        results = [self.result(proc, pair[0]) for proc, pair in zip(procs, pairs)]
        self.assertEqual(sorted(r[0] for r in results), ["began", "refused"])
        newest = next(r[1] for r in results if r[0] == "began")
        self.assertFalse(self.admitted())
        with LockedFixture(self.root) as lock:
            self.assertEqual(lock.read(), newest)
            with self.assertRaises(Refused):
                lock.activate(pending, echoes(pending))
            with self.assertRaises(Refused):
                lock.begin(active)
            superseding = lock.begin(newest)
            self.assertEqual(superseding.generation, newest.generation + 1)
            with self.assertRaises(Refused):
                lock.activate(newest, echoes(newest))

    def test_actual_interrupted_process_writes(self):
        active = self.active
        for stage in ("after-write", "after-file-fsync", "after-rename", "after-directory-fsync"):
            with self.subTest(stage=stage):
                proc = self.child(process_crash, (self.root, active, stage))
                proc.join(5)
                self.assertEqual(proc.exitcode, 73)
                with LockedFixture(self.root) as lock:
                    observed = lock.read()
                    if stage in ("after-write", "after-file-fsync"):
                        # No restore is permitted until durable begin completes.
                        self.assertEqual(observed, active)
                    else:
                        # Process death is not a physical power-cut model.
                        self.assertEqual(observed.phase, "pending")
                        self.assertEqual(observed.generation, active.generation + 1)
                        self.assertFalse(admit(self.root, self.read, lambda: self.witness))
                    pending = lock.begin(observed)
                    self.write(pending)
                    active = lock.activate(pending, self.read())
                self.witness = active
                self.assertTrue(self.admitted())

    def test_activation_crash_before_commit_ack_refuses_without_fresh_witness(self):
        for stage in ("after-write", "after-file-fsync", "after-rename", "after-directory-fsync"):
            with self.subTest(stage=stage):
                with LockedFixture(self.root) as lock:
                    pending = lock.begin(self.active)
                    self.write(pending)
                self.assertFalse(self.admitted())
                proc = self.child(process_activation_crash, (self.root, pending, stage))
                proc.join(5)
                self.assertEqual(proc.exitcode, 73)
                # The child never returned a durable acknowledged transition.
                # Even if the local ACTIVE rename survived process death, the
                # independently current witness did not commit this transition.
                self.assertFalse(self.admitted())
                with LockedFixture(self.root) as lock:
                    observed = lock.read()
                    self.assertEqual(observed.phase, "pending" if stage in ("after-write", "after-file-fsync") else "active")
                    fresh_pending = lock.begin(observed)
                    self.write(fresh_pending)
                    self.active = lock.activate(fresh_pending, self.read())
                self.witness = self.active
                self.assertTrue(self.admitted())

    def test_disposable_two_database_restore_and_external_highwater(self):
        # Real SQLite snapshots in the owned fixture, not production PostgreSQL
        # or a Phara backup. Both DBs use independent physical files.
        snapshots = [self.root / "old-workspace.db", self.root / "old-messenger.db"]
        for src, dst in zip((self.ws, self.ms), snapshots):
            with closing(sqlite3.connect(src)) as source, closing(sqlite3.connect(dst)) as target:
                source.backup(target)
        old_file = self.anchorfile.read_bytes()
        with LockedFixture(self.root) as lock:
            pending = lock.begin(self.active)
            self.write(pending)
            # Restore just one old DB: mixed echoes cannot activate.
            shutil.copyfile(snapshots[0], self.ws)
            with self.assertRaises(Refused):
                lock.activate(pending, self.read())
            self.write(pending)
            new = lock.activate(pending, self.read())
        self.witness = new
        self.assertTrue(self.admitted())
        for src, dst in zip(snapshots, (self.ws, self.ms)):
            shutil.copyfile(src, dst)
            self.assertFalse(self.admitted())  # mixed then both old
        # Simulate hostile full-host rollback of the anchor itself (outside
        # supported same-host trust model); independently fresh witness rejects.
        self.anchorfile.write_bytes(old_file)
        self.assertFalse(self.admitted())
        self.witness = None
        self.assertFalse(self.admitted())
        # Explicitly document irreducible limitation: a rolled-back witness
        # would agree; this is precisely why external continuity is mandatory.
        self.witness = self.active
        self.assertTrue(self.admitted())

    def test_missing_corrupt_foreign_and_unsafe_permissions_refuse(self):
        raw = self.anchorfile.read_bytes()
        for bad in (b"", b"{}", raw + b"\n", b"x" * (fixture.MAX_BYTES + 1),
                    raw.replace(b'"schema":1', b'"schema":1,"schema":1')):
            self.anchorfile.write_bytes(bad)
            self.assertFalse(self.admitted())
        self.anchorfile.write_bytes(raw)
        self.anchorfile.chmod(0o644)
        self.assertFalse(self.admitted())
        self.anchorfile.chmod(0o600)
        self.anchorfile.unlink()
        self.assertFalse(self.admitted())
        self.assertFalse(self.anchorfile.exists())
        foreign = self.root / "foreign"
        foreign.write_bytes(raw)
        foreign.chmod(0o600)
        self.anchorfile.symlink_to(foreign)
        self.assertFalse(self.admitted())
        self.anchorfile.unlink()
        os.link(foreign, self.anchorfile)
        self.assertFalse(self.admitted())
        self.anchorfile.unlink()
        self.anchorfile.write_bytes(raw)
        self.anchorfile.chmod(0o600)
        self.assertTrue(self.admitted())
        self.lockfile.unlink()
        self.assertFalse(self.admitted())
        self.assertFalse(self.lockfile.exists())

    def test_unsafe_lock_or_directory_replacement_refuses(self):
        self.lockfile.chmod(0o644)
        self.assertFalse(self.admitted())
        self.lockfile.chmod(0o600)
        authority = self.lockfile.parent
        authority.chmod(0o755)
        self.assertFalse(self.admitted())
        authority.chmod(0o700)
        with LockedFixture(self.root) as lock:
            # This models a privileged local boundary violation, not something a
            # compliant worker is allowed to perform. The old fd cannot
            # silently turn into authority for a replaced lock pathname.
            self.lockfile.unlink()
            self.lockfile.write_bytes(b"")
            self.lockfile.chmod(0o600)
            with self.assertRaises((Refused, OSError)):
                lock.read()
        # A malicious privileged actor who can rewrite the authority directory
        # is beyond the filesystem primitive's trust boundary; do not activate.
        self.witness = None
        self.assertFalse(self.admitted())

    def test_wrong_echo_epoch_scope_and_generation_exhaustion(self):
        current = self.read()
        for field, value in (("generation", True), ("generation", self.active.generation + 1),
                             ("scope", fresh()), ("incarnation", fresh()), ("lineage", fresh()),
                             ("service", "messenger")):
            item = current[0]
            modified = Echo(**{**item.__dict__, field: value})
            self.assertFalse(admit(self.root, lambda: (modified, current[1]), lambda: self.active))
        exhausted = Anchor(**{**self.active.__dict__, "generation": fixture.MAX_GENERATION})
        self.anchorfile.write_bytes(exhausted.encode())
        with LockedFixture(self.root) as lock, self.assertRaises(Refused):
            lock.begin(exhausted)


if __name__ == "__main__":
    unittest.main(verbosity=2)
