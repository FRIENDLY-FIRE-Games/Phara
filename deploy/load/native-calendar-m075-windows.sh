#!/usr/bin/env bash
# Disposable hosted Linux only. Official actually deployed successor image and
# synthetic fresh data. Windows DPAPI / Android Keystore are separately proven
# by their ordinary packaged provider tests. Platform-specific runner is fixed.
set -euo pipefail
[[ "$GITHUB_ACTIONS" == true && "$RUNNER_ENVIRONMENT" == github-hosted && "$PHARA_MODE1_CURRENT_FIXTURE" == 1 && "$PHARA_BUNDLED_UI" == 1 && "$PHARA_MODE1_EXPECT_DELTA" == 1 && "$#" == 1 ]]
case "$1" in windows|android) export PHARA_MODE1_PLATFORM="$1";; *) exit 2;; esac
export PHARA_MODE1_EXPECT_DISCUSSIONS=${PHARA_MODE1_EXPECT_DISCUSSIONS:-0}
case "$PHARA_MODE1_EXPECT_DISCUSSIONS" in 0) ;; 1) [[ "$PHARA_MODE1_PLATFORM" == windows ]];; *) exit 2;; esac
root=$(cd "$(dirname "$0")/../.." && pwd -P)
server=$(realpath "$root/server-under-test")
pin=$(node "$root/clients/release/native-calendar-m075-fixture-server.cjs")
field(){ jq -er --arg key "$1" '.[$key]' <<< "$pin"; }
source=$(field source);tree=$(field tree);config=$(field appConfigID);manifest=$(field appManifestID)
[[ "$server" == "$root/server-under-test" && "$(git -C "$server" rev-parse HEAD)" == "$source" && "$(git -C "$server" rev-parse HEAD^{tree})" == "$tree" ]]
if [[ "$PHARA_MODE1_EXPECT_DISCUSSIONS" == 1 ]]; then
  # Do not let the already proven historical server or a build-only image
  # stand in for the future actual deployed discussion-capable successor.
  [[ "$source" != ed4625f7241087312dcc606db9f1a3a976e0e2609631652a67f87aba6f217d8d ]]
  git -C "$root" merge-base --is-ancestor 25afbee8b8857799d5952983700ec1c7559c80d709dbc642e17c6fbd8ddde9bd "$source"
  test -f "$server/internal/messenger/discussion_page_cache.go"
