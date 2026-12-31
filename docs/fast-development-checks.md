# Fast local Phara development checks without repeating release CI

Scope: development-only feedback, not a substitute for any required PR,
schema, recovery, release, signing or production check. Keep one coherent
candidate for compatible changes and run the complete hosted PR suite once
when ready to integrate. Continue unrelated work on separate isolated branches
while that approved candidate builds/deploys; never modify its tested tree.

## Observed bottleneck (2026-12-31, PR #228)

Actual successful checks job [163683675891](https://github.com/FRIENDLY-FIRE-Games/Phara/actions/runs/52873251756/job/163683675891)
ran approximately 16m10s. The encrypted recovery/migration/browser smoke step
was 646s (~67%), Compose contracts 103s, Go tests/vet 88s, release image build
54s. Separate Workspace restore ACL was 7m21s, native Android 1m43s, native
Windows 3m11s, voice variants 2m46s–2m57s, running in parallel. Native release
producer/publish work was correctly skipped for the PR, and release-only
retry provenance remains mandatory.

The repeated `npm ci` in the same checks job is **not** the meaningful
bottleneck: the second load install took 307ms and web install 3s; system
browser was already available. Replacing clean reinstall with a full integrity
snapshot could cost as much and change test isolation. Leave the existing
required CI intact. The long recovery step has shared stateful fixtures and
must not be split/reordered/parallelized without separate independence proof.

## Short local loop

1. Work in a separate clean checkout of exact current main; identify changed
   files, relevant unit tests and exact dependency lock before editing. Keep
   changes and temporary caches under the project, never a drive root.
2. During editing, run only the directly affected unit selector in its package
   or test file; if a change crosses a contract, run the dependent package or
   boundary test too. Run `git diff --check` and inspect the actual diff.
3. For each tested checkpoint record the exact commit/tree, base commit,
   command/test selector, tool versions, result and any skipped fixture. A
   source or dependency change affecting that test invalidates that evidence;
   unrelated changes do not warrant repeating it during development. Do not
   label a synthetic unit test as real PostgreSQL, device or browser acceptance.
4. Combine compatible reviewed checkpoints into one candidate, run focused
   cross-boundary checks, then open/update the PR once. Let all required hosted
   checks run unmodified on the actual integration tree. Re-run only a failed
   job when its inputs are unchanged and exact workflow permits it; after a
   code change, required CI verifies the changed integration tree. No rerun of
   an already passing identical job merely to get a new timestamp.

### Go: exact package and selector, no network on the workstation

Use an already approved Go 1.27.5 toolchain and verified dependency cache. On
the project Windows development environment those tools have been available
under the project `.worktrees` cache; no global installation required. Set
paths to that existing reviewed toolchain/cache, not untrusted copied trees:

```powershell
$env:GOMODCACHE = '<existing verified module cache>'
$env:GOCACHE = '<existing project-local build cache>'
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'off'
$env:GOFLAGS = '-mod=readonly'
$go = '<existing reviewed Go 1.27.5 executable>'
& $go version
# Examples from actual #228 source, only for the corresponding change:
& $go test -buildvcs=false ./internal/auth -run '^TestOrdinaryBoardLeafFeatureAdmission$' -count=1
& $go test -buildvcs=false ./internal/messenger -run '^TestVoiceRingPolicyVersionFence$' -count=1
```

Keep the Go checksum database policy unchanged and committed `go.sum` intact;
if an offline module is unavailable, stop and obtain the exact official
verified dependency rather than falling back to an arbitrary proxy/cache.
These selectors are unit tests, not PG or process acceptance. Do not pass live
DB URLs or production credentials; for a genuine PG/HTTP/WS gate use the
existing dedicated disposable fixture with strict synthetic identity assertions,
private network/no host ports and exact source SHA. Coordinate the shared
heavy slot; never start Docker just for another identical unit check.

### TypeScript/Node: only affected test file, then typecheck once per batch

Node 24.22.3 was available on the workstation; Go1.27.5 was verified. The exact
web lock Git blob at `b9983ea6` was
`2d8d93014c3050958a8f34c94492405e25e9cd8bd60d34f617ddb325fb9bc3ae`, matching
an existing project-local installed dependency checkout. The `npm` command
was not on this executor's PATH; do not install it or silently borrow an
unreviewed `node_modules`. If the selected checkout already has its own
verified lockfile installation (or a reviewed identical immutable local
installation explicitly used via a test's dependency adapter), run the exact
file from `web/`:

```powershell
node --version
node --test messenger-voice-social.test.mjs
# For Board change, select the actually changed model or client test:
node --test visual-board-geometry.test.mjs
```

Some tests bundle real TS through esbuild and require exact dependencies;
missing dependency errors are not passing tests. Use the existing approved
same-lock dependency adapter, not `npm install` from an arbitrary registry.
When an ordinary `npm` installation is available in the approved environment,
use the repository's existing `npm ci --ignore-scripts --no-audit --no-fund`
policy and exact `package-lock.json`; no fresh installation for each test in
one local batch. Once the coordinated web source is ready, run its existing
TypeScript noEmit check (`npm --prefix web run build` includes it) once, not
on every independently green small change. Final image build still runs full
web tests and build, and the full hosted browser suite remains mandatory.

### Other independent focused checks

- Deployment/recovery Python change: the specific existing test script, e.g.
  `python3 -B deploy/test-messenger-backup.py`; no server or actual archive.
- Native publish provenance change: exact
  `python3 -B clients/release/test-native-publish-provenance.py` and specific
  policy unit; no real signer or artifact release, mandatory full native
  producer/install acceptance and independent publisher proof unchanged.
- Native Android/Windows changes: use only existing targeted model/unit
  fixture with exact current toolchain; local Java/Node unit proof does not
  replace whole APK/NSIS, installed signed artifact or device tests.
- Migration changes: exact old/target schema/catalog/ACL, encrypted paired
  backup/restore and actual disposable migration/ordinary startup acceptance
  still required. Never infer schema pin from a source hash or skip it.

The faster path is fewer redundant **candidate cycles**, not fewer required
checks. Keep local evidence clear and carry real blockers (missing toolchain,
fixture, credential or device) forward explicitly.
