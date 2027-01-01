# Android foreground WebView microphone — design review, disabled

Reviewed exact current release source e18d3d6276430d857f4da5ea544a117c699c8311bf9115a0125b35cc63cd0e06.
No application, permission handler, manifest, release variable or server
configuration changes. Existing Android receive-only behaviour remains.
This is the alternative to the blocked native Kotlin/AndroidX SDK graph;
no dependency workaround or old artifact pin changes.

## Supported building blocks, and the actual trust problem

The Android WebView platform supports requesting audio capture through
[PermissionRequest](https://developer.android.com/reference/android/webkit/PermissionRequest)
and [WebChromeClient](https://developer.android.com/reference/android/webkit/WebChromeClient),
with Android runtime RECORD_AUDIO permission and only RESOURCE_AUDIO_CAPTURE
explicitly granted. Chromium's
[system WebView shell implementation](https://chromium.googlesource.com/chromium/src/+/HEAD/android_webview/tools/system_webview_shell/apk/src/org/chromium/webview_shell/WebViewBrowserFragment.java)
demonstrates runtime-permission integration. Current Chromium
[permission manager](https://chromium.googlesource.com/chromium/src/+/HEAD/android_webview/browser/aw_permission_manager.cc)
forwards audio/video capture decisions to the app. Actual provider versions,
frame handling, permission reuse and release of active capture still require
device proof. LiveKit's official [JS SDK](https://docs.livekit.io/reference/client-sdk-js/)
supports explicit LocalParticipant microphone publication; the current web
package pins livekit-client 2.26.3. Neither documentation is a real Phara
Android microphone test.

PermissionRequest identifies origin and resources, not trustworthy requesting
frame, user action, channel/account or media session. In contrast
[WebMessageListener](https://developer.android.com/reference/androidx/webkit/WebViewCompat.WebMessageListener)
provides the actual sourceOrigin and isMainFrame, but a message from that
frame is an intent, not native user approval or proof that a later origin-only
permission request came from that frame. Do not equate the callbacks.

Current MainActivity.createView deliberately denies every PermissionRequest.
NativeProtocol and addWebMessageListener bind exact HTTPS origin, main
frame, visible server/tab and generation. pharaVoiceAndroid advertises only
microphone/camera/screen/background=false. voice-android.ts
attachAndroidVoiceLifecycle requires a nonce-correlated availability answer,
revokes on visibility/background and has no capture command.
voice-client.ts makeLiveKitVoiceTransport rejects Android nativeArm, joins
muted and explicitly enables microphone only through its transport; existing
sameOriginSignal restricts gateway path, origin and scheme. These are safe
boundaries, not bugs to remove.

The current public immutable v1.0.15601 release metadata explicitly says
Native release inputs: mode=0. Thus the installed Android client is the
remote-UI release, not an installer-authenticated renderer. An exact origin
and signed-in state alone cannot exclude arbitrary same-origin executable
content or an already registered service worker. MainActivity's
shouldInterceptRequest cannot see every subsequent redirect or javascript/blob
URL ([Android WebViewClient documentation](https://developer.android.com/reference/android/webkit/WebViewClient)).
NativeRegistry schema1 stores each server origin/profile plus tab metadata,
not proven exclusive signed-bundle history. Existing mode0/legacy profiles
cannot qualify for capture. Never relax the existing blanket denial in the
general Messenger/legacy WebView.

## Existing reusable release integrity work (not yet a mic proof)

docs/native-api-only.md already specifies the staged native UI model:
- pinned normal web build and explicit 23 compiled assets via
  web/stage-native-ui.mjs; no service worker, remote executable fallback,
  source maps or credentials;
- Android BuildConfig.BUNDLED_UI from protected PHARA_BUNDLED_UI_RELEASE,
  generated assets in signed APK, minSdk28 (legacy mode0 minSdk26);
- PharaApplication sets separate phara-bundled-v1 WebView data-directory
  suffix before WebView initialization; old remote storage is not copied;
  sign in again using selected-server HTTPS, not cookie import;
- NativeUIAssets validates manifest, bounded exact asset names/types/size
  and SHA256 before use. MainActivity fails closed on bundle error. CSP
  forbids frames/workers/objects, restricts scripts, connects only to exact
  configured server; static HTML/JS is from authenticated APK not network;
- WebView profile per server, exact Origin/cookie/HTTPS ServerProbe and
  main-frame bridge; signed immutable native release and separate protected
  Android signing/manifest/updater verification;
- existing test-only rehearsal packages and exact installed assets/profile/
  two-origin HTTPS/login tests. Physical device/bundled signed migration
  are separate gates, and existing API33 MULTI_PROFILE limitation is not
  solved by this document.

These are a good starting point but do not grant any device resource.
Use a new audited bundled-only profile namespace/creation receipt for the
mic feature if prior prefix history is not fully proven. No mode0 data,
cookie, cache or worker migration. Old profiles remain receive-only.

## Ordered candidate source gates (review each separately)

1. **Trusted document and fresh profile.** Extend the explicit installer
   asset allowlist with a small audio-only call document and single pinned
   locally built JS entry from existing LiveKit code; no remote script,
   dynamic eval, HTML from messages, iframe/srcdoc, worker, opener,
   arbitrary navigation, download or external content. Narrow CSP:
   exact signed scripts, frame-src/child-src/worker-src/object-src none,
   base-uri none, verified own HTTPS API/WSS only; audio media only.
   Permissions-Policy microphone=(self), camera/display-capture=() as
   defence in depth, not proof on unknown WebView versions. Consider a
   separately signed single-document bundle to prevent same-origin rich
   message DOM from executing in this capability-bearing WebView.
   MainActivity must attach a dedicated per-call WebView using only this
   exact installer content at configured HTTPS origin. It cannot navigate
   to general Messenger or execute server HTML. Require fresh MULTI_PROFILE
   provider capability and native-owned provenance of newly created
   nonlegacy profile initialized exclusively by reviewed bundle. Persist
   that provenance with namespace/build compatibility and fail closed on
   rollback/corruption or prior remote use. No copying old profile cookies
   or trust based solely on a profile name/guest claim. User logs in again
   through trusted bundle. Old workers must not control this document/API;
   worker restrictions prevent registration but do not erase old caches.
   Do not rely on guest JavaScript alone to attest its own trust. If fresh
   eligible profile cannot be established, leave receive-only. A synthetic
   appassets origin would require distinct CORS/cookie/gateway authorization
   and is not an implicit alternative to exact server origin.
2. **Exact one call owner.** The current signed-in Messenger main frame may
   request a bounded channel intent; native user opens the dedicated call
   view explicitly. Never connect on selection, deep link or background.
   Only one real VoiceClient/LiveKit Room per account/channel session; old
   receive-only peer must be fully left before a new owner joins. Dedicated
   local code uses existing same-origin cookie/profile and X-Phara-Account,
   sameOriginSignal, native-created client nonce, starts muted; no token or
   cookie sent to another frame/JS bridge or persisted. Existing text tabs
   retain no media grants. First scope is visible foreground audio only;
   no camera/share/device menus, native SDK, background/picture-in-picture,
   autoplay bypass or remote media fallback. Separate native UI can show
   actual connected/muted and explicit listen/unmute controls.
3. **Native action + live proof before capture.** Add separate dormant
   dedicated WebChromeClient and bounded mic admission state machine; not
   the existing generic client. Only an explicit native user button for the
   active verified room may start a pending request, with view identity,
   exact configured origin/profile, live account, call session, client nonce,
   channel, document/tab generation, expiry and one-use native nonce.
   Authenticated main-frame bridge supplies bounded intent/state, never
   consent. Real server proof must use existing redirect-denied selected
   profile cookie/Origin/account and POST /api/messenger/v1/voice/{id}/validate
   with source=microphone and clientId, independently verify exact id,
   channel/account, connected=true, current ordinary direct-audio-only
   mediaPolicy/source and no admin mute. voice_http.go explicitly denies
   transport supervisor/canary or missing source for regular audio-only.
   Existing VoiceNativeAuthorization lacks the source field; adapt only
   microphone-specific reviewed authority (prior VoiceRegularAudioAuthorization
   candidate is useful reference), not the older generic proof. Recheck
   source/profile/cookie/room/generation after asynchronous response.
   Runtime RECORD_AUDIO prompt only after user action; simplest first gate
   asks permission before joining and requires a fresh explicit unmute after
   returning foreground. Do not add blanket exception to current onPause
   revocation for OS dialog, no auto-connect or auto-capture on result.
   Native grant only one current PermissionRequest from the dedicated view,
   exact canonical HTTPS getOrigin, exact singleton RESOURCE_AUDIO_CAPTURE,
   valid actual pending gesture+lease and OS permission. All guest/general/
   legacy/unknown/mixed resources (including camera) deny. Cancel stale
   callbacks/duplicates/late result and never grant request.getResources().
   Do not presume JavaScript user activation survives native callback;
   test actual getUserMedia/Room publication and explicit startAudio.
4. **Capture and revocation enforcement.** Trusted dedicated JS requests
   only one audio track after native authorization and checks actual track
   publication/stop status; existing backend state, membership/admin mute/
   DND semantics and no automatic rejoin stay authoritative. Native renews
   short exact server lease; deny/stop on unauthenticated, revoked,
   admin-muted, expired, wrong account/profile/server/session, disconnect,
   tab detach, page navigation, Activity pause/stop/destroy, renderer death
   or permission revocation. Hard stop clears pending grant, tells local
   owner to unpublish/stop all media and leave, removes/destroys dedicated
   WebView even if JS does not acknowledge. API destroy removes internal state
   ([Android WebView documentation](https://developer.android.com/reference/android/webkit/WebView#destroy()));
   verify OS capture and SFU actually cease. Ordinary mute must stop the
   actual microphone track; subsequent unmute requires a fresh explicit
   native action. If provider caches grant or JS can reacquire without this,
   fail acceptance and redesign/destroy capability-bearing view on mute.
   Never assume onPause alone, invisible WebView, AudioManager mute or
   WebView output mute releases microphone.

## Required concrete acceptance before any default-on claim

- Source tests for exact asset/hash/CSP/routing/bridge/profile provenance,
  no generic permission handler grant, stale/session/lease/nonce/origin/
  provider/version decisions, OS denial/cancel and hard revocation.
- Actual installed disposable Android signed test APK from clean exact pinned
  bundled assets, normal server ingress/real TLS. API28/33/34/36, supported
  current and minimum tested WebView providers; fail closed on MULTI_PROFILE
  unavailable, unsupported WebView/RTC/secure context. No acceptance on a
  provider that cannot prove exact fresh profile partition. Verify existing
  mode0/legacy profile retains no mic; fresh profile user logs in again;
  no service-worker or cookie copy, no fallback on bad asset hash, no
  cross-profile or same-host/different-port leakage.
- Attempt same-origin/cross-origin iframe, srcdoc, blank/blob/data frame,
  worker/service-worker old cache, API HTML/redirect, navigation/reload,
  arbitrary bridge payload, out-of-order/multi-request/race, duplicate or
  cached permission, sibling ordinary WebView at same origin/profile,
  and wrong resource (camera/display/mixed/unknown). No device capture
  before explicit actual native action or after revoke; verify Android
  system microphone privacy indicator/AppOps and actual SFU publication,
  not just an application boolean.
- Real foreground Android device to desktop/browser on isolated approved
  self-hosted SFU: join muted, denial/cancel then explicit allow and
  unmute, actual audible two-way audio, mute/unmute/deafen/admin mute,
  permission revoke/device privacy switch, network loss/lease expiry,
  logout/account/server/channel switch, membership revoke, tab switch,
  rotation, background/home/lock/incoming call/process/renderer kill.
  Confirm no orphan capture/call or simultaneous peers, no automatic
  rejoin or background capture. Direct UDP and forced TURN, actual
  Bluetooth/wired/headset/audio routing/focus tested where supported.
  Physical device is required; emulator and synthetic audio alone are not
  real mic proof.
- Stable signed bundled package migration/upgrade/recovery with web still
  served; user explicitly signs into new trusted profile. Only after
  independent code/installed-package/security/media evidence and explicit
  release activation review may new eligible Android mic be advertised.
  Keep current production mode0, existing permission denial and ordinary
  calls/receive-only untouched until then. Android Chrome direct web
  client may be a separate foreground workaround with its own login,
  explicit user permission and no simultaneous native peer; not a native
  Phara app microphone implementation.

Summary: using platform WebRTC + existing JS avoids the blocked native SDK
dependency chain. Current profile/doc provenance and signed bundled release
are not active or sufficiently proven, and PermissionRequest lacks the
missing trusted frame/session binding. Implement the ordered prerequisites
first; do not wire a real grant in this review.
