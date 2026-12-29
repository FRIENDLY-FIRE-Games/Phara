#!/usr/bin/env bash
# Standalone isolated hosted runner only; no port publishing, privilege or secrets.
set -euo pipefail
[[ "${RUNNER_ENVIRONMENT:-}" = github-hosted && "${GITHUB_ACTIONS:-}" = true && "$(uname -s)" = Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" = unix:///var/run/docker.sock ]]
docker context inspect default --format '{{.Endpoints.docker.Host}}' | grep -Fx unix:///var/run/docker.sock
cd "$(dirname "${BASH_SOURCE[0]}")"
fixture="$(mktemp -d /tmp/phara-sni.XXXXXXXX)"
project="phara-sni-$(openssl rand -hex 6)"
export PHARA_INGRESS_FIXTURE="$fixture"
compose(){ docker compose -p "$project" -f messenger-media-ingress.compose.yaml "$@"; }
cleanup(){ compose down --volumes --remove-orphans >/dev/null 2>&1 || return 1; rm -rf -- "$fixture"; }
trap cleanup EXIT
cp messenger-media-ingress.haproxy.cfg "$fixture/haproxy.cfg"
cp messenger-media-ingress.Caddyfile "$fixture/Caddyfile"
cp messenger-media-ingress.probe.mjs "$fixture/probe.mjs"
cp messenger-media-metrics.mjs "$fixture/"
sed "s/REPLACE_SECRET/$(openssl rand -hex 32)/" messenger-media-ingress.livekit.yaml > "$fixture/livekit.yaml"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=Phara fixture CA' -keyout "$fixture/ca.key" -out "$fixture/ca.crt" >/dev/null 2>&1
for name in app turn; do
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$name.fixture.invalid" -keyout "$fixture/$name.key" -out "$fixture/$name.csr" >/dev/null 2>&1
  printf 'subjectAltName=DNS:%s.fixture.invalid\nextendedKeyUsage=serverAuth\n' "$name" > "$fixture/$name.ext"
  openssl x509 -req -in "$fixture/$name.csr" -CA "$fixture/ca.crt" -CAkey "$fixture/ca.key" -CAcreateserial -days 1 -extfile "$fixture/$name.ext" -out "$fixture/$name.crt" >/dev/null 2>&1
done
# Fixture-only keys, avoid exposing CA private material in containers.
rm -- "$fixture/ca.key" "$fixture/"*.csr "$fixture/"*.ext "$fixture/ca.srl"
chmod 755 "$fixture"
chmod 444 "$fixture/"*
compose config --format json | node -e 'let s="";process.stdin.on("data",x=>s+=x);process.stdin.on("end",()=>{const c=JSON.parse(s);for(const n of Object.values(c.networks))if(!n.internal)process.exit(1);for(const svc of Object.values(c.services))if(svc.ports?.length||svc.privileged||svc.network_mode||!svc.image.includes("@sha256:"))process.exit(1)})'
compose run --rm --no-deps mux haproxy -c -f /fixture/haproxy.cfg
compose up -d gateway turn mux
compose run --rm --no-deps probe
