# Ordinary visual Board R0 on current main (first release candidate)

Base main: 37cab7a4951c2244f71ed9b4771a64f5b2e966207856096c1a7398b7f224bffa
(schema workspace69 / messenger9), prior verified R0 product eb43104c.
This is the actual Visual Board, not existing task Kanban. Selected source
imports only ordinary product dependency closure, existing pure tests and the
five exact reviewed DDL inputs, not the full 215-file R1 research branch.
Prior R0 actual ordinary binary/synthetic PG/browser proof 31bb9154 was
workspace68; this new current-main exact integration still requires its own
managed schema and final ordinary acceptance. Historical exact connector
lifecycle and reanchor proofs remain in their original branches (R1 delete
7813fd46, reanchor 7a3d79fe, create 7f00e471). R1 authoritative replay transport
and same-active WSS reconciliation are deliberately not included in this
first HTTP-poll canonical release.

## Actual first released user scope after managed activation

Workspace sidebar "Доска" is a dedicated view, never persisted task/nav rank.
Default capability absent: no Board button, Board HTTP request or registration.
Effective current human workspace membership AND board policy, no manager-only
content grant and no service-account content. Existing manager with actual
membership deliberately provisions the first board via policy; policy begins
OFF per space, allow view/comment/edit independently restricted by existing
role and policy. On enabled board, readers can see exact authorized current
snapshot/presentation, editors can select native roots, create frame/sticky/
text/shape, pan/zoom, move/resize under current scoped lease/CAS, update literal
root label, explicitly delete only dependency-free blank native root. Connectors
use existing typed endpoint lease/CAS, line color/arrow edit, reanchor and
explicit tombstone delete; no cascade or resurrection. Current peer changes
refresh bounded canonical full snapshot/presentation via actual HTTP polling.
Independent comment view/create/reply/resolve and bounded current-generation
receipt history, current role/revoke scrub; no generic mutation route. Root
creation, labels, blank delete and connector create/mutation/reanchor are
independently advertised by the exact ordinary live capability.

Deferred child-create, reparent, group/ungroup and inverse are server-disabled
and false/omitted in session despite shared proved repository/wire dependencies.
No R1 WS, general history/undo, text CRDT, media/reference private detail,
templates/versions, facilitation UI, CLI, export, unregistered generic writer.
This intentionally does not claim complete V1. Current R0 poll performance at
30 peers / 10k mixed objects still needs bounded acceptance before general
capacity claims or enabling heavy multiuser use; one active runtime epoch
only, no multi-instance admission.

## Selected source and proof

Manifest visual-board-ordinary-r0-source.tsv records exact imported blob
identities vs prior R0. Product dependencies include core typed Board model,
authorization/current receipt, policy/comments, structural/geometry and
presentation repo, bounded live HTTP/epoch, root/connector domain and existing
collaboration helpers, eight ordinary auth adapters and actual workspace
canvas import closure. Native-template helper remains because the shared
repository decision signature uses it, but no template handler/route/schema
is exposed. No unregistered optional reference/template/version HTTP modules,
no R1 replay SQL/route, no old hosted fixture runner, no desktop unrelated test
changes. Two tiny synthetic pure test helpers are included only because exact
selected comments/live client tests import them; not bundled into ordinary
app. Presentation test import retains exact first four assertions; five
template-only tests remain in prior branch for later template release.
Ordinary source patch touches current main cmd/phara/main.go, internal/auth/http.go,
internal/auth/service.go, web/src/app.ts/index.html/app.css/workspace-view.ts,
copy-assets, package test list, compose default-0 passthrough and .env.example.
Only app.ts conflict resolved by retaining both current native tab-width show
and Board capability reset. Existing voice, rank, task, settings, cache and
native infrastructure are untouched.

## Proposed next available workspace migration (M070 if still free)

