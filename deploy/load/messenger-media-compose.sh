#!/usr/bin/env bash
# Explicit isolated Linux CI only. No VPS, real user accounts, cloud SFU, external
# signalling ports, device access or production secrets. Never auto-dispatch.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${PHARA_MEDIA_COMPOSE_FIXTURE:-}" == 1 ]] || { echo 'Explicit isolated media fixture required' >&2; exit 2; }
[[ "$(uname -s)" == Linux ]] || { echo 'Linux Docker fixture required' >&2; exit 2; }
# Refuse inherited remote Docker or context access. The runner must already
# provide a local isolated Docker daemon; no install, UAC, or daemon changes.
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]] || { echo 'Refusing remote Docker' >&2; exit 2; }
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]] || { echo 'Refusing nondefault Docker context' >&2; exit 2; }
command -v docker >/dev/null && command -v openssl >/dev/null && command -v node >/dev/null && command -v timeout >/dev/null
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]] || { echo 'Nonlocal Docker context' >&2; exit 2; }
free_kib=$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo)
[[ "$free_kib" =~ ^[0-9]+$ && "$free_kib" -ge 4194304 ]] || { echo 'At least 4 GiB available on isolated runner required' >&2; exit 2; }
peers="${PHARA_MEDIA_PEERS:-2}"
mode="${PHARA_MEDIA_MODE:-audio}"
seconds="${PHARA_MEDIA_SECONDS:-10}"
relay="${PHARA_MEDIA_FORCE_RELAY:-0}"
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
work="$(mktemp -d)"
chmod 700 "$work"
: > "$work/empty.env"
mkdir -m 700 "$work/empty-releases"
export PHARA_MEDIA_EMPTY_RELEASES="$work/empty-releases"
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
  platform:
    cpus: 0.5
    mem_limit: 256m
  caddy:
    cpus: 0.25
    mem_limit: 128m
YAML
base=(docker compose --env-file "$work/empty.env" --project-name "$project" -f compose.yaml)
overlay=(docker compose --env-file "$work/empty.env" --project-name "$project" -f compose.yaml -f compose.messenger.yaml -f compose.voice-spike.yaml -f "$work/fixture-caps.yaml")
# Do not accept arbitrary compose flags or files through the test invocation.

cleanup(){
  code=$?
  trap - EXIT INT TERM
  if [[ -n "${sampler:-}" ]]; then kill "$sampler" 2>/dev/null || true; wait "$sampler" 2>/dev/null || true; fi
  # Only remove the unique, synthetic Compose project we created.
  if ! "${overlay[@]}" down -v --remove-orphans >/dev/null 2>&1; then
    "${base[@]}" down -v --remove-orphans >/dev/null 2>&1 || code=1
  fi
  remains="$(docker container ls -aq --filter "label=com.docker.compose.project=$project")" || code=1
  remains+="$(docker volume ls -q --filter "label=com.docker.compose.project=$project")" || code=1
  remains+="$(docker network ls -q --filter "label=com.docker.compose.project=$project")" || code=1
  if [[ -n "$remains" ]]; then echo "Fixture project cleanup incomplete" >&2; code=1; fi
  rm -f -- "$work/empty.env" "$work/ed25519.pem" "$work/voice.yaml" "$work/caddy.log" "$work/stats.log" "$work/fixture-caps.yaml" "$work/service.log"
  rmdir -- "$work/empty-releases" "$work" || true
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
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
sed -e "s/REPLACE_SYNTHETIC_KEY/$PHARA_VOICE_SFU_KEY/g" -e "s/REPLACE_WITH_RANDOM_SYNTHETIC_SECRET_AT_LEAST_32_BYTES/$PHARA_VOICE_SFU_SECRET/g" deploy/livekit-voice-spike.example.yaml > "$work/voice.yaml"
chmod 644 "$work/voice.yaml" # parent directory mode 700; isolated container can read mounted file
# Existing pinned overlay enforces loopback media ports, 2 CPU / 512 MiB SFU,
# and private signalling 7880. Never publish 7880, never expose host firewall.
"${base[@]}" up -d postgres migrate
"${base[@]}" wait migrate
export PHARA_PLATFORM_SCOPE="$("${base[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-platform migrate scope | tail -1 | tr -d '\r')"
[[ "$PHARA_PLATFORM_SCOPE" =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
"${overlay[@]}" config -q
"${overlay[@]}" up -d --wait --wait-timeout 90
sfu="$("${overlay[@]}" ps -q livekit)"
[[ -n "$sfu" ]]
bindings="$(docker inspect -f '{{json .HostConfig.PortBindings}}' "$sfu")"
# Verify exact actual container bindings, not only file contents.
BINDINGS="$bindings" node --input-type=module -e 'const p=JSON.parse(process.env.BINDINGS),expect={"7881/tcp":"7881","7882/udp":"7882","3478/udp":"3478"};if(JSON.stringify(Object.keys(p).sort())!==JSON.stringify(Object.keys(expect).sort()))process.exit(1);for(const [k,v] of Object.entries(expect))if(p[k]?.length!==1||p[k][0].HostIp!=="127.0.0.1"||p[k][0].HostPort!==v)process.exit(1)'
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
node deploy/load/messenger-turn-deny.mjs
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
timeout --signal=TERM --kill-after=15s 5m node deploy/load/messenger-media-gateway.mjs
test_code=$?
set -e
kill "$sampler" 2>/dev/null || true; wait "$sampler" 2>/dev/null || true; sampler=
# Verify no credential/query leaks in actual Caddy log without printing it.
"${overlay[@]}" logs --no-color caddy > "$work/caddy.log"
if grep -Eq 'access_token=|phara_client_id=|join_request=|sid=' "$work/caddy.log"; then echo 'Sensitive signalling query was logged' >&2; test_code=1; fi
for token in "${tokens[@]}"; do
  if grep -Fq "$token" "$work/caddy.log"; then echo 'Synthetic cookie was logged' >&2; test_code=1; fi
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
for token in "${tokens[@]}" "$PHARA_VOICE_SFU_SECRET" "$PHARA_GATEWAY_KEY"; do if grep -Fq "$token" "$work/caddy.log" "$work/service.log"; then echo "Synthetic secret was logged" >&2; test_code=1; fi; done
unset PHARA_MEDIA_TOKENS_JSON
echo 'SFU resource observations (UTC CPU% memory usage/limit network I/O; no credentials)'
cat "$work/stats.log"
exit "$test_code"
