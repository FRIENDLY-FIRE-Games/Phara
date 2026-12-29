#!/usr/bin/env bash
# Disposable hosted logical PG backup/restore and strict schema boundary ONLY.
# No live backup, release signing, migration number, service activation or data.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
prior=6aa440e46bff9f54580e9696dd1fdc205a8e7ebe4839491f5c07a30110d0ac82
prior_schema=67
# Arbitrary sentinel only in isolated fixture ledger; NOT proposed M068/M069.
sentinel=900067
[[ "$(git -C "$repo" show "$prior:cmd/phara/migrate.go" | grep -Fx 'const schemaVersion = 67')" == 'const schemaVersion = 67' ]]
scratch=$(mktemp -d "$RUNNER_TEMP/phara-quiet-migration-XXXXXXXX")
[[ "$scratch" == "$RUNNER_TEMP"/phara-quiet-migration-* && ! -L "$scratch" ]]
nonce=$(openssl rand -hex 6); label="phara.quiet-migration=$nonce"
[[ "$nonce" =~ ^[0-9a-f]{12}$ ]]
source=''; pre=''; post=''; reject_name="phara-quiet-prior-reject-$nonce"
cleanup(){
  rc=$?; trap - EXIT
  if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.quiet-migration"}}' "$reject_name" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -f "$reject_name" >/dev/null 2>&1 || rc=1; fi
  for id in "$source" "$pre" "$post"; do
    if [[ "$id" =~ ^[0-9a-f]{64}$ && "$(docker container inspect -f '{{index .Config.Labels "phara.quiet-migration"}}' "$id" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -f "$id" >/dev/null 2>&1 || rc=1; fi
  done
  # Only synthetic dumps and ephemeral keys in the exact runner scratch.
  if [[ "$scratch" == "$RUNNER_TEMP"/phara-quiet-migration-* && -d "$scratch" && ! -L "$scratch" ]]; then rm -rf -- "$scratch"; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT; trap 'exit 143' TERM
mkdir "$scratch/prior-src"
git -C "$repo" archive "$prior" | tar -xf - -C "$scratch/prior-src"
go_image='golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e'
pg_image='postgres:17.12@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57'
docker run --rm -v "$scratch:/fixture" -w /fixture/prior-src "$go_image" sh -ec 'go build -trimpath -o /fixture/phara-prior ./cmd/phara'
# Synthetic password material only; never printed or sent to real services.
pw=$(openssl rand -hex 32); platform_pw=$(openssl rand -hex 32)
export PHARA_AUTH_KEY="$(openssl rand -base64 32)" PHARA_BASE_URL='http://127.0.0.1:8080' PHARA_ADDR='127.0.0.1:0'
start_db(){
  local id
  id=$(docker run -d --rm --label "$label" --memory 384m --tmpfs /var/lib/postgresql/data:rw,nosuid,nodev,size=256m \
    -e POSTGRES_DB=phara -e POSTGRES_USER=phara -e POSTGRES_PASSWORD="$pw" -p 127.0.0.1::5432 "$pg_image")
  [[ "$id" =~ ^[0-9a-f]{64}$ ]]
  printf '%s' "$id"
}
ready(){ local id="$1";for i in {1..30}; do if docker exec "$id" pg_isready -h 127.0.0.1 -U phara -d phara >/dev/null 2>&1; then return; fi;sleep 1;done;return 1; }
port(){ local binding;binding=$(docker inspect --format '{{with index .NetworkSettings.Ports "5432/tcp"}}{{(index . 0).HostIp}}:{{(index . 0).HostPort}}{{end}}' "$1");[[ "$binding" =~ ^127\.0\.0\.1:([1-9][0-9]{3,4})$ ]];(( BASH_REMATCH[1]>=1024 && BASH_REMATCH[1]<=65535 ));printf '%s' "${BASH_REMATCH[1]}"; }
query(){ docker exec "$1" psql -X -qAt -v ON_ERROR_STOP=1 -U phara -d phara -c "$2"; }
sql(){ docker exec -i "$1" psql -X -q -1 -v ON_ERROR_STOP=1 -U phara -d phara -f -; }
prior_cmd(){ local id="$1";shift;local dbport;dbport=$(port "$id");DATABASE_URL="postgres://phara:$pw@127.0.0.1:$dbport/phara?sslmode=disable" docker run --rm --network host -v "$scratch:/fixture:ro" --entrypoint /fixture/phara-prior -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_BASE_URL -e PHARA_ADDR "$go_image" "$@"; }
provision(){ docker exec -i -e PGHOST=127.0.0.1 -e PGDATABASE=phara -e PGUSER=phara -e PGPASSWORD="$pw" -e PHARA_PLATFORM_DB_PASSWORD="$platform_pw" "$1" sh -s < "$repo/deploy/provision-platform.sh" >/dev/null; }
source=$(start_db); ready "$source"; prior_cmd "$source" migrate
[[ "$(query "$source" 'SELECT max(version) FROM phara_schema_migrations')" == "$prior_schema" ]]
# Representative existing identity, sessions, profile details, space/service
# grant, CLI and audit rows. Entire fixture synthetic; no production contents.
sql "$source" <<'SQL'
INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin,password_hash) VALUES('quiet-migration-admin@example.test',now(),decode('0102','hex'),true,decode(repeat('ab',48),'hex'));
INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('quiet-migration-human@example.test',now(),''),('quiet-migration-service@service.phara.invalid',now(),'');
INSERT INTO phara_service_accounts(account_id,name) SELECT id,'synthetic-quiet-service' FROM phara_accounts WHERE email='quiet-migration-service@service.phara.invalid';
INSERT INTO phara_spaces(name,owner_id) SELECT 'synthetic quiet migration',id FROM phara_accounts WHERE is_first_admin;
INSERT INTO phara_service_space_grants(space_id,account_id,role) SELECT s.id,a.account_id,'reader' FROM phara_spaces s CROSS JOIN phara_service_accounts a;
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) SELECT decode(repeat('10',32),'hex'),id,now()+interval '1 hour',true FROM phara_accounts WHERE is_first_admin;
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) SELECT decode(repeat('11',32),'hex'),id,now()+interval '1 hour' FROM phara_accounts WHERE email='quiet-migration-human@example.test';
INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) SELECT id,decode(repeat('12',32),'hex'),now()+interval '1 hour' FROM phara_accounts WHERE email='quiet-migration-human@example.test';
INSERT INTO phara_cli_connections(account_id,token_hash) SELECT account_id,decode(repeat('13',32),'hex') FROM phara_service_accounts;
INSERT INTO phara_account_profile_details(account_id,version,title,team,bio,timezone,status,availability,work_email,work_phone,work_messenger) SELECT id,2,'synthetic title','synthetic team','','UTC','','available','','','' FROM phara_accounts WHERE is_first_admin;
INSERT INTO phara_audit_events(occurred_at,actor_id,action,origin,outcome) SELECT now(),id,'synthetic.migration','web','success' FROM phara_accounts WHERE is_first_admin;
SQL
provision "$source"
echo 'PASS exact prior schema67 migrated and representative synthetic identity/ACL seed created.'
base_fp(){ query "$1" "SELECT encode(sha256(convert_to(jsonb_build_object('accounts',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_accounts x),'profiles',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_account_profiles x),'details',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_account_profile_details x),'spaces',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_spaces x),'services',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_service_accounts x),'grants',(SELECT jsonb_agg(to_jsonb(x) ORDER BY space_id,account_id) FROM phara_service_space_grants x),'sessions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY encode(token_hash,'hex')) FROM phara_web_sessions x),'cli',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_cli_connections x),'audit',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM phara_audit_events x),'scope',(SELECT to_jsonb(x) FROM phara_platform_config x WHERE singleton),'revisions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY aggregate_id) FROM phara_platform_aggregate_versions x),'sequences',(SELECT jsonb_agg(to_jsonb(x) ORDER BY sequencename) FROM pg_sequences x WHERE schemaname='public'))::text,'UTF8')),'hex')"; }
quiet_fp(){ query "$1" "SELECT encode(sha256(convert_to(jsonb_build_object('policy',(SELECT to_jsonb(x) FROM phara_draft_notification_quiet_policy x WHERE singleton),'own',(SELECT jsonb_agg(to_jsonb(x) ORDER BY account_id) FROM phara_draft_notification_quiet_preferences x),'permits',(SELECT jsonb_agg(to_jsonb(x) ORDER BY dispatch_id) FROM phara_draft_quiet_dispatch_reservations x),'actions',(SELECT jsonb_agg(to_jsonb(x) ORDER BY encode(challenge_hash,'hex')) FROM phara_draft_quiet_step_up_actions x))::text,'UTF8')),'hex')"; }
base=$(base_fp "$source");[[ "$base" =~ ^[0-9a-f]{64}$ ]]
m066_hash(){ query "$1" "SELECT encode(sha256(convert_to(p.prosrc,'UTF8')),'hex') FROM pg_proc p WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND p.proowner=(SELECT oid FROM pg_roles WHERE rolname='phara') AND p.pronargs=0 AND p.prorettype='trigger'::regtype AND NOT p.prosecdef"; }
public_exec(){ query "$1" "SELECT count(*) FROM pg_proc p CROSS JOIN LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE p.oid='public.phara_account_deactivation_revoke()'::regprocedure AND a.grantee=0 AND a.privilege_type='EXECUTE'"; }
trigger_fp(){ query "$1" "SELECT encode(sha256(convert_to(pg_get_triggerdef(t.oid),'UTF8')),'hex') FROM pg_trigger t WHERE t.tgname='phara_account_deactivation_revoke' AND t.tgfoid='public.phara_account_deactivation_revoke()'::regprocedure AND t.tgrelid='public.phara_accounts'::regclass AND NOT t.tgisinternal AND t.tgenabled='O'"; }
body=$(m066_hash "$source"); trigger=$(trigger_fp "$source")
[[ "$body" == a8746f1caa9dd6212fe24aace2c1669b41aebdd650f1795c181c501028b5fcdd && "$trigger" =~ ^[0-9a-f]{64}$ && "$(public_exec "$source")" == 0 ]]
dump(){ docker exec "$1" pg_dump -U phara -d phara -Fc > "$2"; test -s "$2"; }
restore(){ docker exec -i "$1" pg_restore -U phara -d phara --single-transaction --exit-on-error --no-owner --no-privileges < "$2"; }
dump "$source" "$scratch/pre.dump"
echo 'PASS pre-draft logical recovery record created on disposable source.'
# All unregistered draft DDL in one isolated transaction and arbitrary ledger
# sentinel. This is NOT a numbered migration and never touches an app DB.
{
 cat "$repo/docs/drafts-notification-quiet-hours.sql" "$repo/docs/drafts-notification-quiet-hours-reservation.sql" "$repo/docs/drafts-notification-quiet-hours-step-up.sql"
 printf '\nINSERT INTO phara_schema_migrations(version) VALUES(%s);\n' "$sentinel"
} | sql "$source"
[[ "$(base_fp "$source")" == "$base" && "$(query "$source" 'SELECT max(version) FROM phara_schema_migrations')" == "$sentinel" ]]
[[ "$(query "$source" "SELECT version||':'||mandatory||':'||enabled||':'||zone FROM phara_draft_notification_quiet_policy WHERE singleton")" == '1:false:false:UTC' ]]
[[ "$(query "$source" 'SELECT (SELECT count(*) FROM phara_draft_notification_quiet_preferences)+(SELECT count(*) FROM phara_draft_quiet_dispatch_reservations)+(SELECT count(*) FROM phara_draft_quiet_step_up_actions)')" == 0 ]]
# Real old binary strict refusal before serving, on fixture ahead ledger only.
dbport=$(port "$source")
set +e
rejected=$(DATABASE_URL="postgres://phara:$pw@127.0.0.1:$dbport/phara?sslmode=disable" timeout 20s docker run --rm --name "$reject_name" --label "$label" --network host -v "$scratch:/fixture:ro" --entrypoint /fixture/phara-prior -e DATABASE_URL -e PHARA_AUTH_KEY -e PHARA_BASE_URL -e PHARA_ADDR "$go_image" serve 2>&1)
rc=$?
set -e
[[ "$rc" == 1 ]];grep -Fq "schema version is $sentinel, expected $prior_schema" <<< "$rejected"
echo 'PASS prior exact schema67 binary refuses synthetic ahead ledger before serving; additive quiet tables default disabled and baseline data unchanged.'
# Simulated future persisted state, not activation. Keep durable preferences
# and terminal deny/consume records, also one pending permit/action to prove
# the restore cannot authorize replay from a pre-crash snapshot.
sql "$source" <<'SQL'
UPDATE phara_draft_notification_quiet_policy SET version=4,mandatory=false,enabled=true,zone='UTC',start_minute=60,end_minute=120 WHERE singleton;
INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) SELECT id,3,true,true,'Asia/Vladivostok',1320,420 FROM phara_accounts WHERE is_first_admin;
INSERT INTO phara_draft_quiet_dispatch_reservations(dispatch_id,server_scope,recipient_id,session_id,session_epoch,authority_revision,own_version,policy_version,created_at,expires_at,state,terminal_at)
SELECT gen_random_uuid(),p.server_scope,w.account_id,w.platform_session_id,w.platform_session_epoch,COALESCE(av.version,0),3,4,now(),now()+interval '1 second',v.state,CASE WHEN v.state='reserved' THEN NULL ELSE now() END FROM phara_platform_config p CROSS JOIN phara_web_sessions w CROSS JOIN (VALUES('reserved'),('consumed'),('denied')) v(state) LEFT JOIN phara_platform_aggregate_versions av ON av.aggregate_id='account:'||w.account_id::text WHERE p.singleton AND w.mfa_verified;
INSERT INTO phara_draft_quiet_step_up_actions(challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state)
SELECT decode(repeat(v.hash,32),'hex'),p.server_scope,w.account_id,w.token_hash,w.platform_session_epoch,COALESCE(av.version,0),'phara.settings.quiet-hours.mandatory.v1',decode(repeat('55',32),'hex'),now(),now()+interval '2 minutes',v.state FROM phara_platform_config p CROSS JOIN phara_web_sessions w CROSS JOIN (VALUES('61','prepared'),('62','consumed'),('63','invalidated')) v(hash,state) LEFT JOIN phara_platform_aggregate_versions av ON av.aggregate_id='account:'||w.account_id::text WHERE p.singleton AND w.mfa_verified;
SQL
quiet=$(quiet_fp "$source");[[ "$quiet" =~ ^[0-9a-f]{64}$ ]];dump "$source" "$scratch/post.dump"
echo 'PASS post-draft logical recovery record created with synthetic durable and pending rows.'
# Synthetic signed receipt binds exact source revision, DDL and dump hashes,
# and actual prior binary hash. No release key, no production approval claim.
{
 printf 'kind=synthetic-quiet-logical-recovery\nprior=%s\ncandidate=%s\nfixture-sentinel=%s\n' "$prior" "$(git -C "$repo" rev-parse HEAD)" "$sentinel"
 for f in "$scratch/phara-prior" "$scratch/pre.dump" "$scratch/post.dump" "$repo/docs/drafts-notification-quiet-hours.sql" "$repo/docs/drafts-notification-quiet-hours-reservation.sql" "$repo/docs/drafts-notification-quiet-hours-step-up.sql"; do sha256sum "$f"; done
} > "$scratch/receipt"
openssl genpkey -algorithm ED25519 -out "$scratch/fixture-sign.key" >/dev/null 2>&1
openssl pkey -in "$scratch/fixture-sign.key" -pubout -out "$scratch/fixture-sign.pub" >/dev/null 2>&1
openssl pkeyutl -sign -inkey "$scratch/fixture-sign.key" -rawin -in "$scratch/receipt" -out "$scratch/receipt.sig"
openssl pkeyutl -verify -pubin -inkey "$scratch/fixture-sign.pub" -rawin -in "$scratch/receipt" -sigfile "$scratch/receipt.sig" >/dev/null
{ cat "$scratch/receipt"; printf 'tampered\n'; } > "$scratch/tampered"
if openssl pkeyutl -verify -pubin -inkey "$scratch/fixture-sign.pub" -rawin -in "$scratch/tampered" -sigfile "$scratch/receipt.sig" >/dev/null 2>&1; then exit 1; fi
echo 'PASS synthetic signed recovery receipt binds exact prior binary, draft SQL and dump hashes; tampered receipt rejected (not production signing).'
tail -n +5 "$scratch/receipt" | sha256sum -c --status
pre=$(start_db); ready "$pre"; post=$(start_db); ready "$post"
restore "$pre" "$scratch/pre.dump"; restore "$post" "$scratch/post.dump"
[[ "$(query "$pre" 'SELECT max(version) FROM phara_schema_migrations')" == "$prior_schema" && "$(query "$pre" "SELECT to_regclass('phara_draft_notification_quiet_policy') IS NULL")" == t ]]
[[ "$(query "$post" 'SELECT max(version) FROM phara_schema_migrations')" == "$sentinel" && "$(quiet_fp "$post")" == "$quiet" ]]
[[ "$(base_fp "$pre")" == "$base" && "$(base_fp "$post")" == "$base" ]]
# Existing no-owner/no-privileges restore loses protected M066 default ACL.
# Exact disposable reapply only after body/owner/trigger/schema proof. The
# separate M066 utility repair must be reviewed before production restore.
reapply(){ local id="$1" expected="$2"
 [[ "$(query "$id" 'SELECT max(version) FROM phara_schema_migrations')" == "$expected" && "$(m066_hash "$id")" == "$body" && "$(trigger_fp "$id")" == "$trigger" && "$(public_exec "$id")" == 1 ]]
 sql "$id" <<'SQL'
SET LOCAL search_path=pg_catalog;
REVOKE EXECUTE ON FUNCTION public.phara_account_deactivation_revoke() FROM PUBLIC;
SQL
 [[ "$(public_exec "$id")" == 0 ]];provision "$id"
 [[ "$(query "$id" "SELECT has_column_privilege('phara_platform','phara_accounts','id','SELECT') AND NOT has_column_privilege('phara_platform','phara_accounts','password_hash','SELECT') AND NOT has_table_privilege('phara_platform','phara_accounts','UPDATE') AND NOT has_table_privilege('phara_platform','phara_tasks','SELECT')")" == t ]]
 docker exec -e PGPASSWORD="$platform_pw" "$id" psql -X -qAt -h 127.0.0.1 -U phara_platform -d phara -v ON_ERROR_STOP=1 -c 'SELECT id FROM phara_accounts LIMIT 1' >/dev/null
 if denied=$(docker exec -e PGPASSWORD="$platform_pw" "$id" psql -X -qAt -h 127.0.0.1 -U phara_platform -d phara -v ON_ERROR_STOP=1 -c 'SELECT password_hash FROM phara_accounts LIMIT 1' 2>&1);then exit 1;fi;grep -Fq 'permission denied' <<< "$denied"
 if denied=$(docker exec -e PGPASSWORD="$platform_pw" "$id" psql -X -qAt -h 127.0.0.1 -U phara_platform -d phara -v ON_ERROR_STOP=1 -c 'UPDATE phara_accounts SET is_first_admin=false WHERE false' 2>&1);then exit 1;fi;grep -Fq 'permission denied' <<< "$denied"
}
reapply "$pre" "$prior_schema";reapply "$post" "$sentinel"
for table in phara_draft_notification_quiet_policy phara_draft_notification_quiet_preferences phara_draft_quiet_dispatch_reservations phara_draft_quiet_step_up_actions; do
 [[ "$(query "$post" "SELECT NOT has_table_privilege('phara_platform','$table','SELECT') AND NOT has_table_privilege('phara_platform','$table','UPDATE')")" == t ]]
 if denied=$(docker exec -e PGPASSWORD="$platform_pw" "$post" psql -X -qAt -h 127.0.0.1 -U phara_platform -d phara -v ON_ERROR_STOP=1 -c "SELECT * FROM $table LIMIT 1" 2>&1);then exit 1;fi;grep -Fq 'permission denied' <<< "$denied"
