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
