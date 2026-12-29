# One-time local encrypted workspace recovery before messenger activation

This is an explicit standalone operator maintenance tool, **not** a new recurring workspace backup policy. The existing S3 backup format, default configuration and lifecycle are unchanged. The local point uses the existing format-1 database and attachment archive with independent HMAC-SHA256 marker authentication. Only the encrypted archive, size/hash/schema metadata and tag persist under `.workspace-backups`. Loss of the VPS/disk destroys this point; it is not disaster recovery.

Use a separately approved backup image built from `deploy/backup.Dockerfile`, and the reviewed exact workspace utility sources placed under `/opt/phara`: copy `deploy/backup.py` to `deploy/workspace-backup-common.py` and `deploy/messenger-backup.py` to `deploy/workspace-backup-storage.py`, plus `deploy/workspace-local-backup.py` and `deploy/workspace-local-backup.compose.yaml`. Never overwrite any existing installed workspace or messenger script; preserve these exact recovery modules with the one-time point. Never alter the live Compose project for this test. Verify the approved image, actual live project `phara` volume `phara_app-data` and network `phara_default` (including actual PostgreSQL endpoint and project labels) before running. The backup container connects to that existing network and has only read-only attachment and database sessions; the restore project uses its own internal network and volumes, with no external ports or production network.

Under an exclusive existing deploy lock, create the dedicated storage once (never overwrite data or accept a symlink). Reuse the authorized **public** age recipient file `.backup.recipients` (regular file with no symlink, readable by UID 10001). Generate a **separate** random HMAC key once, not the messenger HMAC, never display it, retain its recoverable protected key material separately from the point. Keep the age private identity on the authorized recovery machine; supply it through stdin, not an env value or a persistent VPS file.

```bash
cd /opt/phara
test ! -e .workspace-backups && test ! -L .workspace-backups
sudo install -d -m 0700 -o 10001 -g 10001 -- .workspace-backups
test ! -L .workspace-backups && test "$(stat -c '%u:%g:%a' -- .workspace-backups)" = 10001:10001:700
umask 077
python3 -I -c 'import os,secrets; fd=os.open(".workspace-backup.auth.env",os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600); os.write(fd,b"PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY="+secrets.token_hex(32).encode()+b"\n"); os.fsync(fd); os.close(fd)'
capture=(docker compose --project-name phara-workspace-backup --project-directory /opt/phara --env-file .env --file deploy/workspace-local-backup.compose.yaml)
"${capture[@]}" run --rm --no-deps -T workspace-backup create
"${capture[@]}" run --rm --no-deps -T workspace-backup status
```

Record the exact point printed. Both commands require the exact non-swappable 256 MiB tmpfs, no process swap, 512 MiB cgroup memory, at least 768 MiB host available memory, at least 1 GiB disk reserve and encrypted archive strictly under 96 MiB. The plaintext custom dump and extracted archive never leave bounded tmpfs. The existing exported read-only snapshot and full inventory cover both database and attachments; if concurrent attachment changes invalidate the archive, fail closed and plan a short reviewed quiescence. No automatic cleanup or rotation: one committed point only; any prior or interrupted creation blocks a second create. Preserve and inspect it rather than delete. The local sidecar authenticates the exact ciphertext hash, size, point, schema, version and service, separate from legacy S3 format-1 unsigned markers.

Restore rehearsal: create a unique lowercase alphanumeric suffix of 6–32 characters; verify no project/volume/network with that name exists, then create an independent mode-0600 literal `.workspace-restore.env` containing only `PHARA_WORKSPACE_RESTORE_PASSWORD=<fresh random hex>` (not the production DB password) and optionally reviewed local image tag. Do not source `.env` or use the live project. Recheck host memory/disk headroom with isolated PostgreSQL running. If insufficient, stop only this disposable target and defer activation. The restore tool demands an empty PostgreSQL database and a fresh isolated attachment volume. The only persisted plaintext is the intentionally restored DB and attachments in this isolated project; delete those exact rehearsal volumes after verification and approved cleanup.

