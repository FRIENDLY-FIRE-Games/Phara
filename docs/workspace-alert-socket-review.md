# Private Workspace foreground alert socket review

On top of actual post-commit comment mention source d3f40e36. No current
ordinary Workspace WebSocket is available for this purpose (Messenger chat/
voice and Board live protocols are different authorities); no new startup
registration or ordinary protocol edits. A private, review-only Gorilla
handler factory now exists but remains unregistered.

The handler validates authenticated human Workspace cookie via existing
requireAccount, exact same Origin, method and absence of query. It issues a
fresh independent server socket identity and challenge and permits exactly
one canonical echo with current scope/account and opaque presence handle
in a WebSocket text message (never URL). It checks that handle against the
same actual authenticated cookie/session and current committed epoch/map/
lease through prior owner admission. A distinct pinned Ed25519 key signs
the exact actual receiver with this socket ID, challenge and bounded expiry.
The browser's independently trusted public key, expected active scope/
account and private handle are supplied by future composition, not learned
from the received frame or arbitrary user input. The browser verifies the
exact signed admission before consuming any attempt.

One trusted account-bound actual source selector (post-commit channel
composition still required) supplies a single source event. The existing
one-shot durable reservation and final locked dispatch revalidation remain
unchanged. The concrete write callback signs a domain-separated attempt
proof binding the socket, challenge, fresh one-use nonce, immutable signed
permit SHA-256, dispatch/receiver digest and expiry, then writes that actual
frame over the same Gorilla connection under the prior bounded live-policy
write deadline. No source/recipient from client frames. Browser uses actual
WebCrypto to validate independently pinned owner signature, challenge,
canonical proof, permit byte digest and exact related identities, then
invokes the existing actual DOM receiver. Only after connected visible DOM
insertion can the browser adapter issue an ACK with exact pending attempt,
nonce, dispatch, digest and actual receiver connection. Server accepts at
most one matching canonical ACK on the actual same socket and before expiry;
any mismatch, decode/read failure, timeout or unknown outcome burns the
pending attempt. It rechecks owner actual scope/epoch/human/session/lease
before reporting transient same-socket assertion to private composition.
No durable receipt, read marking, delivered-message inference, attention
claim or default alert activation. Browser-reported insertion is not
cryptographic proof of a human looking at the screen; the authenticated
browser could lie. No ACK retry.

This is single-attempt, fail-closed, short-lived review code. Final
composition must bound global/per-recipient admission, wire the channel to
an actual account-selecting broker (no arbitrary source poll), pin owner
public key and provide the active ordinary same-origin presence handle,
lifecycle cancellation and isolated route/feature trust. Its source selector
must respect context cancellation. Current proof/permit expiry can deny a
slow or near-expired handshake/lease, intentionally losing optional alert
rather than allowing stale dispatch. Any socket session/lease renewal
requires fresh admission (no re-use). Same-socket verification and browser
DOM evidence do not make a cross-machine atomic policy boundary. No
registered socket or UI mount exists until actual paired authenticated
endpoint/browser/PG source, stale-policy/ACL/lease revocation and timing
checks pass. Durable M074 attempt/ACK ledger remains separate, no changes
to existing exact 73/13 schema or approved migration.

Local exact web lockfile TypeScript compile:
  node web/node_modules/typescript/bin/tsc --noEmit (from web: use node_modules path)
Local Edge focused:
  node deploy/load/workspace-alert-socket-review.mjs with PHARA_LOAD_BROWSER
  configured. Test compiles actual browser module; real WebCrypto Ed25519
  and DOM through Playwright's synthetic WebSocket route, separately signed
  admission/attempt/permit. Exact DOM ACK, invalid challenge/permit/signature/
  foreign admission or hidden receiver denied, account abort removes notice,
  inbox unchanged. No actual server authentication or DB claim.
Hosted Go:
  go test ./internal/auth -run '^TestWorkspaceAlertSocket(ExactPendingAck|ActualChallengeAck)Review$' -count=1
  Real TCP Gorilla socket challenge, signed admission and challenge-bound
  pending proof; synthetic actual source/receiver; exact and wrong nonce,
  wrong socket/dispatch/digest/challenge/connection, expired, replay; no
  actual DB/endpoint composition claim. Existing source fixtures remain
  separate and actual paired browser/PG still prerequisite.