fi
image=$(docker image inspect --format '{{.Id}}' phara:ci)
[[ "$image" == "$config" || "$image" == "$manifest" ]]
cd "$server"
[[ "${PHARA_MODE1_EXPECT_BOARD:-}" == 1 && $(jq -er '.schema.workspace' <<< "$pin") == 75 && $(jq -er '.schema.messenger' <<< "$pin") == 13 ]]
git -C "$root" merge-base --is-ancestor e85295970c0d34a220490d79a7c5c095db6e0d48109a014a2304857c4b26b532 "$source"
# Only the disposable read-only Board runtime; all collab/optional alert paths remain OFF.
export PHARA_VISUAL_BOARD_READ_ENABLED=1 PHARA_VISUAL_BOARD_COMMENTS_ENABLED=0 PHARA_VISUAL_BOARD_LIVE_ENABLED=0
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
[[ $(owner "SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,75)) FROM phara_schema_migrations") == t ]]
echo 'PASS exact ordinary Calendar workspace ledger 1..75'
[[ $(writer "SELECT max(version) FROM messenger_schema_migrations") == 13 ]]
[[ $(owner "SELECT count(*) FROM phara_accounts") == 0 ]]
operator=$(owner "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('cache-owner@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")
account=$(owner "INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES('cache-reader@example.invalid',decode('aa','hex'),clock_timestamp()) RETURNING id")
space=$(owner "INSERT INTO phara_spaces(name,owner_id) VALUES('Synthetic cache space',$operator) RETURNING id")
team=$(owner "INSERT INTO phara_teams(name) VALUES('Synthetic reader team') RETURNING id")
[[ "$operator" =~ ^[1-9][0-9]*$ && "$account" =~ ^[1-9][0-9]*$ && "$space" =~ ^[1-9][0-9]*$ && "$team" =~ ^[1-9][0-9]*$ ]]
editorTeam=$(owner "INSERT INTO phara_teams(name) VALUES('Synthetic editor team') RETURNING id")
[[ "$editorTeam" =~ ^[1-9][0-9]*$ ]]
owner "INSERT INTO phara_team_members(team_id,account_id) VALUES($editorTeam,$operator); INSERT INTO phara_space_teams VALUES($space,$editorTeam,'editor'); INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES($operator,ARRAY['overview','documents','tasks'],ARRAY[$space]::bigint[]);" >/dev/null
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
folder=$(owner "INSERT INTO phara_folders(space_id,name) VALUES($space,'Synthetic cached folder') RETURNING id")
[[ "$folder" =~ ^[1-9][0-9]*$ ]]
document=$(owner "INSERT INTO phara_documents(space_id,folder_id,version) VALUES($space,$folder,1) RETURNING id")
[[ "$document" =~ ^[1-9][0-9]*$ ]]
owner "INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES($document,1,'Synthetic cached document','{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"Synthetic cached document\"}]}]}',$operator); INSERT INTO phara_task_notifications(account_id,task_id,kind,created_at) VALUES($account,$task,'status',clock_timestamp());" >/dev/null
# Synthetic bounded complete Board fixture in exact current selected space.
owner "INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_comment,allow_edit) VALUES($space,true,true,true,true); INSERT INTO phara_visual_boards(id,space_id,generation,revision) VALUES('10000000-0000-4000-8000-000000000001',$space,1,1); INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000002','sticky',1,0,0,100,50,0); INSERT INTO phara_board_labels(board_id,object_id,label,color) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000002','Synthetic Board initial label','sky');" >/dev/null
editorToken=$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')
editorDigest=$(printf %s "$editorToken" | openssl dgst -sha256 -r | cut -d' ' -f1)
owner "INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES(decode('$editorDigest','hex'),$operator,clock_timestamp()+interval '1 hour',false)" >/dev/null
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
api(){ local who="$1" user="$2" method="$3" route="$4" body="${5:-}";local args=( -fsS -b "__Host-phara_session=$who" -H "X-Phara-Account: $user" -H "Origin: $origin" -X "$method" );if [[ -n "$body" ]];then args+=(-H 'Content-Type: application/json' -d "$body");fi;"${remote[@]}" "${args[@]}" "$origin/api/messenger/v1$route"; }
channel=$(api "$editorToken" "$operator" POST /channels '{"name":"Synthetic cache channel","description":"","emoji":"","kind":"text","visibility":"public"}' | jq -er .id)
[[ "$channel" =~ ^[a-f0-9-]{36}$ ]]
api "$token" "$account" POST "/channels/$channel/join" '{}' >/dev/null
send_message(){ local label="$1" mid;mid=$(node -p 'require("node:crypto").randomUUID()');api "$editorToken" "$operator" POST "/channels/$channel/messages" "$(jq -nc --arg id "$mid" --arg label "$label" '{clientMessageId:$id,schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text:$label}]}]}}')" | jq -er .message.id; }

