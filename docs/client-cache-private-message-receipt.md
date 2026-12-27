# Private Messenger snapshot receipt: isolated live-authority fixture

This is a test-only admission experiment, not a feature flag, route, persistent
cache, native verifier, or offline permission. It does not expose a server API
or modify either service schema. All its code lives in Messenger test files.

## Existing authority used

- `Server.channelRequest` enforces the exact configured Origin on POST, one
  exact X-Phara-Account, existing Ed25519 capability verification (audience,
  server scope, actor, session ID/epoch, expiration), Messenger local
  revocation/disabled-account projection, and a fresh identity introspection.
  The fixture uses real signed synthetic tickets and a **synthetic**
  introspector, not an actual identity-service connection. Existing platform
  contracts cover the actual identity service separately.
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
restart, not a production substitute. The deployed gateway and identity
cookie path have not been connected to this fixture. A later host binding
must independently verify exact origin, profile/tab, server instance,
session and current identity/ACL state, with a durable restore/recovery
incarnation and bounded expiry proven under the deployed service boundary.
A live authorization check cannot prevent every concurrent change after
that check; consume only after a fresh verification at the host immediately
before/after decryption and purge on invalidation. There is deliberately no
offline display, actual native persistence, browser cache, server-issued
grant, cross-service DB coupling or existing-message reconstruction here.
