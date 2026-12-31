# Exact-byte transfer implementation review (dormant)

Base actual main b9983ea6. Independent measured source records f35476de
(synthetic) and b23df913 (actual official local archive pair): real two-release
backup overlap86.70%, whole pair75.18%, new bytes60,585,441 rather than
244,119,692 for the recompressed exact transition. These observations are not
production throughput or an activation authorization.

## Implemented code, scope and invariants

`deploy/archive-delta-review.py` implements the bounded standard-library
transport primitive, not a workflow or installed service. The sender checks
current independently authenticated receipt SHA and invokes unchanged
`verify-deploy-images.py::verified_receipt` before proposing any manifest.
Canonical ordered manifest binds exact source, artifact run/attempt/id/digest,
receipt SHA and both literal archive names' current SHA256/length. Content
chunks min16 KiB except final, max256 KiB, count<=65,538; pair<=1 GiB and
metadata<=8 MiB. No arbitrary path in the wire protocol. Duplicate fields,
noncanonical data, wrong source/artifact/receipt, size mismatch, missing
index duplicate/out-of-range and extra/trailing frames refuse. Sender reads
only requested exact chunk offsets, rechecks chunk SHA, explicitly closes
write side after final sentinel. Receiver accepts EOF only, writes private
temporary exact archive files, verifies each chunk including cached bytes,
independently rehashes **complete** reconstructed outer bytes against original
trusted current receipt SHA/length, fsyncs, atomically installs filenames in
private stage, rechecks receipt and invokes original `verified_receipt` again.
It returns exact manifest-bound ACK only after those checks. Any failure
removes only its own stage output paths; existing archives are never overwritten.
No ACK is interpreted as deployment or a claim that current main still matches.
No daemon image is trusted in place of exact archive bytes.

A previous complete basis is accepted through actual original verifier and
open file identity recheck. Cache is only a hint, both reused and new bytes
receive identical SHA checks. Private POSIX cache seam requires existing
absolute resolved owner0700 directory, exact regular same-owner0600 nlink1
inventory, no symlinks, separate exclusive nonblocking no-follow lock;
only fixed `basis` and `.lock` permitted. Previous receipt + pin/full archive
verified on opening, age<=7 days, no unknown/partial cache input. Cache rollover
explicitly separate, independently revalidates exact completed stage, copies
bounded bytes, fsyncs, atomically promotes one pair (<=1 GiB, <=2 GiB during
rollover) and deletes only exact old owned regular files, never recursive.
It is **not called** by ordinary deploy and must only be invoked after actual
existing vps success. A stale/unsafe/incomplete cache refuses; an operator may
inspect interrupted entries, not silently delete arbitrary paths or activate
anything. A fresh no-cache route is permitted only before any release writes.
No actual cache directory has been created or mounted on a server.

## Targeted evidence

`python -B deploy/test-archive-delta-review.py` performed real local anonymous
pipe duplex protocol with actual synthetic Docker-save archive/unchanged
`derive` and `verified_receipt`, exact cold full transfer and warm zero-byte
same verified basis, current receipt/source/artifact mismatch, overbound chunk,
duplicate/out-of-range indices, interruption, wrong frame order/hash,
extra/trailing frames and consistent-chunk but wrong full-archive hash, tampered
separate prior basis after index, existing final filename protection. Nine
portable tests green; one POSIX-specific cache ownership/lock/rollover/stale/
symlink/hardlink/interrupted-entry fixture compiled but skipped on Windows.
No claim of actual Linux cache filesystem proof. The actual official archive
byte-overlap measurement is recorded separately; this protocol fixture uses
synthetic archives, not real SSH, daemon or production.

## Concrete remaining integration (do not skip)

1. Run the exact dedicated test file on unprivileged isolated Linux with POSIX
   filesystem semantics; actual cache negative and rollover proof, then use
   two already-authenticated local real archives and actual `derive_image` on
   recompressed archive candidates (SHA/receipt recomputed only in disposable
   review). Current producer `docker image save | gzip` must change to
   `gzip -n --rsyncable` only in the reviewed new build, preserving official
   artifact producer/ZIP/source and exact outer SHA verification. Never swap
   hashes of an existing official artifact or substitute a prior image ID.
2. Implement bounded *fixed* existing SSH wrapper: first send only the exact
   source-registered stage file set + receipt over pinned existing SSH to a
   fresh private source stage; remote bootstrap must accept only a verified
   stage ID/source/receipt tuple, no arbitrary path/command. Sender starts a
   separate authenticated duplex SSH process for this stage; reader/writer
   closed separately, timeout and exact process/owned-stage cleanup on any
   failure. Actual remote receiver opens the fixed project cache only via
   `open_private_cache`, and if unavailable uses original whole-archive path
   (or same protocol all chunks) before release writes. A no-cache path never
   weakens exact current receipt proof. A failed transfer must not invoke
   `vps.sh` or acquire its service-writing lock. Keep source stage private and
   bound to same exact receipt/manifests across SSH process lifetimes; reject
   source/receipt replacement. Add local actual SSH loopback fixture of this
   wrapper with no external host ports/credentials, not a browser or production.
3. After sender sees verified manifest ACK, recheck current GitHub main and
   exact current source/receipt; only then invoke existing `vps.sh` with
   both complete staged gzip files and same receipt digest. Its original
   deployment lock, source/daemon/backup/schema/memory checks and health remain
   unmodified. Later successful existing command may call
   `retain_after_successful_release` for this exact receipt; on failure or
   uncertain result do not promote. Existing whole-upload route stays available
   for cold start, absent cache, cache fault or protocol version incompatibility,
   before any service writes only. Original full archive/receipt verifier
   remains mandatory even on warm path and same-commit retry.
4. Review actual fixed `/opt/phara/.release-transfer-cache` private owner/mode,
   <=2GiB + stage allowance, disk pressure/expiry/concurrency and crash cleanup;
   actual remote trust/SSH key handling same as existing, no new registry,
   packages, credentials or ports. No staging, cache installation, workflow
   edit or release until these exact reviewed gates and deployment authorization.

This review adds no ordinary workflow call, no actual SSH client/receiver
wrapper, no target cache, no producer change, no deployment eligibility or
backup/signer/restore change. Do not equate protocol units with a completed
production transfer. The next engineering work is the fixed SSH bootstrap and
real isolated Linux/daemon compatibility proof, not another broad CI suite.
