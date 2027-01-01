# Discussions review: M013 compatibility and admission boundary

The current Messenger M011 release has no followed-thread state. The independent
DND review predecessor `cc38fee5cb405581cbf9eccc9a730a3834269f9510a59bdb351da144a7f41b7f`
uses Workspace73/Messenger12. This proposal assigns Messenger13 after that exact
predecessor **without changing ordinary schemaVersion, registry, startup,
release or any feature flag**. The registration/activation decision and
independently reviewed backup/restore remain separate.

Compact message prerequisite was cherry-picked as `a2c07c38` (original
`b22b94ab`), discussions source as `be31a805` (original `c63eb41f`). DND test
inventory was retained; no sidebar or other unrelated UI change is included.

## Actual independent SQL catalogue measurement

A new disposable **PostgreSQL 17.12 loopback-only** cluster under the project
local-test-cache was initialized as synthetic bootstrap owner, with
`phara_messenger` an ordinary NOINHERIT, non-superuser owner of public objects.
The exact M001–M012 SQL was materialized from the review predecessor. Before
any M013 DDL, actual predecessor measurement reproduced:

- M012 ordinary catalogue:
  `3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85`
- M010 historical quiet catalogue:
  `548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec`
- M012 ACL true.

M013 candidate DDL was then applied in a transaction. The new exact ordinary
catalogue query counts 37 ordinary relations, hashes all columns, constraints,
indexes, sequences, functions and noninternal triggers, and separately projects
the previous 36 relations to reproduce the **same M012 digest**. Historical
quiet catalogue remains that same measured M010 digest; exact successor ACL
true. Actual M013 successor digest:

`247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd`

The older M012 query refused ledger13. A separate actual PG pass verified
wrong-scope DDL rejection, a PUBLIC SELECT grant on the new table made ACL
false, an unexpected old DND column changed the predecessor+successor digest,
and an unexpected follow-table column changed only the successor digest.
Rolling back each tamper reproduced both exact clean digests and ACL true.
Both M013 transactions were rolled back; actual predecessor ledger12 and absence
of the follow table were checked after rollback; synthetic server was stopped.

The pin in `internal/schema13/queries.go` is this measured successor digest,
not a hash of the migration text or an inferred value. The read-only measurement
function verifies the previous digest, historical quiet digest and exact ACL.
Its evidence is distinct from authorization: `MigrateTx` refuses missing/wrong
measured approval, verifies exact M012 scope/catalog/ACL, binds expected scope
to the DDL guard, runs in the migration lock and verifies successor exactly.
No ordinary caller invokes it. The SQL itself checks ordinary owner, no owner
role membership, exact ledger12, expected scope, database bootstrap owner and
absence of either draft or final follow table. Production activation requires
protected maintenance and verified recoverability, not merely the correct hash.

## Data and authority

- One follow record per original channel membership and root message in
  `messenger_discussion_follows`. Composite foreign keys tie the root to its
  channel and membership to the viewer. Client never passes a viewer ID.
  Leave/rejoin does not revive an old follow. Hidden/private-cutoff/archived
  roots are filtered. Deleted root is only a neutral marker.
- PUT/DELETE follow uses the current channel lock, exact actor/session and
  visible root; no reply may be followed as a root. Auto-follow occurs in the
  same transaction as a **newly inserted** reply, including attachments. Exact
  idempotent retries do not refollow after a manual unfollow.
- GET discussions is account scoped, max 50 rows/page, bounded offset 5000. It
  uses exact visible replies, existing membership read ranges and excludes
  own, hidden, deleted and prejoin replies from unread. Listing and filtering
  never send receipts or mark read. Opening the existing thread only
  acknowledges genuinely visible messages via the existing proof+dwell receipt
  controller.
- Names resolve only IDs already in the current page; internal identity roundtrip
  is followed by exact current projection/session recheck, including membership
  ID and channel version. No arbitrary people search, no persisted content
  cache, no extra presence query. The UI also prunes against locally current
  authorized channel version.
- Discussion capability remains absent in ordinary runtime and routes are
  unregistered unless the private review flag is used by isolated tests. No
  production flag, startup constructor or deployment action was added.

## Hosted actual-Go proof and remaining gates

Run the repository's existing dedicated fixed Messenger loopback synthetic fixture
(with `PHARA_TEST_MESSENGER_DATABASE_URL` and
`PHARA_FIXED_MESSENGER_FIXTURE_NONCE`, ordinary/non-superuser runtime):

```
go test ./internal/messenger -run 'TestDiscussionReview' -count=1 -v
```

`TestDiscussionReviewFollowReceiptsAndMembershipPostgres` now builds exact M012
through the private historical fixture path using explicitly bound fixture pins,
checks M012 exact admission, proves ordinary current readiness refuses M012, and
proves missing/wrong M013 approval preserves M012 before migrating through the
ordinary registry with a separate pin, then rerunning without approvals. It
proves historical M012 admission denies M013, checks wrong scope/ACL/old and
new table tampering, then executes real reply/follow/unfollow/receipt/hide,
leave/rejoin and deleted-root behavior on M013. The ordinary route denial test
does not require a database. Local Go was unavailable; these tests were
prepared for hosted execution, not claimed executed.

Before activation, independently verify encrypted backup/restore of the entire
successor catalogue and durable data (new follow table and original M012 quiet
tables/receipt ranges), wrong role/source/target and older admission rejection,
and exact runtime registry/startup integration. Do not copy fixture DDL into
production or use the measured pin as standalone consent. Native
Windows/Android and authenticated full-client multi-channel browsing remain
release gates.

## Ordinary registry compatibility candidate (review only)

Current Messenger now expects exactly schema13, independently pinned by
`PHARA_MESSENGER_M013_APPROVAL` for migration from exact M012. Current readiness
uses full catalog, historical quiet catalog and owner ACL checks, not a ledger
range. Historical exact schema10/11/12 fixture paths remain unexported. Workspace
remains 73. The signed writer epoch/fence and permit burn use exact schema13
checks; signed Direct Presence readiness requires 73/13 and denies 73/12.
The ordinary route/capability remains absent. No production config, migration
approval setting, or activation is part of this source-only review.

Focused hosted fixture tests (actual Go/PG required):

```
go test ./internal/messenger ./internal/presence -run 'TestDiscussionReview|TestM013ExactSeparateApproval|TestDirectReadyMatchesRegisteredSchemas|TestM003UpgradeWithExistingChannel' -count=1 -v
```

Run the current signed writer pair tests only in exact fresh synthetic 73/13
clusters. Preserve the existing M012 historical schema73/restore proofs unchanged.
For current writer fixture identification use a database comment
`phara-signed-fence-synthetic-fixture` set by the fixture bootstrap role; never
create a marker relation because the exact 13 catalogue forbids extra tables.
The old `quiet-prospective-measurement.sh` prospective-M012 fixture script is
historical, not an ordinary-13 deployment or proof runner. Current hosted
pair fixture provisioning must apply exact reviewed 13 after exact 12 before
running current writer/epoch/fence/ring tests.
