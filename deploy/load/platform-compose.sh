#!/usr/bin/env bash
# Synthetic CI only. No live server credentials, DNS, production volumes or ports.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${PHARA_PLATFORM_COMPOSE_FIXTURE:-}" == 1 ]]
# The exact production project/volume names are used only on an isolated
# disposable hosted runner, after collision checks and without live data.
[[ "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
project=phara
[[ -z "$(docker container ls --all --filter label=com.docker.compose.project=phara --format '{{.ID}}')" && -z "$(docker volume ls -q --filter label=com.docker.compose.project=phara)" && -z "$(docker network ls -q --filter label=com.docker.compose.project=phara)" ]]
for name in postgres-data app-data caddy-data caddy-config messenger-postgres-data messenger-attachment-space-probe; do if docker volume inspect "phara_$name" >/dev/null 2>&1; then exit 2;fi;done
for name in default messenger-control messenger-data; do if docker network inspect "phara_$name" >/dev/null 2>&1; then exit 2;fi;done
revision=$(git rev-parse HEAD)
[[ "$revision" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]
fixture_image="phara:$revision"
fixture_image_id=$(docker image inspect --format '{{.Id}}' phara:ci)
[[ "$fixture_image_id" =~ ^sha256:[0-9a-f]{64}$ && "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$fixture_image_id")" == "$revision" ]]
if docker image inspect "$fixture_image" >/dev/null 2>&1; then exit 2;fi
work="$(mktemp -d)"
chmod 700 "$work"
source deploy/load/workspace-owner-fixture.sh
workspace_owner_fixture_config
base=(docker compose --project-name "$project" -f compose.yaml -f "$work/workspace-owner.fixture.yaml")
overlay=(docker compose --project-name "$project" -f compose.yaml -f compose.messenger.yaml -f "$work/workspace-owner.fixture.yaml")
cleanup(){
  code=$?
  if [[ "$code" != 0 ]]; then
    "${overlay[@]}" logs --tail 40 platform messenger >&2 || true
  fi
  "${overlay[@]}" down -v --remove-orphans >/dev/null 2>&1 || "${base[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  if [[ "$(docker image inspect --format '{{.Id}}' "$fixture_image" 2>/dev/null || true)" == "$fixture_image_id" ]]; then docker image rm "$fixture_image" >/dev/null || code=1; fi
  if declare -F presence_fixture_cleanup >/dev/null; then presence_fixture_cleanup || code=1; fi
  rm -f -- "$work/ed25519.pem" "$work/workspace-owner.fixture.yaml"
  rmdir -- "$work" || true
  exit "$code"
}
trap cleanup EXIT
unset PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_ID PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_UNTIL
unset PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_ID PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_UNTIL
docker image tag "$fixture_image_id" "$fixture_image"
export PHARA_IMAGE="$fixture_image" PHARA_SITE=http://127.0.0.1 PHARA_BASE_URL=http://127.0.0.1:19081
export PHARA_HTTP_PORT=19081 PHARA_HTTPS_PORT=19443 PHARA_BIND=127.0.0.1 PHARA_TASKS_ENABLED=1
export PHARA_MESSENGER_DISCUSSIONS_ENABLED=false
export POSTGRES_PASSWORD="$(openssl rand -hex 32)" PHARA_AUTH_KEY="$(openssl rand -base64 32)"
export PHARA_PLATFORM_DB_PASSWORD="$(openssl rand -hex 32)"
export PHARA_MESSENGER_BOOTSTRAP_PASSWORD="$(openssl rand -hex 32)" PHARA_MESSENGER_DB_PASSWORD="$(openssl rand -hex 32)"
export PHARA_GATEWAY_KEY="$(openssl rand -base64 32)" PHARA_PLATFORM_SERVICE_KEY="$(openssl rand -base64 32)"
export PHARA_IDENTITY_WEBHOOK_KEY="$(openssl rand -base64 32)" PHARA_IDENTITY_WEBHOOK_KEY_ID=fixture-hook-v1
openssl genpkey -algorithm ED25519 -out "$work/ed25519.pem" >/dev/null 2>&1
export PHARA_PLATFORM_SIGNING_KEY_ID=fixture-ticket-v1
export PHARA_PLATFORM_SIGNING_SEED="$(openssl pkey -in "$work/ed25519.pem" -outform DER | tail -c 32 | base64 | tr -d '\n')"
export PHARA_PLATFORM_PUBLIC_KEY="$(openssl pkey -in "$work/ed25519.pem" -pubout -outform DER | tail -c 32 | base64 | tr -d '\n')"
# Explicit disposable-only exact grouped approval; no live Compose change.
"${base[@]}" up -d --wait --wait-timeout 90 postgres
workspace_owner_fixture_bootstrap
"${base[@]}" run --rm --no-deps -e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 -e PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675 -e PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01 -e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02 -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df migrate
workspace_owner_fixture_provision_platform
"${base[@]}" up -d postgres migrate
# 'scope' runs using the fixture migrate service's login, not a production role.
# The exact already-completed idempotent migrate can exit before Compose
# enumerates running containers. Include stopped containers, then wait on
# the single actual owned service ID and require its recorded success.
migrate_container=$("${base[@]}" ps --all -q migrate)
[[ "$migrate_container" =~ ^[a-f0-9]{64}$ ]]
[[ "$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}' "$migrate_container")" == "$project:migrate" ]]
[[ "$(timeout --signal=TERM --kill-after=5s 45s docker wait "$migrate_container")" == 0 ]]
[[ "$(docker inspect -f '{{.State.Status}}:{{.State.ExitCode}}' "$migrate_container")" == exited:0 ]]
export PHARA_PLATFORM_SCOPE="$("${base[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-platform migrate scope | tail -1 | tr -d '\r')"
[[ "$PHARA_PLATFORM_SCOPE" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
"${overlay[@]}" config -q
# Explicit once-only migration in this newly provisioned disposable project.
"${overlay[@]}" up -d --wait --wait-timeout 90 messenger-postgres
"${overlay[@]}" run --rm --no-deps -e PHARA_MESSENGER_M010_APPROVAL=548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec -e PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882 -e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd messenger-migrate
"${overlay[@]}" up -d --wait --wait-timeout 90
timeout --signal=TERM --kill-after=5s 45s bash deploy/load/messenger-attachment-volume-preflight.sh
origin=http://127.0.0.1:19081
sql(){ "${overlay[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$1"; }
msql(){ "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_DB_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger -c "$1"; }
account="$(sql "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('platform-compose-fixture@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")"
token="$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')"
digest="$(printf %s "$token" | openssl dgst -sha256 -r | cut -d' ' -f1)"
sql "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$digest','hex'),$account,clock_timestamp()+interval '1 hour',false)" >/dev/null
cookie="phara_session=$token"
curl -fsS -b "$cookie" "$origin/api/messenger/session" | grep -q "\"accountId\":$account"
[[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'X-Phara-Capability: forged' "$origin/api/messenger/session")" == 401 ]]
[[ "$(curl -s -o /dev/null -w '%{http_code}' -b "$cookie" "$origin/internal/platform/ticket")" == 404 ]]
# The physical data networks are isolated, not merely separate table names.
workspace_id="$("${overlay[@]}" ps -q app)"
messenger_db_id="$("${overlay[@]}" ps -q messenger-postgres)"
messenger_id="$("${overlay[@]}" ps -q messenger)"
workspace_db_id="$("${overlay[@]}" ps -q postgres)"
networks(){ docker inspect -f '{{range $name,$value := .NetworkSettings.Networks}}{{$name}} {{end}}' "$1" | tr ' ' '\n' | sort -u; }
! comm -12 <(networks "$workspace_id") <(networks "$messenger_db_id") | grep -q '[a-z]'
! comm -12 <(networks "$messenger_id") <(networks "$workspace_db_id") | grep -q '[a-z]'
[[ "$(msql "SELECT NOT rolsuper FROM pg_roles WHERE rolname=current_user")" == t ]]
if "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_PLATFORM_DB_PASSWORD" postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_platform -d phara -c 'SELECT password_hash FROM phara_accounts' >/dev/null 2>&1; then
  echo "platform role read a forbidden credential column" >&2; exit 1
fi
"${overlay[@]}" stop app
curl -fsS -b "$cookie" "$origin/api/messenger/session" | grep -q "\"accountId\":$account"
curl -fsS -b "$cookie" "$origin/api/platform/services" | grep -q '"availability":"unavailable"'
"${overlay[@]}" start app
"${overlay[@]}" stop messenger
sql "UPDATE phara_account_profiles SET display_name='Compose fixture rename' WHERE account_id=$account" >/dev/null
[[ "$(sql "SELECT count(*)>0 FROM phara_platform_outbox WHERE delivered_at IS NULL")" == t ]]
curl -fsS -b "$cookie" "$origin/api/platform/services" | grep -q '"availability":"unavailable"'
"${overlay[@]}" start messenger
for i in $(seq 1 30); do
  if [[ "$(msql "SELECT count(*)>0 FROM messenger_webhook_inbox WHERE aggregate_id='account:$account'")" == t ]]; then break; fi
  sleep 1
done
[[ "$(msql "SELECT count(*)>0 FROM messenger_webhook_inbox WHERE aggregate_id='account:$account'")" == t ]]
# Real browser scenario on the already-running isolated gateway and service DBs.
# Synthetic human accounts only; never print session tokens or attach to a live site.
peer_account="$(sql "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('platform-compose-peer@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")"
third_account="$(sql "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('platform-compose-third@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")"
sql "UPDATE phara_account_profiles SET display_name=CASE account_id WHEN $account THEN 'Compose Owner' WHEN $peer_account THEN 'Compose Peer' ELSE 'Compose Third' END WHERE account_id IN ($account,$peer_account,$third_account)" >/dev/null
fixture_session(){
  local user="$1" value hash
  value="$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')"
  hash="$(printf %s "$value" | openssl dgst -sha256 -r | cut -d' ' -f1)"
  sql "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$hash','hex'),$user,clock_timestamp()+interval '1 hour',false)" >/dev/null
  printf %s "$value"
}
peer_token="$(fixture_session "$peer_account")"
third_token="$(fixture_session "$third_account")"
PHARA_MESSENGER_TEST_URL="$origin" PHARA_MESSENGER_OWNER_TOKEN="$token" PHARA_MESSENGER_PEER_TOKEN="$peer_token" PHARA_MESSENGER_THIRD_TOKEN="$third_token" node deploy/load/messenger-gateway.mjs
PHARA_MESSENGER_TEST_URL="$origin" PHARA_MESSENGER_OWNER_TOKEN="$token" PHARA_MESSENGER_PEER_TOKEN="$peer_token" node deploy/load/messenger-chat-gateway.mjs
PHARA_MESSENGER_TEST_URL="$origin" PHARA_MESSENGER_OWNER_TOKEN="$token" PHARA_MESSENGER_PEER_TOKEN="$peer_token" PHARA_MESSENGER_THIRD_TOKEN="$third_token" node deploy/load/messenger-receipts-gateway.mjs
PHARA_MESSENGER_TEST_URL="$origin" PHARA_MESSENGER_OWNER_TOKEN="$token" PHARA_MESSENGER_PEER_TOKEN="$peer_token" node deploy/load/messenger-actions-gateway.mjs
# Default route absent before explicit startup; no schema migration here.
[[ $(curl -s -o /dev/null -w '%{http_code}' -b "$cookie" -H "X-Phara-Account: $account" "$origin/api/messenger/v1/discussions?unread=0&offset=0") == 404 ]]
export PHARA_MESSENGER_DISCUSSIONS_ENABLED=true
"${overlay[@]}" up -d --force-recreate --no-deps --wait --wait-timeout 90 messenger
for i in $(seq 1 30); do if curl -fsS -b "$cookie" "$origin/api/messenger/session" | grep -q "discussions-review-v1"; then break; fi; sleep 1; done
curl -fsS -b "$cookie" "$origin/api/messenger/session" | grep -q "discussions-review-v1"
PHARA_MESSENGER_TEST_URL="$origin" PHARA_MESSENGER_OWNER_TOKEN="$token" PHARA_MESSENGER_PEER_TOKEN="$peer_token" PHARA_MESSENGER_THIRD_TOKEN="$third_token" node deploy/load/messenger-discussions-gateway.mjs
[[ "$(msql 'SELECT max(version) FROM messenger_schema_migrations')" == 13 ]]
export PHARA_MESSENGER_DISCUSSIONS_ENABLED=false
"${overlay[@]}" up -d --force-recreate --no-deps --wait --wait-timeout 90 messenger
for i in $(seq 1 30); do if curl -fsS -b "$cookie" "$origin/api/messenger/session" | grep -q "accountId"; then break; fi; sleep 1; done
[[ $(curl -s -o /dev/null -w '%{http_code}' -b "$cookie" -H "X-Phara-Account: $account" "$origin/api/messenger/v1/discussions?unread=0&offset=0") == 404 ]]
sql "DELETE FROM phara_web_sessions WHERE token_hash=decode('$digest','hex')" >/dev/null
[[ "$(curl -s -o /dev/null -w '%{http_code}' -b "$cookie" "$origin/api/messenger/session")" == 401 ]]
echo "PASS Compose isolated platform/messenger role/network/gateway, workspace outage, durable outbox and cookie revocation"

source deploy/load/presence-startup-fixture.sh
presence_fixture_check
