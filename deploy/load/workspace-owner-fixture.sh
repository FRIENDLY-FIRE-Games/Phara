#!/usr/bin/env bash
# Source only from existing synthetic, guarded Compose fixtures.
workspace_owner_fixture_guard(){
  [[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && $(uname -s) == Linux ]]
  if [[ ${PHARA_DEPENDENCY_COMPOSE_FIXTURE:-} == 1 ]]; then
    [[ $project == phara-dependency-ci && $work == "${RUNNER_TEMP:?}/$project" ]]
  else
    [[ ${PHARA_PLATFORM_COMPOSE_FIXTURE:-} == 1 || ${PHARA_MEDIA_COMPOSE_FIXTURE:-} == 1 ]]
    [[ $project == phara || $project =~ ^phara-media-ci-[a-f0-9]{12}$ ]]
  fi
  [[ -d $work && ! -L $work && ! -e $work/workspace-owner.fixture.yaml.tmp ]]
  [[ -z ${DOCKER_HOST:-} || ${DOCKER_HOST:-} == unix:///var/run/docker.sock ]]
  [[ -z ${DOCKER_CONTEXT:-} || ${DOCKER_CONTEXT:-} == default ]]
  [[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]]
}
workspace_owner_fixture_config(){
  workspace_owner_fixture_guard
  [[ ! -e $work/workspace-owner.fixture.yaml ]]
  export PHARA_FIXTURE_CLUSTER_ADMIN_PASSWORD=$(openssl rand -hex 32)
  [[ $PHARA_FIXTURE_CLUSTER_ADMIN_PASSWORD =~ ^[a-f0-9]{64}$ ]]
  cat > "$work/workspace-owner.fixture.yaml" <<'YAML'
services:
  postgres:
    environment:
      POSTGRES_DB: phara
      POSTGRES_USER: phara_cluster_admin
      POSTGRES_PASSWORD: ${PHARA_FIXTURE_CLUSTER_ADMIN_PASSWORD:?fixture only}
    healthcheck:
      test: [CMD, pg_isready, -h, 127.0.0.1, -U, phara_cluster_admin, -d, phara]
YAML
}
workspace_owner_fixture_db(){
  workspace_owner_fixture_guard
  local id
  id=$("${base[@]}" ps -q postgres)
  [[ $id =~ ^[a-f0-9]{64}$ ]]
  [[ $(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}:{{len .HostConfig.PortBindings}}' "$id") == "$project:postgres:0" ]]
}
workspace_owner_fixture_bootstrap(){
  workspace_owner_fixture_db
  [[ ${POSTGRES_PASSWORD:-} =~ ^[a-f0-9]{64}$ && $POSTGRES_PASSWORD != "$PHARA_FIXTURE_CLUSTER_ADMIN_PASSWORD" ]]
  export PHARA_FIXTURE_RUNTIME_PASSWORD=$POSTGRES_PASSWORD
  "${base[@]}" exec -T -e PHARA_FIXTURE_RUNTIME_PASSWORD postgres psql -Xq -v ON_ERROR_STOP=1 -U phara_cluster_admin -d phara <<'SQL'
BEGIN;
DO $$
BEGIN
 IF current_database()<>'phara' OR current_user<>'phara_cluster_admin' OR session_user<>current_user
 OR inet_client_addr() IS NOT NULL OR EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara')
 THEN RAISE EXCEPTION 'synthetic fresh owner context mismatch';END IF;
END $$;
\getenv runtime_password PHARA_FIXTURE_RUNTIME_PASSWORD
SELECT format('CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD %L', :'runtime_password') \gexec
ALTER DATABASE phara OWNER TO phara;
ALTER ROLE phara_cluster_admin PASSWORD NULL;
COMMIT;
SQL
  unset PHARA_FIXTURE_RUNTIME_PASSWORD
  [[ $("${base[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "SELECT current_user='phara' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND datdba=current_user::regrole) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole)") == t ]]
}
workspace_owner_fixture_provision_platform(){
  workspace_owner_fixture_db
  [[ ${PHARA_PLATFORM_DB_PASSWORD:-} =~ ^[a-f0-9]{64}$ && $PHARA_PLATFORM_DB_PASSWORD != "$POSTGRES_PASSWORD" && $PHARA_PLATFORM_DB_PASSWORD != "$PHARA_FIXTURE_CLUSTER_ADMIN_PASSWORD" ]]
  "${base[@]}" exec -T -e PGHOST=/var/run/postgresql -e PGUSER=phara_cluster_admin -e PGDATABASE=phara -e PHARA_PLATFORM_DB_PASSWORD postgres sh -s < deploy/provision-platform.sh
}
