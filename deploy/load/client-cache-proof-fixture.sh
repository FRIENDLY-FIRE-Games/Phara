#!/usr/bin/env bash
# Disposable hosted-only fixture. PostgreSQL must see actual loopback itself,
# not a bridge/NAT destination. No public bind, live DB, real secrets or route.
set -euo pipefail
umask 077
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux && $(uname -s) == Linux ]] || { echo 'Hosted Linux fixture required' >&2; exit 1; }
[[ ${GITHUB_RUN_ID:-} =~ ^[0-9]+$ && ${GITHUB_RUN_ATTEMPT:-} =~ ^[0-9]+$ ]] || { echo 'Exact hosted run identity required' >&2; exit 1; }
[[ $# == 0 && ( -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix:///var/run/docker.sock ) && ( -z ${DOCKER_CONTEXT:-} || $DOCKER_CONTEXT == default ) ]] || { echo 'Local hosted Docker context required' >&2; exit 1; }
[[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]] || { echo 'Local Docker socket required' >&2; exit 1; }
[[ $(node -p 'process.versions.node.split(".")[0]') == 24 ]] || { echo 'Node 24 required' >&2; exit 1; }
export GOTOOLCHAIN=go1.27.5
[[ $(go env GOVERSION) == go1.27.5 ]] || { echo 'Exact Go toolchain required' >&2; exit 1; }
nonce=$(openssl rand -hex 12)
[[ $nonce =~ ^[0-9a-f]{24}$ ]] || exit 1
name="phara-cache-proof-$nonce"
work=$(mktemp -d /tmp/phara-cache-proof.XXXXXXXX)
[[ $work =~ ^/tmp/phara-cache-proof\.[A-Za-z0-9]{8}$ && ! -L $work ]] || exit 1
owned=''
owned_container(){
  [[ $owned =~ ^[0-9a-f]{64}$ ]] && [[ $(docker container inspect -f '{{index .Config.Labels "phara.cache-proof"}}:{{.Name}}:{{.HostConfig.NetworkMode}}' "$owned" 2>/dev/null || true) == "$nonce:/$name:host" ]]
}
cleanup(){
  rc=$?; trap - EXIT
  if [[ -z $owned && -f $work/cid && ! -L $work/cid ]]; then owned=$(<"$work/cid"); fi
  if [[ -n $owned ]]; then
    if owned_container; then
      docker rm -fv "$owned" >/dev/null || rc=1
      if ! listeners=$(ss -H -ltn 'sport = :55439') || [[ -n $listeners ]]; then echo 'Owned fixture loopback port not released' >&2; rc=1; fi
    else
      echo 'Owned fixture identity unavailable during cleanup; no unrelated removal' >&2; rc=1
    fi
  fi
  if [[ $work =~ ^/tmp/phara-cache-proof\.[A-Za-z0-9]{8}$ && -d $work && ! -L $work ]]; then rm -f -- "$work/cid"; rmdir -- "$work" || rc=1; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Host network on the disposable hosted VM removes Docker DNAT, but PostgreSQL
# listens ONLY on 127.0.0.1:55439 (no publish, no IPv6/wildcard). Fail if occupied.
listeners=$(ss -H -ltn 'sport = :55439')
[[ -z $listeners ]] || { echo 'Dedicated loopback port occupied' >&2; exit 1; }
if docker container inspect "$name" >/dev/null 2>&1; then echo 'Fixture container name occupied' >&2; exit 1; fi
docker run -d --name "$name" --cidfile "$work/cid" --label "phara.cache-proof=$nonce" --network host \
  --memory=768m --cpus=2 \
  -e POSTGRES_DB=phara_restoration_authority_fixture \
  -e POSTGRES_USER=phara_fixture -e POSTGRES_PASSWORD=fixture -e PGPORT=55439 \
  postgres:17.12 postgres -p 55439 -c listen_addresses=127.0.0.1 -c cluster_name="$name" -c shared_buffers=64MB -c max_connections=12 >/dev/null
owned=$(<"$work/cid")
owned_container || { echo 'Exact owned host-network fixture missing' >&2; exit 1; }
# Unique cluster marker is a non-secret synthetic admission ID, NOT trusted
# production scope. Prove exact DB/address/port/bind/marker before migration.
psql_fixture(){ docker exec -e PGPASSWORD=fixture "$owned" psql -X -v ON_ERROR_STOP=1 -Atq -h 127.0.0.1 -p 55439 -U phara_fixture -d phara_restoration_authority_fixture "$@"; }
ready=false
for _ in $(seq 1 45); do
  owned_container || { echo 'Owned PostgreSQL exited' >&2; exit 1; }
  if [[ $(psql_fixture -c "SELECT current_database()='phara_restoration_authority_fixture' AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=55439 AND current_setting('listen_addresses')='127.0.0.1' AND current_setting('cluster_name')='$name' AND to_regclass('public.phara_accounts') IS NULL AND to_regclass('public.phara_schema_migrations') IS NULL" 2>/dev/null || true) == t ]]; then ready=true; break; fi
  sleep 1
done
[[ $ready == true ]] || { echo 'Owned cluster loopback/identity/fresh schema guard failed' >&2; exit 1; }
echo 'Hosted PostgreSQL owned cluster + actual loopback + fresh empty schema verified'
export DATABASE_URL='postgres://phara_fixture:fixture@127.0.0.1:55439/phara_restoration_authority_fixture?sslmode=disable'
export PHARA_AUTH_KEY='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='
go run ./cmd/phara migrate
export PHARA_TEST_RESTORATION_AUTHORITY_FIXTURE=1
export PHARA_TEST_RESTORATION_AUTHORITY_DATABASE_URL="$DATABASE_URL"
export PHARA_TEST_RESTORATION_AUTHORITY_CLUSTER="$name"
if ! output=$(go test ./internal/auth -run '^(TestWorkspaceRestorationAuthorityDraftFixture|TestPrivateTaskSnapshotCanonicalFixture|TestPrivateDocumentSnapshotCanonicalFixture)$' -count=1 -v 2>&1); then printf '%s\n' "$output" >&2; exit 1; fi
printf '%s\n' "$output"
grep -Fq 'actual PG + TLS + host adapter + encrypted vault with revoke/rejoin PASS' <<<"$output"
grep -Eq '^--- PASS: TestWorkspaceRestorationAuthorityDraftFixture ' <<<"$output"
grep -Fq 'actual private task snapshot receipt: scoped current read, canonical Node codec, revoke/rejoin, version/digest/rich/expiry/session denial and observed row-lock race PASS' <<<"$output"
grep -Eq '^--- PASS: TestPrivateTaskSnapshotCanonicalFixture ' <<<"$output"
grep -Eq '^--- PASS: TestPrivateDocumentSnapshotCanonicalFixture ' <<<"$output"
grep -Fq 'actual private published document receipt: manual gen1 plain current publication, exact native codec, draft/rich/anchor/session/revoke/lineage/version/digest/expiry denial and observed publication row-lock race PASS' <<<"$output"
if [[ ${PHARA_TEST_PRIVATE_LIVE_ANDROID:-} == 1 ]]; then
  grep -Fq 'private-live-boundary: PASS (actual hosted Android Keystore, distinct processes); actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial' <<<"$output"
  grep -Fq 'private-live-document-boundary: PASS (actual hosted Android Keystore, distinct processes); actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial' <<<"$output"
else
  grep -Fq 'private-live-boundary: PASS (synthetic protector); actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial' <<<"$output"
  grep -Fq 'private-live-document-boundary: PASS (synthetic protector); actual same-server PG/TLS receipt before/after, revoke/rejoin/lineage and expiry denial' <<<"$output"
fi

# Dedicated Linux proof or actual Android provider job, using two fresh DBs
# in the same owned cluster. Earlier workspace task/document proof unchanged.
if [[ ${PHARA_TEST_MESSAGE_LIVE_IDENTITY:-} == 1 || ${PHARA_TEST_PRIVATE_LIVE_ANDROID:-} == 1 ]]; then
  owned_container || { echo 'Owned cluster missing before message proof' >&2; exit 1; }
  for database in phara_cache_message_identity_fixture phara_cache_message_messenger_fixture; do
    docker exec -e PGPASSWORD=fixture "$owned" createdb -h 127.0.0.1 -p 55439 -U phara_fixture "$database"
    [[ $(docker exec -e PGPASSWORD=fixture "$owned" psql -X -v ON_ERROR_STOP=1 -Atq -h 127.0.0.1 -p 55439 -U phara_fixture -d "$database" -c "SELECT current_database()='$database' AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=55439 AND current_setting('cluster_name')='$name' AND current_setting('listen_addresses')='127.0.0.1' AND NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')") == t ]] || { echo 'Fresh message proof database guard failed' >&2; exit 1; }
  done
  export PHARA_TEST_MESSAGE_IDENTITY_DATABASE_URL='postgres://phara_fixture:fixture@127.0.0.1:55439/phara_cache_message_identity_fixture?sslmode=disable'
  export PHARA_TEST_MESSAGE_MESSENGER_DATABASE_URL='postgres://phara_fixture:fixture@127.0.0.1:55439/phara_cache_message_messenger_fixture?sslmode=disable'
  DATABASE_URL="$PHARA_TEST_MESSAGE_IDENTITY_DATABASE_URL" go run ./cmd/phara migrate
  export PHARA_TEST_MESSAGE_LIVE_IDENTITY=1 PHARA_TEST_MESSAGE_LIVE_PROVIDER=1
  if ! message_output=$(go test ./internal/messenger -run '^TestPrivateMessageReceiptLiveIdentityFixture$' -count=1 -timeout 4m -v 2>&1); then printf '%s\n' "$message_output" >&2; exit 1; fi
  printf '%s\n' "$message_output"
  grep -Fq 'private-message-live-identity: actual cookie ticket + live identity introspection + independent PG stores + pre-webhook and propagated revocation + member interval PASS' <<<"$message_output"
  grep -Fq 'private-message-live-attachment: actual stored attachment + current reader ACL + incomplete projection denied' <<<"$message_output"
  grep -Eq '^--- PASS: TestPrivateMessageReceiptLiveIdentityFixture ' <<<"$message_output"
  if [[ ${PHARA_TEST_PRIVATE_LIVE_ANDROID:-} == 1 ]]; then
    grep -Fq 'private-live-message-boundary: PASS (actual hosted Android Keystore, distinct processes); actual same-server PG/TLS receipt before/after, identity epoch revoke, expiry denial and actual message hide without session rotation' <<<"$message_output"
  else
    grep -Fq 'private-live-message-boundary: PASS (synthetic protector); actual same-server PG/TLS receipt before/after, identity epoch revoke, expiry denial and actual message hide without session rotation' <<<"$message_output"
  fi
fi

# A new narrow hosted-only recovery proof. Android's native provider harness
# must not run this extra fixture, and no existing backup routine is invoked.
if [[ ${PHARA_TEST_CACHE_RECOVERY_PG:-} == 1 ]]; then
  owned_container || { echo 'Owned cluster missing before recovery proof' >&2; exit 1; }
  export PYTHONDONTWRITEBYTECODE=1
  python3 deploy/load/test-client-cache-recovery-anchor-fixture.py
  python3 deploy/load/test-client-cache-recovery-pg-fixture.py
  if ! recovery_output=$(python3 deploy/load/client-cache-recovery-pg-fixture.py "$owned" "$name" 2>&1); then printf '%s\n' "$recovery_output" >&2; exit 1; fi
  printf '%s\n' "$recovery_output"
  grep -Fq 'cache-recovery-pg-session: actual migrated identity + messenger + old cookie/ticket admitted' <<<"$recovery_output"
  grep -Fq 'cache-recovery-pg-session: restored old cookie/ticket observed; old session revoked by actual introspection + Messenger outbox; fresh session accepted' <<<"$recovery_output"
  grep -Fq 'cache-recovery-pg-anchor: PASS actual two PG dumps/restores; stale/mixed echoes and old record denied; actual session revocation; fresh synthetic witness gates AES-GCM before/after' <<<"$recovery_output"
fi
