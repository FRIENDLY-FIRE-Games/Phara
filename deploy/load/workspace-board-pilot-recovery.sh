#!/usr/bin/env bash
# Disposable GitHub-hosted CI ONLY. Actual schema-67 workspace, reviewed Board
# draft tables + data, one-time encrypted recovery and fresh isolated restore.
# Not a production migration, activation, policy change, or backup schedule.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
for image in phara:ci phara-backup:ci; do
  [[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")" == "$revision" ]]
done
docker image inspect postgres:17.12 >/dev/null
work=$(mktemp -d /tmp/phara-board-recovery.XXXXXXXX)
nonce=$(openssl rand -hex 6)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-board-recovery\.[A-Za-z0-9]{8}$ ]]
source_net="phara-board-source-$nonce"; restore_net="phara-board-restore-$nonce"
source_db="$source_net-db"; restore_db="$restore_net-db"; app="$restore_net-app"
scratch="phara-board-recovery-scratch-$nonce"; label="phara.board-recovery=$nonce"
for name in "$source_db" "$restore_db" "$app"; do if docker container inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
for name in "$source_net" "$restore_net"; do if docker network inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
cleanup(){
  rc=$?; trap - EXIT
  for name in "$app" "$source_db" "$restore_db"; do
    if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.board-recovery"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$name" >/dev/null || rc=1; fi
  done
  for name in "$source_net" "$restore_net"; do
    if [[ "$(docker network inspect -f '{{index .Labels "phara.board-recovery"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$name" >/dev/null || rc=1; fi
  done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.board-recovery"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  if [[ "$work" =~ ^/tmp/phara-board-recovery\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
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
  [[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.board-recovery"}}' "$net")" == "true:$nonce" ]]
  docker run -d --pull never --name "$name" --label "$label" --network "$net" --network-alias "$alias" --memory 384m \
    -e POSTGRES_PASSWORD="$(openssl rand -hex 32)" -e POSTGRES_DB=postgres postgres:17.12 >/dev/null
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.board-recovery"}}' "$name")" == "0:$nonce" ]]
  for _ in $(seq 1 40); do if docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null 2>&1; then break; fi; sleep 1; done
  docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null
  printf "CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '%s';\nCREATE DATABASE phara OWNER phara;\n" "$PGPASSWORD" | docker exec -i "$name" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres >/dev/null
}
start_db "$source_db" "$source_net" postgres
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara:ci migrate >/dev/null
unset DATABASE_URL
query(){
  docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$2"
}
[[ "$(query "$source_db" "SELECT max(version) FROM phara_schema_migrations")" == 67 ]]
[[ "$(query "$source_db" "SELECT to_regclass('phara_visual_boards') IS NULL")" == t ]]
# Apply the unchanged exact draft schema only to this labelled synthetic DB.
# Intentionally do NOT bump the production schema version or register a migration.
{
  printf 'SET LOCAL search_path=public,pg_catalog;\n'
  for file in schema_draft.sql presentation_schema_draft.sql policy_history_schema_draft.sql comment_schema_draft.sql runtime_authority_schema_draft.sql; do cat "$repo/internal/visualboard/sql/$file"; printf '\n'; done
} | docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null
# Representative persisted data in all pilot tables, including a tombstone
# and immutable operation/target receipts; no unsupported new media schema.
docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -v "attachment_id=$attachment_id" -v "attachment_size=$attachment_size" -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('board-fixture@example.test',now(),'',false),('reader-fixture@example.test',now(),'',false);
INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic Board',1),('Disabled Board',1);
INSERT INTO phara_documents(space_id,version) VALUES(1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Synthetic source','{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,1);
INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES(:'attachment_id',1,1,'image/png',:'attachment_size'::bigint);
INSERT INTO phara_board_policy(space_id) VALUES(1),(2);
DO $$ BEGIN IF EXISTS(SELECT 1 FROM phara_board_policy WHERE enabled OR allow_view OR allow_comment OR allow_edit OR allow_cross_space_references) THEN RAISE EXCEPTION 'policy default not OFF'; END IF; END $$;
UPDATE phara_board_policy SET revision=2,enabled=true,allow_view=true,allow_comment=true,allow_edit=true WHERE space_id=1;
INSERT INTO phara_board_policy_history(space_id,revision,actor_id,previous_revision,previous_enabled,previous_view,previous_comment,previous_edit,enabled,allow_view,allow_comment,allow_edit,allow_cross_space_references) VALUES(1,2,1,1,false,false,false,false,true,true,true,true,false);
INSERT INTO phara_visual_boards(id,space_id) VALUES('10000000-0000-4000-8000-000000000001',1),('10000000-0000-4000-8000-000000000002',2);
UPDATE phara_board_runtime_authority SET epoch=1 WHERE singleton;
SET LOCAL phara.board_runtime_epoch='1';
INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES('10000000-0000-4000-8000-000000000001',1,1,1,'10000000-0000-4000-8000-000000000010','10000000-0000-4000-8000-000000000011',decode(repeat('ab',32),'hex'));
INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES
 ('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000020','frame',1,0,0,300,200,0),
 ('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000021','sticky',1,20,20,80,60,0),
 ('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000022','shape',1,400,0,80,60,0);
INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation,reference_slot) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000023','reference',1,0,300,100,60,0,'10000000-0000-4000-8000-000000000024');
INSERT INTO phara_board_references(board_id,object_id,slot,source_kind,source_space_id,target_id) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000023','10000000-0000-4000-8000-000000000024','document',1,1);
INSERT INTO phara_board_labels(board_id,object_id,label,color) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000021','Synthetic literal <img> & CAS','sand');
INSERT INTO phara_board_lines(board_id,id,revision,color,arrow,from_object,from_side,to_object,to_side) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000025',1,'slate',true,'10000000-0000-4000-8000-000000000020','right','10000000-0000-4000-8000-000000000021','left');
INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) SELECT '10000000-0000-4000-8000-000000000001',1,row_number() OVER (ORDER BY id),id,revision,'created' FROM phara_board_objects WHERE board_id='10000000-0000-4000-8000-000000000001';
INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES('10000000-0000-4000-8000-000000000001',1,5,'10000000-0000-4000-8000-000000000025',1,'created');
INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES('10000000-0000-4000-8000-000000000001',2,1,1,'10000000-0000-4000-8000-000000000010','10000000-0000-4000-8000-000000000012',decode(repeat('cd',32),'hex'));
UPDATE phara_board_objects SET deleted_at=now(),revision=2 WHERE board_id='10000000-0000-4000-8000-000000000001' AND id='10000000-0000-4000-8000-000000000022';
INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES('10000000-0000-4000-8000-000000000001',2,1,'10000000-0000-4000-8000-000000000022',2,'deleted');
INSERT INTO phara_board_comment_state(board_id,generation,seq) VALUES('10000000-0000-4000-8000-000000000001',1,1);
INSERT INTO phara_board_comment_threads(board_id,generation,id,creator_id,object_id,revision) VALUES('10000000-0000-4000-8000-000000000001',1,'10000000-0000-4000-8000-000000000030',2,'10000000-0000-4000-8000-000000000021',1);
INSERT INTO phara_board_comment_commands(board_id,generation,seq,actor_id,op_id,digest,thread_id,thread_revision,action) VALUES('10000000-0000-4000-8000-000000000001',1,1,2,'10000000-0000-4000-8000-000000000031',decode(repeat('ef',32),'hex'),'10000000-0000-4000-8000-000000000030',1,'create');
INSERT INTO phara_board_comment_messages(board_id,generation,thread_id,seq,actor_id,body) VALUES('10000000-0000-4000-8000-000000000001',1,'10000000-0000-4000-8000-000000000030',1,2,'Synthetic comment');
SQL
fingerprint(){
  local db="$1" table
  for table in phara_board_policy phara_visual_boards phara_board_objects phara_board_references phara_board_operations phara_board_operation_targets phara_board_labels phara_board_lines phara_board_policy_history phara_board_comment_state phara_board_comment_threads phara_board_comment_commands phara_board_comment_messages phara_board_runtime_authority phara_documents phara_document_versions phara_document_images; do
    query "$db" "SELECT '$table',count(*),encode(sha256(convert_to(coalesce(string_agg(to_jsonb(t)::text,E'\\n' ORDER BY to_jsonb(t)::text),''),'UTF8')),'hex') FROM $table t"
  done
}
verify_fences(){
  local db="$1"
  [[ "$(query "$db" "SELECT epoch FROM phara_board_runtime_authority WHERE singleton")" == 1 ]]
  [[ "$(query "$db" "SELECT count(*) FROM pg_trigger WHERE tgname LIKE 'phara_board_runtime_%' AND tgenabled='O'")" == 8 ]]
  # A write lacking the restored authority must be rejected, even when the
  # object exists. Test in an explicit transaction, rollback on any outcome.
  if query "$db" "BEGIN; UPDATE phara_board_objects SET x=x+1 WHERE id='10000000-0000-4000-8000-000000000021'; ROLLBACK" >/dev/null 2>&1; then echo 'Missing runtime epoch fence' >&2; exit 1; fi
}
fingerprint "$source_db" > "$work/expected"
[[ "$(wc -l < "$work/expected")" == 17 ]]
[[ "$(query "$source_db" "SELECT count(*) FROM phara_board_operations")" == 2 ]]
verify_fences "$source_db"
docker volume create --driver local --label "$label" --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$scratch" >/dev/null
backup=(docker run --rm --pull never -i --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001
  --mount "type=volume,source=$scratch,target=/run/phara-messenger-scratch,volume-nocopy"
  --mount "type=bind,source=$repo/deploy/workspace-local-backup.py,target=/opt/phara/workspace-local-backup.py,readonly"
  --mount "type=bind,source=$repo/deploy/messenger-backup.py,target=/opt/phara/messenger-backup.py,readonly"
  -e PGPORT -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY -e HOME=/run/phara-messenger-scratch -e TMPDIR=/run/phara-messenger-scratch --entrypoint python3)
