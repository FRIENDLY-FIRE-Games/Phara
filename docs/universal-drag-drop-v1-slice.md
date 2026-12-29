# Universal drag: V1 implementation slice

The task workspace view tabs now use `setupUniversalDrag` rather than native HTML drag events. The controller produces one fixed visual clone, keeps the original element in the flow with visibility hidden, emits typed target overlays, optionally scrolls eligible ancestors and opens compatible closed containers, and calls the adapter exactly once after a compatible release. Adapters define source compatibility, target geometry, persistence and server-authoritative commit/denial. Keep ordinary inputs excluded; a tab's select button is deliberately marked as the drag surface while retaining its normal click and keyboard action. Alt+arrow/menu movement and close/undock buttons remain available. No generic Undo is added.

## Current inventory and boundary

- Integrated: task workspace view tabs, including existing dock split/center operations, scoped localStorage persistence and existing `canChange` checks. Native HTML drag for these tabs was removed. Splitter resizing remains its own pointer operation.
- Pending: desktop shell tabs (`clients/desktop/shell.js`); use existing shell layout model, guest view identity, and shell tests. Do not mix with splitter resize.
- Integrated in the second slice: document tree (`web/src/document-tree.ts`) for root/folder/document parent changes with existing typed move API, expectedParent CAS, hover-open, cycle checks, identity and errors. Sibling order is still server-defined; arbitrary reorder needs a separate data/API contract.
- Pending: task Board, task table/hierarchy and timeline (`task-board.ts`, `task-timeline.ts`), keep domain status/parent/order/date operations separate. Timeline date resize is not generic reorder.
- Pending: sidebar layout (`sidebar-layout.ts`), messenger movable elements (`messenger/app.ts`, `voice-shell.ts`); inventory actual reorderable items before integration. Messenger attachment drop, pane resizing, media controls, external file drops are not item moves.
- Pending: Visual Board, using board spatial adapter with authoritative mutation/lease/CAS/ACK and existing editor Undo; separate pan/zoom and resize.
- Pending: native Android surfaces and physical Android/WebView touch verification; synthetic Chromium touch is not a substitute.

## Verification

Run the isolated, synthetic fixture after installing locked dependencies in `web` and `deploy/load`:
`PHARA_LOCAL_SYNTHETIC=1 node deploy/load/universal-drag-task-tabs.mjs` (optional `PHARA_LOAD_BROWSER` executable). It compiles the actual task workspace source and blocks external requests. It exercises mouse threshold, unchanged source/sibling layout, original grip offset, preview, insertion slot and pane highlight, Esc/invalid cancellation, scoped persisted reorder, selection, dock/undock, pre-hold swipe and post-hold touch movement. CI also runs the existing full task docking fixture against its isolated workspace release.

The generic hooks are additionally tested with an isolated second adapter: one global gesture owner, compatible delayed expansion, controlled auto-scroll, asynchronous rejected commit and cleanup. Delayed expansion is not used by the first tabs adapter. Domain permission/server-denial, actual Android and remaining service integrations require their own gates; this slice must not be presented as complete cross-service delivery.


## Second slice: document tree

The existing move endpoint accepts only `node`, `parent` and `expectedParent`. The branch query sorts by kind, lower(title), ID and its pagination cursor encodes that order. There is no user-controlled sibling position, so this adapter highlights valid containers rather than claiming an arbitrary insertion line or implementing local-only reordering. A later ordering contract must persist stable sibling positions atomically, define migration/fallback and cursor compatibility, preserve authorization/visibility, reject conflicts, and cover concurrent writes; no server or database change is part of this slice.

The actual tree component uses the shared controller. A drag snapshots its typed ID, visible parent and scope generation; it preserves the source and other visible rows until the existing move API acknowledges. Known self/descendant/current-parent targets never highlight or send a PUT. The server remains authoritative for hidden ancestry, ACLs, CAS and conflicts. Hovering a compatible closed container opens only that subtree without replacing the source DOM; existing Move dialog remains available for keyboard/touch. A scope switch discards the old gesture and its visual/response state.

Run `PHARA_LOCAL_SYNTHETIC=1 node deploy/load/universal-drag-document-tree.mjs` with the same locked dependencies and browser. The fixture compiles the real document tree and blocks network. Its fake API captures exact typed PUT/CAS payloads and tests preview/source geometry, stable DOM on hover, no requests for invalid destinations, denial, Escape, root and mixed-container moves, reader behavior, touch swipe/hold, and stale in-flight response during scope change. The existing PostgreSQL/Chromium fixture still exercises actual server mixed ancestry, ACL, conflict, private-parent redaction and now real pointer movement (including server path unchanged before release). Full integration and physical Android require their separate gates.