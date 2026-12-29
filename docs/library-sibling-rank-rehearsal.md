# Non-root document tree sibling ordering: dormant first slice

This candidate contains an isolated migration rehearsal, actual existing ACL
wrapper/transaction handlers and opt-in document tree controller. It does not
register a numbered migration, route, flag or API capability. Production calls
`setupDocumentTree` without a rank transport and continue using parent moves.

## Scope and privacy

- Same actual non-root parent only: folder and document IDs are distinct typed
  identities. Root has **no sibling rank capability** uniformly, including
  projected visible descendants of private documents. Cross-parent reorder
  remains a parent/container move, not a fake insertion rank. No hierarchy,
  title, link, publication, subtree, access or ACL change in sibling reorder.
- Initial rank read is bounded to a complete branch of at most 250 **visible**
  children. Larger branches use the old title-sorted/paged endpoint. Hidden
  rows never affect the threshold. No partial-page insertion marker is shown.
- Uses `visibleLibraryTree` and existing `withLibraryRole`, `libraryRoute`,
  same-origin PUT, explicit account binding, policy locks and existing tree
  structural advisory lock. Only visible source, anchor and actual parent are
  eligible. Encrypted opaque token is bound to account/space/typed parent,
  editor context and digest of ordered visible identities. Hidden-only changes
  do not invalidate visible tokens. This is visible-state CAS (return to the
  exact same visible order allows the corresponding prior token, by design);
  it is not a raw internal revision counter. Concurrent different visible
  moves conflict. Re-check actual visibility and resulting ordering before
  commit. Existing audit channel records only the moved visible object.
- Rank move reuses the already occupied visible slots, so neither hidden
  siblings nor their relative order nor raw ranks are exposed or modified.
  Deferred uniqueness covers temporary swaps. Rank read returns only the same
  authorized tree node fields and opaque token, not physical rank values.

## Rehearsal and rollout gates

`deploy/load/library-sibling-rank-fixture.sql` is an isolated rehearsal, not a
production migration. It creates a mixed typed placement sidecar with same-space
source and parent FKs, typed key, non-root-only checks and deferred unique
sibling ranks. Backfill uses old kind/title/id for public rows, stable ID when
no publication exists, never private draft titles. Legacy inserts/reparent
append to actual parent; move to root removes the rank placement. Trigger and
existing tree advisory lock serialize structural writes; compaction preserves
all actual sibling order if append space is exhausted. Source deletion cascades;
parent-pointer update and rank are transactional. Before selecting a numbered
migration, audit all import/restore/delete/account deletion/space deletion paths,
lock ordering and full-schema rollback/backfill on copied representative data.
Explicitly review role and publication/draft concurrency, audit visibility,
backfill size, 250 visible-child limit, encrypted token key-rotation behavior
and how old and ranked readers coexist; no production enablement yet.

The hosted fixture builds actual existing migrations 001-007, 013, 014 and 062
plus the document same-space UNIQUE prerequisite from 024 in a dedicated DB;
uses existing auth session, team roles, real legacy move handler, test-only
rank routes and same-origin checks. It exercises typed collisions, foreign
space, reader, hidden source, projected root, hidden-only rank change, CAS
race, legacy parent move, subtree preservation, append/rebalance and actual
shared-core DOM pointer placement, delayed ACK, conflict refresh, keyboard,
CDP touch, reader and legacy fallback. Local Edge runs the same DOM gesture
using synthetic transport; physical Android and large/paged branch behavior in
actual application remain explicit acceptance gates.

The line is exactly 2px at the row edge, never a box over its sibling. Actual
container target stays a region highlight only when performing parent movement.
The production adapter must supply account-bound transport, distinguish missing
capability versus authorization failure, and never render rank before the
validated server response. Keep root ordering and cross-parent insertion rank
as separate future slices; they require further privacy and transaction review.
