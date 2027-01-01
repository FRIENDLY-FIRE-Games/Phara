#!/usr/bin/env bash
# Actual schema-13 encrypted local-backend recovery at the maximum attachment
# payload budget. Disposable GitHub-hosted CI ONLY, no public ports/real data.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
for image in phara:ci phara-backup:ci postgres:17.12; do docker image inspect "$image" >/dev/null; done
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
work=$(mktemp -d /tmp/phara-attachment-recovery.XXXXXXXX)
nonce=$(openssl rand -hex 6)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-attachment-recovery\.[A-Za-z0-9]{8}$ ]]
source_net="phara-m008-source-$nonce"; restore_net="phara-m008-restore-$nonce"
source_db="$source_net-db"; restore_db="$restore_net-db"; scratch="phara-m008-scratch-$nonce"
label="phara.attachment-recovery=$nonce"
for name in "$source_db" "$restore_db"; do if docker container inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
for name in "$source_net" "$restore_net"; do if docker network inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
cleanup(){
  rc=$?;trap - EXIT
  for name in "$source_db" "$restore_db"; do if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.attachment-recovery"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$name" >/dev/null || rc=1; fi; done
  for name in "$source_net" "$restore_net"; do if [[ "$(docker network inspect -f '{{index .Labels "phara.attachment-recovery"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$name" >/dev/null || rc=1; fi; done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.attachment-recovery"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  # Only this exact disposable fixture directory; restore ownership of the
  # ciphertext directory before removing test files, no other root paths.
  if [[ "$work" =~ ^/tmp/phara-attachment-recovery\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
    if [[ -d "$work/ciphertext" && ! -L "$work/ciphertext" ]]; then sudo -n chown "$(id -u):$(id -g)" "$work/ciphertext" || rc=1; fi
    rm -rf -- "$work" || rc=1
  fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -m 700 "$work/ciphertext"; sudo -n chown 10001:10001 "$work/ciphertext"
# Synthetic keys only: identity stdin for restore, no key content in logs.
docker run --rm --pull never --network none --entrypoint age-keygen phara-backup:ci > "$work/identity" 2>/dev/null
docker run --rm --pull never --network none -i --entrypoint age-keygen phara-backup:ci -y < "$work/identity" > "$work/recipients" 2>/dev/null
chmod 644 "$work/recipients"
export PGPASSWORD="$(openssl rand -hex 32)" PHARA_MESSENGER_BACKUP_AUTH_KEY="$(openssl rand -hex 32)"
export PHARA_PLATFORM_SCOPE="$(python3 -c 'import uuid; print(uuid.uuid4())')"
export PGHOST=messenger-postgres PGDATABASE=messenger PGUSER=phara_messenger PGSSLMODE=disable
start_db(){
  local name="$1" net="$2"
  docker network create --internal --label "$label" "$net" >/dev/null
  [[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.attachment-recovery"}}' "$net")" == "true:$nonce" ]]
  local bootstrap_password
  bootstrap_password=$(openssl rand -hex 32)
  [[ "$bootstrap_password" =~ ^[a-f0-9]{64}$ && "$PGPASSWORD" =~ ^[a-f0-9]{64}$ && "$bootstrap_password" != "$PGPASSWORD" ]]
  docker run -d --pull never --name "$name" --label "$label" --network "$net" --network-alias messenger-postgres --memory 384m \
    -e POSTGRES_PASSWORD="$bootstrap_password" -e POSTGRES_DB=messenger -e POSTGRES_USER=phara_messenger_bootstrap \
    -e PHARA_MESSENGER_DB_PASSWORD="$PGPASSWORD" --mount "type=bind,source=$repo/deploy/provision-messenger.sh,target=/docker-entrypoint-initdb.d/001-role.sh,readonly" postgres:17.12 >/dev/null
  for _ in $(seq 1 40); do if docker exec "$name" pg_isready -h 127.0.0.1 -U phara_messenger_bootstrap -d messenger >/dev/null 2>&1; then break; fi; sleep 1; done
  docker exec "$name" pg_isready -h 127.0.0.1 -U phara_messenger_bootstrap -d messenger >/dev/null
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.attachment-recovery"}}' "$name")" == "0:$nonce" ]]
  # Both source and independent restore DB must have the ordinary runtime and
  # separate bootstrap owner exactly as the production Messenger topology.
  [[ "$(docker exec -e PGPASSWORD "$name" psql -XAtq -v ON_ERROR_STOP=1 -h 127.0.0.1 -U phara_messenger -d messenger -c "SELECT current_database()='messenger' AND current_user='phara_messenger' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolinherit OR rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara_messenger_bootstrap' AND rolcanlogin AND rolsuper) AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba='phara_messenger_bootstrap'::regrole) AND NOT EXISTS(SELECT 1 FROM pg_database d CROSS JOIN LATERAL aclexplode(coalesce(d.datacl,acldefault('d',d.datdba))) a WHERE d.datname=current_database() AND a.grantee=0) AND NOT EXISTS(SELECT 1 FROM pg_namespace n CROSS JOIN LATERAL aclexplode(coalesce(n.nspacl,acldefault('n',n.nspowner))) a WHERE n.nspname='public' AND a.grantee=0 AND a.privilege_type='CREATE') AND has_database_privilege(current_user,current_database(),'CONNECT') AND has_schema_privilege(current_user,'public','USAGE,CREATE') AND to_regclass('public.messenger_schema_migrations') IS NULL;")" == t ]]
}
start_db "$source_db" "$source_net"
docker run --rm --pull never --network "$source_net" -e PGHOST -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_PLATFORM_SCOPE -e PHARA_MESSENGER_M010_APPROVAL=548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec -e PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882 -e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd --entrypoint /usr/local/bin/phara-messenger phara:ci migrate
# Four messages × two 4MiB files, two accounts/channels within all payload
# quotas. Deterministic incompressible synthetic fixture generated on a pipe;
# only hash aggregate/count/size are kept for verification.
python3 - "$work/expected" <<'PY' | docker exec -i "$source_db" psql -X -q -v ON_ERROR_STOP=1 -U phara_messenger -d messenger >/dev/null 2>&1
import hashlib,random,sys,uuid,struct,zlib
rng=random.Random(808); rows=[]
def chunk(kind,data):
    return struct.pack('>I',len(data))+kind+data+struct.pack('>I',zlib.crc32(kind+data))
# A real 8-bit RGBA single-frame PNG, incompressible pixels. Keep exact
# 32MiB total by adjusting its raw partner (both within 5MiB/file).
raster=b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',1024,1024,8,6,0,0,0))+chunk(b'IDAT',zlib.compress(b''.join(b'\x00'+rng.randbytes(4096) for _ in range(1024)),1))+chunk(b'IEND',b'')
assert 3<<20 < len(raster) < 5<<20
print("BEGIN;")
for account in (1,2):
    channel=str(uuid.uuid4()); print(f"INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES('{channel}','text','private','Synthetic attachment recovery',{account});")
    print(f"INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES('{channel}',{account},'creator');")
    for seq in (1,2):
        message=str(uuid.uuid4());print(f"INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES('{message}','{channel}',{seq},{account},'{uuid.uuid4()}',1,'{{\"type\":\"doc\",\"content\":[{{\"type\":\"paragraph\"}}]}}','',decode(repeat('00',32),'hex'));")
        for position in (1,2):
            id=str(uuid.uuid4());presentation='';content_type='application/octet-stream';filename='synthetic.bin'
            if account==1 and seq==1 and position==1:
                data=raster;presentation='image';content_type='image/png';filename='synthetic.png'
            else:
                data=rng.randbytes((8<<20)-len(raster) if account==1 and seq==1 else 4<<20)
            rows.append((id,hashlib.sha256(data).hexdigest(),presentation,len(data)))
            print(f"INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data,presentation) VALUES('{id}','{channel}','{message}',{position},'{filename}','{content_type}',{len(data)},decode('{data.hex()}','hex'),'{presentation}');")
print('COMMIT;');rows.sort();digest=hashlib.sha256(''.join(v for _,v,_,_ in rows).encode()).hexdigest()
open(sys.argv[1],'w').write('8|33554432|1|'+str(len(raster))+'|'+digest+'\n')
PY
verify_db(){ docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger -c "SELECT count(*),sum(size),count(*) FILTER(WHERE presentation='image'),sum(size) FILTER(WHERE presentation='image'),encode(sha256(convert_to(string_agg(encode(sha256(data),'hex'),'' ORDER BY id),'UTF8')),'hex') FROM messenger_message_attachments" | cmp -s - "$work/expected"; }
verify_db "$source_db"
docker volume create --driver local --label "$label" --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$scratch" >/dev/null
backup=(docker run --rm --pull never -i --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001
  --mount "type=volume,source=$scratch,target=/run/phara-messenger-scratch,volume-nocopy"
  --mount "type=bind,source=$work/recipients,target=/run/phara-backup/recipients.txt,readonly"
  --mount "type=bind,source=$repo/deploy/messenger-backup.py,target=/opt/phara/messenger-backup.py,readonly"
  -e PGHOST -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_PLATFORM_SCOPE -e PHARA_MESSENGER_BACKUP_AUTH_KEY
  -e PHARA_MESSENGER_BACKUP_BACKEND=local -e HOME=/run/phara-messenger-scratch -e TMPDIR=/run/phara-messenger-scratch --entrypoint python3)
point=$("${backup[@]}" --network "$source_net" --mount "type=bind,source=$work/ciphertext,target=/run/phara-messenger-backups" phara-backup:ci -I /opt/phara/messenger-backup.py create)
[[ "$point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ ]]
"${backup[@]}" --network "$source_net" --mount "type=bind,source=$work/ciphertext,target=/run/phara-messenger-backups" phara-backup:ci -I /opt/phara/messenger-backup.py status >/dev/null
verify_db "$source_db"
start_db "$restore_db" "$restore_net"
"${backup[@]}" --network "$restore_net" --mount "type=bind,source=$work/ciphertext,target=/run/phara-messenger-backups,readonly" -e "PHARA_MESSENGER_RESTORE_PROJECT=phara-messenger-restore-$nonce" phara-backup:ci -I /opt/phara/messenger-backup.py restore "$point" < "$work/identity" >/dev/null
verify_db "$restore_db"
[[ "$(docker exec "$restore_db" psql -XAtq -U phara_messenger -d messenger -c 'SELECT max(version) FROM messenger_schema_migrations')" == 13 ]]
verify_db "$source_db"
echo 'PASS actual schema-13 local encrypted recovery at full 32MiB attachment payload budget; byte hash/count preserved.'
