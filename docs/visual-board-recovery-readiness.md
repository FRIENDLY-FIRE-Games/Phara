# Visual Board: recovery readiness rehearsal (draft)

This is the next internal acceptance slice after the green combined Board #165. The hosted-only test `deploy/load/workspace-board-pilot-recovery.sh` uses the real current app/backup images, fresh isolated PostgreSQL databases, the existing reviewed Board SQL draft files, synthetic policy/geometry/label/line/reference/receipt/comment/epoch rows and a real existing-format workspace attachment. It creates and verifies one encrypted local point and restores it using the actual one-time workspace helper, exact non-swappable tmpfs/memory settings, fresh isolated data/network and synthetic owner key. It compares all 17 table fingerprints and attachment bytes, checks epoch fences and exact schema 67, confirms the recovered app starts with Board flags OFF, and removes only its disposable fixture resources.

This test deliberately does **not** register a new numbered migration or claim production rollout, complete Board V1, real WAN/device load, or previous-binary rollback. The current schema reader requires an exact version; registering schema 68 means the schema-67 binary may refuse to start. Existing snapshots were taken and restored before #164; a new production migration must have an explicitly approved fresh point and a tested recovery/no-write transition or a separately reviewed compatibility strategy. The existing generic dump/restore uses `--no-privileges`: the fixture tests public access to the private reference table and reports PUBLIC trigger-function EXECUTE counts before/after restore as an explicit security readiness gap. Resolve the reviewed restored privilege policy before enabling Board (no silently widened grants). Keep production Board flags OFF.

No production data, credentials, DNS, network, backup policy, or release changes. Build tests run exclusively on a verified disposable GitHub-hosted Linux runner.

## Exact six-function ACL reapply proposal (isolated review only)

The original #166 hosted fixture proved that the generic `--no-privileges`
archive/restore preserved Board data but changed PUBLIC trigger-function EXECUTE
from zero on source to six on the restored target. The five schema files used by
this pilot define exactly these zero-argument `public` trigger functions:
`phara_board_claim_sequence`, `phara_board_require_receipt_targets`,
`phara_board_presentation_guard`, `phara_board_policy_history_immutable`,
`phara_board_runtime_epoch_monotonic`, `phara_board_require_runtime_authority`.
Their source SQL explicitly revokes PUBLIC EXECUTE. The separate review SQL
`internal/visualboard/sql/recovery_acl_review.sql` is not a migration or a
production restore hook. It requires the synthetic marker, schema 67, exact
fixture accounts, non-superuser `phara` database/function ownership, exact
non-security-definer PL/pgSQL trigger metadata and fixed search path, exact
six names and zero-argument signatures across all schemas, and a dedicated
NOLOGIN/no-membership probe role. Unexpected explicit grants, extra/missing
functions, other owners/signatures/schema, changed metadata or public/reference
access fail closed before any revoke. Only those six exact schema-qualified
PUBLIC EXECUTE revocations are re-applied, in one transaction.

The hosted fixture compares SOURCE=0 and RESTORE=6 before review, rejects
transactional missing/overloaded/misplaced/wrong owner or altered functions,
foreign function or reference table/column grants, and wrong executor role, then requires
SOURCE=0 and RESTORE=0 after each of two idempotent review runs. It verifies all
17 original data fingerprints and runtime fences remain intact and checks
actual `insufficient_privilege` for private reference SELECT/column SELECT and each attempted
CREATE TRIGGER with a restricted role owning a temporary table. Trigger-return
functions cannot be directly executed, so trigger creation is the meaningful
privilege test. No grant/default privilege changes or production helper updates.
This covers only the exact pilot functions, not later Board/version/team-template
schemas or arbitrary recovery ACLs. Production integration will separately need
review of full migration schema, backup/restore ACL policy, new approved fresh
recovery point, real auth/permissions, old-binary compatibility or reviewed
no-write rollback. Schema version 67 and Board feature flags OFF are preserved.

## Prior-binary migration boundary (review-only isolated rehearsal)

The exact prior main source `6aa440e46bff9f54580e9696dd1fdc205a8e7ebe4839491f5c07a30110d0ac82`
has `schemaVersion = 67`, and `checkSchema` checks equality both before serving
and in readiness. An additive schema 68 therefore cannot be considered backward
compatible with this binary. The exact source is rebuilt only in hosted CI;
this is not a statement about deployed image identity. No numbered M068 or
schema version change is registered in live source: the isolated test creates
a normal old schema67 workspace with synthetic documents/attachment and no Board,
then after an authenticated encrypted recovery point and write barrier applies
only the five reviewed pilot drafts plus a synthetic ledger 68 in one controlled
transaction. It expects the exact prior binary to reject 68 before serving.

The fixture checks the actual recovery status helper rejects no point, a stale
otherwise-authentic point (simulated future time in the test subprocess only),
and schema mismatch. Its synthetic approval gate requires exact point, prior
revision, ciphertext hash, same schema/data/ACL/attachment and a quiesced,
read-only source. These are rehearsal markers, not owner approval. After failure
it restores the approved pre-migration archive into a fresh isolated database
and attachment volume, never decrementing the version or dropping tables on
the changed source. It compares normalized schema-only dump, all public table
row/sequence fingerprints, public schema ACLs and attachment bytes.

The prior schema already has a privilege omission: M066 `phara_account_deactivation_revoke()`
explicitly revokes PUBLIC EXECUTE; generic `--no-privileges` omits it. The fixture
requires every other public ACL to match before reapplying only this exact
function revocation, with verified signature/owner/metadata and fixture guard,
then requires all ACLs match. This does not change the production helper or
prove arbitrary future schema ACLs are safe. Prior binary readiness is tested
with PostgreSQL default read-only, real write attempt rejected (25006), no
external traffic and then stopped; its required temporary attachment-directory
write/delete readiness probe is allowed only on the owned synthetic volume and
all durable bytes and database fingerprints must remain identical. No writes
are re-opened. This is a rollback boundary demonstration, not production rollout.

Production still requires a reviewed actual M068 (all intended Board schemas,
including any named-version/team-template scope if enabled, exact ACL policy,
current auth and real device/load acceptance), removal or resolution of both
M066 and Board ACL restore omissions in the reviewed recovery procedure,
explicitly owner-approved fresh quiesced capture and no-write rollback exercise
for the actual production binaries and topology. If writes occur after migration,
restoring a pre-migration archive loses those writes; do not claim rollback
without accepted loss/reconciliation or a separately reviewed dual-version
compatibility/forward-fix strategy. Never edit the ledger in place to force the
old binary to run. Board flags remain OFF and no deploy/migration/backup is
performed on production by this candidate.
