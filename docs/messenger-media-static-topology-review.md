# Non-executable voice topology and minimal future rollout patch

Draft static review only, based on main
`e79f7b75c0ab3efd36c6a2ad94a1590da6b518bae6016bdafe67cd3befc6d100`.
No production commands, config change, DNS, cert issuance, host bind, activation,
normal deployment archive additions or executable Compose file in this branch.

`deploy/review/voice-topology.review.json` is sealed declarative data, not a
Compose or Caddy/LiveKit config. The published image **fixture pins** correspond
to exact accepted shared-SNI tests, not the current runtime's inferred image
ID. It has no service/command/ports-to-publish specification or real addresses,
secrets or certificates. Every activation/archive/normal registration permission
is explicitly false; private CIDR and WAN allocation are unresolved by design.
The proposed TURN certificate paths are not existing files. The strict
read-only `messenger-media-voice-topology-review.mjs --check` compares exact
data and emits only fixed categories with executionAuthorized:false always;
no apply mode. Tests deny extra/changed fields, public control/relay exposure,
wide trust, image drift, weakened TLS/ACL or resource limits, and production
tar/compose registration. No Docker rerun needed just to compare static
policy: the real mechanism was already tested independently.

## Existing accepted fixture evidence (unchanged)

- [#167](https://github.com/FRIENDLY-FIRE-Games/Phara/pull/167), exact
  7fd78ccc630ca1d892fc51ee1f37554844c75f43f582770a735b8bf462894890,
  [52507403030](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52507403030),
  direct and forced TURN/UDP and TLS, including shared SNI real synthetic audio.
- [#187](https://github.com/FRIENDLY-FIRE-Games/Phara/pull/187), exact
  4b136835ce8eaf1df64c1fe6b47adb3d0cd8dbef3e9d9efa553870aaaa7fe5e4,
  [52513382878](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52513382878),
  pinned disposable actual cutover/rollback both success and induced failure,
  exact original Caddy/image/mount/network and volume sentinels.
- [#192](https://github.com/FRIENDLY-FIRE-Games/Phara/pull/192), exact
  ada5612ef22f4c9d34be728197b79b4f93520004a11ad7d7081264a4af131007,
  clean disabled guard-only cherry-pick with exact #176 patch, local and targeted
  hosted guard/rollback tests green; full general CI pending when this plan
  written. Not merged or installed here. Do not assume interlock present.
- Separate disabled review manifest prototype 83330db4 pinned older main;
  refresh exact baseline after any new main/release and real read-only evidence
  under owner scope. It cannot authorize execution.

## Minimal future production patch, after explicit review/approval

1. **Disabled interlock first.** Review exact current main and fresh deploy
   source, put guard-only patch in a normal reviewed release only with owner
   approval for its ordinary availability effects. No new services, ports,
   certs or flags, preserve current Caddyfile/Compose/data. Confirm health and
   actual installed guard file, exact marker and unchanged voice off. Never
   merge drafts in order to activate voice. A missing or malformed pilot marker
   blocks ordinary deploy; backup create/status remain independent.
2. **Allocate exact private topology** only after read-only collision check of
   actual Docker networks/host routes. Separate private signaling control
   network (messenger and LiveKit only, embedded 7880 never public); TLS
   backend network exact mux/Caddy/LiveKit with source allow /32 only. Do not
   copy synthetic 10.77.* or benchmark IPs. Public candidate is exact verified
   current global WAN IPv4, not yesterday's IP or a PC VPN. DDNS gate and
   dynamic node-IP admission deny until fresh convergence and external proof.
3. **Separate optional bundle review**, never normal compose or registration:
   future `compose.voice-pilot.yaml`, exact scoped HAProxy config,
   explicit private LiveKit YAML and Caddy listener wrapper change. These
   files do not exist as executable production artifacts here. Keep normal
   deploy tar allowlist unchanged for topology review. A future disabled
   optional asset package must be independently reviewed, signed/fingerprinted,
   installable without starting services and invoked only by explicit
   authenticated maintenance path. Do not auto-append to existing
   messenger_active. Validate actual normalized config and no unintended host
   publishes in disposable isolated fixture before any actual host mutation.
   - HAProxy tested image digest, exact app+turn SNI, no broad suffix/default
     backend; TLS passthrough with PROXY-v2 to private Caddy/LiveKit listeners;
     reject unknown/no SNI/plain, no direct accessible backends.
   - Preserve exact original canonical Caddy config source and actual route
     auth/log/internal ACL; add PROXY listener wrapper before TLS, trust exact
     mux /32 only, fallback reject. Preserve original Caddy image after
     actual immutable digest verification, data/config volumes and certificate
     storage. Keep existing TCP80 for ACME and redirect; no UDP443 in pilot.
     Validate real certificate renewal on app SNI passthrough separately.
   - LiveKit pinned image v1.14.1; private 7880 signaling; TCP7881,
     UDP7882 mux, TURN UDP3478, private TURN TLS5349 advertises external443.
     Set use_external_ip:false and node_ip from verified current WAN, exact
     trusted proxy CIDR, external_tls:false, no broad restricted-peer CIDRs.
     Separate owned read-only cert/key paths (proposed
     /run/phara-voice/turn/tls.crt and .key). No actual key/credentials in
     repo, no fixture CA. Relay UDP40000–40063 private only; no WAN forwards.
     Caddy/HAProxy/LiveKit image pins and digest/port behavior proven by the
     isolated tests. Cap SFU 512 MiB/2 CPU, one two-account canary room
     (not already implemented; existing global flag cannot restrict this).
4. **Admission and certificate lifecycle first.** Production voice,
   PHARA_NATIVE_MEDIA_SPIKE and PHARA_DESKTOP_CAPTURE_SPIKE remain absent/
   false. Implement exact reviewed canary account/room admission, WAN/expiry/
   actual node readiness and fail-close; no global feature toggle alone.
   Cert renewal automation must validate chain/SAN/key pair privately; LiveKit
   v1.14.1 loads TLS cert at listener initialization, so planned drained restart
   with separate owner approval is required, not assumed hot reload.
5. **Explicit owner preconditions**: current router WAN and IP reservation,
   dedicated TURN name/DNS method, public TCP7881 UDP7882/3478 forwards to same
   LAN host only, trusted TURN certificate lifecycle, chosen maintenance
   and rollback window/verified recovery. Two consenting real devices on
   independent WAN paths and two test accounts plus nonmember role. No
   credential transfer in chat, no changed router rule until separately
   authorized; existing TCP80/443+SSH unchanged, no public 7880/5349/relay/
   UDP443/Caddy admin.
6. **Actual transition** only after approved manifest and lock, separate
   reviewed production executor and exact original receipts. Existing #187
   synthetic executor proves physical handoff mechanics only, not production
   authorization. No config/toggle executor in this branch. Before pilot
   activation verify exact public readiness/ACL and TLS/relay; on failure
   admission off, stop only known SFU/mux, restore exact original Caddy
   canonical config/image/mapping/volumes and public health, preserve all
   original data. Verify recovery and voice off, never compose down -v;
   unresolved state retains markers and denies deployments.

No actual values were collected or materialized by this static branch. Review
and synthetic tests only, main and live server untouched.
