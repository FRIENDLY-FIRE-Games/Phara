#!/usr/bin/env bash
# Exact Caddyfile, deterministic runtime error on a disposable internal network.
# No production endpoint, cookies, log data, credentials, or published ports.
set -Eeuo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
image=caddy:2.11.9-alpine
docker image inspect "$image" >/dev/null
nonce=$(openssl rand -hex 6)
work=$(mktemp -d /tmp/phara-voice-redaction.XXXXXXXX)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-voice-redaction\.[A-Za-z0-9]{8}$ ]]
net="phara-voice-redaction-$nonce"; name="$net-caddy";label="phara.voice-redaction=$nonce"
if docker network inspect "$net" >/dev/null 2>&1 || docker container inspect "$name" >/dev/null 2>&1;then exit 2;fi
cleanup(){
 rc=$?;trap - EXIT
 if [[ "$(docker container inspect -f '{{index .Config.Labels "phara.voice-redaction"}}' "$name" 2>/dev/null || true)" == "$nonce" ]];then docker rm -fv "$name" >/dev/null||rc=1;fi
 if [[ "$(docker network inspect -f '{{index .Labels "phara.voice-redaction"}}' "$net" 2>/dev/null || true)" == "$nonce" ]];then docker network rm "$net" >/dev/null||rc=1;fi
 if [[ "$work" =~ ^/tmp/phara-voice-redaction\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]];then rm -rf -- "$work"||rc=1;fi
 exit "$rc"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
gateway=$(openssl rand -hex 24);cookie=$(openssl rand -hex 24);auth=$(openssl rand -hex 24);proxy_auth=$(openssl rand -hex 24)
# Actual pinned version's Caddyfile adapter and runtime provisioning, with
# ephemeral placeholders only. Do not print arbitrary config output.
docker run --rm --pull never --network none --entrypoint caddy -e PHARA_SITE=:8080 -e "PHARA_GATEWAY_KEY=$gateway" \
 --mount "type=bind,source=$repo/deploy/Caddyfile.messenger,target=/etc/caddy/Caddyfile,readonly" "$image" validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1
echo 'PASS exact Caddyfile actual Caddy parser/validation.'
docker network create --internal --label "$label" "$net" >/dev/null
[[ "$(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.voice-redaction"}}' "$net")" == "true:$nonce" ]]
docker run -d --pull never --name "$name" --label "$label" --network "$net" --cap-drop ALL --security-opt no-new-privileges \
 -e PHARA_SITE=:8080 -e "PHARA_GATEWAY_KEY=$gateway" --mount "type=bind,source=$repo/deploy/Caddyfile.messenger,target=/etc/caddy/Caddyfile,readonly" "$image" >/dev/null
[[ "$(docker container inspect -f '{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.voice-redaction"}}' "$name")" == "0:$nonce" ]]
# app:8080 deliberately does not exist on this synthetic network. A request
# to the real reverse proxy therefore exercises its actual runtime error
# logger rather than hoping normal voice acceptance happens to log an error.
got=0
for _ in {1..20};do
 if docker exec -e "COOKIE=$cookie" -e "AUTH=$auth" -e "PROXY_AUTH=$proxy_auth" "$name" sh -ec 'wget -S -T 8 -O /dev/null --header="Cookie: phara_session=$COOKIE" --header="Authorization: Bearer $AUTH" --header="Proxy-Authorization: Basic $PROXY_AUTH" http://127.0.0.1:8080/fixture-redaction' >"$work/client" 2>&1;then
  echo 'Unexpected successful synthetic upstream response' >&2;exit 1
 fi
 if grep -Eq 'HTTP/1\.[01] 502|server returned error: HTTP/1\.[01] 502|502 Bad Gateway' "$work/client";then got=1;break;fi
 sleep 0.5
done
[[ "$got" == 1 ]]
docker logs "$name" >"$work/caddy.log" 2>&1
grep -Fq 'http.log.error' "$work/caddy.log"
grep -Fq 'fixture-redaction' "$work/caddy.log"
for token in "$cookie" "$auth" "$proxy_auth" "$gateway";do
 if grep -Fq -- "$token" "$work/caddy.log";then echo 'Synthetic credential matched deterministic Caddy runtime log' >&2;exit 1;fi
done
echo 'PASS actual deterministic Caddy runtime error log emitted, synthetic Cookie/Authorization/Proxy-Authorization/gateway values absent.'
