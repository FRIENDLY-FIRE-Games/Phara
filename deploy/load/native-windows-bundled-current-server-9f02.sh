#!/usr/bin/env bash
# Disposable hosted Linux only. Official current backend image, synthetic data
# and exact bundle inputs. Windows DPAPI proof is a distinct hosted Windows job.
set -euo pipefail
[[ "$GITHUB_ACTIONS" == true && "$RUNNER_ENVIRONMENT" == github-hosted && "$PHARA_MODE1_CURRENT_FIXTURE" == 1 && "$PHARA_BUNDLED_UI" == 1 ]]
root=$(cd "$(dirname "$0")/../.." && pwd -P)
server=$(realpath "$root/server-under-test")
[[ "$server" == "$root/server-under-test" && "$(git -C "$server" rev-parse HEAD)" == 9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c && "$(git -C "$server" rev-parse HEAD^{tree})" == 447437cb5eb8c2c9c35f3ef5460ddd14a78dcc3322c266ffb10649422b7c9435 ]]
case "$(docker image inspect --format '{{.Id}}' phara:ci)" in sha256:9fcf9a58f058637a73b7b83d4c32a5b2f6349ad92975c19a0f9d7fe9fe439597|sha256:5c12a4429fd8f33cfd60d80af16c5e33f050c6d5fe86660962cca7cc9ecd9828) ;; *) exit 1;; esac
cd "$server"
export PHARA_MODE1_ROOT="$root" PHARA_PLATFORM_COMPOSE_FIXTURE=1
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
[[ $(owner "SELECT max(version) FROM phara_schema_migrations") == 74 ]]
[[ $(writer "SELECT max(version) FROM messenger_schema_migrations") == 13 ]]
[[ $(owner "SELECT count(*) FROM phara_accounts") == 0 ]]
operator=$(owner "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('cache-owner@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")
account=$(owner "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('cache-reader@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")
space=$(owner "INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic cache space',$operator) RETURNING id")
team=$(owner "INSERT INTO phara_teams(name) VALUES('Synthetic reader team') RETURNING id")
[[ "$operator" =~ ^[1-9][0-9]*$ && "$account" =~ ^[1-9][0-9]*$ && "$space" =~ ^[1-9][0-9]*$ && "$team" =~ ^[1-9][0-9]*$ ]]
owner "INSERT INTO phara_team_members(team_id,account_id) VALUES($team,$account); INSERT INTO phara_space_domains VALUES($space,'example.invalid'); INSERT INTO phara_space_teams VALUES($space,$team,'reader'); INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES($account,ARRAY['overview','documents','tasks'],ARRAY[$space]::bigint[]); INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES($space,'CACHE',1,false);" >/dev/null
status=$(owner "INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES($space,'Todo',1,true,false) RETURNING id")
[[ "$status" =~ ^[1-9][0-9]*$ ]]
task=$(owner "INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES($space,1,$status,'Synthetic current cache task',1,$operator) RETURNING id")
[[ "$task" =~ ^[1-9][0-9]*$ ]]
owner "INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) VALUES($task,1,'Synthetic current cache task',$status,'Todo',$operator,clock_timestamp())" >/dev/null
# Multiple unchanged authorized rows make a changed-row delta smaller than a
# complete page. The old pinned 9f02 server still sends a full 200; an updated
# exact server compatibility workflow can explicitly require the delta marker.
owner "INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) SELECT $space,n,$status,repeat('Unchanged synthetic row ',3)||n,1,$operator FROM generate_series(2,9) n; INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT id,version,title,status_id,'Todo',author_id,clock_timestamp() FROM phara_tasks WHERE space_id=$space AND id<>$task; UPDATE phara_task_spaces SET last_number=9 WHERE space_id=$space;" >/dev/null
token=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')
digest=$(printf %s "$token" | openssl dgst -sha256 -r | cut -d' ' -f1)
owner "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$digest','hex'),$account,clock_timestamp()+interval '1 hour',false)" >/dev/null
caddy=$("${overlay[@]}" ps -q caddy)
[[ "$caddy" =~ ^[a-f0-9]{64}$ && "$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}' "$caddy")" == phara:caddy ]]
extra="$work/native-test";mkdir -m 700 "$extra"
for _ in $(seq 1 30);do
  if docker cp "$caddy:/data/caddy/pki/authorities/local/root.crt" "$extra/ca.pem" 2>/dev/null;then break;fi
  sleep 1
