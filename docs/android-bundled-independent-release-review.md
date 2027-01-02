# Android independent bundled release and durable cache review

Source-only, no publication. Current actual server 9f02… / Workspace74 and
Messenger13 (official build run 53161331925 is build-only; actual independent
host observation SHA1778ec86… is separate). Published 1.0.15603 remains mode0
and cannot register any native cache bridge.

The selected-platform workflow now proposes independent Android mode1 with
its own explicit dispatch flag, mutually exclusive with Windows mode1; legacy
global release mode remains zero. Normal protected tag, exact producer,
signer fingerprint, signed platform manifest, original VPS lock observation,
single-platform mirror and terminal DAG remain mandatory. Two explicit
source pins are still null and must remain null until real proof exists:
(1) current signed mode1 exact installed package/provider/KeyStore proof,
(2) actual official 9f02 backend compatibility with selected bundled
renderer and authenticated fresh/restarted 200/304, update/revocation.
Both must be distinct Android evidence and exact unchanged package inputs;
Windows evidence and old mode0 53158560051 cannot substitute.

The prepared dev-check package workflow compiles exact trusted asset package
and TASK_CACHE_APPROVED flag, signs it with disposable test identity (not
production key), checks manifest bytes, installs exact app and separate
signature-matching instrumentation on official API36, verifies actual
profile cookie metadata, AndroidKeyStore and real process restart. It has
no release, signing secret, production connection, host trust-store alteration
or SDK acceptance bypass. It does NOT prove the real renderer/backend
exchange; even success cannot fill the second pin. Do not mark the source
as released or enable native cache on a real ordinary mode0 package.

Host CHTTP semantics: fixed selected task board route only, current signed
main frame, profile-specific CookieManager and strictly matched host-only
Secure HttpOnly SameSite=Strict cookie. HttpsURLConnection normal system
TLS and hostname validation, no redirects, no shared cookie jar, no generic
host request payload, no WebView trust fallback, explicit bound account and
Cache-Control no-store. Only a new authorized 200 or exact validated ETag
304 permits use of local ciphertext. Request cancellation, logout, switch,
profile deletion and current frame checks fence responses; no offline grant.

Messenger durable parity: the newly reviewed backend cache-access endpoint
(1de95a88, NOT contained in current 9f02) is needed; current access proof
must bind server scope, account, session epoch and membership interval. The
new durable projection (5f8192aa, 5e538c41, 0fae1a7f) and Windows broker
(7a04d089) must not be copied as a generic guest ciphertext writer. Android
future fixed-frame native bridge should derive selected channel from exact
canonical /messenger/ route; obtain strict profile cookie and session on
host; GET cache-access with no IDs, decrypt dedicated bounded KeyStore
record bound to origin/profile/account/server scope + membership proof;
fetch bounded contiguous event pages, atomically reconcile or fall back to
canonical current 50-message snapshot; re-fetch cache-access current row IDs
and fresh receipt status/token, then final fresh session and account/frame
check. No stored receipt tokens, grant, generic channel/path/URL/body
parameters, optimistic unsent drafts, offline access or shared task-key
namespace. Logout/account/profile change must purge dedicated aliases and
records; revoked membership refuses before release, even if ciphertext
exists. The current backend lacks this endpoint, so no honest connected
Android durable Messenger activation is possible on 9f02. Native document
and folder pages also require distinct exact DTO/tag scoped brokers, not an
unsafe generic HTTP cache. Separate currently supported user-selected mode0
web memory cache remains unaffected.
