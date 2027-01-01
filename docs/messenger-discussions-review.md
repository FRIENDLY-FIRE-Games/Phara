# Discussions review: persistence/admission boundary

The current Messenger M011 has no followed-thread state. This candidate deliberately does **not** allocate a migration number, change schemaVersion or register a production constructor. M012 has independent quiet-authority work. `internal/messenger/migrations/review_discussions.sql` is a synthetic fixture candidate, not an operator command.

## Data and authority

- One follow record per original channel membership and root message. Composite foreign keys tie the root to its channel and membership to the viewer. Client never passes a viewer ID. Leave/rejoin does not revive an old follow. Hidden/private-cutoff/archived roots are filtered. Deleted root is only a neutral marker.
- PUT/DELETE follow uses the current channel lock, exact actor/session and visible root; no reply may be followed as a root. Auto-follow occurs in the same transaction as a **newly inserted** reply, including attachments. Exact idempotent retries do not refollow after a manual unfollow.
- GET discussions is account scoped, max 50 rows/page, bounded offset 5000. It uses exact visible replies, existing membership read ranges and excludes own, hidden, deleted and prejoin replies from unread. Listing and filtering never send receipts or mark read. Opening the existing thread only acknowledges genuinely visible messages via the existing proof+dwell receipt controller.
- Names resolve only IDs already in the current page; internal identity roundtrip is followed by exact current projection/session recheck, including membership ID and channel version. No arbitrary people search, no persisted content cache, no extra presence query. The UI also prunes against locally current authorized channel version.
- Discussion capability remains absent in ordinary M011 runtime and routes are unregistered unless the private review flag is explicitly used by isolated tests. No migration activation path or production data touch.

## Required before release/activation

1. Allocate compatible new schema after concurrent M012 plans settle, exact catalog/ACL/owner/fixed-ledger measurement, restore and ordinary older-boundary denial, upgrade verification, independent operator approval. Do not copy fixture DDL into production.
2. Run `go test ./internal/messenger -run 'TestDiscussionReview' -count=1 -v` in the same dedicated loopback synthetic Messenger fixture environment as existing M011 tests (only `TestDiscussionReviewFollowReceiptsAndMembershipPostgres` needs DB).
3. Confirm authenticated HTTP projection, receipt transitions across devices, leave/rejoin/hidden/deleted roots, eventual list refresh, native Windows/Android and multi-channel thread opening. Include atomic receipt/publishing tests and release capability only after verified migration.
4. Production enablement requires reviewed startup constructor and exact catalog gate; current source deliberately lacks one.