No migration added to cmd/phara/migrations, no go:embed, no ledger or version
change. Current source deliberately refuses enabling read if
visualBoardRegisteredSchema=0 (unmanaged schema), even with manual DDL.
The managed migration/recovery release must set this constant to its exact
registered workspace migration and add exact catalog/ACL verifier; not a
permanent hidden feature. Coordinate next actual number with other pending
workspace migrations; if Cache occupies M070, allocate next contiguous one.
Messenger9 unchanged.

Use only exact five DDL review files in the tested order, in one transaction
on public schema and nonsuperuser app DB owner:
  schema_draft.sql
  presentation_schema_draft.sql
  policy_history_schema_draft.sql
  comment_schema_draft.sql
  runtime_authority_schema_draft.sql
These are the same inputs as historical synthetic recovery/migration boundary.
They create typed policy/board/objects/private reference slots/receipts/targets,
presentation labels/lines, policy history/comments, and runtime epoch singleton.
No preexisting space grants/objects or auto policy rows, no unrelated
version/template/replay/fixture SQL. Explicit verify exact previously absent
Board domain/table/function set, public search_path fixed (SET LOCAL
search_path=public,pg_catalog) before functions SET search_path FROM CURRENT,
owner and current defaults; no broad grants/default ACL changes, no data
migration or hidden activation. Only after exact catalog validated insert the
next contiguous workspace schema ledger row. Retain all six exact public
zero-arg trigger functions as owner-only EXECUTE, private reference table
including no foreign column grants; validate all expected trigger definitions,
OID/owner, relation/column ACL, current runtime epoch and query coverage.
Prior exact synthetic public EXECUTE restoration proof #177 991fccc8;
prior old binary refusal/quiesced recovery #183 on older ledger; reprove on
actual chosen 69→next, not assume compatibility.

## Managed lifecycle before ordinary activation

- Current exact main const schemaVersion=69 in
  cmd/phara/migrate_voice_owner_default.go; M069 migrate gate refuses newer
  versions and old binary checkSchema requires exact69, even if Board OFF.
  M069 catalog pin already scopes the three voice tables; preserve exact pin
  205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3,
  but current owner ACL query explicitly ledger1..69; grouped next schema
  release must verify contiguous chosen ledger while preserving exact voice
  ACL/catalog, and migration approval interlock must distinguish exact old69
  from exact new target (not generic >69).
- Current deploy/workspace-local-backup.py explicitly rejects70 and contains
  exact schema69 restore/owner ACL queries; M066 trigger revokes, M068 rank
  function revokes, M069 voice owner ACL must remain intact. Extend managed
  backup/restore only for chosen new schema with exact Board function/signature/
  owner and table/column ACL checks, restoring explicit revocations stripped
  by existing pg_dump --no-privileges, no new grants. Preserve old encrypted
  backup formats and exact older schema recovery behavior. Do not copy
  synthetic-only recovery_acl_review fixture guard into production.
- Update exact current deploy/vps.sh and related messenger/VPS readiness,
  current managed lifecycle schema and backup/restore tests atomically with
  schema registration. No version-number bypass; new catalog pin derived from
  genuine isolated exact migrated schema and validated source/restore shape.
- Before existing data migration, require owner-authorized quiesced fresh
  encrypted 69/9 backup and actual isolated restore/readiness proof with
  prior binary; stop admissions/writers, perform exact separately approved
  managed migration, verify new startup still OFF and exact old data+ACL,
  capture/restore proven new schema backup. Old69 binary refuses chosen new
  ledger before writes. Rollback before any new writes only through exact
  approved quiesced69/9 restore and old binary readiness; after new writes
  preserve current state/backup and review loss/forward fix, never blindly
  drop tables or rewind ledger. No production operation has been run.
- Final current exact ordinary browser/PG acceptance only after managed
  lifecycle gate: OFF no Board route/capability/request; ON after approved
  new schema, manager first enable and actual member root create/move/label,
  connector create/anchor/style/delete and two-peer/current read ACL/revoke,
  true recovery same schema. This is a new schema/current-main integration
  gate rather than repeating old review fixtures broadly.
