# M068 ranked order release review (not approval to deploy)

Proposed combined migration `068_workspace_ranked_order.sql` preserves exact
public schema, function bodies, pinned search paths and ACLs tested in rank
review f48d8946. Current released 0c4beed6 (1.0.11402) expects schema67.
M068 adds personal rail, shared non-root tree siblings and active Kanban ranks
in one transaction. Exact five known functions are SECURITY INVOKER, pinned
body hashes and owner-only EXECUTE. Startup schema equality is unchanged.
Actual server `PHARA_RANKED_ORDER_ENABLED=0` by default; 1 requires exact
M068 public schema/catalog/owner/function/trigger/ACL admission. Capability
and routes absent OFF, account-bound ON. Tasks disabled omits Kanban. Client
has no URL/storage/local override. Legitimate status/container moves retain
legacy authority; same-list line only when an actual persisted placement is
eligible. No projected-root ranking, incomplete/filter-paginated board rank,
or unsupported order advertised. New legacy writer triggers maintain ranks
even while OFF. No migration auto-registration or lazy schema creation.

## Release candidate and test evidence

Runtime blobs identical to locally verified source 234eca26/c3757d82 (local
actual M068 migration and ordinary startup OFF/ON, auth/CAS cross status/tree,
role/origin denial, catalog/readiness fail-closed, invalid flag and Tasks-off;
all applicable historical migration/domain tests pass). Local exact candidate
helper age/HMAC create/status/restore from real M068, data/schema/sequence/
application ACL/attachment equality, restored legacy triggers and owner-only
M066/rank EXECUTE passed. Local actual normal browser OFF cap404 and legacy
UI; ON real rail pointer preview/thin insertion line/Esc no write, real rail/
tree/Kanban PUT ACK and fresh context persisted all order; direct PG matches.
Pinned Playwright1.65.2 Chromium159.0.8154.6 in exact internal namespace, no
published ports/default route/external page requests/user profile. Actual web
locked Node24.22.3 build passed. Exact local harnesses retained; no private data.
Historical f48 proof includes actual encrypted provisional68 on bootstrap and
non-superuser owner, old helper refusal before mutation, actual exact 1.0.11402
binary schema68 refusal and independent pre-transition67 restore/readiness;
that was not live recovery or actual final numbered migration.

Final branch removes obsolete scoped dev-only workflows, tagged sentinel
server/ordinary browser rehearsals and duplicate unregistered prototype DDL.
Immutable historical commits/CI retain those proofs. Genuine extensive domain
negative regression tests now run against actual M068 on uniquely named local
fixture public DBs in existing required Go tests. No test creates/grants DB
roles, uses existing live database, or drops unverified database. Existing
required `checks`/`dependencies` workflow unchanged. Existing dedicated hosted
restore ACL workflow retains historical M066 and adds actual final numbered
M068 encrypted helper/old binary refusal and ordinary real browser regression
with locally verified browser logic. This whole exact protected CI is still a
release gate; local green is not a substitute. Physical Android/Windows/native
acceptance and normal UI cross-gesture review remain separate from same-list
browser proof (actual cross-domain command and component tests are evidenced).

## Required rollout sequence (no live actions authorized here)

1. Review exact source, final protected CI, candidate image/asset identities,
   exact migration/ACL and current main schema67; record chosen M068 (069 quiet,
   070 Board are still unassigned proposals). Stop if any other number conflicts.
2. Critical helper deployment prerequisite: current deploy tar includes the
   workspace helper/compose but normal `vps.sh` only installs messenger-files
   after migration/startup and that list excludes workspace helper. Current
   installed helper refuses schema>67; normal deployment alone is unsafe.
   Separately approved locked maintenance: recheck installed helper and frozen
   common/storage/compose file integrity/ownership/mode against approved source.
   Candidate workspace helper SHA256
   `6a323c1f6a2ac9e6c0c08355f8fe67343ef3303fb08214cebbecb434c56561e2`.
   Candidate compose/common/storage digests respectively `6258b29aa08daf24826e17f70a12056e20867e38be3a5a959b64a46ba378c64a`,
   `e71d71cb71100e9990dcede8bab5f1bd8096b5cbcf1a0198882e5f56c0452072`,
   `ca4a5df1a33d89ab071f87f0004641c4b6f462c8925f957b8a789e6da9cbc0f8`.
   Preserve frozen compatible files/auth files/compose and prior helper. Only
   install exact reviewed helper after explicit authorization, preserving
   owner/mode and atomic under deployment lock; verify identity. No blind copy.
3. Quiesce writes before transition and perform fresh explicitly approved actual
   encrypted schema67 recovery point using authorized key access; verify HMAC,
   ciphertext/inventory and independently isolated restore, exact ACL, actual
   old binary readiness and current data integrity. Retain prior image securely
   despite normal prune. Record approved point/schema/image and no-write barrier.
   No synthetic fixture is sufficient for live recovery. Do not proceed unless
   all verified evidence available and owner approves exact live transition.
4. Under authorized maintenance, deploy exact candidate image + reviewed helper,
   M068 in one transaction. Confirm flag absent/0 in actual workspace compose
   environment, readiness/health and ordinary workspace/task/document behavior,
   actual schema68/catalog and authenticated capability 404. Even OFF changes
   live schema and old image cannot start. Verify fresh postmigration protected
   backup/recovery according to approved recovery plan before reopening writes.
5. Only after explicit scoped enable approval, set
   `PHARA_RANKED_ORDER_ENABLED=1` in workspace deployment environment `.env`
   (compose maps `${PHARA_RANKED_ORDER_ENABLED:-0}`); recreate only ordinary app
   via existing reviewed deployment lock/Compose project configuration. Do not
   alter Tasks setting, messenger/native, ports or unrelated services. Verify
   exact catalog readiness, authenticated capability account scope, actual
   ordinary and ranked operations/cross CAS, no origin/role bypass. If disabled
   Tasks, Kanban absent. Default OFF until this step. Downgrade flag back to 0
   and recreate app to stop rank admission without deleting retained ranks.
6. Rollback: prefer forward repair on schema68 with rank OFF. Old binary strict
   67 will refuse 68; image-only rollback impossible. Quiesce writes, preserve
   authorized encrypted forward recovery point for new data, explicitly approve
   loss boundary to pre-transition point, restore exact authenticated old point
   in isolation and verify data/ACL/readiness before switching approved live
   volumes. Never remove migration ledger rows/drop ranks to trick an old
   binary. Reopen writes only after explicit approval and healthy exact system.

No production helper file, backup, restore, migration, flag or deployment
has been performed for this candidate. This is a review-only plan, not a
blanket release authorization.
