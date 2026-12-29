# Voice pilot deployment interlock and rollback review — not an activation script

Local candidate from accepted hosted SHA
`7fd78ccc630ca1d892fc51ee1f37554844c75f43f582770a735b8bf462894890` (#167).
No DNS, WAN port, certificates, credentials, production command, service flag,
or deploy was changed by this candidate. See the separate WAN review-only record
for the exact accepted synthetic evidence and actual read-only inventory.

## Implemented safe prerequisite

- `deploy/voice-pilot-guard.sh`: no activation capability; any existing
  `.voice-pilot.enabled`, `.voice-pilot.transition`, `.voice-pilot.rollback`
  (including malformed entries or dangling symlinks) blocks ordinary VPS release
  and text prepare/enable/disable under existing `.deploy.lock`. Existing
  encrypted backup status/create paths stay independent and are not blocked.
- The guard is in the real explicit GitHub deploy tar allowlist and messenger
  installed files. Missing or symlinked staged/installed guard fails closed.
  If markers absent, no extra Compose service, port, flag, config or behavior:
  text preparation/deploy path remains exactly its existing one.
- `deploy/load/messenger-media-pilot-rollback.mjs`: pure named-step planner,
  not an executor. Requires same project, existing text-v1 marker, no conflicting
  text transition, exclusive lock, pilot rollback transition, and exact original
  fingerprints of every original project volume (including app, both DB and Caddy
  persistent volumes). It orders disable test admission, stop only known SFU,
  stop only known mux, recover exact original Caddy config/image/80+443 mapping,
  verify HTTPS/text ACL/voice off/backup health, then mark completion. Unknown
  Caddy identity/config/ports or volume drift requires operator review.
- Disposable tests: existing command-log mocked deploy runner exercises original
  flows plus guards; pure Node planner tests assert ordered operations and fail
  closed for malformed/missing/conflicting evidence. No pilot marker is created
  by production code here; it cannot start LiveKit or HAProxy.

## Why this remains separate from production activation

Current release `deploy/vps.sh` rejects changed Caddy/dependency hashes,
`messenger-vps.sh` validates exact protected Caddy source and text marker, and
its normal active Compose includes only compose.yaml + compose.messenger.yaml.
A separate reviewed pilot executor must therefore be installed/rehearsed after
this interlock is deployed in a normal reviewed release with voice OFF; it must
hold the same deployment lock and require normal release to be paused while any
pilot marker exists. Do not weaken existing mount/marker checks or use an
ordinary deploy to recover a voice pilot. Never run this branch's synthetic
fixtures on a real host.

## Exact staged executor specification for next separately approved implementation

### Prepare (no public changes)
- Under same existing project/lock, verify .messenger.enabled has exact text-v1,
  no .messenger.transition or pilot marker, canonical Caddy config source
  /opt/phara/deploy/Caddyfile.messenger, private config/auth permission and current
  immutable Caddy and application image identities. Agent must read only
  non-secret targeted inspect fields. Validate exact existing backup status
  and a recovery rehearsal first. Save original Caddy file bytes, SHA-256,
  normalized TCP80/443 host bindings, image ID, exact marker and every original
  project volume fingerprint (name, mountpoint, driver, created time and labels,
  compare exact normalized records; no database read). Save only scoped receipt
  and original config in a private owned 0700 pilot state directory within
  /opt/phara, files 0600; no full .env copies or credentials in logs or repo.
- A reviewed dedicated compose.voice-pilot.yaml would be included explicitly
  only in the pilot executor, never main/default compose. Keep normal Caddy
  mount source canonical, Caddy TCP80 and exact caddy-data/caddy-config volumes;
  override Caddy port list to TCP80 only; private TLS443 on exact private network
  where mux can exclusively reach it. Mux owns public TCP443 only, dedicated TURN
  exact SNI with PROXY-v2 and exact private source /32, internal LiveKit TLS5349;
  candidate pinned images and validated internal networks. No signaling 7880 or
  relay range host-published. Actual network addresses are chosen only after
  collision-free review, not fixture addresses. Keep existing secure Caddy
  routing, headers/ACL and cert storage. Stage original and pilot Caddy config
  digests and exact known Caddy image, normalize approved pilot port map (80 only)
  in receipt. Validate both configs via non-serving Caddy validate and HAProxy -c;
  suppress secrets in output. Validate Compose with targeted parsed structure,
  not full interpolated config emitted. Separate private voice config/provisioning
  and approved cert lifecycle; don't copy test credentials or synthetic CA.
- Implement test-only room/account admission (existing global PHARA_VOICE_ENABLED
  alone is insufficient to restrict a canary), WAN/DDNS gate and external
  reachability before opening joins. Keep absent/false flag while preparing.
  No public DNS/router/cert change until separate explicit owner approval.

### Activate (separate approved maintenance)
- Under lock, create owned transition journal atomically before mutation (never
  remove stale marker implicitly), revalidate baseline receipt, current WAN/DNS,
  trusted TURN cert, firewall/ports and exact backup. Build/start private SFU
  with admission closed; no production users. Use atomic staged config bytes at
  the original canonical Caddyfile path (bind-mounted inode requires controlled
  Caddy recreation), preserve existing volumes. Recreate only Caddy against
  reviewed pilot overlay, leaving public TCP80; verify mux bind available then
  start only mux to own TCP443. Verify public HTTPS readyz, unauthenticated
  service/session 401 and internal ticket 404, exact SNI/CA/turn auth, no public
  control ports, current WAN candidate and actual media. On any failure launch
  controlled rollback or leave journal/markers closed for operator, never clear
  uncertain state. Enable bounded test account admission only after all gates
  and separate owner consent; existing text marker unchanged.
- Persist completed .voice-pilot.enabled only once full gated validation passes,
  remove transition journal atomically under same lock (normal deploy remains
  frozen until pilot rollback). Do not merge this marker guard or networking
  candidate as implicit permission to activate.

### Rollback (dedicated command, not text-disable)
The eventual reviewed executor will follow the pure planner and must use fixed
validated arguments, never user-constructed shell strings. Reacquire same lock,
write .voice-pilot.rollback atomically without deleting existing markers,
verify original receipt and exact current known pilot/original state. If
uncertain/failing, keep marker(s) and deny release. Disable pilot admission
(PHARA_VOICE_ENABLED absent/false) by restoring reviewed normal messenger
environment/compose, recreate only messenger if needed; stop only pilot SFU to
end media, stop only mux to free TCP443. Verify mux not occupying 443, restore
exact original canonical Caddy config bytes/digest and original Caddy image and
port map. Targeted restoration command shape, not approved for execution:
```bash
# Actual arguments must match previously verified existing deployment receipt;
# no pilot override file in this command.
docker compose --project-name phara --project-directory /opt/phara \
  --env-file .env --env-file .messenger.env --file compose.yaml \
  --file compose.messenger.yaml up -d --wait --wait-timeout 60 \
  --no-deps --force-recreate caddy
```
Original project volumes remain attached unchanged. Verify exact Caddy mount,
image and TCP80/443 mappings plus original volume fingerprints, public
HTTPS readyz, text 401/404/healthy, voice capability absent, fresh verified
backup. Only after all verified, remove exact pilot markers/owned pilot-only
services or networks; never use compose down -v, remove production volume,
change deployment markers, run migrations or broad Docker cleanup. A partially
completed rollback may show mixture of exact known original/pilot Caddy
config/port map; unknown source, image, digest or extra bind fails closed.
Preserve existing data and actual Caddy storage.

## Disposable future integration acceptance (before any real host attempt)

1. Caddy/workspace/text fixture with baseline image/config hashes, project
   volume IDs/metadata and existing text marker. Test normal release while
   voice off stays identical; guard absence rejects malformed staged tar.
2. Stage explicit allowlisted artifact package in scratch directory with
   synthetic keys; validate exact Compose and configs, no ports exposed to host
   or external network, no production secrets/data. Synthetic tests only.
3. Exercise prepare/cutover/rollback success, forced failure after each exact
   mutation (marker write, Caddy file replacement, Caddy recreate, HAProxy bind,
   cert/TURN reject, startup, health, admission, SFU stop, mux stop, Caddy
   restore, health/backup). Verify markers remain if in doubt, default deploy
   blocked, text marker untouched, no database migrations/volume removal,
   restart/retry safely converges, locked concurrent deploy refused.
4. Verify rollback exact original config/image/published map and same volume
   fingerprints + app/text readiness and unauthorized route checks. Test
   malformed markers, symlink, lock mismatch, unexpected port/already running
   process, stale backup/WAN observation, root-path escape, missing guard
   artifact, unknown image and volume drift. Prove no capture or public listener.
5. Only after disposable actual integration succeeds and owner approves, plan
   real WAN windows per separate WAN review-only document.

This candidate deliberately implements interlock and proof planner, not the
production executor; actual Compose/cert lifecycle/canary admission and
rollback transaction need review and tests above before any real mutation.
