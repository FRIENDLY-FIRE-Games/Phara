# Workspace optional alert bounded source broker / foreground lease lifecycle

Review-only follow-on to 5afb3289, no registered route or ordinary UI mount.
Actual source d3f40e36 was verified on exact73 isolated PostgreSQL. This
slice composes the prior concrete source and socket, keeping the prior
ordinary no-source path when optional broker is absent.

Server:
- Explicit private pre-service factory prepares an immutable broker pointer
  and returns a handler + shutdown function. It never registers a handler
  or starts an ordinary worker. Normal constructors still leave it nil.
- Real comment mention mutation hook captures row identity only when the
  broker is configured; offers directly after successful commit. There is
  no global queue or old event poll, no history replay; missing/contended/
  full/unadmitted broker drops the optional alert without blocking ordinary
  response or changing inbox. Source remains explicit comment mentions only.
- Global maximum 64, one reservation per account before socket upgrade;
  arm only after actual current cookie/handle/lease/epoch admission and
  signed admission write. One fresh source per slot, at most one consumer;
  stale/future/foreign/overload denied, no source selection from browser.
  Release/shutdown removes exact slot, wakes wait and cancels in-flight
  socket context; stale release cannot affect newer registration.
- Independent challenge/echo/admission deadline 2 seconds, admitted
  foreground slot bounded by 15 seconds and real lease/session expiry.
  One reader owns post-admission socket input; close/malformed/early input
  cancels idle slot. Single write + one pending ACK still bounded by prior
  1-second permit/2-second event and actual policy locks/ACL/session/lease.
  The longer idle slot does NOT extend signed permit or ACK freshness.

Browser:
- Explicit review-only adapter consumes actual existing presence chrome
  currentHandle and optional confirmed lease observer (including successful
  heartbeat with unchanged status), independently trusted scoped owner key,
  current account/session identity, connected foreground host and lifecycle.
  Observer errors cannot reset ordinary presence; existing status listener
  untouched. No ordinary caller mounts this module and absent trust is inert.
- Fixed same-origin review path; current opaque handle only in same socket
  echo, no storage/query/user-supplied route. Re-arm on actual lease
  confirmation/explicit sync/foreground visibility only; abort/logout,
  invalidation, hidden page or dispose close old connection/clear DOM. No
  poll or retry timer, rapid reopen floor. One optional attempt per current
  lease confirmation; subsequent notifications before next confirmation
  may remain inbox-only. No claimed lossless alert service.
- Actual Edge fixture verifies real WebCrypto/DOM signed attempt after
  2.2 seconds (challenge already expired but explicit admitted proof current),
  invalid signatures/foreign/mismatch hidden failure. Actual presence bridge
  + lifecycle module synthetic owner transport tests absent trust, handle
  echo, unchanged-status lease renewal and identity invalidation/no retry.
  Existing presence connection/composition/menu Node tests unaffected.

Hosted Go focused gates:
  go test ./internal/auth -run '^TestWorkspaceAlert(BrokerBoundedSource|BrokerReleaseCancelsWait|SocketExactPendingAck|SocketActualChallengeAck|SourceAfterCommit|RequiresUnreadCurrentInboxVisibility)Review$' -count=1
  Note legacy source/visibility names are TestWorkspaceAlertRequiresUnreadCurrentInboxVisibility (without Review) and TestWorkspaceAlertSourceAfterCommitReview; include explicit exact names in runner.
  Re-run actual isolated73 source PostgreSQL fixture and verify actual
  composed broker offer following successful mutation if possible. No local
  Go installation/test claim.
  Existing exact actual source test verifies row INSERT/re-add/revocation;
  new broker tests verify direct committed-only publication, no history,
  bound, one exact slot/account, capacity, stale and foreign source, cancellation,
  replacement and shutdown.

Remaining activation gates:
  Actual paired authenticated server/browser PG fixture for complete route,
  current owner/key/manifest composition, real source and receiver, DND/quiet/
  ACL/read/session revocation around reservation and actual write, timing,
  lost/unknown outcome and live lifecycle. Distinct signed key pin and
  explicit trusted capability still need separately reviewed composition.
  Durable M074 attempt/ACK ledger remains separate: no label delivered,
  no read/unread change, no fabricated receipt, no DDL or approved pins
  changed. Ordinary inbox/messages/native/push/ring paths remain intact.
