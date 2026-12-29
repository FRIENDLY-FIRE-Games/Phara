# Recovery anchor with actual isolated PostgreSQL restores (draft)

Test-only successor to the local ext4 anchor primitive and PR169 exact
`8d22e53ce8ed1f728cee6166c64f7e63d2e4d45cf10abf5674eb9e2208bbf271`.
The actual current main 6aa440e4 keeps identity schema 67 and Messenger 9;
this branch does not alter production main, schemas, flags, routes, recovery
programs or production/admin data. No production backup or deployment.

## Scope of the actual proof

The dedicated existing hosted Linux proof harness admits exact owned
postgres:17.12 host-network container, literal loopback port 55439, unique
cluster label and marker, exact default Docker context, exact database
identity and fresh target. This isolated addition runs only with
`PHARA_TEST_CACHE_RECOVERY_PG=1` on genuine hosted Linux, not Android or
Windows jobs. Four fixed new DB names are required absent. The two source
databases are independently migrated through actual identity and Messenger
migration code. Add a narrow synthetic echo table in each only in the
fixture. The synthetic echo table is not a proposed production migration,
and does not prove a production role separation or binding API.

Create an actual single synthetic identity/account/session, real cookie
ticket, current identity introspection and independently migrated Messenger
database. No real user, production archive, server or session. Take actual
custom-format pg_dump of the two owned disposable databases in process
memory, before the next pending generation; restore each into a separately
admitted, initially empty, isolated PostgreSQL database using single
transaction pg_restore. No drop/reuse of existing databases and no changes
to production backup scripts. The existing owned Docker fixture cleanup
removes only its own container and volume.

Real echo observations from both restored DBs are checked against the
non-DB ext4 anchor. Identity-only restore, mixed old/new counterpart, both
old restored echoes and partial binding cannot activate the pending record;
stale one/both DB echoes also cannot admit against a later active anchor
and fresh external witness. Logical test target selection is only fixture
routing, not real proxy/traffic cutover. The same exclusive lock is held for
pending begin, restore and forward binding. Caller-generated witness is
synthetic only; it is not a real independent monotonic authority.

Before forward binding/activation, an actual restored identity cookie can
again mint an actual signed ticket against the recovered old session, which
demonstrates the dangerous session resurrection. Delete exactly that one
synthetic restored session through the existing DB trigger, verify the old
cookie cannot mint a ticket and the just-observed actual signed ticket fails
actual live introspection; deliver the actual outbox revocation to the
restored Messenger DB and check its real session projection. Create a fresh
synthetic session and require current actual ticket/introspection and a
different session binding. This is not a production session reset/key
rotation or complete post-backup privacy-history reconciliation; old signing
key continuity across the two fixture invocations is deliberately not
asserted. Real private history/deletion/ACL and role/routing gates remain.

The fixture uses actual Node AES-256-GCM on synthetic constant text only.
No decryption process starts without exact record lineage, a double fresh
synthetic witness and both actual current service echoes. The old envelope
cannot open even when both new echoes and witness are active; new envelope
cannot open before fresh current witness, or against restored old/mixed
echoes. After a successful decrypt, the fixture rechecks fresh authority;
a lost witness during that interval denies success and the synthetic
plaintext is not returned/logged. This is not production UI/cache release,
native key ownership, grant enrollment, transport or receipt integration.

## Validation

Local Ubuntu WSL2 Linux/ext4: anchor process/filesystem/disposable SQLite
suite 8/8 PASS (2.345s), focused actual Node AES-GCM and non-hosted Docker
guard tests 2/2 PASS (0.677s), Python parse, Bash syntax and git diff check
PASS. Local PostgreSQL/Go toolchain are unavailable; actual Pg dump/restore,
Go session/outbox proof and current-head complete CI must complete on hosted
Linux before claiming the new integration. Existing #169 exact candidate is
separate and 12/12 green. Local tests do not imply hosted proof success.

The new proof requires exact fixed markers in the existing hosted CI
harness. Logs contain only fixed phase/pass/refused markers, never dumped
contents, session token, signed ticket, cryptographic key or payload.

## Remaining non-negotiable gates

A real independently non-rollback authority and external rebootstrap for
whole-host loss/rollback do not exist. Real role/lock/routing boundaries,
actual echo schema and privileges, revoked credentials and post-backup
delete/hide/ACL history reconciliation, true power-loss behavior and
packaged client cold-start privacy/performance must still be reviewed and
verified. Restored data is not automatically safe/current; the prototype
cannot detect a simultaneous rewind of the host and its witness. Production
private cache and offline grant stay OFF. No merge or deploy authorized.
