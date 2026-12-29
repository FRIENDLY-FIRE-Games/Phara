# Universal drag V1 follow-up: persisted ordering contracts

**Design and test-only prototype, not an activated migration or API.** Based on
the four verified adapter slices through #181. Existing production readers,
writers, rank-free container moves and ACL remain untouched. Rank/ordering
controls must remain absent until their server contract is available and the
appropriate deployment gate is approved.

## Inventory and scope decisions

| Surface | Existing persisted authority | Desired order and scope |
|---|---|---|
| Workspace rail | `GET /api/auth/navigation`, `PUT /api/auth/navigation/tabs` in `internal/auth/navigation.go`; migration 054 `phara_navigation_preferences(account_id,visible_tabs,recent_spaces)`. Current server array preserves input but client `space-navigation.ts` filters against fixed defaults and `workspace-view.ts` converts to Set. Old permanent actions accepted then discarded. No version CAS. | Personal account-wide module order, independent of visibility and of recent spaces. Only overview/documents/tasks; no search, notifications, settings or controls. |
| Document tree | Migration 007 + 062 typed same-space parent FKs; `GET /library/tree` sorts kind, lower(title), ID and cursor encodes this; `PUT /library/tree/move` typed node/parent/expectedParent, editor + same-origin, visible-node check, per-space advisory structural lock, actual ancestry/cycle check. | Shared per-space, per **actual visible parent** order of mixed folder/document children. Preserve stable IDs, links and contents; shared structural changes, not each user's private local order. |
| Task Kanban | Migration 017 tasks have unique space task number, statusId, version; `GET /tasks?board=1` is global number-DESC pagination; `PUT /tasks/{id}` checks version under row lock, editor, archived, current workflow. Column status position exists but card rank does not. | Shared per-space, per-status order of active cards. Table and timeline keep their existing independent ordering/date semantics. |
| Messenger navigation | Already uses ordered positions, per-account preference version and membership lock; integrated in fourth slice. | No new ordering contract. |
| Workspace sidebar panel and voice chat pane | Width/collapse/resize only. Voice shell pointer handles resize. | Do not convert resize into item drag. |
| Windows native shell | `clients/desktop/shell.js`, native `dock-layout.cjs` and registry/main IPC already persist tab/dock layouts. Its trusted input crosses native WebContentsView boundaries using tokenised `setDrag`, capture recovery and guest input, and native preview currently updates live geometry. | Separate native adapter gate described below. Do not import generic DOM pointer listeners without preserving native authority/recovery. |
| Timeline | `task-timeline.ts` has date-range placement/move/resize/link gestures; existing versioned timeline command. | Domain-specific spatial date movement; not sibling/rank order. Preserve existing resize/link behavior. |

## A. Personal workspace sidebar order

- Add a separate ordered full permutation of the three stable keys, `tab_order`,
  with deterministic default `['overview','documents','tasks']`, and
  `tabs_version` (positive bigint). Hidden keys keep their slots rather than
  disappearing from order. A task feature gate still controls visibility and
  access; reordering never visits or grants any space. Recent-spaces data and
  visit updates are independent and are never overwritten by tab writes.
- Proposed additive response fields on authenticated `GET /api/auth/navigation`:
  `tabOrder`, `tabsVersion`. Legacy clients ignore fields and retain their old
  fixed presentation. New client only enables drag when capability and fields
  validate. Existing `PUT /tabs` keeps its legacy shape/filtering, updates
  visibility only, and increments `tabs_version` if visibility changes. Never
  overwrite the new order from old clients' normalized checkbox arrays.
