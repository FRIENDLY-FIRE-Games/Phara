# Review-only prospective optional delivery (proposed Workspace73 / Messenger12)

Base: ordinary current e53fef78, schema72/11. Existing local Voice DND remains
active and unchanged. Global DND, quiet-hours and typed mention delivery stay
OFF. No retrospective claim that already-admitted legacy frames stopped.
`proposed-073-quiet-prospective-owner.sql` and `proposed-012-quiet-prospective-messenger.sql`
are unregistered DDL, with provisional exact predecessor ledger and role
checks but not measured migration/catalogue/ACL pins. No mutation at startup,
seed, migration ledger insertion, key/config or provider registration.

This adapts the independent previous epoch proposal to the actual 72/11
predecessor. Existing gen2 unconfirmed outbox/inbox retained via restricted FK.
The new epoch has independent global (recipient_id=0) and per-recipient
monotonic projections, signed event identities and counterpart receipts. The
owner mutation must lock exact current approved epoch and actual current
policy, CAS the projection and insert event atomically. The writer must lock
exact current epoch + projection and the exact immutable event at the current
generation. Pure `classifyProspectiveFence` specifies next/replay/conflict/gap
and denies unknown or missing state. It is not a signer or recipient permission
oracle. A previous epoch never satisfies a new one. Existing 1s ring permit
and 2s proof TTL remain; acknowledgement means actual current app acceptance,
not physical/native silence. Recovery retires the epoch, leaves attempts and
old terminal records intact. Historical unknown is never relabelled.

**Smallest actual consumer hookup following migration proof:** use the existing
ordinary `voice_social_http.go` reserve at line 110 and final recipient-bound
write at line 279 (calls `Store.deliverVoiceRing`); preserve actual
`socialCurrent/socialTarget` session, current membership, recipient local ring
preference/ignore and final local CAS. Add a restrictive AND gate: authenticated
owner current effective DND/quiet policy + signed exact current epoch and
recipient permit, plus negotiated v2 same-connection receiver, then burn the
local attempt before optional WS write. Missing or stale proof denies the new
optional ring; no fallback to permissive legacy dispatch once the explicitly
approved prospective cutover is made. Local ring behavior remains unchanged
before that cutover. No changes to SFU audio, already-started conversations,
messages/unread, reactions or mandatory security notifications. This is the
smallest real user-facing consumer first, not a global toggle claim. In-app
@all/@here requires the separate verified commit/visibility, worker and same
socket acceptance path additionally; no native/OS delivery claimed.

Before enabling: existing normal source lacks the staged review provider
package, and the M072 singleton cannot reopen unknown generation2. Import
only reviewed typed fresh-owner action and authenticated directional receipt
boundary, with exact current code/role/session locks, no wholesale branch
replacement. Require old writer/endpoint exclusivity and explicitly authorized
prospective cutover under the real deployment lock; old histories stay unknown.
Owner and separate writer CAS compare exact same scope/incarnation/epoch,
predecessor terminal and versioned manifests, unique approval/receipt, actual
current policy digest, current lease and process. Both sides closed until
mutual signed commit confirmed; restart/partial/recovery remains closed.
Measure actual canonical schema/ACL and independent encrypted paired restore,
repin actual schema72/11 compatibility to new versions, then prove one actual
isolated PG/mTLS/WS gate of new interval. Never substitute prior 72/10 positive
component proof or the pure classifier for this actual proof. No ordinary
activation or historical drain claim in this source change.
