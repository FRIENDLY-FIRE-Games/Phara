#!/usr/bin/env bash
# Real encrypted M074→M075 fixture. GitHub-hosted disposable synthetic data ONLY.
set -Eeuo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
old=d989e0e113542c5d21bbdda0e2f3a493c2dbea39a7c3e96c28eef56921b1274d
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara-calendar-old:ci)" == "$old" ]]
for image in phara-calendar:ci phara-calendar-backup:ci; do
  [[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")" == "$revision" ]]
done
pg_image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
docker image inspect "$pg_image" >/dev/null
work=$(mktemp -d "${RUNNER_TEMP:?}/calendar-m075.XXXXXXXX")
nonce=$(openssl rand -hex 6); [[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" == "$RUNNER_TEMP"/calendar-m075.* && -d "$work" && ! -L "$work" ]]
label="phara.calendar-m075=$nonce"; scratch="phara-calendar-m075-scratch-$nonce"
containers=(); networks=()
cleanup(){
  local rc=$? n
  trap - EXIT
  for n in "${containers[@]}"; do
    if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.calendar-m075"}}' "$n" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$n" >/dev/null || rc=1; fi
  done
  for n in "${networks[@]}"; do
    if [[ "$(docker network inspect -f '{{index .Labels "phara.calendar-m075"}}' "$n" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$n" >/dev/null || rc=1; fi
  done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.calendar-m075"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  if [[ "$work" == "$RUNNER_TEMP"/calendar-m075.* && -d "$work" && ! -L "$work" && "$(realpath -e -- "$work")" == "$work" ]]; then
    sudo -n chown -R "$(id -u):$(id -g)" "$work" || rc=1
    rm -rf -- "$work" || rc=1
  fi
  exit "$rc"
}
trap cleanup EXIT; trap 'exit 130' INT; trap 'exit 143' TERM
phase=initialization; trap 'rc=$?; printf "Calendar synthetic fixture refused: phase=%s line=%s\n" "$phase" "$LINENO" >&2; exit "$rc"' ERR
export PGPASSWORD="$(openssl rand -hex 32)" PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY="$(openssl rand -hex 32)" PHARA_AUTH_KEY="$(openssl rand -base64 32)"
export PGDATABASE=phara PGUSER=phara PGPORT=5432 PGSSLMODE=disable
query(){ docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$2"; }
ledger(){ query "$1" "SELECT (SELECT array_agg(version ORDER BY version) FROM public.phara_schema_migrations)=ARRAY(SELECT generate_series(1,$2))"; }
start_db(){
  local key="$1" alias="$2" db_name="phara-calendar-$1-$nonce-db" network="phara-calendar-$1-$nonce"
  [[ "$key" =~ ^(source|migrated|restored)$ && "$alias" =~ ^(postgres|restore-postgres)$ ]]
  if docker container inspect "$db_name" >/dev/null 2>&1; then exit 2; fi
  if docker network inspect "$network" >/dev/null 2>&1; then exit 2; fi
  containers+=("$db_name"); networks+=("$network")
  docker network create --internal --label "$label" "$network" >/dev/null
  [[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.calendar-m075"}}' "$network")" == "true:$nonce" ]]
  docker run -d --pull never --name "$db_name" --label "$label" --network "$network" --network-alias postgres --network-alias restore-postgres --memory 384m     -e POSTGRES_PASSWORD="$(openssl rand -hex 32)" -e POSTGRES_DB=postgres "$pg_image" >/dev/null
  for _ in $(seq 1 40); do docker exec "$db_name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null 2>&1 && break; sleep 1; done
  docker exec "$db_name" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null
  printf "CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '%s';\nCREATE DATABASE phara OWNER phara;\n" "$PGPASSWORD" |
    docker exec -i "$db_name" psql -Xq -v ON_ERROR_STOP=1 -U postgres -d postgres >/dev/null
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.calendar-m075"}}' "$db_name")" == "0:$nonce" ]]
  [[ "$(query "$db_name" "SELECT current_user='phara' AND session_user='phara' AND current_database()='phara' AND NOT rolsuper FROM pg_roles WHERE rolname=current_user")" == t ]]
  db="$db_name"; net="$network"
}
run_app(){
  local image="$1" network="$2" alias="$3"; shift 3
  export DATABASE_URL="postgres://phara:$PGPASSWORD@$alias:5432/phara?sslmode=disable"
  docker run --rm --pull never --network "$network" -e DATABASE_URL -e PHARA_AUTH_KEY "$@" "$image" migrate
}
# The existing format is tested with a separate synthetic age recipient and HMAC.
docker run --rm --pull never --network none --entrypoint age-keygen phara-calendar-backup:ci > "$work/identity" 2>/dev/null
docker run --rm --pull never --network none -i --entrypoint age-keygen phara-calendar-backup:ci -y < "$work/identity" > "$work/recipients" 2>/dev/null
chmod 644 "$work/recipients"
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
docker volume create --driver local --label "$label" --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$scratch" >/dev/null
backup=(docker run --rm --pull never -i --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001
  --mount "type=volume,source=$scratch,target=/run/phara-messenger-scratch,volume-nocopy"
  --mount "type=bind,source=$repo/deploy/messenger-backup.py,target=/opt/phara/messenger-backup.py,readonly"
  --mount "type=bind,source=$repo/deploy/workspace-local-backup.py,target=/opt/phara/workspace-local-backup.py,readonly"
  --mount "type=bind,source=$repo/deploy/schema-backup-receipt.py,target=/opt/phara/schema-backup-receipt.py,readonly"
  -e PGPORT -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY -e HOME=/run/phara-messenger-scratch -e TMPDIR=/run/phara-messenger-scratch --entrypoint python3)
stack=$(python3 - "$repo/deploy" <<'PY'
import hashlib,json,pathlib,sys
r=pathlib.Path(sys.argv[1]);v={n:hashlib.sha256((r/n).read_bytes()).hexdigest() for n in ('backup.py','messenger-backup.py','workspace-local-backup.py')}
print(hashlib.sha256(json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')).hexdigest())
PY
)
make_data(){ mkdir -m700 "$1"; touch "$1/.phara-volume"; sudo -n chown -R 10001:10001 "$1"; }
make_capture(){ mkdir -m700 "$1"; sudo -n chown 10001:10001 "$1"; }
capture(){
  local network="$1" data="$2" cipher="$3" receipt="$4"
  local -a args=("${backup[@]}" --network "$network" -e PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-backup -e PGHOST=postgres
    --mount "type=bind,source=$work/recipients,target=/run/phara-backup/recipients.txt,readonly"
    --mount "type=bind,source=$data,target=/var/lib/phara,readonly"
    --mount "type=bind,source=$cipher,target=/run/phara-workspace-backups" phara-calendar-backup:ci -I -B)
  point=$("${args[@]}" /opt/phara/workspace-local-backup.py create)
  [[ "$point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ ]]
  "${args[@]}" /opt/phara/schema-backup-receipt.py workspace status "$stack" > "$receipt"
}
restore(){
  local network="$1" data="$2" cipher="$3" point_id="$4" receipt="$5" project="$6"
  "${backup[@]}" --network "$network" -e "PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-restore-$project" -e PGHOST=restore-postgres     --mount "type=bind,source=$cipher,target=/run/phara-workspace-backups,readonly"     --mount "type=bind,source=$data,target=/var/lib/phara" phara-calendar-backup:ci -I -B     /opt/phara/schema-backup-receipt.py workspace restore "$stack" "$point_id" < "$work/identity" > "$receipt"
}
verify_receipts(){
  python3 - "$1" "$2" "$3" <<'PY'
import json,sys,re
a,b=[json.load(open(p)) for p in sys.argv[1:3]]
assert a['schema']==b['schema']==int(sys.argv[3])
assert b['isolatedRestoreVerified'] is True
for k in ('point','service','schema','postgresMajor','ciphertextSHA256','authenticatedMarkerSHA256','helperStackSHA256','scopeSHA256'):
    assert a[k]==b[k],k
assert re.fullmatch('[a-f0-9]{64}',a['scopeSHA256'])
PY
}
attachment_id=$(printf 'A%.0s' {1..43})
python3 - "$work/attachment.png" <<'PY'
import struct,zlib,sys
def chunk(kind,body):return struct.pack('>I',len(body))+kind+body+struct.pack('>I',zlib.crc32(kind+body))
with open(sys.argv[1],'wb') as f:f.write(b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',1,1,8,6,0,0,0))+chunk(b'IDAT',zlib.compress(b'\x00\x11\x22\x33\xff'))+chunk(b'IEND',b''))
PY
attachment_size=$(stat -c '%s' "$work/attachment.png"); attachment_sha=$(sha256sum "$work/attachment.png" | cut -d' ' -f1)
check_attachment(){ [[ "$(sudo -n sha256sum "$1/attachments/$attachment_id" | cut -d' ' -f1)" == "$attachment_sha" ]]; }
phase=exact-old-migrate
start_db source postgres; source_db=$db; source_net=$net
run_app phara-calendar-old:ci "$source_net" postgres   -e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3   -e PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675   -e PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01   -e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02   -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78   -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 >/dev/null
[[ "$(ledger "$source_db" 74)" == t ]]
mkdir -m700 "$work/source-data" "$work/source-data/attachments"; touch "$work/source-data/.phara-volume"
cp "$work/attachment.png" "$work/source-data/attachments/$attachment_id"; sudo -n chown -R 10001:10001 "$work/source-data"
docker exec -i "$source_db" psql -Xq -1 -v ON_ERROR_STOP=1 -v "attachment_id=$attachment_id" -v "attachment_size=$attachment_size" -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('calendar-source@example.test',now(),'',false),('calendar-reader@example.test',now(),'',false);
INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic Calendar workspace',1);
INSERT INTO phara_documents(space_id,version) VALUES(1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Calendar source fixture','{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,1);
INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES(:'attachment_id',1,1,'image/png',:'attachment_size'::bigint);
INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'CAL',1,false);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'Synthetic Calendar task',1,1);
INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;
SQL
phase=old-encrypted-restore
make_capture "$work/old-cipher"; capture "$source_net" "$work/source-data" "$work/old-cipher" "$work/old-status.json"; old_point=$point
start_db migrated restore-postgres; migrated_db=$db; migrated_net=$net
# Both fixed aliases resolve only to this one private target DB.
make_data "$work/migrated-data"
restore "$migrated_net" "$work/migrated-data" "$work/old-cipher" "$old_point" "$work/old-restored.json" "$nonce"
verify_receipts "$work/old-status.json" "$work/old-restored.json" 74
check_attachment "$work/migrated-data"
[[ "$(query "$migrated_db" 'SELECT count(*) FROM public.phara_tasks')" == 1 && "$(ledger "$migrated_db" 74)" == t ]]
run_app phara-calendar-old:ci "$migrated_net" restore-postgres >/dev/null
phase=exact-m075
if run_app phara-calendar:ci "$migrated_net" restore-postgres > "$work/unapproved.log" 2>&1; then echo 'Unapproved M075 admitted' >&2; exit 1; fi
[[ "$(ledger "$migrated_db" 74)" == t ]]
run_app phara-calendar:ci "$migrated_net" restore-postgres -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df >/dev/null
[[ "$(ledger "$migrated_db" 75)" == t ]]
run_app phara-calendar:ci "$migrated_net" restore-postgres >/dev/null
if run_app phara-calendar-old:ci "$migrated_net" restore-postgres > "$work/old-refused.log" 2>&1; then echo 'Old binary admitted M075' >&2; exit 1; fi
docker exec -i "$migrated_db" psql -Xq -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_calendar_categories(owner_id,name,color) VALUES(NULL,'Common synthetic','#336699'),(1,'Personal synthetic','#123456');
INSERT INTO phara_calendar_editors(category_id,account_id) VALUES(1,2);
INSERT INTO phara_calendar_items(category_id,title,note,priority,start_date,end_date,time_zone,rule) VALUES
(1,'Synthetic repeat','recurrence',2,'2027-03-01','2027-03-01','UTC','{"frequency":"daily","interval":1,"count":3}'::jsonb);
INSERT INTO phara_calendar_items(category_id,title,note,priority,start_date,end_date,time_zone,series_id,occurrence_date,completed_at) VALUES
(1,'Synthetic completed occurrence','detached',2,'2027-03-02','2027-03-02','UTC',1,'2027-03-02','2027-03-02T12:00:00Z');
INSERT INTO phara_calendar_skips(series_id,occurrence_date) VALUES(1,'2027-03-02');
INSERT INTO phara_calendar_blocks(account_id,task_id,start_date) VALUES(1,1,'2027-03-03');
INSERT INTO phara_calendar_priorities(account_id,task_id,priority) VALUES(1,1,2);
INSERT INTO phara_calendar_operations(account_id,key,request_hash,response,created_at) VALUES
(1,'11111111-2222-4333-8444-555555555555',decode(repeat('ab',32),'hex'),'{"id":1,"version":1}'::jsonb,'2027-01-02T00:00:00Z');
SQL
fingerprint(){
  local db="$1" name
  for name in categories editors items skips blocks priorities operations; do
    query "$db" "SELECT '$name',count(*),encode(sha256(convert_to(string_agg(to_jsonb(t)::text,E'\\n' ORDER BY to_jsonb(t)::text),'UTF8')),'hex') FROM public.phara_calendar_$name t"
  done
  for name in categories items blocks; do query "$db" "SELECT '$name',last_value,is_called FROM public.phara_calendar_${name}_id_seq"; done
}
fingerprint "$migrated_db" > "$work/calendar-expected"
for name in categories editors items skips blocks priorities operations; do [[ "$(query "$migrated_db" "SELECT count(*)>0 FROM public.phara_calendar_$name")" == t ]]; done
phase=m075-encrypted-restore
make_capture "$work/new-cipher"
capture "$migrated_net" "$work/migrated-data" "$work/new-cipher" "$work/new-status.json"; new_point=$point
start_db restored restore-postgres; restored_db=$db; restored_net=$net
make_data "$work/restored-data"
restore "$restored_net" "$work/restored-data" "$work/new-cipher" "$new_point" "$work/new-restored.json" "${nonce}2"
verify_receipts "$work/new-status.json" "$work/new-restored.json" 75
python3 - "$work/old-status.json" "$work/new-status.json" <<'PY'
import json,sys
a,b=[json.load(open(p)) for p in sys.argv[1:]]
assert a['scopeSHA256']==b['scopeSHA256'] and a['schema']==74 and b['schema']==75
PY
fingerprint "$restored_db" | cmp -s - "$work/calendar-expected"
check_attachment "$work/restored-data"
[[ "$(ledger "$restored_db" 75)" == t && "$(query "$restored_db" 'SELECT count(*) FROM public.phara_tasks')" == 1 ]]
run_app phara-calendar:ci "$restored_net" restore-postgres >/dev/null
phase=identity-insertions
[[ "$(query "$restored_db" "INSERT INTO public.phara_calendar_categories(name,color) VALUES('Post-restore synthetic','#112233') RETURNING id")" == 3 ]]
[[ "$(query "$restored_db" "INSERT INTO public.phara_calendar_items(category_id,title) VALUES(1,'Post-restore synthetic') RETURNING id")" == 3 ]]
[[ "$(query "$restored_db" "INSERT INTO public.phara_calendar_blocks(account_id,task_id,start_date) VALUES(1,1,'2027-03-04') RETURNING id")" == 2 ]]
query "$restored_db" 'ALTER SEQUENCE public.phara_calendar_categories_id_seq INCREMENT BY 2' >/dev/null
if run_app phara-calendar:ci "$restored_net" restore-postgres > "$work/sequence-refused.log" 2>&1; then echo 'Sequence configuration drift admitted' >&2; exit 1; fi
query "$restored_db" 'ALTER SEQUENCE public.phara_calendar_categories_id_seq INCREMENT BY 1' >/dev/null
run_app phara-calendar:ci "$restored_net" restore-postgres >/dev/null
echo 'PASS M074 encrypted recovery, exact M075 approval, old binary refusal, nonempty seven-table encrypted M075 capture/restore, same authenticated scope, identity state and new insertions, attachment, sequence drift refusal.'