done
[[ "$(base_fp "$pre")" == "$base" && "$(base_fp "$post")" == "$base" && "$(quiet_fp "$post")" == "$quiet" ]]
prior_cmd "$pre" migrate;[[ "$(base_fp "$pre")" == "$base" ]]
echo 'PASS exact pre- and post-draft logical restore preserves identity/policy/preferences/permit/action state; M066 ACL drift identified and exact reapply plus actual restricted PlatformReader provision verified, no private table access. Prior binary accepts restored schema67 migration check.'
# Actual restored M066 trigger behavior on the untouched prior-schema target.
sql "$pre" <<'SQL'
UPDATE phara_accounts SET activated_at=NULL WHERE email='quiet-migration-human@example.test';
SQL
[[ "$(query "$pre" "SELECT (SELECT count(*) FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id WHERE a.email='quiet-migration-human@example.test')+(SELECT count(*) FROM phara_cli_connections c JOIN phara_accounts a ON a.id=c.account_id WHERE a.email='quiet-migration-human@example.test')")" == 0 ]]
[[ "$(query "$pre" 'SELECT count(*) FROM phara_cli_connections c JOIN phara_service_accounts s ON s.account_id=c.account_id')" == 1 ]]
echo 'PASS actual restored M066 trigger revokes deactivated human web/CLI credentials while preserving service connection.'
# Security recovery fence demonstration ONLY: snapshots may resurrect old
# sessions/pending proofs. Burn pending states and invalidate all restored
# human credentials BEFORE any authorized traffic; preserve service identity
# and durable policy/choice/version, terminal state and audit. Reconcile
# out-of-snapshot role/password/deactivation separately before a real reopen.
sql "$post" <<'SQL'
UPDATE phara_draft_quiet_dispatch_reservations SET state='denied',terminal_at=clock_timestamp() WHERE state='reserved';
UPDATE phara_draft_quiet_step_up_actions SET state='invalidated' WHERE state='prepared';
DELETE FROM phara_web_sessions w WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=w.account_id);
DELETE FROM phara_cli_connections c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
DELETE FROM phara_login_challenges c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
DELETE FROM phara_account_recovery c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
DELETE FROM phara_cli_codes c WHERE NOT EXISTS(SELECT 1 FROM phara_service_accounts s WHERE s.account_id=c.account_id);
SQL
[[ "$(query "$post" "SELECT (SELECT count(*) FROM phara_draft_quiet_dispatch_reservations WHERE state='reserved')+(SELECT count(*) FROM phara_draft_quiet_step_up_actions WHERE state='prepared')+(SELECT count(*) FROM phara_web_sessions)")" == 0 ]]
[[ "$(query "$post" 'SELECT count(*) FROM phara_cli_connections c JOIN phara_service_accounts s ON s.account_id=c.account_id')" == 1 ]]
[[ "$(query "$post" 'SELECT version FROM phara_draft_notification_quiet_policy WHERE singleton')" == 4 && "$(query "$post" 'SELECT version FROM phara_draft_notification_quiet_preferences')" == 3 ]]
[[ "$(query "$post" "SELECT count(*) FROM phara_draft_quiet_dispatch_reservations WHERE state='consumed'")" == 1 && "$(query "$post" "SELECT count(*) FROM phara_draft_quiet_step_up_actions WHERE state='consumed'")" == 1 ]]
echo 'PASS isolated recovery fence burns prepared actions and reserved permits, revokes restored human credentials, preserves service connection and durable policy/version/terminal state; no traffic reopened.'
echo 'PASS quiet-owner logical migration boundary (synthetic only; not encrypted workspace recovery or production approval).'
