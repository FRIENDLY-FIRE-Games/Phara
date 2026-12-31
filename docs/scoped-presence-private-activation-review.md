# Scoped group/DM Presence activation boundary (OFF review)

Source-only successor of actual isolated M072/M010 transport PASS,
run52882801386 job163715413905 SHA745bfbd4, 2.95s, exact catalog/ACL and
cleanup containers=0 networks=0. Prior 71/9 proof remains separate.
No key generated, no overlay applied, no flags/listener enabled, no live
migration or real user data.

## Exact additive topology and real health

compose.presence-private.review.yaml is NOT loaded or copied by the ordinary
deployment archive. Explicit later-reviewed overlay only. Its sole network
presence-control is a private internal IPv4 bridge, IPv6 disabled, only app
and Messenger. Existing default, Messenger-control/data, regular voice
networks and bindings remain. Choose one unused RFC1918 /29 from actual
host route and Docker network inventory at installation. The app static
address must be usable (not network, gateway or broadcast). Do not use
the synthetic unit-test subnet without actual inventory. Ordinary startup
binds only that exact assigned address and matching /29, not wildcard,
loopback, public/default network or an address on another interface.
Messenger reaches https://app:8443 over their sole common private
network, TLS1.3, explicit DNS app SAN and independently verified SPKI.

The overlay adds 6 individual fixed RO file mounts per service,
create_host_path:false; it does not replace the entire /run/secrets
directory. No host port, Caddy change, platform/database/LK network
membership or private audience/ring/notification secret. All optional
Presence flags default 0, audience forced literal 0. Existing self
Presence flag comes from the previous verified Compose. Owner and
Messenger compile approvals remain false here.

deploy/presence-private-managed-contract.py is a pure in-memory
before/after rendered Compose validator. It verifies exact additive
network/subnet/address, service flags, preserved platform public signing
values, exact individual mounts, no additional dependencies, no new
ports, and exact unchanged remaining configuration (including Voice).
It has no Docker/file execution interface and never logs rendered
environment/config. Real Compose renderer/host network identity
acceptance remains for the later managed operator review; static YAML
and pure adverse source tests are not a claim of installed topology.

Once explicitly compiled/activated, startup still requires real
independent signed direct and members readiness before Messenger starts.
For a nonsecret subsequent current check inside the exact Messenger
container only, use:

    /usr/local/bin/phara check http://127.0.0.1:8080/internal/presence-review/local-readyz

This local endpoint is absent OFF. Activated it accepts only exact
IPv4 loopback peer+host, GET, no forwarding/query, returns plain
ready only after BOTH actual fresh authenticated mTLS readiness
checks and current exact local schema; otherwise 503/404. It exposes
no account/token/identity/keys and does not change ordinary readyz.
Health alone never authorizes projection or user permissions.

## Managed preservation and disable boundary

Current official deploy/vps.sh stages deploy/messenger-vps.sh, acquires
FD9 .deploy.lock, and existing .voice-regular.enabled canonical record
pins exact app/platform/Postgres/Messenger-Postgres/Caddy IDs, image,
mount/network/port fingerprints, Messenger ID and schema pair. The managed
voice executor verifies strict existing Messenger-control/data+Voice
control only; it correctly rejects unreviewed extra Presence
network/mount. DDNS uses that same executor/lock; schema-maintenance-runner
has independent FD9 lock. Do not activate overlay with untracked Compose.

This source makes .presence-private.enabled, .presence-private.transition,
.presence-private.rollback unconditional pre-stop ordinary deployment
guards including when Voice is enabled, and lock-time guards for
separate Voice/DDNS and numbered schema maintenance boundaries;
standalone Messenger topology actions also refuse. Any regular,
malformed, directory or dangling symlink marker denies, without
auto-removal or service writes. No change when absent. Existing backup
reads are unaffected. This is safe default-OFF source, NOT completed
automatic multi-overlay managed continuation. Until a reviewed typed
continuation exists, explicitly disable first before ordinary deploy.
The exact overlay/validator must be added to reviewed staged asset
allowlists in that continuation release, not copied out-of-band.

