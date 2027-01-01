# Separate review proposal: readable, immutable receipt adapter transport

Status: **source-only implementation candidate and review, inactive**. This document does not grant
approval, run recovery, resume the interrupted journal, or alter the exact
active stage, existing archives, backup image identities or production files.
The immediate priority is the separately authorized recovery of the original
services. Do not retry the failed capture or broaden any active stage file's
permissions.

## Exact observed failure

The reviewed product is `715d5dff181c740ecda84d293f66adeda2c9697ca86329f542118f49dfdfc8bb`,
driver `915242025ce57dcea8309a8bb9c9d4914da4a5f80c714e5a577768f9b4f1c440`.
The operator stopped writers and then failed in `paired-73-13-backup-only.py:103`
at the status Docker command returning nonzero. Journal reported
`writers-stopped`, `sqlStarted=false`; capture had already returned a valid
encrypted point on at least one side. The receipt parser was never reached.

The authenticated closed stage manifest pins
`deploy/schema-backup-receipt.py`, length 5972, SHA256
`c5eebb14a1f8f350ec31f9d5a4dfb36e4bdd6c0fb654c8b2f971b87df5d15187`,
mode `0600`. Actual host metadata was owner UID/GID 1001:1001 with that mode.
The backup image is explicitly UID/GID 10001:10001. The status command adds
the stage file as a read-only bind to `/opt/phara/schema-backup-receipt.py`;
capture uses the normal installed helper mounts. Read-only bind mounts do not
override inode permissions, so Python under UID10001 cannot read the stage
adapter. The restore helper at `paired-73-13-operator-isolated-restore.py:99`
has the identical problem. Current backup Dockerfile copies only backup.py;
the actual receipt adapter cannot be assumed present in the old image.

The currently installed receipt adapter is mode 0644 and 5966 bytes, different
from the exact staged 5972-byte revision. Its readability is not authorization
to substitute it. Do not change the stage's exact 0600/0700 contract to 0644,
change helper UID, add capabilities, transplant a backup image, run an
unreviewed command or delete/recreate an already captured point.

## Proposed exact transport

The next independently reviewed driver stage should authenticate the same
receipt source under the existing root wrapper, using the existing no-follow
stage read and exact independently pinned manifest. Root then materializes
only this nonsecret public Python source, and nothing else, into one dedicated,
content-addressed root-controlled transient helper directory.

Proposed location:

    /run/phara-paired-receipt-<SHA256(canonical(stage-path, receipt-SHA256))>/schema-backup-receipt.py

The path is derived from the exact authenticated stage path and digest in the
independently authenticated manifest, never accepted from a caller. A separate
stage gets a separate namespace without reusing a prior inode. The root-owned /run parent must be an
actual directory, never a symlink, with no group/other write. The dedicated
directory must be root:root, mode 0711 (search-only to unprivileged users; no
listing or writes). A root-owned, ordinary single-link 0444 receipt file is
created exclusively, written without following symlinks, fsync'ed and checked.
No other staged data, source, credential, trust-bundle file, identity or key is
copied or made readable. The private root bundle remains under /root with
mode0700; the authenticated stage remains UID1001 mode0600.

The search-only directory is necessary because the maintenance child is
phara-deploy UID1001, which must be able to inspect and rehash the exact helper
before every bind. The container runs UID10001 and sees the single file only,
via Docker's read-only file bind, not the directory. Both deploy UID1001 and
container UID10001 may read this public script; neither may modify it, replace
it or create directory entries.

Before any writer interruption, the child must verify the derived path and its
ancestors, root UID/GID, exact mode, single hard link, byte count and hash,
using no-follow reads and stat/fstat inode equality. Existing same-named
directory/file is a collision and fails closed (no overwrite); a separate
explicitly reviewed continuation policy would be necessary to reuse it.
No automatic deletion/recovery is introduced if an attempt is incomplete.

Before stopping writers, run an exact read-only **no-network** UID/GID10001
preflight in each already pinned old and target backup image. Bind only the
prepared helper file read-only at the intended container path. The Python
preflight reads raw bytes, computes and compares exact length and SHA256 and
compiles source syntax without executing it or importing its helpers. The
container uses no DB credentials, age key, auth env files, recovery directories
or production network. Retain the approved hard resource limits,
capability-drop, no-new-privileges and explicit tmpfs override for any image
declared PostgreSQL data VOLUME; no anonymous disk volume. A mismatch or
unreadable file must fail before writer stop.

