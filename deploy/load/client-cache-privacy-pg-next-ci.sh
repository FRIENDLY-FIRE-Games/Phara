#!/usr/bin/env bash
# Future focused hosted development gate only; no main/PR/production trigger.
set -Eeuo pipefail
umask 077
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux && $(uname -s) == Linux && ${PHARA_TEST_CACHE_RECOVERY_PRIVACY_PG:-} == 1 ]] || { echo 'Dedicated hosted privacy PG fixture required' >&2; exit 1; }
[[ $# == 0 && ( -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix:///var/run/docker.sock ) && ( -z ${DOCKER_CONTEXT:-} || $DOCKER_CONTEXT == default ) ]]
[[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]]
[[ $(node --version) == v24.22.3 ]]
image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
nonce=$(openssl rand -hex 12)
[[ "$nonce" =~ ^[a-f0-9]{24}$ ]]
name="phara-cache-proof-$nonce"
work=$(mktemp -d /tmp/phara-privacy-pg.XXXXXXXX)
[[ $work =~ ^/tmp/phara-privacy-pg\.[A-Za-z0-9]{8}$ && ! -L $work ]]
owned=''
owned_container(){
  [[ $owned =~ ^[a-f0-9]{64}$ && $(docker --context default container inspect -f '{{index .Config.Labels "phara.cache-proof"}}:{{.Name}}:{{.HostConfig.NetworkMode}}' "$owned" 2>/dev/null || true) == "$nonce:/$name:host" ]]
}
cleanup(){
  rc=$?; trap - EXIT
  if [[ -z $owned && -f $work/cid && ! -L $work/cid ]]; then owned=$(<"$work/cid"); fi
  if [[ -n $owned ]]; then
    if owned_container; then
      docker --context default rm -fv "$owned" >/dev/null || rc=1
      if ! listeners=$(ss -H -ltn 'sport = :55439') || [[ -n $listeners ]]; then rc=1; fi
    else echo 'Owned fixture identity unavailable; no unrelated removal' >&2; rc=1; fi
  fi
  if [[ $work =~ ^/tmp/phara-privacy-pg\.[A-Za-z0-9]{8}$ && -d $work && ! -L $work ]]; then rm -f -- "$work/cid"; rmdir -- "$work" || rc=1; fi
  exit "$rc"
}
trap cleanup EXIT
[[ $(ss -H -ltn 'sport = :55439') == '' ]]
if docker --context default container inspect "$name" >/dev/null 2>&1; then exit 1; fi
docker --context default run -d --name "$name" --cidfile "$work/cid" --label "phara.cache-proof=$nonce" --network host --memory=768m --cpus=2 \
  -e POSTGRES_DB=phara_restoration_authority_fixture -e POSTGRES_USER=phara_fixture -e POSTGRES_PASSWORD=fixture -e PGPORT=55439 \
  "$image" postgres -p 55439 -c listen_addresses=127.0.0.1 -c cluster_name="$name" -c shared_buffers=64MB -c max_connections=12 >/dev/null
owned=$(<"$work/cid")
owned_container
ready=false
for _ in $(seq 1 45); do
  owned_container
  if [[ $(docker --context default exec -e PGPASSWORD=fixture "$owned" psql -X -v ON_ERROR_STOP=1 -Atq -h 127.0.0.1 -p 55439 -U phara_fixture -d phara_restoration_authority_fixture -c "SELECT current_database()='phara_restoration_authority_fixture' AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=55439 AND current_setting('cluster_name')='$name' AND current_setting('listen_addresses')='127.0.0.1' AND NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')" 2>/dev/null || true) == t ]]; then ready=true; break; fi
  sleep 1
done
[[ $ready == true ]]
owned_container
node --test deploy/load/test-client-cache-recovery-privacy-pg-next-fixture.cjs
node deploy/load/client-cache-recovery-privacy-pg-next-fixture.cjs "$owned" "$name"\n