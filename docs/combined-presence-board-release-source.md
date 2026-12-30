# Combined Presence M070 + Visual Board M071 source (managed migration pending)

Base current main 8749bc2c81c865e640079808cb50bbcd5196a9504187c9a491b071a7a54def4c
(tree e42011f93df7d07c996afb97b11f6dbc836ea6b4aff7515c1cffebe26ff74405).
No production action, no numbered migration, no actual catalog pin, no
schema/backup/managed lifecycle registration, and no feature activation.
Current workspace ledger69/messenger9 unchanged.

Exact prior source:
- Board R0 on previous main 7576688995926b73c90c478bb439eff537cca96d62565d2241a15288f3877486,
  Board proposed M071 package 0a1740bcff744d7e148c7adecf4e65eaa74de69185a2a501cf4ff2b0db0ce3ef.
  Aligned without source conflict on #220 at local checkpoint
  86931f4aa2dac9bb2530cd60a15c2964645cec3ce05921554d55ab0b89a38dc2.
- Presence self/status/catalogue exact a4e900c8bf913eb949e3512aa5b91b943d7056bad6b183fb578e7107403836d3.
- Direct private startup only exact delta 7e3feae5518e018ad0f6e074a5caad779d89fa4ecee5a653f25b408bf3497e97
  ..72626bebd5647913fca06a59d2cce001604baac8c5f2c838706e174ac20a99b1.
  Required dormant owner-audience provider/contract source copied exactly from
  72626beb (internal/auth/channel_mention_audience_review.go,
  channel_mention_ordinary_provider.go, internal/presence/channel_mention_audience_review.go)
  only because direct/private startup type composition needs those definitions.
  Separate explicit ordinaryMentionAudienceStartupApproved=false rejects
  audience1 even after future private listener approval. Exact existing
  ordinary mention startup guard extracted into a standalone file; env1
  rejected before startup, no worker, sender, picker, special-mention message
  contract/route/capability advertisement, outbox SQL, M072/M010 proposal,
  or private Compose topology included. Prior full mention work stays in
  separate exact Cache branch. Current ordinary durable chat parser/send/
  receipts/editor/message rendering unchanged. Private listener and DM
  consumer compiled approvals both false, no secrets or topology available.

Conflict resolution: five self-source overlapping runtime files resolved
additively preserving both startup checks, exact Board policy/session
capabilities and Presence pointer, account revalidation/invalidation and
CSS/UI; direct delta adds only direct Presence runtime field/route and
conditional direct-read capability, no mention fields or conditional
advertisement. Current #220 voice, rank, migration, deploy, native mirrors
unchanged. Ordinary compose and env example pass only self status flag
PHARA_PRESENCE_ENABLED default0, three Board flags default0; no private
listener/credentials or direct startup config in baseline Compose.

Verified exact source integration with existing scoped offline Windows
go1.27.5 (no install/Docker, GOTOOLCHAIN=local/GOPROXY=off/GOSUMDB=off/
GOFLAGS=-mod=readonly): complete compilation of tests in
internal/visualboard, internal/presence, internal/auth, internal/messenger,
internal/platform, cmd/phara, cmd/phara-messenger plus only exact small
guard tests TestBoardLiveFactoryDefaultOff,
TestOrdinaryPresenceDefaultOffAndDNDUnavailable,
TestPresenceDirectStartupRequiresReviewedRelease,
TestWorkspacePermissionsNeverElevate,
TestCombinedOrdinaryMentionStartupDefaultOff; ALL PASS. Strict combined
TypeScript noEmit PASS. No actual browser/PG, device/media, broad tests,
network or deployment. Prior standalone Board R0 51/51 web tests and normal
web build preserved; not repeated. Static M071 source package checker PASS
exact five files, exact M070 relation inventory, no duplicate owner SQL or
migration registration (only two proposals).

Managed schema prerequisites:
- Presence M070 proposal docs/proposed-070-presence-status.sql exact SHA256
  360884619df0c9e82dfd7a0c2e1512801f572f526afee319966cff45ed66ce36,
  eleven exact phara_presence_review_* relations, three unlogged.
  Exact current owner shape/ACL/persistence verification and source
  catalog pin from real isolated migrated70 are required, plus explicit
  volatile relation content exclusion/retirement/epoch recovery and
  durable choice preservation. This is not a measured catalog pin.
