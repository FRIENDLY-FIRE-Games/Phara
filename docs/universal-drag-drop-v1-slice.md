# Universal drag: V1 implementation slice

The task workspace view tabs now use `setupUniversalDrag` rather than native HTML drag events. The controller produces one fixed visual clone, keeps the original element in the flow with visibility hidden, emits typed target overlays, optionally scrolls eligible ancestors and opens compatible closed containers, and calls the adapter exactly once after a compatible release. Adapters define source compatibility, target geometry, persistence and server-authoritative commit/denial. Keep ordinary inputs excluded; a tab's select button is deliberately marked as the drag surface while retaining its normal click and keyboard action. Alt+arrow/menu movement and close/undock buttons remain available. No generic Undo is added.

## Current inventory and boundary

- Integrated: task workspace view tabs, including existing dock split/center operations, scoped localStorage persistence and existing `canChange` checks. Native HTML drag for these tabs was removed. Splitter resizing remains its own pointer operation.
- Pending: desktop shell tabs (`clients/desktop/shell.js`); use existing shell layout model, guest view identity, and shell tests. Do not mix with splitter resize.
- Pending: document tree (`web/src/document-tree.ts`), server move API, compatible folders and hover-open. Preserve cycle checks, document identity and errors.
- Pending: task Board, task table/hierarchy and timeline (`task-board.ts`, `task-timeline.ts`), keep domain status/parent/order/date operations separate. Timeline date resize is not generic reorder.
- Pending: sidebar layout (`sidebar-layout.ts`), messenger movable elements (`messenger/app.ts`, `voice-shell.ts`); inventory actual reorderable items before integration. Messenger attachment drop, pane resizing, media controls, external file drops are not item moves.
- Pending: Visual Board, using board spatial adapter with authoritative mutation/lease/CAS/ACK and existing editor Undo; separate pan/zoom and resize.
- Pending: native Android surfaces and physical Android/WebView touch verification; synthetic Chromium touch is not a substitute.

## Verification

Run the isolated, synthetic fixture after installing locked dependencies in `web` and `deploy/load`:
`PHARA_LOCAL_SYNTHETIC=1 node deploy/load/universal-drag-task-tabs.mjs` (optional `PHARA_LOAD_BROWSER` executable). It compiles the actual task workspace source and blocks external requests. It exercises mouse threshold, unchanged source/sibling layout, original grip offset, preview, insertion slot and pane highlight, Esc/invalid cancellation, scoped persisted reorder, selection, dock/undock, pre-hold swipe and post-hold touch movement. CI also runs the existing full task docking fixture against its isolated workspace release.

The generic hooks are additionally tested with an isolated second adapter: one global gesture owner, compatible delayed expansion, controlled auto-scroll, asynchronous rejected commit and cleanup. Delayed expansion is not used by the first tabs adapter. Domain permission/server-denial, actual Android and remaining service integrations require their own gates; this slice must not be presented as complete cross-service delivery.
