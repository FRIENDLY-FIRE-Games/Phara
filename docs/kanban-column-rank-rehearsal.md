# Shared Kanban same-column rank: dormant first slice

This independent candidate is based on the verified rail #201 + e79 main.
Tree sibling-order #206 is still under its own hosted acceptance; it is not
inherited into this candidate, so the two can be tested independently and
batched once reviewed. No registered production migration, route, runtime flag
or mounted rank transport. Existing board and status move remain unchanged
when OFF. No broad CI workflow is added: the focused gate below is available
for the next grouped CI run.

## Exact eligible scope

- Shared per-space/status active-card order, same status only. Old table,
  timeline, archived view, filtered/custom views and partial pages retain
  their ordinary number-DESC ordering. The rank read refuses any filter or
  pagination query and only succeeds when the entire active task set is at
  most the existing 50-card single-page limit, all statuses active. The UI
  requires host-supplied complete/unfiltered state and every current card ID,
  status, version and every status page to match exactly. It does not import
  hidden tasks into the board or infer missing neighbors. If either side
  refuses capability, no rank drag handle/line is offered.
- Same-column committed move sends expected bucket revision and the full exact
  ordered ID/version permutation, plus distinct source and anchor with expected
  versions. Authenticated account binding is mandatory, editor role and
  same-origin PUT remain required. No account identity, new status, arbitrary
  rank, filter or visibility fields can be supplied by JSON. Changed content
  version, membership, order, archived task, foreign status/card or incomplete
  list reject; no-op does not increment revision. Shared rank mutation does not
  mutate task content version/history; it uses separate order revision and
  records the same authorized task audit object. Ordinary status changes still
  use existing versioned workflow handler and container highlight; no cross-
  status ranked insertion is claimed or implemented.
- Short transaction: acquire existing space policy row exclusively before
  team locks and editor check, then lock bounded active task rows by ascending
  ID, then one bucket row; never upgrade from FOR SHARE (two rank writers would
  deadlock). Ordinary task writers already take shared policy lock first and
  workflow settings use exclusive lock. Legacy rank trigger locks affected
  bucket rows by ascending status; rank update verifies complete membership,
  revision, versions and persisted ACK before commit. No table-wide lock.
  Audit any nonstandard/import/restore/maintenance writers for lock ordering
  and contention before enabling; exclusive space lock intentionally favors
  conservative correctness at this small 50-card bound.

## Rehearsal, rollback and tests

The isolated SQL sidecar uses same-space source/status FKs, independent bucket
revision, deferred unique sibling rank, positive bounded sparse positions and
backfill by former number DESC. Legacy inserts, status changes, archive/unarchive
and deletes update placement and bump affected bucket revision in transaction;
append legacy transfers without pretending the old UI chose a rank. Compact
sparse ranks before overflow under the same bucket locks. Backfill, rollback,
status/space/account deletion and non-app import paths need representative
backup/restore rehearsal before numbered migration; old readers ignore additive
placement and remain usable after rollback. Never erase placement on app
rollback. Larger/ranked paginated boards and cross-column insertion rank need
separate design and acceptance; do not activate this bounded slice for them.

The focused hosted gate `PHARA_KANBAN_RANK_FIXTURE=1 bash deploy/load/kanban-column-rank-ci.sh`
requires the existing dedicated PostgreSQL CI service, locked Go/npm cache and
Playwright browser. It executes all 67 exact historical app SQL migrations into
a fresh disposable dedicated database, applies only the test rehearsal, mounts
actual auth rank handlers and existing task list/edit HTTP routes on loopback.
Tests cover anonymous, foreign-origin, mismatched account, reader/foreign space,
archived or foreign-status task, feature OFF, incomplete/filtered query, stale
card version, stale/racing order CAS, actual legacy status transition denial,
status move/version/archival, append/compaction and whole-board >50 rejection.
Actual browser uses the existing real task board component and actual HTTP/PG
for the same-column line, original geometry/preview, cancel, delayed ACK, stale
order conflict, account switch during delayed transport, keyboard, CDP touch,
actual status container and filtered/incomplete/OFF/reader fallback. Local Edge
runs identical gestures with synthetic transport plus original Kanban regression.
Physical Android and real user acceptance remain explicit later gates.

The marker is exactly a thin 2px horizontal line between cards, including
nearest row edge in the row gap; no neighboring card or column rectangle for
ordinary reorder. Actual different status target remains a container highlight.
