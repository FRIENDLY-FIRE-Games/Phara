# API-only deployment (staged migration; NOT a production cutover)

The server address remains an HTTPS API endpoint. When native clients carry their
own versioned UI, a browser GET/HEAD to `/` returns a blank 204, and legacy static
paths return 404. API authorization, permissions, rate limits and data validation
remain essential: not serving HTML is not an authentication boundary, and any
HTTP client can still send API requests. A public source repository is separate
from the security of the deployed environment.

## Stage 1: candidate build and trust boundary

* Keep the existing web-serving image throughout stage 1. Stage 1 changes only the native clients, shared UI and hosted test/release packaging. Existing installed clients and browsers continue to work.
* In a clean, trusted release checkout, perform the normal pinned web build
  (`npm ci --ignore-scripts` and normal reviewed build steps in `web/`). Stage only
  the explicit 23 compiled UI assets with `node web/stage-native-ui.mjs desktop`
  or `node web/stage-native-ui.mjs android` (from the repository root). Do not
  include arbitrary files, service workers, credentials, or source maps.
* Opt-in desktop package: set `PHARA_BUNDLED_UI=1` before the normal desktop
  package command. Its prepare step stages the assets and writes a mode marker;
  the packaged app reads the marker, never environment settings at runtime. The
  manifest and all asset digests are validated before use; no remote UI fallback.
* Opt-in Android APK: stage `android` after any Gradle clean, then set
  `PHARA_BUNDLED_UI=1` for the normal Android build. The staging directory enters
  APK assets only in that mode. APK signing and existing release-signature checks
  remain mandatory. In this candidate, bundled APK minSdk is 28 (Android 9) to
  guarantee a fresh WebView data directory without silently copying old workers or
  credentials. The ordinary remote-UI APK remains minSdk 26 during the transition. Android 9+ is the accepted new minimum; notify Android 8/8.1 users before API-only cutover.
* Hosted test-only Windows and Android CI compile the exact web bundle and verify packaged resources without production secrets. The existing separate protected Android signing job is unchanged. Release preparation snapshots the public repository variable `PHARA_BUNDLED_UI_RELEASE` (default `0`, only `0` or `1` accepted) once for both platforms. Leave it at `0` until the signed-package and supported Android migration gates are accepted; do not revert it to `0` after API-only server cutover.
* Browser navigation in the native client permits only `/` and `/messenger/` at
  the exact chosen HTTPS origin; static assets come from the packaged bundle.
  Electron's per-server HTTPS handler forwards only same-origin API requests,
  forbids network redirects and uses the same isolated browser session. Android
  serves static assets from Android AssetManager; Chromium continues API and WSS
  traffic at the same origin. Both have a narrow content policy and no worker
  registration. The legacy remote-executable UI mode remains the default until
  this opt-in path is validated, so the existing release remains compatible.
* Existing native server/tab registry is retained, but the bundled profile storage
  namespace is new. Users sign in again; no old cookies are imported. Electron
  clears both profile namespaces when removing a server. Android keeps the old
  data directory isolated for rollback; before production migration, require a
  verified old-session revocation and secure old-profile cleanup strategy. Never
  silently re-enable a remote renderer as fallback from an invalid bundle.
* Recovery/activation links no longer need a hosted root UI: paste the full
  HTTPS link from the selected server into the native login recovery form. Only
  exact expected links are accepted; tokens are not navigated to or persisted.
  Desktop CLI: use `phara login --no-browser`, paste the printed approval link
  in the selected server's native Account Settings CLI/API authorization form,
  confirm, then explicitly open the verified local CLI callback on that desktop.
  For ordinary document, space and channel links, open a new native launcher tab and paste the full selected-server HTTPS link into вЂњРћС‚РєСЂС‹С‚СЊ СЃСЃС‹Р»РєСѓ PharaвЂќ. Only exact known routes and bounded IDs are accepted; the current native tab identifier wins, and activation/CLI tokens are excluded. This does not register an OS deep-link protocol. Do not publish a GUI-less cutover until this and email recovery work in real
  signed clients. CLI/API token auth and MCP remain available.

## Android support and migration

Android 9 (API 28) and later is the accepted minimum for the new bundled client.
The ordinary remote-UI APK remains compatible with API 26/27 during the transition;
Android 8/8.1 devices cannot install the new APK and are no longer supported once
API-only mode is activated. Announce this change before cutover. Users of supported
Android and desktop versions must upgrade to the signed bundled client while the
web server still works and sign in again once: credentials and service workers
are intentionally not copied from the old profile. The server-side data persists.
Do not enable the bundled release or disable the old web server until signed
installed-client login, update and real Android WebView/device checks pass.
## Hosted installed-client rehearsal before the release opt-in

