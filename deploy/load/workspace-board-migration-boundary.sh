#!/usr/bin/env bash
# Disposable GitHub-hosted CI ONLY. Actual prior binary, synthetic M068 boundary,
# quiesced fresh recovery point, old-binary refusal and isolated rollback.
# Not a production migration, activation, policy change, or backup schedule.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
prior_revision=6aa440e46bff9f54580e9696dd1fdc205a8e7ebe4839491f5c07a30110d0ac82
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-prior:ci)" == "$prior_revision" ]]
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-backup:ci)" == "$revision" ]]
docker image inspect postgres:17.12 >/dev/null
work=$(mktemp -d /tmp/phara-board-migration.XXXXXXXX)
nonce=$(openssl rand -hex 6)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-board-migration\.[A-Za-z0-9]{8}$ ]]
source_net="phara-board-migration-source-$nonce"; restore_net="phara-board-migration-restore-$nonce"
source_db="$source_net-db"; restore_db="$restore_net-db"; app="$restore_net-app"; source_app="$source_net-app"; reject_app="$source_net-reject"
scratch="phara-board-migration-scratch-$nonce"; label="phara.board-migration=$nonce"
for name in "$source_db" "$restore_db" "$app" "$source_app" "$reject_app"; do if docker container inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
for name in "$source_net" "$restore_net"; do if docker network inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
cleanup(){
  rc=$?; trap - EXIT
  for name in "$app" "$source_app" "$reject_app" "$source_db" "$restore_db"; do
    if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.board-migration"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$name" >/dev/null || rc=1; fi
  done
  for name in "$source_net" "$restore_net"; do
    if [[ "$(docker network inspect -f '{{index .Labels "phara.board-migration"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$name" >/dev/null || rc=1; fi
  done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.board-migration"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  if [[ "$work" =~ ^/tmp/phara-board-migration\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
    for dir in ciphertext source-data restore-data; do if [[ -d "$work/$dir" && ! -L "$work/$dir" ]]; then sudo -n chown -R "$(id -u):$(id -g)" "$work/$dir" || rc=1; fi; done
    rm -rf -- "$work" || rc=1
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT; trap 'exit 143' TERM
mkdir -m 700 "$work/ciphertext" "$work/source-data" "$work/source-data/attachments" "$work/restore-data"
touch "$work/source-data/.phara-volume" "$work/restore-data/.phara-volume"
attachment_id=$(printf 'A%.0s' {1..43})
# Real, deterministic PNG bytes; existing workspace attachment inventory is
# exercised alongside Board database-only rows, not substituted with a fake dump.
python3 - "$work/source-data/attachments/$attachment_id" <<'PY'
import struct,zlib,sys
def chunk(kind, body):
    return struct.pack('>I',len(body))+kind+body+struct.pack('>I',zlib.crc32(kind+body))
with open(sys.argv[1],'wb') as f:
    f.write(b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',1,1,8,6,0,0,0))+chunk(b'IDAT',zlib.compress(b'\x00\x11\x22\x33\xff'))+chunk(b'IEND',b''))
PY
attachment_size=$(stat -c '%s' "$work/source-data/attachments/$attachment_id")
attachment_sha=$(sha256sum "$work/source-data/attachments/$attachment_id" | cut -d' ' -f1)
sudo -n chown -R 10001:10001 "$work/ciphertext" "$work/source-data" "$work/restore-data"
# Synthetic keys only, never printed, private identity supplied through stdin.
docker run --rm --pull never --network none --entrypoint age-keygen phara-backup:ci > "$work/identity" 2>/dev/null
docker run --rm --pull never --network none -i --entrypoint age-keygen phara-backup:ci -y < "$work/identity" > "$work/recipients" 2>/dev/null
chmod 644 "$work/recipients"
export PGPASSWORD="$(openssl rand -hex 32)" PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY="$(openssl rand -hex 32)"
export PHARA_AUTH_KEY="$(openssl rand -base64 32)" PGDATABASE=phara PGUSER=phara PGPORT=5432 PGSSLMODE=disable
start_db(){
  local name="$1" net="$2" alias="$3"
  docker network create --internal --label "$label" "$net" >/dev/null
  [[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.board-migration"}}' "$net")" == "true:$nonce" ]]
  docker run -d --pull never --name "$name" --label "$label" --network "$net" --network-alias "$alias" --memory 384m \
    -e POSTGRES_PASSWORD="$(openssl rand -hex 32)" -e POSTGRES_DB=postgres postgres:17.12 >/dev/null
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.board-migration"}}' "$name")" == "0:$nonce" ]]
  for _ in $(seq 1 40); do if docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null 2>&1; then break; fi; sleep 1; done
  docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null
  printf "CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '%s';\nCREATE DATABASE phara OWNER phara;\n" "$PGPASSWORD" | docker exec -i "$name" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres >/dev/null
}
start_db "$source_db" "$source_net" postgres
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-prior:ci migrate >/dev/null
unset DATABASE_URL
query(){
  docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$2"
}
[[ "$(query "$source_db" "SELECT max(version) FROM phara_schema_migrations")" == 67 ]]
[[ "$(query "$source_db" "SELECT to_regclass('phara_visual_boards') IS NULL")" == t ]]
# Seed ordinary schema-67 workspace only. Board does not exist in this backup.
docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -v "attachment_id=$attachment_id" -v "attachment_size=$attachment_size" -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('rollback-fixture@example.test',now(),'',false),('reader-rollback@example.test',now(),'',false);
INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic prior workspace',1);
INSERT INTO phara_documents(space_id,version) VALUES(1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Prior document','{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,1);
INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES(:'attachment_id',1,1,'image/png',:'attachment_size'::bigint);
SQL
set_readonly(){
  docker exec "$1" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres -c 'ALTER DATABASE phara SET default_transaction_read_only TO on' >/dev/null
  [[ "$(query "$1" 'SHOW default_transaction_read_only')" == on && "$(query "$1" 'SHOW transaction_read_only')" == on ]]
}
assert_no_writer(){
  local db="$1" output
  [[ "$(query "$db" 'SHOW transaction_read_only')" == on ]]
  if output=$(docker exec "$db" psql -X -q -v ON_ERROR_STOP=1 -v VERBOSITY=verbose -U phara -d phara -c "UPDATE phara_spaces SET name='forbidden fixture write' WHERE id=1" 2>&1); then
    echo 'Prior workspace write barrier failed' >&2; exit 1
  fi
  grep -Fq '25006' <<< "$output" || { echo 'Unexpected write-fence rejection' >&2; exit 1; }
}
quiesced(){
  local db="$1" old_app="$2"
  ! docker container inspect "$old_app" >/dev/null 2>&1 &&
  [[ "$(query "$db" "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND backend_type='client backend' AND pid<>pg_backend_pid()")" == 0 ]] &&
  [[ "$(query "$db" 'SHOW transaction_read_only')" == on ]]
}
# Prior binary checks attachment directory writability with a temporary create/
# delete during startup. The owned synthetic volume must be writable for that
# probe, but durable inventory and bytes are checked before/after; no user traffic.
start_old(){
  local name="$1" net="$2" host="$3" data="$4"
  export DATABASE_URL="postgres://phara:$PGPASSWORD@$host:5432/phara?sslmode=disable"
  docker run -d --pull never --name "$name" --label "$label" --network "$net" --network-alias old-app --memory 512m \
    -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_ADDR=:8080 -e PHARA_BASE_URL=https://rollback.fixture.invalid -e PHARA_TASKS_ENABLED=0 \
    -e PGOPTIONS='-c default_transaction_read_only=on' \
    --mount "type=bind,source=$data,target=/var/lib/phara" phara-prior:ci serve >/dev/null
  unset DATABASE_URL
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.board-migration"}}' "$name")" == "0:$nonce" ]]
  docker run --rm --pull never --network "$net" --entrypoint python3 phara-backup:ci -c '
import time,urllib.request
for _ in range(40):
    try:
        assert urllib.request.urlopen("http://old-app:8080/readyz",timeout=1).status==200; break
    except (OSError,ValueError): time.sleep(1)
else: raise RuntimeError("exact prior binary not ready under read-only configuration")
'
}
stop_old(){
  [[ "$(docker container inspect -f '{{index .Config.Labels "phara.board-migration"}}' "$1")" == "$nonce" ]]
  docker stop -t 10 "$1" >/dev/null; docker rm "$1" >/dev/null
}
# Full public schema DDL, every ordinary/partitioned/materialized table and
# sequence, raw role ACL metadata, and attachment bytes. Never emit row content.
schema_fingerprint(){
  docker exec "$1" pg_dump -U phara -d phara --schema-only --no-owner --no-privileges | awk '!(NF==2 && ($1==sprintf("%c",92)"restrict" || $1==sprintf("%c",92)"unrestrict") && $2 ~ /^[[:alnum:]]+$/)' | sha256sum | cut -d' ' -f1
}
data_fingerprint(){
  local db="$1" kind name rows
  rows=$(query "$db" "SELECT c.relkind::text,c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p','m','S') ORDER BY c.relname") || return 1
  while IFS='|' read -r kind name; do
    [[ "$name" =~ ^[a-z][a-z0-9_]*$ ]]
    if [[ "$kind" == S ]]; then
      query "$db" "SELECT '$name',last_value,is_called FROM public.\"$name\""
    else
      query "$db" "SELECT '$name',count(*),encode(sha256(convert_to(coalesce(string_agg(to_jsonb(t)::text,E'\\n' ORDER BY to_jsonb(t)::text),''),'UTF8')),'hex') FROM public.\"$name\" t"
    fi
  done <<< "$rows"
}
acl_fingerprint(){
  query "$1" "SELECT v FROM (
    SELECT 'schema|public|'||pg_get_userbyid(nspowner)||'|'||coalesce(nspacl::text,'<default>') v FROM pg_namespace WHERE nspname='public'
    UNION ALL SELECT 'relation|'||c.relname||'|'||pg_get_userbyid(c.relowner)||'|'||coalesce(c.relacl::text,'<default>') FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'
    UNION ALL SELECT 'column|'||c.relname||'.'||a.attname||'|'||a.attacl::text FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL
    UNION ALL SELECT 'function|public.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')|'||pg_get_userbyid(p.proowner)||'|'||coalesce(p.proacl::text,'<default>') FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public'
    ) a ORDER BY v"
}
check_attachment(){
  local data="$1"
  [[ "$(sudo -n find "$data/attachments" -maxdepth 1 -type f -printf '%f\n')" == "$attachment_id" ]] &&
  [[ "$(sudo -n sha256sum "$data/attachments/$attachment_id" | cut -d' ' -f1)" == "$attachment_sha" ]]
}
set_readonly "$source_db"; assert_no_writer "$source_db"
start_old "$source_app" "$source_net" postgres "$work/source-data"
stop_old "$source_app"; quiesced "$source_db" "$source_app"
check_attachment "$work/source-data"
schema_fingerprint "$source_db" > "$work/schema.expected"
data_fingerprint "$source_db" > "$work/data.expected"
acl_fingerprint "$source_db" > "$work/acl.expected"
[[ "$(wc -l < "$work/data.expected")" -gt 20 && "$(wc -l < "$work/acl.expected")" -gt 20 ]]
echo 'PASS prior binary at exact schema67 ready under write barrier; quiesced before capture.'
docker volume create --driver local --label "$label" --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$scratch" >/dev/null
backup=(docker run --rm --pull never -i --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001
  --mount "type=volume,source=$scratch,target=/run/phara-messenger-scratch,volume-nocopy"
  --mount "type=bind,source=$repo/deploy/workspace-local-backup.py,target=/opt/phara/workspace-local-backup.py,readonly"
  --mount "type=bind,source=$repo/deploy/messenger-backup.py,target=/opt/phara/messenger-backup.py,readonly"
  -e PGPORT -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY -e HOME=/run/phara-messenger-scratch -e TMPDIR=/run/phara-messenger-scratch --entrypoint python3)
