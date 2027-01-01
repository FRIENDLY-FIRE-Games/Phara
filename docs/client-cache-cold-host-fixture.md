# Cold private host adapter: dormant restore-only fixture

Test-only separate successor of exact PR179
`56c995e7d7b6921c76b75008726dd1c5222faa0a163d75bf91fa7b631b77b496`
(12/12 hosted green). No production route, account, state, schema, cache
activation, native package/main/preload/IPC import, trust or signing changes.
The separate local packaged-privacy review commit 1457990f describes existing
installed Windows TLS CurrentUser certificate timeout and Android Conscrypt APEX
root-store blocker, actual package/device acceptance and external authority
requirements. These blockers are not bypassed by this fixture.

## Narrow host-only contract

`client-cache-cold-host-fixture.cjs` is unimported by ordinary native app.
`createColdPrivateFixtureHost` defaults OFF and has a single restore-only
operation on exactly one selected synthetic message/task/document; zero
guest-supplied arguments, no public renderer IPC, arbitrary URL/path, proof
or key. Existing real desktop `verifyGuest` and `getSessionCookie` functions
check actual-semantics frame and host-only secure cookie in a synthetic
WebContents/session/registry graph. Exact origin including port, registered
profile/tab, account hint, active selection/root location, explicit deep
links excluded, current host session and generation checked around async
work. The account hint is not authority: the independently verified live
receipt must match selected cookie, scope/server instance/profile/tab,
actual account/session binding/epoch/expiry, exact selected target/version
and current permission/digest before vault access.

Three **distinct fixture-host adapter callbacks**, never guest supplied:

- fresh challenge-correlated independent witness must supply exact ACTIVE
  scope, incarnation, monotone generation, both distinct service lineages,
  attempt; pending/unknown/malformed/foreign witness denied;
- freshly observed both exact independent service echoes must match all
  fields and correct services, no missing/old/mixed/swapped echo;
- live exact receipt callback must independently authorize current session
  and target, correlate fresh challenge, and match the current recovery
  tuple. A synthetic callback here is not a real trusted server protocol or
  independently non-rollback witness. Actual PG/TLS provider and recovery
  fixture results from prior drafts remain separate, not an end-to-end
  production authorization chain.

Before reading the encrypted file or calling provider unwrap, require all
three observations plus pinned exact cookie and monotonic lifecycle fence.
After storage read recheck cookie/context, verify old ciphertext only
against current exact proof **and entire recovery tuple bound into AEAD
associated data** (including incarnation/generation/lineages/attempt).
Exclusive new `private-cold-recovery-fixture-v1` envelope marker,
bounded canonical encoding, no plaintext scope/digest/text or generic
metadata fallback. Same object/digest/numeric epoch under another recovery
incarnation cannot authenticate old ciphertext; a valid current proof may
allow unwrap attempt, but wrong AAD fails before private snapshot release.
Fixture-only seeding helper seals a previously verified synthetic vector
with existing shared crypto core; not a new remember/enrollment/IPC route.
Attachment/rich/unknown fields are rejected by narrow canonical encoder;
actual attachment admission denial was separately proved by PR169/179.

After unwrap/AEAD, recheck current cookie/frame/generation and independently
obtain a second fresh challenge, witness, both echoes, live proof;
all canonical tuples, current scope and expiry/time continuity must match.
Return only the exact decoded snapshot to this test-only trusted host, no
actual renderer delivery. Lost/rotated cookie during read/unwrap, unknown/
expired proof, postcheck changes, explicit definitive denial, old lineage,
logout/cancellation or stale completion cannot release. Explicit trusted
host invalidation synchronously closes generation, aborts pending and
purges exact disposable owner once the operation finishes; known denial
and failed post-access checks purge. Pre-access unavailable/malformed/expired
authority refuses without opening the vault (no claim of physical erase).
Best-effort wipe mutable buffers. No production storage, real logout,
provider or filesystem guarantees beyond the existing test-only storage
fixture. The future actual host must synchronously recheck generation again
immediately before actual IPC reply and implement lifecycle/cleanup on real
partition, account, server and view changes.

## Local and hosted verification

35/35 focused Node tests passed locally, including 8 new cold host cases
(actual AES-GCM under synthetic protector) and former host/private receipt
regressions. Fixed exact disabled/absent adapter, explicit route, foreign
frame/port, legacy profile, excess payload, missing/pending/old witness,
mismatched echo, wrong account/server and expiry reject before read/unwrap.
Positive exact proof returns current synthetic snapshot only after second
check; current proof with changed recovery tuple fails authenticated
encryption and purges; denied/attachment, revoked or lost witness after
unwrap, identity/cookie rotation including while unwrap waits, monotonic
rollback and late cancellation reject. Package allowlist and normal
main/preload import exclusion asserted. Node syntax and git diff check PASS.

Dedicated existing hosted Windows no-window DPAPI process smoke adds an
independent known owned message-fixture directory and distinct cold envelope
in its disposable runner temp/profile only. First actual Electron provider
process writes encrypted synthetic record. Second distinct process must
deny absent witness before storage read/unwrap, then positive exact
synthetic proof using actual native safeStorage unwrap, then independently
denied post-unwrap with exact owned purge. Mandatory fixed PASS-write and
PASS-read marker, no ordinary package/UI, no Windows personal PC. This is
a real protected native provider test with **synthetic authority only**,
not installed signed packaged app acceptance or real external witness.
Hosted exact-head results pending.

## Remaining gates

No actual producer of this full current recovery receipt, external
independent monotonic witness, dual DB echo privileges or restored
privacy-history proof in production. No actual Windows production
main/preload/IPC or Android Activity/WebView cache route. No actual signed
packaged TLS acceptance (existing #158/#140 fail closed), stable signer/
updater trust, physical device, real protected store integration or UI
first-paint/performance claim. No new service, plan, purchase, secrets,
backup, production route, schema or flag. Full host/VM rollback cannot be
solved by synthetic or same-host witness. Keep private persistent cache OFF
until independent authority and recovery/security, actual signed package
and device lifecycle/fresh proof/privacy acceptance are explicitly reviewed.
