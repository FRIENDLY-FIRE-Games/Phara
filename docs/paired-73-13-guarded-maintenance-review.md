# Review-only paired maintenance: Workspace72/Messenger11 to Workspace73/Messenger13

**Not an activation procedure or an executable live command.** The current
ordinary release gate remains 72/11. This candidate is separate from ongoing
same-schema UI releases. The old active stack is Presence (self/direct/members),
Board (read/comments/live), Channel Info, and ordinary direct voice. Verify the
actual current configuration against the exact allowlist; do not infer it from
past messages. No DND delivery, special mention audience, Discussions route,
private key rotation, role change, network change or data import is admitted.

## Why a separate narrow adapter is needed

The existing `schema-maintenance-runner.py` deliberately refuses the active
`.presence-private.enabled` family and requires Channel Info off. Its old
Voice continuation deals in text baselines. Do not remove those refusals or
substitute a generic schema override. `schema-maintenance-source.py` only
accepts single-digest final queries and demands each step's target pin in that
final list. M012's exact 12 query deliberately refuses 13; M013's exact final
catalogue returns **two columns** (`M012|M013`) and validates the historical
quiet catalogue and owner ACL. Existing ordinary same-schema Presence/Voice
adapter only admits exact 72/11, not 73/13. None of these active protected
files, ordinary pins, Compose settings or workflows is changed here.

`deploy/schema-guards/paired-73-13-maintenance-review.json` is a review-only
source manifest, not an ordinary registered transition. It binds 33 exact LF
source bytes, old/final/intermediate catalog and ACL checks, and three exact
migration pins. The inert `paired-73-13-maintenance-review.py` models operator
approval, writer barrier, validated independently restored old and target
pairs, sticky first-SQL boundary and exact combined feature health. It has no
execution entrypoint; evidence must come from an actual future trusted adapter,
not caller-supplied booleans. It does not open SQL/network or write markers.

### Exact pins and source checks

| Check | Exact value |
|---|---|
| Old Workspace72 | `31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02` |
| Old Messenger11 | `7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882` |
| Owner M073 approval/target | `be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78` |
| Messenger M012 approval/intermediate | `3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85` |
| Messenger M013 approval/target | `247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd` |
| Historical Messenger quiet tables | `548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec` |
| Historical owner Board | `41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01` |
| Historical owner Voice | `205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3` |

Old and target verify exact contiguous ledger and role/scope/schema; all
separate historical ACL checks must pass. Old Workspace72 and target 73 owner
queries execute under `phara`, the normalized ordinary database owner;
Messenger11/12/13 queries execute under `phara_messenger`, the ordinary role
with separately existing privileged bootstrap owning database `messenger`.
No role is changed. Compare actual database scope from both databases. The
M012 intermediate queries are verified independently in synthetic rehearsal.
The ordinary target Messenger migrate command from 11 executes M012, checks
its exact catalogue/ACL, then calls M013 whose predecessor check repeats exact
M012 **within the same transaction**, so the live intermediate is intentionally
not visible to another session. Final 13 verifier returns predecessor
projection and new successor digest; both exact, no invented intermediate
external receipt. The pure contract's intermediate map refers to reviewed
actual rehearsal evidence, not an extra live query after 13.

Exact current old helper stacks in previously registered 72/11 proof and both
`ffe4c61b` and PR239-base `25e6e51c` source bytes:

- Workspace old `33af3c2e9bedc8fc768dcf5986a71ad9276cdf0398c6f628b5e959bae3ba34a6`
- Messenger old `909b17e376844fc9f5c40173ea13ad4152be757f92d07170e378ab682e81e5e9`
- Workspace target `ab724b1fed2cbe258059cd8b801463aac45aeb26461d01abd438c2158c612127`
- Messenger target `b447c0ca389db009ff6a93541dcda8ae2c0aeece02af792a5d39dbd5e82f2f29`

The target hashes bind the exact current review candidate, not an unbuilt
future release. Source manifest SHA256:
`ed220910df2af4281730e94c041bcd82aa57bd1628809aecb18a123666ef7363`.
Verify actual installed old helper stack through the original exact source
and container bindings; no assumption that a current deployment used these
bytes. Recompute target source pins when integration changes a pinned file,
repeat only affected proof, and bind actual official staged image/backup image
IDs and release digest separately before execution. Exact existing paired
historical source and newly verified M013 synthetic recovery are prerequisites,
not live backup evidence. Never attach credentials or raw state to this record.