source_backup=("${backup[@]}" --network "$source_net" -e PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-backup -e PGHOST=postgres
  --mount "type=bind,source=$work/recipients,target=/run/phara-backup/recipients.txt,readonly"
  --mount "type=bind,source=$work/source-data,target=/var/lib/phara,readonly"
  --mount "type=bind,source=$work/ciphertext,target=/run/phara-workspace-backups" phara-backup:ci -I)
capture=("${source_backup[@]}" /opt/phara/workspace-local-backup.py)
# Actual helper rejects no point. The stale test below uses only a subprocess
# clock substitution on a real authenticated archive; no system clock changes.
assert_helper_refuses(){
  local reason="$1" offset="$2"
  "${source_backup[@]}" -c '
import importlib.util,sys
from datetime import datetime,timedelta
spec=importlib.util.spec_from_file_location("workspace", "/opt/phara/workspace-local-backup.py")
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
reason,offset=sys.argv[1:]; offset=int(offset)
assert offset in (0,25)
if offset:
    class FixtureClock(datetime):
        @classmethod
        def now(cls,tz=None): return datetime.now(tz)+timedelta(hours=offset)
    m.datetime=FixtureClock
m.configure("status");key=m.key_from_env();m.shared.scratch_dir()
with m.shared.LocalStore(root=m.ROOT) as store:
    try: m.status(store,key)
    except m.common.BackupError as exc:
        assert str(exc)==reason, "unexpected helper rejection phase"
    else: raise RuntimeError("recovery point unexpectedly accepted")
print("PASS real recovery status rejects",reason)
' "$reason" "$offset"
}
assert_helper_refuses 'one committed workspace recovery point required' 0
point=$("${capture[@]}" create)
[[ "$point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ && "$("${capture[@]}" status)" == "$point" ]]
assert_helper_refuses 'workspace recovery point is stale' 25
cipher_sha=$(sudo -n sha256sum "$work/ciphertext/$point.tar.age" | cut -d' ' -f1)
# Synthetic review gate: exact approved point/revision/bytes, no connected
# writer, same schema+data/ACL and actual authenticated fresh backup status.
# This is not a production approval mechanism or an owner authorization.
review_gate(){
  local approval_point="$1" approval_revision="$2" approval_sha="$3"
  [[ -n "$approval_point" && "$approval_point" == "$point" && "$approval_revision" == "$prior_revision" && "$approval_sha" == "$cipher_sha" ]] || return 1
  quiesced "$source_db" "$source_app" || return 1
  [[ "$("${capture[@]}" status)" == "$approval_point" ]] || return 1
  [[ "$(sudo -n sha256sum "$work/ciphertext/$approval_point.tar.age" | cut -d' ' -f1)" == "$approval_sha" ]] || return 1
  schema_fingerprint "$source_db" | cmp -s - "$work/schema.expected" || return 1
  data_fingerprint "$source_db" | cmp -s - "$work/data.expected" || return 1
  acl_fingerprint "$source_db" | cmp -s - "$work/acl.expected" || return 1
  check_attachment "$work/source-data"
}
if review_gate '' "$prior_revision" "$cipher_sha" || review_gate wrong "$prior_revision" "$cipher_sha" || review_gate "$point" wrong "$cipher_sha" || review_gate "$point" "$prior_revision" wrong; then
  echo 'Missing/mismatched synthetic migration approval was accepted' >&2; exit 1
fi
review_gate "$point" "$prior_revision" "$cipher_sha"
echo 'PASS synthetic approval gate rejects absent/mismatched backup, exact fresh quiesced point accepted only for rehearsal.'
# Only this isolated DB and single trusted transaction overrides read-only to
# apply the five exact pilot drafts and synthetic ledger version 68. NO M068
# exists in live migration code. Do not write Board or workspace data.
{
  printf 'SET TRANSACTION READ WRITE;\nSET LOCAL search_path=public,pg_catalog;\n'
  for file in schema_draft.sql presentation_schema_draft.sql policy_history_schema_draft.sql comment_schema_draft.sql runtime_authority_schema_draft.sql; do cat "$repo/internal/visualboard/sql/$file"; printf '\n'; done
  printf 'INSERT INTO phara_schema_migrations(version) VALUES(68);\n'
} | docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null
[[ "$(query "$source_db" 'SELECT max(version) FROM phara_schema_migrations')" == 68 ]]
[[ "$(query "$source_db" 'SELECT count(*) FROM phara_board_policy')" == 0 ]]
assert_no_writer "$source_db"
assert_helper_refuses 'workspace schema changed; a new point is required' 0
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
if rejected=$(docker run --rm --pull never --name "$reject_app" --label "$label" --network "$source_net" --memory 512m \
    -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_BASE_URL=https://rollback.fixture.invalid phara-prior:ci serve 2>&1); then
  echo 'Prior binary unexpectedly served synthetic schema68' >&2; exit 1
fi
unset DATABASE_URL
grep -Fq 'schema version is 68, expected 67' <<< "$rejected" || { echo 'Unexpected prior binary failure phase' >&2; exit 1; }
echo 'PASS exact prior schema67 binary refuses additive synthetic schema68 before serving.'
# Do not decrement ledger or drop Board tables on mutated test source. Restore
# the approved exact pre-migration archive into a fresh isolated database.
start_db "$restore_db" "$restore_net" restore-postgres
"${backup[@]}" --network "$restore_net" -e "PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-restore-$nonce" -e PGHOST=restore-postgres \
  --mount "type=bind,source=$work/ciphertext,target=/run/phara-workspace-backups,readonly" \
  --mount "type=bind,source=$work/restore-data,target=/var/lib/phara" \
  phara-backup:ci -I /opt/phara/workspace-local-backup.py restore "$point" < "$work/identity" >/dev/null
[[ "$(query "$restore_db" 'SELECT max(version) FROM phara_schema_migrations')" == 67 && "$(query "$restore_db" "SELECT to_regclass('phara_visual_boards') IS NULL")" == t ]]
schema_fingerprint "$restore_db" | cmp -s - "$work/schema.expected"
data_fingerprint "$restore_db" | cmp -s - "$work/data.expected"
check_attachment "$work/restore-data"
# Existing M066 also revokes PUBLIC EXECUTE. Require exactly that ACL drift,
# not any unexplained privilege difference, before narrow fixture-only repair.
acl_fingerprint "$restore_db" > "$work/acl.restored"
acl_key='function|public.phara_account_deactivation_revoke()|'
[[ "$(grep -Fc "$acl_key" "$work/acl.expected")" == 1 && "$(grep -Fc "$acl_key" "$work/acl.restored")" == 1 ]]
grep -Fv "$acl_key" "$work/acl.expected" > "$work/acl.expected.other"
grep -Fv "$acl_key" "$work/acl.restored" > "$work/acl.restored.other"
cmp -s "$work/acl.expected.other" "$work/acl.restored.other"
public_m066(){
  query "$1" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=0 AND a.privilege_type='EXECUTE'"
}
[[ "$(public_m066 "$source_db")" == 0 && "$(public_m066 "$restore_db")" == 1 ]]
echo 'Observed existing schema67 M066 function ACL drift: source PUBLIC EXECUTE=0, restored=1.'
docker exec -i "$restore_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null <<'SQL'
SET LOCAL search_path=pg_catalog;
DO $review$
DECLARE fn pg_proc%ROWTYPE;
BEGIN
    IF current_database()<>'phara' OR current_user<>'phara' OR session_user<>'phara'
       OR (SELECT max(version) FROM public.phara_schema_migrations)<>67
       OR to_regclass('public.phara_visual_boards') IS NOT NULL
       OR (SELECT count(*) FROM public.phara_accounts WHERE email IN ('rollback-fixture@example.test','reader-rollback@example.test'))<>2 THEN
       RAISE EXCEPTION 'not exact synthetic rollback fixture';
    END IF;
    SELECT * INTO STRICT fn FROM pg_proc WHERE oid='public.phara_account_deactivation_revoke()'::regprocedure;
    IF fn.pronargs<>0 OR fn.prokind<>'f' OR fn.prosecdef OR fn.prorettype<>'pg_catalog.trigger'::regtype OR fn.proowner<>(SELECT oid FROM pg_roles WHERE rolname='phara' AND NOT rolsuper)
       OR EXISTS(SELECT 1 FROM aclexplode(coalesce(fn.proacl,acldefault('f',fn.proowner))) a WHERE a.grantee NOT IN (0,fn.proowner) OR a.grantor<>fn.proowner OR a.privilege_type<>'EXECUTE' OR (a.grantee=0 AND a.is_grantable)) THEN
       RAISE EXCEPTION 'unexpected M066 function metadata/ACL';
    END IF;
END $review$;
REVOKE EXECUTE ON FUNCTION public.phara_account_deactivation_revoke() FROM PUBLIC;
SQL
[[ "$(public_m066 "$restore_db")" == 0 ]]
acl_fingerprint "$restore_db" | cmp -s - "$work/acl.expected"
echo 'PASS exact isolated M066 ACL reapply restores all prior public-schema ACL metadata without broad grants/defaults.'
# Restore approval/data/ACL verified before old app readiness with writes still
# fenced, then stop the app and compare again. Never reopen traffic or writes.
set_readonly "$restore_db"; assert_no_writer "$restore_db"
start_old "$app" "$restore_net" restore-postgres "$work/restore-data"
stop_old "$app"; quiesced "$restore_db" "$app"; assert_no_writer "$restore_db"
schema_fingerprint "$restore_db" | cmp -s - "$work/schema.expected"
data_fingerprint "$restore_db" | cmp -s - "$work/data.expected"
acl_fingerprint "$restore_db" | cmp -s - "$work/acl.expected"
check_attachment "$work/restore-data"; check_attachment "$work/source-data"
echo 'PASS exact prior schema67 binary ready on restored prior schema/data/sequence/ACL/attachment under write barrier; no application traffic or durable writes reopened. No production migration/approval/rollback claim.'
