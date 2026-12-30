#!/usr/bin/env bash
# Disposable hosted fixture ONLY. Actual proposed M068 rank encrypted recovery.
# Actual candidate helper is mounted only in synthetic isolated restore; existing M066 is preserved.
set -Eeuo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
old_revision=0c4beed6ac64ada3c401b6fffd9ee7fa6b1ef0c3157ce68764e9786bdab26a9c
historic_revision=b7366952fffeba62e477ceaecedae95987d4f7d29a2d254fd24dfdc43efb5489
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-rank68:ci)" == "$historic_revision" ]]
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-rank-old:ci)" == "$old_revision" ]]
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-backup:ci)" == "$revision" ]]
historic_voice69=dbd19ce15bbb694aa260161bf9fa1e0283f743bad862259eb1943cc72b313ed2
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-voice69:ci)" == "$historic_voice69" ]]
docker image inspect postgres:17.12 >/dev/null
work=$(mktemp -d /tmp/phara-workspace-acl.XXXXXXXX)
helper_dir=$(mktemp -d "${RUNNER_TEMP:?}/rank-helper.XXXXXX")
nonce=$(openssl rand -hex 6)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-workspace-acl\.[A-Za-z0-9]{8}$ ]]
label="phara.workspace-acl=$nonce"; scratch="phara-workspace-acl-scratch-$nonce"
containers=(); networks=(); old_server=""
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
remove_pair(){
  local db="$1" net="$2"
  if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.workspace-acl"}}' "$db" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$db" >/dev/null; fi
  if [[ "$(docker network inspect -f '{{index .Labels "phara.workspace-acl"}}' "$net" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$net" >/dev/null; fi
}
cleanup(){
  rc=$?; trap - EXIT
  if [[ -n "$old_server" && "$(docker container inspect -f '{{index .Config.Labels "phara.workspace-acl"}}' "$old_server" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -f "$old_server" >/dev/null || rc=1; fi
  for i in "${!containers[@]}"; do remove_pair "${containers[$i]}" "${networks[$i]}" || rc=1; done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.workspace-acl"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  if [[ "$work" =~ ^/tmp/phara-workspace-acl\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
    sudo -n chown -R "$(id -u):$(id -g)" "$work" || rc=1
    rm -rf -- "$work" || rc=1
  fi
  if [[ "$helper_dir" == "$RUNNER_TEMP"/rank-helper.* && -d "$helper_dir" && ! -L "$helper_dir" ]]; then rm -rf -- "$helper_dir"; fi
  exit "$rc"
}
trap cleanup EXIT; trap 'exit 130' INT; trap 'exit 143' TERM
phase=initialization
trap 'rc=$?; printf "Workspace ACL fixture refused: phase=%s line=%s\n" "$phase" "$LINENO" >&2; exit "$rc"' ERR
start_db(){
  local key="$1" alias="$2" mode="$3"
  local name="phara-workspace-acl-$key-$nonce-db" net="phara-workspace-acl-$key-$nonce"
  [[ "$key" =~ ^[a-z0-9-]+$ && ( "$mode" == bootstrap || "$mode" == owner ) ]]
  if docker container inspect "$name" >/dev/null 2>&1 || docker network inspect "$net" >/dev/null 2>&1; then exit 2; fi
  containers+=("$name"); networks+=("$net")
  docker network create --internal --label "$label" "$net" >/dev/null
  [[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.workspace-acl"}}' "$net")" == "true:$nonce" ]]
  if [[ "$mode" == bootstrap ]]; then
    docker run -d --pull never --name "$name" --label "$label" --network "$net" --network-alias "$alias" --memory 384m \
      -e POSTGRES_USER=phara -e POSTGRES_DB=phara -e POSTGRES_PASSWORD="$PGPASSWORD" postgres:17.12 >/dev/null
    for _ in $(seq 1 40); do if docker exec "$name" pg_isready -h 127.0.0.1 -U phara -d phara >/dev/null 2>&1; then break; fi; sleep 1; done
    docker exec "$name" pg_isready -h 127.0.0.1 -U phara -d phara >/dev/null
  else
    docker run -d --pull never --name "$name" --label "$label" --network "$net" --network-alias "$alias" --memory 384m \
      -e POSTGRES_PASSWORD="$(openssl rand -hex 32)" -e POSTGRES_DB=postgres postgres:17.12 >/dev/null
    for _ in $(seq 1 40); do if docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null 2>&1; then break; fi; sleep 1; done
    docker exec "$name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null
    printf "CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '%s';\nCREATE DATABASE phara OWNER phara;\n" "$PGPASSWORD" | docker exec -i "$name" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres >/dev/null
  fi
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.workspace-acl"}}' "$name")" == "0:$nonce" ]]
  db="$name"; net_name="$net"
  [[ "$(query "$db" "SELECT rolsuper FROM pg_roles WHERE rolname='phara'")" == "$([[ "$mode" == bootstrap ]] && echo t || echo f)" ]]
}
query(){ docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$2"; }
exec_sql(){ docker exec "$1" psql -X -q -v ON_ERROR_STOP=1 -U phara -d phara -c "$2" >/dev/null; }
public_exec(){
  query "$1" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE p.proname='phara_account_deactivation_revoke' AND a.grantee=0 AND a.privilege_type='EXECUTE'"
}
function_count(){ query "$1" "SELECT count(*) FROM pg_proc WHERE proname='phara_account_deactivation_revoke'"; }
schema_fingerprint(){
  docker exec "$1" pg_dump -U phara -d phara --schema-only --no-owner --no-privileges | awk '!(NF==2 && ($1==sprintf("%c",92)"restrict" || $1==sprintf("%c",92)"unrestrict") && $2 ~ /^[[:alnum:]]+$/)' | sha256sum | cut -d' ' -f1
}
data_fingerprint(){
  local db="$1" kind name rows
  rows=$(query "$db" "SELECT c.relkind::text,c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p','m','S') ORDER BY c.relname") || return 1
  while IFS='|' read -r kind name; do
    [[ "$name" =~ ^[a-z][a-z0-9_]*$ ]] || return 1
    if [[ "$kind" == S ]]; then query "$db" "SELECT '$name',last_value,is_called FROM public.\"$name\"" || return 1
    else query "$db" "SELECT '$name',count(*),encode(sha256(convert_to(coalesce(string_agg(to_jsonb(t)::text,E'\\n' ORDER BY to_jsonb(t)::text),''),'UTF8')),'hex') FROM public.\"$name\" t" || return 1; fi
  done <<< "$rows"
}
acl_fingerprint(){
  query "$1" "SELECT v FROM (
    SELECT 'schema|public|'||pg_get_userbyid(nspowner)||'|'||coalesce(nspacl::text,'<default>') v FROM pg_namespace WHERE nspname='public'
    UNION ALL SELECT 'relation|'||c.relname||'|'||pg_get_userbyid(c.relowner)||'|'||coalesce(c.relacl::text,'<default>') FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'
    UNION ALL SELECT 'column|'||c.relname||'.'||a.attname||'|'||a.attacl::text FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND a.attnum>0 AND NOT a.attisdropped AND a.attacl IS NOT NULL
    UNION ALL SELECT 'function|public.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')|'||pg_get_userbyid(p.proowner)||'|'||coalesce(p.proacl::text,'<default>') FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public'
      AND NOT EXISTS(SELECT 1 FROM pg_depend d WHERE d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e')
    UNION ALL SELECT 'extension-function|'||e.extname||'|public.'||p.proname||'('||pg_get_function_identity_arguments(p.oid)||')|'||coalesce((
      SELECT string_agg(z,';' ORDER BY z) FROM (SELECT (CASE WHEN a.grantee=0 THEN 'PUBLIC' WHEN a.grantee=p.proowner THEN 'OWNER' ELSE pg_get_userbyid(a.grantee) END)||'/'||
        (CASE WHEN a.grantor=p.proowner THEN 'OWNER' ELSE pg_get_userbyid(a.grantor) END)||'/'||a.privilege_type||'/'||a.is_grantable::text AS z
        FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a) normalized),'<empty>')
      FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace JOIN pg_depend d ON d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e'
      JOIN pg_extension e ON e.oid=d.refobjid WHERE n.nspname='public'
    ) a ORDER BY v"
}
extension_owners(){
  query "$1" "SELECT e.extname,count(*),string_agg(DISTINCT pg_get_userbyid(p.proowner),',' ORDER BY pg_get_userbyid(p.proowner)) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace JOIN pg_depend d ON d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.refclassid='pg_extension'::regclass AND d.deptype='e' JOIN pg_extension e ON e.oid=d.refobjid WHERE n.nspname='public' GROUP BY e.extname ORDER BY e.extname"
}
attachment_id=$(printf 'A%.0s' {1..43})
python3 - "$work/attachment.png" <<'PY'
import struct,zlib,sys
def chunk(kind, body):
    return struct.pack('>I',len(body))+kind+body+struct.pack('>I',zlib.crc32(kind+body))
with open(sys.argv[1],'wb') as f:
    f.write(b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',1,1,8,6,0,0,0))+chunk(b'IDAT',zlib.compress(b'\x00\x11\x22\x33\xff'))+chunk(b'IEND',b''))
PY
attachment_size=$(stat -c '%s' "$work/attachment.png"); attachment_sha=$(sha256sum "$work/attachment.png" | cut -d' ' -f1)
check_attachment(){
  [[ "$(sudo -n find "$1/attachments" -maxdepth 1 -type f -printf '%f\n')" == "$attachment_id" ]] &&
  [[ "$(sudo -n sha256sum "$1/attachments/$attachment_id" | cut -d' ' -f1)" == "$attachment_sha" ]]
}
# Synthetic private age key and HMAC; never print them.
docker run --rm --pull never --network none --entrypoint age-keygen phara-backup:ci > "$work/identity" 2>/dev/null
docker run --rm --pull never --network none -i --entrypoint age-keygen phara-backup:ci -y < "$work/identity" > "$work/recipients" 2>/dev/null
chmod 644 "$work/recipients"
export PGPASSWORD="$(openssl rand -hex 32)" PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY="$(openssl rand -hex 32)"
export PHARA_AUTH_KEY="$(openssl rand -base64 32)" PGDATABASE=phara PGUSER=phara PGPORT=5432 PGSSLMODE=disable
docker volume create --driver local --label "$label" --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$scratch" >/dev/null
backup=(docker run --rm --pull never -i --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001
  --mount "type=volume,source=$scratch,target=/run/phara-messenger-scratch,volume-nocopy"
  --mount "type=bind,source=$repo/deploy/messenger-backup.py,target=/opt/phara/messenger-backup.py,readonly"
  -e PGPORT -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY -e HOME=/run/phara-messenger-scratch -e TMPDIR=/run/phara-messenger-scratch --entrypoint python3)
new_restore_dir(){
  mkdir -m 700 "$1"; touch "$1/.phara-volume"; sudo -n chown -R 10001:10001 "$1"
}
new_capture_dir(){ mkdir -m 700 "$1"; sudo -n chown 10001:10001 "$1"; }
capture_point(){
  local source_net="$1" source_data="$2" cipher="$3"
  capture=("${backup[@]}" --network "$source_net" -e PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-backup -e PGHOST=postgres
    --mount "type=bind,source=$repo/deploy/workspace-local-backup.py,target=/opt/phara/workspace-local-backup.py,readonly"
    --mount "type=bind,source=$work/recipients,target=/run/phara-backup/recipients.txt,readonly"
    --mount "type=bind,source=$source_data,target=/var/lib/phara,readonly"
    --mount "type=bind,source=$cipher,target=/run/phara-workspace-backups" phara-backup:ci -I /opt/phara/workspace-local-backup.py)
  point=$("${capture[@]}" create)
  [[ "$point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ && "$("${capture[@]}" status)" == "$point" ]]
}
restore_point(){
  local target_net="$1" target_data="$2" cipher="$3" helper="$4" point_id="$5"
  "${backup[@]}" --network "$target_net" -e "PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-restore-$nonce" -e PGHOST=restore-postgres \
    --mount "type=bind,source=$helper,target=/opt/phara/workspace-local-backup.py,readonly" \
    --mount "type=bind,source=$cipher,target=/run/phara-workspace-backups,readonly" \
    --mount "type=bind,source=$target_data,target=/var/lib/phara" \
    phara-backup:ci -I /opt/phara/workspace-local-backup.py restore "$point_id" < "$work/identity"
}
seed_source(){
  local source_db="$1" schema="$2" source_net="$3" source_data="$4" file filename num count=0
  if [[ "$schema" == 67 ]]; then
    export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
    docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-rank-old:ci migrate >/dev/null
    unset DATABASE_URL
  else
    # Existing immutable numbered SQL in the same order as migrate(), stopped
    # exactly at the historical schema boundary. Not a new migration.
    { for file in "$repo"/cmd/phara/migrations/*.sql; do
        filename=${file##*/}; num=${filename%%_*}; [[ "$num" =~ ^[0-9]{3}$ ]]
        if ((10#$num>schema)); then break; fi
        ((count+=1)); [[ $((10#$num)) == "$count" ]]; cat "$file"; printf '\n'
      done; [[ "$count" == "$schema" ]]; } | docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null
  fi
  [[ "$(query "$source_db" 'SELECT max(version) FROM phara_schema_migrations')" == "$schema" ]]
  mkdir -m 700 "$source_data" "$source_data/attachments"; touch "$source_data/.phara-volume"
  cp "$work/attachment.png" "$source_data/attachments/$attachment_id"; sudo -n chown -R 10001:10001 "$source_data"
  docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -v "attachment_id=$attachment_id" -v "attachment_size=$attachment_size" -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('acl-source@example.test',now(),'',false),('acl-reader@example.test',now(),'',false);
INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic ACL workspace',1);
INSERT INTO phara_documents(space_id,version) VALUES(1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'ACL fixture','{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,1);
INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES(:'attachment_id',1,1,'image/png',:'attachment_size'::bigint);
SQL
}
verify_data(){
  local target_db="$1" target_data="$2" case_dir="$3" schema="$4"
  [[ "$(query "$target_db" 'SELECT max(version) FROM phara_schema_migrations')" == "$schema" ]]
  schema_fingerprint "$target_db" | cmp -s - "$case_dir/schema.expected"
  data_fingerprint "$target_db" | cmp -s - "$case_dir/data.expected"
  check_attachment "$target_data"
}
verify_fixed(){
  local target_db="$1" target_data="$2" case_dir="$3" schema="$4"
  verify_data "$target_db" "$target_data" "$case_dir" "$schema"
  acl_fingerprint "$target_db" > "$case_dir/acl.actual"
  if ! cmp -s "$case_dir/acl.actual" "$case_dir/acl.expected"; then
    echo "Synthetic ACL mismatch (only catalog roles/object names):" >&2
    diff -u "$case_dir/acl.expected" "$case_dir/acl.actual" | head -40 >&2 || true
    return 1
  fi
  [[ "$(public_exec "$target_db")" == 0 && "$(function_count "$target_db")" == "$([[ "$schema" == 65 ]] && echo 0 || echo 1)" ]]
}

phase=exact-helpers
helper="$repo/deploy/workspace-local-backup.py"
old_helper="$helper_dir/legacy-schema67-helper.py"
git -C "$repo" show "$old_revision:deploy/workspace-local-backup.py" > "$old_helper"; chmod 644 "$old_helper"
phase=source
case_dir="$work/schema-68"; mkdir -m 700 "$case_dir"
start_db rank-source postgres owner; source_db="$db"; source_net="$net_name"
seed_source "$source_db" 67 "$source_net" "$case_dir/source-data"
docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['overview','documents','tasks'],ARRAY[1]::bigint[]);
INSERT INTO phara_folders(space_id,name) VALUES(1,'Folder'); UPDATE phara_documents SET folder_id=1 WHERE id=1;
INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(2,1,'Second fixture','{}',1);
INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',2,false);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,1,'Two',1,1);
INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;
SQL
phase=prepare-pretransition-point
mkdir -m 700 "$case_dir/pre"; new_capture_dir "$case_dir/pre/ciphertext"
schema_fingerprint "$source_db" > "$case_dir/pre/schema.expected"; data_fingerprint "$source_db" > "$case_dir/pre/data.expected"; acl_fingerprint "$source_db" > "$case_dir/pre/acl.expected"
capture_point "$source_net" "$case_dir/source-data" "$case_dir/pre/ciphertext"; pre_point="$point"
phase=numbered-m068
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-rank68:ci migrate >/dev/null
unset DATABASE_URL
[[ "$(query "$source_db" 'SELECT max(version) FROM phara_schema_migrations')" == 68 ]]
# Actual proposed numbered migration in this disposable database only.
docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null <<'SQL'
UPDATE phara_navigation_preferences SET tab_order=ARRAY['tasks','overview','documents'] WHERE account_id=1;
UPDATE phara_tree_rank SET rank=CASE WHEN node_id=1 THEN 2048 ELSE 1024 END;
UPDATE phara_kanban_rank SET rank=CASE WHEN task_id=1 THEN 1024 ELSE 2048 END;
UPDATE phara_kanban_rank_bucket SET revision=7 WHERE status_id=1;
SQL
phase=old-binary-refusal
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
for cmd in serve migrate; do
  if timeout 12s docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-rank-old:ci "$cmd" > "$work/refuse-$cmd.log" 2>&1; then rc=0; else rc=$?; fi
  [[ "$rc" != 0 && "$rc" != 124 ]] && grep -F 'schema version is 68, expected 67' "$work/refuse-$cmd.log"
done
unset DATABASE_URL
phase=rank-capture
schema_fingerprint "$source_db" > "$case_dir/schema.expected"; data_fingerprint "$source_db" > "$case_dir/data.expected"; acl_fingerprint "$source_db" > "$case_dir/acl.expected"
new_capture_dir "$case_dir/ciphertext"; capture_point "$source_net" "$case_dir/source-data" "$case_dir/ciphertext"; normal_point="$point"
phase=old-helper-refuses-before-decrypt
start_db rank-old-helper restore-postgres bootstrap; target_db="$db"; target_net="$net_name"; target_data="$case_dir/restore-old-helper"; new_restore_dir "$target_data"
if output=$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext" "$old_helper" "$normal_point" 2>/dev/null); then echo 'Schema68 admitted by original helper' >&2; exit 1; fi
[[ -z "$output" && ! -e "$target_data/attachments" && "$(query "$target_db" "SELECT to_regclass('public.phara_schema_migrations') IS NULL")" == t ]]
remove_pair "$target_db" "$target_net"
echo 'PASS exact released schema67 helper refuses authenticated schema68 before restore mutation.'
for mode in bootstrap owner; do
  phase="rank-restore-$mode"
  start_db "rank-$mode" restore-postgres "$mode"; target_db="$db"; target_net="$net_name"; target_data="$case_dir/restore-$mode"; new_restore_dir "$target_data"
  [[ "$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext" "$helper" "$normal_point")" == "$normal_point" ]]
  verify_fixed "$target_db" "$target_data" "$case_dir" 68
  [[ "$(query "$target_db" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE left(p.proname,11)='phara_rank_' AND a.grantee=0")" == 0 ]]
  # Negative ACL/metadata checks run in a rollback-only transaction on the
  # exact isolated restore. The rank guard itself must reject; M066 is not
  # the reason, and no new grants persist.
  if [[ "$mode" == bootstrap ]]; then
    for spec in \
      'GRANT EXECUTE ON FUNCTION public.phara_rank_tree_sync() TO synthetic_rank_acl_foreign|unexpected function ACL' \
      'GRANT SELECT ON public.phara_tree_rank TO synthetic_rank_acl_foreign|relation ACL mismatch' \
      'ALTER TABLE public.phara_folders DISABLE TRIGGER phara_rank_tree_folder|trigger metadata mismatch'; do
      statement=${spec%|*}; reason=${spec#*|}
      if { printf "CREATE ROLE synthetic_rank_acl_foreign NOLOGIN;\n%s;\nSET LOCAL search_path=pg_catalog;\nSELECT set_config('phara.restore_acl_expected_schema','68',true);\n" "$statement"; cat "$repo/deploy/load/workspace-ranked-restore-acl-68-review.sql"; } | docker exec -i "$target_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara > "$work/negative.log" 2>&1; then echo 'Malformed rank target admitted' >&2; exit 1; fi
      grep -F "rank schema68 $reason" "$work/negative.log" >/dev/null
    done
    verify_fixed "$target_db" "$target_data" "$case_dir" 68
    echo 'PASS exact rank ACL guard refuses foreign function/table grants and disabled trigger, rollback retains original restore.'
  fi
  # Prove same restored data + legacy writers with exact new trigger rights.
  exec_sql "$target_db" "UPDATE phara_navigation_preferences SET visible_tabs=ARRAY['overview'] WHERE account_id=1"
  [[ "$(query "$target_db" 'SELECT tabs_version FROM phara_navigation_preferences WHERE account_id=1')" == 3 ]]
  exec_sql "$target_db" 'UPDATE phara_tasks SET status_id=2 WHERE id=1'
  [[ "$(query "$target_db" 'SELECT revision FROM phara_kanban_rank_bucket WHERE status_id=1')" == 8 ]]
  echo "PASS actual encrypted numbered schema68 candidate rank recovery ($mode); exact restored schema/data/attachment/application ACL plus restored legacy writer triggers."
  remove_pair "$target_db" "$target_net"
done
phase=malformed-rank-archive
exec_sql "$source_db" 'ALTER FUNCTION public.phara_rank_tree_sync() SECURITY DEFINER'
new_capture_dir "$case_dir/ciphertext-malformed"; capture_point "$source_net" "$case_dir/source-data" "$case_dir/ciphertext-malformed"
start_db rank-malformed restore-postgres bootstrap; target_db="$db"; target_net="$net_name"; target_data="$case_dir/restore-malformed"; new_restore_dir "$target_data"
if output=$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext-malformed" "$helper" "$point" 2>/dev/null); then echo 'Malformed rank archive incorrectly admitted' >&2; exit 1; fi
[[ -z "$output" && "$(query "$target_db" "SELECT prosecdef FROM pg_proc WHERE oid='public.phara_rank_tree_sync()'::regprocedure")" == t ]]
remove_pair "$target_db" "$target_net"; echo 'PASS actual authenticated malformed rank SECURITY DEFINER archive refused.'
phase=rollback-pretransition
start_db rank-rollback restore-postgres owner; target_db="$db"; target_net="$net_name"; target_data="$case_dir/rollback"; new_restore_dir "$target_data"
[[ "$(restore_point "$target_net" "$target_data" "$case_dir/pre/ciphertext" "$old_helper" "$pre_point")" == "$pre_point" ]]
verify_fixed "$target_db" "$target_data" "$case_dir/pre" 67
# Exact 1.0.11402 binary starts on the separately recovered schema 67, tested without exposed ports.
export DATABASE_URL="postgres://phara:$PGPASSWORD@restore-postgres:5432/phara?sslmode=disable"
docker run --rm --pull never --network "$target_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-rank-old:ci migrate >/dev/null
old_server="phara-ranked-review-old-$nonce"
docker run -d --rm --pull never --name "$old_server" --label "$label" --network "$target_net" \
  -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_BASE_URL=http://127.0.0.1:8080 -e PHARA_ADDR=127.0.0.1:8080 \
  --mount "type=bind,source=$target_data,target=/var/lib/phara" phara-rank-old:ci serve >/dev/null
for i in $(seq 1 40); do if docker exec "$old_server" /usr/local/bin/phara check http://127.0.0.1:8080/readyz >/dev/null 2>&1; then break; fi; sleep 1; done
docker exec "$old_server" /usr/local/bin/phara check http://127.0.0.1:8080/readyz >/dev/null
docker rm -f "$old_server" >/dev/null; old_server=""
unset DATABASE_URL
remove_pair "$target_db" "$target_net"
echo 'PASS exact old binary migrate and actual serve readiness on independently restored pre-transition schema67.'
check_attachment "$case_dir/source-data"
echo 'PASS numbered candidate rank schema68 encrypted recovery, exact old schema refusal and rollback point; no real data, installed helper change, live deployment or activation.'

# The historical M068 cases above remain complete and unchanged. Reuse the
# same scoped disposable source for the ordinary M069 transition only after
# restoring the deliberately malformed test function and proving exact68.
phase=voice69-pre-transition
exec_sql "$source_db" 'ALTER FUNCTION public.phara_rank_tree_sync() SECURITY INVOKER'
verify_fixed "$source_db" "$case_dir/source-data" "$case_dir" 68
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
if docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-voice69:ci migrate > "$work/unapproved-69.log" 2>&1; then echo 'Unapproved M069 admitted' >&2; exit 1; fi
grep -F 'M069 migration requires separately reviewed maintenance approval' "$work/unapproved-69.log" >/dev/null
[[ $(query "$source_db" "SELECT max(version)=68 AND to_regclass('public.phara_draft_voice_canary_owner_actions') IS NULL FROM phara_schema_migrations") == t ]]
docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 phara-voice69:ci migrate >/dev/null
docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-voice69:ci migrate >/dev/null
[[ $(query "$source_db" 'SELECT max(version) FROM phara_schema_migrations') == 69 ]]
for cmd in serve migrate; do
  if timeout 12s docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-rank68:ci "$cmd" > "$work/refuse-69-$cmd.log" 2>&1; then rc=0; else rc=$?; fi
  [[ "$rc" != 0 && "$rc" != 124 ]] && grep -F 'schema version is 69, expected 68' "$work/refuse-69-$cmd.log"
done
unset DATABASE_URL
phase=voice69-seed-and-capture
# Exact prior synthetic owner/diagnostic/runtime nonce evidence, no authority.
docker exec -i "$source_db" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara < "$repo/deploy/load/voice-m069-seed-review.sql" >/dev/null
voice_dir="$work/schema-69"; mkdir -m 700 "$voice_dir"; new_capture_dir "$voice_dir/ciphertext"
schema_fingerprint "$source_db" > "$voice_dir/schema.expected"
acl_fingerprint "$source_db" > "$voice_dir/acl.expected"
data_fingerprint "$source_db" > "$voice_dir/data.expected"
# Exact former local proof's only intended data changes: owner states, human
# sessions and revocation outbox/aggregate versions. Compare all other rows.
unchanged_voice(){ data_fingerprint "$1" | grep -Ev '^phara_(web_sessions|draft_voice_canary_owner_actions|platform_outbox|platform_aggregate_versions)\|'; }
unchanged_voice "$source_db" > "$voice_dir/unchanged.expected"
owner_expected=$(query "$source_db" "SELECT encode(sha256(convert_to(jsonb_agg(to_jsonb(p)||jsonb_build_object('state',CASE WHEN state IN('prepared','approved','claimed') THEN 'revoked' ELSE state END) ORDER BY permit_id)::text,'UTF8')),'hex') FROM phara_draft_voice_canary_owner_actions p")
expected_revocation=$(query "$source_db" "SELECT platform_session_id::text||'|'||account_id||'|'||platform_session_epoch FROM phara_web_sessions WHERE token_hash=decode(repeat('51',32),'hex')")
[[ "$owner_expected" =~ ^[a-f0-9]{64}$ && "$expected_revocation" =~ ^[a-f0-9-]{36}\|[0-9]+\|7$ ]]
capture_point "$source_net" "$case_dir/source-data" "$voice_dir/ciphertext"; voice_point="$point"
old68_helper="$helper_dir/legacy-schema68-helper.py"
git -C "$repo" show "$historic_revision:deploy/workspace-local-backup.py" > "$old68_helper"; chmod 644 "$old68_helper"
phase=voice69-old-helper-refusal
start_db voice69-old-helper restore-postgres owner; target_db="$db"; target_net="$net_name"; target_data="$voice_dir/old-restore"; new_restore_dir "$target_data"
if output=$(restore_point "$target_net" "$target_data" "$voice_dir/ciphertext" "$old68_helper" "$voice_point" 2>/dev/null); then echo 'Schema69 admitted by exact old68 helper' >&2; exit 1; fi
[[ -z "$output" && ! -e "$target_data/attachments" && $(query "$target_db" "SELECT to_regclass('public.phara_schema_migrations') IS NULL") == t ]]
phase=voice69-real-restore
[[ $(restore_point "$target_net" "$target_data" "$voice_dir/ciphertext" "$helper" "$voice_point") == "$voice_point" ]]
[[ $(query "$target_db" 'SELECT max(version) FROM phara_schema_migrations') == 69 ]]
schema_fingerprint "$target_db" | cmp -s - "$voice_dir/schema.expected"
acl_fingerprint "$target_db" | cmp -s - "$voice_dir/acl.expected"
unchanged_voice "$target_db" | cmp -s - "$voice_dir/unchanged.expected"
check_attachment "$target_data"
[[ $(query "$target_db" "SELECT encode(sha256(convert_to(jsonb_agg(to_jsonb(p) ORDER BY permit_id)::text,'UTF8')),'hex') FROM phara_draft_voice_canary_owner_actions p") == "$owner_expected" ]]
[[ $(query "$target_db" "SELECT count(*) FROM phara_web_sessions WHERE token_hash=decode(repeat('51',32),'hex')") == 0 ]]
[[ $(query "$target_db" "SELECT (payload->>'sessionId')||'|'||(payload->>'accountId')||'|'||(payload->>'sessionEpoch') FROM phara_platform_outbox WHERE event_type='identity.session.revoked'") == "$expected_revocation" ]]
[[ $(query "$target_db" "SELECT count(*) FROM phara_draft_voice_runtime_bindings b JOIN phara_draft_voice_canary_owner_actions p USING(permit_id) WHERE p.state IN ('prepared','approved','claimed')") == 0 ]]
[[ $(query "$target_db" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE (left(p.proname,11)='phara_rank_' OR p.proname='phara_account_deactivation_revoke') AND a.grantee=0") == 0 ]]
exec_sql "$target_db" "UPDATE phara_navigation_preferences SET visible_tabs=ARRAY['overview'] WHERE account_id=1; UPDATE phara_tasks SET status_id=2 WHERE id=1;"
[[ $(query "$target_db" 'SELECT tabs_version FROM phara_navigation_preferences WHERE account_id=1') == 3 && $(query "$target_db" 'SELECT revision FROM phara_kanban_rank_bucket WHERE status_id=1') == 8 ]]
data_fingerprint "$source_db" | cmp -s - "$voice_dir/data.expected"
phase=voice69-restored-ordinary-startup
export DATABASE_URL="postgres://phara:$PGPASSWORD@restore-postgres:5432/phara?sslmode=disable"
docker run --rm --pull never --network "$target_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara-voice69:ci migrate >/dev/null
old_server="phara-ranked-review-voice69-$nonce"
docker run -d --rm --pull never --name "$old_server" --label "$label" --network "$target_net" -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_BASE_URL=http://127.0.0.1:8080 -e PHARA_ADDR=127.0.0.1:8080 -e PHARA_RANKED_ORDER_ENABLED=1 --mount "type=bind,source=$target_data,target=/var/lib/phara" phara-voice69:ci serve >/dev/null
for i in $(seq 1 40); do if docker exec "$old_server" /usr/local/bin/phara check http://127.0.0.1:8080/readyz >/dev/null 2>&1; then break; fi; sleep 1; done
docker exec "$old_server" /usr/local/bin/phara check http://127.0.0.1:8080/readyz >/dev/null
docker rm -f "$old_server" >/dev/null; old_server=""; unset DATABASE_URL
remove_pair "$target_db" "$target_net"
echo 'PASS actual ordinary M069 encrypted restore, exact old68 binary/helper refusal, terminal voice owner evidence, M065 human session fence, unchanged rank/ACL/attachment and current restored readiness; no activation.'
