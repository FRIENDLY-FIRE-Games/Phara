# Workspace rail order migration rehearsal (isolated test only)

Migration 054 has no independent order or version. `setNavigationTabs` writes
only `visible_tabs` and old web clients construct that array in fixed DOM
order. Encoding hidden slots in the visible array would break visibility;
encoding a version in recent spaces would corrupt navigation. A numbered
migration and server capability are required, so production UI/API are not
changed by this prototype.

The dedicated CI database executes the exact migration 054 and seeds legacy
rows before applying `deploy/load/workspace-rail-order-fixture.sql`. It rehearses
an additive permutation column and safe-integer positive order version (JS
clients can represent it exactly). Existing accounts receive the former
rendered default, never historical checkbox order. New accounts default the
same. The row-local revision trigger observes canonical visible membership
and order changes even from old application binaries during mixed rollout;
normalization-only writes and recent visits do not change the version. Hidden
slots stay in place. The fixture move locks one account row, checks expected
version, validates distinct visible source/anchor and server-derived task
availability, and returns no-op without incrementing. It never writes another
account or visit history. The supplied `caller_account` is a synthetic fixture
argument, not a proposed external API field; it models the authenticated
principal provided by the server, not real HTTP authorization.

## Required production rollout (not enabled)

1. Review trigger placement, transaction lock behavior, bounded version and
   constraint names as a new numbered migration. Rehearse on old live-schema
   backups and verify exact default backfill, account deletion cascade,
   database rollback and existing readers/writers. Add fields only, allowing
   rollback to an older binary without discarding the new order. Do not remove
   the trigger while an old writer can coexist.
2. Implement account-authenticated same-origin JSON endpoint with strict
   body schema `{expectedVersion,source,anchor:{key,side}}`; derive account
   identity and task availability solely from existing server auth/capability.
   Do not accept client account, role, visibility, feature availability, space,
   or full rank array. Validate before write; use one transaction, roll back
   invalid/conflict requests (including newly materialized default rows), and
   return authoritative visible tabs/order/version. Existing GET gives optional
   additive order/version and existing visibility PUT shape remains compatible.
3. Run real HTTP/PG tests for unauthenticated, foreign-origin, unknown field,
   disabled feature, invalid anchor, same-account CAS race and independent
   accounts. Exercise both existing legacy methods under concurrent moves and
   ensure stale conflicts do not expose another account. The SQL fixture is not
   a substitute for these actual HTTP security tests.
4. New UI enables DnD only after validated order/version capability. Keep
   checkbox changes serialized, refresh on conflicts and missing capability,
   fence stale account responses. Use the existing shared drag core on visible
   navigation buttons only, horizontal insertion marker for a vertical rail,
   stable placeholder/preview, cancel and keyboard equivalent. Never show a
   ranked insertion indicator on a legacy server. Verify browser and actual
   Android device long press, scroll, feature disabled, account switch during
   pending ACK, keyboard nav, reduced motion and responsive rail orientation.
5. Deploy schema before server/client capability, then verify private real
   account acceptance. Rollback disables capability and returns fixed rendering
   while additive data remains untouched. Existing document/task rank remains
   a separate design and release gate.

## Dormant handler and UI candidate

The next candidate contains the actual `internal/auth/navigation_order.go`
read/write handlers and `web/src/workspace-rail-order.ts` DOM adapter. Neither
is registered or mounted in production. The old application on migration 054
therefore continues unchanged. The handlers require the existing authenticated
session, explicit `X-Phara-Account` binding and same-origin wrapper for PUT;
never accept identity or feature availability in JSON. Transaction rollback
protects failed requests, and the update must return the expected version
increment from the migration trigger before commit. Unknown/missing auth,
foreign origin, disabled task, mismatched account, unknown input, stale CAS
and independent account reads are tested. The UI binds each request to the
captured account; invalidation fences old callbacks and removes drag handles
on unavailable capability, with legacy visibility applied by its host.

The hosted browser fixture mounts real handlers on a dedicated loopback Go
test server, with synthetic sessions and a fresh isolated PostgreSQL database.
Only the test server has fixture login/ready/done routes. It verifies actual
shared core behavior, hidden slots, stable preview and original geometry,
invalid/Escape return, delayed authoritative ACK, stale legacy-writer conflict,
account switch during pending write, alt-arrow and CDP touch gestures. Local
browser synthetic transport validates the same DOM gesture without claiming
Go/PG persistence. Physical Android acceptance is still required. No runtime
config flag enables this candidate; production integration and migration are
an explicit later release.
