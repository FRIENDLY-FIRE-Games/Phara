# Selected Messenger thread cache — server contract (not activated in clients)

The current ordinary recent-thread GET remains unchanged. The new exact opt-in is
`GET /api/messenger/v1/channels/{channelUUID}/threads/{rootUUID}/messages?limit=50`
with one `X-Phara-Thread-Body-Cache: 1` header. Positive `before`, other query
orderings and ordinary calls do not participate. It needs no migration or feature
flag. The server first performs the normal current thread visibility query,
including private membership interval and per-viewer hiding, decorates current
reply receipts, and then rechecks live session, same membership and the root's
visibility/deletion/version. Empty and deleted-root pages receive the same checks.
A strong `"phara-thread-body-v1-{64 lowercase hex}"` validator is HMAC-bound to
server scope, actor, session ID/epoch, permissions, membership incarnation,
channel, root, page size and current stable projection. A 200 includes the
ordinary live page. A 304 has no body. Both responses have `Cache-Control:
no-store` and `X-Phara-Thread-Cursor` with the current exact decimal cursor.
Receipt token/summary and cursor are excluded from the body validator.

A client can persist only sanitized message/root bodies, never receipt tokens,
using a separate encrypted bounded account/server/profile/channel/root namespace.
On every read it must verify the live current session and membership receipt,
make the exact authorized thread request, accept only an exact matching 304
(and no body), update the cursor from the response, verify current statuses via
existing cache-access for the visible reply IDs, and verify final session,
membership and selected authority. A deleted root must not retain old root text;
403/404 or session denial purges the affected scope, and a changed current 200
replaces the preceding projection. No cache read may send read/delivery ACK,
auto-follow, or display data offline. Old-server responses without this exact
protocol must stay ordinary uncached reads. Older pages are deliberately outside
this contract.

**Native client gate:** a thread is currently a transient panel, not an active
native frame route. Normal channel chat and discussion workspace use different
URL lifecycles: `writeChannelURL()` clears the channel in discussion mode; native
restoration persists only service; thread panel open and close do not bind a root
in the host-owned frame route. Supplying a channel/root IPC payload would let the
renderer select an arbitrary disk namespace. Do not expose a native broker until
selected-thread authority is derived from an exact active bundled frame and
verified through open/close/channel-switch/account-switch/minimize/navigation
lifecycle without changing the user-visible channel or restoration behavior.
No native bridge, storage or UI changes are included here.