Before actual enablement the managed operator must implement the
same original-lock canonical state transition: private mode0600
owned marker binds exact release/image, current scope/incarnation,
approved network/subnet/app address, source/overlay/config pins,
baseline immutable container/image/volume/mount/network/ports
receipts, current 72/10 ledger, preserved regular Voice marker,
new exact app/Messenger IDs and private network ID. No key material
in marker. Validate installed and staged exact source, rendered
before/after via contract, actual network ID/labels/internal/routes
and no other consumers or host publication. Create sticky transition
BEFORE recreation; no writers stop on refusal. Same-schema app then
Messenger-only recreate under original lock, no PG/Platform/Caddy/LK
recreation or volume removal, preserve data. Real local readiness,
normal app/Messenger/HTTPS health and unchanged Voice SFU/PG/volume
invariants must pass before canonical enabled marker/state and exact
re-anchor of preexisting Voice record. No synthetic health substitution.

Disabling/rollback is explicit: same lock and exact original/target
same-schema image, remove only Presence flags/overlay ownership,
recreate app then Messenger using verified existing base+regular
Voice, verify both normal readyz and absent local Presence capability,
retain original DB/volume identities, regular Voice health and
ordinary current self Presence. Re-anchor changed app/Messenger IDs
in Voice record after actual health; remove only Presence network
after exactly zero endpoints and verified label/ID. Do not remove
root private credential files automatically. Keep sticky rollback
marker on ambiguous failure, no blind prior-schema binary restart.
Future normal updates must carry reviewed overlay and marker through
same managed stop/re-anchor/health sequence; do not weaken exact
voice/schema guards to allow arbitrary networks. This source blocks
rather than pretends that continuation is implemented.

## One bounded root-private install window after approval

Use already reviewed Ed25519 OpenSSL generation/verification commands
in ordinary-presence-private-startup.md (dedicated CA, app serverAuth
DNS app, direct clientAuth only, independent random 32-byte
request/response secrets, SHA256 DER SPKI pins). Group readiness keys
are domain-separated derivatives of independent directional keys,
not audience signing keys. No existing platform/gateway/webhook/voice
key reuse. Before install, root verify CA/leaf EKU, cert/key pairing,
distinct pins, directional key length/inequality without printing
values, normal expiry and future cert rotation window. Root-only CA
material is never mounted.

Do not run the old directory-mount recipe literally. Install under
exact new root-owned directories /etc/phara/presence-control/{ca,owner,messenger}
mode0700 with no symlink or preexisting conflicting path, individual
runtime files root:10001 mode0440 (existing ordinary runtime user
10001:10001, readonly bind, existing loader accepts0400/0440).
Owner: app-cert.pem, app-key.pem, peer-ca.pem, direct-peer-spki,
direct-request, direct-response (each prefixed phara_presence_).
Messenger: owner-ca.pem, owner-spki, direct-client-cert.pem,
direct-client-key.pem, direct-request, direct-response (same prefix).
Independent exact HMAC pair copied to the two scoped files; only
matching leaf/pin/CA per side. Root verifies regular single-link
file metadata, keeps CA private. Do not display or send any key,
secret, ticket, credential or account row. No root bypass; use
authorized admin window. Do not overwrite existing material; rotate
via reviewed protected stage/control restart, never disable TLS.

After actual normal product 72/10 deployment and subsequent managed
continuation+compile review, root config contains nonsecret exact
private subnet/address/current owner incarnation and flags. Actual
owner app-private/direct-provider/members-provider and Messenger
direct/members flags may become 1 together; owner audience remains0;
no automatic DND or mentions. Any mismatch, expired cert, stale epoch
or unknown readiness suppresses optional status and prevents activation.
User can validate current channel/direct chat in app, not an external
network test. No continuous group background refresh or full DND yet.

This candidate's pure bind/local readiness tests, exact overlay shape,
negative contract and marker guard tests are targeted source evidence.
The real new bind/topology and activation procedure must be tested
under controlled isolated or approved actual same-schema operation.
No production config/timer/keys/network changes are part of proposal.

## First activation under exact same committed release (review child)

The existing continuation requires an enabled marker and a different target
release; do not construct such a marker for first install. New source-only
`inspect-first`, `activate-first`, `recover-first` use the same fixed adapter,
original FD9 lock, current normalized Workspace selector, official stage and
artifact verification, exact stored release and product image. No operation
is run here. `APPROVED=False` remains and all four compiled scoped startup
approvals remain false. Audience/mentions/global DND remain OFF. An ordinary
release with no Presence marker behaves unchanged. The reviewed scoped
72/10 private transport and actual combined runtime proofs remain sufficient
for the already tested portions; only the new first host action needs review.