## Proposed guarded operator sequence (for future adapter review)

1. Under original deployment FD9, read-only reverify current exact 72/11,
   source and published target artifact identity, installed helper stack and
   ordinary role/scope. Retain old/target images independently; no image prune,
   DDNS, auto deployment or competing schema operation. No implicit migrate
   on normal app startup: use explicit `migrate` and `messenger-migrate`
   one-shot services only, existing runtime services only check readiness.
   Verify current genuine signed 72/11 selected direct/member Presence, Board,
   Channel Info and Voice. Bind exact current enabled markers, full current
   active flags, immutable DB/Caddy/SFU/network/principal anchors, private
   configuration **metadata/receipt hashes only** (never read key bytes to
   make a plan) and current scope/incarnation. Preserve existing overlays and
   their exact current network ID/routes/mounts. Validate role and no drift.
   A stale/mixed 72/11 source/image or a missing current readiness is refusal.
2. Obtain explicit owner-approved exact canonical plan digest. Persist an
   exclusive mode0600 single-link combined maintenance marker under original
   FD9, source and target identity, old marker receipts and phase; fsync file
   and directory before any stop. The future adapter must interlock original
   `.schema-maintenance.transition`, `.presence-private.*`, `.voice-regular.*`,
   `.messenger.transition` and automatic deploy paths, not remove or bypass
   markers. Exact compare and atomic replace are mandatory, not a generic
   override. Scheduled backup, DDNS and deployment must not race this operation.
   Validate actual enabled flags against allowlist in inert contract; if
   current flags differ, refuse rather than silently enable or disable them.
3. Drain existing voice calls (one planned service interruption; no promise
   existing calls survive), halt exact identified Messenger, SFU, app and
   platform according to old verified topology. Do not recreate DB/Caddy or
   change HBA, grants, passwords, role ownership, storage, network IDs,
   LiveKit configuration, TLS keys, Caddy routes or host firewall. Preserve
   SFU container and exact image/config; only stop/start if confirmed same
   endpoint identity. Verify writer barrier (both DBs have zero other client
   backends), exact old ledger/catalog/ACL and stable scope/incarnation. All
   public writes must remain unavailable until the pair is ready; old Caddy
   may return unavailable but must not be reconfigured generically. If target
   adapter needs a public ingress barrier while starting application, that
   specific maintenance route must first be reviewed and measured.
4. Capture exact old paired encrypted recovery points **after** quiescent
   barrier, same scope, в‰¤30-minute capture window, entire ciphertext/auth
   marker digest, exact helper stack, actual independently isolated restore
   with separate project IDs, attachments and scope/catalog/ACL checks.
   Verify target restore cleanup before proceeding; retain authenticated old
   pair and old images. Existing backup receipt adapter must be used with
   exact running helper image and status, not a copied mark or success field.
   Bind pair + independent restore receipt into exact approved operation
   (existing approval model binds actual receipt digests). A recent live
   snapshot made before the writer stop is not a guaranteed zero-loss
   final point. One maintenance session, but this exact final receipt gate
   cannot be replaced with a blanket approval string; if approval expires
   while still pre-SQL, stop and retain recoverable old state. No SQL yet.
5. Recheck writer barrier/roles/old exact checks. Atomically persist and fsync
   `sqlStarted=true` **before** dispatching any SQL. Invoke exact staged
   owner migration service under verified target image, with only source-derived
   `PHARA_WORKSPACE_M073_APPROVAL=<exact owner pin>` and no dependencies or
   pull/build. Then exact Messenger migration service with
   `PHARA_MESSENGER_M012_APPROVAL=<exact pin>` and
   `PHARA_MESSENGER_M013_APPROVAL=<exact pin>` in the same one-shot command.
   The existing ordinary Go registry performs exact predecessor 11, M012
   verification, then M013 in one transaction. The target owner migration
   and Messenger transaction are two separate databases, not atomic together:
   a mixed 73/11 or ambiguous SQL result is sticky recovery-required, never
   automatically accept it or start either previous/target product binary.
   Verify entire 73/13 catalogs, both row shapes/digests, old ACLs and exact
   current scope; cross-check stable existing row identities/configuration.
