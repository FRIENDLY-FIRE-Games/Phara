# Workspace fresh optional-alert producer/dispatch seam (review-only)

This follows the dormant signed DOM receiver on exact 73/13. Only explicit
task comment mention creation/re-add is the initial producer. Existing
ordinary task follower/status/deadline and document/description mention
notifications are still inbox rows only; they need separate fresh producer
hooks. Do not poll inbox history or infer a new event from count.

The actual existing comment mention CTE returns its final notification row
ID, account and DB-stored created timestamp, including ID rotation on re-add.
The nil-by-default private review channel is not initialized by any ordinary
constructor/startup; with the review collector disabled the original Exec
and SQL semantics are unchanged. The collector is local to the mutation,
never publishes before successful pgx commit, consumes unknown/failed
transactions, bounds source events and offers nonblocking delivery. It is
acceptable to lose an optional alert: the ordinary unread row is unchanged.
The source is not an HTTP-supplied recipient/ID.

The private admission uses actual current owner epoch/fence map and
authenticated account cookie hash + presence opaque handle hash, returning
the current lease identity and independently pinned distinct public key.
It is not a registered endpoint. A caller must bind this to the actual same
authenticated private connection, not send hashes/lease IDs supplied by a
browser. Lease changes fail closed until re-admission.

The actual dispatch path reserves the immutable signed permit first, then
starts a second bounded transaction and revalidates exact owner epoch/map,
actual DND/quiet schedule, global and recipient generations/digests, current
human identity/session and same current lease, current library ACL/space/team
and task/comment locks, exact live unread source row with matching timestamp
and current mention, exact persisted reservation digest/times. After DB
clock freshness and the second current policy decision it allows only one
private caller-supplied synchronous bounded write, with owner/ACL/source
locks still held (250ms max and never later than signed expiry). The actual
transport implementation must respect this context, never queue past it.
There is no success inference from a permit or a return from transport
write. Browser DOM insertion is separate and cannot be made atomic with DB
locks; the maximum permit validity bounds in-flight work. No retry on
uncertain outcome and no receipt is written.

Focused hosted gates:
- go test ./internal/auth -run 'TestWorkspaceAlertSourceAfterCommitReview|TestWorkspaceAlertRequiresUnreadCurrentInboxVisibility'
- Separate fresh marked owner exact73 fixture, empty accounts and epochs,
  owner role phara, local Unix socket, DB comment
  'phara-workspace-alert-source-synthetic-fixture'; run only
  PHARA_WORKSPACE_ALERT_SOURCE_PG_FIXTURE=1 go test ./internal/auth -run '^TestWorkspaceAlertCommentSourceActualPostgresReview$' -count=1
  actual insert/rollback/commit, no unchanged/remove emission, re-add rotates
  ID, stale timestamp/read/ACL/revoked visibility deny.
- After actual authenticated transport is implemented: isolated full paired
  73/13 epoch/lease and real browser for admission and current write
  acceptance, DND/quiet/ACL/read/session revocation between reservation and
  write, expiry, loss/unknown outcome, no replay and no inbox count changes.
  The current seam is not an ordinary event consumer or worker.

Durable ACK is NOT claimed by this slice. Current exact 73 contains only
the positive reservation; do not insert invented receipts into fence/outbox
tables. A separate proposed M074 needs a durable immutable in-app transport
attempt row bound by composite FK (dispatch ID and exact reservation digest,
scope/incarnation/epoch and surface in-app), recipient/session ID+epoch,
lease/connection digest, independently generated unguessable challenge
digest, signed permit digest, exact bounded expiry. Burn attempt before
write; use a one-way terminal state (unconfirmed or actual DOM-inserted),
CAS from the sole attempted row only on same authenticated connection /
challenge and matching exact permit digest; persist canonical verified ACK
digest and DB receive time, exact replay idempotent and no replay across
epoch/session/dispatch; no human-read or message-delivered claim. Atomic
rollback and uncertain commit, old-writes locked, no history/permission
alteration, malformed/foreign/replayed ACK, revoked session, expired attempt,
and restore/catalogue measurement require actual separate M074 fixture.
No DDL or measurement is provided here: the actual private ACK/challenge
wire and revocation boundary must first be reviewed; never change the
approved 73/13 manifest as a shortcut.
