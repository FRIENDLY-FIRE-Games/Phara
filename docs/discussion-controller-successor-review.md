# Review-only controller successor for ordinary M013 discussions

The currently deployed product a4313ce1 supports ordinary explicit `true`;
startup requires exact existing M013 (`Store.Ready`), no SQL migration, and
independent authenticated root/membership/follow handling. False/absent does not
mount discussion routes, advertise capability or auto-follow. Existing ordinary
chat/threads continue and existing clients ignore the additional capability.
No notification delivery, quiet delivery, DND activation or database change is
part of this proposal.

The deployed controller is not yet a supported durable feature path:
`messenger-vps.sh` accepts only attachments and channel-info in the owned 0600
`.messenger.env` parser. Adding discussions would fail the next ordinary deploy.
Voice and Presence use sanitized Compose subprocess environments but explicitly
pin only channel-info. Direct ad-hoc recreation would invalidate the active
Presence Messenger anchor. Do not edit the live file, use an inherited shell
variable, or run direct Compose.

The `discussion-controller-successor/` stage contains **review copies only**:
one literal boolean with default false, private-file ownership checks, existing
enabled marker and exact M013/no-maintenance guard, and explicit clean-env
propagation to every ordinary Voice and Presence render/recreate path. The
historical 72/11-to-74/13 manifest, canonical installed source files, workflow and
all native package paths remain unchanged. The staged manifest fixes exactly the
three proposed source changes. The pure transition review permits only the
single flag change across complete Compose render and exact Messenger ID/network
membership anchor delta; optional delivery and unrelated anchors must remain
unchanged. Rollback of the feature keeps new compatible controllers installed,
restores original env bytes and uses the exact same current image. No old image
rollback or user follow-row deletion.

**Actual observed source identity reconciled:** signed Git a4313 raw
SOURCE_PINS map yields `9fc13053bd519106d3e8b79375e4d818e81b73df83fb0f2f2cf238e833c0172f`;
fresh live verifier reports `f8132893c95c9eee7750aaf99e407a0f121a530b21afce25ca7079837a3ad495`.
The independently verified per-file map differs only in the two public Compose
files. Exact signed `deploy/workspace-postgres-topology.py::render` reproduces both
observed hashes byte-for-byte, binding the actual workspace-postgres-v2 topology.
The stage manifest records both exact raw signed and deterministically transformed
maps plus renderer source hash; tests independently derive them from Git blobs.
Do not accept an arbitrary source map or either form interchangeably. Actual live
preflight must prove selected topology, the observed f813 map and original anchors.
The prior historical 8b370fca direct activation operator is not executable for this target.

## Required separately reviewed operator sequence (not implemented)

1. Establish exact current signed source/artifact/receipt, actual Presence/Voice
   markers, exact current installed source map, private env owner/mode, original
   FD9 lock, current M074/M013 ledger/catalogue/scope, Voice/SFU and Presence
   direct/members readiness. Refuse any recovery/other transition, mismatched
   markers, network, config or source. No source map promotion based on hash-only
   unexplained drift.
2. Prepare a stage under the reviewed exact deployment path and validate all
   successor controller bytes, old/new expected source maps, existing worker
   permissions and full Compose render. This source transition is not an ordinary
   release: old `inspect_current` deliberately refuses changed Presence source
   pins. A separately authorized controller promotion is needed under original
   FD9 with sticky transition and private exact source/env backups; no image,
   migration, network, firewall, SFU, DB, Caddy, app or platform change. Verify and
   atomically re-anchor only the allowed controller source hashes with feature
   false. New controller must prove normal post-promotion deployment admission.
3. Prepare one independently reviewed digest for exact same-target feature
   transition. Save sticky fence, preserve env, change only literal discussion
   setting, re-render full config, recreate sole Messenger with no deps/build/pull
   using current image. Require exact current measured M013 readiness, session
   capability, current route/negative auth, existing Voice and Presence health.
   Verify exact unchanged non-Messenger anchors, source hashes and Voice marker;
   atomically update Presence Messenger id and private network membership, then
   remove backup/fence only after durable readback. A failure remains sticky.
4. Explicit rollback under same exact current authority restores only the saved
   original env bytes and same-image Messenger-off state, verifies current
   readiness/anchors and does not undo user data. No automatic retry or rollback
   when exact current state is unknown. A separate recovery is mandatory for
   partial source promotion, failed health or mismatched actual state.

Local stage test verifies immutable source byte hashes, strict setting shape and
negative admission, complete rendered env equality, permitted source and anchor
delta and same-target rollback shape. It proves neither installed source identity
nor actual Linux host/FD9/recreate/capability. The exact current product hosted
fixture and independent native proofs remain separate.