6. Still quiescent, install only verified target recovery helper source under
   existing protected staging/atomic source transaction. Independently capture
   and restore a **new target 73/13 pair**, with same scope and separate isolated
   restore projects, old data/attachments fingerprints, actual target ACL/ledger.
   The restored *copy* intentionally retires old prospective quiet/presence
   epochs as measured; never perform recovery retirement on original live DB.
   Verify old live active configured incarnation remains current and open;
   if changed or retired, refuse instead of inventing a new epoch or reopening
   from backup. No feature or public write is resumed until this postpoint is
   independently verified. Require cleanup proof and preserve both pairs.
7. Under the same operation marker, start exact target platform/app then
   Messenger with original active same-scope Presence and Board settings,
   Channel Info, and original Voice overlay, existing SFU config/image/ID.
   In current source Direct Presence request is signed for exactly **73/13**,
   old 72/11 must be rejected; do not roll only one writer at a time with
   public service exposed. Preserve root private files/identity, internal
   network, fixed gateway IP and app/messenger membership exclusively. Verify
   genuine fresh mTLS + directional HMAC signed two-sided 73/13 readiness,
   exact same scope/incarnation, selected-DM+member reachability; prove actual
   Board and Channel Info authenticated capability and harmless read, Voice
   local health and stable anchor. Keep audience, new DND, Discussions dormant;
   no permission changes. Do not infer positive health from container status.
   If exact full private topology cannot be started together safely (current
   source adapters are hard-pinned 72/11), hold before attempting this step.
8. Re-verify target combined active markers, same durable anchor/config
   receipts, exact target image/manifest and feature health. The future
   adapter atomically commits a **new 73/13-aware** Presence/Voice marker pair
   and corresponding ordinary deployment state, then clears maintenance only
   when exact after-state and postpoint proven. Existing same-schema ordinary
   deployment adapter must understand that target marker before next release;
   separate promotion review, never just update `CURRENT` or `SCHEMA` early.

### Failure and recovery boundaries

Before first SQL and only if old exact 72/11 and old authenticated image,
configuration, unchanged anchors are actually verified: explicit old combined
recovery review permissible. Once first SQL might have happened, **never**
start old application even if old ledger is reported; mixed/ambiguous state
requires separate approved recovery investigation or paired restore. Target-only
combined recovery is eligible only after exact entire 73/13 target was verified,
with current re-verification. No automatic restore, deletion of old clusters,
new credentials, broad grant/repin, new epoch, `--force` or reattempt. Preserve
sticky markers and recovery pairs for actual operator decision. A failure
of optional target Presence/Voice health may leave target services stopped;
never claim enabled or fall back to old source with target DB. A normal
same-schema release or automatic DDNS must refuse until resolved.

## Rehearsal and remaining blockers

Pure local test (fixture only):

```
python3 -B deploy/schema-guards/test-paired-73-13-maintenance-review.py
```

Actual isolated recovery fixture already exists at
`deploy/load/schema-paired-normal-m072-review/run-m013-paired-hosted-review.py`
using original M073 paired fixture infrastructure. Root verifies the immutable
hosted actual 73/13 capture, independent restore and scope-sensitive follow/read,
old quiet retirement, catalog and ACL. Ordinary 12в†’13 and exact current
readiness tests are in the registry candidate. New synthetic rehearsal must
exercise this **whole maintenance sequence** on actual disposable equivalent
72/11 active topology (real mTLS signed readiness and ordinary Voice/Data),
stop/barrier, old independent encrypted pair, explicit candidate migration
services, target independent pair, actual target 73/13 current signed
Presence/Voice/Board/Channel Info and fault injection before/after first SQL,
after owner migration, after target verification, during target feature resume.
Check absence of DND/Discussion capabilities and preserve exact historical
read semantics. Use existing hosted fixture and source manifest, never live
credentials. Actual current protected adapter implementation, marker conversion,
artifact/bind mounts, ingress barrier and writer sequencing remain blockers;
this inert contract must not be substituted for an executor. The currently
registered 72/11 release remains unchanged pending exact integrated review.

