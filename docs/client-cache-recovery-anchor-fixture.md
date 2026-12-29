# Test-only recovery anchor filesystem primitive

Local follow-up to the recovery provider review; no production implementation,
filesystem path, deployment, actual backup/restore, schema or cache activation.
The prior PR169 exact candidate is intentionally unchanged. Files in this
slice are `deploy/load/client-cache-recovery-anchor-fixture.py` and
`deploy/load/test-client-cache-recovery-anchor-fixture.py`.

## Bounded supported environment

Actual test: Ubuntu WSL2 Linux, Python 3.10, `findmnt -T /tmp -no FSTYPE,TARGET`
reported ext4 on the root filesystem. Only an explicitly owned 0700 newly
created fixture directory with an exact `phara-recovery-fixture-*` basename
under the system temporary directory is accepted; unsupported or unknown
filesystem types (including tmpfs, overlay, network and Windows filesystems)
deny. The test scripts live in the project worktree, but the test state does
not live on the Windows drive. No production service or database touched,
no installation, backup archive or remote call. The actual ext4 filesystem
operations ran through WSL2; this proves process-level behavior only, not a
particular physical disk/controller power-loss guarantee or real VPS setup.

The host-owned state-machine primitive holds one stable exclusive POSIX inode
flock for the full attempted fixture operation. It checks ownership, strict
0700/0600 permission, no-follow path opens, regular single-link files, same
device, stable directory/lock inode and bounded canonical JSON. Explicit
genesis starts pending and refuses pre-existing state; ordinary open never
creates a missing lock/anchor. The exact expected record is compared before
each transition, including a recheck just before atomic same-directory rename.
Write to a unique exclusively created stage file, fsync the stage, atomic
replace, fsync directory, exact readback. Interrupted writes cannot advance
through the API; no previous active state is relabeled, generation reused,
or stale attempt allowed to activate. A pending attempt can be superseded
with a strictly newer pending generation and entirely new lineages. This is
a test-only API; the `activate` operation models **file state only**, not
successful service recovery or user authorization.

The separate `admit` boundary requires two fresh observations of a synthetic
independent exact ACTIVE witness and both service echoes, while holding the
stable lock; missing witness, changed observation, malformed or wrong echo,
scope, incarnation, generation or service deny, including adapter exceptions.
No bytes, user record, token, grant, private display or privileged operation
are actually returned. Real independently durable external witness does not
exist in this fixture and cannot be supplied by a renderer or client.
Two separate real SQLite files hold only synthetic DB echo rows; their
one/both restored snapshots are physically separate from the authority
directory. They are **not PostgreSQL, actual Phara data, or actual service
backup artifacts**.

## Actual local acceptance

Run on Linux ext4 only:

    PYTHONDONTWRITEBYTECODE=1 python3 deploy/load/test-client-cache-recovery-anchor-fixture.py

Verified 8/8 PASS (3.536s) in WSL2 ext4; controlled synthetic records and
actual independent processes (fork), exclusive lock/CAS competition and stale
workers. Assertions cover:

- successful explicit pending genesis, active exact same-generation witness
  and independent fresh double-echo checks;
- two concurrent processes, one successful compare-and-swap, stale writer
  rejection, stable lock across the entire restore interval, superseding
  attempt refuses earlier activation;
- abrupt process exit at four distinct write checkpoints in both BEGIN and
  ACTIVE transitions (after write, file fsync, rename, directory fsync);
  before rename old file remains, after rename a fresh local state may
  survive but no unacknowledged activation admits against old witness;
- actual independent SQLite snapshot copies restoring only one or both DBs;
  mixed/old echoes deny while independently current anchor remains;
- explicit whole-host rollback simulation: copied old local anchor plus
  both old DBs is denied by a still-current independent witness and absent
  witness. If the witness itself is maliciously rewound too, all values
  agree: **local-only protection cannot detect this.** The deliberately
  positive limiting test is evidence against claiming otherwise.
- malformed, duplicate-key, oversized, missing, symlink, hard-link, unsafe
  permission and replaced lock pathname denial; distinct scope/service/
  incarnation/epoch and generation exhaustion; DB/witness failure denial.

Process death is not a real crash of the disk, OS, controller, filesystem or
VPS. The trusted root/authority directory must never be writable or replaceable
by untrusted restore/deploy/runtime workers; Linux flock is advisory and does
not prevent a malicious privileged bypass. A failed fsync or ambiguous durable
readback must never restore the gate; independent external witness must be
advanced only after proven durable commit. Stage remnants after abrupt process
exit remain bounded to the owned temporary test root, which the test harness
automatically cleans. This fixture has no production garbage-collection
routine or security-key management.

## Remaining gates

No implementation or activation of real external monotone proof, actual
deployment lock/routing, role/privilege separation, cross-service PostgreSQL
echo migration, approved coordinated recovery, old cookie/capability/session
invalidation or post-backup revocation/deletion/hide history reconciliation.
These remain explicit blockers. Test physical crash/durability contract on
the actual supported host/storage stack and independent hosted Linux runner,
then real isolated PostgreSQL restores, independently current external proof
with host-loss/rebootstrap and old-host lockout, and packaged Windows/Android
user-entry cold-start privacy/performance. A host-wide disk/image/memory
rewind may also rewind local anchor and boot state; it needs independently
trusted non-rewound authority or reviewed external rebootstrap, never auto
registration or restored file trust. Production private persist/grants are OFF.
