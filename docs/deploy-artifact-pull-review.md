# VPS exact official artifact pull (dormant review)

Current full transfer uses GitHub-hosted runner -> home-server SSH. At the observed
throughput, 240 MB can exceed the existing 30-minute deploy job time budget.
Changing compression or adding retries does not establish a faster connection.
Existing archive delta should remain its own capability and is still preferred
for warm unchanged bytes. Its cold path still moves the entire archive.

GitHub documents the exact artifact ZIP API as a 302 to a URL expiring after
one minute: https://docs.github.com/en/rest/actions/artifacts .
Its runner networking documentation lists *.blob.core.windows.net for artifact
traffic: https://docs.github.com/en/actions/reference/runners/github-hosted-runners .
These are architecture references, not proof of the actual Phara archive redirect,
SAS shape, server egress, or transfer speed.

## Prototype, no workflow or VPS behavior changed

The reviewed helper has two disjoint operations:

* issue: after the existing runner provenance and zip/member verification,
  derive the URL from a single authenticated API request to the fixed repository
  and exact artifact ID. Never follow that HTTP response. Existing actions:read
  token stays in the runner process; only the one-blob capability may be sent.
  The size must come from the already-verified GitHub metadata.
* prepare: receive the envelope only over pinned authenticated SSH stdin, not
  remote argv, shell interpolation, environment, runner GITHUB_OUTPUT, process
  command line or logs. Validate the private owned stage and source-bound exact
  receipt hash, exact artifact ID, direct verified TLS and strict provider URL
  constraints. No redirect, proxy, token, or credentials on the blob request;
  explicit system CA bundle, read-only blob SAS, HTTPS, fresh issued time and
  short signed expiry. Download length/time are bounded. Hash the entire original
  ZIP to the exact receipt digest. Extract only two expected regular unique
  entries, with independent exact compressed archive sizes and hashes. The
  original verifier checks both again. No Docker or deployment operations.

This deliberately accepts only a narrowly understood Azure blob SAS shape
(HTTPS, exact suffix, no userinfo/port/fragment, sp=r, sr=b, spr=https, expiry
no more than 90 seconds ahead). Rejection is expected if the real provider
returns different fields or expiry. Never loosen this merely to make a run green.
The helper intentionally does NOT claim a generated URL is a true single-use
token; it remains a short-lived single-payload bearer capability until expiry.

## Required integration/acceptance, separately reviewed

1. Confirm real official artifact redirect from an isolated test artifact,
   without printing URL, query, token, or headers; report ONLY allowed-host,
   exact permission, expiry and expected ZIP integrity result. Confirm server
   egress separately against a non-production harmless test artifact and measure
   it against SSH; no production credential exposure or transfer yet.
2. Keep the existing fresh-runner provenance, download, ZIP digest, both
   member digests and complete image identity receipt derivation. A second
   API ZIP redirect is issued just before use. Send source files and pinned
   receipt first, stage at the existing private /opt/phara/.release.XXXXXXXX
   path. Pass envelope directly to SSH over stdin, never a secret file on
   remote disk. Never use public runner output variables for it.
3. Before any real deployment, enforce current-main on runner again; remote
   existing vps.sh obtains and validates original deployment mutex and
   applies all current transition/state/Voice/Presence/schema/health guards.
   No new path may execute deploy independently or skip original vps checks.
   Keep the signed URL absent from all durable state and diagnostics; require
   exact cleanup acknowledgment for private temporary stage and verify adequate
   disk beyond normal recovery. Handle signals and SSH disconnect uncertainty.
4. Integration must classify failures: fallback to original transfer only
   after a positive prewrite cleanup acknowledgment for bounded transport
   unavailability; never fallback automatically after source/receipt/digest
   refusal, unknown SSH exit or any possible deployment. Current helper has
   one fail-closed exit only: no automatic fallback or production integration.
5. The existing job timeout is independent. A future source-only increase
   from 30 minutes can avoid a premature timeout for slow full transfers but
   does not itself make any transfer faster. No protected workflow settings
   have been changed by this review.

Local tests use synthetic URL and mocked connections exclusively. They cover
host/scheme/read permission/expiry, no bearer token on fetch, exact artifact
API identity and no redirect, exact ZIP byte count/digest, and refusal of
unexpected members, symlinks and hashes. No external URL, network secrets,
actual signed capability, live server, or production artifacts are accessed.
