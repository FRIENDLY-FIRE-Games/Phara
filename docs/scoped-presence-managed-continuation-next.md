# Managed scoped Presence continuation: exact transition contract, still OFF

Parent 0b5e210b; actual prior 72/10 private transport proof retained.
This source adds a fixed typed state/command contract and adverse synthetic
fixture. Existing deployment/lock guards remain intact. No production
entry point, no credentials or runtime configuration, no compile approval.

## Why this integration needs an explicit managed boundary

The current managed Voice executor validates exact app/platform/Postgres/
Messenger-Postgres/Caddy anchor receipts, expects Messenger-control/data
and Voice-control only, and stores the *text baseline* Messenger mounts
in its canonical enabled marker. It drains Messenger+SFU and validates
committed same-schema text before restarting Voice. Simply adding
Presence Compose options to ordinary vps would invalidate current
current_messenger/expected_messenger_mounts/verify_anchors/recover checks,
break DDNS, or silently erase the new network. Do not loosen these
guards. The smallest independently reviewable transition is:

1. Under original FD9, read-only verify current active Presence and Voice,
   exact current source/env/overlay/marker/network/role/catalog and
   actual local readiness. Verify staged artifact receipt and target
   schema/source pins. Refuse before any stop if anything is missing or
   ambiguous. Existing no-marker OFF path must not import or call any
   Presence module.
2. Keep the existing ordinary vps paired exact workspace/Messenger
   pre-stop gates. The Presence preflight must run before image import,
   but normalization (writer recreation) must run only AFTER both
   gates and verified staged image plus existing recovery-memory
   check, never at initial preflight. Existing Cache/prune guard and
   verified lock boundaries remain upstream; do not modify those or
   run a second release in parallel.
3. Create durable scoped transition under the same lock before any stop.
   Normalize Presence to disabled same-OLD-release app then Messenger
   ONLY with installed verified base+existing regular Voice overlay.
   Do not recreate/stop SFU, PG, Platform or Caddy here. Keep the
   dedicated Presence network ID with zero endpoints and all root
   credentials. Verify actual healthy regular Voice plus app/Messenger/
   site and unchanged SFU/PG/Caddy/Platform anchor, exact normalized
   app/Messenger topology, then replace the exact old Voice enabled
   marker with a matching normalized baseline record. This is the
   existing same-schema old release, not a numbered schema fallback.
4. Existing normal managed Voice release (its original drain, target
   text commit and Voice finish) can then run unchanged over the
   normalized baseline. The temporary Presence transition is allowed
   only for this exact paired ordinary release under the already held
   FD9, not via a generic environment flag or standalone retry. The
   target release may replace Platform as it normally does; the
   Presence-only phases do not. Preflight selection must be
   Presence-aware while the overlay is active. Do not call existing
   voice check_current on the extra network before normalization,
   and do not change unrelated strict anchor expectations.
5. Once existing verified target text source/image and Voice enabled
   record are committed, prove new exact target baseline under same
   schema 72/10, durable anchors and normal Voice ready. Persist target
   commit before Presence reapply. Use exact staged pinned target
   base+regular Voice+Presence overlay to recreate app then Messenger
   only, no dependencies/build/pull, same exact image. Verify current
   local Presence direct+members signed readiness and normal site/
   existing Voice health, actual network ID and exact mount/anchor
   transformation. Replace Voice marker using verified new anchors/
   baseline Messenger mounts and Presence enabled marker only after
   all evidence; clear transition atomically/sync. No secret in marker.
6. If optional reapply fails after target commit, never invoke a generic
   old-release recovery. Use the same verified installed TARGET image
   and base+Voice only, app then Messenger. Partial candidate rollback
   is admitted only after exact current target source/image/schema,
   actual labelled container identity, immutable durable anchor and
   normalized-or-exact-active candidate topology proof; missing or
   foreign identities refuse. Verify disabled same-target baseline
   and regular Voice health; retain sticky rollback marker for
   explicit operator continuation. No deletion of volumes, old cluster,
   Presence keys, or network except later authorized exact disable.