```bash
project=phara-workspace-restore-abcdef123456
recover=(docker compose --project-name "$project" --project-directory /opt/phara --env-file .workspace-restore.env --file deploy/workspace-local-backup.compose.yaml)
"${recover[@]}" up -d --wait --no-deps restore-postgres
"${recover[@]}" run --rm --no-deps -T workspace-restore restore "$POINT_ID" < /path/to/authorized.agekey
```

The operator should preferably stream the private identity over an approved secure connection from the recovery machine. Restore checks HMAC, ciphertext hash, exact safe archive names, encrypted manifest hashes/inventory and schema, PostgreSQL compatibility and empty DB, performs a single-transaction restore, and compares actual inventory/schema afterward. A failure leaves only the isolated project to inspect; never activate or use its volumes as live volumes. Stop and clean only the exact disposable project after successful verification. Fresh status plus actual restore success, with exact point/schema recorded, is mandatory evidence before first activation. This does not install backup timers, move production data, or provide an offsite copy.

Synthetic tests: `python3 -B deploy/test-workspace-local-backup.py` (Linux directory-fd tests with fake age and PostgreSQL operations). These cannot replace a real VPS PG/age/Compose rehearsal.

The project-scoped recovery scratch uses Docker's local volume driver with a bounded "noswap" tmpfs and no copy-up. The kernel mount flags and memory/swap limits are verified at runtime; backup and status commands are serialized by the exclusive deployment lock. The scratch volume is unmounted after the last container exits, leaving no plaintext on disk. A synthetic Compose/Docker test checks the actual mount and a fresh mount after writing a marker.

### Reviewed restore privilege invariant (schema 49–67)

The archive and restore intentionally continue to use `--no-owner` and
`--no-privileges`; arbitrary source ACLs/owners are not preserved, and no new
archive fields, keys, capture or status behavior are introduced. A known
security-sensitive exception is M066 `public.phara_account_deactivation_revoke()`,
whose migration explicitly revokes PUBLIC EXECUTE. PostgreSQL's normal function
creation default otherwise gives PUBLIC EXECUTE after restoring schema 66/67,
even from an authentic archive. The reviewed workspace restore now checks the
exact authenticated schema and isolated `phara` connection/database/function
owner, zero-argument trigger return/signature, known function body hash and
metadata (including SECURITY INVOKER), attachment to the expected account
trigger, and absence of unexpected target explicit ACLs. Only then does a
separate single PostgreSQL transaction revoke PUBLIC EXECUTE on that **one
schema-qualified function** and verify its owner-only ACL. No grants, role or
default privilege changes, broader function selection, or source owner mapping
are attempted. The documented isolated Compose bootstrap role is `phara`; a
non-superuser `phara` database owner also works. This is a target-role invariant,
not proof of the original source owner or arbitrary omitted source grants.

For authenticated legacy schemas 49–65, the expected M066 function/trigger must
be absent and no ACL is changed. Future schemas above 67 are refused before
opening the ciphertext/decrypting or modifying the target until their restore ACL policy is
reviewed; an older helper cannot imply security compatibility with new schema
objects. Any mismatch or failure stops restore before the success point is
printed. The generic archive restore transaction may already have populated
its isolated DB/attachments; do not activate that failed target or expose its
volumes/network. The current tool does not automatically clean or repair
unexpected grants. Preserve the authenticated point, review and retry in a
fresh isolated project only. This does not change the default S3 or messenger
backup/recovery policy, production migration/admission, or authorize any new
production backup or restore. Existing installed recovery modules and approved
points must be preserved; use a separately reviewed exact helper candidate for
an authorized rehearsal.

The dedicated hosted regression builds the existing application/backup images,
replays historical schema 65/66 migration SQL and actual schema67 app migration,
creates authenticated encrypted fixture points, and restores them using both
isolated bootstrap and non-superuser owner roles. It compares public schema,
table/sequence and strict application ACL metadata plus attachment bytes; for trusted extension-member functions only, compare effective ACL with the actual bootstrap owner normalized (the intentional generic owner mapping remains unchanged). It checks actual restricted
role trigger attachment denial, reproduces the previous helper's M066 drift
using the same archive, and refuses malformed catalog/archive and preexisting
foreign target default grant. No real data or credentials are used.
