# Actual old-binary startup and tagged normal-app rank registration rehearsal

This fixed scoped gate `dev-check/rank-startup/**` is isolated synthetic CI
only. No production numbered migration, route registration, runtime flag,
compatibility guard change or deployment. The normal rank registrar and fixture
server live in Go files with the `phara_rank_rehearsal` build tag; ordinary Go
build excludes them. The normal `cmd/phara` schemaVersion stays 67 and existing
`checkSchema` stays exact equality. Synthetic high ledger sentinel **900067** is
intentionally outside the supported range, not a reserved production schema
number. Exact fixture database/loopback origin/flag/table/trigger/ledger guards
must all pass before the tagged registrar mounts routes; rank requests and
readiness fail closed if the sentinel/schema disappears. No production runtime
setting can compile these excluded test-tag files into a normal binary.

## Exact startup/recovery evidence to obtain

- Build historical `e79f7b75c0ab3efd36c6a2ad94a1590da6b518bae6016bdafe67cd3befc6d100`
  from exact Git archive with pinned Go image and actual old locked web assets;
  use the same npm dependencies only if old/current lockfiles exactly match.
  Run actual historical binary `migrate` then `serve` on fresh synthetic schema
  67. Verify real `/readyz`, normal HTML and authenticated legacy navigation,
  title-sorted tree and number-sorted tasks, and absence of rank routes.
- Take logical pre-transition `pg_dump` and actual `pg_restore` into two fresh
  disposable DBs. Apply the three additive test rehearsals + synthetic 900067
  marker transactionally to the additive copy only. Historical real binary
  **serve and migrate must fail closed**, expected 67 mismatch; no listener.
- Run tagged candidate test server on additive copy: actual normal asset mux
  `newHandler`, normal `auth.Service.Register`, existing client release/image/
  attachment/mail/agent registration (no mail/agent provider configured), real
  loopback `serve` and authenticated rank capability/routes. Verify old routes
  absent before tagged mount, ordinary build excludes registrar, Tasks disabled
  excludes Kanban, sentinel removal returns readiness/rank 503, restore marker
  permits real rail reorder and dual-CAS tree/Kanban cross writes, stale CAS and
  reader/origin denial, ordinary legacy shape/order unchanged. Candidate serves
  actual built current app assets; UI rank hosts remain deliberately unmounted.
  This is actual normal mux/server code and ranked HTTP integration, not the
  production `run` entrypoint or an activated app client.
- Historical real binary must still refuse mutated additive copy; independently
  restore/restart historical binary on exact pre-transition schema-67 copy and
  verify actual legacy reads/writes. Original source synthetic DB remains
  unchanged. Do not edit the sentinel to fake old binary compatibility or run
  old release against newer schema. Separate synthetic backup/recovery proof
  with all rank data is in `docs/rank-schema-recovery-gate.md`.

## Concrete production registration review (not applied)

1. Reconcile next unused official migration number with current main and every
   concurrent migration plan. Use reviewed additive SQL, rename fixture-only
   table/function names and remove test-only SQL function; extend actual
   `cmd/phara/migrate.go` embedding and strict expected schema version through
   one reviewed transactional migration. **Do not** change equality guard to
   allow arbitrary future schema or remove version ledger. Old binaries after
   numbered migration reject it; rollback needs exact verified pre-transition
   backup/restart or reviewed forward repair, not removing ledger rows. Preserve
   new rank data for forward recovery; never silently drop it on app rollback.
2. Replace build-tag-only mapping with reviewed normal registration **after**
   actual schema check and successful migration/capability decision. Intended
   routes are authenticated account-bound `GET /api/auth/rank-capabilities`,
   `GET/PUT /api/auth/navigation/tabs-order`, `GET/PUT /api/spaces/{space}/library/tree/order`,
   `PUT /api/spaces/{space}/library/tree/cross-order`, `GET/PUT /api/spaces/{space}/task-board-order`,
   `PUT /api/spaces/{space}/task-board-cross-order`. Existing same-origin PUT,
   editor/library policy, task workflow and version checks stay exactly as
   staged; no test-only sentinel/DB names, no role or user identity in request.
   When rank unavailable, legacy app remains usable and no insertion line is
   offered. Tasks disabled means no Kanban registration/capability.
3. Wire a dedicated fixed-route account-bound rank transport (not generic
   arbitrary endpoint) in the approved app candidate. `web/src/app.ts` already
   binds `session.accountId` in `nativeSessionHeaders`, but generic `api()` uses
   current account dynamically. Capture expected account ID and sessionEpoch
   before async request and pass explicit `nativeSessionHeaders(init,boundId)`;
   verify exact account/epoch before and after each await, handle 401 via normal
   invalidation only for current bound session. Never send a delayed old rank
   command with newly bound cookie/header. Fetch capability only after verified
   session, validate version/booleans, clear on account/epoch change.
4. Workspace rail host: connect `setupWorkspaceRailOrder` to the actual
   `.app-nav` in `workspace-view.ts`/`space-navigation.ts`; integrate
   `startAccount`, `clear`, task feature toggle and current `saveQueue` before
   visibility writes (invalidate/fence then reload after ACK). Preserve saved
   checkbox visibility and old DOM fallback, rank/visible order independent.
   Do not add root/profile/settings actions as draggable module tabs.
5. Documents: `Library` constructor in `web/src/library.ts` calls
   `setupDocumentTree`; pass optional account-scoped `TreeRankTransport` only
   when capability valid. `read` accepts complete non-root branch only, treats
   explicit rank-unavailable vs auth denial separately, aborts on scope change;
   `move/crossMove` use exact existing parent/domain ACK callbacks and refresh.
   No projected-root line, no partial list/incomplete token line, no access
   leak; ordinary center/root moves retain existing API.
6. Kanban: `setupTaskView` in `web/src/tasks.ts` calls `setupTaskBoard`; its
   `render()` supplies current `page.tasks`, workflow and role. Build rank
   snapshot only with active standard board, `page.next==null`, no query,
   completion/unassigned/mine/custom field filters, no archived, exact all card
   IDs/versions/statuses across all active column pages, <=50. Fetch rank pages
   under current epoch/scope. Supply optional `BoardRankTransport` and
   `BoardRankView`, serialize task writes/busy/inline edit and refresh; ACK
   same-column replaces rank page, cross ACK atomically replaces returned
   actual task card and both snapshots, refresh normal task details/fields if
   needed through existing state authority. No new history/status logic in UI.
7. Activation requires actual final normal app client mounting/transport tests,
   numbered migration review and representative verified encrypted backup/restore,
   old/new binary startup test on selected real migration in isolated copy,
   ordinary required full exact PR CI and relevant physical Android/Windows
   acceptance. Morning approval applies to the reviewed batch, not a bypass of
   these gates. No live recovery, user data or production change tonight.
