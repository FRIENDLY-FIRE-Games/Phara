#!/usr/bin/env bash
# CI-only sequential recovery/account allocations in the same dedicated marker-
# bound cluster used by Go tests. No production connection or force-drop.
fixed_workspace_guard(){
  [[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && $(uname -s) == Linux && ${PHARA_FIXED_WORKSPACE_FIXTURE_NONCE:-} =~ ^[a-f0-9]{64}$ ]] || return 1
  [[ -z ${DOCKER_HOST:-} || ${DOCKER_HOST:-} == unix:///var/run/docker.sock ]] || return 1
  [[ -z ${DOCKER_CONTEXT:-} || ${DOCKER_CONTEXT:-} == default ]] || return 1
  [[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]] || return 1
}
fixed_workspace_admin(){
  docker run --rm -i --network host -e PGPASSWORD=fixture-admin -e PHARA_FIXED_WORKSPACE_FIXTURE_NONCE postgres:17.12 psql -XAtq -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 55432 -U phara_cluster_admin -d phara_tasks_fixture "$@"
}
fixed_workspace_marker(){
  fixed_workspace_guard || return 1
  [[ $(fixed_workspace_admin <<'SQL'
\getenv nonce PHARA_FIXED_WORKSPACE_FIXTURE_NONCE
SELECT current_database()='phara_tasks_fixture' AND current_user='phara_cluster_admin' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND rolsuper) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara' AND rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member='phara'::regrole) AND (SELECT count(*) FROM public.phara_fixed_fixture_marker)=1 AND EXISTS(SELECT 1 FROM public.phara_fixed_fixture_marker WHERE singleton AND nonce=:'nonce');
SQL
) == t ]]
}
fixed_workspace_create(){
  local purpose=$1 marker
  [[ $purpose == recovery || $purpose == accounts ]] || return 1
  [[ -z ${PHARA_FIXED_WORKSPACE_DB_OID:-} ]] || return 1
  fixed_workspace_marker || return 1
  [[ $(fixed_workspace_admin -c "SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='phara')") == t ]] || return 1
  marker="phara-fixed-fixture:$PHARA_FIXED_WORKSPACE_FIXTURE_NONCE:$purpose"
  fixed_workspace_admin -c 'CREATE DATABASE phara OWNER phara TEMPLATE template0' || return 1
  fixed_workspace_admin -c "COMMENT ON DATABASE phara IS '$marker'" || return 1
  PHARA_FIXED_WORKSPACE_DB_OID=$(fixed_workspace_admin -c "SELECT oid FROM pg_database WHERE datname='phara' AND datdba='phara'::regrole AND shobj_description(oid,'pg_database')='$marker'")
  [[ $PHARA_FIXED_WORKSPACE_DB_OID =~ ^[1-9][0-9]{0,9}$ ]] || return 1
  export PHARA_FIXED_WORKSPACE_DB_OID
}
fixed_workspace_drop(){
  local purpose=$1 marker
  [[ $purpose == recovery || $purpose == accounts ]] || return 1
  fixed_workspace_marker || return 1
  [[ ${PHARA_FIXED_WORKSPACE_DB_OID:-} =~ ^[1-9][0-9]{0,9}$ ]] || return 1
  marker="phara-fixed-fixture:$PHARA_FIXED_WORKSPACE_FIXTURE_NONCE:$purpose"
  [[ $(fixed_workspace_admin -c "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname='phara' AND oid=$PHARA_FIXED_WORKSPACE_DB_OID AND datdba='phara'::regrole AND shobj_description(oid,'pg_database')='$marker')") == t ]] || return 1
  fixed_workspace_admin -c 'DROP DATABASE phara' || return 1
  unset PHARA_FIXED_WORKSPACE_DB_OID
}
