# Android regular microphone source-bound lease (source only)

The current ordinary Android voice path is receive-only. The installed
bundled mode1 synthetic package/profile/KeyStore proof did not test actual
microphone permission, audio publishing, track stop or foreground capture
lifecycle. No Android microphone capability, WebView media grant, manifest
permission change, production flag, room ownership transfer or media SDK
dependency is enabled by this source review.

Existing VoiceNativeAuthorization previously sent only clientId; current
ordinary regular backend deliberately rejects source-less native proof.
This corrects that existing class (no new transport/provider) to exact
`POST /api/messenger/v1/voice/{sessionId}/validate` with trusted host
`{"clientId":"...","source":"microphone"}`, current account and exact
selected profile cookie only. Normal HTTPS, no redirects, no Java shared
CookieHandler, private bound request, bounded five-second total verification
window and exact 200/no-store/application/json response. The current Go
VoiceSessionView and embedded regular source fields are verified in their
canonical encoder order, exact active session/room/account, participant ID,
connected true, adminMuted false, policy direct-audio-only and source
microphone. Legacy/supervised/camera/display response, unknown fields,
duplicates, malformed or oversized response fail closed.

The existing VoiceMediaAdmission.Scope implements the private shape used by
the verifier; its existing consent behavior is otherwise unchanged. A future
host source must re-capture the actual selected validated foreground
nonlegacy bundled main Messenger frame, exact nativeInstance/tab/account/
generation/profile and original provider CookieManager identity, with
GET_COOKIE_INFO metadata from that exact manager. Reuse the current tested
TaskPageCookieProof for host-only Secure HttpOnly strict path/root cookie;
string-only/default/shared profile is not accepted. The captured source
identity and cookie must match before and after the network request.
Lease carries only a transient SHA256 cookie fingerprint (no raw cookie retained
by lease), expires after five seconds, is claimable exactly once by the same
host source, and invalid/expired/revoked current binding cannot be reopened.
Native lifecycle must call revoke immediately on every transition; validity
monitor does not hold a lock while awaiting UI-thread capture. Actual
permission confirmation and OS RECORD_AUDIO remain separate explicit steps
of existing trusted native admission, not guest permission flags.

Local tests use actual verifier source under existing JDK11 with a synthetic
immutable scope shape, synthetic exact provider metadata and fake fixed HTTP
replies. Normal Gradle JUnit additionally uses the real existing Java17
VoiceMediaAdmission.Scope record. No actual network, media, SDK install,
license assent, user data or device. A signed package compile and controlled
actual provider/media acceptance are not claimed here.

## Minimal next acceptance, not activation

Official Chromium WebView source (current; exact installed provider behavior
must still be checked) forwards AUDIO_CAPTURE/VIDEO_CAPTURE requests to the
host rather than caching the permission response. Android PermissionRequest
itself exposes origin and resources, not trustworthy requesting frame/gesture.
Existing ordinary MainActivity denies it entirely, and must continue to do
so for legacy/remote UI, unsigned/unbundled pages, unexpected resources,
background and unverified hosts. The signed local asset manifest and CSP
frame-src/worker-src none improve a future bundled-only route but do not by
themselves prove actual requesting frame, provider repeat grant semantics
or stopping an ongoing track. Android WebView has no documented app-level
API to revoke an already granted ongoing capture independently of the
document/track; merely pausing a WebView or sending a guest message is not
evidence that physical capture stopped.

Before any actual bundled-only microphone route/advertisement, an isolated
signed synthetic provider test needs: verified exact local bundled main frame
and subframe/remote origin negative; explicit one-shot native permission
action, real OS RECORD_AUDIO grant, exact current server source-bound proof
after permission result; single existing voice participant (no duplicate
session/SDK); real microphone-only callback (no camera/mixed/display);
second request requires fresh one-use grant; current lease expiry, server
mute/revoke and foreground/tab/profile/room/close transitions stop actual
capture and participant track, including callback loss/late grant. If the
provider cannot prove reliable stop without destroying the user's visible
document/editor, retain receive-only and use a separately trusted owned
publisher with acknowledged handoff. No broad origin-only permission fallback.

Prior authoritative native SDK investigation remains separate: LiveKit
Android 2.32.0 depended on the official audioswitch fork commit whose
JitPack artifact returned HTTP500; source-build path requires explicit SDK
license acceptance plus pinned verified toolchain/transitives. The new
mode1 package/KeyStore proof is not that dependency build. Do not fetch an
unverified substitute or accept SDK licenses automatically.

Primary docs/source:
- https://developer.android.com/reference/android/webkit/PermissionRequest
- https://developer.android.com/reference/android/webkit/WebChromeClient
- https://chromium.googlesource.com/chromium/src/+/HEAD/android_webview/browser/aw_permission_manager.cc