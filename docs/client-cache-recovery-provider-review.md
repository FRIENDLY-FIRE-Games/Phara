# Recovery authority provider: concrete review proposal (not enabled)

Status: proposal only, not an implementation, migration, production path, backup,
restore or configuration. Candidate baseline: PR169, current-main M067 and
Messenger M009. The existing recovery-incarnation contract remains binding.
No private persistent cache or offline grant is enabled by this proposal.

## Supported threat model and explicit exclusions

Recommended first scope is **sanctioned database-only recovery** on a trusted
Linux host. The owner/root and the tiny recovery coordinator are trusted; runtime
services, backup containers, restore workers, browser/native renderer, and
any supplied backup payload are not authorities for recovery freshness.
They cannot modify, replace, mount or impersonate the authority. Restore
credentials cannot authorize anchor changes; DB owner/admin must be distinct
from the restricted runtime and backup roles. Existing Docker group membership
is effectively host root: a restore/deploy identity with general Docker access
does not satisfy that boundary. Review and prove a restricted coordinator
interface and remove equivalent privileges from untrusted operators before use.

A sanctioned restore of either DB invalidates both service lineages. This does
not detect an out-of-band DB rollback within an active generation, malicious host
root, VM snapshots, memory rewind, filesystem rollback or restored host images.
A database-only coordinator is not an external nonrollback device. Missing,
ambiguous, corrupt or rewound host authority must close the cache gate, not
self-initialize from the restored database. No offline private reads.

Whole-host loss or image recovery requires external proof and explicit trust
rebootstrap. A previous local file is insufficient proof even with a checksum
or signature. To detect full host/image rollback rather than rely on operational
discipline, require an independently administered, non-rewound authority
outside this machine. A provider must freshly attest a new unpredictable boot
challenge, scope, recovery incarnation, current generation and both service
lineages, anchored to its independently durable high-water. A copied signed
old file, self-signed new server challenge or ordinary backup inventory cannot
supply this proof. A bounded boot attestation must be re-established after
kernel boot-ID change; for VM memory snapshots that can rewind boot ID and
process state, either exclude that operation in the supported deployment model
and enforce the exclusion administratively, or require fresh external online
authority at each proof operation. If external authority is unavailable or
cannot prove continuity, the gate is OFF until reviewed external proof and
new server trust/lineages and key enrollment, with all old native cache purged.
Do not add an external provider merely to unblock development.

## Concrete host-owned provider shape to review

Proposed location, **not created**: root-owned
`/var/lib/phara-recovery-authority/anchor-v1.json` (0700 parent directory, 0600
regular file, dedicated local non-DB filesystem where practicable);
`/var/lib/phara-recovery-authority/recovery.lock` is a stable non-replaced
lock file. Neither path is under `/opt/phara`, either DB volume, the backup
mount, nor any restore target/archive. Never bind-mount the directory into
identity/Workspace, Messenger, backup, restore or ordinary deploy containers;
use a narrow host-local read-only observation service if consumers need access.
File owner, mode, filesystem identity and safe canonical path/parent checks
are admission conditions. Reject symlinks, non-regular or hard-linked files,
unsafe ownership, unknown schema, oversized, malformed/duplicate keys, zero
UUIDs, foreign scope and unsafe generation. No fallback or implicit repair.

Small bounded record: schema v1, stable serverScope UUID, independent host
recoveryIncarnation UUID, monotone generation (1..2^53-1), exact active/pending
phase, two distinct nonzero service lineage UUIDs, opaque attempt UUID.
Separate nonrestored external proof identifies trusted host incarnation.
No credentials, session cookies, payloads, user identifiers or client-selected
key IDs. Anchor writer uses directory-relative no-follow opens with exclusive
lock; same-filesystem exclusive temporary record (0600), complete write,
fsync file, atomic replacement of exact anchor, fsync directory; read back and
validate exact durable state before proceeding. No unsafe non-atomic truncation,
no retry through another filesystem, no replacing the lock inode, no mode
relaxation or auto-init on startup. A crash before durability never authorizes
the new generation. An ambiguous post-crash record is pending/fail-closed.
Only explicit reviewed bootstrap with independent proof can create genesis;
no decrement, reset, reuse, generation exhaustion or silent recovery.

The trusted coordinator owns the stable lock for the entire transaction
(including restore invocation, role binding, session fences, routing, activation).
Existing `/opt/phara/.deploy.lock` already serializes ordinary deploy flows but
does not protect a whole cross-service recovery; design a single ordered lock
acquisition and audited gate shared with both deployment/recovery workflows
to avoid concurrent traffic or stale workers. Runtime/ordinary deploy and
restore containers are never given access to the privileged anchor writer.
Before any approved restore, close both services/receipt issuance and public
routing, drain in-flight proof and transaction workers, persist a fresh pending
generation via exact compare-and-swap and validate. No stale privileged worker
may survive or bind after a newer attempt begins. If gating cannot be proved,
stop before any restore write.

