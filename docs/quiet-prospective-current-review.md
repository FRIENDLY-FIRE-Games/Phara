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

Concrete integration blocker and final write transaction boundary:
`voice_social_http.go socket` currently accepts `Version==1` only, emits a
legacy ready frame, then performs one ReadMessage solely to detect closure.
It cannot establish recipient v2 same-connection challenge/echo/heartbeat,
current opaque receiver identity or final app ACK. No future ring provider can
legitimately return affirmative admission on this path today. Reuse reviewed
negotiated v2 code only after current owner/session/epoch revalidation; never
mark v1 ready, change the reader into concurrent readers, or claim physical
silence. Existing ordinary local DND/ignore continues unchanged.

At reserve, after existing exact channel/session/target checks, require fresh
owner policy proof before optional enqueue in the prospective mode. Preserve
existing rate/dedupe audit even when suppressed and identical accepted response
(no DND/quiet leakage). At final delivery, obtain a distinct current recipient
permit from authenticated owner, verify exact epoch/projection/session and v2
same-connection witness, atomically insert unique attempt and **commit before
writing**. The current legacy `deliverVoiceRing` function holds local preference
advisory lock during its socket callback within an outer transaction. Simply
inserting attempt into that transaction is wrong: a failed socket or commit
could erase a previously transmitted attempt. After pre-write attempt commit,
revalidate the exact current owner proof/recipient session/generation and local
legacy preference lock immediately before actual write; if any fail, retain
attempt unconfirmed/suppressed, never retry unknown, never revive old history.
The already-existing local final check and newly clamped write deadline must
remain conjuncts. After authentic current same-socket app acceptance, separate
exact CAS records ACK; failure/disconnect/unknown remains unconfirmed. This
provides a prospective admission boundary, not atomic cross-DB effects or
instant guaranteed device silence on policy CAS. Do not mount or advertise
this runtime until actual M073/12 measured migration, protected epoch approval,
private owner provider and negotiated receiver readiness are all available.

## First disposable draft catalogue measurement (2027-01-01)

Exact review product 17f2114f4342f9344e42b17fd82dbd89d1eac5a4e44c6ebc080dd472c5105ddb,
actual hosted run 53084873615, tested on ordinary Workspace72/Messenger11.
The additive drafts had exactly four tables each; catalogue/ACL digests:

- Workspace: 6e4c6592f2b210c380797990f40f9e864fe795d0fdfa14f234b1f0a4c7c998e0 / f4462eb5913c39aa6a6d5a3fef96d8295b45a8985f505726df3ea86dc67fd49c
- Messenger: 2dac75ff2cbf27dc435857643a84b99889910b310697cd955638d7c2ba027934 / 052aa87e8163142ba8a9fcbbed5ba743cb1a12900d2493def96e0a5ab6043203

Both draft transactions rolled back, exact predecessor ledgers remained 72/11.
These are scoped additive catalogue/ACL measurements, not full registered
migration manifests or independent paired restore evidence. No live change.
