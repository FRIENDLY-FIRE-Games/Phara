#!/usr/bin/env bash
# Actual age/HMAC recovery compatibility for unregistered quiet tables.
# Disposable GitHub-hosted CI ONLY. No production data, keys, migration,
# server, S3, or runtime traffic. Exact reviewed #188 helper is mounted from
# its immutable Git object solely for this isolated rehearsal.
set -Eeuo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
review=536b3e290a8373f006a02984259482b55844619e3b24d63115e354a7d4342b67
helper_blob=68b473cc35a23f1c825e3459f758a1702745195c7b92d54c3fb267eae2466a27
messenger_blob=d57ea48d07bdf6c1b53d6820b183cbbaaaf7b4594028bb1dc708f571ab0b3950
[[ "$(git -C "$repo" rev-parse "$review:deploy/workspace-local-backup.py")" == "$helper_blob" ]]
[[ "$(git -C "$repo" rev-parse HEAD:deploy/messenger-backup.py)" == "$messenger_blob" ]]
postgres_image='postgres:17.12@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57'
go_image='golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e'
backup_image=phara-backup:quiet-recovery-ci
[[ "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$backup_image")" == "$revision" ]]
docker image inspect "$postgres_image" "$go_image" >/dev/null
work=$(mktemp -d /tmp/phara-quiet-encrypted.XXXXXXXX)
nonce=$(openssl rand -hex 6)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-quiet-encrypted\.[A-Za-z0-9]{8}$ ]]
label="phara.quiet-encrypted=$nonce"; scratch="phara-quiet-encrypted-scratch-$nonce"
containers=(); networks=()
if docker volume inspect "$scratch" >/dev/null 2>&1; then exit 2; fi
cleanup(){
  rc=$?;trap - EXIT
  for db in "${containers[@]}"; do if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.quiet-encrypted"}}' "$db" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$db" >/dev/null || rc=1; fi; done
  for net in "${networks[@]}"; do if [[ "$(docker network inspect -f '{{index .Labels "phara.quiet-encrypted"}}' "$net" 2>/dev/null || true)" == "$nonce" ]]; then docker network rm "$net" >/dev/null || rc=1; fi; done
  if [[ "$(docker volume inspect -f '{{index .Labels "phara.quiet-encrypted"}}' "$scratch" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$scratch" >/dev/null || rc=1; fi
  if [[ "$work" =~ ^/tmp/phara-quiet-encrypted\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
    sudo -n chown -R "$(id -u):$(id -g)" "$work" || rc=1
    rm -rf -- "$work" || rc=1
  fi
  exit "$rc"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
phase=initialization
trap 'rc=$?; printf "Quiet encrypted fixture refused: phase=%s line=%s\n" "$phase" "$LINENO" >&2; exit "$rc"' ERR
git -C "$repo" show "$review:deploy/workspace-local-backup.py" > "$work/workspace-reviewed.py"
[[ "$(git -C "$repo" hash-object "$work/workspace-reviewed.py")" == "$helper_blob" ]]
chmod 644 "$work/workspace-reviewed.py"
# Actual Go migrators built from exact candidate source; build only, never
# serve. Each DB starts on a distinct internal network with no exposed ports.
mkdir -m 755 "$work/bin"
docker run --rm --pull never -v "$repo:/src:ro" -v "$work/bin:/out" -w /src -e CGO_ENABLED=0 "$go_image" sh -ec 'go build -buildvcs=false -trimpath -o /out/phara ./cmd/phara && go build -buildvcs=false -trimpath -o /out/phara-messenger ./cmd/phara-messenger'
test -x "$work/bin/phara";test -x "$work/bin/phara-messenger"
export PGPASSWORD="$(openssl rand -hex 32)" PHARA_PLATFORM_DB_PASSWORD="$(openssl rand -hex 32)" PHARA_AUTH_KEY="$(openssl rand -base64 32)"
export PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY="$(openssl rand -hex 32)" PHARA_MESSENGER_BACKUP_AUTH_KEY="$(openssl rand -hex 32)"
export PGPORT=5432 PGSSLMODE=disable
start_db(){
  local key="$1" alias="$2" dbname="$3" role="$4"
  db="phara-quiet-encrypted-$key-$nonce-db";net="phara-quiet-encrypted-$key-$nonce"
  [[ "$key" =~ ^[a-z0-9-]+$ && ( "$dbname:$role" == phara:phara || "$dbname:$role" == messenger:phara_messenger ) ]]
  if docker container inspect "$db" >/dev/null 2>&1 || docker network inspect "$net" >/dev/null 2>&1; then exit 2; fi
  containers+=("$db");networks+=("$net")
  docker network create --internal --label "$label" "$net" >/dev/null
  [[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.quiet-encrypted"}}' "$net")" == "true:$nonce" ]]
  docker run -d --pull never --name "$db" --label "$label" --network "$net" --network-alias "$alias" --memory 384m \
    -e POSTGRES_PASSWORD="$(openssl rand -hex 32)" -e POSTGRES_DB=postgres "$postgres_image" >/dev/null
  for _ in {1..40}; do if docker exec "$db" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null 2>&1; then break; fi; sleep 1; done
  docker exec "$db" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null
  [[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.quiet-encrypted"}}' "$db")" == "0:$nonce" ]]
  printf "CREATE ROLE %s LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '%s';\nCREATE DATABASE %s OWNER %s;\n" "$role" "$PGPASSWORD" "$dbname" "$role" | docker exec -i "$db" psql -X -q -v ON_ERROR_STOP=1 -U postgres -d postgres >/dev/null
}
wq(){ docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$2"; }
mq(){ docker exec "$1" psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger -c "$2"; }
ws(){ docker exec -i "$1" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara >/dev/null; }
ms(){ docker exec -i "$1" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara_messenger -d messenger >/dev/null; }
provision(){
  docker exec -i -e PGUSER=postgres -e PGDATABASE=phara -e PGPASSWORD -e PHARA_PLATFORM_DB_PASSWORD "$1" sh -s < "$repo/deploy/provision-platform.sh" >/dev/null
}
phase=workspace-source
start_db owner-source postgres phara phara;owner_source="$db";owner_src_net="$net"
export DATABASE_URL="postgres://phara:$PGPASSWORD@postgres:5432/phara?sslmode=disable"
docker run --rm --pull never --network "$owner_src_net" -v "$work/bin:/fixture:ro" -e DATABASE_URL -e PHARA_AUTH_KEY --entrypoint /fixture/phara "$go_image" migrate >/dev/null
unset DATABASE_URL
[[ "$(wq "$owner_source" 'SELECT max(version) FROM phara_schema_migrations')" == 67 ]]
export PHARA_PLATFORM_SCOPE="$(wq "$owner_source" 'SELECT server_scope::text FROM phara_platform_config WHERE singleton')"
[[ "$PHARA_PLATFORM_SCOPE" =~ ^[0-9a-f-]{36}$ ]]
# Exact 1x1 PNG workspace attachment, no external assets.
attachment_id=$(printf 'A%.0s' {1..43})
python3 - "$work/attachment.png" <<'PY'
import struct,zlib,sys
def chunk(kind,body):
    return struct.pack('>I',len(body))+kind+body+struct.pack('>I',zlib.crc32(kind+body))
with open(sys.argv[1],'wb') as f:
    f.write(b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',1,1,8,6,0,0,0))+chunk(b'IDAT',zlib.compress(b'\x00\x11\x22\x33\xff'))+chunk(b'IEND',b''))
PY
attachment_size=$(stat -c '%s' "$work/attachment.png");attachment_sha=$(sha256sum "$work/attachment.png"|cut -d' ' -f1)
mkdir -m 700 "$work/source-data" "$work/source-data/attachments";touch "$work/source-data/.phara-volume"
cp "$work/attachment.png" "$work/source-data/attachments/$attachment_id";sudo -n chown -R 10001:10001 "$work/source-data"
# Actual unregistered draft tables; ledger deliberately stays at reviewed 67.
cat "$repo/docs/drafts-notification-quiet-hours.sql" "$repo/docs/drafts-notification-quiet-hours-reservation.sql" "$repo/docs/drafts-notification-quiet-hours-step-up.sql" | ws "$owner_source"
docker exec -i "$owner_source" psql -X -q -1 -v ON_ERROR_STOP=1 -v "attachment_id=$attachment_id" -v "attachment_size=$attachment_size" -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('quiet-recovery-admin@example.test',now(),decode(repeat('11',20),'hex'),true),('quiet-recovery-human@example.test',now(),'','f'),('quiet-recovery-other@example.test',now(),'','f'),('quiet-recovery-service@service.phara.invalid',now(),'','f');
INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic quiet recovery workspace',1);
INSERT INTO phara_documents(space_id,version) VALUES(1,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Quiet fixture','{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,1);
INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES(:'attachment_id',1,1,'image/png',:'attachment_size'::bigint);
INSERT INTO phara_service_accounts(account_id,name) VALUES(4,'synthetic-quiet-recovery-service');
INSERT INTO phara_service_space_grants(space_id,account_id,role) VALUES(1,4,'reader');
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode(repeat('21',32),'hex'),1,now()+interval '1 hour',true),(decode(repeat('22',32),'hex'),2,now()+interval '1 hour',false);
INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES(2,decode(repeat('31',32),'hex'),now()+interval '1 hour'),(4,decode(repeat('32',32),'hex'),NULL);
UPDATE phara_account_profiles SET handle='quietrecovery',display_name='Synthetic account' WHERE account_id=1;
INSERT INTO phara_audit_events(occurred_at,actor_id,action,origin,outcome) VALUES(now(),1,'synthetic.quiet.recovery','web','success');
UPDATE phara_draft_notification_quiet_policy SET version=4,mandatory=false,enabled=true,zone='UTC',start_minute=60,end_minute=120 WHERE singleton;
INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES(1,3,true,true,'Asia/Vladivostok',1320,420),(2,5,true,false,'UTC',0,0);
INSERT INTO phara_draft_quiet_dispatch_reservations(dispatch_id,server_scope,recipient_id,session_id,session_epoch,authority_revision,own_version,policy_version,created_at,expires_at,state,terminal_at)
SELECT gen_random_uuid(),p.server_scope,w.account_id,w.platform_session_id,w.platform_session_epoch,COALESCE(av.version,0),3,4,now(),now()+interval '1 second',v.state,CASE WHEN v.state='reserved' THEN NULL ELSE now() END FROM phara_platform_config p CROSS JOIN phara_web_sessions w CROSS JOIN (VALUES('reserved'),('consumed'),('denied')) v(state) LEFT JOIN phara_platform_aggregate_versions av ON av.aggregate_id='account:'||w.account_id::text WHERE p.singleton AND w.mfa_verified;
INSERT INTO phara_draft_quiet_step_up_actions(challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state)
SELECT decode(repeat(v.hash,32),'hex'),p.server_scope,w.account_id,w.token_hash,w.platform_session_epoch,COALESCE(av.version,0),'phara.settings.quiet-hours.mandatory.v1',decode(repeat('55',32),'hex'),now(),now()+interval '2 minutes',v.state FROM phara_platform_config p CROSS JOIN phara_web_sessions w CROSS JOIN (VALUES('61','prepared'),('62','consumed'),('63','invalidated')) v(hash,state) LEFT JOIN phara_platform_aggregate_versions av ON av.aggregate_id='account:'||w.account_id::text WHERE p.singleton AND w.mfa_verified;
SQL
provision "$owner_source"
[[ "$(wq "$owner_source" 'SELECT max(version) FROM phara_schema_migrations')" == 67 ]]
phase=messenger-source
start_db messenger-source messenger-postgres messenger phara_messenger;messenger_source="$db";messenger_src_net="$net"
export PGHOST=messenger-postgres PGDATABASE=messenger PGUSER=phara_messenger
docker run --rm --pull never --network "$messenger_src_net" -v "$work/bin:/fixture:ro" -e PGHOST -e PGDATABASE -e PGUSER -e PGPASSWORD -e PGSSLMODE -e PHARA_PLATFORM_SCOPE --entrypoint /fixture/phara-messenger "$go_image" migrate >/dev/null
[[ "$(mq "$messenger_source" 'SELECT max(version) FROM messenger_schema_migrations')" == 9 ]]
# Exact #203 fixture state shape, not a registered migration or grant.
ms "$messenger_source" <<'SQL'
CREATE TABLE fixture_multi_generations(recipient bigint PRIMARY KEY,epoch bigint NOT NULL CHECK(epoch>0),phase text NOT NULL CHECK(phase IN ('open','pending','unknown')));
CREATE TABLE fixture_multi_envelopes(id uuid PRIMARY KEY,recipient bigint NOT NULL,connection uuid NOT NULL,epoch bigint NOT NULL,state text NOT NULL CHECK(state IN ('queued','sent','invalidated')));
INSERT INTO fixture_multi_generations VALUES(1,4,'open'),(2,8,'pending'),(3,11,'unknown');
INSERT INTO fixture_multi_envelopes SELECT gen_random_uuid(),recipient,gen_random_uuid(),epoch,v.state FROM fixture_multi_generations CROSS JOIN (VALUES('queued'),('sent'),('invalidated')) v(state);
INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES('11111111-1111-4111-8111-111111111111','text','private','Synthetic encrypted quiet recovery',1);
INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES('11111111-1111-4111-8111-111111111111',1,'creator');
INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES('22222222-2222-4222-8222-222222222222','11111111-1111-4111-8111-111111111111',1,1,'33333333-3333-4333-8333-333333333333',1,'{"type":"doc","content":[{"type":"paragraph"}]}','',decode(repeat('00',32),'hex'));
SQL
python3 - "$work/attachment.png" <<'PY' | ms "$messenger_source"
import sys
data=open(sys.argv[1],'rb').read()
print("INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data,presentation) VALUES('44444444-4444-4444-8444-444444444444','11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222',1,'synthetic.png','image/png',%d,decode('%s','hex'),'image');"%(len(data),data.hex()))
PY
[[ "$(mq "$messenger_source" "SELECT encode(sha256(data),'hex') FROM messenger_message_attachments")" == "$attachment_sha" ]]
[[ "$(mq "$messenger_source" 'SELECT server_scope::text FROM messenger_platform_config')" == "$PHARA_PLATFORM_SCOPE" ]]
# Snapshot hashes (never print rows, attachments, session material or schedule).
wfp(){ wq "$1" "SELECT encode(sha256(convert_to(jsonb_build_object('accounts',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_accounts x),'profiles',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_account_profiles x),'services',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_service_accounts x),'grants',(SELECT jsonb_agg(to_jsonb(x) ORDER BY space_id,account_id) FROM phara_service_space_grants x),'sessions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY encode(token_hash,'hex')) FROM phara_web_sessions x),'cli',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_cli_connections x),'audit',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_audit_events x),'revisions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY aggregate_id) FROM phara_platform_aggregate_versions x),'sequences',(SELECT jsonb_agg(to_jsonb(x) ORDER BY sequencename) FROM pg_sequences x WHERE schemaname='public'))::text,'UTF8')),'hex')"; }
qfp(){ wq "$1" "SELECT encode(sha256(convert_to(jsonb_build_object('policy',(SELECT to_jsonb(x) FROM phara_draft_notification_quiet_policy x WHERE singleton),'own',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_draft_notification_quiet_preferences x),'permits',(SELECT jsonb_agg(to_jsonb(x) ORDER BY dispatch_id) FROM phara_draft_quiet_dispatch_reservations x),'actions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY encode(challenge_hash,'hex')) FROM phara_draft_quiet_step_up_actions x))::text,'UTF8')),'hex')"; }
mfp(){ mq "$1" "SELECT encode(sha256(convert_to(jsonb_build_object('generations',(SELECT jsonb_agg(to_jsonb(x) ORDER BY recipient) FROM fixture_multi_generations x),'envelopes',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM fixture_multi_envelopes x),'channels',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM messenger_channels x),'members',(SELECT jsonb_agg(to_jsonb(x) ORDER BY channel_id,account_id) FROM messenger_channel_members x),'messages',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM messenger_messages x),'attachments',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM messenger_message_attachments x))::text,'UTF8')),'hex')"; }
durable(){ wq "$1" "SELECT encode(sha256(convert_to(jsonb_build_object('policy',(SELECT to_jsonb(x) FROM phara_draft_notification_quiet_policy x WHERE singleton),'own',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_draft_notification_quiet_preferences x),'consumed',(SELECT jsonb_agg(to_jsonb(x) ORDER BY dispatch_id) FROM phara_draft_quiet_dispatch_reservations x WHERE state='consumed'),'action',(SELECT jsonb_agg(to_jsonb(x) ORDER BY encode(challenge_hash,'hex')) FROM phara_draft_quiet_step_up_actions x WHERE state='consumed'))::text,'UTF8')),'hex')"; }
owner_hash=$(wfp "$owner_source");quiet_hash=$(qfp "$owner_source");messenger_hash=$(mfp "$messenger_source");durable_hash=$(durable "$owner_source")
for h in "$owner_hash" "$quiet_hash" "$messenger_hash" "$durable_hash"; do [[ "$h" =~ ^[0-9a-f]{64}$ ]]; done
# No new quiet functions exist in reviewed DDL. Exact M066 source has no
# PUBLIC EXECUTE; unknown function privileges cannot be silently repaired.
public_exec(){ wq "$1" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=0 AND a.privilege_type='EXECUTE'"; }
quiet_functions(){ wq "$1" "SELECT count(*) FROM pg_proc WHERE proname LIKE 'phara_draft_quiet%' OR proname LIKE 'phara_draft_notification_quiet%'"; }
[[ "$(public_exec "$owner_source")" == 0 && "$(quiet_functions "$owner_source")" == 0 ]]
echo 'PASS exact schema67 workspace and schema9 Messenger seeded, unregistered quiet/receiver tables, independent scopes matched, attachment hash and durable fingerprints.'
phase=encrypted-capture
# Actual age identities and independent HMAC keys generated within isolated
# runner; identity goes through stdin only, never logs or artifacts.
docker run --rm --pull never --network none --entrypoint age-keygen "$backup_image" > "$work/identity" 2>/dev/null
docker run --rm --pull never --network none -i --entrypoint age-keygen "$backup_image" -y < "$work/identity" > "$work/recipients" 2>/dev/null
docker run --rm --pull never --network none --entrypoint age-keygen "$backup_image" > "$work/wrong-identity" 2>/dev/null
chmod 644 "$work/recipients"
mkdir -m 700 "$work/owner-cipher" "$work/messenger-cipher" "$work/restore-data";touch "$work/restore-data/.phara-volume"
sudo -n chown -R 10001:10001 "$work/owner-cipher" "$work/messenger-cipher" "$work/restore-data"
docker volume create --driver local --label "$label" --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$scratch" >/dev/null
backup=(docker run --rm --pull never -i --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001
  --mount "type=volume,source=$scratch,target=/run/phara-messenger-scratch,volume-nocopy"
  --mount "type=bind,source=$repo/deploy/messenger-backup.py,target=/opt/phara/messenger-backup.py,readonly"
  --mount "type=bind,source=$work/recipients,target=/run/phara-backup/recipients.txt,readonly"
  -e PGPORT -e PGPASSWORD -e PGSSLMODE -e HOME=/run/phara-messenger-scratch -e TMPDIR=/run/phara-messenger-scratch --entrypoint python3)
workspace_capture=("${backup[@]}" --network "$owner_src_net" -e PGHOST=postgres -e PGDATABASE=phara -e PGUSER=phara -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY -e PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-backup
 --mount "type=bind,source=$work/workspace-reviewed.py,target=/opt/phara/workspace-local-backup.py,readonly"
 --mount "type=bind,source=$work/source-data,target=/var/lib/phara,readonly"
 --mount "type=bind,source=$work/owner-cipher,target=/run/phara-workspace-backups" "$backup_image" -I /opt/phara/workspace-local-backup.py)
owner_point=$("${workspace_capture[@]}" create)
[[ "$owner_point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ && "$("${workspace_capture[@]}" status)" == "$owner_point" ]]
messenger_capture=("${backup[@]}" --network "$messenger_src_net" -e PGHOST=messenger-postgres -e PGDATABASE=messenger -e PGUSER=phara_messenger -e PHARA_PLATFORM_SCOPE -e PHARA_MESSENGER_BACKUP_AUTH_KEY -e PHARA_MESSENGER_BACKUP_BACKEND=local
 --mount "type=bind,source=$work/messenger-cipher,target=/run/phara-messenger-backups" "$backup_image" -I /opt/phara/messenger-backup.py)
messenger_point=$("${messenger_capture[@]}" create)
[[ "$messenger_point" =~ ^[0-9]{8}T[0-9]{6}Z-[a-f0-9]{12}$ ]]
[[ "$("${messenger_capture[@]}" status)" == "$messenger_point "* ]]
[[ "$(wfp "$owner_source")" == "$owner_hash" && "$(qfp "$owner_source")" == "$quiet_hash" && "$(mfp "$messenger_source")" == "$messenger_hash" ]]
# Separate services have separate authenticated markers. The fixture captures
# them under no-write/no-traffic barrier, not a distributed snapshot claim.
sudo -n python3 - "$work/owner-cipher/$owner_point.ready.json" "$work/messenger-cipher/$messenger_point.ready.json" "$PHARA_PLATFORM_SCOPE" <<'PY'
import json,sys
w,m=(json.load(open(p)) for p in sys.argv[1:3])
assert w['schema']==67 and m['schema']==9 and w['service']=='workspace-local' and m['serverScope']==sys.argv[3]
assert all(len(x['authTag'])==64 and len(x['sha256'])==64 for x in (w,m))
PY
# Directly execute the exact reviewed schema guard from exact #188 helper.
# No higher ledger is inserted, no bypass of restore policy.
"${backup[@]}" --network none -e PGHOST=restore-postgres -e PGDATABASE=phara -e PGUSER=phara -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY \
 --mount "type=bind,source=$work/workspace-reviewed.py,target=/opt/phara/workspace-local-backup.py,readonly" "$backup_image" -I -c '
import importlib.util
spec=importlib.util.spec_from_file_location("workspace","/opt/phara/workspace-local-backup.py")
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
assert m.MAX_REVIEWED_RESTORE_SCHEMA==67
m.require_reviewed_restore_schema(67)
for n in (68,900067):
    try:m.require_reviewed_restore_schema(n)
    except m.common.BackupError:pass
    else:raise RuntimeError("unsupported schema accepted")
'
echo 'PASS actual age encrypted workspace and Messenger points, independent authenticated ready markers and exact #188 schema guard rejects unsupported higher schemas.'
phase=encrypted-restore
start_db owner-target restore-postgres phara phara;owner_target="$db";owner_target_net="$net"
start_db messenger-target messenger-postgres messenger phara_messenger;messenger_target="$db";messenger_target_net="$net"
workspace_restore=("${backup[@]}" --network "$owner_target_net" -e PGHOST=restore-postgres -e PGDATABASE=phara -e PGUSER=phara -e PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY -e "PHARA_WORKSPACE_BACKUP_PROJECT=phara-workspace-restore-$nonce"
 --mount "type=bind,source=$work/workspace-reviewed.py,target=/opt/phara/workspace-local-backup.py,readonly"
 --mount "type=bind,source=$work/owner-cipher,target=/run/phara-workspace-backups,readonly"
 --mount "type=bind,source=$work/restore-data,target=/var/lib/phara" "$backup_image" -I /opt/phara/workspace-local-backup.py)
messenger_restore=("${backup[@]}" --network "$messenger_target_net" -e PGHOST=messenger-postgres -e PGDATABASE=messenger -e PGUSER=phara_messenger -e PHARA_PLATFORM_SCOPE -e PHARA_MESSENGER_BACKUP_AUTH_KEY -e PHARA_MESSENGER_BACKUP_BACKEND=local -e "PHARA_MESSENGER_RESTORE_PROJECT=phara-messenger-restore-$nonce"
 --mount "type=bind,source=$work/messenger-cipher,target=/run/phara-messenger-backups,readonly" "$backup_image" -I /opt/phara/messenger-backup.py)
# Negative real helper calls: wrong HMAC and wrong age identity, each must
# leave empty target and workspace attachment directory absent.
wrong_key=$(openssl rand -hex 32)
if PHARA_WORKSPACE_LOCAL_BACKUP_AUTH_KEY="$wrong_key" "${workspace_restore[@]}" restore "$owner_point" < "$work/identity" >/dev/null 2>&1;then exit 1;fi
if PHARA_MESSENGER_BACKUP_AUTH_KEY="$wrong_key" "${messenger_restore[@]}" restore "$messenger_point" < "$work/identity" >/dev/null 2>&1;then exit 1;fi
if "${workspace_restore[@]}" restore "$owner_point" < "$work/wrong-identity" >/dev/null 2>&1;then exit 1;fi
if "${messenger_restore[@]}" restore "$messenger_point" < "$work/wrong-identity" >/dev/null 2>&1;then exit 1;fi
[[ "$(wq "$owner_target" "SELECT to_regclass('phara_schema_migrations') IS NULL")" == t && "$(mq "$messenger_target" "SELECT to_regclass('messenger_schema_migrations') IS NULL")" == t ]]
sudo -n test ! -e "$work/restore-data/attachments"
echo 'PASS real HMAC and age wrong-key refusal, fresh restore targets unchanged.'
[[ "$("${workspace_restore[@]}" restore "$owner_point" < "$work/identity")" == "$owner_point" ]]
[[ "$("${messenger_restore[@]}" restore "$messenger_point" < "$work/identity")" == "$messenger_point" ]]
[[ "$(wq "$owner_target" 'SELECT max(version) FROM phara_schema_migrations')" == 67 && "$(mq "$messenger_target" 'SELECT max(version) FROM messenger_schema_migrations')" == 9 ]]
[[ "$(wq "$owner_target" 'SELECT server_scope::text FROM phara_platform_config')" == "$PHARA_PLATFORM_SCOPE" && "$(mq "$messenger_target" 'SELECT server_scope::text FROM messenger_platform_config')" == "$PHARA_PLATFORM_SCOPE" ]]
[[ "$(wfp "$owner_target")" == "$owner_hash" && "$(qfp "$owner_target")" == "$quiet_hash" && "$(mfp "$messenger_target")" == "$messenger_hash" ]]
[[ "$(sudo -n find "$work/restore-data/attachments" -maxdepth 1 -type f -printf '%f\n')" == "$attachment_id" ]]
[[ "$(sudo -n sha256sum "$work/restore-data/attachments/$attachment_id"|cut -d' ' -f1)" == "$attachment_sha" && "$(mq "$messenger_target" "SELECT encode(sha256(data),'hex') FROM messenger_message_attachments")" == "$attachment_sha" ]]
[[ "$(public_exec "$owner_target")" == 0 && "$(quiet_functions "$owner_target")" == 0 ]]
[[ "$(wq "$owner_target" "SELECT encode(sha256(convert_to(prosrc,'UTF8')),'hex') FROM pg_proc WHERE oid='public.phara_account_deactivation_revoke()'::regprocedure")" == a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd ]]
echo 'PASS actual encrypted owner and Messenger restore preserves account/policy/preferences/permits/actions/recipient generations/envelopes and both attachment bytes; exact #188 M066 ACL repair, no new quiet functions.'
phase=least-privilege
# Reapply real existing provision-platform.sh to isolated owner target. Verify
# private quiet data remains owner-only, no widened account locks or schedule.
provision "$owner_target"
[[ "$(wq "$owner_target" "SELECT has_column_privilege('phara_platform','phara_accounts','id','SELECT') AND NOT has_column_privilege('phara_platform','phara_accounts','password_hash','SELECT') AND NOT has_table_privilege('phara_platform','phara_accounts','UPDATE') AND NOT has_function_privilege('phara_platform','public.phara_account_deactivation_revoke()','EXECUTE')")" == t ]]
docker exec -e PGPASSWORD="$PHARA_PLATFORM_DB_PASSWORD" "$owner_target" psql -X -qAt -h 127.0.0.1 -U phara_platform -d phara -v ON_ERROR_STOP=1 -c 'SELECT id FROM phara_accounts LIMIT 1' >/dev/null
for table in phara_draft_notification_quiet_policy phara_draft_notification_quiet_preferences phara_draft_quiet_dispatch_reservations phara_draft_quiet_step_up_actions;do
 [[ "$(wq "$owner_target" "SELECT NOT has_table_privilege('phara_platform','$table','SELECT') AND NOT has_table_privilege('phara_platform','$table','UPDATE')")" == t ]]
 if denied=$(docker exec -e PGPASSWORD="$PHARA_PLATFORM_DB_PASSWORD" "$owner_target" psql -X -qAt -h 127.0.0.1 -U phara_platform -d phara -v ON_ERROR_STOP=1 -c "SELECT * FROM $table LIMIT 1" 2>&1);then exit 1;fi;grep -Fq 'permission denied' <<< "$denied"
done
# Independent Messenger owner has only local fence metadata, no owner quiet
# policy/schedule tables (separate DB).
[[ "$(mq "$messenger_target" "SELECT to_regclass('phara_draft_notification_quiet_policy') IS NULL AND to_regclass('phara_accounts') IS NULL")" == t ]]
[[ "$(wfp "$owner_target")" == "$owner_hash" && "$(qfp "$owner_target")" == "$quiet_hash" ]]
echo 'PASS restored restricted reader retains approved identity projection only; private quiet schedule/permits/actions denied, no new privileges or quiet function ACL drift.'
phase=recovery-fence
# Restored snapshots may resurrect human credentials or pending permissions.
# With both isolated services stopped (no traffic), invalidate every pending
# owner action/permit and all old receiver generations, even formerly open.
# Preserve terminal consumed/sent records and durable preference versions.
ws "$owner_target" <<'SQL'
UPDATE phara_draft_quiet_dispatch_reservations SET state='denied',terminal_at=clock_timestamp() WHERE state='reserved';
UPDATE phara_draft_quiet_step_up_actions SET state='invalidated' WHERE state='prepared';
DELETE FROM phara_web_sessions w WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=w.account_id);
DELETE FROM phara_cli_connections c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
DELETE FROM phara_login_challenges c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
DELETE FROM phara_account_recovery c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
DELETE FROM phara_cli_codes c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
SQL
ms "$messenger_target" <<'SQL'
UPDATE fixture_multi_generations SET epoch=epoch+1,phase='unknown';
UPDATE fixture_multi_envelopes SET state='invalidated' WHERE state='queued';
SQL
[[ "$(wq "$owner_target" "SELECT (SELECT count(*) FROM phara_draft_quiet_dispatch_reservations WHERE state='reserved')+(SELECT count(*) FROM phara_draft_quiet_step_up_actions WHERE state='prepared')+(SELECT count(*) FROM phara_web_sessions)")" == 0 ]]
[[ "$(wq "$owner_target" 'SELECT count(*) FROM phara_cli_connections c JOIN phara_service_accounts s ON s.account_id=c.account_id')" == 1 ]]
[[ "$(durable "$owner_target")" == "$durable_hash" ]]
[[ "$(mq "$messenger_target" "SELECT string_agg(recipient||':'||epoch||':'||phase,',' ORDER BY recipient) FROM fixture_multi_generations")" == '1:5:unknown,2:9:unknown,3:12:unknown' ]]
[[ "$(mq "$messenger_target" "SELECT count(*) FILTER(WHERE state='queued')||':'||count(*) FILTER(WHERE state='sent')||':'||count(*) FILTER(WHERE state='invalidated') FROM fixture_multi_envelopes")" == '0:3:6' ]]
[[ "$(mq "$messenger_target" "SELECT count(*) FROM fixture_multi_generations WHERE phase='open'")" == 0 ]]
[[ "$(wq "$owner_target" 'SELECT max(version) FROM phara_schema_migrations')" == 67 && "$(mq "$messenger_target" 'SELECT max(version) FROM messenger_schema_migrations')" == 9 ]]
[[ "$(wfp "$owner_source")" == "$owner_hash" && "$(qfp "$owner_source")" == "$quiet_hash" && "$(mfp "$messenger_source")" == "$messenger_hash" ]]
echo 'PASS recovery fence invalidates restored human credentials, reserved permits/prepared actions and all old receiver generations; durable quiet policies and terminal states retained, no admission or traffic reopened.'
echo 'PASS quiet-hours actual encrypted workspace and Messenger recovery compatibility (synthetic only, exact ledger 67/9, no production approval or migration).'
