#!/usr/bin/env bash
# Synthetic CI only. No live server credentials, DNS, production volumes or ports.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${PHARA_PLATFORM_COMPOSE_FIXTURE:-}" == 1 && "${PHARA_QUIET_MEASUREMENT_FIXTURE:-}" == 1 ]]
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
"${base[@]}" run --rm --no-deps -e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 -e PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675 -e PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01 -e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02 migrate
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
"${overlay[@]}" run --rm --no-deps -e PHARA_MESSENGER_M010_APPROVAL=548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec -e PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882 messenger-migrate

# No services beyond migrations are started. Draft DDL is applied in a
# transaction using the exact ordinary roles and rolled back after measurement.
query=deploy/load/quiet-prospective-catalogue-review.sql
owner(){
  "${overlay[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara "$@"
}
writer(){
  "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_DB_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger "$@"
}
[[ "$(owner -c "SELECT max(version) FROM phara_schema_migrations")" == 72 ]]
[[ "$(writer -c "SELECT max(version) FROM messenger_schema_migrations")" == 11 ]]
[[ "$(owner -c "SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace AND left(relname,length('phara_quiet_prospective_'))='phara_quiet_prospective_'")" == 0 ]]
[[ "$(writer -c "SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace AND left(relname,length('messenger_quiet_prospective_'))='messenger_quiet_prospective_'")" == 0 ]]
# Build the SQL stream directly, rather than evaluating any SQL as shell code.
owner_result=$(
  { printf 'BEGIN;\n'; cat docs/proposed-073-quiet-prospective-owner.sql "$query"; printf '\nROLLBACK;\n'; } |
  owner -v prefix=phara_quiet_prospective_ -v table_names=epochs,fence_events,permit_epochs,policy_fences
)
writer_result=$(
  { printf 'BEGIN;\n'; cat docs/proposed-012-quiet-prospective-messenger.sql "$query"; printf '\nROLLBACK;\n'; } |
  writer -v prefix=messenger_quiet_prospective_ -v table_names=attempts,epochs,fence_events,policy_fences
)
[[ "$owner_result" =~ ^[a-f0-9]{64}\|[a-f0-9]{64}$ && "$writer_result" =~ ^[a-f0-9]{64}\|[a-f0-9]{64}$ ]]
[[ "$(owner -c "SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace AND left(relname,length('phara_quiet_prospective_'))='phara_quiet_prospective_'")" == 0 ]]
[[ "$(writer -c "SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace AND left(relname,length('messenger_quiet_prospective_'))='messenger_quiet_prospective_'")" == 0 ]]
[[ "$(owner -c "SELECT max(version) FROM phara_schema_migrations")" == 72 ]]
[[ "$(writer -c "SELECT max(version) FROM messenger_schema_migrations")" == 11 ]]
printf 'OWNER_PROSPECTIVE_CATALOG_ACL=%s\nMESSENGER_PROSPECTIVE_CATALOG_ACL=%s\n' "$owner_result" "$writer_result"
echo 'PASS isolated actual prospective draft DDL measured and rolled back; no migration registration or activation'
# Optional additional fresh synthetic owner transaction, after predecessor rollback.
# This intentionally fake ledger entry is confined to this exact disposable CI
# project and is NOT a registered migration/approval. Never install on live data.
if [[ "${PHARA_QUIET_OWNER_PG_FIXTURE:-}" == 1 ]]; then
  workspace_owner_fixture_db
  dbid=$("${base[@]}" ps -q postgres)
  [[ $(owner -c "SELECT count(*) FROM phara_accounts") == 0 ]]
  [[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 72 ]]
  [[ $(owner -c "SELECT to_regclass('public.quiet_owner_synthetic_fixture') IS NULL") == t ]]
  { printf 'BEGIN;\n'; cat docs/proposed-073-quiet-prospective-owner.sql; printf '\nCREATE TABLE public.quiet_owner_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_owner_synthetic_fixture VALUES (true);\nINSERT INTO public.phara_schema_migrations(version) VALUES(73);\nCOMMIT;\n'; } | owner
  test_container=$(docker create "$fixture_image_id")
  docker cp "$test_container:/usr/local/bin/quiet-owner-fixture.test" "$work/quiet-owner-fixture.test" || { docker rm "$test_container" >/dev/null; exit 1; }
  docker rm "$test_container" >/dev/null
  docker cp "$work/quiet-owner-fixture.test" "$dbid:/tmp/quiet-owner-fixture.test"
  docker exec --user 0 "$dbid" sh -c 'printf "127.0.0.1 app\n" >> /etc/hosts'
  rm -f -- "$work/quiet-owner-fixture.test"
  "${base[@]}" exec -T -e GITHUB_ACTIONS=true -e RUNNER_ENVIRONMENT=github-hosted -e PHARA_QUIET_OWNER_PG_FIXTURE=1 postgres /tmp/quiet-owner-fixture.test -test.run '^TestProspectiveRingReceiverOwnerActualPostgres$' -test.v -test.timeout=90s
