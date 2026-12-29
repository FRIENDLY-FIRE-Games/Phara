# Visual board: isolated authorized snapshot read contract

Status: review-only Go service and HTTP handler factory; **not registered**, default OFF, draft SQL still outside workspace migrations. No deployed schema, user data or client route. Foundation parent `453a1ca` (separate canvas prototype). Product plan `docs/visual-board-plan.md` on its own planning branch; integration remains staged.

## Proposed endpoint

`GET /api/spaces/{space}/board/snapshot?limit=200` returns the structural page, not a board mutation. Existing board only: missing/disabled/not permitted all neutral 404. First authorized open (separate future explicit operation) uses `Repository.Open`; GET snapshot never creates a board. Strict canonical positive decimal space ID, exact browser-safe integer max 2^53−1, no body/HEAD/POST, cookie-only same selected server origin (if Origin provided, must match exactly, no duplicate; no CORS). Existing `X-Phara-Account` session binding remains authoritative. No account/role/board scope supplied by caller as authentication. GET no-store/nosniff, no 304, no unbounded page. Only optional `limit` (1..200) or complete continuation `{board,generation,revision,after}` plus limit; duplicate/partial/unknown/malformed query rejected. Raw query <=512 chars. Board UUID canonical; generation positive and revision nonnegative exact JSON safe integer. `revision=0` is valid only in complete continuation.

Example successful first page shape (synthetic identities, not actual data):

```json
{"board":{"id":"10000000-0000-4000-8000-000000000001","spaceId":9,"schema":1,"generation":1,"revision":2},"access":{"canComment":true,"canEdit":false},"objects":[{"id":"10000000-0000-4000-8000-000000000002","boardId":"10000000-0000-4000-8000-000000000001","kind":"reference","revision":1,"geometry":{"x":0,"y":0,"width":100,"height":50,"rotation":0}}],"nextAfter":"10000000-0000-4000-8000-000000000002"}
```

