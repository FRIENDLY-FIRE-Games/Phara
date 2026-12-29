# Actual installed test-only cold host package (draft)

Separate successor of PR193 exact
`cdb3e240014177bf2a23e5ce0b6342c7bcb5f81de5ac81579fcd53a73e3d064a`.
No ordinary app/main/preload/production IPC/ASAR inclusion, no production
flags, account/data, secrets, TLS or OS trust change, deployment or
purchase. Actual installed **fixture** package only; no signed production
client, public HTTPS login, actual authorized renderer/WebView cache route,
server authorization or independent external witness claimed.

## Exact artifact and process proof

The dedicated existing hosted Windows job uses pinned installed Electron
45.8.2 and electron-builder 26.18.0, ordinary locked dependencies and
disposable exact RUNNER_TEMP directory. Build only a separate flat staged
package with unique `games.friendlyfire.phara.coldcachefixture` app ID,
`PharaColdCacheFixture` product/EXE and fixture-specific main/preload,
local HTML, host helper, codec and limited transitive dependencies. No
normal Phara main/preload/registry profile, update system or signing
secret; no shortcut, per-machine installation, elevation, run-after-
finish or production installer. Configure existing installed Electron
distribution, explicit independent file allowlist and NSIS build, never
publish. Host environment guard refuses before any build/installation on
non-hosted/personal PC. Exact fresh temp root, no unrelated directory
cleanup. No network service, real user cookie or certificate needed in
runtime. Ordinary native package allowlist rejects test-only paths
and existing actual ASAR verifier fails if any cold fixture file leaks
into an ordinary package (its real ASAR regression runs in hosted CI).

Independent parent computes canonical bounded ephemeral Ed25519-signed
integrity manifest binding fresh nonce, exact installer, EXE, ASAR, each
allowlisted ASAR member size/hash, and entire unpacked runtime file tree.
Manifest signature and digest checked before exact bounded silent NSIS
install, then installed EXE/ASAR and all runtime files + staged member
content verified, disallow extra/symlink files or unknown content. The
only generated NSIS uninstaller is not a preinstall runtime member and
is never executed. No raw unsigned arbitrary package accepted.
This is **fixture manifest signing, NOT Windows Authenticode or stable
Phara update/release signing**; no ephemeral certificate/trust changes
or production release key. Package builder's ordinary test tools already
used in hosted CI. Reference [electron-builder v26 configuration](https://www.electron.build/v26/docs/configuration/)
and [NSIS](https://www.electron.build/v26/docs/nsis/).

The installed executable self-checks app.isPackaged, exact installed
path/ASAR, manifest signature+nonce and its own EXE/ASAR hashes; sets
disposable distinct user/session/log/crash paths synchronously before app
ready. Two distinct actual installed processes, challenge+PID correlated
exclusive bounded result file, not GUI stdout or stale markers.
No production IPC exists. In the actual hidden installed fixture
BrowserWindow local-file origin, fixture-specific sandboxed preload calls
the separate fixture-only IPC with zero args and with untrusted guest
args; both deny before synthetic authority, disk or DPAPI read/unwrap;
actual neutral local DOM verified, no private text returned. This is
actual untrusted file-origin renderer negative evidence, **not an
authorized HTTPS guest**. Deny navigation/new windows/permissions and
block any non-fixture web request. No certificate bypass, public server
or normal Phara UI. Positive authorized host operation uses the same
synthetic exact native frame/registry/cookie/receipt/witness callbacks
from PR193, not the actual file-origin renderer or real server. The first
installed binary process seeds actual DPAPI-encrypted fixture record.
Second cold process requires absent-witness denial before any encrypted
read/unwrap, exact synthetic fresh proof/ECHO/witness positive with real
DPAPI, delayed selection change denial before unwrap and exact purge,
then independent post-unwrap denial purge. Actual local DOM stays neutral
throughout this isolated fixture. Actual private output only exists as a
synthetic host-only returned DTO; no UI route to read it. Result markers
and distinct installed process PIDs are mandatory. Fixed phase-only
diagnostics and no raw data/key/cookie/log payload.

Exact owned temp subtree cleaned after installed processes exit. NSIS
creates only distinct fixture installer metadata in the disposable hosted
VM; do not invoke an unmanifested generated uninstaller or touch other
app entries. Hosted VM is discarded; no persistent local user profile or
ordinary app installation.

## Validation

Local Node contract/host suite 11/11 PASS, including ephemeral signature
tamper/wrong nonce/key, exact runtime file hash and extra-file denial,
ordinary allowlist and non-hosted launcher refusal; no local installer,
Electron launch or OS trust change. JS syntax and diff check passed.
Actual hosted NSIS package, native DPAPI installed processes, real file
renderer denial and real ASAR production-verifier test required; local
tests do not imply those pass. Existing separate #193 actual no-window
DPAPI and #179 actual PG recovery results remain independent.

## Remaining gates

Existing Windows #158 exact packaged TLS CurrentUser root import timeout,
Android #140 Conscrypt APEX active store fail-closed, and no production
receipt/host cache adapter/real external authority remain unresolved.
This fixture needs no TLS or network trust change and does not circumvent
those blockers. Actual installed **ordinary** Phara signed client login,
server receipt / exact two service echoes / independent monotonic witness,
actual selected native WebContents/Android WebView context and private
rendered cold-start lifecycle, real hardware/production recovery and
privacy-history/permissions remain mandatory. No production cache enablement
even on fully green fixture acceptance.
