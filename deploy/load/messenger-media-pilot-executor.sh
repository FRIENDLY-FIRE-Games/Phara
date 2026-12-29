#!/usr/bin/env bash
# Test-only fixture: no host ports, no external networks, no production inputs.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
docker context inspect default --format '{{.Endpoints.docker.Host}}' | grep -Fx unix:///var/run/docker.sock
[[ $# == 0 ]]
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
work="$(mktemp -d /tmp/phara-pilot-ci.XXXXXXXX)"
project="phara-pilot-ci-$(openssl rand -hex 6)"
export PHARA_INGRESS_FIXTURE="$work" PHARA_PILOT_PROJECT="$project"
[[ -z "$(docker ps -aq --filter label=com.docker.compose.project="$project")" ]]
[[ -z "$(docker volume ls -q --filter label=com.docker.compose.project="$project")" ]]
[[ -z "$(docker network ls -q --filter label=com.docker.compose.project="$project")" ]]
compose(){ docker compose --env-file /dev/null --project-directory "$PWD" --project-name "$project" -f deploy/load/messenger-media-ingress.compose.yaml -f deploy/load/messenger-media-pilot-executor.common.yaml "$@"; }
cleanup(){
  local rc=$?; trap - EXIT INT TERM
  if ! compose down --volumes --remove-orphans >/dev/null 2>&1; then rc=1; fi
  if [[ -n "$(docker ps -aq --filter label=com.docker.compose.project="$project")" || -n "$(docker volume ls -q --filter label=com.docker.compose.project="$project")" || -n "$(docker network ls -q --filter label=com.docker.compose.project="$project")" ]]; then rc=1; fi
  # Only after the fixture's test/rollback concludes, dispose its own scratch.
  if [[ "$work" =~ ^/tmp/phara-pilot-ci\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then rm -rf -- "$work"; else rc=1; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
umask 077
exec 9>"$work/lock"
flock -n 9
cp deploy/load/messenger-media-pilot-executor.Caddyfile "$work/original.Caddyfile"
cp deploy/load/messenger-media-ingress.Caddyfile "$work/pilot.Caddyfile"
cp "$work/original.Caddyfile" "$work/Caddyfile"
cp deploy/load/messenger-media-ingress.haproxy.cfg "$work/haproxy.cfg"
cp deploy/load/messenger-media-ingress.probe.mjs "$work/probe.mjs"
cp deploy/load/messenger-media-pilot-executor-probe.mjs "$work/baseline-probe.mjs"
cp deploy/load/messenger-media-metrics.mjs "$work/"
sed "s/REPLACE_SECRET/$(openssl rand -hex 32)/" deploy/load/messenger-media-ingress.livekit.yaml > "$work/livekit.yaml"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=Phara fixture CA' -keyout "$work/ca.key" -out "$work/ca.crt" >/dev/null 2>&1
for name in app turn; do
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$name.fixture.invalid" -keyout "$work/$name.key" -out "$work/$name.csr" >/dev/null 2>&1
  printf 'subjectAltName=DNS:%s.fixture.invalid\nextendedKeyUsage=serverAuth\n' "$name" > "$work/$name.ext"
  openssl x509 -req -in "$work/$name.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -CAcreateserial -days 1 -extfile "$work/$name.ext" -out "$work/$name.crt" >/dev/null 2>&1
done
rm -- "$work/ca.key" "$work/"*.csr "$work/"*.ext "$work/ca.srl"
chmod 755 "$work"
chmod 444 "$work/"*.crt "$work/"*.key "$work/"*.yaml "$work/"*.mjs "$work/"*.cfg "$work/"*Caddyfile
node deploy/load/messenger-media-pilot-executor.mjs --fixture-run
