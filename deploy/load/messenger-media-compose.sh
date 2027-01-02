#!/usr/bin/env bash
# Explicit isolated Linux CI only. No VPS, real user accounts, cloud SFU, external
# signalling ports, device access or production secrets. Never auto-dispatch.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${PHARA_MEDIA_COMPOSE_FIXTURE:-}" == 1 ]] || { echo 'Explicit isolated media fixture required' >&2; exit 2; }
[[ "${RUNNER_ENVIRONMENT:-}" == github-hosted ]] || { echo "GitHub-hosted runner required" >&2; exit 2; }
[[ "$(uname -s)" == Linux ]] || { echo 'Linux Docker fixture required' >&2; exit 2; }
# Refuse inherited remote Docker or context access. The runner must already
# provide a local isolated Docker daemon; no install, UAC, or daemon changes.
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]] || { echo 'Refusing remote Docker' >&2; exit 2; }
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]] || { echo 'Refusing nondefault Docker context' >&2; exit 2; }
command -v docker >/dev/null && command -v openssl >/dev/null && command -v node >/dev/null && command -v timeout >/dev/null
command -v nsenter >/dev/null && command -v setpriv >/dev/null && command -v ip >/dev/null && command -v sudo >/dev/null
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]] || { echo 'Nonlocal Docker context' >&2; exit 2; }
free_kib=$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo)
[[ "$free_kib" =~ ^[0-9]+$ && "$free_kib" -ge 4194304 ]] || { echo 'At least 4 GiB available on isolated runner required' >&2; exit 2; }
peers="${PHARA_MEDIA_PEERS:-2}"
mode="${PHARA_MEDIA_MODE:-audio}"
seconds="${PHARA_MEDIA_SECONDS:-10}"
relay="${PHARA_MEDIA_FORCE_RELAY:-0}"
nat_mode="${PHARA_MEDIA_NAT_MODE:-}"
if [[ -n "$nat_mode" ]]; then
  [[ "$nat_mode" =~ ^(direct|udp|tls)$ && "$peers" == 2 && "$mode" == audio && "$seconds" == 10 ]] || { echo "Invalid isolated NAT test matrix" >&2; exit 2; }
  [[ ( "$nat_mode" == direct && "$relay" == 0 ) || ( "$nat_mode" != direct && "$relay" == 1 ) ]] || exit 2
  command -v certutil >/dev/null
fi
[[ "$peers" =~ ^[2-8]$ && ( "$mode" == audio || "$mode" == av ) && "$seconds" =~ ^([1-9]|[1-5][0-9]|60)$ && ( "$relay" == 0 || "$relay" == 1 ) ]] || { echo 'Invalid media fixture settings (peers 2..8, audio/av, seconds 1..60, relay 0/1)' >&2; exit 2; }
# Fixed port contract for the test client; never kill anything occupying it.
command -v ss >/dev/null
for port in 19081 19443 7881 7882 3478 7880; do
  if ss -H -lntu "sport = :$port" | grep -q .; then echo "Fixture port $port already occupied" >&2; exit 2; fi
done
# Pin the exact locally-built application image; don't fetch arbitrary image.
docker image inspect phara:ci >/dev/null
[[ -d web/node_modules/livekit-client && -d deploy/load/node_modules/playwright-core ]] || { echo 'Install locked test dependencies before running in CI' >&2; exit 2; }