First deploy an independently reviewed same-schema release authorizing this
specific source and the four scoped-only owner/consumer startup checks (flags
still default0), and preserve the exact authenticated official source stage
and receipt. Before maintenance, root independently verifies all fixed six
per-side runtime files and the dedicated CA, validity/EKU/pins/independent
HMACs without printing contents, explicit collision-free /29 host/Docker
routing, exact empty labelled internal network with derived first gateway,
no conflict/unresolved transition; prepare exact canonical nonsecret env
receipt at `/opt/phara/.presence-private-managed/presence.env` mode0400 under
existing deployment owner mode0700 directory. These are prerequisites, not
created by the adapter. Root's independent current file/certificate checks
are needed because the deploy user cannot inspect the root-private key
contents before readonly mount. Actual constructor validates key/cert/pin
and signed readiness after mount; no metadata substitutes for it.

Protected operator arguments are exactly `inspect-first <verified-stage>
<current-release> <current-origin> <receipt-sha>` to the existing adapter,
under original inherited FD9. No pending archive delta stage/marker, no other
mode or Presence marker. Readonly inspection obtains real disabled baseline
(with exact empty precreated network), actual 72/10 schema/ordinary roles,
current scope/incarnation, image+source pins, normal+Voice anchors, fixed
voice flags and local readiness (requires disabled exact404), no public
private flags/listener. Both base/overlay Compose renders must match exact
additive contract. Output is bounded four-field nonsecret canonical JSON:
release, image, artifactSHA, baselineSHA, for explicit scoped consent.

The existing controller has no complete sticky no-new-joins + current/pending
session + SFU participant closure proof. Its pure idle branch therefore
requires independently verified exact process proof and cannot be invoked
by this host adapter. Do not infer idle from SFU health, DB count or elapsed
time. Instead *only after Roman explicitly accepts a bounded maintenance
interrupt in that exact first-activation window* (active voice calls may
disconnect; this is not an idle/silence claim), trusted host root writes the
fixed `/opt/phara/.presence-private-managed/first-approval.json` canonical
ASCII no-LF, root-owned, deploy-group, mode0440, regular single-link file.
Fields exactly: `kind=presence-first-interruption-v1`, fresh nonzero UUID
`nonce`, exact four preflight fields above, `acknowledgement=active-calls-may-disconnect`,
`issuedAt` and `expiresAt` Unix milliseconds (max5 minutes, current at apply).
No env or ordinary input bypass; this is an explicit trusted root-maintenance
handoff after actual owner consent, not a purported application credential
proof or automatic authorization from a source file. Do not stage a real
approval in the repo or reuse a previous nonce. No accounts are selected:
scoped read applies only to actual currently authorized DM peers and channel
members; no global presence lookup or pilot restriction.

`activate-first` takes the same four arguments. The disabled source refuses
before any live action. After independent release review/approval, it derives
same actual disabled baseline again, opens only the fixed root-owned approval
with identity/size/mode/race checks, validates exact fresh nonce+baseline+
artifact+release binding, writes immutable one-use `first-used-<uuid>.json`
under PRIVATE with exclusive create+fsync before sticky `.presence-private.transition`.
Nonce consumption before a crash cannot trigger another service write; no
service change before the transition commits. Re-read baseline/approval and
validate at the actual pre-recreate boundary; any changed anchor, expired
approval, missing role, source, network, or flags refuses. Existing fixed
`_compose_recreate_plan` recreates only app then Messenger, bounded each at
150s, no pull/build/deps; ongoing calls may disconnect within the explicitly
acknowledged operation. No SFU/PG/Platform/Caddy or volume recreation. No
schema write. Read actual signed dual scoped readiness (loopback only), normal
readyz/LAN HTTPS and Voice/SFU health, immutable durable anchors, exact added
readonly mounts, internal network membership and current scope/incarnation.
Only then re-anchor current Voice marker, create canonical enabled record,
fsync and remove exact transition. No fake scope/status, global notification
readiness, actual audio or WAN test required.