calendar_api(){ local who="$1" user="$2" method="$3" route="$4" body="${5:-}";local args=( -fsS -b "__Host-phara_session=$who" -H "X-Phara-Account: $user" -H "Origin: $origin" -X "$method" );if [[ -n "$body" ]];then args+=(-H 'Content-Type: application/json' -H "Idempotency-Key: $(node -p 'require("node:crypto").randomUUID()')" -d "$body");fi;"${remote[@]}" "${args[@]}" "$origin/api/calendar$route"; }
calendarFrom=$(date -u -d yesterday +%F);calendarTo=$(date -u -d tomorrow +%F)
readerCalendar=$(calendar_api "$token" "$account" POST /categories '{"name":"Synthetic Calendar reader category","color":"#3b82f6","common":false,"editors":[],"version":0}' | jq -er .id)
editorCalendar=$(calendar_api "$editorToken" "$operator" POST /categories '{"name":"Synthetic Calendar editor category","color":"#3b82f6","common":false,"editors":[],"version":0}' | jq -er .id)
[[ "$readerCalendar" =~ ^[1-9][0-9]*$ && "$editorCalendar" =~ ^[1-9][0-9]*$ && "$readerCalendar" != "$editorCalendar" ]]
calendar_item(){ local who="$1" user="$2" category="$3" title="$4";calendar_api "$who" "$user" POST /items "$(jq -nc --argjson category "$category" --arg title "$title" --arg from "$calendarFrom" --arg to "$calendarTo" '{categoryId:$category,title:$title,priority:0,startDate:$from,endDate:$to,version:0}')" | jq -er .id; }
readerItem=$(calendar_item "$token" "$account" "$readerCalendar" 'Synthetic Calendar reader private')
editorItem=$(calendar_item "$editorToken" "$operator" "$editorCalendar" 'Synthetic Calendar editor private')
[[ "$readerItem" =~ ^[1-9][0-9]*$ && "$editorItem" =~ ^[1-9][0-9]*$ && "$readerItem" != "$editorItem" ]]
calendarRange="/range?from=$calendarFrom&to=$calendarTo"
calendar_api "$token" "$account" GET /categories | jq -e --argjson own "$readerCalendar" --argjson foreign "$editorCalendar" 'any(.categories[]; .kind=="personal" and .id==$own) and all(.categories[]; .kind!="personal" or .id!=$foreign)' >/dev/null
calendar_api "$editorToken" "$operator" GET /categories | jq -e --argjson own "$editorCalendar" --argjson foreign "$readerCalendar" 'any(.categories[]; .kind=="personal" and .id==$own) and all(.categories[]; .kind!="personal" or .id!=$foreign)' >/dev/null
calendar_api "$token" "$account" GET "$calendarRange" | jq -e --argjson own "$readerItem" --argjson foreign "$editorItem" 'any(.items[]; .id==$own) and all(.items[]; .id!=$foreign)' >/dev/null
calendar_api "$editorToken" "$operator" GET "$calendarRange" | jq -e --argjson own "$editorItem" --argjson foreign "$readerItem" 'any(.items[]; .id==$own) and all(.items[]; .id!=$foreign)' >/dev/null
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' "$origin/api/calendar/categories") == 401 ]]
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' -b "__Host-phara_session=$token" -H "X-Phara-Account: $operator" "$origin/api/calendar/categories") == 401 ]]
export PHARA_MODE1_CALENDAR_FROM="$calendarFrom" PHARA_MODE1_CALENDAR_TO="$calendarTo"
echo 'PASS actual Calendar private account API, cross-account isolation and foreign header denied'
message=$(send_message 'Synthetic current cache message')
[[ "$message" =~ ^[a-f0-9-]{36}$ ]]
export PHARA_MODE1_ORIGIN="$origin" PHARA_MODE1_ACCOUNT="$account" PHARA_MODE1_TOKEN="$token" PHARA_MODE1_EDITOR_ACCOUNT="$operator" PHARA_MODE1_EDITOR_TOKEN="$editorToken" PHARA_MODE1_SCOPE="$PHARA_PLATFORM_SCOPE" PHARA_MODE1_SPACE="$space" PHARA_MODE1_TASK="$task" PHARA_MODE1_FOLDER="$folder" PHARA_MODE1_DOCUMENT="$document" PHARA_MODE1_VERSION=1 PHARA_MODE1_CHANNEL="$channel" PHARA_MODE1_MESSAGE="$message" PHARA_MODE1_EXTRA="$extra" PHARA_MODE1_TEST_KEY=$(openssl rand -hex 32)
mkdir -m 700 "$extra/home" "$extra/broker";mkdir -p "$extra/home/.pki/nssdb"
certutil -N -d "sql:$extra/home/.pki/nssdb" --empty-password
certutil -A -d "sql:$extra/home/.pki/nssdb" -n phara-disposable-current-fixture -t 'C,,' -i "$extra/ca.pem"
fixture_env=(env HOME="$extra/home" NODE_EXTRA_CA_CERTS="$extra/ca.pem" NODE_OPTIONS=--dns-result-order=ipv4first NO_PROXY=localhost,127.0.0.1)
run_phase(){ local phase="$1";if [[ "$PHARA_MODE1_PLATFORM" == windows ]];then
    timeout 45s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/clients/desktop/bundled-current-server-compat.cjs" "$phase"
    timeout 75s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/clients/desktop/bundled-successor-grouped-compat.cjs" "$phase"
    if [[ "$PHARA_MODE1_EXPECT_DISCUSSIONS" == 1 ]];then run_discussions "$phase";fi
    timeout 75s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/deploy/load/windows-calendar-board-successor-compat.cjs" "$phase"
  else
    local seconds=600;if [[ "$phase" == initial ]];then seconds=1200;fi;timeout --signal=TERM --kill-after=5s "$seconds" "${fixture_env[@]}" bash "$PHARA_MODE1_ROOT/deploy/load/android-calendar-m075-runner.sh" "$phase"
  fi; }
