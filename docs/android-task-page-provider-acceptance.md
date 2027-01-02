# Android task page host boundary — staged source, not enabled

The existing Android task cache broker/store have one typed Activity route in
source. `TaskPageLiveBroker.APPROVED` remains false: ordinary builds register no
message listener, create no executor or disk cache, and the renderer is not
wired to this native interface. Normal web reads are unchanged.

When separately reviewed for activation, the only message is the literal
`read` on `pharaTaskPageAndroid`, selected bundled main frame only. Response
is a typed `taskPageResult` with validated Page JSON and reuse flag, or null
for a current denied/fallback result; stale callbacks are discarded. The
renderer must still bind that response to its exact current mounted board
query and timeout/fallback. There are no URL/query/body/account arguments.

The host obtains the current WebView profile using existing AndroidX WebKit
1.14.0, checks its exact registry name and re-obtains the provider's CookieManager
matching the original LiveTab manager at each check. Java Profile wrapper
reference identity is not assumed: AndroidX implementations may allocate a
new wrapper. Current visible selected tab, account, exact two-key route,
generation, provider feature, lifecycle, origin and matching cookie are checked
on UI thread before/after actual broker transport and before the reply.
Cancellation on history/navigation, tab detach, pause and session change is
conservative; no overlapping task requests are queued.

The existing official CookieManagerCompat.getCookieInfo API (introduced 1.6.0)
requires GET_COOKIE_INFO, independently of MULTI_PROFILE. It returns attributes
as well as cookie values. The proof requires the single exact current session
token to match both the profile Cookie header and its metadata; Secure,
HttpOnly, path=/, SameSite=Strict, exact undotted canonical host domain,
no duplicate or unknown attributes and no partitioned cookie. Chromium
GetCookieInfo serializes its canonical domain even for host cookies; the
leading dot distinguishes a domain cookie. The provider representation must
be proven on the supported signed package before enabling; no fallback to
shared/default CookieManager, string-only metadata, or another user's profile.

Primary references:
- https://developer.android.com/reference/androidx/webkit/CookieManagerCompat
- https://developer.android.com/reference/androidx/webkit/Profile
- https://chromium.googlesource.com/chromium/src/+/HEAD/android_webview/browser/cookie_manager.cc
- https://chromium.googlesource.com/chromium/src/+/HEAD/net/cookies/canonical_cookie.cc
- https://chromium.googlesource.com/chromium/src/+/refs/tags/129.0.6668.97/net/cookies/cookie_base.h
- https://android.googlesource.com/platform/frameworks/support/+/0b722a3bc42026fcda97426338975f496d55f924/webkit/webkit/src/main/java/androidx/webkit/internal/WebViewProviderAdapter.java

## One necessary actual acceptance instead of repeated failing emulator runs

The prior installed Android API33 hosted provider returned MULTI_PROFILE=false,
before TLS/HTTP. Existing rehearsal-device-smoke.py correctly stops there. The
current local SDK33 stubs do not include the locked AndroidX AAR, signed SDK36
and actual provider. Do not retry that unsupported hosted emulator or use
trust-store/default-profile fallback.

The next exact disposable provider must genuinely support BOTH MULTI_PROFILE
and GET_COOKIE_INFO with the normal verified CA chain/hostname and unrelated
CA rejection, on the separately reviewed signed synthetic APK (literal ON
only in that isolated acceptance source, never ordinary release). Reuse the
existing rehearsal-device-smoke.py two synthetic HTTPS peers, independent
profile/account tokens and reverse-only routing; extend fixture only after
the provider is identified. Required additional acceptance:

1. Exact installed package/signature and provider name/version/feature proof;
   actual per-profile metadata shape, host-only/HttpOnly/Secure/path/SameSite,
   matching Cookie header and distinct original provider manager. Domain,
   non-HttpOnly, altered/duplicate tokens/partitioned and default-profile
   attempts denied. Do not log cookie values.
2. Actual browser-selected first unfiltered board page and fixed host GET:
   verified pre/post session account/serverScope, then exact ETag 200 with
   body and subsequent authenticated 304; same account on second port/profile
   cannot receive first page. Current server ACL denial/switch/revocation
   or invalid tag locks/removes affected record; no body on stale callbacks.
3. Actual AndroidKeyStore nonexportable AES-GCM key + private noBackup AtomicFile
   encrypted record and real process restart; no guest path/key/body input.
   Check ciphertext-only, tamper rejection and actual revalidation after
   restart, using synthetic records only. Current selected tab/navigation,
   background and profile logout cannot receive stale prior body.
4. Ordinary release separately still registration OFF, no native capability
   or disk records until this proof is reviewed and renderer canonical
   read/fallback integrated. No claim that all Android content or offline
   cache is available.

Local proof is only the new Java metadata/route test and existing source
audit; it is not signed Android device, provider, KeyStore or live server proof.

## Current 9f02 grouped source review

The previous exact API36 synthetic/provider and KeyStore lifecycle run 53158560051
succeeded on its earlier reviewed test source. It is not proof of the current
merged-source signed installer, Activity route, or actual backend. This branch
integrates that previously dormant code and the renderer handoff, while
APPROVED remains false. Release mode0 stays completely off. Mode1 needs the
separately accepted exact signed installer-authenticated asset package and real
provider/canonical backend fixture.

The renderer requests only the fixed board-page read plus a random correlation
ID: no URL, account, cookie, body, selector, or path. The current mounted
authority and serverScope gates remain in app.ts; fallback always uses the
ordinary scoped live request. One outstanding request per frame, timeout/abort
and replay correlation prevent a response for an old query from satisfying a
new query. Broker replies include the actual authenticated serverScope. Neither
offline nor stale data is returned. Explicit logout, known account switch and
profile removal cancel current work and schedule conservative purge of the
dedicated KeyStore alias namespace and bounded opaque files on the same worker;
ordinary pause/app restart does not purge. A failed cleanup disables further
native reads for that Activity; its remaining encrypted records cannot be
released without fresh authenticated scope and real matching 304.

Current proof: local JDK synthetic AEAD/atomic-file/restart/304/denial/revocation
and strict cookie/route checks; local renderer correlation/fallback tests. Real
ordinary official APK compile, signed installation, selected-frame mode1
provider/renderer/backend and actual restart read remain required before enabling
the reviewed gate. No microphone or all-content/offline claim.
