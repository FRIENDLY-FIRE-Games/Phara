# Board V1 integration boundary (review-only; not launch approval)

Baseline product source `d40b01503d91e2dce264add26862274a6b9741c2613f61952f85ad1ef96de2ba`.
The approved scope remains `docs/visual-board-plan.md`, sections 1–8 and
its A–H acceptance table. The focused prototypes are **not complete V1**.
No production migration number, ordinary route addition, configuration
change, feature enable, or database operation is authorized by this review.

## Existing ordinary startup and registration (exact source)

* `cmd/phara/migrate.go` expects schema 67. `cmd/phara/main.go:run` checks
  that exact schema before starting the application, then parses three
  separately default-OFF (`0`, accepting only `0` or `1`) flags in dependency
  order: `PHARA_VISUAL_BOARD_READ_ENABLED`, `PHARA_VISUAL_BOARD_COMMENTS_ENABLED`,
  `PHARA_VISUAL_BOARD_LIVE_ENABLED`. No flag invokes DDL or lazy provisioning.
* `internal/auth/board_runtime_read.go` admits read only after five named
  required tables, comments/policy only after read and five more tables, and
  live only after both prior capabilities and eight named enabled runtime
  triggers. Live claims a new durable epoch and binds the one router.
* `internal/auth/http.go:Service.Register` registers exactly GET snapshot and
  presentation for read; GET/PUT policy and GET/POST comments for comments;
  POST live for live. Auth session fields appear only for admitted capabilities:
  read/comments/live plus live root-create/label/delete and connector-create/
  mutation/reanchor. No ordinary route for generic structural/presentation
  writes, reference status mutation, templates, version restore, export,
  undo or CLI has been introduced by this branch.
* The current startup checks are **not** a substitute for reviewed schema
  shape/ownership/ACL checks. Named trigger presence and enabled status do not
  certify exact function bodies or ownership; the promoted migration must be
  independently verified against its exact approved catalog and role contract.

The new review-only harness builds the actual ordinary executable from this
source and the complete locked web bundle. It starts `phara serve` against a
fresh disposable Unix-socket PostgreSQL database with no external network,
not an `httptest` draft router. It verifies default startup and exact route
absence/session bits on actual schema67, missing/dependency flags fail before
listener startup, exact **unnumbered** draft overlay with ledger still 67,
flags still OFF despite the schema, staged read/comments capability admission,
disabled runtime trigger refusal without epoch advance, explicitly synthetic
live opt-in, actual authenticated connector receipt, disable/restart routes
absent without epoch decrement, and later owner epoch takeover/exact receipt
replay with unchanged durable operation count. The only runtime credentials,
workspace/account and data are newly generated synthetic fixtures. This is
startup-seam evidence, not HTTPS production/native acceptance; earlier HTTPS
multiuser evidence remains separate.

## Approved A–H backlog reconciliation

Status below distinguishes tested **draft/opt-in scope** from the unregistered
or unfinished ordinary product scope. No stage is marked complete.

