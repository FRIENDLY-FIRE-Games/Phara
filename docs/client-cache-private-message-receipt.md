# Private Messenger snapshot receipt: isolated live-authority fixture

This is a test-only admission experiment, not a feature flag, route, persistent
cache, native verifier, or offline permission. It does not expose a server API
or modify either service schema. All its code lives in Messenger test files.

## Existing authority used

- `Server.channelRequest` enforces the exact configured Origin on POST, one
  exact X-Phara-Account, existing Ed25519 capability verification (audience,
  server scope, actor, session ID/epoch, expiration), Messenger local
  revocation/disabled-account projection, and a fresh identity introspection.
  The initial fixture uses real signed synthetic tickets and a **synthetic**
  introspector, not an actual identity-service connection. Existing platform
  contracts cover the actual identity service separately. The additional test
  below uses real identity introspection.
- `messageChannelAccess(..., false)` obtains the actual channel SHARE lock
  shared with the existing normal membership, send, archive, hide and delete
  transactions, uses the current member row and join timestamp, and rejects
  archived/nonmember channels. `actionVisible(..., false)` rejects hidden or
  deleted message bodies and private-history messages before current join.
  No admin bypass; no deleted body recovery. A per-account
  context revision is the current invalidation watermark from M005.
- A digest is computed from an exact current one-message canonical JSON
  projection (same message target/schema/sequence orders as the existing
  native *draft* codec), including the exact revision and actual inert text.
  Scope is deliberately one schema-v1 unformatted single-text paragraph, no
  trimming or text reconstruction, no rich marks, links, mentions, custom
  emoji, references, thread replies, preview, attachments, reaction state or
  author profile. The raw stored body must match the plain projection exactly.
  Scope against future attachment-bearing schemas must be reviewed separately.
- One in-memory fixture receipt binds configured origin, scope, actor, hashed
  session binding and epoch, random fixture incarnation, membership ID and
  join timestamp, account context revision, channel/message/version and
  content digest. It contains no ticket, raw session ID, body, or audience
  metadata beyond these fields. Max lifetime 10 seconds, bounded by the
  actual signed ticket. Enrollment and inspection independently authorize
  and read the actual current projection twice, and compare all fields.
  Inspection compares against the server-owned in-memory enrolled receipt;
  any failure invalidates it. The receipt is not accepted from a client.

## Evidence and remaining gates

`TestPrivateMessageCanonicalFixture` checks the canonical vector and rejects
representations that would flatten rich structure or differ from the actual
plain projection. `TestPrivateMessageReceiptFixture` uses the ordinary store
migration, channel creation, send/reply/thread, member changes, hide/delete
and PostgreSQL revocation. Current private message succeeds; old history
before joining, outsiders including admin, wrong origin/account, rich body,
reference/reply and thread reply, replacement session, expiry, live identity
denial, actual hide committed between two checks, deletion, revoke/rejoin,
incarnation rotation and revocation are rejected. The other viewer still
sees a message hidden only for its owner. No real data is used. Hosted Go
CI already supplies the disposable `phara_messenger_fixture` database to
`go test ./...`; this test creates and drops only its unique fixture schema.
Local PostgreSQL 17 synthetic run passed, exact fixture stopped.

A context revision and membership bigint alone are **not durable restore
lineage**: database backup restoration/rollback can return old values or
reuse IDs. No current stable Messenger authority incarnation spans restored
databases. Random process-fixture lineage denies all previous receipts on
restart, not a production substitute. The deployed gateway itself is not
connected to this fixture (the actual identity cookie/ticket handler is
exercised below). A later host binding
must independently verify exact origin, profile/tab, server instance,
session and current identity/ACL state, with a durable restore/recovery
incarnation and bounded expiry proven under the deployed service boundary.
A live authorization check cannot prevent every concurrent change after
that check; consume only after a fresh verification at the host immediately
before/after decryption and purge on invalidation. There is deliberately no
offline display, actual native persistence, browser cache, server-issued
grant, cross-service DB coupling or existing-message reconstruction here.


## Actual identity and independent service boundary (additional fixture)

`TestPrivateMessageReceiptLiveIdentityFixture` runs only with a separately
explicitly enabled, exact marked loopback cluster and two dedicated synthetic
database names. The identity database must contain the ordinary migrations
through 066 and zero accounts; the Messenger database must have an empty
public schema. Actual identity and Messenger runtime roles use the same
restricted grant block as existing platform contracts; cross-service DB
connections are denied. Synthetic users and random cookie credentials live
only for the fixture. The real PlatformReader and PlatformFacade serve their
existing internal ticket and introspection routes over the supported loopback
HTTP transport of the private service protocol (simulated HTTPS public origin,
not a new public listener or a deployed TLS gateway). The real RemoteIdentity
client performs HTTP introspection, not a stub. A real gateway-role request
with the actual cookie obtains an Ed25519 capability; wrong actor is rejected.
No capability or cookie is sent to a browser, persisted beyond the synthetic
DB, or printed.

The test enrolls/inspects the same test-only receipt using real current
identity and Messenger authorization, counts both actual introspection calls,
denies a wrong Origin/account and a nonmember administrator. Updating the
actual session expiry triggers a new epoch and denies the old signed ticket
before any webhook; deleting the actual session denies the replacement ticket
via identity while the Messenger projection is still unrevoked. The actual
platform outbox sender delivers the signed revoke event to the existing
Messenger Handler; local durable revocation then denies before introspection.
A new login works, but removal/rejoin invalidates old private history.
The other member remains authorized.

Local actual PostgreSQL 17 run with two independent synthetic DBs passed;
the owned port and cluster were released. The hosted Linux cache-proof job
creates both exact empty databases in its existing owned loopback container
after the earlier workspace proofs and requires the actual test PASS marker.
The Android/native jobs remain unchanged. This establishes real cross-service
identity/session and content ACL checks, not durable restoration incarnation,
native private payload storage, production gateway integration, or offline
authorization. Those remain blocked just as before.