## Concrete production-side bounded adapter (inactive source review)

`deploy/schema-guards/paired-73-13-maintenance-adapter.py` now contains actual
old-controller preflight (`LivePreflight`), anchored exact stopped-writer and
old/partial/target catalogue evidence collectors, verified installed old/target
backup source-stack checks, secure Linux inherited-FD9 file primitive, and the
concrete combined marker journal. It imports the existing pinned original
`Host.inspect_current`, artifact `target()` and fixed runner read-only SQL
helpers for the **old** 72/11 admitted path only. No old controller pin was
modified or reinterpreted as 73/13. The exact controller inventory manifest
also binds the deterministic normalized Workspace cluster Compose pair, never
arbitrary patched Compose. Combined a439d7eb reproduces all 33 earlier schema
contract source pins.

The proposed ingress boundary is now precise: stop the exact dedicated Phara
Caddy container **first** (explicit approval for one ingress interruption),
then exact Messenger, SFU, app and platform under the common marker. Caddy is
not recreated or reconfigured; exact one-site Caddyfile, read-only bind and no
other product/DB published ports must pass preflight. Existing voice interruption
is explicit in the approved digest. The writer barrier and exact stopped IDs,
old/target durable anchors, network ID and both databases' exact current
catalogues are read independently. The intended future driver may restart the
same Caddy only after the new postpoint and target private/runtime readiness.
This avoids any unreviewed alternate public ingress rewrite.

The journal creates `.schema-maintenance.transition` durably **first**, then
incompatible, scoped `.presence-private.transition` and `.voice-regular.transition`
markers, retaining both original canonical enabled records. It binds exact
staged artifact/target source digests and explicit approval (including Caddy
and voice interruption). Only after each separately validated receipt can it
claim one fixed owner migration command; sticky `workspace-sql-dispatched`
precedes dispatch, exact actual partial 73/11 is independently checked, then
sticky `messenger-sql-dispatched` precedes the one combined M012+M013 migration.
No automatic reissue is provided. Old images are not a recovery command. The
immutable journal compare-and-replace uses secure O_NOFOLLOW/owner/single-link
mode0600 file checks, fsync of new file and directory. A crash during either
marker write leaves common+component interlocks; after final conversion common
is removed **last**, after exact both target records. Target Voice baseline ID
must come from a fresh actual target baseline, never the old historical ID or
fabricated active Messenger identity. Source hashes and target fresh signed
readiness/feature observations must bind both new records.

**Intentional live execution refusal remains:** the current real
`messenger_compose_setup` and `voice-regular-managed-executor.channel_info_setting`
refuse active Channel Info while `.schema-maintenance.transition` is present.
Do not unset or turn off that feature to evade the guard. The independent
backup-only status/capture driver and target helper installer under this exact
combined phase still require a separately pinned operational adapter/rehearsal.
The ordinary target `release-schema-gate`, Presence transition schema and
Channel Info controller must be promoted/reviewed together, including actual
fresh baseline/combined startup and ordinary future deploy compatibility.
Therefore the real `SecureStore.verify_ready_for_drain` and `verify_promoted`
explicitly refuse in this source; no journal write, stop, migration dispatch,
public restart or marker clear is admitted in production. Fixture in-memory
store tests exercise the actual journal and fault paths, not a bypass flag.
No CLI or deployment workflow was added. This is the concrete bounded adapter
and controller pin set, not permission to run it.

Local memory-only fault tests:

```
python3 -B deploy/schema-guards/test-paired-73-13-maintenance-adapter.py
```

Coverage: unapproved entry, crash before first component marker, exact fixed
stop order and IDs, prepoint binding, sticky single dispatch and actual partial
73/11-only evidence shape, rejection of unpromoted target controller, mid-commit
mixed marker crash retaining all blockers, common marker-last crash, exact
success only in the synthetic store, foreign health/source refusal. Actual
Linux secure filesystem and original Host/controller orchestration remain to
be exercised in a dedicated hosted disposable maintenance integration with the
new backup-only/promotion path; do not run on the real server yet.

## Concrete backup-only pathway and target controller promotion review

