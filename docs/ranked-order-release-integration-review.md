# Ranked order integration after 1.0.11402 (review, not rollout authorization)

Exact current release `0c4beed6ac64ada3c401b6fffd9ee7fa6b1ef0c3157ce68764e9786bdab26a9c`
(#208, 1.0.11402) and tested rank host `2120b7f61d136a3eba3042b890f30f3633e3d140d6dbf3ab22fb55cf44edda44`
are both ancestors of local merge `8f7cc0486871d93b5b1142065939d8579982d45fcd576f065d810c9f8fbe7b82`.
Their common base is e79f7b75. Only `.github/workflows/ci.yml` overlaps (separate
additive steps, clean merge). Main's native tab preview/cancel, ordinary tab
insertion line and released recovery/voice safeguards are preserved. The sole
shared drag core delta removes obsolete `slot` type; rank uses `line` or
`container`. All rank host and HTTP source remains byte-identical to proven
rank source. Rank never enabled by local URL/storage/client option: only
explicit authenticated bound-account/session-epoch server capability. Ordinary
server still registers no rank paths and strict schema remains 67.

Prior exact focused proof (not rerun merely because of clean merge):
- Actual cross-parent tree/cross-status Kanban auth HTTP/PG and browser:
  52529400525, fe69677c; actual logical rank recovery: 52530061748, ff9fb612.
- Historical exact e79 startup/sentinel refusal and rollback: 52531814233, a55c959d.
- Actual normal app browser OFF/ON keyboard reorder + persisted reload of all
  three ranked hosts: 52533934117, 2120b7f6.

The new gate checks the #208 restore boundary: deployed backup helper
intentionally refuses authenticated future schemas above 67 before opening
ciphertext. DO NOT circumvent it. In disposable hosted synthetic fixture only,
a temporary copied helper admits exactly provisional 68 with the exact rank
ACL guard appended after M066. Ordinary helper and ledger stay untouched.
Unnumbered `docs/drafts-workspace-ranked-order.sql` renames fixture objects,
removes fixture-only `rail_fixture_move`, pins known function search_paths,
revokes PUBLIC EXECUTE on five functions. Not embedded or registered; runtime
SQL still uses fixture names pending coordinated promotion. Fixture source
schema 68 row exists only in disposable PG; no production number assigned.

## Proposed coordinated order (not assigned/reserved)

Only if current main still expects 67 and all owners agree:

| Proposed | Atomic group | Existing source order |
| --- | --- | --- |
| 068 | Ranked rail/tree/Kanban together | One transaction rail then tree then Kanban from unnumbered rank draft. |
| 069 | Quiet-hours gated policy, separate review/release | `docs/drafts-notification-quiet-hours.sql`, then `...-reservation.sql`, then `...-step-up.sql` from cd51837b. Retain ownership/epoch guards and OFF. |
| 070 | Board gated foundation, separate review/release | `schema_draft.sql`, `presentation_schema_draft.sql`, `policy_history_schema_draft.sql`, `comment_schema_draft.sql`, `runtime_authority_schema_draft.sql`, order from f08a1723 boundary fixture. Other templates/version/undo schemas not approved or numbered. |

No reservation or authorization. If any migration reaches main first,
review/re-number all affected scopes and their recovery policies. Future 069
and 070 remain restore-denied until their own exact ACL/catalog/backup gate.

## Rank 068 promotion checklist (not applied)

1. Review exact unnumbered SQL object names, constraints/backfill on real PG
   and legacy writer lock order; replace `phara_tree_rank_fixture`,
   `phara_kanban_rank_fixture`, `phara_kanban_rank_bucket_fixture` and fixture
   trigger/function names in actual authenticated rank Go handlers with the
   reviewed names. Go CAS is sole writer; no fixture move function, ACL or
   permission expansion. No projected-root or partial list rank.
2. Only after coordinated review create `cmd/phara/migrations/068_workspace_ranked_order.sql`
   from reviewed draft + one ledger insert, embed migration068, set schemaVersion
   to 68 and add sequential `if version <= 67` branch in existing transaction.
   Keep checkSchema equality; no lazy DDL. Keep server rank OFF by default.
3. Promote real registration with exact route mapping in
   `docs/rank-normal-startup-rehearsal.md`, discard build-tag/sentinel fixture
   control. Parse explicit default-0 server feature flag, only 0/1 valid;
   ON requires exact schema/object/trigger/function-body/ACL/owner validation
   before listener. Scoped authenticated capability only, disabled Tasks omits
   Kanban. No client override or production 900067 sentinel. OFF after migration
   until exactly reviewed staging and explicit owner approval.
4. Extend `deploy/workspace-local-backup.py` with exact reviewed schema68 policy
   only. Keep 49-65 M066 absence, 66/67 and 68 exact M066 hash, signature,
   metadata, attachment and owner-only ACL guard. New review guard
   `deploy/load/workspace-ranked-restore-acl-68-review.sql` validates fixed
   schema-qualified signature, function body SHA256, SECURITY INVOKER, language,
   strictness, volatility, pinned search_path, exact five trigger attachments/
   event/columns, rank table owner/ACL/no foreign column grant. Only five explicit
   PUBLIC EXECUTE revocations; no generic grants/role/owner/default privilege
   changes. Reject malformed/unexpected ACL/metadata before restore success;
   don't use isolated failed target. Existing omission of arbitrary archive
   source ACLs/owners remains intentional. This ACL guard is not a full data/
   constraint catalog audit; final migration must independently compare complete
   expected schema and inventory, test cross-host and backup/recovery.
5. Quiesce writes before approved migration, obtain a fresh explicitly approved
   encrypted pre-transition schema67 point; verify HMAC/ciphertext/inventory,
   restore independently, verify ACL and exact 1.0.11402 startup/readiness against
   restored point. Record point/schema/version by approved operator. No user
   backup today. Old executable refuses schema68 (exact equality); image revert
   alone cannot start. Prefer forward repair with new binary and rank OFF. If
   prior schema restore needed, preserve later data in separately authorized
   encrypted forward-recovery point, freeze all writes and explicitly approve
   data-loss boundary; restore prior point independently and verify exact
   catalog/ACL/readiness before switching approved live volumes. Never remove
   ledger rows/drop ranks to trick old binary. Reopen writes only after explicit
   release approval. No production deploy/backup/restore, number, feature flag
   or branch merge authorized here.
6. Final exact whole candidate through ordinary protected full CI/dependencies,
   current restore/voice safeguards, real rank ON/OFF normal app tests, physical
   Android/Windows/native acceptance and actual approved migration/recovery
   rehearsal. Same-list rank ON normal browser proven. Actual normal UI cross
   gesture relies on already-proven component/browser/API slices, still needs
   final combined acceptance. Current release remains 1.0.11402.