if [[ "$PHARA_MODE1_PLATFORM" == windows ]];then timeout --signal=TERM --kill-after=5s 160s "${fixture_env[@]}" xvfb-run -a node "$PHARA_MODE1_ROOT/clients/desktop/bundled-current-server-compat.cjs" ui;fi
run_discussions(){ timeout 75s "${fixture_env[@]}" node "$PHARA_MODE1_ROOT/deploy/load/windows-calendar-discussion-successor-compat.cjs" "$1"; }
if [[ "$PHARA_MODE1_EXPECT_DISCUSSIONS" == 1 ]];then
  # The actual server begins default-off; no renderer or migration enables it.
  [[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' -b "__Host-phara_session=$token" -H "X-Phara-Account: $account" "$origin/api/messenger/v1/discussions?unread=0&offset=0") == 404 ]]
  run_discussions off
  [[ "$PHARA_MESSENGER_DISCUSSIONS_ENABLED" == false ]]
  # Enable only this already-disposable hosted Compose Messenger after the
  # exact M013 schema check above. All optional delivery controls remain off.
  export PHARA_MESSENGER_DISCUSSIONS_ENABLED=true
  "${overlay[@]}" up -d --force-recreate --no-deps --wait --wait-timeout 90 messenger
  discussion_ready=0
  for _ in $(seq 1 30);do
    if "${remote[@]}" -fsS -b "__Host-phara_session=$token" "$origin/api/messenger/v1/session" | jq -e --argjson account "$account" '.accountId==$account and (.capabilities|index("discussions-review-v1")!=null)' >/dev/null;then discussion_ready=1;break;fi
    sleep 1
  done
  [[ "$discussion_ready" == 1 && $(writer "SELECT max(version) FROM messenger_schema_migrations") == 13 ]]
  owner "UPDATE phara_account_profiles SET display_name=CASE account_id WHEN $account THEN 'Synthetic discussion participant' ELSE 'Synthetic discussion author' END WHERE account_id IN ($account,$operator)" >/dev/null
  # Separate private channel: do not perturb the established public channel
  # history/delta/receipt fixture. Follow is automatically created by reader reply.
  discussionChannel=$(api "$editorToken" "$operator" POST /channels '{"name":"Synthetic private discussion fixture","description":"","emoji":"","kind":"text","visibility":"private"}' | jq -er .id)
  [[ "$discussionChannel" =~ ^[a-f0-9-]{36}$ && "$discussionChannel" != "$channel" ]]
  api "$editorToken" "$operator" PUT "/channels/$discussionChannel/members/$account" '{}' >/dev/null
  discussion_send(){ local who="$1" user="$2" label="$3" thread="${4:-}" mid;mid=$(node -p 'require("node:crypto").randomUUID()');api "$who" "$user" POST "/channels/$discussionChannel/messages" "$(jq -nc --arg id "$mid" --arg label "$label" --arg thread "$thread" '{clientMessageId:$id,schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text:$label}]}]}} + (if $thread=="" then {} else {threadRootId:$thread} end)')" | jq -er .message.id; }
  discussionRoot=$(discussion_send "$editorToken" "$operator" 'Synthetic followed discussion root')
  [[ "$discussionRoot" =~ ^[a-f0-9-]{36}$ ]]
  [[ $(discussion_send "$token" "$account" 'Synthetic reader reply' "$discussionRoot") =~ ^[a-f0-9-]{36}$ ]]
  [[ $(discussion_send "$editorToken" "$operator" 'Synthetic author reply' "$discussionRoot") =~ ^[a-f0-9-]{36}$ ]]
  export PHARA_MODE1_DISCUSSION_CHANNEL="$discussionChannel" PHARA_MODE1_DISCUSSION_ROOT="$discussionRoot"
fi
for phase in initial restart;do run_phase "$phase";done
owner "UPDATE phara_tasks SET title='Synthetic changed cache task',version=2 WHERE id=$task; INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) VALUES($task,2,'Synthetic changed cache task',$status,'Todo',$operator,clock_timestamp()); UPDATE phara_folders SET name='Synthetic cached folder updated' WHERE id=$folder; INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES($document,2,'Synthetic cached document updated','{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"Synthetic cached document updated\"}]}]}',$operator); UPDATE phara_documents SET version=2 WHERE id=$document; UPDATE phara_task_notifications SET read_at=clock_timestamp() WHERE account_id=$account; UPDATE phara_navigation_preferences SET visible_tabs=ARRAY['overview','tasks'] WHERE account_id=$account;" >/dev/null
newMessage=$(send_message 'Synthetic new cache message');[[ "$newMessage" =~ ^[a-f0-9-]{36}$ ]];export PHARA_MODE1_NEW_MESSAGE="$newMessage"
if [[ "$PHARA_MODE1_EXPECT_DISCUSSIONS" == 1 ]];then
  [[ $(discussion_send "$editorToken" "$operator" 'Synthetic author new reply' "$discussionRoot") =~ ^[a-f0-9-]{36}$ ]]
fi
owner "UPDATE phara_board_labels SET label='Synthetic Board changed label' WHERE board_id='10000000-0000-4000-8000-000000000001'; UPDATE phara_board_objects SET x=25,revision=2 WHERE board_id='10000000-0000-4000-8000-000000000001'; UPDATE phara_visual_boards SET revision=2 WHERE space_id=$space" >/dev/null
run_phase changed
api "$editorToken" "$operator" DELETE "/channels/$channel/members/$account" >/dev/null
if [[ "$PHARA_MODE1_EXPECT_DISCUSSIONS" == 1 ]];then api "$editorToken" "$operator" DELETE "/channels/$discussionChannel/members/$account" >/dev/null;fi
owner "DELETE FROM phara_team_members WHERE team_id=$team AND account_id=$account" >/dev/null
run_phase revoked
timeout --signal=TERM --kill-after=5s 160s "${fixture_env[@]}" xvfb-run -a node "$PHARA_MODE1_ROOT/deploy/load/windows-calendar-online-compat.cjs" initial
owner "DELETE FROM phara_web_sessions WHERE token_hash IN (decode('$digest','hex'),decode('$editorDigest','hex'))" >/dev/null
[[ $("${remote[@]}" -s -o /dev/null -w '%{http_code}' -b "__Host-phara_session=$token" "$origin/api/calendar/categories") == 401 ]]
echo 'PASS actual Calendar revoked session backend denied'
timeout --signal=TERM --kill-after=5s 160s "${fixture_env[@]}" xvfb-run -a node "$PHARA_MODE1_ROOT/deploy/load/windows-calendar-online-compat.cjs" session-revoked
if [[ "$PHARA_MODE1_EXPECT_DISCUSSIONS" == 1 ]];then run_discussions session-revoked;fi
unset PHARA_MODE1_TOKEN PHARA_MODE1_EDITOR_TOKEN PHARA_MODE1_TEST_KEY
echo 'PASS actual official Calendar 75/13 backend, grouped authorized cache APIs, restart, delta and revoke'
'''
needle='rm -f -- "$work/ed25519.pem" "$work/workspace-owner.fixture.yaml"'
assert s.count(needle)==1
s=s.replace(needle,'rm -rf -- "$work/native-test"\n  '+needle)
needle_cleanup='  code=$?'
assert s.count(needle_cleanup)==1
s=s.replace(needle_cleanup,needle_cleanup+'\n  if [[ ${PHARA_MODE1_PLATFORM:-} == android && -n ${extra:-} && -d "$extra" ]]; then timeout --signal=TERM --kill-after=5s 180s bash "$PHARA_MODE1_ROOT/deploy/load/android-calendar-m075-runner.sh" cleanup || code=1; fi')
Path(sys.argv[1]).write_text(s)
PY
bash -n "$script"
bash "$script"