- When exact schema, managed restore, capacity bounds and ordinary acceptance
  pass, publish grouped release, deploy managed migration with flags0 and
  verify. Then deliberately set all three existing deployment config flags
  PHARA_VISUAL_BOARD_READ_ENABLED=1,
  PHARA_VISUAL_BOARD_COMMENTS_ENABLED=1,
  PHARA_VISUAL_BOARD_LIVE_ENABLED=1 and recreate normal app via managed
  deployment (single runtime epoch). User in authorized space opens Board,
  manager explicitly enables per-space policy and editor/comment ceilings.
  Keep Board OFF if schema/restore/proof fails; do not activate manually
  through raw DDL or database policy edits.

Current worktree remains local on exact main with no numbered migration,
no production/push/merge, no Docker. Strict source check results are recorded
separately below.
Local exact source checks: strict TypeScript noEmit green; initial selected
test closure red (3 test bundles missing pure comment/live helpers and
optional template test imports; 21 tests green). Restored only exact 52+9-line
pure synthetic helpers and retained four unchanged core presentation tests
without unrelated template cases. Corrected selected eight test files 51/51
PASS, ordinary full web build including current messenger and voice-shell
bundles PASS. No real browser/DB/media test. Static omitted Go file and selected
unit helper references checked; no local Go compiler available, no Docker
requested, so Go compilation/actual ordinary Linux binary and PG gate remain
required before release. No claim of production readiness.
## Proposed M071 package composed after Presence M070

Root-coordinated proposal: Presence M070 exact candidate
a4e900c8bf913eb949e3512aa5b91b943d7056bad6b183fb578e7107403836d3
first, Board proposed M071 second. Actual numbering is assigned only in the
grouped managed migration/backup catalog review. Presence's eleven private
relations use phara_presence_review_*; Board's fourteen relations and six
trigger functions are disjoint. Presence M070 startup currently pins exact
ledger70; combined activation at M071 must explicitly change its pin to the
exact reviewed final ledger and preserve its shape/current owner/privacy
checks, not a generic >=70. No global DND/audience or messenger change.
Potential later audience nonce migration is separate; Board does not claim it.

Review source files:
- docs/proposed-071-board-r0.sql: byte-exact five prior reviewed SQL inputs,
  in the previously proved order, wrapped by exact contiguous predecessor
  ledger1..70, public DB owner/non-superuser, expected Presence eleven
  tables/three exact unlogged relations and owner/ACL checks, strict Board
  namespace absence and default table ACL guard. Caller must independently
  validate exact predecessor Presence catalog/ACL plus historical M069 and
  prior rank/M066 gates before executing this source in a managed transaction.
  The new Board starts empty, runtime singleton epoch0 only; no policy/grants,
  no ledger insert, no ordinary activation.
- internal/visualboard/sql/board_m071_catalog_review.query: fixed
  search_path=pg_catalog, fourteen persistent tables, one exact domain,
  six zero-argument trigger functions, fourteen exact trigger/relation pairs;
  canonical sorted catalog fingerprint over types/domain constraints, columns,
  defaults, collations, constraints, indexes, trigger definitions/enabled,
  function definition/config/security/volatility and no RLS policies;
  reject unknown Board prefixed table/index/type/function/trigger. Mismatch
  returns NULL. Real isolated migrated PG17.12 expected hash is NOT known
  yet; root must derive/pin it from exact proposed grouped migration, never
  accept a default/empty or source-text digest as catalog pin.
- board_m071_owner_acl_review.query: accepts only explicit expected integer
  70 before managed append or 71 after, exact contiguous ledger, public
  database owner current/session identity, all fourteen owner-only persistent
  tables (including reference table and no foreign column grants), six exact
  invoker trigger functions no PUBLIC EXECUTE/foreign grants, current effective
  login-role access denied, no foreign defaults. The original domain retains
  PostgreSQL default PUBLIC USAGE (type usage is not row access); reject
  foreign grants/public grant option.