capture=("${backup[@]}" --network "$source_net" -e PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-backup -e PGHOST=postgres
  --mount "type=bind,source=$work/recipients,target=/run/phara-backup/recipients.txt,readonly"
  --mount "type=bind,source=$work/source-data,target=/var/lib/phara,readonly"
  --mount "type=bind,source=$work/ciphertext,target=/run/phara-workspace-backups" phara-backup:ci -I /opt/phara/workspace-local-backup.py)
point=$("${capture[@]}" create)
[[ "$point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ ]]
[[ "$("${capture[@]}" status)" == "$point" ]]
start_db "$restore_db" "$restore_net" restore-postgres
"${backup[@]}" --network "$restore_net" -e "PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-restore-$nonce" -e PGHOST=restore-postgres \
  --mount "type=bind,source=$work/ciphertext,target=/run/phara-workspace-backups,readonly" \
  --mount "type=bind,source=$work/restore-data,target=/var/lib/phara" \
  phara-backup:ci -I /opt/phara/workspace-local-backup.py restore "$point" < "$work/identity" >/dev/null
fingerprint "$restore_db" | cmp -s - "$work/expected"
fingerprint "$source_db" | cmp -s - "$work/expected"
verify_fences "$restore_db"
[[ "$(query "$restore_db" "SELECT max(version) FROM phara_schema_migrations")" == 67 ]]
[[ "$(sudo -n sha256sum "$work/restore-data/attachments/$attachment_id" | cut -d' ' -f1)" == "$attachment_sha" ]]
[[ "$(sudo -n sha256sum "$work/source-data/attachments/$attachment_id" | cut -d' ' -f1)" == "$attachment_sha" ]]
# Review-only ACL reapply in the exact disposable restored target. Generic
# backup/restore helpers intentionally remain unchanged. Preserve source evidence.
public_exec_count(){
  query "$1" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE left(p.proname,length('phara_board_'))='phara_board_' AND a.grantee=0 AND a.privilege_type='EXECUTE'"
}
private_reference(){
  [[ "$(query "$1" "SELECT NOT EXISTS(SELECT 1 FROM pg_class c CROSS JOIN LATERAL aclexplode(coalesce(c.relacl,acldefault('r',c.relowner))) a WHERE c.oid='public.phara_board_references'::regclass AND a.grantee<>c.relowner) AND NOT EXISTS(SELECT 1 FROM pg_attribute c JOIN pg_class t ON t.oid=c.attrelid CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE c.attrelid='public.phara_board_references'::regclass AND c.attnum>0 AND NOT c.attisdropped AND a.grantee<>t.relowner)")" == t ]]
}
# Exact observed drift, not a broad remediation of arbitrary restored objects.
[[ "$(public_exec_count "$source_db")" == 0 && "$(public_exec_count "$restore_db")" == 6 ]]
private_reference "$source_db"; private_reference "$restore_db"
echo 'Board restore ACL before review: source PUBLIC EXECUTE=0, restored=6; private reference retained.'
# Only this isolated cluster receives the synthetic NOLOGIN/no-membership role.
[[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.board-recovery"}}' "$restore_db")" == "0:$nonce" ]]
[[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.board-recovery"}}' "$restore_net")" == "true:$nonce" ]]
docker exec "$restore_db" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d phara -c 'CREATE ROLE phara_board_acl_probe NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS'
probe_exec_count(){
  query "$restore_db" "SELECT count(*) FROM pg_proc p WHERE left(p.proname,length('phara_board_'))='phara_board_' AND has_function_privilege('phara_board_acl_probe',p.oid,'EXECUTE')"
}
[[ "$(probe_exec_count)" == 6 ]]
review_sql="$repo/internal/visualboard/sql/recovery_acl_review.sql"
apply_board_acl_review(){
  # The marker is deliberately fixture-only. SQL also verifies owner role,
  # schema version, synthetic accounts, exact signatures and probe role.
  { printf '%s\n' "SET LOCAL phara.board_acl_review_fixture='disposable-board-recovery-only';"; cat "$review_sql"; }
  # Caller exclusively pipes into a one-transaction disposable target below.
}
reject_acl_review(){
  local expected="$1" setup="$2" actor="${3:-phara}" output
  # Setup changes are transactional and can affect only this synthetic restored
  # database. Require the exact review rejection, not an arbitrary SQL failure.
  if output=$({ printf '%s\n' "$setup"; apply_board_acl_review; } | docker exec -i "$restore_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U "$actor" -d phara 2>&1); then
    echo 'Unexpectedly accepted altered Board ACL fixture' >&2; exit 1
  fi
  grep -Fq "Board ACL review: $expected" <<< "$output" || { echo 'Unexpected Board ACL fixture rejection phase' >&2; exit 1; }
  [[ "$(public_exec_count "$restore_db")" == 6 && "$(probe_exec_count)" == 6 ]]
  private_reference "$restore_db"
  printf 'PASS Board ACL review rejects %s (transaction rolled back)\n' "$expected"
}
reject_acl_review 'function set mismatch' 'ALTER FUNCTION public.phara_board_claim_sequence() RENAME TO synthetic_acl_missing_function;'
reject_acl_review 'function set mismatch' 'CREATE FUNCTION public.phara_board_claim_sequence(integer) RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;'
reject_acl_review 'function set mismatch' 'CREATE SCHEMA synthetic_acl_shadow; CREATE FUNCTION synthetic_acl_shadow.phara_board_claim_sequence() RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;'
reject_acl_review 'function metadata mismatch' 'ALTER FUNCTION public.phara_board_claim_sequence() SECURITY DEFINER;'
reject_acl_review 'function metadata mismatch' 'ALTER FUNCTION public.phara_board_claim_sequence() OWNER TO phara_board_acl_probe; SET LOCAL SESSION AUTHORIZATION phara;' postgres
reject_acl_review 'unexpected function ACL' 'GRANT EXECUTE ON FUNCTION public.phara_board_claim_sequence() TO phara_board_acl_probe;'
reject_acl_review 'reference table not private' 'GRANT SELECT ON TABLE public.phara_board_references TO phara_board_acl_probe;'
reject_acl_review 'reference table not private' 'GRANT SELECT(slot) ON TABLE public.phara_board_references TO phara_board_acl_probe;'
reject_acl_review 'reference table not private' 'GRANT SELECT(slot) ON TABLE public.phara_board_references TO PUBLIC;'
reject_acl_review 'fixture/role mismatch' '' postgres
# Reapply and verify idempotence; the source database is never mutated.
for attempt in first repeat; do
  apply_board_acl_review | docker exec -i "$restore_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null
  [[ "$(public_exec_count "$source_db")" == 0 && "$(public_exec_count "$restore_db")" == 0 && "$(probe_exec_count)" == 0 ]]
  private_reference "$source_db"; private_reference "$restore_db"
  verify_fences "$restore_db"
  fingerprint "$restore_db" | cmp -s - "$work/expected"
  printf 'PASS Board ACL review %s: source PUBLIC EXECUTE=0, restored=0, denied role=0, reference private and fingerprints/fences unchanged.\n' "$attempt"
done
# Actual PostgreSQL authorization tests under the separate restricted role.
# Direct execution of a RETURNS trigger function is invalid for every role;
# test PostgreSQL's EXECUTE privilege at trigger creation on an owned temp table.
docker exec -i "$restore_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U postgres -d phara >/dev/null <<'SQL'
SET LOCAL ROLE phara_board_acl_probe;
SET LOCAL search_path=pg_catalog;
CREATE TEMP TABLE acl_probe_target(id integer);
DO $probe$
DECLARE fn text;
BEGIN
    IF NOT has_schema_privilege(current_user,'public','USAGE') OR current_user<>'phara_board_acl_probe' THEN
        RAISE EXCEPTION 'ACL probe role/schema unexpectedly inaccessible';
    END IF;
    IF has_any_column_privilege(current_user,'public.phara_board_references','SELECT,INSERT,UPDATE,REFERENCES') THEN
        RAISE EXCEPTION 'ACL probe acquired private reference column privilege';
    END IF;
    BEGIN
        PERFORM 1 FROM public.phara_board_references;
        RAISE EXCEPTION 'ACL probe could read private references';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    BEGIN
        PERFORM slot FROM public.phara_board_references;
        RAISE EXCEPTION 'ACL probe could read private reference column';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
    FOREACH fn IN ARRAY ARRAY['phara_board_claim_sequence','phara_board_require_receipt_targets','phara_board_presentation_guard',
        'phara_board_policy_history_immutable','phara_board_runtime_epoch_monotonic','phara_board_require_runtime_authority'] LOOP
        IF has_function_privilege(current_user,format('public.%I()',fn),'EXECUTE') THEN RAISE EXCEPTION 'ACL probe acquired function privilege'; END IF;
        BEGIN
            EXECUTE format('CREATE TRIGGER acl_probe_trigger BEFORE INSERT ON pg_temp.acl_probe_target FOR EACH ROW EXECUTE FUNCTION public.%I()',fn);
            RAISE EXCEPTION 'ACL probe could attach trigger function';
        EXCEPTION WHEN insufficient_privilege THEN NULL;
        END;
    END LOOP;
END $probe$;
SQL
echo 'PASS actual restricted NOLOGIN role denied private-reference SELECT/column SELECT and all six CREATE TRIGGER attempts (insufficient_privilege).'
# No flags enabled on the recovered app, even with dormant draft tables and
# synthetic active policy. Confirm readiness and default-OFF registered mux.
export DATABASE_URL="postgres://phara:$PGPASSWORD@restore-postgres:5432/phara?sslmode=disable"
docker run -d --pull never --name "$app" --label "$label" --network "$restore_net" --network-alias app --memory 512m \
  -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_ADDR=:8080 -e PHARA_BASE_URL=https://board.fixture.invalid \
  -e PHARA_VISUAL_BOARD_READ_ENABLED=0 -e PHARA_VISUAL_BOARD_COMMENTS_ENABLED=0 -e PHARA_VISUAL_BOARD_LIVE_ENABLED=0 \
  --mount "type=bind,source=$work/restore-data,target=/var/lib/phara" phara:ci serve >/dev/null
unset DATABASE_URL
[[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.board-recovery"}}' "$app")" == "0:$nonce" ]]
docker run --rm --pull never --network "$restore_net" --entrypoint python3 phara-backup:ci -c '
import urllib.request,urllib.error,time
for i in range(40):
    try:
        assert urllib.request.urlopen("http://app:8080/readyz",timeout=1).status==200; break
    except (OSError,ValueError):
        time.sleep(1)
else: raise RuntimeError("recovered app not ready")
try:
    urllib.request.urlopen("http://app:8080/api/spaces/1/board/snapshot",timeout=2)
except urllib.error.HTTPError as e:
    assert e.code==404, e.code
else: raise RuntimeError("Board route registered while OFF")
'
echo 'PASS actual Board draft policy, labels, tombstone, receipts, comments, epoch, reference and workspace attachment recovered; app default-OFF. Exact review-only six-function ACL reapply verified. No numbered migration, old-binary rollback or production grant compatibility claimed.'
