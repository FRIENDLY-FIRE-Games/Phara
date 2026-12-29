# Private Messenger actual live identity/TLS → test-only native provider

This successor uses the existing real isolated identity+Messenger Stores test,
plus a distinct one-message TLS fixture. No deployed gateway/route, schema,
client app, native production cache, offline permission or backup is changed.
No existing task/document fixture wire shape, envelope markers, trust/pipe
or FIFO guards are relaxed.

## Exact current receipt

The server creates a new ordinary private channel, establishes a real
membership, and sends a fresh canonical single unformatted paragraph (one
actual sequence-1 message). It never reproduces inaccessible/deleted/hidden
history. The one-off TLS listener binds literal 127.0.0.1, generates an
independent per-run ECDSA/IP-SAN cert, TLS 1.2+, and hands only the specific
test certificate, exact cookie, canonical server scope, native profile/tab,
account, channel/message UUIDs and current version to the existing bounded
host transport. The host request has one exact origin/account/cookie,
method/path/host/TLS/JSON/nonce, with exact object and no extra fields or
caller capability. The handler mints an actual current capability from the
existing PlatformFacade ticket endpoint for that cookie (the identity
reader uses the actual fixture public TLS origin); the existing
RemoteIdentity client accesses actual introspection on a separate internal
loopback HTTP service with its real restricted identity DB role, then the
existing current member/channel and actionVisible checks on the independent
Messenger DB. No token supplied by renderer/no credential on disk. Existing
service protocol is private loopback HTTP; this is not a deployed Caddy/TLS
or native runtime integration.

Each enrollment reads current content from the existing Store MessageByID
after receipt admission, checks the exact canonical message vector and digest,
and independently reinspects current receipt before transmitting bytes. Every
inspection independently checks actual live origin/session/actor and current
channel membership/visibility; same actual member ID and join instant bind
into a deterministic nonsecret UUID lineage alias together with the fixture
incarnation, actor, scope and channel. Current account context revision is
the authority epoch. A separate UUID alias is derived from the genuine
session binding, never raw session ID/cookie. Receipt max 50s, never beyond
initial actually verified signed capability expiry; the wire field
sessionExpiresAt denotes that **conservative signed capability bound**, not
the longer actual web-session expiry. All subsequent requests mint fresh
tickets and require coverage of the original bound. Prior 10s receipt model
and actual separate current identity/membership tests are unchanged.

Nine exact proof requests across five separate native process modes: write
(enroll/inspect), read (inspect/inspect), revoke (first actual valid inspect
then second denial after decrypt), fresh write (enroll/inspect), expired
(denied before unwrap). At first revoke observation, actual PostgreSQL web
session expiry update advances the immutable current session's epoch through
existing trigger; a fresh ticket has a strictly newer epoch, fixture lineage
also changes. The next fresh receipt observation must deny and clear the old
receipt; native purges plaintext/owned encrypted file, with no release.
The same authenticated cookie can obtain new current session evidence and
re-enroll the still-authorized private message. Finally the fixture's actual
stored in-memory receipt is explicitly expired; no stale read or unwrap.
The previous separately executed genuine identity test also proves actual
member removal/rejoin denies old private history and actual webhook revoke
propagation. Rejoin is deliberately not substituted for this native revoke
scenario: it would make this old target permanently invisible and contradict
the fresh re-enrollment case.

## Providers and validation

- Distinct message UUID target key and canonical text/sequence, dedicated
  fixture envelope marker and exact owned DPAPI fixture directory; Android
  test-only target AAD uses channel/message UUIDs, distinct magic, app-private
  directory and nonexportable test alias. Prior task/document AAD/canonical
  vector/envelope are unchanged. Existing guarded same-user PID pipe
  and app-private FIFO/reverse/descriptor pin remain the only input paths.
  Actual hosted mode requires all five native process identities verified by
  the existing runners and all nine calls, plus five pipe completions or
  five Android stage markers. Only sanitized fixed markers may be logged.
- Local actual fresh isolated PG17 two-DB loopback 55819, actual
  cookie/TLS/introspection/store/receipt, ordinary Node **synthetic protector**
  only: all nine requests, exact canonical bytes, live session epoch revoke
  and expiry, PASS 0.552s; actual existing live identity test also passed.
  Exact owned PostgreSQL stopped/status3, port rebound, owned directory
  removed. Node focused suites 9/9, cached SDK36 Java compilation and JVM
  fixtures 6/6 PASS; no actual Electron/DPAPI/Android provider on user PC.
- Existing dedicated hosted Linux proof and actual Windows DPAPI / Android
  API28 and 33 now create two exact fresh guarded synthetic databases in the
  same owned cluster after their prior workspace proofs. The message-specific
  marker is mandatory; actual native message provider results are pending
  hosted runs, not implied by synthetic Node or past task/document success.

Durable recovery incarnation remains blocked as described in
[the recovery fence contract](client-cache-recovery-incarnation-contract.md).
No production cache activation or assumption of offline authorization.

## Current-main successor: actual message hide and attachment admission

After aligning the exact PR139 candidate with main (identity schema v67,
Messenger attachments), the hosted proof exercises 13 exact requests across
seven distinct native processes. The previous five modes remain unchanged.
After the expiry purge, a fresh authorized write and second revoke mode
commit an actual reader-only HideMessage transaction after the first receipt
and before the second observation. The ordinary reader MessageByID returns
not found, the owner can still read, the live session epoch remains unchanged,
and the old receipt is cleared. The real provider must purge after unwrap
without release. A separate actual authorized attachment send is checked
through the current reader MessageByID path and denied by narrow receipt
admission: do not flatten even its plain text into a supposedly complete
snapshot. The exact marker is required by Linux/Windows/Android harnesses.
The fixture uses no production data, schema changes, deployment or cache
activation. Current-main hosted Go/PG and native-provider CI are required;
local Node-focused native tests (21/21), pure web cache tests (26/26) and script syntax checks pass.
The recovery anchor and actual packaged-client cold-start gates remain.