Objects sorted by canonical UUID, nextAfter is last emitted ID only if lookahead exists, empty objects `[]`; page max200 + encoded <=128KiB. No content/CRDT/media/storage path, source target ID/space/type/title/slot, actor, task fields, permission expansion. A `reference` object is an opaque geometric placeholder, no joins to private bindings or source records. Receipts/history separate, not returned here. `ReadSnapshot` only locks/reads current policy and board (shared lock, writer's exclusive lock conflicts), exact generation/revision pinned before reading each continuation; revision drift, invalid/deleted after ID => 409 `board-snapshot-stale` and restart first page. Wrong board or denied scope same neutral404; not found never returns metadata. Explicit continuation is a **position**, not a bearer token or authorization; every request derives account+workspace permission from current authenticated session, and after must exist in that same live board. Public production cursor design may later use opaque signed scope-bound tokens for stable snapshots/compaction; cannot bypass authorization. No stale 304. Body/error metadata never reveals IDs of denied boards; 401 on actual invalid/expired session, 400 malformed request, 500 generic storage/invalid projected page, no raw DB errors.

## Auth / deployment boundary

`internal/auth/board_snapshot.go` is a private factory `(*Service).boardSnapshotHandler(enabled bool)`; zero false gives neutral404 without auth/DB, never called by production router. When eventually explicitly enabled, it uses existing `requireAccount`, secure cookie `cookieToken`, `querySession`, `lockLibraryPolicy`, and `libraryRole`, not a supplied Role/header. Repository scoped authorizer captures this exact request/server-resolved account/space. Within read transaction lock space + ordered teams (existing workspace grant/ownership path), active human account (no service identity), matching unexpired web session row (account before session, same as deactivation/recovery), then re-read querySession including bound account, and membership role under these locks before board policy/geometry. Management-only identity has no content grant. Current management flag follows existing `Admin || MFA && owner` plus actual board role; read response does not expose a reset grant. CLI/service auth remains unimplemented; Authorization header rejected, no fallback to another credential. No user request can choose repository authorizer. If auth/policy changed during preliminary request, transaction revalidates or fails, not old scope. No implicit capability from object or session metadata.

This wiring is not a production-ready auth claim: actual seeded workspace-session/membership/ownership and concurrent revoke/deactivation/logout/expiry/space-team-policy lock tests are required on the real workspace schema before any route registration. Synthetic handler tests inject a read function only in the isolated test mux. Current hosted repository Go integration uses synthetic live-role rows, separate from real account/session DB. Verify lock ordering with ownership transfer, account recovery and team updates in real PostgreSQL, exact no source-side leakage, and review explicit server capability/feature-off startup and upcoming migration numbering. Preserve existing mandatory backup/recovery gate and no new VPS backup until authorized. Do not register in `Service.Register`, config flags, schema migration or auto-deploy main as part of this draft; later approved integration can register exact `GET /api/spaces/{space}/board/snapshot` only after all auth/schema/recovery/CI requirements. Service has no default route registration now.

## Client integration when approved

A future workspace module resolves capability and current authenticated space; explicitly opens one board if missing under existing authorized `Repository.Open` path. Fetch first snapshot, collect pages with exact board/generation/revision and scoped request generation; abort old requests on logout/account/server/space change, 404/401 clear/lock immediately. On 409 discard partial sequence and request new first page. Never merge pages with different revision or display previous unauthorized projection. Assemble all lightweight structural pages (max 10k total, explicit bound and duplicate IDs checked), then build `SceneIndex` and mount Canvas2D component; page may contain child before parent, do not feed a partial orphan graph to strict model. No private reference labels fetched; generic placeholders only until separate live-authorized projection. Keep view/scroll and fit state in current workspace session policy; no unreviewed private persistence. Incremental viewport priority, typed live events, text/media/history, editing operations and production accessibility are later stages. Client cannot write via this read handler.

## Verification

Focused local pure `go test ./internal/auth ./internal/visualboard`, handler `httptest` strict method/query/IDs/size/role injection/no-leak/denial/pinned page tests, and `go vet`; no local DB, browser or user data. Prepared hosted repository fixture now includes absent read/no creation, default-off/role denial, empty authorized page, exact pinned two-page snapshot, unknown/foreign cursor, stale revision, refreshed geometry, permission change and deactivation. Actual hosted PostgreSQL run mandatory; the test's synthetic ACL is not a real production auth integration. Active migrator/SQL draft unchanged, no network/production changes.

## Proposed structural open/create/update (still unregistered)

Two separate cookie-only POST factories `(*Service).boardMutationHandler(enabled, action)` are now a **non-deployed contract**, not a capability or router registration. Future exact routes: `POST /api/spaces/{space}/board/open` body `{}` (1 KiB cap) returns one existing or newly created board; `POST /api/spaces/{space}/board/ops` (512 KiB cap) accepts only basic structural create/update operations. Both return `200` with authoritative board/receipt. Opening is idempotent and only actual current view authorization may lazily create a board; snapshot GET still never creates. Only current edit authorization permits operations. Same selected origin is mandatory (`Origin` one exact configured value; no absent/duplicate/cross-origin CSRF fallback), valid human cookie session, canonical numeric space ID, no query or alternate bearer credential. `application/json` exact media type, optional UTF-8 charset, no unknown/case-aliased/duplicate keys (including escaped duplicates), trailing JSON, non-object roots, invalid UTF-8, nested/outsize input. Authentication precedes bounded body decode. Future public CLI is separate; no service-token board reset or write bypass.

Example synthetic create command:

```json
{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":0,"clientId":"10000000-0000-4000-8000-000000000010","opId":"10000000-0000-4000-8000-000000000011","operations":[{"action":"create","id":"10000000-0000-4000-8000-000000000002","expectedRevision":0,"kind":"frame","parentId":null,"geometry":{"x":0,"y":0,"width":100,"height":50,"rotation":0}}]}
```

All geometry fields required (zero is distinct from missing/null), `parentId` absent/null root or canonical UUID, and positive finite bounded dimensions. Basic kinds frame/group/sticky/text/shape only (geometry, not text content). `create` expectedRevision=0; `update` expectedRevision>0 and resulting version exactly +1. Max200 targets; no duplicate ID, self-parent, arbitrary attrs, link/source binding, text/html, media/connector/stroke, delete/reset/admin operation. The server decodes to immutable typed request and hashes canonical domain payload, excluding no mutation field; client never supplies the digest. Retry identical request/key returns original committed seq/typed targets (`created`/`updated`, ID, resulting revision ordered exactly as input). Changed payload with same key or stale generation/object version => neutral 409 `board-operation-conflict`, resnapshot rather than blind overwrite. Explicit JS-safe integer ceiling before mutation/sequence allocation ensures a valid committed receipt cannot overflow browser exact integers; response validates exact op/generation/targets/versions and seq>base. No optimistic client success before repository commit. Missing/disabled/denied board same neutral404, expired/revoked session401, malformed JSON/semantic graph400, size413, media415, unexpected storage/receipt errors500 generic. No private projection, actor, hash, credentials, raw DB errors in response.

The mutation factory shares the actual `boardRepository`/`lockBoardWorkspaceViewer` request-bound authorization path with read: preliminary cookie lookup, then the same current workspace/space-team locks, active human account lock and matching session lock/revalidation, live role and locked board policy **inside** repository transaction. Board writes take its existing exclusive sequence lock; source operations are not accepted. The typed structural transaction tests already exercise SQL single-board uniqueness, lost ACK/receipt replay, nonempty ordered results/rollback, stale versions/cycle/tombstone, actual source-free read and policy/role/account deny in an isolated synthetic PG fixture. The new isolated HTTP tests check protocol, CSRF, scope, parser and response boundaries with injected dependencies; they do not prove actual production auth. Before any service route enable, run real workspace-schema auth/concurrent session/role/team/space transfer/revocation lock-order tests, authorization-negative API cases, app-level bounded rate/concurrency and lease checks (not implemented in this structural draft), existing migration/recovery inventory and mandatory CI. A deadlock or auth ambiguity must fail closed/no ack; verify recovery/retry with concurrent operations rather than weakening checks. No schema change, no feature flag in active service/CLI, no production route/mutation approval, no new VPS backup.

## Synthetic structural client prototype

`web/src/visual-board/structural-client.ts` is an injected transport-only model, no fetch/route/credential/persistence. It checks every page shape/scope, exact pinned metadata and ordering, total 10k bound, rejects private expanded fields, and indexes only complete validated graphs. Per-instance scope and request epochs, AbortController and revoke clear model/late responses; no cross-scope reuse. The optional Canvas prototype client renders bounded create frame/sticky/shape controls and pointer-captured structural drag preview; selected ancestor moves once and descendants follow local transforms, rotated parent inverse delta checked. Pointer cancel/lost capture/blur/zoom/unmount do not commit. Preview is rebuilt at most per animation frame and is not a measured 10k drag performance claim; incremental reflow is later. Confirmed operation sends named typed request/expected versions through injected transport, optimistically renders until exact ack; definite conflict rolls back and disables writes until refresh, deny/revoke clears scene/DOM/capture, unknown/corrupt acknowledgement rolls back visible guess but permits explicit exact same-key retry, valid receipt with sequence gap requires authoritative refresh. No production UI import, source/text/media/link authority, lease, offline editing or private pending storage. Existing static Canvas fixture remains; extended hosted-only browser fixture uses separate synthetic scope/pages and tests actual create/nested frame drag/cancel/ack/rollback/revoke. Pure tests validate contract; actual browser/production auth/recovery gates unchanged.


### Draft presentation contract (not persisted or accepted by HTTP)

`internal/visualboard/presentation.go` and `web/src/visual-board/presentation.ts`
define a separate typed model for an already-authorized live board graph. A
label row references one live frame/sticky/text/shape and carries only literal
UTF-8 text (500 Unicode scalar values, 2,000 bytes, LF allowed, no other C0/C1
controls) and a fixed palette enum. Canvas text is clipped and rendered with
`fillText`, never HTML, URLs, CSS strings, or source projections. Labels are
optional, at most one per object. A line has its own unique canonical UUID,
fixed color and arrow flag, with exactly one endpoint variant per end: a finite
world point or one of four midpoint sides of a live eligible object on this
board. Connector IDs and structural IDs are disjoint; no connector-to-connector
or private reference anchoring. Same-object anchors and identical free points
are rejected; semantic diagram cycles between distinct shapes are legitimate.
The combined graph/line count is bounded by the existing 10,000 entity budget.
Nested frame rotations are composed before the side midpoint is resolved;
reflow recomputes endpoints from current live geometry. A dangling endpoint
fails validation (later deletion must transactionally detach or remove lines).
The standalone synthetic editor selects a shape or line by precise geometry,
edits literal label and fixed color, and renders lines/arrows. It is not the
structural-client editor, contains no actual API/persistence, and cannot use
source references. Line viewport filtering is a bounded linear scan in this
prototype, not a 10k realtime performance claim. The eventual persistence
schema should normalize label/object and connector endpoint rows under the
same board and generation with same-board FKs, typed endpoint constraints,
transactional reflow/deletion, versioned receipts, authorization and CRDT
text. This stage intentionally neither adds tables nor changes protocol 1;
that contract and its hosted concurrency/schema tests require a later stage.


### Draft transient collaboration authority

`internal/visualboard/collaboration.go` is a pure, single-process coordinator,
not a WebSocket route or durable source of board authority. Exactly one hub
instance per server/board/space/generation accepts at most 30 live participants;
human workspace `View` is required for presence and `Edit` for transforms.
Admission is internal and must be rebuilt from current verified workspace
session, policy and actual authorized connection on every action. The socket
must bind a unique server-created transport nonce and the admitted operation
client UUID; participant numbers and fences are never credentials or globally
valid IDs. Do not send session/connection/client identity or fence tokens in
presence broadcasts. A recipient must be freshly authorized before each
projection; lifecycle revocation/account disable/membership loss/board-policy
change must synchronously disconnect or revoke affected members before future
broadcasts. Reader downgrade releases edit leases. A reset retires the whole
old coordinator (`Close`); restart/reconnect requires a fresh authenticated
connection and fresh transient sequences, not replay of old presence.

Presence is limited to finite cursor and 32 validated live object IDs. A fresh
strictly increasing safe-integer sequence extends the 30s presence TTL; exact
same-sequence retry is idempotent and does not prolong it. Removed objects are
filtered at read. Connection loss and explicit leave release everything; a
periodic `Sweep` expires silent users even without traffic. Future transport
must coalesce/rate-limit cursor updates (e.g. 10–20Hz) and apply bounded
backpressure; do not broadcast an unbounded queue or persist ephemeral state.
The current pure implementation validates the supplied authoritative graph on
each action, not a measured high-frequency 10k server path. Production should
reuse an immutable validated graph by exact board revision under the same
authority instead of rebuilding it per cursor.

Each participant may hold one 5s lease of up to 200 non-overlapping live
structural targets; ancestor/descendant conflicts block frame/group moves
against contained object moves, while independent siblings remain editable.
The authority serializes claims, uses monotonic safe-integer fences, rejects
expired or revoked claims and checks exact target sets. Renew uses a fresh
command sequence and exact fence; duplicate renew cannot extend expiry, failed
acquire retries cannot opportunistically become live, and duplicate release is
idempotent. No board-wide edit lock, no lease for arbitrary source references
or service tokens. The existing document/task ACL remains separate.

**Required durable integration:** current `CheckTransform` is a pure guard,
not sufficient by itself before an asynchronous database transaction. A future
adapter must serialize lease validation/expiry and the first-time structural
write/commit under one authoritative board synchronization boundary; use the
same current board row, generation, membership/session/policy, live object
revisions and exact admitted client/target fence. Revalidate conflicts for both
old and proposed hierarchy on reparent/delete/reset, and prevent all alternate
write paths (including CLI/MCP) from moving a leased object/ancestor/descendant
without the same guard. Either keep one authoritative process with consistent
lock order and bounded commit interval, or use transactional persistent lease
fencing with monotonic authority epochs, never independent process-local hubs
for the same board. Receipt lookup precedes lease validation for an already
committed exact retry, but only after current ACL/generation/digest checks;
first-time writes must satisfy live lease and optimistic version checks. Never
reconstruct a lost lease from a durable receipt. No new API, SQL, live routing,
external requests or production activation at this stage. Synthetic tests
exercise 30 concurrent users on a 10k graph, one winning conflicting lease,
independent siblings, scope/identity mismatch, replay, expiry, revocation and
terminal old-generation shutdown. Actual realtime transport, database commit
races and production capacity remain required separately.


### Combined scoped reconciliation and task-reference gate

`web/src/visual-board/scoped-reconciliation.ts` is an injected, in-memory
client contract and synthetic integration test only. `ScopedBoardSession`
owns exactly one verified HTTPS origin (including port), account and space;
its adapter must obtain current auth independently. Every activation creates
new structural and reference instances even if all server-issued IDs collide.
Synchronous logout, account disable, origin/account/space switch, or board
revocation discards old rendered state and aborts references, snapshot reads
and pending writes. Delayed responses must match the exact current instance,
operation or request and cannot repaint a replacement session.

An accepted structural operation with missing/corrupt acknowledgement keeps
its exact request only in that live instance. The UI blocks full refresh while
an unresolved receipt is available, so refresh cannot silently lose the same
idempotency key. Explicit retry returns the original receipt (current ACL and
digest verified by server), then normal refresh reconciles authoritative state.
Uncertain snapshot-only failure has no retry receipt and can refresh instead.
Revocation destroys the in-memory pending record, with no automatic repost
under a new account/session. This is not a persistent encrypted pending queue.

The `TaskCardGate` requests at most 32 visible task reference projections by
board object ID, board/generation/board revision and object revision, not source
IDs. A future adapter must derive the reference slot and source binding from
server state then enforce `ProjectReference` and live source/task ACL, including
field permissions; board visibility/edit alone is insufficient. Envelope and
literal bounded task-label DTO are strict; unavailable must contain no target.
A source-only denial or invalidation redacts/aborts only that projection and
must not disable legitimate structural board operations. Distinguish a verified
board/session denial, which revokes the whole instance, from source denial;
never conflate generic network failure with permission loss. Conservative
prototype clears task details on any board-state transition and on separate
source-ACL invalidation; refetch only from current authorized ready board. It
never opens source links, renders source HTML, writes task fields, persists
source IDs or projects offline task details from a board cache grant. A future
cache implementation must independently prove live source authorization and
purge/lock on permission loss; see client-cache-plan.md (no grant implied here).

The combined fixture injects accepted-but-lost ACK with an exact idempotent
receipt, source-only access revocation including a stale in-flight task result,
blocked refresh until retry, delayed fresh snapshot and independent board edit.
It also tests origin/account replacement and deactivation with colliding board,
object, account and operation IDs, stale snapshot/task/ACK suppression and
no replay on a fresh instance. Its server side is deliberately synthetic;
actual authenticated transport, server source lookup, transaction/receipt and
cache-encryption/retention acceptance remain separate deployment gates.


### Additive draft presentation persistence

`internal/visualboard/sql/presentation_schema_draft.sql` is a separate,
**unregistered migration candidate** applied only after `schema_draft.sql` in
the disposable hosted repository fixture. No schema-version registration,
production migration, HTTP handler or route. Normalized labels share their
object's optimistic revision; line entities have their own revisions and
reserved UUID tombstones. Typed endpoint columns use same-board composite
foreign keys to live eligible structural objects or bounded finite free world
points, not recursive edges or source bindings. Fixed color and text bounds
are rechecked by the Go domain; no arbitrary JSON/HTML or URL metadata.
Database guards lock the same board row and reject cross-table ID collisions,
invalid live anchors/labels and tombstoning an object that still has live
presentation dependents. Privileged direct SQL is not an authorization API;
normal mutations always enter the repository with workspace/policy and board
locks first. Combined live count/hierarchy/geometry enforced prospectively by
both structural and presentation repository writes.

`Repository.ApplyPresentation` shares the structural board sequence and typed
receipt tables, domain-separated canonical SHA-256 request digest, live ACL,
generation fencing and exact target versions. A label change advances its
object revision, exposing stale structural writes as conflicts. A connector
create/update/delete advances its own revision; moving an anchored object
changes derived geometry, not the connector record. Deleting a structural
entity removes its label and requires **explicit versioned deletion or
reanchoring of every attached live line**, plus any descendants, in the same
or earlier receipts. No silent connector cascade or stale projection.
Line writes precede object tombstones in the transaction, and receipt target
rows/board sequence roll back together on any fault. Exact receipt retry is
checked before current object versions, even after deletion; ACL/generation
and digest still apply. Tombstones reserve IDs in both entity types, and old
line payload remains private draft history, excluded from live reads.

`ReadPresentation` is an internal scoped, board-generation/revision-pinned
repository snapshot, not an HTTP response or source card expansion. The current
prototype reads the bounded whole presentation to validate prospective writes;
a later production path must page/byte-cap output and use an indexed/validated
revision cache before claiming 10k realtime performance. No lease integration,
collaborative text CRDT, user-facing deletion workflow, permanent compaction,
source references or production migration is enabled here.

The existing hosted repository fixture now applies the additive SQL in the
same isolated synthetic PostgreSQL schema and tests real concurrent identical
presentation requests, receipt replay after deletion, independent reader/deny,
shared object version and line ID collision, reflow-preserving anchor movement,
endpoint update, database rejected invalid dependencies, explicit deletion,
forced rollback after line/object/label writes, tombstone reservation and
revoked retry. This fixture must pass in hosted CI before the draft is promoted;
not executed against any local/user/production database in this stage.


### Draft transaction-decision fencing slice

The dedicated `Repository.WithCollaboration`/`ApplyTransform` path connects
one process-local authoritative hub to real PostgreSQL structural persistence.
It is not registered, not a feature switch, and not a complete board mutation
API. The bound repository rejects ordinary Apply, Open, presentation writes,
and other boards/generations; `ApplyTransform` admits only existing same-parent
geometry updates. Unsupported creation/reparent/deletion and label/line edits
remain disabled in this **bound mode**, not silently routed around the lease.
A future runtime must own one bound repository/authority for a board and
prevent use of the unbound draft repository or other mutation paths there.
Multi-process persistence/fencing is not implemented.

The authenticated adapter must lock and revalidate the exact active workspace
session, connection and account using its transaction authorizer. It builds
`TransformAdmission` from the server-verified transport (not JSON account or
session IDs), including current operation client UUID and participant. With
workspace/policy locks and the board row acquired first, the repository loads
the actual current live graph/versions, checks same-parent geometry targets and
acquires the hub mutex only after these locks. The lease guard checks current
human edit, exact joined connection, fence, target set, expiry and row versions.
The internal reservation remains held **until `pgx.BeginFunc` returns after
COMMIT or rollback**, not merely until its callback returns. No hub operation
may acquire DB locks while holding the hub mutex. Whole decision uses bounded
3s context. Lease expiry during an already admitted decision cannot grant a
competing fence before it completes; after timeout/lost DB acknowledgement,
subsequent mutations still lock the board row and exact receipt replay resolves
whether a commit happened. Do not promise network-timeout rollback or synthesize
an ACK. Production requires consistent DB/hub lock ordering on joins, claims,
revokes, resets, all writes and broadcasts, plus an authoritative graph under
that lock order and bounded backpressure.

An existing exact durable receipt is evaluated after live transaction ACL,
board/generation, exact joined participant/client binding and request digest,
but **before** lease/optimistic version checks. Receipt-only replay may use
fence zero (a first-time write cannot). A still authorized fresh connection can
recover the exact receipt without resurrecting its old lease. Revoked connection,
session or workspace edit permission cannot replay. This does not bypass
separate source-task ACL. No real network/WS session adapter is wired yet.

The isolated hosted repository fixture adds a real deferred PostgreSQL COMMIT
trigger waiting on an advisory lock, observes the blocked transaction, advances
synthetic lease time and proves competing claim cannot reassign while commit is
undecided (would fail a callback-only lock). After release it checks actual
accepted result/sequence and newer fence. Another deferred COMMIT failure
must produce no ACK or revision increment and release the mutex for exact retry.
It also tests wrong connection, no fence on first-time write, closed alternate
write paths, expired lease receipt replay, revocation and newly admitted exact
recovery. Tests are synthetic database only, not a production deployment.


### Isolated live HTTP draft transport (polling, not WebSocket)

`internal/visualboard/live_http.go` provides an explicit, single-board,
server/generation-bound POST handler; `internal/auth/board_live.go` is a private
factory that uses the existing real `requireAccount`, exact cookie token hash,
`boardRepository` transaction authorizer and current workspace membership.
Neither factory is registered in `Service.Register`; no public route, feature
enable, migration or secret is introduced. Test mux is the only registration.
Exact configured HTTPS Origin is mandatory (one header), no bearer credentials,
query parameters or client-supplied account/session/role; strict bounded JSON
rejects duplicate/unknown fields and malformed numeric identities. Session
hash is stored only in the bounded server registry, never sent; random logical
connection ID is bound to the exact authenticated account/session/client and
participant. It is not a bearer token. A retry of join reuses that active
connection; leave cancels; 30s presence TTL and authenticated poll expiry sweep
remove abandoned ones. Receipt retry uses the current joined identity, not an
old transient connection.

This is real HTTP request/response semantics with no push queue: at most 30
logical participants, 4 per account, 8 simultaneous requests, one in-flight
request per connection, 50ms per-connection minimum interval, 600/s aggregate
bucket with burst 60, 128KiB request and 64KiB response. Busy/rate-limited
requests get 429 instead of accumulating unbounded work. Presence/heartbeat
uses monotonic sequence and at most 32 selected IDs; duplicate heartbeat does
not prolong the hub or registry TTL. Acquire/renew/release use existing
fences; apply delegates to `ApplyTransform` and returns only a verified receipt.
No long-lived WebSocket, server broadcast, reconnect push, CRDT or media claim.

Before each transient decision, the actual workspace/policy and board row are
locked in the same order as the fenced repository. Every bounded current peer
is rechecked for live session/account/space role independently: revoke removes
peer and lease before the next permitted presence snapshot, read-only downgrade
releases edit lease while retaining View. The caller also receives the existing
transaction-authorized viewer, not a peer snapshot role. Peer reads avoid
locking other account rows out of order. Transport's map lock is never held
across database/hub calls. Failed DB decision disconnects transient identity
where needed; no ack on failure. The single-board polling prototype serializes
transient DB decisions on the board row and revalidates the live graph; do not
claim efficient 30-client realtime performance from this stage. Future
production needs proactive auth/session revoke integration, WebSocket bounded
broadcast/backpressure or measured polling, indexed immutable graph and peer
projection cache with correct invalidation, shared authority across **all**
write paths, actual Auth/DB deployment/recovery gates and load acceptance.

Hosted repository fixture mounts the draft handler on an isolated in-process
HTTP mux with synthetic authenticated session records and actual PostgreSQL
workspace authorization/transactions. It verifies exact origin, two distinct
participants, same-session join replay, connection/identity impersonation,
rate limit, live cursor, conflicting leases, an actual blocked deferred COMMIT
with concurrent duplicate rejected 429, exact lost-response receipt retry
committed once, silent account/session deactivation redacted from another
participant's poll, lease reassignment, reader downgrade/expiry and no old
session rejoin. This is not a real user session, socket, production server or
actual WebSocket test. Existing production session adapter is reused by the
unregistered factory and must separately pass full real auth integration
before promotion.


### Standalone live-canvas draft

`web/src/visual-board/live-client.ts` adapts the exact live HTTP command and
response shapes to the existing `StructuralBoardClient` via an injected
transport. No fetch, actual server URL request, bearer storage, runtime import,
WebSocket or production routing. One immutable scoped instance, fresh join,
sequential bounded command queue (max three including in-flight), 55ms minimum
send spacing, 3s request timeout/abort, coalesced latest cursor/selection every
100ms and heartbeat at most 1s when idle. At most 30 validated participants and
32 selected IDs each; stale callbacks and invalid grant/receipt data fail closed.
Peer-only heartbeat changes do not force canvas redraw. On network failure,
peer overlays and local lease disappear, connection state becomes offline,
editing stops; explicit reconnect may recover the same live-scope exact pending
receipt, never repost under another account. No offline authorization grant or
persistent data. Explicit revoke clears board, pending replay, cursor overlays,
request/timer and capture; dispose is immediate and server expiry is fallback
for unreachable leave/release. Future live adapter maps current auth denial
versus conflict/network, and uses actual HTTPS selected origin and cookie rules.

The existing unregistered Canvas2D prototype accepts optional `live`; ordinary
synthetic behavior remains unchanged. A captured selection drag requests the
ancestor-collapsed exact lease before accepting move/resize preview or commit;
no lease from a late pointer-up/cancel. Resize handle transforms world delta to
the object's local axes (including nested rotation), preserves descendants and
validates geometry; a frame move updates ancestor once. Lease renew/release use
server fences; local 4.5s conservative deadline avoids trusting wall-clock
sync, server still authoritative. Lost accepted ACK is retried using identical
structural operation and fence zero (receipt only), not a new edit/lease. Full
refresh is disabled until the existing receipt is resolved; definite conflict
requires normal refresh. Create controls are hidden for live mode because the
bound HTTP repository deliberately only admits same-parent transforms.

Cursor and outlined peer selections are bounded Canvas overlays, no per-peer
DOM or spatial-index rebuild; culling/10k static canvas behavior remains the
existing implementation and lease target calculation avoids a dummy full
scene rebuild. Drag preview still uses snapshot-sized geometry model; actual
10k realtime drag/30 transport-client performance remains unproven, requiring
incremental index and actual measured transport acceptance later. Numeric peer
IDs are fixture labels; authorized names/avatars and richer controls are later.
The shared `live-fixture.ts` is synthetic only. Pure regression uses two peers,
ancestor contention, cancel before grant, lost accepted ACK exact retry,
resize, nested descendants and revocation. Existing isolated hosted browser
fixture gains actual two-peer overlay pixel, captured lease-gated frame drag,
resize-handle movement, denied contention, exact receipt retry and revoke during
capture. Neither test claims a real authenticated HTTP browser or WebSocket;
actual server-side synthetic HTTP/PG proof is the previous stage. Production
routes, migrations, collaborative text, source task content and cache remain OFF.


### Standalone board navigation and minimap

`web/src/visual-board/navigation.ts` and the existing unregistered Canvas2D
prototype provide an actual nested frame/group/object tree independent of the
current viewport. Expand/collapse one subtree or all, reveal selected object's
ancestors, select and center any reachable tree item (including offscreen),
and retain the nearest visible ancestor as focus after collapse. The tree
flattens the already-validated scene only on hierarchy/expansion change,
retains same-scene expanded IDs, and clears on scope revoke/new empty scene.
A fixed 64-row page (previous/next) keeps DOM bounded even at 10k entities;
roving treeitem tabindex, ARIA level/setsize/posinset/expanded/selected,
Up/Down, Home/End, Left/Right for collapse/child navigation and Enter/Space
for selection use actual state, not labels or DOM as authority. Only the tree
collapses; it does not hide canvas objects or remove them from collaboration.
No persisted preference or fake settings in this draft.

The existing minimap grid becomes an accessible button: click maps the actual
canvas-relative location to overview world coordinates, clamps at supported
world bounds, and centers without changing zoom; arrows pan and Enter centers.
Wheel zoom remains cursor-anchored, +/- controls, 0/fit-all existing, F/fit
selection added, H persistent hand tool and V selection mode coexist with
Space+LMB and middle-button captured pan, Shift selection and Escape clear.
Navigation cancels any in-progress leased transform before changing camera;
no tree/minimap operation moves a board object. Peer redraw does not rebuild
the tree or spatial index. No new runtime import, routes, migration, network,
private task content or production enable. Pure tests cover nested reveal and
collapse, 10k bounded page and focus navigation, scope clear and minimap
coordinate mapping/selection bounds. Hosted synthetic browser fixture exercises
actual tree roles/keyboard/collapse/expand/page, centering/fit, minimap click
and keyboard, persistent hand capture alongside existing 10k culling, wheel
anchor and live lease/resize/revoke; not run on the user PC.


### Draft collaborative plain object text (Yjs)

Reuse the project's already pinned `yjs@13.6.31`, not the document editor's
Tiptap rich content or localStorage recovery. `collaborative-text.ts` has one
Y.Text root `label` per exact HTTPS origin/space/board/generation/object and
sticky/text/frame kind; account and logical connection are separately bound.
The injected in-memory `DraftTextAuthority` requires current view/edit callback
on **every** open/read/submit, admits at most 30 live peers and 128 reserved
CRDT client IDs per generation, and binds newly submitted structs to the exact
admitted Yjs client ID. No arbitrary shared root, map, embed, formatting,
nested type, task link or source projection. Plain UTF-8/Unicode content bounds
match existing label contract (500 scalar values, 2KiB, LF only); typed local
splices cannot split surrogate pairs. Validate decoded update shape, IDs,
struct/delete ranges, unresolved dependencies, final single Y.Text/attributes
and aggregate limits on a disposable candidate **before** accepting it. Per
update 16KiB, canonical snapshot 64KiB, aggregate 16,384 history units, pending
32 entries/64KiB, safe-integer sequence/revision, 32-item per-instance undo
budget (clears when exhausted). Current canonical authority uses Yjs GC so
removed text is not retained in new peers' live projection; local authorized
undo history remains transient. No claim a public hostile binary decoder is
hardened: production must review pinned decoder internals, CPU/memory limits,
strict envelope/canonical encoding, retention/compaction and parser isolation.

Each replica uses Yjs UndoManager tracking only its own local transaction
origin (including its undo/redo), not remote merges or another tab's edits.
Users may delete shared text through ordinary current edit rights; undo only
reverses this editor's own operations, never a peer's independent insertion.
Exact sequence+identical update retry is idempotent on the synthetic authority;
reconnect within the same still-authorized instance reads the acknowledged
sequence and resends only unaccepted queued updates. A lost accepted response
may be recovered from current same-client state without duplicate commit.
Transient network failure disables editing and retains bounded pending memory,
revocation/identity change aborts and destroys replica/undo/pending state;
reader downgrade clears undo. Over-quota/malformed/concurrent overflow fails
closed into explicit conflict and requires a fresh authorized replica, not
silent merge or unbounded offline edits. Polling is bounded (300ms, one active
sync, up to four pending updates per pass and 3s per request); epoch/abort
reject delayed old-scope responses, no durable cache grant or cross-session
pending replay. Server scope/identity callbacks in this fixture are synthetic,
not authentication; actual transport must derive them from current board and
object ACL before any byte acceptance/publication.

`collaborative-text-editor.ts` is an actual textarea-only selected-object editor
with literal labels, bounded input diff, local undo/redo buttons and keyboard,
relative caret anchoring, composition interruption on remote edit, current
connection/pending state and title-free reconnect. The optional unregistered
Canvas2D `text` instance is explicitly checked against the scene board/object
kind and, when available, structural client origin/account/space/generation.
It updates only the authorized selected label and never invokes shape/layout
operations or asks for transform leases; revoke/conflict clears label pixels
and the textarea immediately. Two peers use genuine CRDT operations through
injected authority, not simulated last-write-wins. Real held two-peer browser
fixture tests actual textarea entries, own undo, literal hostile markup and
revocation; 30 simultaneous synthetic replicas converge in pure tests. Actual
server persistence, board history/version integration, production transport,
transactional text ACL and measured load remain separate prerequisites. No
schema draft or migration is needed for this isolated in-memory stage; no SQL,
production routes, external network/secret, new dependency or activation.


### Standalone tool palette and supported object operations

`tool-client.ts` stitches the already tested structural and separate
presentation repository contracts via injected transport, not real HTTP or
pretend new persistence. A compact left toolbar offers Select/Hand, sticky,
text, rectangle and frame placement on pointer world position, selected
frame/group as creation parent, connector first/second live object anchor
(midpoint side chosen in its rotated local axes; dashed preview while choosing),
group selected siblings, duplicate and delete. Rectangle geometry is the only
shape representation; width/height/rotation and the fixed presentation color
are actual versioned operations. No circle/diamond/other variants are
advertised or stored until a separately reviewed metadata schema. Text
properties use existing plain label/color records; active collaborative text
object is protected against conflicting label/color/delete/duplicate operations
in this prototype. Grouping creates an actual zero-rotation parent and reparent
updates children in the same structural request, preserving world pose. Shift
selection and Ctrl/Meta+G/D, Delete on focused canvas are scoped keyboard
operations; no arbitrary nested task/media/reference content or source copying.

Duplicate intentionally supports plain leaf geometry or empty supported
container only, using fresh ID and local offset; label/linked line/child
content is refused with a clear message rather than silently copied or lost.
Delete a connector explicitly via its own expected revision/tombstone; a leaf
object with attached live lines or children is refused until they have been
explicitly removed. A leaf deletion uses actual `ObjectEntity Deleted` and
existing label cleanup. No silent connector cascade. Color uses existing
`LabelEntity Updated` or `LineEntity Updated`, preserving the existing label,
line endpoints and exact current version. Arbitrary frame reparent, full rich
subtree duplicate, shape variants, text integration with durable label revision
and mass delete are future explicit contracts, not fake controls.

Tool adapter pins the presentation to current structural board/gen/revision,
validates it through PresentationScene; separate presentation mutations use
canonical operation ID/current expected versions and typed acknowledgement,
then reconcile the authoritative structural+presentation snapshot. Lost ACK
keeps the exact request and blocks refresh/new edit until retry; scope revoke
cancels it. Existing structural retry path unchanged. Tool palette and geometry
creation are unavailable in live-bound transform-only mode (no lease bypass).
The UI uses bounded existing viewport culling plus presentation line culling,
not per-object DOM, and existing nested text editor remains separately scoped.
Fixture `tool-fixture.ts` is synthetic operation-shape server only; SQL
repository acceptance was earlier, no live persistence/HTTP route changed.
Pure regression exercises actual supported requests with shared revisions,
parent/pose preservation, endpoint anchor, linked delete refusal/explicit
cleanup, geometry duplicate, and one commit across accepted-lost ACK retry.
Hosted browser fixture adds actual pointer tool creation, grouping, properties,
connector selection/delete and duplicate; no PC browser or production testing.


### Draft: per-client geometry undo/redo

Standalone structural prototype supports Undo/Redo (Ctrl/Meta+Z, Ctrl/Meta+Shift+Z or Ctrl/Meta+Y on focused canvas) for acknowledged, same-parent geometry updates only, including atomic multi-object movement and resize. Each inverse is a normal new operation with current per-target expected revision, fresh operation ID and exact receipt validation; it never rolls a revision backward. History moves only after verified ACK; an uncertain result retains the same immutable inverse request for explicit retry. The history is capped at 32 entries, memory-only per scoped client, and cleared on refresh, conflict, unseen sequence gap, unsupported structural change, or revoke. A new accepted edit clears redo. No history is reconstructed from peers or snapshots. A stale target causes atomic server rejection; unrelated peer edits remain intact, and an intervening sequence gap disables further history until refresh. Parent changes and creation are explicit barriers, not pretend reversible operations. No production API/DB changes or named revision restore. Bound live transforms and mixed presentation toolkit do not expose these controls yet: actual future integration must acquire the same transform leases, reconcile pinned presentation and handle non-geometry operation inverses/tombstones rather than bypass existing gates. Existing scoped Y.Text own-origin undo remains independent.


### Draft: scoped native SVG export

The standalone presentation/tool prototype exports an SVG of the current committed, matching board generation/revision and native shapes, labels, frame/group hierarchy and connectors. Explicit whole-board and selected-frame controls are available only in the ready editable synthetic scope (no optimistic/stale/revoked snapshots or independent unpersisted CRDT text). Frame exports include descendants and only connectors with both anchors retained; whole-board excludes unsupported reference/media/custom containers and their descendants, and every connector anchored to excluded objects. No source IDs, external links, remote fetches, screenshots of overlays, arbitrary markup/HTML, attributes or task data. Literal text XML-escaped, fixed colors/geometry and generated local clip IDs only. SVG capped 16 MiB, displayed raster dimensions capped 4096 while vector viewBox remains available. Blob download occurs on explicit click, no server storage. A real production export must acquire a freshly authorized pinned snapshot and enforce the intended viewer/export permission and source ACL, including private refs, before allowing a download; this fixture does not establish that gate. PNG/PDF, media exports and full named versions remain separate work. Hosted synthetic browser verifies actual download and parse; local pure fixture verifies scope, invalidation, escaping, boundaries and excluded content.


### Draft: independent persistent comment threads

`internal/visualboard/sql/comment_schema_draft.sql` is an additive **test-only** schema, embedded exclusively by the disposable Go fixture, not registered as a workspace migration. `Repository.ApplyComment` and `ReadComments` are private draft integration boundaries; existing workspace account/membership/policy locks and current board generation apply on every write/read/replay. Only active human board viewers read, `canComment` permits writing without `Edit`; resolve/reopen requires thread creator or current edit permission (and comment access). No service/admin bypass. Create with either live board-native object anchor or finite world point; same-board object FK, no media/reference authorization or source resolution. Object tombstone redacts the anchor ID from future list projections, preserves thread text without resurrecting objects. Replies require exact thread revision and open thread; resolve/reopen increments revision. Literal UTF-8 bounded 2 KiB body only, no HTML execution, external fetch or attachment. No fabricated @mention resolution or notifications; those need current authorized person projection and actual workspace notification adapter. Creator/author IDs are stable account IDs only; names/avatars require that same separate resolver before any UI/HTTP contract.

Comments use a separate monotonic generation-scoped sequence (not the Edit-only structural sequence), with actor+operation ID/canonical digest receipt under the same exclusive board transaction. Existing exact receipts precede stale revision checks but current access and resolve authority are still necessary. No accepted response until transaction commits. Scope and generation never come from the request as authority. Paged UUID-ordered thread list and sequence-ordered per-thread messages, max 50 per page; pinned comment sequence detects intervening changes, every page reauthorizes. Per-generation bounds 1,000 threads, 10,000 messages, 100 messages/thread, 20,000 commands; writes fail closed at cap, no destructive history pruning. Request context capped 3 seconds. Production must design retention across generations, abuse quotas and safe permission-aware notification delivery before use. Current draft does not register routes, expose a fake comment UI or publish events. Actual disposable PostgreSQL fixture covers reader-without-edit creation, concurrent exact retry, no foreign access, literal paginated reply, creator/editor resolve permissions, stale cursors, real structural tombstone redaction, deactivation/policy revoke, forced DB rollback and unchanged structural revision for comment-only writes. Existing geometry/lease/receipt tests remain unchanged.


### Draft: comment HTTP boundary for the next standalone client

`boardCommentsHandler(false)` is a factory only; no route is registered. The intended same-origin test-only mount is `/api/spaces/{space}/board/comments`, GET for read and POST for mutation. Both use the existing cookie session admission and revalidate current human workspace membership, role, policy, selected space and generation inside repository transaction. GET accepts only `boardId`, `generation`, optional `commentSeq`, `threadId`, `after` (thread-list UUID cursor), `afterSeq` (message cursor), `limit` (1–50); continuations require positive pinned comment sequence. Response `{boardId,generation,threadId?,seq,canComment,threads,messages,more}` has exactly one non-null collection, including empty arrays; thread `{id,creatorId,anchor?,anchorUnavailable,revision,resolved,canResolve}` and message `{seq,actorId,body,createdAt}`. CanResolve is evaluated from current comment+creator/edit authority, not inferred from a stale UI. Raw JSON response bounded 512 KiB (including escaping). POST strict body ≤16 KiB `{boardId,generation,opId,threadId,action,expectedRevision,anchor?,body?}`, action create/reply/resolve/reopen; create anchor `{objectId}` or `{point:{x,y}}` only. Ack `{boardId,generation,opId,seq,threadId,revision,action}`. Required exact fields, case aliases/duplicate keys rejected with the same bounded token parser and separate whitelist, no widening existing structural endpoint. Missing/foreign/disabled scope neutral 404, revoked session 401, stale generation/revision/cursor 409, malformed input 400/413/415, unknown error generic 500. Unsafe request requires exactly matching Origin; GET denies foreign/duplicate Origin and request body, both deny bearer headers and return `Cache-Control: no-store`. Response validated against request before serialization. No account IDs or permission claims accepted from client. Contract tests exercise literal JSON round trip and error/redaction, with actual repository auth factory but synthetic injected dependencies; no claim that a real production HTTP route or browser UI has shipped. The next client can now use this exact contract rather than invent a wire shape; it must purge stale scope and revalidate current account and board generation before rendering or replay.


### Draft: injected comment client and canvas panel

`CommentClient` consumes the exact f233 lower-camel wire via a synthetic injectable transport, with immutable selected HTTPS origin/account/space/board/generation; no real fetch/router registration. Strict typed scope/sequence/anchor/message/receipt validation, max 50 page (fixture uses 1), bounded accumulated 1,000 threads/100 messages, current `canComment` independent from geometry Edit, and server-derived thread `canResolve`. Every continuation pins the comment sequence; conflict or permission mismatch clears projection; unknown mutation result blocks refresh/new writes and retains the exact operation key in memory for explicit retry. A confirmed receipt reloads the authorized list and selects thread when within the loaded page. Scope revoke aborts in-flight transport, clears old body/anchors/pending state and ignores late completions. No durable offline comment cache and no fake mention/name resolution. The standalone canvas accepts comments only with a matching admitted structural client (not mixed live/tools/text modes yet), and revoke/board generation change clears the panel; structural refresh conservatively revokes that comment client instance. Explicit Comments button opens the panel, Place comment picks actual native object under pointer or empty world point, and body/reply/resolve/reopen/paging use the real draft command shapes. DOM content is `textContent`/textarea only, author displayed as stable account ID pending real authorized identity resolver. A root-local fixture intentionally denies structural Edit while allowing comments, and hosted browser script exercises real pointer anchors, literal text, reply pagination, resolve/reopen and revoke clears DOM. Production transport/current session, live notification, source ACL and recovery gate remain required; no routes/migrations enabled.


### Draft: named native-geometry historical captures (read-only)

`internal/visualboard/sql/version_schema_draft.sql` is an unregistered additive test-only schema. `SaveNamedVersion` requires a current active human with workspace board View and Edit; `ListNamedVersions` and `ReadNamedVersion` require current human View even for historical generations, never a stale grant stored at capture. No service/management bypass. Save pins exact current board/generation/structural revision and immutable caller version UUID/name; same actor and exact request returns the accepted metadata before stale revision checks, different payload/actor conflicts, and revoked Edit denies replay. Exclusive existing workspace/policy/board lock serializes quota and capture, while all data is read from the same transaction. The capture itself does not advance structural sequence. Read history takes current generation admission separately from historical generation; old generation is not an authorization capability. Names are literal 120 Unicode scalars/480 bytes, no line breaks. Limits 10 captures per board across generations, 2 MiB per capture; no prune/delete path; SQL immutable UPDATE/DELETE guard and typed payload SHA-256 integrity and validation on read (not a cryptographic signature against database owners). Capture refuses a payload exceeding the bound rather than truncating it.

This is explicitly **native geometry only**, not a full board backup or restorable file. Supported frame/group/sticky/text/shape structure, literal label styles and native lines are copied; private reference slots/source table are never serialized/queried, unsupported reference/media/custom containers and their descendants excluded, lines touching excluded anchors excluded. No comments, history, actor/session data, pending CRDT edits, task/document fields, media URLs/attachments or notifications. `omittedGeometry` marks partial geometry; names/list expose no source IDs. Cached permissions or retained payload do not confer access. Actual fixture creates two concurrent exact captures (one accepted row), verifies reader browse but not create, scope denial/revoke, immutable old snapshot after edit, quota, SQL immutable UPDATE and DELETE, history lookup only with current generation, unchanged structural sequence, and prior Board contracts.

**Restore is deliberately not implemented.** Existing objects use `(board_id,id)` independent of generation and immutable tombstones; copying an old graph over current rows would resurrect identities or silently remove inaccessible references, break live leases, comment anchors and pending receipts. A future complete restore operation needs current View+Edit plus the existing space-admin Reset authority and explicit version + current-generation/revision confirmation (until ordinary non-destructive restore semantics are separately designed), never service token bypass. Under exclusive workspace/board+single live-authority commit fence, first prove reviewed full snapshot completeness and current source/attachment ACL; refuse any unsupported/omitted content instead of silently dropping it. Preserve an immutable authenticated pre-restore record and old generation; allocate a new generation and fresh native object/line IDs with deterministic validated mapping of parent/anchor relations, no reuse of tombstones, no copy of private sources without current source permission, preserve old comments/history as old generation, keep structural sequence monotonic with special typed restore receipt/audit, invalidate old connections/leases/pending edits only after durable commit, exact receipt retry under current authorized scope. Validate clone graph, quotas, storage limits and all atomic rollback/replay cases in synthetic PG before activation. Captures here intentionally cannot satisfy that full restore gate, including apparently complete native geometry that omits comments or collaborative state. No production routes, migration registration or new VPS backup module.


### Draft: read-only named-version transport and standalone browse

Factory `boardVersionsHandler(false)`, never registered, intended GET-only same-origin mount `/api/spaces/{space}/board/versions?boardId=<id>&generation=<current>&versionId=<optional historical id>`. No save/restore/delete endpoint. Current cookie/session and workspace View are reauthorized transactionally for each list/preview; generation pins current admission, not historical authorization. Strict query with no arbitrary fields/duplicates/body/bearer, foreign Origin denied, `Cache-Control: no-store`; disabled/missing/forbidden neutral 404, stale generation 409, expired session 401. List `{boardId,generation,kind:"native-geometry",versions:[...]}` bounded 10 stable metadata entries. Detail `{boardId,generation,kind:"native-geometry",version:{meta,snapshot}}` validates exact board/space/version, historic generation not newer than admission, native-only snapshot, omittedGeometry and matching stored revisions; maximum 2 MiB plus 4 KiB metadata. Invalid response fails closed rather than exposing partial data. No production config, migration, network, export or backup.

`VersionBrowser` consumes this exact wire via an injected synthetic transport with immutable HTTPS origin/account/space/current board generation, checks detail metadata against admitted list, validates bounded sorted native objects, labels and connectors, rejects extra/private source fields and unknown types, aborts superseded reads and purges metadata/preview on error/revocation. `mountVersionBrowser` renders names literally and injects a standalone read-only Canvas preview with native styles/lines; no writable structural client, no restore/save button, no private task/media/actor projection. Historical geometry omissions explicitly shown; current generation and historical revision are distinct. Future production mount must bind the active account/tab lifecycle and current authorization, promptly invoke revoke on session/board invalidation, and supply actual transport. Synthetic browser fixture opens the historical named capture, renders two native objects, verifies hostile name/label remain literal, no edit/restore controls, and revoke destroys preview. No claim of full recovery/version restore.


### Hosted real boundary fixture: browser → HTTPS → PostgreSQL comments

The existing pure client and in-process repository fixtures remain mandatory. A second hosted-only step runs `internal/visualboard/sql/run-hosted-browser.sh`: exact disposable PostgreSQL 17.12 container with network `none`, no published ports and `listen_addresses=''`; only a private owned Unix-domain socket mount connects the statically compiled Go test. It verifies database identity, no existing workspace tables, unique fixture schema, exact container name/label, and bounded cleanup. No production migration/route registration or real data/credentials. `TestBoardBrowserHostedDraft` creates minimal synthetic actor/membership/session tables and actual draft schemas, seeds one native object through repository, mounts the real *unregistered* `boardSnapshotHTTP` and `boardCommentsHTTP` handlers on ephemeral loopback HTTPS. Test-only cookie admission verifies DB session/identity and rechecks under repository transaction; reader can comment but not Edit, editor independently reads, foreign member gets neutral denial. This proves core HTTP/repository wiring, not production Service login/session/database or real permission migration.

The hosted browser uses its own synthetic Secure HttpOnly cookies and exact loopback origin (ephemeral fixture TLS trusted only in disposable context). Static fixture assets are intercepted; actual board snapshot/comments/revoke HTTP requests continue to the real listener, all other browser destinations blocked. No user/account override supplied by browser. Actual `CommentClient`/Canvas placement creates object-anchored literal text; after real accepted HTTP response the fixture discards the first ACK, retries identical operation, replies, pages actual messages, resolves/reopens, verifies editor sees persisted data and foreign scope cannot, then revokes the exact reader session and verifies DOM/body/board state cleared. Go checks persisted command/message counts and unchanged geometry revision after actual network/browser operations. The isolated test has explicit hosted guards and is skipped by local normal Go runs, no PC browser/DB launch. Local source compilation/vet, browser bundle, shell/YAML syntax and diff check are not evidence of actual hosted execution; mandatory fresh hosted step must pass before any implementation advance.


### Hosted real boundary fixture: structural editor and independent reader

The same isolated HTTPS/PG test additionally mounts the existing unregistered structural `boardMutationHTTP` apply handler, no production route. An independent synthetic editor cookie opens a real Canvas from persisted snapshot, creates a frame and deliberately loses its first accepted response; exact receipt retry yields one frame. It selects the exposed frame edge, creates its nested sticky, then actual pointer drag moves the frame and child world positions while child local geometry/revision stays unchanged. Reader independently fetches the real updated snapshot without Edit, and submitting the exact already accepted editor request under the reader cookie receives neutral 404 (no receipt/write bypass). Existing reader comments, independent editor/foreign reads, revoke/purge and network-none Unix socket isolation remain intact. Browser uses actual HTTPS requests, Go asserts final SQL structural receipts=4 including initial seed, objects=3, structural revision=4, frame local position (-30,-45) revision2, child local position (40,30) revision1, previous comment commands/messages exact and reader session removed. No native docking or unrelated runtime changes. Local compile/static tests only; actual fresh hosted fixture is required.


### Draft: current CRDT text authority fence; durable byte sync deliberately blocked

The existing pinned Go dependency `github.com/antst/go-yjs v0.1.1` is wire-compatible but its raw `decodeUpdate`, `Doc.share`, `Doc.store` and pending dependency internals are private. Existing document collaboration applies updates and projects visible rich content; that is not sufficient to enforce the Board one-root/one-type/current-client/causal-dependency invariants. `TestDraftGoYjsProjectionIsNotValidation` uses small actual pinned Yjs 13.6.31-generated V1 fixtures: (1) foreign root `other` accepted by Go ApplyUpdate while `label` remains empty; (2) a missing-predecessor insert accepted and invisible, state encoder retains pending bytes, later causal predecessor materializes `ab`. Merely checking visible plain text, output size or successful decoder return therefore does not validate accepted state. No reflection/unsafe access, hand-written partial parser, blind byte storage, new dependency or production process is introduced. Existing synthetic JS validator remains test-only; there is no real durable Yjs update/receipt endpoint.

`Repository.ReadTextObjectAdmission` is metadata-only, requires active human current View under the existing workspace/session authorizer and same board generation, checks a live native sticky/text/frame ID and exact kind, returns current object revision and current `CanEdit` only. No raw text, label/source data, authorization token, connection or write receipt. Internal `lockTextObject` is a future durable decision boundary: when invoked in the actual mutation transaction, it requires current human Edit and exact object revision, locks workspace/policy then board and object, and can never be reused as a cached grant. Actual hosted/local synthetic PG test verifies reader view vs edit denial, foreign/missing/tombstone/kind/generation denial, policy and account revocation, actual `pg_blocking_pids` observation of competing structural update held behind the decision lock, then stale expected revision rejected after structural commit. Existing comment/version/geometry/lease contracts unchanged. No schema change for this stage. No production route.

Future durable implementation requires a reviewed bounded validator that can inspect every decoded structure/root/parentSub/content type, admitted client ID and clock/range, delete-set ranges and unresolved dependency store, plus canonical resulting single `Y.Text("label")` visible length/bytes, total history, client/connection and persisted state caps. Either expose/test those invariants in the existing Go codec via reviewed dependency evolution or run the existing pinned JS codec in a tightly bounded trusted validator (no arbitrary process/remote URL or credentials, no caller-controlled validator result). Validate candidate from a pinned durable state outside DB locks, then acquire the current text-object transaction fence and compare authoritative state revision/hash exactly; only persist validated canonical state, typed actor+operation digest receipt and monotonic text revision atomically. Retry exact accepted receipt only under current ACL/generation; reconcile competing geometry/label/presentation and revoke/tombstone/restore before any writes. Fuzz malformed/oversized/non-plain/deferred/foreign-client structures, independent 2/30 participant tests across actual DB commits and reconnect, and enforce memory/CPU/time/storage/retention. Until that validator and lifecycle pass real review, raw bytes remain prohibited and no durable text sync claim is made.


### Draft: same-space live task card and published document link projection

`Repository.ReadLinkedReference` accepts only the currently admitted board ID/generation/board revision and live reference object ID/revision, never a caller-provided task/document target or binding slot. Under current human workspace/session policy and board lock, it reads the existing private same-board binding row by its server-owned slot. Missing, inaccessible, mismatched, deleted or unsupported source is the identical `{available:false}` board-object projection without target ID/title/type/slot; stale board/generation/object revision is conflict, board-denied caller never touches target lookup. Cross-space bindings deliberately remain locked even when policy allows them, until target workspace independent authorization and canonical multi-space lock ordering are separately reviewed. No source binding mutation or route is registered; synthetic SQL seed only.

Private `Service.readBoardLinkedReference` uses the real `boardRepository` cookie/workspace authorization factory, and `boardReferenceSource` independently re-reads current `libraryRole` for the *same* source space inside that transaction. Narrow existing task visibility projection reads only stable task ID/space, title, display number, status, version, archived/completed (no description, custom/private fields, assignee/email, attachment, history or arbitrary source fields). Current source task edit capability is true only for active human board edit + source editor + nonarchived task; it is **not** a board write capability or an inline mutation endpoint. Document projection joins exact current published version only, no own/other draft title/body, collaborative pending content, attachments or retained history; link target stable document ID/space and published title/version, no document edit capability. Target rows locked for same-transaction current read. No target data copied into board snapshots, receipts, version history, comments, SVG exports, templates or cache; every resolution freshly reauthorizes. Bounded literal title/number/status, neutral unavailable on malformed projection, no external fetch. The actual hosted/approved local synthetic PostgreSQL fixture uses the same source adapter SQL shape and separate fixture board/source roles, demonstrates title/status and publication version updates without board revision changes, current source role loss, reader/editor/archived capability, cross-space no lookup, wrong source-space ID, own/unpublished draft, deleted/missing binding and target, deactivation/foreign board denial, stable object/gen revision fencing and no private source/slot leakage. Existing source production tables/migrations are untouched. Actual task field edit, creation/binding UI, document deep-link routing, cross-space admission, and proof against a real workspace test schema remain separate stages.


### Draft: selected linked card Canvas through actual HTTPS/PG fixture

`boardReferenceHandler(false)` remains unregistered; intended test-only GET `/api/spaces/{space}/board/reference?boardId=&generation=&boardRevision=&objectId=&objectRevision=` accepts only exact current board/object pins. No source/slot/account parameters, duplicate or arbitrary query, bearer, unsafe method or request body; same-origin and current cookie/workspace authorizer, no-store, bounded 8 KiB validated projection, neutral 404 for board denial, 401 session expiry, 409 stale. An inaccessible source within an admitted object is normal available=false response without private target metadata. No create/bind/write or production endpoint.

`LinkedReferenceGate` is bound to the exact admitted standalone structural board instance and resolves only explicitly selected native reference object. No speculation, source-ID requests, persistent or cross-scope cache. Before selection change, manual refresh or structural reconciliation, old target/title/DOM/canvas pixels are cleared; late response rejected by request identity, exact board revision/object revision and abort fence. Foreign-space/malformed response fails closed; 401/404 revokes board, stale conflict requires structural refresh; unavailable shows generic label. Canvas uses literal selected task title or published document caption, accessible read-only panel with task display number/status/archive/version or published document version. No target ID rendered, no action links or inline write controls. Current source edit capability is diagnostic only, never grants mutation UI. Host runtime must still wire immediate source/member invalidation and current session lifecycle; this draft refresh explicitly rechecks source authorization.

The existing isolated hosted reference PG fixture now also serves actual unregistered HTTPS snapshot and linked-reference handlers to a disposable browser with synthetic DB-backed cookie. Six actual bound objects include same-space task/published doc, own unpublished draft, foreign/cross-space and missing targets. Initial Canvas resolves none; actual pointer selections read only that object, show task and published title, reject unpublished/foreign. Fixed test-only source control updates title/status/version; explicit refresh clears old result and reads the new actual row; exact current source role removal produces generic unavailable while board remains readable; exact synthetic session removal then revokes board and clears all native/linked UI. Browser actual loopback fetch only, no source metadata in URL, external network blocked; SQL fixture verifies source/session changed exactly. No PC browser/DB launched for this step, local package tests and fixture bundle compile only; actual hosted execution is mandatory.


### Draft: canonical same-space task status CAS

The existing task UI and CLI use `Service.updateTaskRecord`; the Board adapter invokes that same transactional mutation, not its own task UPDATE. `UpdateLinkedTaskStatus` reuses the exact board/reference admission fence with current human View+Edit, exact board/generation/board revision/live reference object revision, and private same-space task binding; it independently checks current source editor role inside the same workspace policy/account/session/board/object/binding transaction. The canonical task service takes its usual task row lock, verifies source `Version`, archived state, destination status membership and workflow/required-field constraints, then writes its actual existing `phara_task_versions` audit row. No foreign space, document, caller-supplied target ID, arbitrary field, service credential, bound live collaboration writer or task-disabled server. No board sequence advance, copied source content, separate audit, source data in response or schema change. Lock order remains workspace/team -> current account/session -> board policy/board/object/binding -> task; source workflow configuration takes exclusive workspace lock, as with ordinary task edits. There is deliberately no shared-to-exclusive task row lock upgrade. Source updates use existing task CAS, not Board operation receipts: if ACK is lost the same source version cannot commit twice; refresh the current authorized source, do not automatically retry with a newer version or infer who changed it. Board revisions remain independent.

Private unregistered `boardReferenceStatusHandler(false)`, intended POST `/api/spaces/{space}/board/reference/status`, strict <=1KiB JSON `{boardId,generation,boardRevision,objectId,objectRevision,sourceVersion,statusId}` only. Exact same-origin single Origin, bound `X-Phara-Account` matching the actual session, no bearer, query, unknown/duplicate keys. Response solely `{sourceVersion}` after actual commit; stale/archive 409, missing/denied/foreign 404, revoked session 401, invalid transition/input 400, no-store. No status-picker UI until an independently authorized current status-option projection exists (never guess status IDs or expose foreign options). No binding creation, cross-space source write, production route, durable Board receipt or general task-field editor. The existing actual read-only Canvas remains unchanged and current edit capability is not a mutation control.

Hosted-only `TestBoardLinkedTaskStatusHostedDraft` applies existing workspace migrations 001..066 in a separate synthetic schema plus the unregistered Board draft, using actual `Service` cookie sessions/workspace policy and canonical task mutation. Two concurrent requests contend on exact source version; exactly one succeeds, the other and same-request retry fail CAS; actual task version/status and author audit checked, private body/title untouched, foreign source untouched, Board revision/operations unchanged. Negative cases reader/outsider/cross-space/document, invalid/foreign status, stale source/board revision, board Edit disabled, archived, account header mismatch, CSRF, unknown target ID, source member removal and account deactivation. Local authorized fresh isolated PG17.12 run passed with only temporary host identity guard; hosted Unix-socket guard unchanged. Future UI must load authorized status options, clear pending and card on scope revocation, reconcile current read projection after the narrow CAS, and never cache a write grant. No runtime registration or production migration.


### Draft: selected linked task status options and picker

Private unregistered GET `/api/spaces/{space}/board/reference/status-options` accepts the same five exact board/reference pins plus `sourceVersion` only, current cookie and exact account header. Uses the identical current human Edit and same-space private binding fence as the status mutation, independent source editor, current task row shared lock, rejects archived/version mismatch. Candidate IDs/names come from the canonical existing `taskStatusOptions` query (active ordered statuses, cap 16); exclude current status and run canonical `updateTaskRecord(preview:true)` for each candidate, which checks workflow transitions and required fields with no write or audit. A required-field validation failure returns empty options, not private field names. Foreign/document/unavailable/disabled scope cannot enumerate status IDs. Return only pinned board/object/source version and `{options:[{id,name}]}`; no task ID, private target content, raw role, workflow-wide rules or arbitrary choices. `GET` no body, strict query and no-store, same-origin and current bound actor. Response is a fresh read, never a grant; POST rechecks all current constraints independently.

Optional standalone `LinkedReferenceGate` status transport and Canvas panel only when current selected task is editable, current structural Board Edit and both injected transports present. Explicit Change status loads exact allowed options; no lookup on mere selection. Native select and explicit Apply/Cancel. Cancel and scope/selection/refresh abort pending options and remove option nodes; stale/foreign/malformed result cannot repaint. Apply refuses options not received for the exact current source version, clears title/options before pending write, and reloads actual authorized card after success or uncertain failure; no optimistic status or automatic newer-version retry. Current source loss triggers generic unavailable or board revocation through existing read. No durable cache, no production route/import/activation. Real hosted fixture extends genuine workspace-schema status test: actual browser selects task, current legal reverse transition, cancels (zero writes), chooses and applies (exact native version/audit), then current membership removal before another apply results in denial and UI/geometry/options purge. Synthetic source mutation and actor revocation only. Local actual PG17.12 option assertions passed before browser phase was added (1.15s, exact owned cluster stopped and removed); hosted browser not run locally. Local pure Board 42 tests and strict TS/vet passed.


### Draft: selected frame PNG and single-page raster PDF

The existing native-only SVG filter is factored into `nativeExportPlan` and reused unchanged by both new formats: selected frame and supported nested frame/group/sticky/text/shape geometry only, omit unsupported ancestors and descendants, source references/media and all lines unless both anchors are retained. The whole-board SVG contract is unchanged. Extent/padding computed solely from retained geometry. A separate local Canvas renders literal native labels/colors/geometry/connectors (no image loads, DOM or existing canvas capture, comments, task/document data, selections/cursors, arbitrary fonts/URLs, server calls or new dependencies). PNG uses native Canvas encoding, PDF 1.4 is a fixed single-page image PDF wrapping native JPEG (not searchable/vector; SVG stays vector). Bounded 4096 longest side and at most 32 MiB output, one conversion per tool client, native encoding timeout 15s and release canvas backing store on every outcome. No user text strings, source metadata, actions, links, forms, attachments or scripts embedded in PDF. Page preserves aspect ratio, bounded 842 pt longest side.

Explicit Frame PNG and Frame PDF buttons in the standalone draft, only selected frame in current committed editable tool scope, no extra runtime registration. The captured presentation object/page identity, exact board revision/generation and current editable scope rechecked after asynchronous encoding and again before download; revoke, refresh, mutation, unmount or changed selection cannot deliver stale bytes. Object URL exists only for explicit generic local filename download, then revoked. No hidden or remote data: uses the same filter as SVG, never fills gaps with source coordinates. Existing whole-board SVG and selected-frame SVG preserved; whole-board PNG/PDF and print/selectable PDF text are not part of this bounded stage.

Pure tests validate native frame inclusion, literal drawing, exclusion of private child/foreign line, PNG/PDF encoder surface cleanup, byte-accurate PDF xref/object offsets, size checks and delayed encoder refresh/revoke. An independent actual local installed `pdfinfo` and `pdftoppm` parsed and rendered a tiny synthetic JPEG generated by local System.Drawing through the actual PDF encoder: 1 page, 48x24 pt and rendered exact RGB 255/194/210; no JavaScript, form or metadata. Hosted browser fixture additionally downloads actual native Canvas PNG and PDF, validates dimensions against selected SVG, PNG/JPEG decoded pixels (rose present, excluded mint connector absent), PDF xref and no action/resource dictionaries; real hosted browser execution remains pending, no PC browser/PG. No production or schema changes.


### Draft: preview and duplicate plain frame layout

Existing structural `Repository.Apply` genuinely validates the full proposed hierarchy, reserves fresh IDs, inserts a single operation/sequence, all target rows and native objects in one transaction (deferred parent FK); previous actual PG fixture exercises child-before-parent multi-target create and replay. Existing presentation writes are a separate operation and cannot create an object and its labels/lines atomically. Therefore this stage intentionally implements **plain same-board layout duplication**, not saved/team templates or styled subtree copy. Explicit selected native frame preview refuses the entire operation for any unsupported descendant/ancestor, any label/style (even color-only), any connector anchored to the subtree, collision with known object/line ID, >200 objects, 10k total cap or invalid geometry. Free connectors are unowned and not copied; explicit geometry-only warning. No presentation/source metadata, comments, attachments, task/document data, no cross-space, no persistent template. Geometry created from the admitted loaded snapshot, not an asserted fresh server source read: server canonical structural create allows earlier base sequence, while current board authorization/generation and new ID reservations remain enforced. The preview is explicitly the currently loaded layout, not live-source clone semantics.

Fresh local IDs mapped once at preview, hierarchy and exact descendant local poses retained; root's world displacement places entire copy 32 world units right of its own subtree bounds, converted through rotated parent coordinates. Entire candidate scene validates hierarchy/bounds before preview. Ghost outline is separate from main scene/hit index, auto-fit visible original and proposed copy; confirm or cancel explicit, no write before confirmation. Current presentation page identity and editable board required; preview cleared on refresh, mutation, selection change and revoke. Confirm sends one existing structural batch; unknown result uses same canonical operation retry, never generates a second copy automatically. UI existing tool prototype only; no new API/schema or production registration. Pure tests actual synthetic transport verifies one multi-create, exact accepted retry, fresh IDs and hierarchy, negative labels/line/unsupported/collision/limit/refresh; hosted browser fixture selects actual frame, previews/cancels, confirms one operation and verifies nested children and fresh IDs. No local browser/PG for this stage. Full saved template and styled/connector subtree copy require separately reviewed atomic multi-type mutation and authority; not claimed here.


### Draft: shared facilitator timer on actual scoped live HTTP channel

Ephemeral single timer per existing `Collaboration` board/generation/authority, not a local fake shared countdown. Current human Board Edit and exact admitted server-created participant/session/client/connection required to start; 10–1800 seconds, one active owner, only that owner can stop. Contention returns conflict; per-participant command high-water sequence consumes failed valid attempts so stale delivery cannot start after another timer expires; duplicate accepted start does not renew, duplicate stop cannot stop a later timer. Monotonic server clock, timer expires at deadline or owner presence expiry/disconnect/leave/revoke/downgrade; no extension from timer command, no persistent record or restart recovery. Current View can see only owner participant, original duration and bounded remaining milliseconds (no session/account secrets, source data or arbitrary timer text). Existing live HTTP strict body/role/current workspace scope/peer ACL recheck/rate/connection caps reused; `timer-start {seq,durationSeconds}`, `timer-stop {seq}`, optional current timer projection in presence response. No new polling request, endpoint, WebSocket claim, production route, database schema, background worker or external resource. Existing peer recheck removes timer from next authorized poll after owner role/session changes; no observer timer data when denied.

Standalone Canvas timer presets 1/3/5/10 min for current editor; Start/Stop only when current authority and ownership allow, passive countdown visible to connected viewers, explicit local Hide/Show with no effect on others, no sound, no viewport follow or forced interaction. Client computes local conservative monotonic countdown from server remaining time, never fabricates success; clears on expiry, stale >3.5s, disconnect/revoke, or absent next authorized poll, no automatic replay of uncertain command. Live timer is only while connected, no permanent preference or cross-board persistence. Future production requires reviewed live authority and revocation wiring, unchanged existing gates.

Pure Go tests scope/reader/foreign/host contention/expiry/replay/role and session revoke. Existing actual hosted PG two-participant HTTP fixture expanded to start/replay/peer projection, nonhost deny, deactivation clears, new host and edit-downgrade clears; local DB not run. Synthetic browser wire fixture verifies actual Canvas controls, peer projection, local hide/show, nonhost stop denial and revoke; actual browser only hosted. No production activation, no new backup or dependencies.


### Draft: scoped presenter camera and opt-in following

Existing unregistered authenticated live HTTP coordinator now admits one ephemeral presenter for current board/generation at a time, current human Board Edit and exact participant/session/connection/client for start/stop. The server allocates monotonic presentation-session numbers; contention/failed valid command sequences cannot be replayed after another session ends; exact start replay does not reset camera, stale stop/update cannot control a newer presentation. Camera contains only world center x/y (finite ±10^7) and scale (0.02–8), never viewport device size, pixels, object IDs, content, cursor/media or credentials. Start `{seq,camera:{x,y,scale}}`, stop `{seq,session}`; host camera updates use existing coalesced presence heartbeat (optional `presenter:{session,camera}`) with the same current authorization and ordered presence sequence. Nonowner or old-session updates have no effect. Current scoped View receives optional `{ownerParticipant,session,camera}` in existing presence result, no extra polling, broadcast, persistent state or route. Owner expires with existing presence TTL, leave/disconnect/session/account revoke or current Edit downgrade; actual peer ACL recheck clears on next authorized poll. Generation/board changes and server restart invalidate authority. No remote control beyond optional viewer camera, no audio/media, no content fetching or editing.

Standalone Canvas Present/Stop presenting and Follow/Unfollow controls; **default not following**. Explicit follow binds current presentation session; viewers share world center and scale while retaining their own viewport/aspect ratio. Manual canvas interaction, pan/zoom, tree/minimap, keyboard navigation or Escape opts out; never forced follow or automatic re-follow when presenter restarts. Stop, stale projection (>3.5s), offline, no ready board, revoke or changed presentation session clears follow without restoring a previous camera or editing content. Host publishes camera only when own active presentation and coalesces changes with existing heartbeat; viewer camera never feeds back into presenter. No persistent preference, no production route/migration/API or dependency.

Deterministic pure Go scope/reader/foreign/host replay/session/expiry/revoke tests and strict HTTP decoder; current actual hosted PG two-peer HTTP fixture expanded to presenter start, exact own camera update, peer projection, nonowner stop refusal, host revoke and new host edit downgrade. Actual hosted browser fixture mounts second Canvas with different viewport, verifies opt-in, host wheel changes actual follower camera, local wheel opt-out independence, stop clears. Synthetic browser wire fixture only, real HTTP/PG separate; no claim local actual browser/DB. 49 pure Board tests, strict TS, Go/vet and browser bundles/syntax checked locally. No new VPS backup or production activation.

### Draft: private facilitator voting on scoped live HTTP

A joined editor explicitly starts a round from 2–16 distinct live board object IDs; the existing locked live decision reads and checks exact board ID, generation, account, session, connection and workspace ACL. A current viewer (including a reader) can submit one immutable choice per **account** per round, including across tabs or a reconnect. The server bounds the round to 30 unique ballots and 30 minutes from start. A repeat of the same accepted ballot cannot increment the tally; a different second choice conflicts. Choices outside the exact round or current board are rejected. The owning editor alone may explicitly end that exact round, revealing aggregate counts (including zero counts) for each option. During voting there are no live totals, counts of voters, or voter identities: each caller receives at most their own choice. Even after close, no per-account ballot list is projected; small groups can still infer choices from aggregate counts, so this is not cryptographic anonymity.

An accepted ballot survives the voter's ordinary disconnect within that round so reconnect cannot vote twice. Owner participant expiry, loss of view/edit authorization, session revoke, board retirement, deletion of a choice, or the hard lifetime clears the round and its aggregate. No reassignment or automatic closing/reveal, no durable ballots or host audit, no persistent account identifiers exposed. The existing per-poll scoped peer authorization remains the authority; the draft does not claim proactive production revocation or cross-process durability. Selecting/locating an option explicitly on the canvas is ordinary presence, separate from the private ballot.

The standalone prototype renders only an actual admitted round and server-returned results. It has no optimistic votes, timers, fake participants or tally. The existing hosted-only PostgreSQL live HTTP test covers strict commands/private projection, one ballot and explicit aggregate reveal. The existing isolated real HTTPS browser/PG fixture independently authenticates editor and reader, selects existing objects, casts a private reader vote and reveals aggregate results through the actual canvas controls. These are draft fixtures, not production acceptance; no schema, route registration, deployment or server capability activation is changed.


### Draft: built-in blank native layout starters

Two code-defined built-in templates in the standalone structural editor: **Three-column planning** (root native frame, three child frames, two blank sticky notes each = 10 objects) and **Four-quadrant workshop** (root frame, four child frames, one blank sticky each = 9 objects). These are actual editable geometry layouts, not semantic Kanban, workflow, mindmap, voting objects, named labels, colors, connectors or mock team templates. Canonical existing structural repository supports one atomic multi-create transaction/sequence with fresh IDs, deferred parent FK, 200-target and 10k total cap, exact current board/generation/Edit plus server-side reserved-ID/geometry checks. Existing presentation writes are separate; no claim atomic styled/labelled template insertion. No arbitrary template JSON, source IDs, external images, links, private task/doc data, cross-space or persistence. Only exact code-owned supported frame/sticky types and known bounded dimensions; canonical full SceneIndex validates bounds/hierarchy before preview and the actual server revalidates.

Explicit Templates chooser, blank layout description and preview ghost at current camera center, fit preview, cancel/change choice without write, explicit Insert as one existing structural request. Preview bound to the exact admitted current snapshot identity and Edit, disappears when snapshot changes, refresh, pending operation, revoke or unmount; no persistent local grant. New IDs generated once before confirm; uncertain ACK invokes existing exact same-operation receipt retry, not a second insertion. Current structural-only standalone mode used by genuine HTTPS editor fixture; no production import or route, no live/collaboration transformer/linked/comment/text or presentation-tool mixing. Team templates from frame require separately reviewed persistent schema/rights/quota and atomic versioned sanitized content capture/insert, including deliberate treatment of labels/lines and exclusion of private references; no team template saved here. Named template metadata is local UI only, inserted native objects remain plain geometry.

Pure tests validate both layouts, counts/parentage/known geometry, no private fields, unknown IDs/invalid bounds/readonly/collision/capacity refusal, preview cancel/current refresh/revoke, exact retry once. Actual hosted HTTPS→PG browser fixture extends existing independently authorized editor/reader proof after vote: choose four quadrant, preview/cancel zero writes, re-preview/confirm exactly one accepted nine-target operation, force lost ACK then exact retry, independent reader sees all 12 live objects and cannot submit the template operation. Final SQL proves sequence 5 has exactly nine created rev1 targets, one 720x480 root with four child frames and four sticky grandchildren, original frame move, comment/audit and revoke assertions preserved. Actual browser/PG will run hosted only; no local PG/browser, production schema/API/backup or new dependencies.


### Draft: non-destructive copy of a named version's native geometry

**Full restore is not implementable safely with current snapshot/schema.** Named version captures intentionally omit reference/media/unsupported objects and descendants, private source bindings, comments, pending CRDT and unsupported edges; `omittedGeometry` explicitly warns. Even a capture without this flag cannot prove completeness of all future Board data. Existing `(board_id,id)` primary key and immutable reserved/tombstone IDs prohibit resurrection, while comments/current objects and collaboration lifetime need generation-safe retirement; wiping or overwriting newer geometry would violate agreed history recovery. Full restore/reset therefore remains blocked on a complete audited version manifest, fresh generation/new ID remapping for all supported data, immutable old objects/history/tombstone retention, same-transaction current workspace space-admin + Edit/reset confirmation and exact revision/generation guard, source ACL revalidation, migration/recovery gate and real concurrency/replay tests. No partial restore, reset, old-generation resurrection, source ID rebind or data deletion implemented.

Instead an optional **Preview version geometry copy** / **Insert version geometry as new frame** in the standalone read-only version browser, paired with an exact same HTTPS origin/account/space/current board ID+generation editable structural client. It describes geometry-only copy, not restore: one new wrapper frame to the right of current loaded extent (32 units gap), historical native geometry/descendant local rotations and hierarchy preserved within wrapper, every new ID fresh (never historical/current object/line ID). Labels/colors/connectors and omitted geometry not copied, no source metadata/ID, comments or old history carried to create request. Maximum 199 historical objects plus wrapper, current 10k total, canonical SceneIndex finite coordinates/depth/hierarchy; invalid/cross scope or capacity refuses before operation. The preview is a separate native-only read-only Canvas, cancel writes nothing. Current reader/viewer can browse but cannot copy without Edit; this is ordinary new-object creation, not admin reset/restore. Current board refresh/revoke/change invalidates the plan; paired deny/revoke/gen switch clears historical projection as well.

Explicit Confirm re-reads the exact immutable named version under current cookie View before any write, checks identical metadata/native objects and exact current admitted editable snapshot identity, then sends one existing canonical structural create batch (server rechecks current workspace Edit, scope/gen, quota/fresh IDs, atomic hierarchy/receipt; no arbitrary source version or hidden content in write). As with ordinary create, server allows an earlier base sequence; this non-destructive append may coexist with a concurrent geometry edit, does not claim global revision CAS or restoration, placement based on loaded extent. Uncertain ACK remains existing exact operation retry, never automatically creates second copy. No new API/schema/production registration/dependency/backup.

Pure tests validate cross generation/board and current Edit, rotated local hierarchy, fresh IDs, explicit geometry-only plan and loss of labels/lines, cancel/refresh/revoke, fresh historical read denial and held response after revoke, exact retry without newer history replacement. Actual existing hosted HTTPS→PG browser fixture seeds real immutable revision 1 named capture using existing draft schema and verifies after current revision 5 template insertion: explicit preview/cancel zero writes, fresh historical GET on confirm, one two-target canonical create sequence 6, independent reader denied write but sees 14 live objects, original geometry/template preserved, current generation unchanged, SQL verifies wrapper/child and immutable historical capture revision 1. Hosted browser/PG not run locally; no local PC browser/PG. Full restore remains explicitly unavailable; do not describe non-destructive geometry copy as full version recovery.

### Draft: atomic native workflow template persistence (not a UI release)

A fixed backend-only `ApplyWorkflowTemplate` builds exactly one native frame, two child shapes labeled Start/Finish in sky/mint, and one slate arrow anchored to their right/left sides. No caller-supplied label, style, endpoint, source binding or template payload. Four fresh IDs and world placement are supplied once, canonical digest domain commits generated immutable v1 content and operation identity. Existing authorized human Edit, exact board/generation and **exact current board revision** (after prior receipt lookup) required for first acceptance. Same board row lock, all native geometry and initial revision-1 label rows, arrow revision-1 row, four receipt targets and one operation sequence share the existing transaction. Full prospective native graph/cap and reserved-ID checks remain mandatory. Arrow is separate native entity; label rows belong to their newly created object, not separate object-version updates. Changed request or incompatible operation contract cannot replay the receipt, exact replay still requires current human Edit and generation. Bound collaboration repositories refuse template writes until actual live coordination supports them. No schema changes or runtime registration.

This is intentionally a bounded repository stage. Current structural snapshot API excludes persisted labels/connectors and the current structural Canvas client accepts only object-revision receipts. Its separate presentation prototype is injected synthetic state, not an authorized server projection. Sending the mixed receipt through that API or showing locally invented style would misrepresent committed data. A later exact-pinned, byte/paged presentation read wire and mixed template-specific receipt/client refresh, with real HTTPS browser→PG fixture and current live-authority integration, are required before exposing this template in the chooser. Team templates and full version restore remain distinct gates.

The hosted-only existing real repository fixture now includes forced database failure on arrow insertion (after geometry/labels), verifies no partial rows, receipt or sequence, concurrent exact retries with one commit, actual persisted label colors/anchor and exact target count, changed payload/ordinary receipt domain collision, ID collision, stale generation/revision, reader/foreign/inactive/service denial and post-acceptance Edit revoke. Pure plan/digest tests run locally; actual PG fixture remains hosted-required. No PC PG/browser, production schema/API, backup or dependencies.

### Draft: authorized native presentation pages

Separate read-only unregistered GET presentation contract requires exact current cookie human View, board ID, generation and revision on **every** page including first. Current workspace membership/policy and board row share locks held in the same transaction. Each independently ordered labels/lines page is capped at 32 records and 128 KiB wire bytes; strict canonical query, existing cursor identity required, no mixed revisions or source-reference expansion. SQL selects literal label and curated color from live native objects, or versioned live line/typed endpoint with same-board native live anchor checks. Foreign/missing/disabled scope returns neutral 404, stale revision/cursor 409, expired session 401; no-store. No writes, schema changes or runtime registration.

A separate read-only PresentationProjection binds exact current StructuralBoardClient View, gathers both bounded sets and validates complete native geometry/anchor graph via PresentationScene before publishing. Any board refresh, scope change, revoke, stale/invalid response or late ignored AbortSignal clears rather than paints old styles. Denial revokes the paired structural client; no persistent cache or speculative labels. Canvas separate line layer renders above opaque parent frames with fixed contrast outline, so same-color connector remains visible without changing persisted palette/digest.

Existing hosted-only HTTPS/PG browser fixture adds a fixed synthetic editor seed (not a general mutation API) after the earlier version copy, invoking actual atomic WorkflowTemplate at revision 6. Independent reader loads exact revision 7 structural data and native presentation one row per page, renders actual returned labels/colors/arrow in read-only Canvas, verifies sky/mint and visible connector contrast pixels; stale revision, foreign actor and revoked cookie clear/deny. Existing prior operation/history/ACL SQL assertions retained with exact added seq7 rows. Hosted PG repository fixture additionally walks actual paged label/line results and verifies stale/unknown cursor/foreign scope. Pure client tests cover validation, ignored abort, revocation, stale board state, foreign anchors and inconsistent cursor. No local browser/PG. Mixed edit receipt / rich template chooser and live authority integration remain separate review; no fake persisted UI or broader mutation route.

### Draft: actual rich native workflow chooser

Supersedes the previous fixed synthetic seed control. A distinct unregistered template-only POST contract accepts exactly immutable workflow-v1, canonical operation identity/board/generation/current base sequence, finite placement and four distinct fresh entity UUIDs. Strict cookie human current Edit, same-origin unsafe request, 2KiB JSON body, no caller labels/styles/endpoints/source IDs, exact receipt four created targets revision 1 / seq=base+1. Existing ordinary structural API/receipt unchanged. Existing atomic repository commits geometry, three native initial labels/colors and anchored arrow together or none. Replays use identical committed digest/receipt under current authority; current revision CAS is required on first acceptance, not exact replay.

Dedicated standalone chooser owns a separate read-only structural client and exact authorized presentation projection. Explicit prospective preview (fixed code-owned supported geometry) and cancel, no write before insert; known object/connector identities, total cap and whole prospective scene validated, fresh IDs frozen once. While sending or uncertain, no other writes/refresh, no guessed committed rendering. Unknown/corrupt acknowledgement retains exact request for retry; known acceptance is never retried because subsequent read failed. Subsequent independent current structural + presentation refresh under exact current scope, verify original four entities on exact accepted revision, or explicitly show newer authorized revision if intervening changes. Denial/session/board generation revokes; stale external view invalidation cancels preview and cannot restart an uncertain write. No persistent pending journal on close or live authority integration claimed. The panel must own the paired clients; not mounted in production UI.

Existing hosted-only HTTPS/PG browser fixture replaces fixed seed with real chooser at revision 6 and independent cookie editor/reader: preview/cancel zero writes, preview/insert one accepted lost ACK followed by exact same 4-target request retry, actual projection read before success, expected seq7/17 objects and persisted styles/line, independent reader receives actual four pages and is denied mutation, actual canvas sky/mint/connector contrast pixels, stale/foreign/revoke scrubs. All earlier structural/history/comment/voting assertions retained. Pure JS verifies same request retry, corrupt/unknown ACK, cancellation, stale/revoke, known accepted but failed refresh not retried. Strict HTTP tests validate invalid template fields, duplicate entity identity and malformed receipt. No new schema, production registration, backup, PC PG/browser or external data.

### Draft: team template capture from selected native frame

Separate unregistered immutable draft SQL `team_template_schema_draft.sql` (no migration number or production embedding). Capture requires explicit share-native-content confirmation, exact current human source Board Edit, selected source board/generation/revision and native frame, plus current membership in exactly the chosen team and that team's actual reader/editor grant to the source space. Source workspace role and board policy are checked independently, using existing request-bound transaction authorizer. A current source editor outside the chosen team or a service identity cannot capture even if another team grants edit; a current reader may read but not capture. Shared capture read requires current exact source board/generation + current human View + same team roster/grant under same transaction, before reading any name or payload. Source revocation/team deletion of roster or grant, deactivation or old generation cannot retrieve metadata/content. No team-wide source-space discovery. Source frame edits/deletion after explicit capture do not rewrite immutable payload while current source access persists. Draft source-account/board/frame/sequence provenance is relational private, never projection.

Native anonymous payload is deterministic local ordinals only (parent-before-child, root local origin/rotation normalized), no source object, actor, task/doc, media, reference slot, comment, CRDT or presence identifiers. Unsupported descendants and their subtrees omitted rather than reparented. Only connectors whose **both** endpoints anchor to retained native objects survive; external/free endpoints never converted to points, no unrelated geometry. Labels/colors are bounded literal native data only; default text excluded (colors retained), explicit include-text consent needed, and omission flag signals suppressed text/unsupported children/boundary connectors. Text can still contain human-authored sensitive information: production capture must preview exactly exported content and explicitly confirm sharing with selected team, not auto-share all labels. Pure layout validation checks slots/tree/cap and reuses native geometry/anchor validation. Max 200 entities and 256KiB, 20 immutable captures per source board; SHA-256 integrity and strict typed decoding. One source board transaction with exact idempotent retry, no structural revision advance or destination effects.

Cross-space insertion and catalog UI intentionally **not implemented**: current Board repository authorizer is request-bound to one Scope; a preliminary source read plus separately authorized destination apply admits a revoke gap and cannot safely arbitrate lock order/team grants. Required next contract: immutable reviewed template revision/digest, same account/session across both exact scopes, stable sorted space/team/account/session/policy/board lock ordering before source and destination decisions, source current View/team membership + team grant + destination current Edit and explicit destination/team association; remap every slot to fresh tombstone-safe IDs in a single bounded structural+presentation transaction, destination exact generation/revision, canonical receipt domain with both source provenance and target IDs, exact accepted retry under current source and destination authority. No hidden source metadata/ID in destination geometry. Explicit preview/confirmation that native text becomes visible under destination readers; no automatic private-data transfer. Team-wide listing requires current source authorization for every result. Draft immutable rows/FKs also require reviewed archive/withdrawal and team deletion lifecycle before any production migration. No claim cross-space transfer, editing stored template or production readiness.

Pure capture tests exercise native nested local geometry/rotation, literal label opt-in, omitted references, outside/boundary/free anchors, no source IDs in serialized content, invalid ordinals and default text suppression. Existing hosted-only actual PG repository fixture extends committed native workflow capture, concurrent exact retry one immutable row and unchanged structural revision, current reader shared read, different team/source/nonmember/service denial, stale revision, same-ID changed capture conflict, exact roster/grant/source-role revoke, immutable SQL update denied and old-generation read refused. No local database/browser/native/network, no runtime API or backup.

### Draft: atomic same-workspace-database cross-space team template insertion

Supersedes only the transfer repository blocker above; still no active route/UI/deployed schema. The separate internal decision binds one exact POST request / same origin / account header / current human cookie to an explicit pair of distinct scopes. Ordinary single-space Board authorizer remains unchanged, no two-scope repository exported. The transaction prelocks both actual space rows ascending and all associated team parent rows ascending with shared locks, then reuses existing current workspace/session/membership/policy authorizer in scope order and locks source board shared/destination board exclusive in the same order. Current source Board View, destination Board Edit, exact board IDs/generations, explicit selected team roster and both source/destination team grants are required before template content or receipt lookup. Existing parent locks serialize known workspace/team roster changes; each exact grant and member row also held shared until decision. Unavailable scope/identity/grant fails closed; deadlock/timeout/DB failure returns no ack. No collaboration-bound writer; future production live authority still requires integration.

Request pins exact immutable authorized layout SHA-256 (now in source read projection), source current generation/revision, destination generation/current base sequence, explicit destination content sharing, placement and one fresh UUID per local ordinal object and line. Source current revision and destination base must be exact for first acceptance; exact prior receipt may replay after intervening revisions only under current source and destination permissions, same generation and same immutable verified layout. Canonical domain-separated digest includes both scopes, source template identity/hash and complete mapping/request, stored only as request hash in destination receipt. No source ID or source name in destination objects/labels/lines/receipt projection. Every fresh ID distinct and not reserved by either board (including tombstones); only anonymous local slots remapped. Full prospective destination graph, native presentation, caps and geometry validated. One destination transaction, one sequence, one complete receipt, all geometry, labels and connectors committed together or none. Shared canonical structural decision write helper extracted without changing ordinary structural/template/fence validation. Source untouched. Explicit destination sharing is deliberate publishing of captured native literal text/colors, never task/doc bindings/media/comments/CRDT. Do not mount before actual UI previews exact capture, destination and accessible role; catalog/withdrawal/team deletion lifecycle and production recovery/live authority gates remain.

Existing hosted-only PostgreSQL repository fixture includes real blocking source grant revoke (parent lock observed with pg_blocking_pids, then deny after commit), source/destination stale and foreign actor/ID/digest conflicts, destination read-only/revoked team/grant deny, forced arrow DB fault after object/label writes proves zero residual rows or sequence, concurrent exact retries produce one commit and fresh-only targets; source unchanged. Separate existing real migrated workspace/auth hosted fixture, after prior browser task asserts, uses actual same cookie and exact two-space workspace authorization; captures source rich workflow, inserts into another team-granted board, exact replay, foreign cookie, destination/source grant and session revoke, verifies persisted destination geometry/labels/line and source sequence. No local PG/browser, no migration number/production route/backup or external data. Actual hosted results pending.

### Draft: current team-template catalog and immutable withdrawal

Unregistered repository-only listing for one exact current source board/generation/team under current human View, current roster/grant and board share lock; only active captures, bounded by existing 20 total historical rows per source board. Ordered template ID, explicit title/include-text/omission, anonymous layout digest and caller-only canWithdraw boolean. No source frame/board metadata, historic generation, creator IDs, payload or global cross-space enumeration. Withdrawal deliberately restricted to immutable capture creator with **current human source Edit** and current exact team membership/grant; no admin override without reviewed policy. Requires exact authorized layout digest and explicit confirmation. Current source board exclusive lock and separate immutable SQL withdrawal marker preserve original capture and all destination history; DB guard verifies creator/digest and also locks source board, no direct update/delete/unwithdraw. Exact same authorized withdrawal retries are idempotent and do not advance structural sequence. Withdrawing does not free historical quota; retention/physical team deletion lifecycle remains separately gated, not silently unbounded.

Source read, capture retry and transfer (including exact receipt replay) refuse withdrawn source. Transfer's shared source lock and withdrawal's exclusive lock provide one decision order: prior accepted destination operation remains immutable; any transfer after withdrawal returns neutral denial and cannot insert. The already committed destination receipt is retained, but is no longer retrievable through withdrawn source. No deletion/reset of existing copied native content or claim of retroactive revocation. No new runtime route, team-wide discovery, production schema registration or recovery activation.

Hosted-only real PG fixture checks actual authorized creator/reader/noncreator listing, exact digest/confirmation, no catalog source IDs or payload, current roster denial, immutable marker and capture/receipt retained, same creator retry, old capture replay refused, source and destination seq unchanged. Actual withdrawal is paused by a fixture-only advisory lock after acquiring exclusive source board; competing real transfer observed blocked on withdrawal transaction with pg_blocking_pids, then denied after marker commits. Existing real migrated workspace/current-cookie hosted fixture independently lists/withdraws actual source template and rechecks no replay, preserving destination persisted history and session revoke. Local pure/unit checks only; actual hosted PG evidence pending.

### Draft: unregistered team-template HTTP adapters

Four explicit disabled-by-default handler factories, not mounted in Service.Register: current source/team catalog GET (boardId/generation/teamId), selected template read GET (also exact templateId), creator withdrawal POST (exact source/team/template/generation/layout digest and confirmation), and transfer POST (explicit source and destination space/board/generation/current source revision/destination base sequence, immutable layout hash, canonical operation identity, finite placement, bounded ordered fresh UUIDs and destination sharing confirmation). All requests derive one exact account from existing cookie authentication plus mandatory matching X-Phara-Account, reject bearer credentials, foreign/duplicate Origin, malformed/unknown/duplicate JSON keys, unauthorized extra query fields, noncanonical GET integers, bodies on GET and query on POST. Unsafe operations require exact Origin. Withdrawal body 2KiB, transfer 16KiB, response cap existing 256KiB layout + 4KiB metadata. Current source/team rights and destination Edit/generation/revision and source withdrawal checked by existing same-transaction repository; no separate source read authorizes transfer. Neutral denial, conflict/stale, expired cookie and no-store. Receipt validated against exact ordered fresh IDs, generation and base+1; no source IDs in created targets. No stored template editing, arbitrary payload, cross-space discovery or capture endpoint in this slice.

Existing real migrated workspace/current-cookie hosted fixture exercises actual handler catalog and immutable selected layout read, wrong Origin/foreign cookie, unknown/duplicate body keys, missing confirmation, stale source revision and wrong digest, duplicate fresh IDs, one actual transfer receipt and exact replay, actual withdrawal/idempotent retry then denied read/transfer, earlier current authorization revoke checks and final destination history proof retained. No PC PG/browser/network. Standalone picker/client is deferred until these exact wire contracts pass hosted and explicit source/destination UI admission/preview can be integrated. No fake UI, production API, schema registration, backups or external services.

### Draft: standalone team-template picker with explicit destination context

The panel receives two already selected StructuralBoardClients, exact same HTTPS origin/account, distinct known source/destination spaces, explicit team and destination PresentationProjection. No global space discovery or guessed destination; independently load current source and destination geometry and current exact presentation, then authorized catalog. Select exact immutable source template, read current authorization and match catalog metadata/digest; validate anonymous slots/native geometry/labels/internal anchors, remap fresh IDs once and validate whole prospective destination graph and object/connector cap. Read-only preview, explicit cancel, selection locked while pending and checkbox that deliberately shares native content into specified destination space. No committed rendering until exact actual transfer receipt and fresh current source/destination geometry/presentation read; verify exact inserted native geometry/labels/line against accepted revision, or explicitly show newer authorized destination. Unknown ACK retains identical frozen request for retry, not a second insertion, no write retry after known acceptance plus read failure. Scope change, denial, revoke, stale preview response or unmatched returned digest clears, no persistence. No generic capture/withdraw UI or broad destination discovery; production live-authority/recovery/schema remain gated.

Existing real migrated workspace/current-cookie hosted fixture now runs independent HTTPS browser against explicitly admitted source space1/team1 and destination space2 after source template capture, before prior exact HTTP replay proof. Actual picker selects real returned catalog, preview/cancel zero writes, explicit destination share required, deliberate lost ACK and same exact request retry, fresh actual destination read verifies three persisted objects, labels and anchored connector and mounted read-only Canvas. Earlier HTTP malformed/origin/stale/digest/ACL negatives run before insertion; later exact HTTP replay, withdrawal and immutable history proofs remain. Pure tests cover explicit confirmation/cancel, changed digest, exact retry, no optimistic destination, revoke while read pending. No local browser/PG, production routes, migration activation or backup.

### Draft: selected-frame capture preview and confirmed save wire

Two further unregistered handler actions reuse the exact cookie/current account/same-origin/strict body gate: selected frame preview GET pins source board/generation/current revision/frame and explicit team, default literal text OFF (explicit true only). Source current human Edit and exact chosen team roster/grant required before anonymous native layout; existing bounded capture excludes unsupported/reference/media and boundary/free connectors, preserves omission signal. Read-only preview computes exact anonymous payload digest under source board lock, never stores a template. Confirmed save POST requires exact same pins, fresh template UUID, bounded name, explicit share confirmation and digest; inside existing exclusive source decision rederive anonymous layout and compare digest before insert. Exact retry compares stored digest and existing canonical identity, current authority persists; no new capture for changed preview or stale source. Legacy internal draft repository tests may omit expected digest, but new HTTP save **requires** it. Default text suppressed even if native color kept, opt-in digest commits literal content. No browsing or destination discovery.

Existing migrated-workspace current-cookie hosted fixture replaces direct selected-frame seed with real HTTP preview default text OFF and omission, opt-in preview and changed digest, asserts preview zero writes, rejects unconfirmed/wrong-digest/stale save, one actual exact save/retry, reads immutable reviewed layout and proceeds through existing real cross-space picker and withdrawal/receipt assertions. Existing hosted PG repository fixture proves reader denied preview, text suppression and immutable preview digest, wrong digest rejects save and concurrent exact reviewed retries. Local parser/unit/Go checks only. Standalone selected-frame capture/withdraw UI is not mounted here: requires explicit verified current selection context and user-visible review controls; no fake capture rendering or production route/schema/backup.

### Draft: standalone selected-frame reviewed capture controls

A separate TeamTemplateCapture panel receives an explicit current source board client, selected native frame getter and known team, no source/destination discovery or invented profile. Host selection-change callback invalidates old preview; source scope/board change and denial/revoke/late response clear, no cross-scope reuse. Default unchecked literal text opt-in; actual anonymous preview validated for exact typed slots/geometry/labels/internal anchors, local visual handles never transmitted, omission warning and exact reviewed digest. Cancel does not write. Name + separate explicit team sharing confirmation before bounded save; exact reviewed source/frame/generation/revision/team, digest, text choice and fresh template ID pinned. Unknown/corrupt acknowledgement retains identical request for retry while same admitted selection/view; known save acceptance reads exact authorized stored template and verifies metadata/digest/layout before showing success, no write retry because read failed. Scope change during uncertain outcome closes panel, no new write. No capture persistence or sharing before explicit confirmation.

Existing actual migrated workspace browser fixture now uses source read-only Canvas and actual pointer selection of known native frame before existing transfer picker. Default text OFF preview, cancel, explicit opt-in preview shows real source label, cancel, default OFF again, explicit name/team confirmation, deliberate lost save ACK and identical retry, verified stored layout read. It withdraws the additional synthetic test capture via existing authorized HTTP after success so original active catalog/transfer assertions remain unchanged; no claim generic withdrawal UI. Existing real cross-space picker then runs unchanged. Pure tests selection invalidation during held read, opt-in/default-off, cancel, explicit consent and exact save retry. Local strict TS, focused JS, Go unit/vet and browser bundle/syntax only; actual hosted PG/browser pending. No production route/migration activation, backup or real user data.

### Runtime integration candidate: separately gated read-only workspace entry (not Board release)

Aligned exact shipped workspace schema 067/profile plus messenger attachments. Existing draft schema remains outside deployed migrations; no migration number registered. Explicit server PHARA_VISUAL_BOARD_READ_ENABLED defaults 0; startup rejects malformed value or enabled flag with missing draft read tables. When enabled on an independently approved prepared schema, the real Service.Register registers only authenticated current snapshot/presentation GET routes and verified session advertises visualBoardReadEnabled. Existing board policy per space remains default disabled; no automatic create, policy initialization, role promotion, migration, live session or mutation routes. Missing/inaccessible Board stays neutral. Actual workspace Overview displays the read-only Board entry only after current verified session flag and current selected workspace role plus successful scoped server snapshot probe. Opens actual read-only Canvas on exact current origin/account/space/request/epoch, fresh authorized geometry and presentation; hides all data immediately on navigation, logout, role/account/space change or session revalidation, refreshes only with current proof. No persisted Board route, private cache, linked-source reads or edit controls. Existing static asset inventory unchanged; build concatenates Board styles to existing app.css. This is a staged real read entry, not user-approved full editing or production activation.

Hosted fixture updates exact workspace schema count to 67 and verifies real default-OFF Service.Register missing route, missing schema refuses enable, after synthetic draft schema real registered current cookie session flag, snapshot/presentation, wrong actor denial, no mutation/version routes. Existing real HTTPS browser fixture exercises the actual workspace read-entry component against authorized same-scope server data, opens real read-only Canvas and clears on scope change, then existing capture/transfer fixture. Full actual app bundle hosted CI mandatory; locally cached node_modules lacks livekit-client (unrelated full-web type check dependency). No new VPS backup or production schema.

Next integration gates: explicit reviewed recovery approval before actual additive migration registration, space-admin policy management with exact current authority and revision/audit; one canonical write coordinator integrating structural/presentation and current live lease fencing (currently bound repo deliberately refuses general structure/template writes), authorizer/session and source ACL, quotas and lifecycle for immutable history/template markers, full application navigation/mobile/durable collaborative text/media/restore/watch requirements still unmet. No production enablement of read-only as substitute for agreed Board feature.

### Draft integration: current manager policy lifecycle and mutation fence

Real unregistered policy GET/PUT, not enabled by read runtime flag. Current active human cookie + exact actor header, current manager under existing workspace rules (system admin with MFA or current MFA space owner) **and actual reader/editor workspace membership**; management-only/service/nonmember denied. Independent of existing Board policy so missing/disabled policy can be configured, but no content bypass. Strict same-origin PUT, bounded exact typed request (all booleans explicit), expected policy revision and confirmation. Enable requires View; Comment and Edit independently set, each intersects actual workspace role on every repository operation. Disable clears view/comment/edit, preserves existing geometry, receipts, comments and board ID. No reset/delete, no arbitrary UI/CLI/service grant, no cross-space-reference privilege changes. Missing policy represented revision0 OFF without creating rows on read. First actual enable provisions exactly one empty board atomically, subsequent changes preserve board generation/revision. Exact CAS/no-op; no stale policy writes.

Policy change locks actual workspace row exclusive before current actor/member/team/session authorization, then policy row exclusive (all ordinary content decisions already hold workspace+policy shared locks). This serializes missing-row initialization, policy revoke and actual structural/comment/transfer decisions before reading content/receipts. Separate test-only immutable policy revision history (actor, before/after flags and revision), existing canonical audit event board.policy.set in same transaction; either audit/history/board provisioning and change commit together, or no rows/ack. Existing runtime read gate remains OFF by default and exposes no policy/structural/comment writes. Draft policy-history schema unregistered pending recovery approval.

Existing disposable hosted PG fixture covers manager-only/service/nonmanager denial, audit failure rollback of initial rows/board, default policy, actual comment-only access with structural write denied, edit-only with comment receipt replay denied, actual permitted structural write, source workspace lock blocking concurrent mutation while disabling policy and no mutation after commit, preserved history/geometry. Existing real migrated workspace current-cookie fixture adds separate synthetic space, owner lacking member role denied, then current MFA owner+actual team membership, ordinary editor denied policy metadata/change, actual HTTP CAS/comment-only then edit-only and disabled transitions, canonical audit/history and persisted geometry proof. Local compile/unit/vet only, actual PG hosted pending. No UI/production policy route, schema registration, backup or network changes.

Next integration: dedicated owner policy panel only after these actual contracts proven (explicit role/current session, state revision and confirmation), narrow comment runtime enable separate from read and write authority. Structural/presentation/template runtime requires one authoritative per-board live coordinator across all mutation paths, generation/transform lease fencing, durable text validator and lifecycle/quota/recovery approval. Do not mount ordinary unfenced generic structural routes now.

### Review-only live anchored connector creation

The existing opt-in live authority now admits a single typed `connector-create`
command, not a generic presentation writer. Two distinct existing native
frame/sticky/text/shape anchors and both exact endpoint revisions are required;
reference projections, free points and arbitrary styles are rejected. The
server derives the existing ancestor-collapsed lease targets independently,
checks both endpoint revisions under the board lock, binds the whole operation
to the durable receipt and emits exactly one created line target. The current
ACL, live participant, same-origin and generation/base-sequence gates remain.

The actual workspace canvas exposes the connector only with the explicit live
capability, using pointer anchors or the accessible object tree and side
selectors; arrow and five existing colors are supported. It displays no
optimistic durable line, retries an uncertain exact receipt, and refreshes the
projection. Peers see the line reflow with endpoint geometry. The browser/PG
fixture exercises two editors, a reader denial, overlapping and stale leases,
lost acknowledgement, altered digest and exact durable line receipts.

No numbered migration, production feature flag, route activation or schema
version is added. Real hosted Go and HTTPS/PostgreSQL browser evidence is still
required before integration. This is a slice of the full Board V1 plan, not a
scope reduction: free-point connectors, editing/deleting/routing connectors and
other unimplemented tools remain pending.

The review-only lifecycle adds separate `connector-update` and
`connector-delete` capability commands. Both require the current line revision,
exact immutable stored anchors, both current endpoint revisions and the existing
server-derived overlap lease. Update changes only palette color and arrow;
delete requires explicit confirmation and leaves the existing audited permanent
tombstone. The operation-specific digest keeps creation receipt compatibility.
The current native projection retains line revisions only for the exact admitted
geometry view, clearing them synchronously with projection expiry or revoke.
The canvas supports selecting a line by segment or the bounded accessible
connector picker, explicit style apply, and a two-step deletion with cancellation.
No optimistic style/deletion, and exact unknown receipt retry uses the original
operation. No undo/revival is offered: the present durable audit/tombstone model
does not support an inverse restore of a deleted line. A reviewed undo protocol
and free-point/routing/movement tools remain part of the unfinished full V1.

A separate opt-in `connector-reanchor` operation moves exactly one end to a
native current object and side, retaining line identity/style and the other
anchor. It binds the old anchors, old line revision, both old endpoint
revisions and the new endpoint revision to a distinct digest. The repository
independently derives the union of old/new lease targets, collapses covered
descendants, validates the unchanged old line and current graph, and writes
one audited updated line receipt. The canvas exposes move-start/end mode with
an anchored dashed preview, pointer and accessible tree/side selection, and
cancel/Escape. It never publishes an optimistic durable endpoint change.
Same-object side moves are allowed; duplicate opposite anchors and free points
or reference objects are rejected. The existing immutable line tombstone guard
forbids resurrection, and the original receipt stores only hash/result rather
than an inverse patch: same-ID undo cannot be implemented without the reviewed
future history/schema contract. No numbered migration or live flag changes.
