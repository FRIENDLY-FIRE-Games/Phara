# Scoped Presence/ordinary Voice combined runtime proof

This product-source candidate preserves all ordinary private Presence startup
approval constants as false and `APPROVED=False` in the managed host adapter.
The review overlay is not in ordinary Compose invocations. No actual keys,
configuration, activation or host transition are included. The separate
synthetic-only fixture code and dedicated workflow are deliberately excluded.
The ordinary deploy archive is extended only with the four fixed reviewed
Presence source/overlay files, not private credentials or fixture assets.

## Observed isolated evidence

* Dedicated hosted run [52882801386](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52882801386)
  at `745bfbd45f499bdd46813b14e96e1a08d3a68f014b2ea04dc77d2ca0a258c631`
  verified actual registered M072/M010 scoped owner/Messenger mTLS with
  DM last-seen and group no per-user timestamps; current membership, pin,
  scope, expiry, overflow and revocation enforcement. Exact cleanup.
* Dedicated hosted run [52891289905](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52891289905)
  job 163743640753 at `9bb51cab4cad45d3a70d82b7a2376534693cd729c320aa5d370a842cec1e4474`
  (2026-12-31 03:09:08 UTC, 2m45s), actual registered 72/10 private
  processes, different immutable synthetic release images, actual Compose
  recreation, SFU, PostgreSQL, Platform, Caddy, scoped Presence/mTLS and
  current authenticated Voice/Presence capabilities. Old active -> normalized
  Voice only -> target1 text -> Voice -> Presence success. Target2 text/Voice
  success and intentionally wrong owner pin rejected; actual Compose failed,
  container stopped with nonzero exit, wrong exact read-only pin mount, exact
  constructor projection refusal. Same target2 image recovered with Presence
  disabled and Voice available; fixed durable service anchors and synthetic
  account/session/navigation data unchanged. No older artifact restored.
  Exact synthetic cleanup containers=0 networks=0.

The initial failed fixture's implicit Docker IPAM did not match the strict
parser's required gateway. Explicit first usable `/29` address fixed it while
retaining internal-only, no-default-route, network member and address checks.
The reviewed product renderer now requires that exact gateway derived by
`enabled_env_receipt`; the contract independently recomputes it from the
validated subnet. There is no trust in an arbitrary operator gateway value.

The wrong-pin attempt also exposed a real Messenger startup cleanup deadlock:
its LISTEN worker borrowed a pool connection before private Presence startup,
then a synchronous pool close awaited that connection while the parent context
remained live. The run-scoped child cancel-before-close product fix
`fa90c759069b023a9aabb4c0b800eec5940bb901741a3eb4592dcae8ddf0dbda`
was independently unit-tested, and the final actual fixture verified the
previously blocked wrong-pin failure and recovery with no weakened guards.

## Remaining limits, not activation approval

This is actual isolated runtime/Compose and candidate network-parser proof,
not execution of the literal production Host/FD9/public ingress/official
artifact lifecycle, not real public WAN/media/device testing, and not approval
to provision credentials or enable any feature. The real host operator must
separately review exact current stage/artifact identity, original deployment
mutex, root-private TLS and keys, collision-checked subnet/derived gateway,
current schema/roles/scope and open incarnation, actual site and voice health,
managed marker/source pins and fail-safe same-target recovery. Ordinary releases
without a Presence marker retain the original OFF behavior. No audience/DND,
global mention or independent new public listener is enabled here.