- Board M071 proposal docs/proposed-071-board-r0.sql exact SHA256
  b2f56c1e33baa6b2e41c127b3fdf44ef556a5a654938bd4766042817a1722695,
  14 tables/one domain/six funcs/14 triggers, predecessor70 and five
  immutable input blocks. Catalog query hash
  8b64807dd63c6a6cd754ff662321b4ad60b42cad0fa9069037ef5c21c7dcd3cc;
  owner ACL query a14db7982b6c5cb3ecbae9c312158c55338d7cd7e761a3c82f96db65c47ef892;
  isolated restore ACL review
  75eda8a9a6bf52812719e4efe411faa2d46ceb710a3b8af01b95a4d46b00cc74.
  Actual Board catalog pin unknown until grouped real migrated PG17.12;
  no provisional hash activation.
- Grouped managed migration must verify exact69 old and approved quiesced
  backup/restore, apply M070 then M071 with independent per-step approved
  source/catalog/ACL gates and ledger append after validation. Historical
  M066/rank/voice M069 exact pins/revokes remain valid; adjust only exact
  final ledger conditions, not broaden. Managed recovery must prove
  Presence volatile exclusion/epoch, Board owner ACL and six function
  PUBLIC EXECUTE revokes, exact previous data and restore admission.
- Current DirectOwnerReleaseSchema/proposedPresenceSchema=70 proposed,
  messenger=9. Final grouped measured/approved M071/9 must explicitly
  repin both owner and direct readiness exact schema to71; no generic >=.
  Current visualBoardRegisteredSchema=0 denies unmanaged activation until
  exact measured managed registration sets71 and actual catalog/ACL check.
  Current M069 ordinary migrator remains untouched.
- After actual managed schema+restore+final ordinary startup approval,
  new binary deploys OFF, then deliberate Presence self flag1 and Board
  read/comments/live flags1 through managed recreation. Presence direct
  still OFF until separately actual private mTLS topology/peer readiness
  and signed scope proof, mention audience/sender/worker still OFF until
  later exact separate feature/schema gate. Board member-manager explicitly
  provisions per-space policy; root objects/lines/comments/history become
  user-facing bounded R0. No claim any feature is active today.
## Alignment to actual #221 user UI release

Exact new current main dbd19ce15bbb694aa260161bf9fa1e0283f743bad862259eb1943cc72b313ed2,
tree 318185e675630c23d2202590836260afa48c868e01119b2d171e1613d4179e85.
Prior combined source b4c69be16c552c8f616e428f3aacb10fe7ce52311765864b418c56b1e2c2999a
(tree c7458eae6e950edc097de4359050afb32d7deb643d557f23620741cd4b5b1f25).
Exact current public main verified before local source fetch. New isolated
branch rooted at #221, patch applied with four explicit additive conflicts:
auth/http.go includes actual serverScope in existing session response and
both Board/Presence capabilities; web/app.ts preserves notification server
scope reset/revalidation and current account/epoch, Board scrub and capability
reset, Presence current capability now specifically requires the verified
serverScope; messenger/app.ts preserves current platform serverScope and badge
scope, Presence candidate requires that same verified identity scope;
web/package.json preserves all current tests including #221 badge tests and
adds selected existing Board/Presence tests. All #221 participant modal/pin/
peer-profile/message actions/chat/index and badge settings source paths,
current task notification code and profile-details tests remain byte-identical
to exact #221 main. Messenger CSS only additive presence style. No special
mention runtime or capability. Current main deploy/native infrastructure and
current voice untouched.

Exact combined Windows Go1.27.5 scoped offline compile across all seven
packages and same five small selected guard tests PASS on #221 alignment.
Strict TypeScript noEmit PASS. No broad browser/PG/media or extra fixtures.
No numbered migration, catalog hash, deploy or activation. The unchanged
M070/M071 SQL proposal/query paths and hashes above remain exact; root should
use this final combined source revision for the single managed paired fixture
and exact catalog/ACL/backup transition review. Ordinary UI release #221
remains independent until grouped managed schema and recovery approval.