`recover-first` same verified current stage/image/receipt under original lock
requires exact first transition/rollback and consumed acknowledgement. A
pre-apply failure checks unchanged disabled baseline and does not recreate.
If first-applying is left interrupted, mark sticky recovery-required, derive
actual partial current anchors (only baseline or exact allowed added Presence
topology, same release; missing container/foreign/ambiguous state refuses),
run same-target disabled restore only, verify actual exact404/normal/Voice
and durable anchors and re-anchor Voice; keep rollback marker. Never use an
older image, remove data/secrets/network, delete consumed receipt, or auto clear
an ambiguous transition. If both enabled and transition exist due interruption
between final durable writes, refuse recovery automation and inspect exact
observed state under lock. If the root approval expires after new operation
starts, exact same-target recovery remains authorized by the immutable
existing consumed receipt; no new activation can use an expired receipt.
This review does not install/provision a live operator or relax any guard.
## Reviewed scoped release admission and retained exact stage

This follow-on changes only the four previously reviewed scoped read compile
approvals and the source operator/continuation approval to true. This does
not change any ordinary deployment flag/default, advertise an unavailable
capability, authorize audience/mentions/global DND, provision credentials or
run the first activation. The earlier false-gate statements describe the
predecessor review. Actual owner/Messenger request config, private mTLS,
current scope/incarnation and exact schema/role/readiness remain mandatory.
No pilot accounts; ordinary current authorized DM/channel membership only.
Default deployment has no Presence marker, does not load the review overlay,
retains existing self status, and does not read new keys/listen. Initial
activation still requires the separate explicit exact root interruption
acknowledgement from the previous section. No M011/schema work is included.

Official deployment cleanup removes the stage and exact successful artifact.
Do not wait until cleanup and invent an artifact receipt or reconstruct
archives from a same-source rebuild or installed image. After this exact
protected release build completes, before successful cleanup, independently
pin the official main workflow run/head SHA/build-attempt/artifact ID/digest
and app/backup archive SHA outputs as in `deploy-vps.yml`. Use the same
GitHub artifact-by-ID metadata and ZIP digest verification, fixed two regular
archive member names, size limits and independently verified archive SHA;
retain those exact `phara-image.tar.gz` and `phara-backup-image.tar.gz` bytes
in an authorized private project recovery workspace. Run the exact source's
`verify-deploy-images.py derive <private-stage> <sourceSHA> <appSHA>
<backupSHA> <runID> <buildAttempt> <artifactID> <artifactZIPDigest>` exactly
once from verified official artifact, preserving resulting receipt bytes
and its SHA. Never substitute a Docker image inspection or newly rebuilt
artifact for these received bytes. `verify-present` actually hashes both
transported archives, so a source-only stage is insufficient.

Use the exact official source revision + deploy-vps workflow allowlist
(including the registered source archive paths) to prepare a source-only
bundle, with no working-copy files, `.env`, secrets or user data. After the
same exact default-OFF release is committed/healthy, under original deployment
FD9 with no unresolved archive delta/other transition, prepare an independent
private fixed `/opt/phara/.release.<mktemp>` stage (existing ordinary random
alphanumeric stage convention, not a pending 32-hex delta token), deployment
owner0700, regular single-link files without group/world write. Transfer
verified artifact pair + exact receipt + exact source allowlist only via
already authorized pinned host transport; compare source/artefact/receipt
SHA to the independent retained copies. Do not retain or copy any staged
`next.env`, credential or production backup. Use the exact source's
`workspace-postgres-topology.py /opt/phara <stage>` under original lock to
verify the current normalized selector and render *only this stage's* two
Compose files to the actual installed workspace-v2 layout. No rewriting the
installed Compose or fake selector. Verify rendered Compose and every exact
`SOURCE_PINS` hash against installed same-release source. Run fixed
`verify-deploy-images.py verify-present <stage> <sourceSHA>`; it must prove
both existing installed app/backup exact immutable image identities without
loading or replacing. Keep the independent stage and original receipt until
first activation/any same-target recovery completes; do not obstruct official
cleanup or reuse a delta transition marker. If actual official artifact is
already deleted and no independently authenticated retained bytes exist or
current source/image is not identical, stop; use next official release's
retained artefact, not fabricated metadata. No secret file contents or real
operator action are performed by this source change.