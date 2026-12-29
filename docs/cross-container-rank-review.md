# Combined dormant rank candidate and next cross-container contract review

## Exact integration evidence

The local integration combines main `e79f7b75`, rail `0bfee36a` (#201),
non-root tree siblings `8695d1e7` (#206), Kanban same-column `1263f246`, and
focused CI `af450937` (ordinary merge commits; no rewrite). #201 and #206 each
passed all eight hosted checks, including actual auth/HTTP/PG/browser rank
gates. Focused Kanban run `52522251704` passed exactly one push-event hosted
job in 104 seconds, including actual task workflow/list/edit routes, auth,
PostgreSQL and browser; no PR was created. The integration checks exact
source/fixture equality against those tested heads and targeted strict TS
across the three adapters. Existing route registration, numbered migrations,
production feature mounting, branch protection, deployment and security
workflow are unchanged. This is a local combined review candidate, not an
activated feature or a replacement for final full PR CI/device acceptance.

## A. Cross-parent tree placement (bounded non-root to non-root only)

### Eligibility / request

Current structural move supports actual parent CAS, existing library editor
ACL, same-origin and actual ancestry/cycle verification. Current sibling rank
supports complete visible branch <=250, typed identities and encrypted visible
order digest bound to account/space/typed parent/editor view. Both must hold.
Do not add rank placement to root in this change, including any source or
destination displayed at projected root. Such a restriction applies uniformly,
not per hidden-parent observation. Do not rank across different spaces.

The candidate request contains `node`, `expectedParent`, `parent`,
`sourceOrderToken`, `targetOrderToken`, `anchor:{kind,id,side}`. It accepts only
typed valid non-root parents, distinct parent buckets, visible distinct source
and anchor, anchor in actual destination, side before/after. Both complete
visible branches must be available; target size after insertion must remain
<=250. No numeric raw rank, hidden parent, viewer-provided identity, ACL or
arbitrary whole order field. Keep current account binding and existing
same-origin/libraryRoute/withLibraryRole authority. Empty destination or
explicit center drop is ordinary parent-container placement and existing
legacy append, with no sibling line; root or noneligible/partial branch also
remains container-only. Never infer a rank from visible pagination or counts
of hidden rows.

### Transaction / compatibility

1. Start the existing editor transaction, take policy locks then the existing
   per-space structural advisory lock. Read both actual non-root visible
   branches and validate both tokens, source/anchor and expected parent before
   any structural change. Moved source actual parent must match expected;
   destination visible and same space. Hidden-only membership or rank changes
   do not invalidate visible order token if visible order unchanged.
2. Factor the current `moveLibraryTreeNode` hierarchy/CAS/actual-ancestry cycle
   logic into one shared domain operation without weakening its existing ACL,
   errors or auditing. Do not implement an alternative unchecked hierarchy
   UPDATE. Actual ancestry includes hidden nodes, but no failure response
   reveals their identities. Preserve descendants, links, content and typed
   identity. Source subtree moves once.
3. The staged sidecar trigger removes old rank and appends the relocated document
   or folder in destination under the same structural lock. Require actual
   destination placement returned; absence/mismatch rolls the entire hierarchy
   transaction back. Re-read both visible branches. Source survivors retain
   old rank slots; destination includes the new appended visible slot. Form
   requested visible order by moving source before/after anchor and reassign
   only those currently visible rank slots. Hidden ranks stay untouched;
   deferred uniqueness covers temporary swaps, existing trigger compacts
   sparse slots if necessary. Do not shift hidden ranks merely to manufacture
   a visible insertion line.
4. Re-read both authoritative ordered visible results and compare with expected
   surviving/source and requested destination sequences, including actual parent
   of moved node. Return both refreshed encrypted tokens and visible nodes only.
   Roll back any mismatch, stale CAS, denied/cycle or unexpected membership.
   Use a single logical audit event through original domain's audit authority;
   no hidden parent/anchor IDs or private title metadata in response or new
   audit detail. Review concurrent draft publication/deletion under existing
   visibility semantics before production activation.
5. Older clients still use existing title-sorted list and parent move. Trigger
   dual-maintains placements and appends legacy moves; no old API shape change.
   Ranked API must be capability-gated after reviewed numbered migration and
   full rollback rehearsal. Root rank remains a separate explicit privacy
   decision (personal projected-root ordering is one possible distinct product,
   not silently shared physical-root rank).

### UI and targeted acceptance

Only when source and target non-root complete ranked branches are both valid,
show a thin 2px **horizontal** line at destination sibling edge. On center drop
retain genuine folder/document container highlight, no rectangle for mere
ordering. Hover expansion can reveal branch under existing policy, then enable
line only after fully validated ranked read; no line on loading, stale, root or
paged branch. Stable source placeholder/subtree and fixed preview until ACK;
Escape/invalid return, no optimistic placement, refresh both on conflict and
fence account/space change. Focused actual HTTP/PG and browser fixture should
cover both folder/document typed parents, moved subtree, concurrent A->B and
B->A, stale source/destination token, anchor deleted/moved, hidden-only change,
reader/foreign origin/foreign space, actual mixed cycle including hidden ancestor,
root redaction, old move and create race, exact trigger/compaction rollback,
empty/partial branches, keyboard accessible explicit placement, CDP touch.
Physical Android still required.

## B. Cross-status Kanban placement (complete unfiltered board only)

### Eligibility / request

Do not extend same-status rank command into an implicit workflow mutation.
Use an explicit cross-status rank-placement command, only when entire active
unfiltered board fits existing 50-card complete page, all live statuses known,
both column snapshots validated, no filters or archived cards, and existing
workflow permits transition. Body includes source status and destination status,
current workflow version, both expected rank revisions and exact ordered ID+
version lists, source task+version, destination anchor task+version and side.
No raw rank or author/account identity. Check source is currently active in
source status, anchor active in destination, same space, distinct statuses.
Reader, manage-only user without editor role, disabled Tasks, archived status,
unknown/foreign/filtered/incomplete list and forbidden workflow reject. Empty
column/center remains the ordinary status-container move, no rank line.

### Transaction / compatibility

1. Use existing mandatory authenticated account binding, same-origin and policy
   authority. Acquire exclusive existing space policy row first (never upgrade
   from shared), team locks, verify editor, current workflow version/transition,
   bounded complete active set, lock task rows by ascending ID then both bucket
   rows by ascending status ID. Compare both exact snapshots, source and anchor
   task versions, both bucket revisions. Existing ordinary card/workflow writes
   serialize under policy locks; legacy rank trigger locks buckets in same order.
2. Call the actual existing `updateTaskRecord` with the source expected version
   and requested target status in this same transaction. Do not implement a
   second direct `UPDATE phara_tasks` path. It owns workflow validation, task
   history/content version, notification and existing rule checks. Verify returned
   task status and authoritative version; rank placement never bypasses them.
3. The legacy status trigger moves sidecar membership and bumps both revisions
   once, appending source to destination. Check both buckets now reflect exactly
   the expected membership delta (source version increment only). Reorder
   destination relative to anchor using destination's occupied rank slots and
   deferred uniqueness, with source survivors unchanged. No extra revision bump
   is needed in this atomic transaction, because membership trigger already
   advanced both revisions once and all changes commit together. Same-column
   order still increments its single revision because no membership trigger
   fires. If the trigger is missing, status version/placement/revision mismatch,
   invalid anchor, or any write fails, roll back entire status/history/notification
   and rank operation together.
4. Return authoritative updated task card, both complete ranked snapshots with
   new revisions, and workflow version. No optimistic status/order mutation.
   Existing legacy status move still performs ordinary workflow transition and
   append trigger without claiming an exact insertion rank. Table/timeline and
   filtered/paginated boards remain unaffected; do not make partial card pages
   appear ranked until separately designed safe cursor/visibility contract.

### UI and targeted acceptance

Only complete eligible source/destination + allowed current workflow can show
thin horizontal sibling line on a destination card edge/gap. Column surface or
empty column remains genuine container highlight and existing status action.
Never show full-column background for same-list rank or for a confirmed precise
cross-column insertion. Keep original card slot unchanged; actual domain ACK
atomic, conflict refresh both columns, account switch fence and failed/Escape
return. Tests must run real existing updateTaskRecord path against full
historical migrations and test-only sidecar: allowed/forbidden transition,
workflow version changed, source/anchor stale task version, membership/revision
race in either bucket, archive/restore concurrent, source and destination
opposite-direction concurrent rank moves, reader/foreign origin/space/account,
filtered/incomplete board, empty destination, status change+notifications/history
exactly once, rollback including task history and rank if forced trigger/ACK
failure, no hidden extra task order disclosed, browser two-column edge line vs
center container, keyboard and Android touch. Physical Windows/Android shell
acceptance remains separate and do not claim native compositor integration.

These are reviewable next cross-container contracts, not implementations or
registered routes. First choose reviewed numbered additive migrations, audit
all structural/task write paths and rehearse representative backup/rollback;
then implement each common domain transaction in isolation and run only its
actual focused test. Final combined normal PR must still pass ordinary full
required CI and real device acceptance before activation.
