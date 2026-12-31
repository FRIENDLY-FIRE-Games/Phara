#!/usr/bin/env bash
# Explicit synthetic-only review entry point. Never run on a live host.
set -Eeuo pipefail
[[ $# == 0 && ${PHARA_PRESENCE_M071_SYNTHETIC_RUN:-} == 1 && ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux && $(uname -m) == x86_64 ]]
[[ -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix:///var/run/docker.sock ]]
[[ -z ${DOCKER_CONTEXT:-} || $DOCKER_CONTEXT == default ]]
[[ $(docker context show) == default && $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
[[ $revision =~ ^[a-f0-9]{64}$ && $revision == "${PHARA_PRESENCE_M071_EXPECTED_SHA:-}" ]]
[[ -z $(git -C "$repo" status --porcelain --untracked-files=normal) ]]
scratchroot=$(realpath -e -- "${RUNNER_TEMP:?}"); [[ $scratchroot == /home/runner/work/_temp ]]
modcache=$(realpath -e -- "${PHARA_PRESENCE_M071_GOMODCACHE:?}")
buildcache=$(realpath -e -- "${PHARA_PRESENCE_M071_GOCACHE:?}")
[[ $modcache == "$scratchroot/"* && $buildcache == "$scratchroot/"* && $modcache != "$buildcache" && -d $modcache && -d $buildcache && ! -L $modcache && ! -L $buildcache ]]
pg_image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
go_image=golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
for image in "$pg_image" "$go_image"; do
  [[ $(docker image inspect -f '{{.Os}}:{{.Architecture}}' "$image") == linux:amd64 ]]
  docker image inspect -f '{{range .RepoDigests}}{{println .}}{{end}}' "$image" | grep -Fx "${image%%:*}@${image##*@}" >/dev/null
done
nonce=$(openssl rand -hex 6); [[ $nonce =~ ^[a-f0-9]{12}$ ]]
prefix=phara-presence-m071-$nonce; key=phara.presence.m071; label="$key=$nonce"
scratch=$(mktemp -d "$scratchroot/$prefix.XXXXXXXX"); chmod 700 "$scratch"
ownnet=$prefix-owner-net; msgnet=$prefix-messenger-net
owner=$prefix-owner; msg=$prefix-messenger; runner=$prefix-test; builder=$prefix-build
cleanup(){
  rc=$?; trap - EXIT
  for c in "$runner" "$builder" "$owner" "$msg"; do
    if [[ $(docker container inspect -f "{{index .Config.Labels \"$key\"}}" "$c" 2>/dev/null || true) == "$nonce" ]]; then docker rm -f "$c" >/dev/null || rc=1; fi
  done
  for n in "$ownnet" "$msgnet"; do
    if [[ $(docker network inspect -f "{{index .Labels \"$key\"}}" "$n" 2>/dev/null || true) == "$nonce" ]]; then docker network rm "$n" >/dev/null || rc=1; fi
  done
  [[ $scratch == "$scratchroot/$prefix."* ]] && { rm -f -- "$scratch/presence.test"; rmdir -- "$scratch" || rc=1; }
  local containers networks
  if containers=$(docker ps -aq --filter "label=$label") && networks=$(docker network ls -q --filter "label=$label") && [[ -z $containers && -z $networks ]]; then
    echo "PASS exact labelled fixture cleanup (containers=0 networks=0)"
  else
    echo "REFUSED exact labelled fixture cleanup" >&2
    rc=1
  fi
  exit "$rc"
}
trap cleanup EXIT; trap 'exit 130' INT; trap 'exit 143' TERM
uid=$(id -u); gid=$(id -g); [[ $uid != 0 ]]
docker run --name "$builder" --label "$label" --pull never --network none --read-only --user "$uid:$gid" --cap-drop ALL --security-opt no-new-privileges --cpus 2 --memory 2g --pids-limit 256 \
  --tmpfs /tmp:rw,nosuid,nodev,size=536870912,mode=1777 \
  --mount "type=bind,source=$repo,target=/src,readonly" --mount "type=bind,source=$modcache,target=/gomod,readonly" \
  --mount "type=bind,source=$buildcache,target=/gobuild" --mount "type=bind,source=$scratch,target=/fixture" \
  -e GOPATH=/tmp/go -e HOME=/tmp -e GOTOOLCHAIN=local -e GOPROXY=off -e GOSUMDB=off -e GOFLAGS=-mod=readonly -e CGO_ENABLED=0 -e GOMAXPROCS=2 -e GOMODCACHE=/gomod -e GOCACHE=/gobuild -w /src \
  "$go_image" go test -c -buildvcs=false -tags phara_presence_m071_fixture -o /fixture/presence.test ./cmd/phara
[[ -f $scratch/presence.test && ! -L $scratch/presence.test && -x $scratch/presence.test ]]
for n in "$ownnet" "$msgnet"; do
  docker network create --internal --driver bridge --label "$label" "$n" >/dev/null
  [[ $(docker network inspect -f "{{.Internal}}:{{.Driver}}:{{index .Labels \"$key\"}}" "$n") == "true:bridge:$nonce" ]]
done
guard() {
  [[ $(docker inspect -f "{{len .HostConfig.PortBindings}}:{{index .Config.Labels \"$key\"}}:{{json .HostConfig.CapDrop}}:{{json .HostConfig.SecurityOpt}}" "$1") == "0:$nonce:[\"ALL\"]:[\"no-new-privileges\"]" ]]
}
start_pg() {
  local name=$1 net=$2 alias=$3 bootstrap=$4
  docker run -d --name "$name" --label "$label" --pull never --network "$net" --network-alias "$alias" --user 999:999 --cap-drop ALL --security-opt no-new-privileges --memory 768m --memory-swap 768m --pids-limit 128 \
    --tmpfs /var/lib/postgresql/data:rw,nosuid,nodev,size=536870912,uid=999,gid=999,mode=0700 --tmpfs /var/run/postgresql:rw,nosuid,nodev,size=16777216,uid=999,gid=999,mode=0750 \
    -e POSTGRES_DB=postgres -e "POSTGRES_USER=$bootstrap" -e POSTGRES_PASSWORD=fixture-bootstrap "$pg_image" >/dev/null
  guard "$name"
  [[ $(docker inspect -f '{{range $n, $_ := .NetworkSettings.Networks}}{{println $n}}{{end}}' "$name") == "$net" ]]
  for _ in $(seq 1 40); do
    if docker exec "$name" pg_isready -h 127.0.0.1 -U "$bootstrap" -d postgres >/dev/null 2>&1; then break; fi; sleep .5
  done
  docker exec "$name" pg_isready -h 127.0.0.1 -U "$bootstrap" -d postgres >/dev/null
  local routes
  routes=$(docker exec "$name" cat /proc/net/route)
  if grep -Eq '^[^[:space:]]+[[:space:]]+00000000[[:space:]]' <<<"$routes"; then return 1; fi
}
start_pg "$owner" "$ownnet" owner-postgres phara_cluster_admin
start_pg "$msg" "$msgnet" messenger-postgres phara_messenger_bootstrap
sql() { docker exec "$1" psql -Xq -v ON_ERROR_STOP=1 -U "$2" -d "$3" -c "$4"; }
sql "$owner" phara_cluster_admin postgres "CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD 'fixture'"
sql "$owner" phara_cluster_admin postgres 'CREATE DATABASE phara OWNER phara'
sql "$msg" phara_messenger_bootstrap postgres "CREATE ROLE phara_messenger LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD 'fixture'"
sql "$msg" phara_messenger_bootstrap postgres 'CREATE DATABASE messenger OWNER phara_messenger_bootstrap'
sql "$msg" phara_messenger_bootstrap postgres 'REVOKE ALL ON DATABASE messenger FROM PUBLIC; GRANT CONNECT ON DATABASE messenger TO phara_messenger'
sql "$msg" phara_messenger_bootstrap messenger 'REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO phara_messenger'
docker create --name "$runner" --label "$label" --pull never --network "$ownnet" --add-host app:127.0.0.1 --read-only --user "$uid:$gid" --cap-drop ALL --security-opt no-new-privileges --memory 768m --pids-limit 128 \
  --tmpfs /tmp:rw,nosuid,nodev,size=67108864,mode=1777 --mount "type=bind,source=$scratch,target=/fixture,readonly" \
  -e HOME=/tmp -e GOMAXPROCS=2 -e PHARA_LOCAL_SYNTHETIC=1 -e PHARA_PRESENCE_M071_FIXTURE=1 \
  -e 'PHARA_TEST_PRESENCE_OWNER_URL=postgres://phara:fixture@owner-postgres:5432/phara?sslmode=disable' \
  -e 'PHARA_TEST_PRESENCE_MESSENGER_URL=postgres://phara_messenger:fixture@messenger-postgres:5432/messenger?sslmode=disable' \
  --entrypoint /fixture/presence.test "$go_image" -test.v -test.run '^TestPresenceM071PrivateTransport$' -test.timeout 100s >/dev/null
docker network connect "$msgnet" "$runner"
guard "$runner"
[[ $(docker inspect -f '{{range $n, $_ := .NetworkSettings.Networks}}{{println $n}}{{end}}' "$runner") == "$(printf '%s\n' "$msgnet" "$ownnet")" ]]
docker start -a "$runner"
[[ $(docker inspect -f '{{.State.ExitCode}}' "$runner") == 0 ]]
[[ $(docker exec "$msg" psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger -c "SELECT NOT rolinherit AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=pg_roles.oid OR roleid=pg_roles.oid) FROM pg_roles WHERE rolname=current_user") == t ]]
acl=$(docker exec -i "$msg" psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger <"$repo/internal/schema71/sql/messenger-nine-acl.query")
[[ $acl == t ]]
catalog=$(docker exec -i "$msg" psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger <"$repo/internal/schema71/sql/messenger-nine-catalog.query")
[[ $catalog == 67c59b82440cb163b54958454952a2401470826b98e2b9d0a58d3f8f520a4879 ]]
echo 'PASS isolated M071/9 scoped presence transport and exact Messenger catalog/ACL (not deployed).'
