# Calendar private-cache release boundary (review)

## First, online release

- The private disconnected startup screen is inert. A failed network request,
  missing/expired session, or absent verified native provider is not permission
  to paint a cached calendar or tasks, even for the same device.
- The ordinary authenticated browser/Windows/Android Calendar continues to
  work online; the current account and each existing API's current ACL
  authorize the exact response. Tab-memory conditional reads require the
  current matching strong Calendar ETag, no-store, an empty 304 body; on
  unknown/mismatched validators or denial, no old representation is released.
  There is no paint from memory before live validation or after request
  failure. Switching account/epoch creates new scoped API and queue state.
- The first release intentionally does not expose the unreviewed durable
  native Calendar bridge. This is a technical security blocker, not a
  cosmetic delay. Other protected native cache lanes are unchanged. If a
  reviewed future protected store is present, the web code accepts it only
  after exact same current account and online owner confirmation; retained
  validators are never display permission. An already durably queued edit
  keeps its idempotence key on a transport failure and visibly reports
  unsent, is not optimistically painted over revoked objects, and cannot
  advance under another account/epoch. A direct online edit failure stays
  an error; no claim that an unsaved draft was committed.
- No migration or native release authorization follows from this source
  change. M075/13 requires separately reviewed paired restoration and actual
  backend/client proof; existing 74/13 admission must not be bypassed.

## What a real offline calendar would require

A seven-day disconnected grant is a different product/privacy policy from
live-revalidated caching. An administrator's remote revoke, account disable,
space membership change, or data deletion cannot immediately reach a
disconnected device. Even a signed lease does not solve this fundamental
limit. Do not silently advertise or enable the proposed seven-day window.

If separately explicitly accepted, define an owner-authoritative finite,
purpose-specific, signed grant binding exact server scope/incarnation,
account/session epoch, device public-key identity, allowed record classes
and authorization generation, issue/expiry, recovery epoch and nonce.
The host owns the key, verifies current provider/live TLS, checks grant
signature and exact current receipt/generation before opening records;
renderer arguments never choose authority. Do not include collaborative
workspace task/calendar projections unless their precise membership and
delete policy is explicitly accepted; private local drafts are a separate
namespace, not a server authorization grant. Per-account, server, profile,
device, grant/generation records preserve an encrypted unsent queue under
its own identity; account changes lock other queues rather than overwrite
them. Logout removes keys/records and invalidates outstanding grants;
online current denial must immediately scrub and lock/revoke underlying
grants without deleting unsent edits silently. Requeue/commit only through
current exact server ACL and idempotence after verified same account.

A local wall clock plus stored "last seen" is not a trusted nonrollback
anchor: restoring both ciphertext and same-host clock/session state must
not extend a grant. A trusted independently protected monotonic expiry
or externally witnessed current generation/recovery lineage is required
for the promised bound. If not available, fail closed, particularly
after restore/reinstall, unknown device/key, standalone stale state or
clock rollback. A key alone protects bytes at rest but does not confer
authorization. Bind native pending requests to the actual selected
bundled profile/frame/connection generation, current account/session,
cookie proof and one-use request ID; no stale replies after logout or
account/server switch. Bound record bytes, count, queue length and retention;
atomic write/fsync, correct OS ACL and authenticated encryption, no token
or raw credentials on disk.

Before any activation: actual signed installed Windows DPAPI / Android
KeyStore provider tests across separate process restarts with genuine
selected ordinary Calendar route and real server-current 200/304; on
disconnect no private pre-auth paint with grant OFF. For any future
explicit disconnected-policy review, prove exact valid lease, wrong
account/server/profile/device/session/key rejection, logout/online revoke,
expired and clock/recovery rollback rejection, malformed/unknown grant,
crash/atomic queue, capacity, same-account reauth and no duplicate or
cross-account replay. Never claim immediate remote revoke while offline.
Physical deletion and inaccessible retained encrypted unsent records are
distinct outcomes.

Local focused renderer regressions cover no pre-auth host access, exact
current validator, network failure without fallback, ordinary online
fallback when provider absent or refuses, preservation of already
durably queued edits, and delayed cross-epoch load/commit rejection.
They are not actual signed native or 75/13 deployment evidence.
