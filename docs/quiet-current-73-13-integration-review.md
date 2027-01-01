# Current exact Workspace73 / Messenger13 integration review

Source-only integration of M013 discussions with the current DND review. No
production deployment setting, migration approval, ordinary route or delivery
activation is implied. M010–M012 historical proofs, backup manifests and
fixture-only migration targets remain unchanged; current writer admission
never accepts 12. Current Direct Presence signed readiness requires 73/13.

## Current hosted paired regressions (separate fresh fixture pairs)

Provision **four independent disposable pairs**, never reuse a pair between
the commands. Each test writes synthetic account, epoch, fence, message or
receipt state. Build the exact integrated source (including the tagged test
adapter), not a live/production image, and keep the existing hosted network
and database role guards.

- Workspace exact measured schema73, restricted owner `phara`, database
  `phara`; Messenger exact measured schema13, restricted owner
  `phara_messenger`, database `messenger` owned by the independent bootstrap
  role. The predecessor sequence is the existing exact 72/11 -> 73/12 ->
  Messenger13 registry with individually scoped **fixture-only** M073, M012
  and M013 measured approvals; after migration remove approvals and verify
  current exact admission. Do not copy fixture DDL or pins to production.
- As the verified disposable database bootstrap owner set the **database
  comment** `phara-signed-fence-synthetic-fixture` on BOTH databases. Do not
  add a marker relation: the current Messenger13 catalog disallows extra
  tables, and current paired owner adapters also require the old
  `public.quiet_owner_synthetic_fixture` marker table to be absent.
  Existing historical owner-only tests remain separate and may require their
  original marker and fixture environment.
- Require fresh synthetic inventories (no accounts, channels, legacy quiet
  contexts/events or prospective epochs; capture disabled); the tests create
  only the specific prerequisite fixture rows after exact catalogue checks.
  Each pair uses the same configured valid server scope, hosts `postgres`
  and `messenger-postgres`, restricted-role 64-character synthetic credentials
  `PHARA_PAIR_OWNER_PASSWORD` / `PHARA_PAIR_WRITER_PASSWORD`, and
  `PHARA_QUIET_WRITER_SCOPE`. Set `GITHUB_ACTIONS=true`,
  `RUNNER_ENVIRONMENT=github-hosted` inside the isolated hosted runner. For
  the paired runtime test use its existing loopback `app` alias and pinned
  synthetic peer mTLS fixture; do not attach a real external service.

Run exactly one of these per fresh pair:

```sh
PHARA_QUIET_PAIR_FIXTURE=1 go test -tags phara_quiet_pair_fixture ./internal/messenger -run '^TestProspectiveRingActualPairedRuntime$' -count=1 -v
PHARA_QUIET_FENCE_PAIR_FIXTURE=1 go test -tags phara_quiet_pair_fixture ./internal/messenger -run '^TestProspectiveFenceActualPairedReceipt$' -count=1 -v
PHARA_QUIET_EPOCH_PAIR_FIXTURE=1 go test -tags phara_quiet_pair_fixture ./internal/messenger -run '^TestProspectiveEpochActualFreshOwnerPairedAdmission$' -count=1 -v
PHARA_QUIET_VIRGIN_PAIR_FIXTURE=1 go test -tags phara_quiet_pair_fixture ./internal/messenger -run '^TestProspectiveEpochActualVirginClosurePair$' -count=1 -v
```

The terminal epoch test explicitly creates its synthetic closed legacy
predecessor, whereas the virgin test requires legacy absence and creates
a real terminal no-delivery closure only after fresh owner authentication.
Do not pre-seed either prerequisite or use a marker on normal/live databases.
Each test needs its own fresh exact M013 cluster, even after another passed.

Also run the independent current discussion/compatibility/regression
commands on their required fixtures, or the unit-only default suite on an
isolated checkout:

```sh
go test ./internal/messenger ./internal/presence -run 'TestDiscussionReview|TestM013ExactSeparateApproval|TestDirectReadyMatchesRegisteredSchemas|TestM003UpgradeWithExistingChannel' -count=1 -v
go test ./internal/quietdelivery ./internal/auth -run 'TestProspective(Fence|Epoch|Virgin|Policy)' -count=1 -v
go test ./...
```

The local writer attempt PostgreSQL test is likewise separate: exact
Messenger13 Unix-socket owner fixture, database comment above,
`PHARA_QUIET_WRITER_PG_FIXTURE=1`, hosted flags and scope, and
`TestProspectiveRingAttemptActualPostgres`. Historical schema73/12 and M013
predecessor/recovery tests are independent predecessor/restore proofs.
The old prospective M012 measurement script is not a current 73/13 fixture
provisioner. No production migration or release is performed by these
instructions; review results are evidence, not consent.
