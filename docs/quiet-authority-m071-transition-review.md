# DND / quiet hours after the registered M071 baseline — review only

Current live model is Workspace71/Messenger9. M070 is the actual self presence
owner (Available/manual Away; automatic away/offline are derived). Its current
ordinary startup, exact M071 catalog guard and menu remain unchanged. Global
DND is not enabled. The ordinary Messenger voice-only preference is separate;
its focused stale-ring fix is a separate release candidate, not included here.

## Real delivery inventory and scope

- Workspace tasks/documents use `phara_visible_*_notifications` inbox rows and
  `GET /api/content-notifications`. Rows, unread counts, mark-read and existing
  ACLs are retained. The current source has no separate Workspace OS push or
  automatic toast consumer to fence. Never suppress rows or rewrite read state.
- Messenger chat/DM uses durable channel events, receipt ranges and unread
  navigation. DND is not a membership or message visibility rule. No native OS
  push, browser Notification API or direct-call invitation delivery exists in
  this baseline. Do not invent a delivery claim or hide unread badges.
- Existing real optional voice delivery is the targeted voice-social signal
  (notice and optional local tone) to an already connected participant. A
  current call/media, reaction, or explicit voice join must never be interrupted.
- Special typed @all/@here and optional in-app mention adapter are reviewed
  source only; ordinary parser/worker/socket and capability remain OFF. Future
  @here selects only authoritative derived Online, excluding Away/DND/offline.
- Any mandatory security/audit notice is outside optional delivery policy.

## One authority; no optimistic global toggle

Reuse the previously reviewed owner-only schedule and effective-generation
protocol. Personal mode is the M070 choice and availability revision, not a
second local DND boolean; the proposal retains its Available/Away constraint
until an approved effective consumer lifecycle is ready. `quietAt` uses IANA
wall-clock timezone and half-open minute boundaries (overnight, repeated/missing
DST minutes). A voluntary DND denies all optional alerts and new ring signals;
quiet-hours and existing recipient opt-outs also deny. Unknown or invalid
scope, session/epoch, authority revision, policy generation, schedule, or
receiver cannot grant. Existing membership/ring/ignore checks still apply.

Personal schedule CAS takes exact owner/current human session and policy
revision; mandatory administration uses the existing fresh step-up replay/audit
primitive. No raw schedule or credential crosses to Messenger. No account
policy is guessed from browser presence or registry defaults. Owner effective
revision and durable outbox are recorded together, with receiver one-use
reserve/consume/claim and generation fencing. Private signed request/receipt
binds recipient session/epoch, exact connection lease, scope/incarnation and
short expiry. User-facing sender response remains opaque. The old receiver is
sealed before local notice/tone stop ACK; disconnected/unknown receivers are
unconfirmed, never fabricated success. No promise of physical-device silence or
cross-database atomic delivery of an already emitted packet.

This review imports the verified dormant implementation rather than inventing
another owner store. Its constructors still have no compiled manifest/lifecycle
pin, ordinary startup has no provider caller and capability is not advertised.
The current app:8443 private listener has an explicit future-only finite route
composition: effective audience replaces rather than duplicates the ordinary
audience route, direct peer SPKI and purpose-specific keys are separate. It
cannot mount on schema71 or without actual reviewed lifecycle readiness. The
actual v2 ring notice/tone receiver stop implementation is present but no normal
UI supplies the review option. The ordinary e0c99 ring fence is independent and
must be preserved when a future review branch merges it.

## Migration and rollback gates (unregistered proposal)

1. Measure the exact new owner and Messenger catalog/ACL on disposable ordinary
   owners after current 71/9. The four proposed SQL files remain unnumbered;
   future sequence is Workspace >=72 / Messenger >=10, actual numbering only
   after source registry review. They guard current exact predecessors and do
   not insert a ledger row or widen the M070 mode check. No PlatformReader grant.
2. The complete owner inventory includes existing M070 eleven plus quiet policy,
   personal preferences, protected action/revision, durable fence/outbox/permit,
   optional intent/current socket/receiver and replay tables. Messenger adds
   exact receiver/fence/nonce/lease/expected ACK and optional intent/dispatch
   tables. Do not infer catalog pins from live or use old69/71 measurement.
   Mandatory notification flags can disable only; explicit initialized policy
   and complete recipient flags are required, not fallback allowing defaults.
3. Prepare one exact paired backup compatibility proof for both domains, current
   71/9 old helpers and future target-only helpers. Retain all Board14 durables,
   M066/M068/M069 ACLs, Presence checkpoint/catalog/choices/replay evidence and
   current chat/unread. Retain personal/mandatory quiet policy and preference
   revisions; retire old permits/actions/outbox/ACK state, new retired/rebound
   incarnation, exclude volatile activity/leases/handles/socket bindings, no
   stale delivery/old device auto-resume. Exact old binary/helper refuse future
   ledgers. Measure catalog/ACL/default grants and encrypted separate restore.
4. Provision actual dedicated internal app+Messenger network, separately
   verified TLS peer certs and independent directional keys (no host publish,
   no browser forwarding). Install only finite private worker/ring/fanout paths,
   supervised worker and actual receiver/current session negotiation. Require
   genuine all-purpose readiness, recovery epoch reconciliation and bounded
   ACK/timeout proof before allowing DND mode or exposing quiet-hours UI. A
   failed/unknown route must suppress optional delivery, not fall back to v1.
5. Only the approved grouped release may widen the exact M070 choice CHECK to
   include DND, update compiled schema/readiness/catalog pins and expose the
   owner current-session schedule/menu capability. No new silent allow default,
   no partial global claim. Ordinary notification/call surfaces that don't
   exist remain OFF. The later activation needs actual account/menu + voice
   recipient acceptance, two concurrent recipient devices, revoke/ABA/clock
   boundary and recovery; previous synthetic proof is not a live-device claim.
6. Before first SQL, exact old verified pair and old runtime may be restored
   on pre-write failure. After any numbered SQL dispatch, no old binary behind
   new schema or blind rollback; preserve old whole cluster/archives, use
   sticky target-only recovery and explicit paired restore decision. Follow the
   already registered schema maintenance runner and produce exact target proof.

No production migration, schema pin change, route activation, real notification
or media execution is included in this branch.