### Candidate source wiring, not applied to production

1. Root wrapper: authenticate complete stage as today, bind the exact helper
   digest/length to independent acceptance, create the root-owned transport
   file, and authorize the fixed derived transport path as an additional
   *nonsecret* root witness. Preserve existing approval prompt semantics and
   the journal's exact immutable predecessor/source/image binding; revise and
   independently review all affected pins.
2. Child preflight: verify helper inode, path and bytes; execute the isolated
   readability/compile preflight for both image identities before
   `writers-stopped`. Repeat the file check immediately before status or
   restore bind, not merely once at initialization.
3. `paired-73-13-backup-only.py` commands: capture command and ciphertext store
   policy stay unchanged. For status only, replace the direct stage file bind
   with the verified fixed receipt transport file. Do not accept an arbitrary
   file path or caller-supplied digest.
4. `paired-73-13-operator-isolated-restore.py`: validate the same exact receipt
   file before allocating an isolated restore network/volume, and use that one
   file read-only in the restore container. Leave the existing age identity
   input on stdin, old/target helper stack hashes, data/cipher read-only
   boundaries and separate restore network unchanged.
5. The root-owned transport file contains no secret. Maintain its exact
   existence until the reviewed operation is complete; cleanup only a known
   exact owned directory after successful closure or separate explicit review.
   A missing file, host reboot, digest or inode change fails closed. Never
   relax phase limitations or add an automatic resumption path.

Status-only `python3 -I -` could consume source bytes via stdin but restore
already consumes stdin as the age identity, so using one fixed verified bind
mechanism for both is preferable. Future backup images may include an exact
readable receipt adapter internally; that also requires fresh pinned image
identity proofs. The already approved historical image lacks this source.

## Required proof before any new operator acceptance

- Reproduce the original staged UID1001:1001 mode0600 bind failing to read
  under UID10001 in disposable hosted Docker, without real data, helper keys,
  or production connections.
- Demonstrate exact root-owned 0444 file read/compile success on both pinned
  historical and target backup images; demonstrate expected digest, size and
  inode binding before the first backup action.
- Deny foreign/missing path, symlink, hardlink, writable parent, writable or
  wrong-owner file, wrong digest/length, collision, file-swap and UID mismatch.
  Neither stage permission nor backup-image identity changes.
- Ensure unreadable/wrong helper refuses before any writer interruption and
  before isolated restore resource creation.
- Execute actual authenticated old/target status and independent restore on
  **synthetic** fixtures with the prepared exact helper mounted read-only and
  all prior scope, catalogue, durable fingerprint, ciphertext/attachment, age,
  recovery receipt, and ordinary voice gates preserved.
- Verify old capture invocation bytes unchanged except any separately
  reviewed preflight, and test a status refusal after successful capture:
  ciphertext and marker remain intact; no second capture or automatic
  progression is possible.
- Rebuild separate source manifest, root-bundle, stage, acceptance and
  operator approval pins; no existing approval or interrupted journal is
  reused as permission for altered code. A distinct reviewed recovery or
  continuation must be authorized if ever needed.

The source-only candidate implements the transport in the existing backup-only,
operator binding, isolated restore and outer root wrapper modules, leaving
all existing acceptance pins unset. It includes a disposable hosted Docker
fixture to reproduce the actual old-mode failure and verify the new mount in
two UID10001 images, plus synthetic sequencing and fail-closed tests. These
tests are not approval or a continuation mechanism for the recovered operation.

## Separate simplification review

Preserve the quick existing image-only deployment for exact unchanged schema.
For a numbered migration, prepare a single exact requested maintenance plan
including old/new release image and catalogue identities, immutable migration
and helper pins, outage scope, validated pre/post encrypted recovery receipts,
allowable target promotion, explicit pre-SQL old-runtime-only recovery and
sticky post-SQL refusal. One informed plan approval can cover these
deterministic conditional actions; only unexpected scope or failure warrants
a new human decision. No previous approval covers changed source.

Run independent non-disruptive capacity, backup image readability, Compose
render, package/input integrity, current service checks and recent backup
verification before interrupting writers. Preserve final quiescent old pair
and its actual independent restore proof before the first SQL mutation, then
target paired recovery, health and exact private readiness before reopening.
Do not collapse independent recovery/authorization checks merely to save time.
A new operator protocol can automate conditionally approved transitions rather
than require repeated clicks during an outage.

This is source-only candidate review, not a production command sequence.