After this workflow change is reviewed on current `main`, explicitly dispatch
`Phara native client releases` with **both** `rehearsal=true` and
`rehearsal_bundled_ui=true`. The second input is rejected without the first.
The run snapshots bundled mode for both platforms without touching
`PHARA_BUNDLED_UI_RELEASE`, embeds a fresh test-only RSA public key (the private
key is discarded), and signs the Android APK with a fresh disposable PKCS#12 in
the rehearsal-only step. No production signing secret, publication, release tag,
VPS operation, or user account is used. Rehearsal artifacts expire after one day
and successful acceptance cleans only its exact artifacts.

Windows acceptance installs the exact rehearsal NSIS on a clean standard
GitHub-hosted Windows runner, checks the installed EXE/ASAR SHA against the build,
validates all 23 packaged assets, launches the real installed app in a disposable
profile, and exercises the existing two-peer synthetic HTTPS login, activation
link, strict Origin/cookie/range/WSS, launcher and actual messenger send/render
scenario. Only the exact freshly generated, short-lived, self-signed localhost
leaf certificate is added to the existing CurrentUser Root store of that
disposable hosted runner using Microsoft's documented
[X509Store Add/Remove](https://learn.microsoft.com/dotnet/api/system.security.cryptography.x509certificates.x509store.open).
The read-only inspection and mutation both match the exact thumbprint and
SHA256 of the public DER; a pre-existing identical certificate is refused,
post-add presence and post-remove absence are independently verified, and a
store policy denial or bounded timeout fails the rehearsal. No TLS verification
is disabled, no other trust store is modified, and only the owned fixture
certificate is removed. Actual hosted store acceptance remains required.
Windows NSIS does not have a production Authenticode certificate configured here:
package integrity and updater RSA manifest signing are separate from Authenticode.

Android acceptance downloads the exact rehearsal-signed immutable APK by artifact
ID/digest/hash, verifies its certificate, package/version, minSdk 28 and packaged
asset digests, then installs it on a disposable standard hosted API33 Google APIs
x86-64 emulator with hardware acceleration. It verifies the installed APK hash,
opens real native chooser/login screens, tests two isolated local HTTPS servers,
exact Origin, cookie isolation, absence of remote UI requests and retained
session after relaunch. The CA is trusted only inside that disposable userdebug
emulator, never in the app or any real phone. KVM, emulator image availability,
actual WebView features and all runtime assertions must pass; inability to run
is a blocker, not evidence of compatibility. API33 runtime is not proof of API28
runtime or a physical device. No personal computer is used as a runner.

This rehearsal deliberately cannot update production-installed clients: the
Android signing certificate and embedded release RSA key differ from the stable
identities. It does not publish an update or establish a real production upgrade.
After rehearsal passes, a separately authorized stable signed bundled release
while web is still online must be checked for real installer/updater identity,
existing client migration, activation/recovery/CLI, and actual Android WebView
on a supported device. Keep `PHARA_BUNDLED_UI_RELEASE=0` and API-only gates off
until the appropriate acceptance is complete. A failed or skipped acceptance
must never be reported as a successful installed-device test.
## Separate hosted Windows acceptance increment (not a release)

The latest actual installed Windows rehearsal at run **52091755502**,
job **161072081168** (source `916ac7f`) verified the silent NSIS install and
exact installed EXE/ASAR, then failed at the disposable current-user
`certutil` import (exit 1). The earlier run **52083002856** timed out at the
same certificate-import stage. PR #138 (`df9b1d7`) replaced that fixture-only
operation with the exact current-user X509Store helper; its ordinary Windows
CI passed, but the installed acceptance was skipped by the release workflow's
PR guard. That is not a successful installed-client test.

The dedicated PR branch `test/windows-installed-bundled-rehearsal` reuses the
existing official GitHub-hosted Windows CI's exact ephemeral bundled installer
and already installed pinned Playwright dependency. Only that same-repository
PR on a GitHub-hosted runner runs the additional installed acceptance step.
It verifies the same installed EXE/ASAR and asset manifest as the release
rehearsal, then exercises the exact installed runtime against the two isolated
synthetic TLS peers, normal certificate checks, session/cookie/Origin and
negative cross-origin assertions. Only the exact disposable public certificate
may enter current-user trust; the X509Store helper verifies and removes it.
The same exact generated public certificate is the child-only Node extra CA
for its Node HTTPS server-probe path; the packaged Electron/Chromium runtime
launches without the unpackaged harness or a certificate-error override.
Any policy denial, prompt timeout or missing trust remains a failure. No
production signing key, upload, publish, actual user device or OS trust change
outside the disposable runner. This gate still needs a real hosted run.

Android remains independently blocked. PR #140's actual official API35
provider job **161132802863** (run **52110705944**) proved two distinct
WebView profile identities with WebView 124.0.6367.219, not TLS. Its signed
APK rehearsal job **161132803495** (run **52110705962**) stopped before
unsupported certificate insertion: the active nonempty Conscrypt APEX root
store takes precedence over the system fallback. The prior API33 actual
job **161074110561** had WebView 109.0.5414.123 and failed the TLS probe before
any HTTP transport. Neither result authorizes a rerun with changed trust,
APEX overlays, debug trust, a different unverified provider download or a
different production service. An officially verified image/provider with
both MULTI_PROFILE and a supported fixture trust path, or a separately
approved non-production public-trusted HTTPS fixture, is required before
the actual Android installed acceptance can pass. The stable signed rollout
and API-only server switch remain off.

## Release and rollback gates

1. Build the ordinary server transition image with web enabled; leave running
   installation untouched. Build signed native clients from exact reviewed commit;
   verify signature, SHA-256, version, and installed contents; run offline UI
   smoke proving local UI does not fetch HTML/scripts/CSS from the server.
2. Test the candidate against a disposable HTTPS fixture server using two distinct
   origins (including same host/different port). Verify cookies, confidential
   session storage, remembered sessions, switching, account revalidation/revocation,
   exact same-origin redirects blocked, unsafe links/paths denied, no cross-origin
   requests via API redirects, CSP enforcement, no remote executable content/worker,
   native bridges, clipboard, uploads/downloads (multipart, large streamed and
   Range), custom emoji/fonts/images, document trees/editor and task features,
   launcher, messenger text/receipts/notifications and reconnecting WebSockets.
   Verify real devices and signed release updates/resume/installer. Verify voice
   on actual permitted devices/SFU separately; no synthetic media is proof of it.
   Verify activation, reset/TOTP recovery, CLI approval and email-link UX. **The
   Electron protocol path's cookie/Origin/Set-Cookie/stream semantics and Android
   WebView interception/redirect behavior must be demonstrated, not assumed.**
3. Release signed bundled clients while the old web server still exists. Keep
   immutable release downloads and manifest API available; do not uninstall or
   invalidate old clients without a supported recovery/update channel. Existing
   clients depend on the web UI even to access update controls. Publish a verified
   first-install channel (e.g. GitHub Releases) and clearly announce a migration
   window. Check legacy service-worker cache behavior on previously used browsers.
4. **Stage 2 (separate server PR only after stage 1 signed release/device acceptance):** after the native rollout and all gates, set `PHARA_WEB_ENABLED=0` on transition
   image for a reversible switch; check public root blank, static paths 404,
   readiness, API and release endpoints, WebSockets and real native clients.
   Separately build `docker build --target api-only ...` (equivalent audited CI
   configuration) to exclude *all* UI files from final production images. The
   default Docker target still includes web assets. Do not serve arbitrary static
   files through a separate proxy. Deploy only the exact CI-reviewed image.
5. Rollback during the reversible switch is re-enabling web in the transition
   image. After switching to API-only image, rollback must re-deploy the retained
   transitional image; enabling web on an image without assets intentionally fails
   start-up. Preserve database and all released installer artifacts throughout.

## Evidence available for this candidate

* Standalone Go HTTP handler tests using synthetic filesystem/readiness: web on,
  blank root and absence of static routes with API-only mode, health/readiness and
  registered synthetic API route. Repository-wide Go toolchain/CI is still required.
* Node tests: exact asset staging allowlist, no worker or unexpected staged file;
  native routing denies cross-origin, unknown UI and executable API navigation;
  mocked forwarding preserves exact request and strict redirect policy; account and
  CLI parser tests. These are unit tests, not actual installed app or TLS tests.
* Actual opt-in **unpackaged** Electron runtime using the normal compiled 23-asset
  bundle, two isolated same-host/different-port synthetic HTTPS API peers and a
  pinned fixture-only certificate (`clients/desktop/api-only-smoke.cjs`): no
  remote root/HTML/JS/CSS requests, strict same-origin login Origin and Set-Cookie
  session, valid/foreign activation-link handling, authenticated 2 MiB range bytes,
  denied redirect without target request, WSS Origin/cookie, denied foreign-port
  HTTP/WSS, distinct session cookies, blank-root and existing web-serving peer compatibility, remote executable fallback blocked. Actual bundled text messenger channel composer and confirmed message POST/render exercised with synthetic API; supplemental real Electron transport smoke covers multipart upload and same-origin download as well. Real
  Chromium omits the Origin header on the intercepted protocol Request; the
  adapter restores it exclusively from the exact selected browser-owned
  initiatorOrigin, denying unsafe requests with absent, opaque, foreign, or
  conflicting origin and non-CORS mode. No server CSRF relaxation.
* Local Java 17 compilation against cached Android API36 and two JVM path/origin tests passed; not an APK or WebView device test.
* Signed client package builds, actual installed-app update/rollback, Android
  WebView/device integration, real servers and production migration have not yet
  been verified. The release packaging is opt-in only; no server or repository variable is changed. This is a safe staged engineering change, not a
  claim of complete migration or of public repository readiness.
