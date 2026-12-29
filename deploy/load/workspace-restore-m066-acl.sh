#!/usr/bin/env bash
# Disposable hosted fixture ONLY. Real workspace backup/restore for known schema
# 65/66/67, exact old-helper control and malformed target/archive refusal.
set -Eeuo pipefail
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
work=$(mktemp -d /tmp/phara-workspace-acl.XXXXXXXX)
nonce=$(openssl rand -hex 6)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-workspace-acl\.[A-Za-z0-9]{8}$ ]]
label="phara.workspace-acl=$nonce"; scratch="phara-workspace-acl-scratch-$nonce"
containers=(); networks=()
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
remove_pair(){
  local db="$1" net="$2"
  if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.workspace-acl"}}' "$db" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$db" >/dev/null; fi
  if [[ "$(docker network inspect -f '{{index .Labels "phara.workspace-acl"}}' "$net" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$net" >/dev/null; fi
}
cleanup(){
  rc=$?; trap - EXIT
  for i in "${!containers[@]}"; do remove_pair "${containers[$i]}" "${networks[$i]}" || rc=1; done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.workspace-acl"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  if [[ "$work" =~ ^/tmp/phara-workspace-acl\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
    sudo -n chown -R "$(id -u):$(id -g)" "$work" || rc=1
    rm -rf -- "$work" || rc=1
  fi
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
# Exact old helper control from the current-main base, not reconstructed.
legacy_revision=6aa440e46bff9f54580e9696dd1fdc205a8e7ebe4839491f5c07a30110d0ac82
git -C "$repo" show "$legacy_revision:deploy/workspace-local-backup.py" > "$work/legacy-helper.py"
chmod 644 "$work/legacy-helper.py"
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
    docker run --rm --pull never --network "$source_net" -e DATABASE_URL -e PHARA_AUTH_KEY phara:ci migrate >/dev/null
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
# Execute exact product SQL in actual PostgreSQL inside a transaction with
# adversarial fixture mutations. A rejection must come from the expected guard;
# psql rollback restores the original catalog. Never log raw SQL errors.
negative_catalog(){
  local target_net="$1" schema="$2"
  "${backup[@]}" --network "$target_net" -e PGHOST=restore-postgres -e "PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-restore-$nonce" \
    --mount "type=bind,source=$repo/deploy/workspace-local-backup.py,target=/opt/phara/workspace-local-backup.py,readonly" \
    phara-backup:ci -I -c '
import importlib.util,subprocess,sys
spec=importlib.util.spec_from_file_location("workspace", "/opt/phara/workspace-local-backup.py")
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);m.configure("restore");m.key_from_env()
schema=int(sys.argv[1]); fn="public.phara_account_deactivation_revoke()"
if schema==65:
    cases=[(65,"CREATE FUNCTION public.phara_account_deactivation_revoke() RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;","unexpected M066 object in legacy workspace restore")]
else:
    cases=[
      (67,"ALTER FUNCTION "+fn+" RENAME TO synthetic_missing_function;","workspace restore M066 function set mismatch"),
      (67,"CREATE FUNCTION public.phara_account_deactivation_revoke(integer) RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;","workspace restore M066 function set mismatch"),
      (67,"ALTER FUNCTION "+fn+" RENAME TO synthetic_wrong_signature; CREATE FUNCTION public.phara_account_deactivation_revoke(integer) RETURNS integer LANGUAGE sql AS $$ SELECT 1 $$;","workspace restore M066 function metadata mismatch"),
      (67,"CREATE SCHEMA synthetic_shadow; ALTER FUNCTION "+fn+" SET SCHEMA synthetic_shadow;","workspace restore M066 function metadata mismatch"),
      (67,"ALTER FUNCTION "+fn+" SECURITY DEFINER;","workspace restore M066 function metadata mismatch"),
      (67,"CREATE OR REPLACE FUNCTION "+fn+" RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;","workspace restore M066 function metadata mismatch"),
      (67,"CREATE ROLE synthetic_acl_owner NOLOGIN; ALTER FUNCTION "+fn+" OWNER TO synthetic_acl_owner;","workspace restore M066 function metadata mismatch"),
      (67,"CREATE ROLE synthetic_acl_foreign NOLOGIN; GRANT EXECUTE ON FUNCTION "+fn+" TO synthetic_acl_foreign;","workspace restore M066 unexpected function ACL"),
      (67,"ALTER TABLE public.phara_accounts DISABLE TRIGGER phara_account_deactivation_revoke;","workspace restore M066 trigger metadata mismatch"),
      (66,"","workspace restore ACL context mismatch"),
    ]
for expected,setup,reason in cases:
    sql=m.RESTORE_ACL_CONTEXT+(m.RESTORE_ACL_LEGACY if expected<66 else m.RESTORE_ACL_M066)
    result=subprocess.run(m.common.PSQL+["--dbname=phara","--single-transaction","--set=workspace_schema="+str(expected),"--file=-"],
      input=(setup+"\n"+sql).encode(),stdout=subprocess.DEVNULL,stderr=subprocess.PIPE,timeout=20)
    if result.returncode==0 or reason.encode() not in result.stderr:
        raise RuntimeError("unexpected malformed workspace ACL rejection phase")
    print("PASS actual malformed catalog rejected:",reason)
' "$schema"
}
assert_denied_role(){
  local target_db="$1" actor="$2"
  docker exec -i "$target_db" psql -X -q -v ON_ERROR_STOP=1 -U "$actor" -d phara >/dev/null <<'SQL'
BEGIN;
CREATE ROLE synthetic_acl_probe NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
SET LOCAL ROLE synthetic_acl_probe;
CREATE TEMP TABLE acl_probe_target(id integer);
DO $probe$
BEGIN
    IF NOT has_schema_privilege(current_user,'public','USAGE') OR has_function_privilege(current_user,'public.phara_account_deactivation_revoke()','EXECUTE') THEN
        RAISE EXCEPTION 'restricted role unexpectedly has M066 EXECUTE';
    END IF;
    BEGIN
        EXECUTE 'CREATE TRIGGER acl_probe_trigger BEFORE INSERT ON pg_temp.acl_probe_target FOR EACH ROW EXECUTE FUNCTION public.phara_account_deactivation_revoke()';
        RAISE EXCEPTION 'restricted role could attach M066 trigger function';
    EXCEPTION WHEN insufficient_privilege THEN NULL;
    END;
END $probe$;
ROLLBACK;
SQL
}
new_helper="$repo/deploy/workspace-local-backup.py"
for schema in 65 66 67; do
  phase="schema-$schema-source"; echo "Starting $phase"
  case_dir="$work/schema-$schema"; mkdir -m 700 "$case_dir"
  start_db "$schema-source" postgres owner; source_db="$db"; source_net="$net_name"
  phase="schema-$schema-seed"
  seed_source "$source_db" "$schema" "$source_net" "$case_dir/source-data"
  [[ "$(public_exec "$source_db")" == 0 && "$(function_count "$source_db")" == "$([[ "$schema" == 65 ]] && echo 0 || echo 1)" ]]
  phase="schema-$schema-fingerprints"
  schema_fingerprint "$source_db" > "$case_dir/schema.expected"
  data_fingerprint "$source_db" > "$case_dir/data.expected"
  acl_fingerprint "$source_db" > "$case_dir/acl.expected"
  printf "Synthetic source trusted extension owner identities: " ; extension_owners "$source_db"
  [[ "$(wc -l < "$case_dir/data.expected")" -gt 20 && "$(wc -l < "$case_dir/acl.expected")" -gt 20 ]]
  phase="schema-$schema-capture"
  new_capture_dir "$case_dir/ciphertext"
  capture_point "$source_net" "$case_dir/source-data" "$case_dir/ciphertext"; normal_point="$point"
  # Verify actual documented Compose bootstrap-user target and non-superuser
  # owner target in schema67; older 65/66 each get a real isolated restore.
  modes=(bootstrap); if [[ "$schema" == 66 ]]; then modes=(owner); elif [[ "$schema" == 67 ]]; then modes=(bootstrap owner); fi
  for mode in "${modes[@]}"; do
    phase="schema-$schema-$mode-restore-start"; echo "Starting $phase"
    start_db "$schema-$mode" restore-postgres "$mode"; target_db="$db"; target_net="$net_name"
    target_data="$case_dir/restore-$mode"; new_restore_dir "$target_data"
    phase="schema-$schema-$mode-restore"
    [[ "$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext" "$new_helper" "$normal_point")" == "$normal_point" ]]
    phase="schema-$schema-$mode-verify"
    printf "Synthetic target trusted extension owner identities: " ; extension_owners "$target_db"
    verify_fixed "$target_db" "$target_data" "$case_dir" "$schema"
    phase="schema-$schema-$mode-denied"
    if [[ "$schema" == 65 ]]; then
      negative_catalog "$target_net" 65
      verify_fixed "$target_db" "$target_data" "$case_dir" "$schema"
    else
      actor=postgres; [[ "$mode" == bootstrap ]] && actor=phara
      assert_denied_role "$target_db" "$actor"
      verify_fixed "$target_db" "$target_data" "$case_dir" "$schema"
    fi
    printf 'PASS real encrypted schema%s restore (%s role): exact schema/data/sequence/attachment/application ACL and extension effective ACL, M066 PUBLIC EXECUTE=0.\n' "$schema" "$mode"
    remove_pair "$target_db" "$target_net"
  done
  if [[ "$schema" == 67 ]]; then
    # Old helper must reproduce the real bug against the very same archive.
    phase=old-control; echo "Starting $phase"
    start_db 67-old-control restore-postgres bootstrap; target_db="$db"; target_net="$net_name"
    target_data="$case_dir/restore-old"; new_restore_dir "$target_data"
    [[ "$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext" "$work/legacy-helper.py" "$normal_point")" == "$normal_point" ]]
    verify_data "$target_db" "$target_data" "$case_dir" 67
    [[ "$(public_exec "$target_db")" == 1 ]]; acl_fingerprint "$target_db" > "$case_dir/acl.old"
    key='function|public.phara_account_deactivation_revoke()|'
    grep -Fv "$key" "$case_dir/acl.old" > "$case_dir/acl.old.other"
    grep -Fv "$key" "$case_dir/acl.expected" > "$case_dir/acl.expected.other"
    cmp -s "$case_dir/acl.old.other" "$case_dir/acl.expected.other"
    echo 'PASS exact unmodified main helper control reproduces M066 PUBLIC EXECUTE=1, all other ACLs unchanged.'
    phase=malformed-catalog; negative_catalog "$target_net" 67
    [[ "$(public_exec "$target_db")" == 1 ]]; acl_fingerprint "$target_db" | cmp -s - "$case_dir/acl.old"
    verify_data "$target_db" "$target_data" "$case_dir" 67
    remove_pair "$target_db" "$target_net"
    # Actual new helper must refuse a malformed authenticated archive, not
    # merely the direct guard test. This isolated restored target is never used.
    phase=malformed-archive; echo "Starting $phase"
    exec_sql "$source_db" 'ALTER FUNCTION public.phara_account_deactivation_revoke() SECURITY DEFINER'
    new_capture_dir "$case_dir/ciphertext-malformed"; capture_point "$source_net" "$case_dir/source-data" "$case_dir/ciphertext-malformed"
    start_db 67-malformed restore-postgres bootstrap; target_db="$db"; target_net="$net_name"
    target_data="$case_dir/restore-malformed"; new_restore_dir "$target_data"
    if output=$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext-malformed" "$new_helper" "$point" 2>/dev/null); then echo 'Malformed archive unexpectedly admitted' >&2; exit 1; fi
    [[ -z "$output" && "$(query "$target_db" "SELECT prosecdef FROM pg_proc WHERE oid='public.phara_account_deactivation_revoke()'::regprocedure")" == t ]]
    check_attachment "$target_data"
    echo 'PASS actual new restore refuses authenticated malformed SECURITY DEFINER archive; no success/admission.'
    remove_pair "$target_db" "$target_net"
    # Existing archive has no arbitrary ACL data. A foreign default grant on
    # an otherwise-empty synthetic target must be detected and refused, never
    # silently revoked or admitted. This setup cannot reach any real DB.
    phase=foreign-target; echo "Starting $phase"
    start_db 67-foreign-target restore-postgres bootstrap; target_db="$db"; target_net="$net_name"
    exec_sql "$target_db" 'CREATE ROLE synthetic_acl_foreign NOLOGIN; ALTER DEFAULT PRIVILEGES GRANT EXECUTE ON FUNCTIONS TO synthetic_acl_foreign'
    target_data="$case_dir/restore-foreign"; new_restore_dir "$target_data"
    if output=$(restore_point "$target_net" "$target_data" "$case_dir/ciphertext" "$new_helper" "$normal_point" 2>/dev/null); then echo 'Foreign ACL target unexpectedly admitted' >&2; exit 1; fi
    [[ -z "$output" && "$(query "$target_db" "SELECT EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(p.proacl) a WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=(SELECT oid FROM pg_roles WHERE rolname='synthetic_acl_foreign') AND a.privilege_type='EXECUTE')")" == t ]]
    check_attachment "$target_data"
    echo 'PASS actual new restore refuses foreign target ACL without arbitrary privilege mutation/admission.'
    remove_pair "$target_db" "$target_net"
  fi
  check_attachment "$case_dir/source-data"
  remove_pair "$source_db" "$source_net"
done
echo 'PASS existing workspace restore M066 ACL invariant, historical schemas and malformed catalog/archive/target refusal; no production data, flags, backup or restore.'
