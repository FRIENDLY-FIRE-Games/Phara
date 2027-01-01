# Workspace optional alert renderer review — exact 73/13

The ordinary Workspace implementation in `web/src/task-notifications.ts`
only has a badge, inbox list/popover, and explicit read/navigation. Its count
poll is not a fresh event source or an alert and must not be suppressed,
replayed, or treated as receipt. There is no ordinary foreground toast,
browser Notification, or push producer for this surface.

This candidate leaves all ordinary code, ACLs, schema, deployment and startup
unchanged. It adds a review-only canonical wire wrapper around the existing
actual fresh unread row / current policy / presence lease / one-shot owner
reservation. The exact signed bytes are transmitted unchanged in base64.
A separate authenticated connection admission must independently pin the
receiver binding and distinct owner alert public key (not learn either from
a permit/envelope). The current presence HTTP reply only exposes an opaque
handle; it does not yet admit this connection or return the binding/key.

The dormant browser module validates strict UTF-8/JSON canonical framing,
domain, independently pinned Ed25519 key, signature, receiver digest,
dispatch ID, event identity, 1s permit/2s event age, same account/scope/epoch/
lease/session and live foreground binding, then performs one actual DOM
insertion (generic task/document notice, without leaking any inbox title).
It emits one typed DOM-insertion acknowledgement through that same private
connection callback after checking connected/visible geometry; failure of
ACK is unknown, never retried. Expired, replayed, wrong binding/key/
server scope, hidden or stale connection, and unknown input deny.
Aborting or disposing clears visible elements. The inbox list, unread badge,
read events, delivery receipts, native notifications and calls are untouched.
DOM insertion does not mean paint, accessibility output, human observation,
a delivered message, or durable receipt. This module does not claim them.

Remaining prerequisites before any activation:
- Trusted transactional post-commit source for newly inserted notification
  row IDs (not scanning/polling historical unread lists), current authoritative
  connection admission and owner authenticated transport that pins the
  actual lease/recipient/scope/generations and key. Handle lease rotation
  without reusing stale identity or event. Server must enforce fresh policy
  at dispatch on the actual owner clock/locks; renderer expiry is a
  conservative extra check, not a policy lock during network/DOM latency.
- Current 73/13 exact schema records positive owner reservation only:
  `phara_quiet_prospective_permit_epochs` has no actual renderer receipt or
  ACK columns. A separate exact review migration/ledger and same-connection
  verified ACK handler is required for durable idempotency and authoritative
  receipt (current reservation must not be relabelled as delivered). No fake
  receipt is written. For unknown outcome deny replay, preserve inbox.
- Actual paired PG + authenticated browser transport timing/revocation/
  DND/quiet policy/ACK integration test after these dependencies are present.
  In particular a policy change between signed permit issuance and DOM
  insertion cannot be made atomically with a browser, so the final explicit
  dispatch boundary and allowable in-flight semantics require review.

Local focused check:
`web`: exact lockfile TypeScript `tsc --noEmit`.
`deploy/load`: `node workspace-alert-renderer-review.mjs` with
`PHARA_LOAD_BROWSER` pointing to installed Edge/Chromium. It builds the
actual review-only renderer and opens a localhost synthetic browser fixture;
uses actual WebCrypto Ed25519 and DOM, exact wire canonical fields, no actual
server credentials/state. Tests successful task/document insertion + exact
ACK digest/identity, tamper, wrong signer/scope/recipient/binding, expiry,
replay, hidden/stale session, abort, ACK error/no retry, inbox unchanged.
Go wrapper and full PG test remain hosted build gates.