`paired-73-13-backup-only.py` is the fixed actual quiescent capture/status
adapter. It uses the original pinned local backup images, installed exact
helper stacks and existing `schema-backup-receipt.py`, not a new archive or
restore format. It requires the real sticky combined journal in
`writers-stopped` (72/11) or `target-schema-verified` (73/13), exact stopped
writer/ingress IDs, ordinary DB role/scope/catalogue, and zero writer backend
barrier before, between and after captures and receipts. Both backup image
IDs are explicitly bound to the exact approved operation and current old or
target release. Only fixed `workspace-backup` and `messenger-local-backup`
services may run with `--no-deps --pull never`; Compose environment contains
no feature flag or secret override. `messenger_compose_setup` remains the
ordinary runtime guard and is **never called** by this separate backup path.
No Channel Info setting changed, no runtime service started.

The Workspace one-time helper refuses non-empty storage and Messenger local
capture can rotate existing points. Therefore four separately pre-created
private ciphertext directories are required:

```
/opt/phara/.schema-maintenance/paired-<exact approved plan digest>/old-workspace
/opt/phara/.schema-maintenance/paired-<exact approved plan digest>/old-messenger
/opt/phara/.schema-maintenance/paired-<exact approved plan digest>/target-workspace
/opt/phara/.schema-maintenance/paired-<exact approved plan digest>/target-messenger
```

Parent directories are owned deploy account mode0700; exactly the four
ciphertext directories are uid/gid10001 mode0700. This source does not create
or chown them; actual separately authorized operator provisioning remains a
prerequisite. Check each initially empty in pinned helper image with no
network, read-only mount, small bounded container and no credentials. Never
reuse or delete existing `.workspace-backups`/`.messenger-backups`; dedicated
Compose overlays replace only the ciphertext bind destination for the two
backup/restore services. Read-only restore bind is available solely through
existing independently isolated restore projects; the adapter does not invoke
restore, and never fabricates `isolatedRestoreVerified`. The real receipt
must match the point returned by the immediately preceding capture, exact
scope, schema, PG17, helper stack and authenticated ciphertext and marker
hash; capture timestamps must be after the actual barrier and pair window
в‰¤30 minutes. Directory inode identity is checked before/after. Existing
restore receipts and cleanup proof are still required by the journal; if one
capture fails, retain both stores and explicit review rather than retry.

`paired-73-13-controller-promotion.py` and its exact manifest contain four
separate candidate copies, **not replacements of currently active scripts**:
ordinary schema gate `CURRENT=73/13`, scoped Presence transition `SCHEMA=73/13`,
Voice ChannelInfo exact 73/13 ledger guard, Messenger shell exact M013 guard.
The ordinary maintenance-marker refusal remains in both Voice/Messenger;
old 72/11 ordinary path fails target admission. The old controller can still
read and verify the source 72/11 active stack during maintenance, as its
canonical source bytes are unchanged. The projected target controller source
hash is in the actual approved preflight, not invented from target DB MAX().

Promotion verifies actual postpoint and stopped target 73/13 catalogue and
installed target backup helper stack. It requires the separate exact promotion
approval digest for the staged manifest, target artifact/revision/source hash,
and independent postpoint+restore receipt. Sticky `controller-promoting`
precedes any file write, every old canonical file is retained mode0400 before
any source replacement, each target replacement is compare-and-fsync atomic,
and all four target hashes are reverified before `controller-promoted`.
No automatic retry after partial promotion. The common and component markers
remain until the separate actual target runtime/ingress/SFU and combined-marker
review. The subsequent ordinary release source/artifact must include these
four canonical promoted versions; do not allow an old source release to undo
promotion. The actual production `SecureStore` currently still refuses real
drain and final marker clearance because full ingress/SFU continuity is not
yet reviewed; source promotion alone does not grant activation. The exact
promotion wrapper is concrete but has no standalone entrypoint or automatic
workflow. No DND/Discussion feature toggle is introduced.

Tests (local pure):

```
python3 -B deploy/schema-guards/test-paired-73-13-backup-controller.py
python3 -B deploy/schema-guards/test-paired-73-13-maintenance-adapter.py
```

Additional hosted disposable real Compose renderer (no containers or DB):

```
PHARA_PAIRED_BACKUP_RENDER_FIXTURE=1 bash deploy/schema-guards/test-paired-73-13-backup-compose.sh
```

