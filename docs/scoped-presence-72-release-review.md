# Dormant scoped group/DM Presence, exact ordinary 72/10

This candidate preserves ordinary self presence and normal channel
Files/Info/Board. No new public port, credential, Compose overlay, schema
migration, listener activation or active capability is introduced. Existing
compiled owner private listener and Messenger direct approval are false;
new members-provider/consumer approval constants are also false. Exact
M072/M010 ledger and catalog readiness come from registered schema72
checks already in the base. DND/quiet policy and mention delivery remain
independent and must not be inferred from this data-read transport.

## Verified predecessor and changed-schema gate

Historical exact review branch 47fc865c3b9dc6e02c6e5888b854bfd9740e9db67df1d61e033c1d8bea95f8f7
passed actual isolated hosted run 52881860694, job 163712276734, at
01:53:01 UTC: TestPresenceM071PrivateTransport PASS (2.57s), exact
registered owner71/Messenger9 PG and current catalog/ACL, actual
loopback mTLS scoped owner/consumer and exact cleanup containers=0
networks=0. Prior failed fixture-name setup remains in its own history.
This actual result is NOT a deployed listener or 72/10 acceptance.

This candidate reuses that source while preserving the base's exact
schema72.CheckOwner and CheckMessenger guards and 72/10 readiness
constants. Its tagged fixture and offline runner now use canonical
M072/M010 approvals, old predecessor pins, current exact ACL/catalog,
the same ephemeral actual mTLS transport and the same adverse assertions.
Group gives no per-user timestamp, unknown is never offline; DM known
last-seen only for the selected authorized pair. Actual PlatformFacade
identity is verified by its in-process real handler; no claim of separate
platform-service network identity in this synthetic fixture. Group scope
binds current channel version and immutable row IDs, max128, current
human viewer/session and owner incarnation. Directional group readiness
has separate MAC domain; direct/audience proof cannot substitute.

Native focused Go tests for presence/auth/Messenger and both startup
packages, final tagged compilation, 13 selected Node model tests
(including Files regressions) and strict TypeScript compile passed.
Actual 72/10 PG/mTLS fixture has not been run here. Because exact
registered schemas changed, one narrow new actual gate is needed before
activation approval. No redundant old fixture or WAN test required.
Use the normal protected CI for compiled product; review/run separately
only the exact new target synthetic script:

    PHARA_PRESENCE_M072_SYNTHETIC_RUN=1 \
    PHARA_PRESENCE_M072_EXPECTED_SHA="$(git rev-parse HEAD)" \
    PHARA_PRESENCE_M072_GOMODCACHE="$RUNNER_TEMP/presence-mod" \
    PHARA_PRESENCE_M072_GOCACHE="$RUNNER_TEMP/presence-build" \
      bash deploy/load/presence-m072-transport-review.sh

This requires a fresh GitHub-hosted Linux x86_64 runner, exact pinned
public Go/PG images, locked public Go proxy/sumdb warm cache (module
cache readonly during fixture, source readonly), no actual secrets or
deployment. The dedicated 71/9 review workflow is intentionally not
included. No ordinary deployment is triggered by this script.
Exact successful completion must include current schema checks,
actual tagged fixture PASS, final Messenger10 ACL/catalog and zero
labelled resources. No assertion may be relaxed to obtain a green run.

## Later controlled private activation (not this candidate)

1. Complete registered 72/10 official product deployment and exact
   paired recovery readiness. Run the above one target scoped gate and
   preserve exact positive source evidence. Review a small subsequent
   change to compile approvals, with flags still default 0 and
   mention-audience approvals left false.
2. Review the existing dedicated private topology recipe in
   ordinary-presence-private-startup.md. The prior review overlay
   compose.presence-private.review.yaml exists in the earlier review
   source, not this product commit; it is deliberately not copied or
   auto-loaded here. Before activation, produce a reviewed ordinary
   managed lifecycle extension with exactly one internal network
   joining only app and Messenger, preserve current voice/topology and
   DB identities, no published port and no Caddy /internal route.
   Refuse an ordinary deployment that would silently remove private
   control, revert enabled flags, or attach additional services.
3. One authorized root operation creates protected dedicated CA and
   distinct client/server PEMs (TLS1.3, serverAuth DNS app,
   clientAuth Messenger), SPKI pins and independent 32-byte directional
   HMAC keys strictly under /etc/phara/presence-control. Runtime mounts
   immutable root-reviewed UID/GID10001 mode0400 files at the existing
   allowlisted /run/secrets paths, no values in repo/env/logs. Actual
   owner epoch and server scope are obtained from exact current
   registered DB, not from stale/synthetic config. Preserve existing
   application/platform signing authority. No audience/ring/notification
   secret is needed for scoped reads.
4. App starts first under reviewed lock/config with exact
   PHARA_PRESENCE_PRIVATE_ENABLED=1,
   PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED=1,
   PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED=1; Messenger then uses
   PHARA_PRESENCE_DIRECT_ENABLED=1,
   PHARA_PRESENCE_MEMBERS_ENABLED=1. Both bind the same current
   PHARA_PRESENCE_CONTROL_INCARNATION. Keep audience provider and
   notification features OFF. Actual signed direct and members
   readiness from trusted mTLS client is mandatory, alongside current
   local ledger/catalog, authenticated viewer, current member roster
   and owner session; a static flag is not a capability.
5. Existing selected DM and participant panel render current known
   samples only under both current capabilities; after expiry or
   identity/selection change they clear. Members panel explicit
   refresh is bounded; continuous background watch is separate work.
   If a readiness/identity/rollback condition fails, withhold optional
   capabilities and restore reviewed disabled same-schema app/Messenger
   configuration while preserving all data/voice and existing self
   status. No old binary on any incompatible schema.

No operation in this section has been performed or approved by this
source. Roman's normal in-app use can validate the user-visible feature
after controlled activation; do not generate separate external media tests.