- Proposed same-origin/account-authenticated `PUT /api/auth/navigation/tabs-order`
  body `{expectedVersion,source,anchor:{key,side:"before"|"after"}}`; no
  account/space IDs supplied by the caller. Validate both distinct stable keys
  and currently visible membership. Lock/create the account row, compare
  positive version, reorder only visible slots, leave hidden slots in place,
  return authoritative order/version; 409 on stale state, 400 on invalid
  duplicates/keys/anchor. No-op returns current without bump. Recent visit does
  not bump order version (its column remains independently updated under the
  same row's transaction lock).
- Backfill all rows to old rendered default, not arbitrary historical checkbox
  array order. A new row receives defaults. Validate exact permutation (no
  missing/unknown/duplicate keys) and monotone version in DB/code. Preserve
  existing same-origin/session checks, public action placement and role gates.
- UI uses vertical insertion line between currently rendered visible navigation
  items, whole tab with normal click/keyboard action; Alt+arrows/menu provide an
  accessible equivalent. Do not display line for hidden/disabled feature tab.
  After ACK re-render rail and checkbox order; on conflict restore and refetch.

## B. Shared document sibling order

### Data model and compatibility

Use a unified placement sidecar (working name `phara_tree_order`) instead of
separate folder/document rank columns, because mixed sibling uniqueness must
span both tables. Scope by `space_id` and actual typed parent
`(parent_kind,parent_id)`, with root represented by `('root',0)` in a
normalized/generated key, not SQL NULL equality. One typed source key per
space/node (`folder:42` is not `document:42`). Use mutually exclusive nullable
folder/document ID columns with matching existing same-space foreign keys and
generated typed node key; source FK deletes its rank row. Parent references use
the same actual domain foreign keys; do not replace parent constraints or
duplicate hierarchy/cycle authority. A deferrable unique constraint
`(space_id,parent_kind,parent_id,rank)` and one placement per typed node enforce
collision-free rank. Rank data never points to another space.

An internal bucket revision row keyed by space+actual typed parent is updated
inside the same structural transaction; create/bump both source and target
buckets on a parent move, once for same-parent reorder. Existing
`lockLibraryTree` is the coarse initial serialization domain; no advisory-lock
order change for folder/document creation/move. All structural writers must
maintain placement atomically: `internal/auth/documents.go` create,
`library.go` folder create, `library_tree.go` parent move; audit every
import/restore/deletion and migration path. Renaming or publishing content must
not reorder ranked siblings after cutover. Legacy create/parent move still
works and appends to the actual destination order; old GET remains title-sorted.
Document content/version and publication workflows remain unchanged.

Backfill actual parents in deterministic kind/title/id order (folder name and
published document title; stable typed ID fallback for a non-published draft).
The old per-view sort of a private draft can differ; never use another author's
draft text as the public rank key. Preserve existing visible published ordering.
Batch by space under the existing structural lock, resumable and idempotent;
verify one placement per live node, actual parent equivalence, unique positive
rank, no orphan. New writes dual-maintain rank before any ranked read flag.

### Confidentiality: actual versus projected root

Current `visibleLibraryTree` deliberately promotes a visible descendant of a
hidden draft to the *display* root, redacting the hidden parent. Never equate
that display root with physical root for reorder; never expose raw rank, hidden
parent ID, missing-row counts or a special per-node marker identifying such
projection. The first safe ranked-tree rollout leaves **root sibling rank
disabled uniformly for every account** (no feature choice based on whether
hidden projections exist). Root parent moves remain via existing move API and
container highlight, exactly as #174. Root order requires a separate reviewed
privacy design (e.g. explicit personal projected-root order detached from shared
hierarchy) rather than leaking which row has a hidden parent. This is a known
product limitation to resolve, not claimed complete.

For a non-root authorized parent, list only visible direct children (existing
ACL); projected-root case cannot arise there. Hidden same-parent children may
exist in the actual bucket, but client rank/adjacency tokens expose only an
authorized visible order. Public CAS token is opaque, account/space/parent
bound, computed from visible ordered typed IDs and visible scope (e.g. signed
digest, not raw monotonically increasing internal bucket revision). A hidden
sibling change with unchanged visible ordering must not cause a visible
information leak. Server owns internal revision/lock and recomputes full rank
while preserving hidden siblings' relative order. No hidden node ID/parent/rank
in JSON, cursor or errors.

### Proposed ranked read / move

Capability-gated `GET /api/spaces/{space}/library/tree?kind=...&id=...&order=rank-v1`
uses rank + typed ID tie break, an opaque authenticated cursor (scope/parent,
order contract, visible revision, stable anchor), returns opaque visible
`orderToken` for the whole authorized ordered branch, and keeps 250 page size.
Do not reuse legacy title cursor under the ranked query. Token generation uses
server-side visible ordered digest (benchmark large branches; bounded paging
cost and token expiration review); no raw hidden rank. Reject mixed/expired
cursor deterministically with fresh-page instruction. Legacy requests keep
existing sort/cursor.

Proposed same-origin `PUT /api/spaces/{space}/library/tree/order`:
```json
{
  "node":{"kind":"document","id":43},
  "expectedParent":{"kind":"folder","id":9},
  "parent":{"kind":"folder","id":12},
  "sourceOrderToken":"opaque",
  "targetOrderToken":"opaque",
  "anchor":{"kind":"document","id":51,"side":"before"}
}
```
Only an editor with existing library role and visible source/target/anchor
may write; anchor distinct, actual child of destination, same space, eligible
non-root visible branch. Source expected parent must remain actual (use existing
visible parent check and actual write verification under lock), reject self,
descendant and cycles (same server actual ancestry code). Validate both visible
tokens in the transaction, then derive actual neighboring ranks around visible
anchor (including hidden actual siblings internally) and atomically update rank
and actual parent if needed. For a known empty destination or explicit inside
container append, allow explicit `anchor:null` only with authorized target
token; insertion after a loaded row uses `side:"after"` even with more pages,
never claim page end is actual end. No-op same actual order does not bump.
Return node receipt and new authorized tokens/visible page; 409 stale/token
conflict, 400 invalid/cycle, same existing 403/404 for denial. No inaccessible
target line. A scope/ACL change during gesture resets the preview; server still
rechecks. On successful parent move preserve IDs/URLs/drafts/versions and audit
existing structural event plus ranked placement, no content version bump.

## C. Shared Kanban card rank

Use a sidecar `phara_task_board_order(space_id,status_id,task_id,rank)` with
one active placement per task, unique deferrable `(space_id,status_id,rank)`.
Same-space task/status FKs; prefer a deferrable composite FK to a unique
`(space_id,id,status_id,archived)` tuple on tasks, with sidecar `archived=false`
check, so a status/archived change cannot leave a stale active placement even
if an overlooked writer executes. Task deletion cascades its placement.
A bucket revision table is keyed by space/status. Initially serialize these
structural writes per space under a dedicated advisory transaction lock; lock
order must be established consistently with existing membership, task policy,
workflow and row locks (acquire existing authorization/policy locks first,
then board-order lock, then bucket/task rows in deterministic key order).
Do not change existing task ACL or workflow checks.

Backfill active cards in existing `number DESC` per status (same observed
board order). Keep archived cards out; restore/new/create/copy append (or
explicitly choose prepend product rule; adopt **prepend for new cards** to
match existing highest-number-first creation, append for restored or
status-only moves). No rank reorder from ordinary content edit. All structural
paths must maintain placement and revision atomically: `tasks.go` create/
`updateTaskRecord` (includes edit/bulk/agent/CLI/copies), `task_status_archive.go`
status remap (bulk affected buckets), task archive/restore/deletion, import/
restore. Audit all direct writers, including `task_bulk.go`, agent operations,
SQL migration restore. Status order and timeline dates are not card rank.
A pure same-status reorder doesn't change task content version/history; it
does compare task version/current status/archived state and emits a separate
rank-order audit/receipt. A cross-status rank move uses existing transition
validator and exactly one existing task version/history/notification mutation.

Current global `GET /tasks?board=1` paginates by number, unsuitable for canonical
rank adjacency. Proposed capability-gated ranked board read per status:
`GET /api/spaces/{space}/tasks/board?statusId=N&after=opaque&order=rank-v1`
returns authorized active cards + bucket version token, page cursor scoped to
status/rank contract. Keep existing table/detail/query routes unchanged.
Reuse current task filters and ACL. Initial ranked drag lines only on
**unfiltered active board**: any completion/mine/assignee/custom search/archive
filter or unsupported cursor removes rank targets; existing status container
transfer remains. In ranked unfiltered pagination explicit anchor-before/after
loaded row is valid; never infer global end from incomplete page. Include
`next=null` or empty bucket proof for explicit append. Board move response
supplies updated card/receipt + bucket versions/refresh hints, preserve existing
selected task details and panel draft safety.

Proposed same-origin editor-only `PUT /api/spaces/{space}/tasks/{task}/board-order`:
```json
{
  "expectedTaskVersion":7,
  "expectedStatusId":11,
  "targetStatusId":12,
  "sourceBucketVersion":3,
  "targetBucketVersion":6,
  "anchor":{"taskId":91,"side":"after"}
}
```
Validate source/target/anchor same space, current active task, writable status,
current workflow transition if status changes, both positive bucket versions,
anchor actual target-status membership and visible access. Transaction checks
authoritative task version/status/archived + bucket versions after lock.
Cross-status move atomically updates task via existing `updateTaskRecord` and
rank rows, never double version/history. Same-status order changes rank only.
On stale CAS return 409, update from server after fly-back. Reader/archived/
foreign/forbidden transition denied with existing errors. No extra generic Undo.
Old clients continue number order and old status-only writes dual-maintain rank.

## Sparse rank algorithm and concurrency

Internal positive bigint ranks only, never raw browser floating midpoint.
Prototype uses bounded `MAX = 9_000_000_000_000_000` and step 1024. In a bucket
sorted by rank, resolve the requested explicit before/after anchor excluding
source; use integer midpoint of two neighbor ranks; at end use +1024 (bounded),
at front midpoint with zero sentinel. Reject self-anchor/unknown source or
incompatible bucket, or no-op placement. If no integer gap, deterministic
rebalance current canonical order to 1024, 2048, … under same bucket transaction
then resolve again. Fail closed if max bound would overflow (never clamp to
duplicate). Deferrable unique constraint permits temporary collisions during
rebalance, validates final state at transaction commit. No client chooses rank.
Typed ID tie-break only for migration/diagnostics; duplicates after migration
are invariant failures, not tolerated ordering.

CAS checked under lock before any mutation. Canonical bucket lock order avoids
source/target inversion deadlocks; same bucket increments once; two concurrent
writers from same revision cannot both succeed. No partially moved source on
denial/rebalance failure; transaction rollback. Foreign/missing/hidden anchor
returns generic invalid/access, never reveals hidden row details. Test-only
prototype under `deploy/load/universal-rank-*` demonstrates integer gap,
rebalance, no-op/visibility, stale version and actual PostgreSQL lock/uniqueness;
it is not production handler/schema.

## Rollout and acceptance gates

1. Review product choices: shared document/task order, uniform root rank
   limitation, filtered board status-only, new card prepend/restore append,
   personal rail hidden-slot policy. Review privacy and server token scheme.
2. Build production migration/handlers separately after approval; migration
   is additive, gated, reversible. First ship empty sidecars+dual-writing paths;
   no UI line enabled. Backfill resumable with lock/metrics (counts, invariants,
   no private names/IDs in reports); verify all structural paths, restore,
   backup and compatibility. Historical release rollback must avoid dropping
   sidecars while a newer writer may use them. If disabled, preserve ranks and
   old behavior; feature flags off before rollback. No opportunistic local order.
3. Unit/property tests: typed ID collisions, sparse insert/after/before,
   no-op, first/last and empty, duplicate/overflow/gap rebalance, hidden slots,
   invalid anchor, stable hidden relative order. PostgreSQL integration:
   real application permissions, cross-space/hidden-parent non-disclosure,
   stale order/source/target/task CAS, simultaneous opposite-direction moves,
   rebalancing unique constraints, archive/restore/status remap/create/copy/
   bulk/agent/import/legacy client, transaction rollback, cursor page behavior,
   migration/rollback from historical fixture, audit. Test actual concurrent
   transactions, not only sequential mocks.
4. Capability-gated adapters use common preview/placeholder and exact persisted
   line only when endpoint/tokens authorize. Test reload/cross-device order,
   preserving selection and IDs, stale response, ACL change, no layout shift on
   pointer motion except explicit auto-scroll/expand, invalid/Esc return,
   reduced motion, screen reader and keyboard equivalent. Server denial
   never installs optimistic rank. Physical Android on real WebView: tap opens,
   swipe scrolls, ~500ms hold begins visual transfer, drag across scroll edges,
   before/after line accurately matches order after reload, rotation/blur/
   hardware Back/cancel and controls remain functional; test at least two
   screen sizes and reader/editor roles. Desktop browser and packaged Windows
   smoke on real input, not just synthetic touch.
5. Native shell separate adapter: share layout-independent preview/placeholder
   and state primitives from core in a packaged, CSP-allowlisted asset via
   existing build/manifest workflow, keep native token/capture recovery and
   `onDragInput` forwarding, trusted event validation, exact release
   `moveTab` IPC, no split resize changes. Remove native live tab-geometry
   preview only after hit targets can be projected over WebContentsView without
   exposing or relocating guest content; preserve existing tab identity,
   unsaved state, server scope, visible pane fit and no stale preview commit.
   Require Windows `desktop-smoke.cjs` real multi-pane/guest capture-loss,
   resize, tab order, cancel, busy/session and packaging/CSP tests; only then
   mark this surface integrated. Timeline move/spatial and Visual Board need
   their own domain lease/date validation and adapter acceptance, not fake rank.

No production schema version, route, feature flag, deploy or ACL change is
authorized by this design.