A future read-only host observation interface returns only the exact current
anchor over an authenticated local mechanism (e.g. Unix socket with
anti-symlink filesystem and exact peer credentials, separate from runtime write
authorization), while existing restricted server readers retrieve their own DB
echoes independently. A process-owned in-memory generation, request field,
renderer assertion, ordinary S3 object or old signed file is not authority.
Both exact independently read service echoes and anchor must agree before the
real live session/content/ACL check, after it, and before returning the current
receipt; native rechecks receipt again before and after decrypt. Pending,
unreachable, changed or stale observation denies without private data.
Receipts never authorize a mutation, read ACK, voice join or offline data.

## Proposed recovery attempt state machine

1. Read exact active authority and verified intended isolated target identity
   under the recovery fence. Gate both routes, stop stale workers, increment
   generation and commit pending with two fresh lineage IDs. Validate readback.
2. Execute only an already-approved restore of exact authenticated backup point
   into exact empty isolated DB target using existing inventory/manifest, schema
   and point checks; never recover the authority directory from an archive.
   Verify the unchanged counterpart DB too. Failure remains pending. Retry
   same pending attempt under exclusive ownership only if proven safe, or
   supersede with another fresh generation. Never reactivate previous anchor.
3. **Identity and privacy gates precede service activation.** Invalidate all
   pre-recovery human web sessions and native session/receipt bindings across
   both services, invalidate old signed gateway capability verification and
   relevant long-lived credentials under separate reviewed key/session
   procedures, reconcile revocation/outbox and membership/ACL state, and
   require fresh online authentication. Restored access grants, deletions and
   hide events lost after backup cannot be guessed from old data. Use actual
   independently authoritative post-backup security event history or remain
   inaccessible pending review; do not expose old deleted/hidden records as
   current. A fresh anchor cannot resurrect revoked sessions or make restored
   data safe. The current backup/restore procedures do not yet meet this gate.
4. Bind exact pending scope/generation/lineages to both independent DB echoes
   via narrowly privileged coordinator (runtime/read-only reader cannot bind).
   Verify both service incarnations, exact target routing, credential fences,
   actual old-session denial, ACL/deletion/hide history and ordinary health.
   Fence old target/connection pools, atomically activate only exact same pending
   attempt after all checks, and read back durable active anchor. Lift routing
   only if every gate passed; otherwise remain pending and cached reads denied.
5. Native clients establish fresh current signed server trust and exact live
   account/ACL receipt against both service echoes; old encrypted records and
   metadata from any mismatched incarnation are locked/purged before private
   output. Bind to the exact origin/profile/account/tab/subject and current
   session; protected clock/anti-rollback and live server receipts remain
   required. Production cache remains OFF until independently reviewed
   packaged-client cold-start tests and explicit activation change.

## Concrete acceptance and stop conditions

All tests use disposable hosted Linux and isolated synthetic origins, two owned
DBs, owned dedicated authority directory and synthetic credentials only. No
actual production restore, new backup, flag, role or migration may be created
by the proposal. Implement provider filesystem/CAS and crash injection first:
same active state across independent processes/reboot, exact ownership/path,
malformed/foreign/symlink/hardlink/permission/wrong filesystem denial, failure
at write/fsync/rename/dir-fsync/readback, concurrent recovery attempts, stale
worker and superseding attempt. Test on actual local filesystem with processes,
not only in-memory model. Missing/corrupt authority never reconstructs itself.
No private bytes or metadata are released on error, and no secret-bearing logs.

Next use two independent isolated DBs and actual archive/restore fixtures:
identity-only, Messenger-only and coordinated restore; repeated older valid
backup, mixed/swapped service binding, stale receipt with equal IDs and
versions, failed/partial restore, restart pending, wrong route/target, old
identity cookie/capability replay, revoked/hidden/deleted membership and
post-backup security event loss. Deny old proof despite exact content digest.
Re-authentication and new authorized receipt succeed only in fully active
new generation without reviving forbidden history. Prove restricted service
roles cannot bind own or counterpart echo, or read/write host authority.
Use synthetic operator-owned test proof to deny copied/wrong/old external
checkpoint or new boot without approved proof, including whole-host-loss
simulation. Never claim real external continuity from test-only credentials.

Finally real Windows DPAPI / Android Keystore process-restart tests require
pre/post online authority, revoked receipt purge with no stale pixels,
no-network fallback to neutral shell, account/server/rejoin switch, clock
rollback and old metadata suppression, plus packaged actual app entry and
performance acceptance. Separate exact-head hosted CI, reviewed release and
explicit activation gate; no production enablement during any earlier stage.

Decision for review: accept bounded sanctioned DB-only threat model plus
explicit outside-host rebootstrap proof, or require additional independent
online nonrollback authority for VM/host snapshots. Before implementation,
choose the actual external proof provider/ownership and validate the trusted
role/routing/lock boundaries. Without that evidence the project remains OFF.
