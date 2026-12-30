# Explicit hosted paired schema measurement

This source alternative is anchored to the combined Presence/Board
precursor. It never simulates a local Docker Desktop identity. The
new workflow is intentionally triggered only by a reviewed exact fixture
manifest change (or deliberate manual dispatch). It has no production
environment, deployment secret, SSH, server or media access.

The one disposable Ubuntu runner checks exact clean old/target commit
worktrees, validates the complete committed fixture input manifest before
any image operation, pulls only the previously reviewed amd64 Go and PG
RepoDigests and requires their exact immutable config IDs. Locked public Go
module warming (go mod download, go mod verify) is separate from the
fixture. The fixture itself is offline/internal-only.

The recovery tooling image on the prior local Desktop is not assumed to be
available on a hosted machine. Build a fixture-only image from the exact
official deploy/backup.Dockerfile source at the authenticated candidate
revision; replace only FROM postgres:17.12 with the exact existing pinned
PG RepoDigest, preserve the official age/PG/Python package recipe. Verify
source recipe hash, expected exact pinned base config ID, fixture label and
revision, then save an archive and derive its exact immutable identity using
the existing official verify-deploy-images.py content-addressed parser.
The hosted fixture rederives receipt from archive bytes, compares receipt
digest and actual daemon identity, and records the explicit hosted artifact
rather than pretending it is the earlier local-only image ID. No secrets or
production data in the build. No external signature claim beyond verified
content identity within the authenticated source CI run.

The hosted adapter has a distinct strict GitHub-hosted Linux guard and uses
the same reviewed synthetic two-pair fixture; it does not spoof local
settings. Target catalogue pin file is produced only after independent
fixture measurement of actual target Presence and Board catalogue query
outputs in the restored synthetic old source, while the old M069 voice pin
must match its existing exact verified value. The canonical file contains
only schema71 and voice/presence/board hashes; it is written to a
runner-private temporary file and mounted RO at
/run/phara-schema-catalog-pins.json to the review-only target recovery
helper. Exact PHARA_SCHEMA_M071_SYNTHETIC_REVIEW=1 is available only in the
fixture target helper. This is external measured evidence for a same-run
capture/restore, never a self-measure fallback inside the helper, compiled
production pin, or migration approval. Reverify actual target catalogue
after the independently restored target. The unchanged Messenger9 catalogue
must also equal the old measured catalogue.

Final source manifest remains a prerequisite: exact M070/M071 SQL byte
hashes, exact final old/target catalog/ACL/restore queries and synthetic
seeds; exact old helper stack plus separately reviewed target71 helper
excluding only unlogged Presence activity/leases/handles and restoring
durable Presence/Board/M069/rank invariants. Catalog expectations for
genuinely unmeasured Presence/Board remain null until real measurement.
No target helper or manifest can be inferred from shapes or source hashes
alone; absence refuses before pulls/builds/fixture execution. No new
numbered migration is registered here.

The eventual reviewed registered=false measurement manifest uses exact
old source commit and target source precursor, both domains' schema guards,
paired old recovery and target helper sources, plus pinQueries mapping
exactly voice, presence, board to their corresponding workspace catalog
query paths. Old M069 pin fixed; old/target Messenger9 catalog unmeasured
may be null, ACL exact t; compare unchanged Messenger catalogue across
migration and target restore. Proposed target DDL applies only within
disposable fixture. One hosted job, no ordinary release or activation.