fi

# Writer-only actual database test; synthetic signed receipt, no actual delivery.
if [[ "${PHARA_QUIET_WRITER_PG_FIXTURE:-}" == 1 ]]; then
  dbid=$("${overlay[@]}" ps -q messenger-postgres)
  [[ "$dbid" =~ ^[a-f0-9]{64}$ ]]
  [[ $(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}:{{len .HostConfig.PortBindings}}' "$dbid") == "$project:messenger-postgres:0" ]]
  [[ $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 11 ]]
  [[ $(writer -c "SELECT to_regclass('public.quiet_writer_synthetic_fixture') IS NULL") == t ]]
  { printf 'BEGIN;\n'; cat docs/proposed-012-quiet-prospective-messenger.sql; printf '\nCREATE TABLE public.quiet_writer_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_writer_synthetic_fixture VALUES (true);\nINSERT INTO public.messenger_schema_migrations(version) VALUES(12);\nCOMMIT;\n'; } | writer
  test_container=$(docker create "$fixture_image_id")
  docker cp "$test_container:/usr/local/bin/quiet-writer-fixture.test" "$work/quiet-writer-fixture.test" || { docker rm "$test_container" >/dev/null; exit 1; }
  docker rm "$test_container" >/dev/null
  docker cp "$work/quiet-writer-fixture.test" "$dbid:/tmp/quiet-writer-fixture.test"
  rm -f -- "$work/quiet-writer-fixture.test"
  "${overlay[@]}" exec -T -e GITHUB_ACTIONS=true -e RUNNER_ENVIRONMENT=github-hosted -e PHARA_QUIET_WRITER_PG_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE="$PHARA_PLATFORM_SCOPE" -e PGPASSWORD="$PHARA_MESSENGER_DB_PASSWORD" messenger-postgres /tmp/quiet-writer-fixture.test -test.run '^TestProspectiveRingAttemptActualPostgres$' -test.v -test.timeout=90s
fi

# Exact isolated paired owner + writer fixture; never ordinary runtime.
if [[ "${PHARA_QUIET_PAIR_FIXTURE:-}" == 1 ]]; then
  workspace_owner_fixture_db
  dbid=$("${overlay[@]}" ps -q messenger-postgres)
  [[ "$dbid" =~ ^[a-f0-9]{64}$ ]]
  [[ $(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}:{{len .HostConfig.PortBindings}}' "$dbid") == "$project:messenger-postgres:0" ]]
  [[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 72 ]]
  [[ $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 11 ]]
  [[ $(owner -c "SELECT count(*) FROM phara_accounts") == 0 ]]
  { printf 'BEGIN;\n'; cat docs/proposed-073-quiet-prospective-owner.sql; printf '\nCREATE TABLE public.quiet_owner_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_owner_synthetic_fixture VALUES(true);\nINSERT INTO public.phara_schema_migrations(version) VALUES(73);\nCOMMIT;\n'; } | owner
  { printf 'BEGIN;\n'; cat docs/proposed-012-quiet-prospective-messenger.sql; printf '\nCREATE TABLE public.quiet_writer_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_writer_synthetic_fixture VALUES(true);\nINSERT INTO public.messenger_schema_migrations(version) VALUES(12);\nCOMMIT;\n'; } | writer
  for network in phara_default phara_messenger-data; do
    [[ $(docker network inspect -f '{{index .Labels "com.docker.compose.project"}}' "$network") == phara ]]
  done
  pair=$(docker create --label phara.quiet.fixture=pair --network phara_default --add-host app:127.0.0.1 --entrypoint /usr/local/bin/quiet-pair-fixture.test -e GITHUB_ACTIONS=true -e RUNNER_ENVIRONMENT=github-hosted -e PHARA_QUIET_PAIR_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE="$PHARA_PLATFORM_SCOPE" -e PHARA_PAIR_OWNER_PASSWORD="$POSTGRES_PASSWORD" -e PHARA_PAIR_WRITER_PASSWORD="$PHARA_MESSENGER_DB_PASSWORD" "$fixture_image_id" -test.run '^TestProspectiveRingActualPairedRuntime$' -test.v -test.timeout=90s)
  [[ "$pair" =~ ^[a-f0-9]{64}$ ]]
  [[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == pair ]]
  docker network connect phara_messenger-data "$pair"
  if docker start -a "$pair"; then code=0; else code=$?; fi
  docker rm "$pair" >/dev/null
  [[ "$code" == 0 ]]
fi

# Full prospective admission measurement, never ordinary schema registration.
# Existing historical and quiet checks are retained, only exact ledger/table
# inventory changes. Run DDL and synthetic ledger in transaction then rollback.
if [[ "${PHARA_QUIET_FULL_CATALOG_FIXTURE:-}" == 1 ]]; then
  qdir=internal/schema73/sql
  body(){ sed '/^BEGIN READ ONLY;$/d;/^COMMIT;$/d' "$1"; }
  owner_full=$(
    { printf 'BEGIN;\n'; cat docs/proposed-073-quiet-prospective-owner.sql; printf '\nINSERT INTO public.phara_schema_migrations(version) VALUES(73);\nSET LOCAL search_path=public,pg_catalog;\n';
      body "$qdir/prior-voice-m069-catalog.query"
      body "$qdir/voice-target73-acl.query"
      body "$qdir/historical-target73-acl.query"
      body "$qdir/prior-board-target-catalog.query"
      body "$qdir/board-target73-acl.query"
      body "$qdir/owner-catalog73.query"
      printf '\nROLLBACK;\n'; } | owner
  )
  writer_full=$(
    { printf 'BEGIN;\n'; cat docs/proposed-012-quiet-prospective-messenger.sql; printf '\nINSERT INTO public.messenger_schema_migrations(version) VALUES(12);\n';
      body "$qdir/messenger-catalog12.query"
      body "$qdir/messenger-quiet-catalog12.query"
      body "$qdir/messenger-acl12.query"
      printf '\nROLLBACK;\n'; } | writer
  )
  printf 'OWNER_FULL_CATALOG_RESULTS=%s\nMESSENGER_FULL_CATALOG_RESULTS=%s\n' "$owner_full" "$writer_full"
  mapfile -t own <<< "$owner_full"
  mapfile -t msg <<< "$writer_full"
  [[ ${#own[@]} == 6 && "${own[0]}" == 205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 && "${own[1]}" == t && "${own[2]}" == t && "${own[3]}" == 41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01 && "${own[4]}" == t && "${own[5]}" =~ ^[a-f0-9]{64}$ ]]
  [[ ${#msg[@]} == 3 && "${msg[0]}" =~ ^[a-f0-9]{64}$ && "${msg[1]}" == 548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec && "${msg[2]}" == t ]]
  [[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 72 && $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 11 ]]
  [[ $(owner -c "SELECT to_regclass('public.phara_quiet_prospective_epochs') IS NULL") == t && $(writer -c "SELECT to_regclass('public.messenger_quiet_prospective_epochs') IS NULL") == t ]]
  printf 'OWNER_FULL_73=%s\nMESSENGER_FULL_12=%s\n' "${own[5]}" "${msg[0]}"
  echo 'PASS exact full prospective catalogue and historical ACL checks; rolled back both'
fi

# Registered migration function test only, no ordinary startup or live schema.
if [[ "${PHARA_QUIET_REGISTRY_FIXTURE:-}" == 1 ]]; then
  workspace_owner_fixture_db
  dbid=$("${overlay[@]}" ps -q messenger-postgres)
  [[ "$dbid" =~ ^[a-f0-9]{64}$ ]]
  [[ $(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}:{{len .HostConfig.PortBindings}}' "$dbid") == "$project:messenger-postgres:0" ]]
  [[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 72 ]]
  [[ $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 11 ]]
  for network in phara_default phara_messenger-data; do
    [[ $(docker network inspect -f '{{index .Labels "com.docker.compose.project"}}' "$network") == phara ]]
  done
  pair=$(docker create --label phara.quiet.fixture=registry --network phara_default --entrypoint /usr/local/bin/quiet-registry-fixture.test -e GITHUB_ACTIONS=true -e RUNNER_ENVIRONMENT=github-hosted -e PHARA_QUIET_REGISTRY_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE="$PHARA_PLATFORM_SCOPE" -e PHARA_PAIR_OWNER_PASSWORD="$POSTGRES_PASSWORD" -e PHARA_PAIR_WRITER_PASSWORD="$PHARA_MESSENGER_DB_PASSWORD" "$fixture_image_id" -test.run '^TestProspectiveRegisteredMigrationPair$' -test.v -test.timeout=90s)
  [[ "$pair" =~ ^[a-f0-9]{64}$ ]]
  [[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == registry ]]
  docker network connect phara_messenger-data "$pair"
  if docker start -a "$pair"; then code=0; else code=$?; fi
  docker rm "$pair" >/dev/null
  [[ "$code" == 0 ]]
fi
