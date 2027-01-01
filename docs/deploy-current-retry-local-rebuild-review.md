# Exact current retry archive reconstruction (source-only review)

The official hosted deployment normally transfers both complete `docker save | gzip`
archives, even if the exact same build attempt already committed and merely lost
its SSH success reply. The existing managed `verify-current` path still requires
both original archive bytes, the exact receipt, the installed source files,
active daemon image identities, the original lock, and the independent
Voice/Presence and public health checks. This candidate keeps all those checks.
It does not change the Presence-specific continuity pinned files or `presence-private-managed-adapter.py`.

Only a failed-job retry reusing the verified **successful original build attempt**
(`GITHUB_RUN_ATTEMPT > BUILD_ATTEMPT`), full producer mode, and archive-delta OFF
selects a small source+receipt SSH attempt. Exact current main, run/attempt/job,
ZIP digest, both archive hashes and `derive` remain unchanged on the hosted runner.
The remote command transmits the identical source-file array and receipt, not
arbitrary paths or replacement image identities. It requires the same ordinary
private `mktemp` stage, owner/mode, original deployment mutex, no pending delta
transition, exact originally committed `phara:$commit`, managed mode, and all
existing staged source/receipt checks before any local archive construction.
The new argument never enters the ordinary deployment branch. If a release was
not committed, report explicit prewrite fallback and do not touch services.

The local helper validates receipt fields and exact receipt digest again, then
checks **both** exact installed canonical tags using the original immutable
config ID, platform, runtime user, revision, ordered diff IDs, and, for the
containerd store, the authenticated original OCI manifest digest and descriptor.
No tag is guessed, retagged, rebuilt, loaded, or removed. It runs only fixed
`docker image save <exact tag> | gzip` and writes into the private stage, with a
90-second shared deadline and exact expected compressed byte ceiling. Both
subprocesses are terminated and reaped on refusal. Only exact original SHA-256
**and byte count** are accepted, after which the original `verify-present`, the
independent Presence `target()/verify-present`, and all normal current
verification and public HTTPS checks run unchanged. `ensure` never accepts a
receipt without the original archive bytes.

Local Docker serialization/compression may differ across Docker versions or
storage backends, even for an identical daemon image. This is intentionally not
an identity-only shortcut and no speedup is promised. A bounded, demonstrably
different local byte stream may request full upload only before any mutation;
exact receipt mismatch, tag/image/descriptor drift, lock or maintenance refusal,
unknown subprocess/SSH outcome, and failed verification stop. The workflow
requires both successful tar transport and exact controlled fallback exit 10,
unique explicit prewrite and stage-cleaned replies, and unchanged current main
before running its original whole-archive upload. A success must also carry the
original current-release verification message and the cleanup reply. A lost
SSH reply never automatically repeats a potentially uncertain operation.

This path cannot accelerate an in-flight workflow based on older source. First
new releases continue to use original full artifacts unless the existing,
separately approved archive-delta capability is enabled. A fresh backup tag
contains a new source revision in its immutable config, even if package/layer
bytes are unchanged; reusing the prior tag or relabelling it would change the
verified identity. For that case the already-tested ordinary archive-delta
implementation is the appropriate optimization: exact original archive
reconstruction by verified reusable byte ranges, including backup image bytes,
not image config substitution. The existing activation plan in
`deploy-archive-delta-ordinary-review.md` remains authoritative: confirm idle
original lock and healthy exact current release; no unresolved stage/transition;
reserve sufficient disk (at least 4 GiB beyond normal recovery needs); obtain
separate explicit operator approval for the exact root-owned0444 marker literal
and new deploy-owned0700 fixed cache, no overwrite or existing unknown data;
then separately set `PHARA_ARCHIVE_DELTA_ENABLED=1` for the reviewed producer AND
deployer. First authorized delta release is cold; later compatible releases can
measure warm bytes/time. Do not promise prior synthetic percentages on real
production releases and do not remove a pending transition or cache automatically.
No marker, cache, variable, production command, or live activation was performed.

Focused evidence: existing image identity tests plus exact reconstruction,
wrong receipt/missing or divergent installed pair, no archive omission and
byte mismatch tests; real subprocess+gzip/selector streaming and reaping using
synthetic archive producer only; actual Bash workflow decision mocked transport
(success, exact fallback, uncertain exit, missing cleanup, tar failure,
superseded main and first attempt). Existing Linux managed Voice verification,
Presence-adapter and archive-delta gate suites passed. No actual hosted Docker
serialization equality or VPS/SSH performance is measured; test that separately
before claiming effective acceleration.