done
test -s "$extra/ca.pem"
origin=https://localhost:19443
remote=(curl --noproxy '*' --resolve localhost:19443:127.0.0.1 --cacert "$extra/ca.pem" --connect-timeout 2 --max-time 5)
ready=0
for _ in $(seq 1 30);do
  if result=$("${remote[@]}" --silent --show-error --output "$extra/discovery.json" --write-out '%{http_code} %{content_type} %{ssl_verify_result}' "$origin/api/client-info" 2>"$extra/curl-error");then
    if [[ "$result" =~ ^200[[:space:]]application/json.*[[:space:]]0$ ]] && test -s "$extra/discovery.json";then ready=1;break;fi
  fi
  sleep 1
done
[[ "$ready" == 1 ]]
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' "$origin/api/messenger/session") == 401 ]]
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' -b "__Host-phara_session=$token" "$origin/api/messenger/session") == 200 ]]
export PHARA_MODE1_ORIGIN="$origin" PHARA_MODE1_ACCOUNT="$account" PHARA_MODE1_TOKEN="$token" PHARA_MODE1_SCOPE="$PHARA_PLATFORM_SCOPE" PHARA_MODE1_SPACE="$space" PHARA_MODE1_TASK="$task" PHARA_MODE1_EXTRA="$extra" PHARA_MODE1_TEST_KEY=$(openssl rand -hex 32)
mkdir -m 700 "$extra/home" "$extra/broker";mkdir -p "$extra/home/.pki/nssdb"
certutil -N -d "sql:$extra/home/.pki/nssdb" --empty-password
certutil -A -d "sql:$extra/home/.pki/nssdb" -n phara-disposable-current-fixture -t 'C,,' -i "$extra/ca.pem"
fixture_env=(env HOME="$extra/home" NODE_EXTRA_CA_CERTS="$extra/ca.pem" NODE_OPTIONS=--dns-result-order=ipv4first NO_PROXY=localhost,127.0.0.1)
# UI is the exact current candidate bundled assets but Linux Electron has no
# Windows bridge. Actual packaged Windows DPAPI acceptance is independent.
timeout --signal=TERM --kill-after=5s 160s "${fixture_env[@]}" xvfb-run -a node "$PHARA_MODE1_ROOT/clients/desktop/bundled-current-server-compat.cjs" ui
# Different Node processes and same temporary test encryption provider/key.
# Real current server authorizes or denies the actual selected account.
for phase in initial restart;do timeout 30s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/clients/desktop/bundled-current-server-compat.cjs" "$phase";done
owner "UPDATE phara_tasks SET title='Synthetic changed cache task',version=2 WHERE id=$task; INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) VALUES($task,2,'Synthetic changed cache task',$status,'Todo',$operator,clock_timestamp());" >/dev/null
timeout 30s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/clients/desktop/bundled-current-server-compat.cjs" changed
owner "DELETE FROM phara_team_members WHERE team_id=$team AND account_id=$account" >/dev/null
timeout 30s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/clients/desktop/bundled-current-server-compat.cjs" revoked
owner "DELETE FROM phara_web_sessions WHERE token_hash=decode('$digest','hex')" >/dev/null
unset PHARA_MODE1_TOKEN PHARA_MODE1_TEST_KEY
echo 'PASS actual official 9f02 74/13 backend, bundled transport, authorized cache 200/304 across process restart, change and revoke'
'''
needle='rm -f -- "$work/ed25519.pem" "$work/workspace-owner.fixture.yaml"'
assert s.count(needle)==1
s=s.replace(needle,'rm -rf -- "$work/native-test"\n  '+needle)
Path(sys.argv[1]).write_text(s)
PY
bash -n "$script"
bash "$script"
