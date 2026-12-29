# Cross-container ranked placement and additive recovery review

This candidate implements the previously reviewed bounded cross-container
contracts as dormant, unregistered handlers and opt-in transports. It remains
a test/review candidate, not an installed schema, active production route or
feature flag. No deployment, server credential, actual account data or native
release change. `docs/cross-container-rank-review.md` records the original
contract; this document records the subsequent implementation and gates.

## Implemented code and focused evidence

- Tree cross-parent: both actual non-root visible complete branches, distinct
  parents, dual account/space/typed-parent visible digest CAS, destination
  visible anchor, existing mixed actual ancestry/cycle/ACL and audit factored
  into the same `moveLibraryTreeNodeLocked` used by normal moves. Existing
  legacy sidecar trigger appends, only visible rank slots are reordered, both
  source/target order rechecked before commit. Root projection remains uniformly
  ineligible for rank, no hidden IDs or rank values returned. Missing trigger
  or stale target rolls back hierarchy and the original audit atomically.
- Kanban cross-status: bounded complete unfiltered active board <=50, dual
  exact column revisions + ordered task IDs/versions, current workflow version,
  existing editor policy locks and status transitions through actual
  `updateTaskRecord`. The legacy membership trigger increments both bucket
  revisions once; precise target insertion commits under those same revisions.
  Existing task content version/history/notifications remain actual domain
  behavior. Missing trigger or stale workflow/anchor/list rolls back task,
  history, notification and both rank buckets. Empty column/ordinary center
  uses ordinary status move and append, not synthetic rank.
- Both real DOM adapters use only a 2px sibling line on valid cross-container
  edge/gap, existing container highlight at genuine parent/column center,
  no optimistic order, stable origin placeholder, cancel/invalid return and
  scope/account fences. Existing accessible Move dialog and status form offer
  explicit before/after anchor only when validated complete target rank exists.
- Focused actual Go/HTTP/PG/browser suites add positive dual CAS, stale target,
  actual root/cycle/ACL/workflow rejection, hidden slot preservation, whole
  board/branch bounds, opposite-direction races, legacy fallbacks, missing
  trigger atomic rollback, ordered ACK, real status history/notifications,
  accessible placement and synthetic/actual browser pointer behavior. Existing
  same-parent/same-column, keyboard and CDP touch regressions retained.

## Migration numbers and exact compatibility contract

Current verified main `e79f7b75` has 67 numbered migrations. This development
candidate adds **zero** numbered files and records no schema migration version.
Do not reserve 68 independently of Board/quiet/other work. At final integration
re-fetch main, compare complete migration inventory and choose the next unused
number(s) only after all concurrent schema plans are reconciled by one reviewer.
A single reviewed additive migration bundle may contain all three contracts;
separate sequential migrations are acceptable if startup compatibility is
explicit and ordered. Rename rehearsal-only tables/functions/constraints and
handler SQL references consistently for final schema; never ship test-only
`rail_fixture_move`/fixture login/ready/done routes or fixture database names.
Keep migration DDL transactional, fail closed on partial backfill/missing trigger.

Required additive order:

1. Rail: add full three-key permutation and positive bounded tabs version,
   default former fixed order, preserve visible/recent arrays. Legacy visibility
   writer trigger increments only changed canonical membership/order, no visit
   increment; old binary must tolerate extra columns. Separate account CAS.
2. Tree: create mixed typed placement sidecar with same-space source+parent
   FKs, deferrable unique rank, no root placement. Backfill non-root physical
   nodes by current public kind/title/ID, no private draft title, lock structural
   writers or use staged resumable per-space dual-write/backfill and validate all
   actual parent equivalence. Trigger maintains create/reparent/delete/append,
   compact under existing structural lock. Review all imports/restores/folder and
   document deletion/account deletion and actual publication/draft concurrency.
3. Kanban: create per-space/status bucket revision and active-card sidecar,
   same-space FKs and deferred unique rank. Backfill old number-DESC order.
   Trigger maintains legacy insert, status, archive/restore and delete, bump
   revisions under stable bucket order, compact before overflow. Workflow uses
   existing status authority and policy lock. Review all non-app/bulk/import/
   restore/deletion paths and short exclusive per-space policy-lock contention.

The `TestRankedSchemaCompatibilityFixture` uses all 67 exact historical app SQL
migrations, seeds synthetic editor/session/navigation/tree/task state, and
exercises actual existing legacy HTTP reads/writes before the three additive
rehearsals, after all three coexist, and after reconstructing the legacy-only
route table (simulated application rollback **retaining** additive rank data).
It verifies legacy title/number presentation, visibility/recent semantics,
status/task version, tree parent, rank trigger preservation and schema version
count/max exactly 67. A final disposable-only DDL down rehearsal removes the
three test sidecars/columns/triggers, checks legacy data and writes again. This
is not an instruction to drop production rank data on rollback. It is actual
DB/handler compatibility proof; it does not claim a historical release binary
has been started or a real deployment backup restored.

## Morning approval gate and safe rollback

Before activating, obtain the single reviewed morning approval Roman requested
for the chosen release batch, after selecting numbered migration(s), reviewing
real schema/backfill inventory and lock plans, implementing actual gated route
registration and app transport mounting behind validated server capabilities,
and passing normal exact full PR checks plus the relevant focused gates. Build
and rehearse old-binary startup against additive schema on a disposable copied
backup; take encrypted verified backup before applying real migrations, restore
and verify representative hierarchy, task history, preferences and rank checksums
using existing recovery process. Enable server/client capability only after
all backfill/trigger validation and compatibility checks. If startup or capability
fails, disable rank mount/routes and revert app binary; retain additive columns/
placements and triggers while old writers can run, never silently erase rank or
task/document hierarchy. Recovery from failed DDL uses the verified backup and
reviewed transaction/repair, not production destructive down rehearsal.

Remaining beyond this dormant code: actual selected production migration files,
server route capability/startup gating, integration with real app host filters/
pagination/writer queues/account scopes, real backup/recovery/startup and mixed-
binary acceptance, complete normal PR CI, physical Android/Windows shell user
acceptance, and separate root projection ordering decision. Existing desktop
native tab dock remains its own compositor/IPC acceptance gate. Do not equate
focused CI green with active rank release. No production changes tonight.
