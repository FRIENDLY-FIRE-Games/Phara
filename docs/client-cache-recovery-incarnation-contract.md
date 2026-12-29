# Cross-service cache recovery incarnation — readiness contract (draft)

**No activation.** This is a review contract and pure executable state-model
test, not a backup, restore operation, migration, external authority provider,
production route or client cache permission. Current schema Workspace66 and
Messenger7 are untouched. No active deployment/backup/import/restore code is
changed. The previously accepted fresh receipt/live identity tests remain
valid only as current observations, not proof of durable restore lineage.

## Why the current implementation cannot prove restored lineage

The actual Messenger backup utility exports one consistent PostgreSQL
snapshot and dumps the complete independent DB. Its authenticated marker
binds scope, schema, PostgreSQL major, point, size, and ciphertext checksum.
Restore verifies the marker and manifest, requires an isolated empty target,
runs one pg_restore transaction and checks the actual restored scope/schema
and inventory. It intentionally restores the same stable server scope.
Authenticated older points are valid recovery inputs; this is not inherently
an anti-rollback ledger. Neither a backup's timestamp nor its HMAC establishes
whether a previously issued private receipt is still valid. No independent
generation or recovery activation gate exists there today.

Workspace draft lineage/epoch/sequence live in its DB, and Messenger member
ID/join timestamp/context revision live in its own DB. Any appropriate old
dump can reproduce all those values, along with a formerly active identity
session or deleted message row. A random lineage per process restart would
invalidate everything after routine restarts; a random lineage persisted only
in either restored DB would be rolled back. The two DBs are separately backed
up and restored, not an atomic shared recovery point. Merely rotating
Messenger cannot protect against an old identity DB accepting revoked
sessions; merely rotating Workspace cannot protect old Messenger visibility.

## Required independent authority

For **sanctioned database-only restoration** one narrowly scoped trusted
deployment coordinator could maintain a durable, atomic, non-reused anchor
**outside both database snapshots**, and gate recovery/routing. Such a provider
does not exist in this repository. A protected host-owned state store may be
sufficient for this threat model only if the DB restore operations cannot
restore, reset, edit or impersonate it. A host-wide disk/image disaster or
external authority rollback needs independent recovery authority elsewhere
or complete trust rebootstrap; we cannot infer freshness from the same
restored host. Do not select or provision external services in this draft.

Minimum shared anchor:

- stable configured server scope (existing UUID, identity not recovery epoch);
- monotone positive JS-safe generation, never silently wrapping, plus two
  independently generated nonzero UUIDs, one each for Workspace/identity and
  Messenger;
- pending or active phase; compare-and-swap against the exact current anchor
  under an independently durable exclusive recovery fence. No public write,
  client-supplied generation, DB-derived seed, fallback or automatic reset on
  missing/corrupt state. A process restart reads the existing authority.
- Two DB-owned service-specific **echoes**, each exact scope/service/generation
  and corresponding lineage. They do not prove anything by themselves.
  Workspace's existing draft ACL lineage must match the Workspace echo
  (privileged rotation must bind to the reviewed fresh anchor rather than
  an unrelated random value). Messenger's current receipt incarnation
  must match the Messenger echo. The ACL epoch or context revision and member
  interval still fence ordinary changes inside a generation, independently
  of this recovery fence. Do not replace those checks with the anchor.

Suggested future migration shape, *not an executable migration*: one protected
singleton binding per service with exact scope UUID, generation bigint
(1..9007199254740991), service discriminator and nonzero lineage UUID;
read-only exact observation by the proof service; narrowly privileged bind
only by a reviewed recovery coordinator. Identity/Workspace and Messenger
must not gain SQL access to each other's business tables. Use an authenticated
internal observation or coordinator-mediated comparison rather than
cross-DB privileges. The current Messenger runtime DB owner and restore role
are not separated sufficiently to protect such a binding; role/trigger
ownership, activation gate and restore workflow need independent review first.
No new migration numbers are allocated here.

## Sanctioned transition and failure cases

1. Under a reviewed exclusive deployment/recovery lock, stop/fence both live
   routes/services and proof issuance. Atomically put the external anchor in
   a fresh **pending** generation, with fresh distinct binding UUIDs, before
   any permitted restore writes. Verify durable commit before continuing.
   Missing authority, exhausted generation, uncertain exclusive owner,
   concurrent operator or ambiguous state means no restore activation.
   Prevent stale privileged workers from making writes even after a later
   activation: the exclusive recovery lock must cover the entire recovery
   attempt and all bind/activation operations, not just anchor mutation.