- board_m071_restore_acl_review.sql: isolated labelled review only after
  exact catalog parity and predecessor restore proof. Verify trigger function
  namespace/signatures/owner/config, permit only expected lost PUBLIC EXECUTE
  or owner, verify private reference table, then six exact schema-qualified
  function revokes, assert zero PUBLIC execution. No new grants/defaults,
  owner changes or broad pattern revoke. Follow with full expected71 owner ACL
  check; not wired into real restore helper.

Source-only verification command:
  python internal/visualboard/sql/check_board_m071_review.py --presence-worktree <verified sibling Presence worktree>
Actual PASS: exact five Git-source byte blocks and hashes, exact Presence M070
source inventory, exact Board fourteen tables/six functions/fourteen triggers
and restore revoke signatures, disjoint namespaces, no ledger append/registered
migration, no activation constant change. SQL was not executed, no local SQL
parser installed, no PG catalog hash measured or fixture repeated. Exact
prior source hashes:
  Presence M070 proposal 360884619df0c9e82dfd7a0c2e1512801f572f526afee319966cff45ed66ce36
  Board M071 proposal b2f56c1e33baa6b2e41c127b3fdf44ef556a5a654938bd4766042817a1722695
  Board catalog query 8b64807dd63c6a6cd754ff662321b4ad60b42cad0fa9069037ef5c21c7dcd3cc
  Board owner ACL query a14db7982b6c5cb3ecbae9c312158c55338d7cd7e761a3c82f96db65c47ef892
  Board restore ACL review 75eda8a9a6bf52812719e4efe411faa2d46ceb710a3b8af01b95a4d46b00cc74

Concrete grouped path:
1. Owner-managed lifecycle first verifies actual exact current 69/9 state
   and an approved quiesced backup/isolated restore of that state. Apply the
   separately reviewed Presence M070 only under exact migration interlock,
   check its new real catalog/ACL pin and Presence volatile exclusion/epoch
   recovery rules; append exact ledger70. Applying both sequentially in one
   managed transaction is allowed only after root's exact combined review;
   existing binary69 still cannot start on70/71.
2. On exact ledger70, execute M071 proposal in the same privileged-free
   owner transaction, verify catalog hash against independently derived
   expected value and owner ACL expected70; append managed ledger71 ONLY
   after those checks; recheck contiguous ledger71, catalog pin, owner ACL
   expected71 and predecessor pin/ACL preserved. Update managed version
   constants and deploy readiness to exact71 together; no arbitrary schema
   versions accepted. If M070 already deployed independently, require actual
   exact70 quiesced backup/restore before M071, not old69 snapshot.
3. Grouped backup helper admits exact71 only after real source/capture/
   restore checks: Presence unlogged relation contents excluded/invalidate
   and epoch rotated per exact owner lifecycle, prior durable choices intact;
   M066/M068/M069 ACL restoration unchanged in meaning, Board six function
   revokes reapply in labelled exact schema recovery then current full catalog
   and owner ACL parity. Preserve old 69/70 encrypted formats and exact
   restoration paths. Do not silently restore into current running schema.
4. New ordinary binary checks exact reviewed managed71+all catalog/ACL
   guards; OFF flags by default, Board registered-schema constant remains0
   in this branch until grouped implementation. In actual managed release
   set to exact71, require Board hash/ACL expected71 at startup before any
   epoch claim. After deployment with flags0 and exact restore/current
   acceptance, enable all three flags deliberately via managed app
   recreation (single epoch owner); authorized workspace user opens Board,
   actual member-manager explicitly provisions per-space policy, editor
   can create/edit roots and connector style/anchor/delete as stated above.
   No auto policy grant, no mock data, no production operations here.