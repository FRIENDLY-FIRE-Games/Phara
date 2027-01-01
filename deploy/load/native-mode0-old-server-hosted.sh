#!/usr/bin/env bash
# Exact old deployment, synthetic fresh accounts only. Runs on isolated hosted Linux.
set -euo pipefail
[[ "$GITHUB_ACTIONS" == true && "$RUNNER_ENVIRONMENT" == github-hosted && "$PHARA_MODE0_OLD_FIXTURE" == 1 && "$PHARA_BUNDLED_UI" == 0 ]]
root=$(cd "$(dirname "$0")/../.." && pwd -P)
old=$(realpath "$root/old-server")
[[ "$old" == "$root/old-server" && "$(git -C "$old" rev-parse HEAD)" == e18d3d6276430d857f4da5ea544a117c699c8311bf9115a0125b35cc63cd0e06 && "$(git -C "$old" rev-parse HEAD^{tree})" == 97ed414a90c7273bcfd789340a3e2c0f3bfe95cabf8e61de7ec23ff347b94dce ]]
cd "$old"
export PHARA_MODE0_NEW_ROOT="$root" PHARA_PLATFORM_COMPOSE_FIXTURE=1
# Exact proven old fixture provisioning, preserve original guards/cleanup.
script=$(mktemp)
trap 'rm -f -- "$script"' EXIT
python3 - "$script" <<'PY'
from pathlib import Path
import sys
s=Path('deploy/load/platform-compose.sh').read_text()
cut='timeout --signal=TERM --kill-after=5s 45s bash deploy/load/messenger-attachment-volume-preflight.sh'
assert s.count(cut)==1
s=s.split(cut)[0]
old='PHARA_SITE=http://127.0.0.1 PHARA_BASE_URL=http://127.0.0.1:19081'
assert s.count(old)==1
s=s.replace(old,'PHARA_SITE=https://localhost PHARA_BASE_URL=https://localhost:19443')
s+=r'''
workspace_owner_fixture_db
owner(){ "${base[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara -c "$1"; }
writer(){ "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_DB_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger -c "$1"; }
[[ $(owner "SELECT max(version) FROM phara_schema_migrations") == 72 ]]
[[ $(writer "SELECT max(version) FROM messenger_schema_migrations") == 11 ]]
[[ $(owner "SELECT count(*) FROM phara_accounts") == 0 ]]
account=$(owner "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('native-mode0-fixture@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")
[[ "$account" =~ ^[1-9][0-9]*$ ]]
token=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')
digest=$(printf %s "$token" | openssl dgst -sha256 -r | cut -d' ' -f1)
owner "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$digest','hex'),$account,clock_timestamp()+interval '1 hour',false)" >/dev/null
# Caddy's isolated CA, not a bypass. No host/global trust changes.
caddy=$("${overlay[@]}" ps -q caddy)
[[ "$caddy" =~ ^[a-f0-9]{64}$ && "$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}' "$caddy")" == phara:caddy ]]
extra="$work/native-test";mkdir -m 700 "$extra"
for _ in $(seq 1 30);do
  if docker cp "$caddy:/data/caddy/pki/authorities/local/root.crt" "$extra/ca.pem" 2>/dev/null;then break;fi
  sleep 1
done
test -s "$extra/ca.pem"
origin=https://localhost:19443
# Use explicit loopback localhost SNI (IP literals omit SNI in several TLS clients).
# Never bypass chain or hostname verification. Report only anonymous discovery
# status/content-type/verification and public fixture TLS diagnostic on failure.
echo "MODE0_HTTPS_STAGE exact old services healthy; waiting for certified localhost discovery"
remote=(curl --noproxy '*' --resolve localhost:19443:127.0.0.1 --cacert "$extra/ca.pem" --connect-timeout 2 --max-time 5)
ready=0
for _ in $(seq 1 30);do
  if result=$("${remote[@]}" --silent --show-error --output "$extra/discovery.json" --write-out '%{http_code} %{content_type} %{ssl_verify_result}' "$origin/api/client-info" 2>"$extra/curl-error");then
    if [[ "$result" =~ ^200[[:space:]]application/json.*[[:space:]]0$ ]] && test -s "$extra/discovery.json";then ready=1;break;fi
  fi
  sleep 1
done
if [[ "$ready" != 1 ]];then
  echo "MODE0_HTTPS_DISCOVERY_FAILED status/type/verify: ${result:-unavailable}" >&2
  cat "$extra/curl-error" >&2
  timeout 8s openssl s_client -connect 127.0.0.1:19443 -servername localhost -verify_hostname localhost -verify_return_error -CAfile "$extra/ca.pem" -brief </dev/null >&2 || true
  "${overlay[@]}" logs --tail 30 caddy >&2 || true
  exit 1
fi
echo "MODE0_HTTPS_STAGE verified anonymous discovery $result"
python3 - "$extra/discovery.json" <<'JSONCHECK'
import json,sys
with open(sys.argv[1]) as f:r=json.load(f)
assert r["product"]=="phara" and r["protocolVersion"]==1
JSONCHECK
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' "$origin/api/messenger/session") == 401 ]]
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' -b "__Host-phara_session=$token" "$origin/api/messenger/session") == 200 ]]
export PHARA_MODE0_ORIGIN="$origin" PHARA_MODE0_ACCOUNT="$account" PHARA_MODE0_TOKEN="$token" PHARA_MODE0_SCOPE="$PHARA_PLATFORM_SCOPE"
export PHARA_MODE0_APP_SHA256=$("${remote[@]}" -fsS "$origin/app.js" | sha256sum | cut -d' ' -f1)
export PHARA_MODE0_MESSENGER_SHA256=$("${remote[@]}" -fsS "$origin/messenger/app.js" | sha256sum | cut -d' ' -f1)
# Chromium's local NSS trust store and Node standard CA path only, per synthetic fixture.
mkdir -m 700 "$extra/home";mkdir -p "$extra/home/.pki/nssdb"
certutil -N -d "sql:$extra/home/.pki/nssdb" --empty-password
certutil -A -d "sql:$extra/home/.pki/nssdb" -n phara-disposable-old-fixture -t 'C,,' -i "$extra/ca.pem"
HOME="$extra/home" NODE_EXTRA_CA_CERTS="$extra/ca.pem" NODE_OPTIONS=--dns-result-order=ipv4first NO_PROXY=localhost,127.0.0.1 timeout --signal=TERM --kill-after=5s 160s xvfb-run -a node "$PHARA_MODE0_NEW_ROOT/clients/desktop/remote-mode0-old-server-review.cjs"
owner "DELETE FROM phara_web_sessions WHERE token_hash=decode('$digest','hex')" >/dev/null
unset PHARA_MODE0_TOKEN
# Cleanup only the known temporary fixture materials; the outer exact compose cleanup handles volumes.
rm -rf -- "$extra"
echo 'PASS exact registered old72/11 actual app/platform/Messenger HTTPS remote mode0 compatibility'
'''
# Ensure extra scratch is cleaned by original guarded cleanup on failure too.
needle='rm -f -- "$work/ed25519.pem" "$work/workspace-owner.fixture.yaml"'
assert s.count(needle)==1
s=s.replace(needle,'rm -rf -- "$work/native-test"\n  '+needle)
Path(sys.argv[1]).write_text(s)
PY
bash -n "$script"
bash "$script"
