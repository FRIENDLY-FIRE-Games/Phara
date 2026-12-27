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
  credentials. The ordinary remote-UI APK remains minSdk 26. Do not cut over until
  the supported API 26/27 migration is resolved or the support policy is explicitly
  changed and affected clients have a migration path.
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
  For ordinary document, space and channel links, open a new native launcher tab and paste the full selected-server HTTPS link into “Открыть ссылку Phara”. Only exact known routes and bounded IDs are accepted; the current native tab identifier wins, and activation/CLI tokens are excluded. This does not register an OS deep-link protocol. Do not publish a GUI-less cutover until this and email recovery work in real
  signed clients. CLI/API token auth and MCP remain available.

## Android 8 / 8.1 (API 26/27): compatibility decision before opt-in

The existing ordinary APK supports API 26+. The opt-in bundled APK deliberately
requires API 28 because `WebView.setDataDirectorySuffix` is unavailable before
API 28. This is not permission to drop Android 8/8.1 support or to publish the
bundled variant yet. A device without a safe migration would be unable to install
that APK, and would lose access if the old web server were disabled.

The pinned AndroidX WebKit 1.14.0 library is compatible with older Android APIs,
but `MULTI_PROFILE` is a runtime WebView-provider feature, not a platform SDK
promise. Its actual implementation also requires supported/enabled multi-process
WebView. A supported provider can in principle create fresh **named** per-server
profiles before the first page loads, including a new profile for the official
legacy server, without reusing the default profile. This is a separate possible
migration path for API 26/27: map registry profile IDs to a fresh bundled namespace,
never copy cookies or service workers, require `MULTI_PROFILE` before creating
any view, preserve per-server cookie/profile isolation, and clean/revoke both old
and new retired profiles. Validate on real API 26 and 27 devices with old cached
service workers, two ports, upgrade/logout/removal/relaunch and update signing.
No device-level proof is available in this candidate.

If the provider lacks multi-profile support, there is no equivalent safe automatic
migration using the existing default WebView profile. `clearCache`, `WebStorage`
and `removeAllCookies` alone do not prove that old service workers or Cache Storage
are gone. Do not silently use that profile or relax HTTPS, CSRF, CORS or native
bridge restrictions. Options are: (a) update System WebView if a supported provider
is available and verify the feature; (b) an explicitly consented clean-data or
reinstall migration with a separately verified first-run clean profile path (local
server/tab settings and login would be reset; server data is unaffected); (c) a
separate native transport architecture that does not execute remote UI, with its
own reviewed authentication/isolation contract; or (d) explicitly change minimum
supported Android to 9, provide the existing supported-device migration path and
resolve affected old clients before disabling web. A temporary legacy UI release
is compatible only while the server still serves web and is not sufficient for
stage 2. Until an accepted and tested path or explicit support-policy decision,
leave the production bundled release and API-only deployment gates disabled.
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