Requires GitHub-hosted CI, no deployment secrets. Verifies both overlay merges
change exactly one ciphertext bind source in each backup/restore service,
restore readonly and no additional service/network/runtime changes. The
controller candidate tests check actual exact 73/13 schema and marker admission,
72/11 rejection, actual target ChannelInfo runtime guard still refusing common
maintenance marker, and fault-injected source promotion retention/sticky state.
The actual hosted renderer and subsequent full combined maintenance rehearsal
with public ingress/SFU proof remain required before any production invocation.

### Exact ingress/SFU source review (not activated)

`paired-73-13-ingress.py` (SHA256 `fa56f6e730e97a6214e2626319aa915fe98126fd80eb4bdb2ec912482ff3540a`) has a concrete fixed drain dispatcher for an already-approved original-FD9 combined journal: validates the same dedicated Caddyfile, exact Caddy tag and old immutable image ID, exact LiveKit v1.14.1 index/child and configured LAN TCP7881/UDP7882 only, no public writer ports, and exact old all-seven running project IDs. It writes one sticky `ingress-drain-dispatched` claim **before** the first stop. Stop exact Caddy ID first, then Messenger, LiveKit, app and platform, individually re-observing ID/anchor/running state. No Compose dependency startup or arbitrary command. Require only both DB IDs still running in `phara`, no foreign endpoints on any old writer network, and existing actual zero-client SQL barrier before `writers-stopped`. The production SecureStore still refuses beginning/clearing. Synthetic tests simulate command order and reject a foreign writer/extra exposed port; they do not prove host operation.

Target planner requires verified 73/13, exact postpoint and controller promotion, re-observes the stopped topology and target catalog/helpers, returns fixed no-deps product recreation with target artifact and existing active overlays, plus exact previously stopped SFU and Caddy IDs. `dispatchAllowed: false` is intentional. Old restart is never provided, and expressly refused after sticky SQL start. No user sees a public baseline with disabled flags. A target baseline Messenger ID is still required by the existing voice marker: baseline must exist only behind stopped ingress; ordinary active configuration files remain unchanged. Current source old `.messenger.release`/`.env` updates, target baseline receipt, verified target rendered topology, and exact target readiness collector under the sticky journal require a separate reviewed continuation. Existing ordinary same-schema render refuses Channel Info during this marker; do not override it or start through normal deploy.

**Actual media proof remains required.** `deploy/load/messenger-media-compose.sh` gives real isolated synthetic media counters on GitHub-hosted direct NAT mode, with no live credentials or devices, but explicitly builds a `phara_voice_legacy_media_fixture` Messenger binary, so that existing harness alone cannot establish the exact ordinary target voice path. Use its private namespace, literal candidate checks and generated tone receive counters for an actual ordinary old/target media adapter, with synthetic-only ordinary controller token admission. The separate paired maintenance mTLS readiness rehearsal proves authorized private readiness when green, not WebRTC media. Starting the same production LiveKit ID reopens its LAN UDP/TCP ports immediately, before Messenger can verify SFU control; a separately reviewed ingress/SFU hold (or explicit operator-approved limited reopening sequence) is needed. Caddy must stay stopped through target private readiness, marker conversion under the common lock and exact public-ready check, and be started last by exact old container ID. If public health fails, keep common sticky recovery state and stop exact target Caddy; never auto-restart the old application after SQL. A live call will disconnect during an approved drain; no continuity-without-interruption claim. No source edits here change production flags, firewalls, runtime files, certificates, keys or deployment markers.

Local test: `python -B deploy/schema-guards/test-paired-73-13-ingress.py` (4 synthetic unit tests, no Docker). Existing independent encrypted paired restore and real media fixture are separate gates; no hosted combined ingress+media run has been claimed.

### Read-only maintenance render and exact ordinary synthetic media review

`paired-73-13-maintenance-render.py` adds **read-only** fixed Compose config calls. Before any common marker, require the old ordinary ChannelInfo validator, exact source pins and active flags. Compare all rendered active configuration old vs target (only `phara:<revision>` images may change), and compare internal target baseline to active by removing only ordinary voice SFU service, two voice networks, Messenger voice network/runtime mount, and four voice flags; all Presence/Board/ChannelInfo/network/key/credential config remains exact. Complete config digests and approval/artifact bindings stay private; raw config is never printed. Following target schema, independent postpoint and promotion under FD9, render again and reject drift, returning fixed prefixes marked `dispatchAllowed: false`. This is not a way to invoke the ordinary same-schema ChannelInfo gate while a common marker exists, nor a runtime deployment. The existing production guard and source pins are unchanged.