| Stage | Implemented / isolated proof | Remaining required acceptance |
|---|---|---|
| A — foundation | Typed graph/ACL/SQL and Canvas index, exact schema67 boundary and isolated recovery fixtures; gated startup/read/policy/live routes. | Final numbered additive migration design and exact catalog/security/ACL review, ordinary empty-board creation/provisioning and product nav/permissions acceptance, production rollback decision; 10k renderer benchmark beyond pure spatial timing. |
| B — core canvas | Nested geometry, pan/zoom/minimap/tree, root native create/move/resize/literal labels and narrow blank-root delete, anchored connector create/style/delete/reanchor and peer reflow. Standalone synthetic grouping/layout/property tools exist. | Actual live nested create/reparent/group/recursive delete, lasso, freehand/pen/eraser, free-point/dangling connector policy, routing/waypoints, richer shape/style UI, keyboard/touch/mobile acceptance and benchmark. |
| C — sync/history | Durable exact receipts, current-head HTTPS polling, lease conflict/expiry/revoke and peer reconciliation; isolated named versions and Yjs text contracts/prototypes. | Actual authenticated 30-client WS/replay/restart/reconnect, full CRDT editing admission/conflict/undo, per-actor audited inverse/redo, bounded history/compaction, named restore/reset with generation and prior checkpoint. Same-ID undo forbidden by current immutable tombstone and no inverse payload; do not silently clone. |
| D — media/integrations | Isolated linked task/document projection and status mutation with scope/ACL; source revoke verified in fixture. | Ordinary product route/command binding; Ctrl+V/drop, normalized media/PDF/file preview/download, shared reserve/inventory/recovery, MIME/polyglot/quotas/concurrent upload, clipboard/deep links/revocation. |
| E — diagrams/templates | Isolated built-in/team templates, graph copy/remap, explicit sharing/capture, room for typed palette and label styles. | Mind map, UML/BPMN/flow symbols, tables/Kanban/timeline containers and ordinary live template/export integration, keyboard/text creation/layout and privacy acceptance. |
| F — collaboration | Isolated anchored comments, facilitator timer/vote/private aggregate reveal, presenter/follow and presence; gated comments/live. | Complete @mentions/watches/resolve integration, inbox/badge, notification coalescing/throttling, nested watches and current ACL, 30-client host/reconnect/privacy, audited CLI/API/MCP commands/typed exports and docs. |
| G — export/native | Isolated native-only SVG and raster PNG/PDF plans/generation, geometry/access tests. | Ordinary export entry and attachment/privacy/media integration; signed packaged Windows full editing UI and Android touch/simple edit/comment actual device acceptance, assets allowlist and legacy client compatibility. |
| H — capacity/security/operations | Isolated encrypted Board recovery/ACL restoration and additive schema rollback boundary; focused real HTTPS/PG create/mutation/reanchor runs 52527359479, 52528970566, 52530350122. | Actual mixed existing-workspace/messenger load and 30 simultaneous authenticated WS + 10k Board dataset; measured memory/FPS/latency, security and full exact integration CI, migration/backup/restore contract for final schema and old binary, accessibility/native and complete V1 review. |

## Later integration/rollback order (review gate, not instructions to execute now)

1. Finish the approved outstanding V1 domain/UI/authorization/limits and test
   each actual ordinary capability. Review exact additive SQL, constraint and
   trigger bodies, role/owner/function ACL, zero unexpected PUBLIC EXECUTE,
   exact version ledger and old-schema behavior. No guessed migration number.
2. Before any activation, approve a quiesced exact encrypted recovery point,
   verify receipt, restore rehearsal, ACL reapplication and old-binary startup
   with a no-write barrier. The prior schema67 binary refuses a later numbered
   schema (isolated evidence #183), so rolling back the image alone is unsafe.
3. Combine reviewed feature code and final migration with flags absent/default
   `0`; run full exact normal integration CI and separately verify ordinary
   read/comment/live route/capability absence, current workspace operations,
   backup inventory and readiness. No Board data admitted merely by migration.
4. Only after owner approval of complete V1 security/capacity/native acceptance,
   approve exact migration rollout and verify current catalog/ACL/epoch; stage
   read, then comments, then live under current policy and scoped account
   acceptance. Keep disabled-space policy fail-closed. Live epoch ownership is
   single active writer; never permit a parallel bypass/legacy mutation route.
5. Revoke/disable policy and stop live admission before rollback; OFF removes
   ordinary routes/capabilities but is not a schema rollback, does not erase
   data or decrement epoch. If old executable cannot start against promoted
   schema, quiesce writes and restore the exact approved prior recovery point
   under the previously rehearsed barrier, verify readiness and data/ACL,
   reopen writes only after explicit release approval. If any gate is missing,
   stop rather than partially restoring or weakening authority.