[[ $# -eq 0 ]] || { echo "No arguments accepted" >&2; exit 2; }
if [[ "$peers" -gt 4 && "$free_kib" -lt 8388608 ]]; then echo "At least 8 GiB available for 5–8 peers" >&2; exit 2; fi
project="phara-media-ci-$(openssl rand -hex 6)"
existing_containers="$(docker container ls -aq --filter "label=com.docker.compose.project=$project")"
existing_volumes="$(docker volume ls -q --filter "label=com.docker.compose.project=$project")"
existing_networks="$(docker network ls -q --filter "label=com.docker.compose.project=$project")"
[[ -z "$existing_containers$existing_volumes$existing_networks" ]] || { echo "Synthetic project collision" >&2; exit 2; }
if [[ -n "$nat_mode" ]]; then work="$(mktemp -d /tmp/phara-media-ci.XXXXXXXX)"; else work="$(mktemp -d)"; fi
chmod 700 "$work"
: > "$work/empty.env"
mkdir -m 700 "$work/empty-releases"
export PHARA_MEDIA_EMPTY_RELEASES="$work/empty-releases"
export PHARA_MEDIA_LEGACY_BINARY="$work/voice-fixture-messenger"
cat > "$work/fixture-caps.yaml" <<'YAML'
services:
  postgres:
    cpus: 0.75
    mem_limit: 512m
  messenger-postgres:
    cpus: 0.75
    mem_limit: 512m
  app:
    cpus: 1.0
    mem_limit: 512m
    volumes:
      - ${PHARA_MEDIA_EMPTY_RELEASES}:/var/lib/phara-releases:ro
  messenger:
    cpus: 1.0
    mem_limit: 512m
    # Dedicated tagged test binary. The ordinary release binary intentionally
    # refuses the legacy unrestricted fixture flag. Never ship this mount.
    entrypoint: ["/synthetic/voice-fixture-messenger"]
    environment:
      PHARA_MEDIA_LEGACY_SYNTHETIC: "1"
    cap_drop: [ALL]
    security_opt: [no-new-privileges:true]
    volumes:
      - ${PHARA_MEDIA_LEGACY_BINARY:?Set exact synthetic fixture binary}:/synthetic/voice-fixture-messenger:ro
  platform:
    cpus: 0.5
    mem_limit: 256m
  caddy:
    cpus: 0.25
    mem_limit: 128m
YAML
source deploy/load/workspace-owner-fixture.sh
workspace_owner_fixture_config
base=(docker compose --env-file "$work/empty.env" --project-name "$project" -f compose.yaml -f "$work/workspace-owner.fixture.yaml")
overlay=(docker compose --env-file "$work/empty.env" --project-name "$project" -f compose.yaml -f compose.messenger.yaml -f compose.voice-spike.yaml -f "$work/fixture-caps.yaml" -f "$work/workspace-owner.fixture.yaml")
# Do not accept arbitrary compose flags or files through the test invocation.
if [[ -n "$nat_mode" ]]; then
  overlay+=(-f deploy/load/messenger-media-nat.overlay.yaml)
  source deploy/load/messenger-media-nat-setup.sh
fi

cleanup(){
  code=$?
  trap - EXIT INT TERM
  if [[ -n "${sampler:-}" ]]; then kill "$sampler" 2>/dev/null || true; wait "$sampler" 2>/dev/null || true; fi
  if [[ -n "$nat_mode" ]]; then nat_cleanup_links || code=1; fi
  # Only remove the unique, synthetic Compose project we created.
  if ! "${overlay[@]}" down -v --remove-orphans >/dev/null 2>&1; then
    "${base[@]}" down -v --remove-orphans >/dev/null 2>&1 || code=1
  fi
  remains="$(docker container ls -aq --filter "label=com.docker.compose.project=$project")" || code=1
  remains+="$(docker volume ls -q --filter "label=com.docker.compose.project=$project")" || code=1
  remains+="$(docker network ls -q --filter "label=com.docker.compose.project=$project")" || code=1
  if [[ -n "$remains" ]]; then echo "Fixture project cleanup incomplete" >&2; code=1; fi
  rm -f -- "$work/empty.env" "$work/ed25519.pem" "$work/voice.yaml" "$work/caddy.log" "$work/stats.log" "$work/fixture-caps.yaml" "$work/workspace-owner.fixture.yaml" "$work/service.log" "$work/voice-fixture-messenger"
  if [[ -n "$nat_mode" ]]; then
    # Remove only explicitly created CA files and the isolated NSS profile.
    rm -f -- "$work/ca.key" "$work/ca.crt" "$work/ca.srl" "$work/turn.csr" "$work/turn.key" "$work/turn.crt" "$work/turn.ext"
    if [[ -d "$work/browser-home" ]]; then
      if [[ "$work" =~ ^/tmp/phara-media-ci\.[A-Za-z0-9]{8}$ && ! -L "$work" && ! -L "$work/browser-home" ]]; then rm -rf -- "$work/browser-home" || code=1; else code=1; fi
    fi
  fi
  rmdir -- "$work/empty-releases" "$work" || true
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Preserve the historical hosted synthetic 2/8 media matrix without allowing
# the actual production executable to construct broad voice. Compile exactly
# this isolated source with an explicit fixture-only tag and mount only here.
docker run --rm --cap-drop=ALL --security-opt no-new-privileges --user "$(id -u):$(id -g)" -e HOME=/tmp -e GOPATH=/tmp/go -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod -e CGO_ENABLED=0 -v "$GITHUB_WORKSPACE:/src:ro" -v "$work:/out" -w /src \
  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go build -trimpath -tags phara_voice_legacy_media_fixture -o /out/voice-fixture-messenger ./cmd/phara-messenger
[[ -x $PHARA_MEDIA_LEGACY_BINARY && ! -L $PHARA_MEDIA_LEGACY_BINARY ]]
unset PHARA_SMTP_ADDRESS PHARA_SMTP_FROM PHARA_SMTP_USER PHARA_SMTP_PASSWORD PHARA_OPENAI_API_KEY
unset PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_ID PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_UNTIL
unset PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_ID PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_UNTIL
export PHARA_IMAGE=phara:ci PHARA_SITE=http://127.0.0.1 PHARA_BASE_URL=http://127.0.0.1:19081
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
export PHARA_VOICE_SFU_KEY="fixture$(openssl rand -hex 12)" PHARA_VOICE_SFU_SECRET="$(openssl rand -hex 32)"
export PHARA_VOICE_SPIKE_CONFIG="$work/voice.yaml"
voice_template=deploy/livekit-voice-spike.example.yaml
if [[ -n "$nat_mode" ]]; then
  voice_template=deploy/load/messenger-media-nat.livekit.yaml
  # Ephemeral test CA, no host trust modifications or certificate bypass.
  umask 077
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=Phara-fixture-CA -addext basicConstraints=critical,CA:TRUE -keyout "$work/ca.key" -out "$work/ca.crt" >/dev/null 2>&1
  openssl req -new -newkey rsa:2048 -nodes -subj /CN=turn.fixture.invalid -keyout "$work/turn.key" -out "$work/turn.csr" >/dev/null 2>&1
  printf '%s\n' 'subjectAltName=DNS:turn.fixture.invalid' 'basicConstraints=critical,CA:FALSE' 'extendedKeyUsage=serverAuth' > "$work/turn.ext"
  openssl x509 -req -in "$work/turn.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -CAcreateserial -days 1 -extfile "$work/turn.ext" -out "$work/turn.crt" >/dev/null 2>&1
  openssl verify -CAfile "$work/ca.crt" -verify_hostname turn.fixture.invalid "$work/turn.crt" >/dev/null
  chmod 644 "$work/turn.crt" "$work/turn.key"
  rm -f -- "$work/ca.key" "$work/turn.csr" "$work/ca.srl"
  export PHARA_MEDIA_NAT_CERT="$work/turn.crt" PHARA_MEDIA_NAT_KEY="$work/turn.key" PHARA_MEDIA_NAT_CA="$work/ca.crt"
  export PHARA_MEDIA_NAT_MODE="$nat_mode" PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-$HOME/.cache/ms-playwright}"
  export PHARA_MEDIA_NAT_HOME="$work/browser-home"
  mkdir -m 700 -p "$PHARA_MEDIA_NAT_HOME/.pki/nssdb"
  certutil -N --empty-password -d "sql:$PHARA_MEDIA_NAT_HOME/.pki/nssdb"
  certutil -A -n phara-fixture-ca -t 'C,,' -i "$work/ca.crt" -d "sql:$PHARA_MEDIA_NAT_HOME/.pki/nssdb"
  umask 022
fi
sed -e "s/REPLACE_SYNTHETIC_KEY/$PHARA_VOICE_SFU_KEY/g" -e "s/REPLACE_WITH_RANDOM_SYNTHETIC_SECRET_AT_LEAST_32_BYTES/$PHARA_VOICE_SFU_SECRET/g" "$voice_template" > "$work/voice.yaml"
chmod 644 "$work/voice.yaml" # parent directory mode 700; isolated container can read mounted file
# Pinned overlay publishes no SFU ports; the test process enters only the
# exact verified internal SFU namespace, then drops all privilege.
# Explicit disposable-only exact grouped approval; no live Compose change.
"${base[@]}" up -d --wait --wait-timeout 90 postgres
workspace_owner_fixture_bootstrap
"${base[@]}" run --rm --no-deps -e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 -e PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675 -e PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01 -e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02 -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df migrate
workspace_owner_fixture_provision_platform
"${base[@]}" up -d postgres migrate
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
"${overlay[@]}" run --rm --no-deps -e PHARA_MESSENGER_M010_APPROVAL=548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec -e PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882 -e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd messenger-migrate
"${overlay[@]}" up -d --wait --wait-timeout 90
sfu="$("${overlay[@]}" ps -q livekit)"
gateway="$("${overlay[@]}" ps -q caddy)"
messenger="$("${overlay[@]}" ps -q messenger)"
for id in "$sfu" "$gateway" "$messenger"; do [[ "$id" =~ ^[0-9a-f]{64}$ ]]; done
# Select only topology fields; full Docker inspect contains synthetic secrets.
container_view='{"id":{{json .Id}},"project":{{json (index .Config.Labels "com.docker.compose.project")}},"service":{{json (index .Config.Labels "com.docker.compose.service")}},"running":{{json .State.Running}},"pid":{{json .State.Pid}},"privileged":{{json .HostConfig.Privileged}},"networkMode":{{json .HostConfig.NetworkMode}},"portBindings":{{json .HostConfig.PortBindings}},"ports":{{json .NetworkSettings.Ports}},"networks":{{json .NetworkSettings.Networks}}}'
network_view='{"name":{{json .Name}},"project":{{json (index .Labels "com.docker.compose.project")}},"network":{{json (index .Labels "com.docker.compose.network")}},"internal":{{json .Internal}},"driver":{{json .Driver}},"subnets":{{json .IPAM.Config}},"containers":{{json .Containers}}}'
if [[ -n "$nat_mode" ]]; then
  router="$("${overlay[@]}" ps -q nat-router)"; client="$("${overlay[@]}" ps -q nat-client)"
  [[ "$router" =~ ^[0-9a-f]{64}$ && "$client" =~ ^[0-9a-f]{64}$ ]]
  topology="$(docker inspect -f "$container_view" "$sfu" "$gateway" "$messenger" "$router" "$client"; docker network inspect -f "$network_view" "$project"_voice-control "$project"_voice-media)"
  verified="$(printf '%s\n' "$topology" | node deploy/load/messenger-media-nat-topology.mjs "$project")"
  read -r sfu_pid router_pid client_pid sfu_ip_a extra <<< "$verified"
  [[ -z "${extra:-}" ]]; nat_setup
  target_pid="$client_pid"; PHARA_MEDIA_CADDY_IP=198.18.0.1; sfu_ip_b=198.18.0.2
else
topology="$(
  docker inspect -f "$container_view" "$sfu" "$gateway" "$messenger"
  docker network inspect -f "$network_view" "$project"_voice-control "$project"_voice-media
)"
verified="$(printf '%s\n' "$topology" | node deploy/load/messenger-media-topology.mjs "$project")"
# These are only internal handoff variables, never echoed to CI.
read -r sfu_pid PHARA_MEDIA_CADDY_IP sfu_ip_a sfu_ip_b extra <<< "$verified"
[[ -z "${extra:-}" && "$sfu_pid" =~ ^[1-9][0-9]+$ ]]
[[ "$(docker inspect -f '{{.State.Pid}}' "$sfu")" == "$sfu_pid" ]]
PHARA_MEDIA_HOST_NETNS="$(readlink /proc/self/ns/net)"
PHARA_MEDIA_EXPECTED_NETNS="$(/usr/bin/sudo -n /usr/bin/readlink "/proc/$sfu_pid/ns/net")"
[[ "$PHARA_MEDIA_HOST_NETNS" =~ ^net:\[[0-9]+\]$ && "$PHARA_MEDIA_EXPECTED_NETNS" =~ ^net:\[[0-9]+\]$ && "$PHARA_MEDIA_HOST_NETNS" != "$PHARA_MEDIA_EXPECTED_NETNS" ]]
target_pid="$sfu_pid"
fi
PHARA_MEDIA_NETNS_UID="$(id -u)" PHARA_MEDIA_NETNS_GID="$(id -g)"
[[ "$PHARA_MEDIA_NETNS_UID" =~ ^[1-9][0-9]*$ && "$PHARA_MEDIA_NETNS_GID" =~ ^[1-9][0-9]*$ ]]
PHARA_MEDIA_NETNS_IPS="$sfu_ip_a $sfu_ip_b"
if [[ -n "$nat_mode" ]]; then PHARA_MEDIA_NETNS_IPS=198.18.0.2; fi
export PHARA_MEDIA_CADDY_IP PHARA_MEDIA_HOST_NETNS PHARA_MEDIA_EXPECTED_NETNS PHARA_MEDIA_NETNS_UID PHARA_MEDIA_NETNS_GID PHARA_MEDIA_NETNS_IPS
node_bin="$(command -v node)"
setpriv_bin=/usr/bin/setpriv
nsenter_bin=/usr/bin/nsenter
[[ "$node_bin" == /* && -x "$setpriv_bin" && -x "$nsenter_bin" ]]
# Never elevate an executable resolved from a checkout-controlled PATH.
for binary in /usr/bin/sudo /usr/bin/readlink "$setpriv_bin" "$nsenter_bin"; do
  [[ "$(stat -c %u "$binary")" == 0 && "$(stat -c %a "$binary")" =~ ^[0-7]*[0145][0145]$ ]]
done
sql(){ "${overlay[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$1"; }
tokens=()
# Include one additional authenticated but nonmember outsider.
for i in $(seq 1 "$((peers+1))"); do
  account="$(sql "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('voice-media-fixture-$i@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")"
  [[ "$account" =~ ^[0-9]+$ ]]
  token="$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')"
  digest="$(printf %s "$token" | openssl dgst -sha256 -r | cut -d' ' -f1)"
  sql "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$digest','hex'),$account,clock_timestamp()+interval '1 hour',false)" >/dev/null
  tokens+=("$token")
done
export PHARA_MEDIA_TOKENS_JSON="$(printf '%s\n' "${tokens[@]}" | node --input-type=module -e 'let s="";for await(const c of process.stdin)s+=c;process.stdout.write(JSON.stringify(s.trim().split("\n")))')"
export PHARA_MEDIA_PEERS="$peers" PHARA_MEDIA_MODE="$mode" PHARA_MEDIA_SECONDS="$seconds" PHARA_MEDIA_FORCE_RELAY="$relay"
export PHARA_MEDIA_TEST_URL=http://127.0.0.1:19081
# Collect only metrics, no process command lines/env or participant tokens.
(
  while true; do
    printf '%s ' "$(date -u +%FT%TZ)"
    docker stats --no-stream --format '{{.CPUPerc}} {{.MemUsage}} {{.NetIO}}' "$sfu" || break
    sleep 1
  done
) > "$work/stats.log" &
sampler=$!
set +e
# Enter ONLY this container's network namespace, never its mount/PID or
# host namespace. The unprivileged process rechecks namespace/interface/routes
# and zero capabilities before opening its fixed gateway bridge or Chromium.
timeout --signal=TERM --kill-after=15s 5m /usr/bin/sudo -n \
  --preserve-env=HOME,GITHUB_ACTIONS,RUNNER_ENVIRONMENT,PHARA_MEDIA_COMPOSE_FIXTURE,PHARA_MEDIA_TEST_URL,PHARA_MEDIA_PEERS,PHARA_MEDIA_MODE,PHARA_MEDIA_SECONDS,PHARA_MEDIA_FORCE_RELAY,PHARA_MEDIA_TOKENS_JSON,PHARA_MEDIA_CADDY_IP,PHARA_MEDIA_HOST_NETNS,PHARA_MEDIA_EXPECTED_NETNS,PHARA_MEDIA_NETNS_UID,PHARA_MEDIA_NETNS_GID,PHARA_MEDIA_NETNS_IPS,PHARA_MEDIA_NAT_MODE,PHARA_MEDIA_NAT_CA,PHARA_MEDIA_NAT_HOME,PLAYWRIGHT_BROWSERS_PATH \
  "$nsenter_bin" --target "$target_pid" --net -- "$setpriv_bin" --reuid "$PHARA_MEDIA_NETNS_UID" --regid "$PHARA_MEDIA_NETNS_GID" \
  --clear-groups --bounding-set=-all --inh-caps=-all --ambient-caps=-all --no-new-privs -- "$node_bin" deploy/load/messenger-media-netns.mjs
test_code=$?
set -e
kill "$sampler" 2>/dev/null || true; wait "$sampler" 2>/dev/null || true; sampler=
# Verify no credential/query leaks in actual Caddy log without printing it.
secret_match=0
"${overlay[@]}" logs --no-color caddy > "$work/caddy.log"
if grep -Eq 'access_token=|phara_client_id=|join_request=|sid=' "$work/caddy.log"; then echo 'Sensitive signalling query was logged' >&2; test_code=1; fi
for token in "${tokens[@]}"; do
  if grep -Fq -- "$token" "$work/caddy.log"; then echo 'Synthetic cookie was logged' >&2; test_code=1; secret_match=1; fi
done
"${overlay[@]}" logs --no-color messenger platform livekit > "$work/service.log"
# Summarize only fixed SFU warning categories; never print any log line,
# participant ID, IP address, candidate, signalling/SDP or credential.
python3 -I - "$work/service.log" <<'PYTHON'
import json, sys
patterns = {
    "participant_without_connection": "removing participant without connection",
    "external_ip_lookup": "failed to get external ip",
    "peer_connection": "failed to create peer connection",
    "offer": "failed to process offer",
    "candidate": "failed to add ice candidate",
    "join_request": "failed to parse join request",
    "ice_failure": "ice connection failed",
    "dtls": "dtls",
    "turn": "turn",
    "turn_permission_admin_prohibited": "permission request administratively prohibited",
    "turn_permission_denied": "permission denied for client",
    "turn_no_permission_added": "no permission added",
    "turn_allocate_failed": "failed to allocate",
    "signal_failure": "failed to send signal",
}
counts = {key: 0 for key in patterns}
with open(sys.argv[1], encoding="utf-8", errors="replace") as stream:
    for line in stream:
        if not line.split("|", 1)[0].strip().lower().startswith("livekit"):
            continue
        lowered = line.lower()
        for key, pattern in patterns.items():
            if pattern in lowered:
                counts[key] = min(10000, counts[key] + 1)
print("MESSENGER_MEDIA_SFU_WARNINGS " + json.dumps(counts, separators=(",", ":"), sort_keys=True))
PYTHON

if grep -Eq 'eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+' "$work/caddy.log" "$work/service.log"; then echo "JWT-like credential was logged" >&2; test_code=1; fi
for token in "${tokens[@]}" "$PHARA_VOICE_SFU_SECRET" "$PHARA_GATEWAY_KEY"; do if grep -Fq -- "$token" "$work/caddy.log" "$work/service.log"; then echo "Synthetic secret was logged" >&2; test_code=1; secret_match=1; fi; done
if [[ "$secret_match" == 1 ]]; then
  # Preserve exact fail-closed scanner above; report only fixed match locations.
  python3 -I deploy/load/messenger-media-log-diagnostic.py "$work/caddy.log" "$work/service.log"
fi
unset PHARA_MEDIA_TOKENS_JSON
echo 'SFU resource observations (UTC CPU% memory usage/limit network I/O; no credentials)'
cat "$work/stats.log"
exit "$test_code"