This approach uses an extra app/Messenger recreation around release,
but avoids disturbing the proven ordinary Voice executor's internal
topology invariants. A future optimized combined executor can retain
Presence throughout staged *same-schema* deploy, after equivalent
actual atomic recovery proof. For now a direct transition from another
schema is categorically refused. Separate schema maintenance and DDNS
paths continue to refuse a Presence marker; approved coordinated
disable or their own tested counterpart is needed before those run.

## Exact source contract implemented here

deploy/presence-private-managed-transition.py has no Docker/file/
network execution entry point. Its canonical enabled record binds
version/kind, exact immutable release/image/schema pair, scope/current
incarnation, root-reviewed nonsecret private env digest, overlay and
source pins (including lock/pre-stop/voice scripts), exact network ID,
internal IPv4 /29 address and membership only app+Messenger, all
seven service anchors, exact Voice marker digest. It rejects duplicate
or noncanonical JSON, unknown fields, wrong schema/version
receipt, reused source/foreign network or mounts, scope/config drift.
The stored Presence environment contains precisely the fixed literal
five activation flags and four nonsecret address/subnet/derived gateway/incarnation
fields, no arbitrary Compose/image/PATH override. Root-private keys
are not read. Existing Voice marker must exactly agree on shared
anchors and text baseline Messenger mounts (actual Messenger has
the single exact extra Voice runtime mount).

The state transitions are pre-stop-verified -> old-baseline-verified
-> target-text-committed -> target-reapplying -> exact new enabled
record only after bound current proof. Failure remains recovery-required.
After target commit no old release/source/image or other schema is
accepted, even if a separate old marker was formerly valid. Before
target commit and ambiguous stop/commit, no baseline is inferred.
Fixed normalization/reapply/recovery argv plans only recreate app
then Messenger. No arbitrary commands, service names, environment
overrides, stage paths or remote access. The six pure tests cover
positive same-schema sequence and partial failure, negative marker/
artifact/scope/mount/network/anchor, stale/failed readiness, and
sticky no-old-after-target semantics. They are NOT actual shell
execution or database/health evidence.

## Concrete remaining implementation gate, not permission to activate

Implement an actual verifier and writer adapter under exact existing FD9
using immutable Docker inspect/verified metadata, secure private reads,
normal catalog/role/ledger checks, root config receipt exact file metadata
(no reading PEM/HMAC files), genuine local signed Presence health and
current normal Voice health; never take boolean evidence from caller.
Atomic mode0600 single-link marker compare/create/replace/fsync with
crash recovery at every transition. Wire exact vps hook after both schema
pre-stop and artifact checks for normalization; vps initial preflight
must use presence-aware exact verifier (no writer stop yet). Allow
existing Voice lock operation only through exact transition/current
stage/target binding owned by this invocation, not generic marker bypass.
Before target text commit, prove active source if recovering; after
existing Voice finish, persist target text/Voice receipt and run
Presence-specific apply/recovery rather than blindly invoking the old
Voice recovery trap. Keep separate schema/DDNS/standalone guard active.
Add only exact reviewed files to ordinary staged archive in
.github/workflows/deploy-vps.yml and messenger_files in messenger-vps.sh;
never copy from arbitrary host paths. Do this as one atomic reviewed
integration, not partial enablement. Existing guard refusal is deliberately
preserved in this child: no active Presence release until this adapter
and staged source/actual Compose render are accepted.

One new narrow disposable combined managed continuation acceptance
would use exact pinned PG72/10/ordinary Voice and Presence network
configuration, synthetic local mTLS and local readiness (no WAN/media
stress repetition), actual staged same-schema artifact source and
immutable topology, exercise exact normal successful update and induced
optional Presence failure after target text commit. Verify real
app/Messenger-only Presence reapply and rollback, unchanged SFU/PG/
Caddy/Platform outside ordinary release, zero resources on cleanup,
current target schema and no old source rollback. Root must review
and separately authorize execution. No public networking, real
production credentials/keys/config or user data.

Current live ordinary Presence/Voice/DB unaffected. The product
defaults and compile approvals remain OFF.