Actual ordinary-media synthetic runner (separate hosted jobs for `old` and `target`):

```
PHARA_ORDINARY_MEDIA_SYNTHETIC=1 bash deploy/load/messenger-ordinary-media-review.sh old "$(git rev-parse HEAD)"
PHARA_ORDINARY_MEDIA_SYNTHETIC=1 bash deploy/load/messenger-ordinary-media-review.sh target "$(git rev-parse HEAD)"
```

Requires GitHub-hosted clean source, local empty Docker engine, locked `web` + `deploy/load` npm dependencies and Chromium installed as for existing media CI. Builds normal untagged Dockerfile from exact `ffe4...` old source or exact reviewed 73/13 target; checks actual product image ID, unmodified Messenger entrypoint, four explicit ordinary flags and exact bind mount. Synthetic provider directory root:0555, settings root:0444, secrets UID10001:0400, readonly bind, no ENV SFU origin/key or legacy tagged binary. Registry uses actual ordinary roles and exact numbered approvals, checks actual consecutive 72/11 or 73/13 ledgers. Real LiveKit pinned index/child, no published Docker ports, TURN off, control private IPv4. Real Caddy gateway with authentic ticket path plus fixture-only TLS certificate SAN 127.0.0.1; CA only in isolated browser NSS, no browser certificate bypass. Browser runs in exact internal SFU namespace with no default route and zero capabilities; fixed local TLS bridge; distinct actual sessions; private channel member authorization, denied outsider and wrong grant nonce; actual selected direct literal loopback media, generated tone in/out RTP and decoded samples/energy, three measured onsets, no device capture/ICE relay. Existing shared media peer only recognizes the additional exact synthetic HTTPS origin, preserving legacy HTTP fixture behavior.

Neither this separate old/target media matrix nor the paired DB migration fixture establishes full *same live SFU across target promotion* or proves host marker conversion. The synthetic runtime key install is the actual ordinary binary admission, **not** a fabricated live `.voice-regular.enabled` record. Final exact actual marker/baseline collector, public/private ingress hold and target-only implementation still required. No claim of uninterrupted call or public/WAN ICE. No production config, keys, markers or firewall modified. Local synthetic renderer tests (3), Node syntax and Bash syntax checks pass; actual hosted runs are pending.

Source pins:
- `deploy/schema-guards/paired-73-13-maintenance-render.py`: `f4a5afa9d5cdea4a8b2559e50c7fd3ef11575c16d38308ff27a9f9844eb96f6a`
- `deploy/load/messenger-ordinary-media-review.sh`: `321e45449ea441bf8a8b5bba99099d06ea94cf8ab4f945f095708d3d6abf8a37`
- `deploy/load/messenger-ordinary-media-browser.mjs`: `268bf0a96f61140bda60d86bedc91ff615bd2f1c6bdaedda6c117ffc17873f82`
- `deploy/load/messenger-media-peer.mjs`: `9754d2c0c6fda47aec5eecfb755739b00fc2c88534c33babac103614c62f9568`

Hosted ordinary media run 53106045453 reached healthy app/platform/Messenger/Caddy on both old and target, but the hosted Docker version omitted `.ImageManifestDescriptor` from container inspect. The corrected synthetic image identity path obtains public raw pinned index and exact amd64 child before any fixture credentials, verifies SHA256 of each against the original immutable index and child pins, verifies descriptor size/media type/platform and child config digest, then matches local image ID/RepoDigests/OS/architecture and actual running container `.Image`. No optional field fallback, mutable tag acceptance or pin weakening. The local raw-manifest helper tests exact and newline-display bytes, rejects changed digest/config/repository/architecture and duplicate platform/incorrect descriptor size. Actual hosted retry still required; no production image guard changed. Superseding fixture source pins:
- `deploy/load/messenger-ordinary-media-review.sh`: `699e902162a7e3ed97a3c7ecbd68801295d495ebcf7267428c64894a9349870e`
- `deploy/load/messenger-ordinary-sfu-image.py`: `d64f70b54f888d45f8cb042e7255f240a7672b7d42d9f257f63aec5f37bb49ff`
- `deploy/load/messenger-ordinary-sfu-image-test.py`: `4e4082b43a99c0d294200891a4848adfee30bbcb42d5e4267cda7f15c588ba15`

