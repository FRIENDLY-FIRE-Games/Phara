# One isolated paired schema transition measurement (review-only)

Depends on the final combined **Presence + Board** source, its exact old
deployed release and target-compatible reviewed encrypted recovery helpers.
The current production pair stays workspace69/Messenger9. No newer migration
is registered by this fixture. Do not execute until the combined source is
complete and the owner/parent approves the one needed fixture and environment.

## Exact staged inputs

`schema-paired-transition-local-review.py` is a local WSL Docker Desktop
fixture using previously proved cached immutable Linux images:

- PostgreSQL 17.12 config ID `sha256:4b444e65387d720c34e85ca9a6ae6b1c232d0d02d23f874dbaf8779a34c35359`, exact RepoDigest index `postgres@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57`.
- Go 1.27.5-bookworm config ID `sha256:0a8feea804651ce50932b36253b27566fe2bdca8289455a324aae2da2375dbce`, exact RepoDigest index `golang@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e`.
- Previously proved synthetic recovery tooling image config ID `sha256:23ce784f518ec2fccdf1b917a150618d33185fe3ebc01ace0d9d23202551335e`, exact local fixture label `phara.local.rank.backup=c61b97425bf5`, runtime UID10001. This image supplies only pinned PG/age/Python tooling; exact old and target helper sources are independently mounted and hashed.

All images must already be cached; refuse if alias/identity unavailable.
No pull, Docker startup, retag, image build or automatic environment change.
Before approval, confirm available local Docker storage and memory, exact
current Desktop WSL context, source worktrees (clean, exact committed LF
bytes, no untracked source), local shared Go cache paths. Source builds are
offline pinned Go only, no browser/Node/native media build. All runtime
connections on unique labeled internal-only network bridges, no published
ports or default route; builds/key helpers use network none. No remote
Docker, host data directories, real data or credentials. At most four
bounded 768 MiB synthetic PostgreSQL instances coexist; old source PG pairs
are removed after verified old restore before new target pair is created.
Temporary helpers have unique labels/names; cleanup only exact owned
containers/networks/volumes and verifies none remain.

Create **one** exact committed canonical compact sorted JSON fixture manifest
in `deploy/load/schema-paired-transition.review.json` in the final combined
source. No manifest is supplied yet because final catalog/ACL/backup helper
measurements have not landed. Top-level keys:

- `oldRevision`: exact actual prior stable source revision; `oldSchema`:
  {"messenger":9,"workspace":69}; `targetSchema`: reviewed future pair
  (expected workspace70/71 grouped target, Messenger9 if unchanged; use
  actual final agreed pair).
- `registered`: false for measurement-only proposed SQL; true only after
  actual compiled target migration registrations and exact approvals exist.
  Measurement does not autoselect/approve any migration or claim actual
  target binary success.
- `steps`: ordered contiguous per-domain entries `kind,version,path,sha256,
  approvalSHA256`. Path/hash exact source proposed SQL bytes; approval null
  for measurement, exact compiled version interlock pin for registered mode.
  Proposal mode applies only to a restored **synthetic** old database with
  synthetic ledger insertion. It must not include ordinary registration.
- `oldChecks`, `targetChecks`, `restoreChecks`: lists of
  `kind,type,role,path,sha256,expected`. Kind workspace/Messenger; type
  catalog/acl/invariant; role exact workspace owner `phara` or reviewed
  Messenger role `phara_messenger` / `phara_messenger_bootstrap`.
  Each source query file exact hash, no arbitrary local SQL. Old and target
  must contain catalog and ACL checks for both databases. Catalog expected
  digest may be null only in measurement mode; ACL/invariant expected `t`.
  Preserve M066 ACL, M068 rank code/trigger, M069 voice owner ACL/catalog,
  plus new Presence and Board final catalog/ACL. Old existing M069 catalog
  pin remains exactly 205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3;
  old Messenger catalog may be independently measured in this same run if
  not already pinned. Restore checks include both domains' explicit
  invariants, not generic ledger alone.
- `oldSeed` and `targetSeed`: list `kind,path,sha256` for both domains'
  synthetic SQL. Old seed should preserve meaningful old69 voice owner
  prepared/approved/claimed/terminal history, old sessions, rank/
  workspace sample and durable Messenger current channel/member/message.
  Use the already reviewed M069 seed if compatible with combined seed;
  don't repeat historical M068 tests. Target seed covers newly proposed
  Presence durable catalogue/preferences and Board durable records; if
  Messenger unchanged, explicit reviewed no-op seed is acceptable.
- `targetVolatile`: exact reviewed lists of workspace/Messenger relation
  names whose row content is intentionally retired or reset on restore,
  including prior69 old exclusions. No generic skipped tables; explicit
  restore invariant SQL checks retirement, old session/permit safety and
  new presence ephemeral state, while Board durable data must roundtrip.
- `oldHelpers`, `targetHelpers`: maps exact mounted filenames
  backup.py, messenger-backup.py, workspace-local-backup.py to
  `path,sha256` entries in exact old/target source roots. The reviewed
  target helper must actually support its proposed final schema and known
  ACL restore policy; do not lower or bypass existing schema guards.
  These exact source stacks produce authenticated encrypted receipts via
  the new adapter; independent restore code remains the existing reviewed
  helper, not a mock.

## One run after inputs complete

In the approved local environment only:

```sh
PHARA_SCHEMA_PAIRED_LOCAL_FIXTURE=1 python3 -B deploy/load/schema-paired-transition-local-review.py \
  --old-source <exact-clean-old-worktree> \
  --target-revision <exact-combined-head> \
  --manifest deploy/load/schema-paired-transition.review.json \
  --cache <existing-shared-local-test-cache>
```

The fixture builds old compiled workspace/Messenger binaries once offline,
initializes old69/9 directly (existing M069 exact approval only inside
synthetic source), binds shared synthetic scope, seeds both old databases,
verifies exact old catalog/ACL, captures authenticated old encrypted pair,
restores both independently, compares old durable data/schema/application
ACL and old source unchanged, old active permit retired. Old source
databases then removed, not migrated. Apply exact future proposed SQL only
to restored copies in measurement mode, or actual compiled target explicit
interlock (wrong/missing pin refusal first and unchanged old ledger) in
registered mode. Verify exact target ledger, old changed-domain binary
refusal, new target catalog/ACL, target durable seed. Capture/restore target
pair once with exact target helper; compare schema, durable row/sequence
digests and application ACL, repeat target measured query digests and
explicit retirement/invariant checks. Registered mode also verifies
idempotent target binary on restored target; measurement mode does not claim
registered compiled migration.

Only bounded synthetic catalogue/receipt hashes and result/cleanup evidence
are printed. The output is **not** a production recovery receipt or approval.
If target catalogue digests were unknown, measure them once and freeze exact
reviewed pins in source registry and compiled guards; if target helper
fails restore or new ACL/catalog differs, stop and retain red evidence,
correct concrete issue before any separate retry. No source measurement
registers a number, migrates real DB, tests external media or activates
Presence/quiet/calls. Current M069 voice and rank pins remain exact.