2. Run the existing approved isolated restore(s), including authenticated
   archive and inventory checks, on exactly identified isolated targets.
   If *either* service is restored/reset, invalidate the generation of both.
   Verify the other unchanged service as part of the same cutover. No public
   traffic until the relevant schema is migrated and both DB bindings have
   been set to the exact pending anchor by the privileged coordinator.
   A failed/partial/crashed recovery remains pending and denied; on retry
   resume the exact pending attempt under exclusive ownership or supersede it
   with another fresh pending generation; never set the old anchor active.
3. Before activation, prove current identity/session/outbox integrity across
   the chosen coordinated recovery point. An older identity DB may revive
   sessions that were revoked after its snapshot. Require a reviewed
   conservative invalidation/re-authentication of old human sessions and
   other affected credentials, capability verification key/session fences
   and reconciliation of revoke/hide/delete/ACL event history. If preserving
   post-backup revocations and privacy-relevant deletions cannot be proved,
   do not enable private cache or expose restored data as current. A fresh
   cache lineage alone cannot make recalled cookies invalid or guarantee that
   a restored record was never deleted in the lost interval. This is a
   separate ordinary service recovery/security gate; existing restore CLI
   does not establish it.
4. Read both actual exact service echoes from the restored targets. Verify
   all existing recovery, security, schema, role, and routing gates; atomically
   activate only the same pending anchor via compare-and-swap. A stale
   completion cannot activate a superseding recovery. Stop the old target
   and verify exact intended routing before lifting the gate. If any step
   cannot be verified, stay pending. Existing restore scripts must not be
   activated by the fixture.
5. Every future proof enrollment/inspection must obtain fresh independent
   trusted anchor and service-binding observations, before and after the
   actual existing live session/content checks and before handing authority
   to the host. Require exact active generation, scope, both service
   bindings/lineages and current ACL/receipt provenance throughout; reject
   pending, inconsistent, missing, old, partial, swapped or stale readings.
   The host must additionally compare fresh proof against encrypted record
   lineage/epoch and current scope/session/selection immediately before/after
   crypto, purge when invalidated, and never render prior private contents
   without online authority. A matching recovery fence is only one necessary
   condition, never a substitute for cookie/capability/ACL/digest/expiry.

Once the fresh independently committed anchor is active, an actual DB snapshot
from a previous sanctioned generation echoes the old binding and cannot
admit an old receipt even if its message IDs, versions, ACL and digest happen
to match. **An unsanctioned rollback within the same active generation can
still reproduce the same binding**. Neither this model nor the current repo
detects that. Prevention requires the real deployment/restore and DB-admin
trust boundary, and external anchor rollback must be impossible in the
supported recovery model. A host-level snapshot that rewinds the external
authority too is outside that model. On missing/uncertain authority, deny
cache and perform separately reviewed trusted rebootstrap (new trust and
lineages, revoke old credentials and force purge) before any reactivation;
never trust the recovered binding alone.

## Executable review evidence and explicit blockers

`internal/messenger/cache_recovery_lineage_contract_test.go` is test-only:
pure bounded compare-and-swap state transitions (no I/O), two distinct service
bindings, same active cross-process observation, pending/incomplete/obsolete
completion denial, simulated crash/retry, superseding pending attempt,
old/mixed/swapped DB echo and foreign scope denial, malformed/missing anchor,
stale read and generation exhaustion. The ordinary Go hosted CI includes
this test; no PostgreSQL, actual host store or backup operation is run. The
existing real identity/receipt fixture remains unchanged. Model tests do
not prove a durable external store, actual process/reboot or restore.

Before implementing a real migration or route we need an explicitly approved
non-rollback authority design with durable/atomic commit, recovery privilege
separation, actual deployment lock/routing and coordinated identity recovery
integration, actual synthetic isolated restoration/rotation/restart tests
using both independent stores, explicit handling of host-level disaster
and post-backup security events, and real native host fresh-check/purge
acceptance. Until that is approved and proven, keep private persistent cache
disabled; existing warm in-memory authorized views remain useful.