### Integrated actual same-pair recovery + ordinary direct media (hosted candidate)

Independent actual proofs completed: paired registry/encrypted recovery/private mTLS/Board/ChannelInfo/voice preferences run 53107536698 (exact fixture source `9b9caa6d`), and ordinary media matrix run 53112536815 (`df658a9d`), old actual decoded samples [240480,240000], target [240480,240480], three tone onsets, zero device captures, genuine HTTPS/cookie/nonce and outsider checks on each. They did not individually prove the same deployment pair's media before and after the numbered transition.

This review imports exact 9b9caa6d proven fixture files into df658a9d successful media tree (import commit `78a8c331`) and adds `run-maintenance-media-hosted-review.py` subclass rather than changing the inherited exact recovery/registry checks. It runs the unmodified old/target private readiness probes, then genuine ordinary app/platform/Messenger plus pinned SFU and Caddy on those **same source DB IDs**. Real old generated audio completes before old independent encrypted capture/restore; target real audio starts only after actual exact 73/13 and independently restored target postpoint. The original source row/catalogue/ACL fingerprints, old/target approved migration steps, partial-schema refusal, unchanged database anchor checks remain mandatory. Generated synthetic platform reader password, HTTPS sessions, exact private Presence/Voice root-owned mounted key files, active Board/Presence/ChannelInfo flags remain unchanged across the transition. Same SFU and Caddy container/image/mount/network IDs preserved, Caddy started last, stopped first, then Messenger/SFU/app/platform stopped and source DB writer barrier checked. Exact new application container identities must differ. Browser verifies actual secure cookie, signed tickets, owner/peer audio RTP/decode and tone, outsider/wrong nonce rejection, no real device access, no external discovery, and no credentials logged. The two isolation networks in SFU namespace have no default route and no published host ports. This is a staged synthetic media restart, not uninterrupted old calls or public Internet ICE. Same original sticky fixture marker records media startup/drain claims before actual dispatch and blocks old startup after SQL; separate existing pure combined journal tests still cover actual intended atomic marker ordering and fault cases. **Real production marker/source conversion and public ingress control remain unimplemented/unapproved**; do not activate or run live from this candidate. This integrated actual hosted run is not yet verified.

Run only on clean GitHub-hosted fixture engine with locked Chromium/npm dependencies, no production secrets, and flags `PHARA_SCHEMA_PAIRED_HOSTED_FIXTURE=1 PHARA_QUIET_SCHEMA_SYNTHETIC=1 PHARA_PAIRED_MAINTENANCE_SYNTHETIC=1 PHARA_PAIRED_MAINTENANCE_MEDIA_SYNTHETIC=1`:

```
bash deploy/load/schema-paired-normal-m072-review/prepare-maintenance-media-hosted-review.sh "$(git rev-parse HEAD)"
```

Reviewed hashes:
- `deploy/load/schema-paired-normal-m072-review/source.maintenance.sha256`: `d2ec5375c56e3175d4c9fd4c05ebf4c9a33dbc5f16e81b48a88eb73646eb2118`
- `deploy/load/schema-paired-normal-m072-review/source.integrated-media.sha256`: `e485be07710387fa5e2b69c1ad95851baa7e813c411ba43ffeb164037c2549b0`
- `deploy/load/messenger-ordinary-media-browser.mjs`: `a917de210990c1be083b05432745d5744c80d2dc2ee6eecd5d3cce4cb2906cae`
- `deploy/load/messenger-media-peer.mjs`: `abb4a0ce18b18203a9d63555816471ca1d5b17c7e55ff7c7332f68412453ee56`
- `deploy/load/messenger-ordinary-sfu-image.py`: `d64f70b54f888d45f8cb042e7255f240a7672b7d42d9f257f63aec5f37bb49ff`
