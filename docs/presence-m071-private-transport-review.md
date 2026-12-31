# Scoped ordinary presence M071/9 transport review

This source remains dormant. It does not activate the existing direct listener,
members listener, any public endpoint, any credentials, or the compiled startup
approvals. Existing self presence is unchanged. No client capability is inferred
from an environment flag: the server and Messenger each require independent,
current and signed private group readiness, in addition to the direct proof.
The group proof uses a separate derived MAC domain and distinct request headers.
No ordinary DND or @here policy is enabled.

## Narrow acceptance

The tagged fixture TestPresenceM071PrivateTransport creates ephemeral Ed25519
TLS material entirely inside the disposable process, with explicit serverAuth
DNS app, clientAuth, independent pinned leaf identities and verified TLS 1.3.
It uses current registered M071 normal migrator/checkSchema and exact M009
Messenger store in two empty separate PG clusters, the actual private owner
HTTP listener on loopback and real consumer HTTP request. The test deliberately
uses the real owner PlatformFacade handler in process for current identity;
it does not assert an independently deployed platform-role transport test.
Group proofs check scope, roster version/ID final recheck, bounded size,
replay and expiry, stale lease and current viewer revocation. Group rows never
contain last-online. DM selected pair alone can receive a known checkpoint;
unobserved is not offline. Group and DM are not global broadcast endpoints.

The selected members panel only renders known fresh status from the currently
authorized exact roster. It clears on scope/account/visibility/expiry change.
Explicit selection or refresh only; this does not implement continuous live
presence refresh or imply that unavailable status means offline.

## One actual synthetic gate required

Use a fresh GitHub-hosted Linux x86_64 runner only. The dedicated workflow .github/workflows/presence-m071-transport-review.yml may run on the exact review branch push or manual event only; it is not an ordinary PR/main gate and must not be merged as-is. No run has been authorized by this source. Stage the two exact public Go/PG
image pins in deploy/load/presence-m071-transport-review.sh and verify their
RepoDigests and platform. Warm dependencies using the exact reviewed go.sum
and pinned Go image as normal existing isolated fixture preparation; no private
module repositories/credentials. Place GOMODCACHE and GOCACHE in separate
runner-owned private directories under RUNNER_TEMP, outside checkout. The
actual gate uses these caches offline (module cache readonly), source readonly,
nonroot user and zero caps, two distinct internal bridge networks, no published
ports, no default route, exact disposable PostgreSQL roles/databases, no live
mounts, no external listener. Run exactly once after separate review:

    PHARA_PRESENCE_M071_SYNTHETIC_RUN=1 \
    PHARA_PRESENCE_M071_EXPECTED_SHA="$(git rev-parse HEAD)" \
    PHARA_PRESENCE_M071_GOMODCACHE="$RUNNER_TEMP/presence-mod" \
    PHARA_PRESENCE_M071_GOCACHE="$RUNNER_TEMP/presence-build" \
      bash deploy/load/presence-m071-transport-review.sh

The final result requires real tagged fixture PASS, exact Messenger9 ACL t,
exact catalog pin and zero labelled resources after cleanup. Failure means
no positive transport acceptance; preserve reason, inspect before retry. This
is not a WAN/network accessibility check and is not an ordinary CI replacement.
No real fixture run has yet occurred. Native offline tagged test compilation,
focused MAC/decoder/transport/default-off tests and strict TypeScript compile
are preliminary source evidence only.

## Deployment prerequisites (not part of this source)

After actual positive scoped gate, separately review the existing
ordinary-presence-private-startup.md dedicated internal app/Messenger-only
network, exact root-private CA/client/server/independent directional key
installation, existing owner schema/current authenticated session checks,
positive direct and members readiness, and controlled explicit flag enablement.
Then compile approvals can be considered; they are false here. No new public
port, no new migration for this basic Available/Away/offline projection,
no automatic grant to unrelated users. Actual global DND, generalized
notifications and continuous subscriptions remain separate gated work.
