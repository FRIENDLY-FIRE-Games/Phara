#!/usr/bin/env bash
# Real browser -> HTTPS test server -> real disposable PostgreSQL Unix socket.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../../.." && pwd -P)
nonce=$(openssl rand -hex 6); work=$(mktemp -d /tmp/phara-board-browser.XXXXXXXX)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-board-browser\.[A-Za-z0-9]{8}$ ]]
name="phara-board-browser-$nonce"; database="phara_visual_board_browser_$nonce"; label="phara.visual-board-browser=$nonce"
if docker container inspect "$name" >/dev/null 2>&1; then exit 2; fi
container=
cleanup(){
 rc=$?;trap - EXIT
 if [[ -z "$container" && -f "$work/cid" ]]; then container=$(<"$work/cid");fi
 if [[ "$container" =~ ^[0-9a-f]{64}$ ]] && [[ "$(docker container inspect -f '{{index .Config.Labels "phara.visual-board-browser"}}:{{.Name}}' "$container" 2>/dev/null || true)" == "$nonce:/$name" ]];then docker stop -t 10 "$container" >/dev/null || rc=1; docker rm -v "$container" >/dev/null || rc=1;fi
 if [[ "$work" =~ ^/tmp/phara-board-browser\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]];then rm -f -- "$work/cid" "$work/browser.test"; rmdir -- "$work/socket" "$work" || rc=1;fi
 exit "$rc"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
# Only the private owned parent is traversable by this runner user; the socket
# directory is writable by the container's postgres UID. No host TCP port.
mkdir -m 0777 -- "$work/socket"
docker run -d --name "$name" --cidfile "$work/cid" --label "$label" --network none --memory 384m  --env "POSTGRES_DB=$database" --env POSTGRES_USER=phara --env POSTGRES_PASSWORD=fixture --env PGPORT=55689  --mount "type=bind,src=$work/socket,dst=/var/run/postgresql"  postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934 postgres -p 55689 -c listen_addresses='' -c unix_socket_directories=/var/run/postgresql -c shared_buffers=32MB >/dev/null
container=$(<"$work/cid")
[[ "$container" =~ ^[0-9a-f]{64}$ && "$(docker container inspect -f '{{index .Config.Labels "phara.visual-board-browser"}}:{{.Name}}:{{.HostConfig.NetworkMode}}' "$container")" == "$nonce:/$name:none" ]]
ready(){ docker exec -e PGPASSWORD=fixture "$container" psql -X -Atqc 'SELECT current_database()' -h /var/run/postgresql -p 55689 -U phara -d "$database" 2>/dev/null; }
for i in $(seq 1 60);do if [[ "$(ready || true)" == "$database" ]];then break;fi;sleep 1;done
[[ "$(ready)" == "$database" ]]
docker run --rm -e CGO_ENABLED=0 -e GOTOOLCHAIN=local -e GOPROXY=https://proxy.golang.org -e GOSUMDB=sum.golang.org  --mount "type=bind,src=$repo,dst=/src,readonly" --mount "type=bind,src=$work,dst=/out" -w /src  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go test -mod=readonly -c -o /out/browser.test ./internal/auth
[[ -f "$work/browser.test" && ! -L "$work/browser.test" && "$(ready)" == "$database" ]]
cd "$repo"
PHARA_BOARD_BROWSER_SOCKET="$work/socket" PHARA_BOARD_BROWSER_DB="$database" "$work/browser.test" -test.run '^(TestBoardBrowserHostedDraft|TestBoardReferenceHostedDraft|TestBoardLinkedTaskStatusHostedDraft)$' -test.v -test.count=1 -test.timeout=120s
