#!/usr/bin/env bash
# Exact historical e79 binary / actual normal ranked rehearsal mux. Only
# fixed hosted synthetic CI databases, never a user/production server.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_RANK_NORMAL_APP_REHEARSAL:-} == 1 ]] || { echo 'Dedicated CI fixture only' >&2; exit 1; }
source deploy/load/self-hosted-go-cache.sh
old_head=e79f7b75c0ab3efd36c6a2ad94a1590da6b518bae6016bdafe67cd3befc6d100
pg_image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
go_image=golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
source_db=phara_rank_startup_source_fixture
additive_db=phara_rank_startup_additive_fixture
rollback_db=phara_rank_startup_rollback_fixture
fixture_dir=$(mktemp -d "${RUNNER_TEMP:?}/phara-rank-startup.XXXXXX")
old_pid=''
cleanup() { if [[ -n "$old_pid" ]]; then kill "$old_pid" 2>/dev/null || true; wait "$old_pid" 2>/dev/null || true; fi; rm -rf -- "$fixture_dir"; }
trap cleanup EXIT
base=(docker run --rm -i --network host -e PGPASSWORD=fixture "$pg_image")
for database in "$source_db" "$additive_db" "$rollback_db"; do "${base[@]}" createdb -h 127.0.0.1 -U phara "$database"; done
# Exact old tracked source, compiled with a reviewed fixed Go image. The
# workspace's existing locked npm install is reused only after exact cmp.
git merge-base --is-ancestor "$old_head" HEAD
mkdir -m 700 "$fixture_dir/old" "$fixture_dir/old-data" "$fixture_dir/rollback-data" "$fixture_dir/releases"
git archive "$old_head" | tar -x -C "$fixture_dir/old"
cmp web/package-lock.json "$fixture_dir/old/web/package-lock.json"
ln -s "$GITHUB_WORKSPACE/web/node_modules" "$fixture_dir/old/web/node_modules"
npm --prefix "$fixture_dir/old/web" run build
npm --prefix web run build
phara_go_run --rm --network host -e CGO_ENABLED=0 -v "$fixture_dir/old:/src:ro" -v "$fixture_dir:/out" -w /src "$go_image" go build -mod=readonly -trimpath -o /out/phara-e79 ./cmd/phara
old_binary="$fixture_dir/phara-e79"
export PHARA_AUTH_KEY=$(openssl rand -base64 32)
export PHARA_RANK_FIXTURE_TOKEN=$(python3 -c 'import base64; print(base64.urlsafe_b64encode(bytes(range(32))).decode().rstrip("="))')
export PHARA_RANK_FIXTURE_READER_TOKEN=$(python3 -c 'import base64; print(base64.urlsafe_b64encode(bytes(range(32,64))).decode().rstrip("="))')
editor_hash=$(printf '%s' "$PHARA_RANK_FIXTURE_TOKEN" | sha256sum | cut -d' ' -f1)
reader_hash=$(printf '%s' "$PHARA_RANK_FIXTURE_READER_TOKEN" | sha256sum | cut -d' ' -f1)
old_cmd(){ local database=$1 data=$2; shift 2; env -i PATH="/usr/bin:/bin" PGHOST=127.0.0.1 PGUSER=phara PGPASSWORD=fixture PGDATABASE="$database" PGSSLMODE=disable PHARA_AUTH_KEY="$PHARA_AUTH_KEY" PHARA_BASE_URL=http://127.0.0.1:18099 PHARA_ADDR=127.0.0.1:18099 PHARA_DATA_DIR="$data" PHARA_WEB_DIR="$fixture_dir/old/web/dist" PHARA_CLIENT_RELEASE_DIR="$fixture_dir/releases" "$old_binary" "$@"; }
old_cmd "$source_db" "$fixture_dir/old-data" migrate
"${base[@]}" psql -h 127.0.0.1 -U phara -d "$source_db" -X --single-transaction --set=ON_ERROR_STOP=1 -v editor_hash="$editor_hash" -v reader_hash="$reader_hash" <<'SQL'
INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('reader@example.test',now());
INSERT INTO phara_teams(name) VALUES('Editors'),('Readers'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(2,2);
INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor'),(1,2,'reader');
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES(decode(:'editor_hash','hex'),1,now()+interval '1 hour'),(decode(:'reader_hash','hex'),2,now()+interval '1 hour');
INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['tasks','overview','search'],ARRAY[1]::bigint[]);
INSERT INTO phara_folders(space_id,name) VALUES(1,'A'),(1,'B'); INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,1),(1,2,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Zeta','{}',1),(2,1,'Alpha','{}',1),(3,1,'Beta','{}',1);
INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',3,true);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false); INSERT INTO phara_task_transitions VALUES(1,1,2),(1,2,1);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,1,'Two',1,1),(1,3,2,'Three',1,1);
INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;
SQL
start_old(){ local database=$1 data=$2 log=$3; env -i PATH="/usr/bin:/bin" PGHOST=127.0.0.1 PGUSER=phara PGPASSWORD=fixture PGDATABASE="$database" PGSSLMODE=disable PHARA_AUTH_KEY="$PHARA_AUTH_KEY" PHARA_BASE_URL=http://127.0.0.1:18099 PHARA_ADDR=127.0.0.1:18099 PHARA_DATA_DIR="$data" PHARA_WEB_DIR="$fixture_dir/old/web/dist" PHARA_CLIENT_RELEASE_DIR="$fixture_dir/releases" "$old_binary" serve > "$log" 2>&1 & old_pid=$!; for i in $(seq 1 50); do if curl -fsS http://127.0.0.1:18099/readyz >/dev/null 2>&1; then return; fi; if ! kill -0 "$old_pid" 2>/dev/null; then cat "$log" >&2; wait "$old_pid"; exit 1; fi; sleep .2; done; cat "$log" >&2; exit 1; }
stop_old(){ kill "$old_pid"; wait "$old_pid" || true; old_pid=''; }
verify_old(){ PHARA_OLD_WRITE="$1" python3 - <<'PY'
import json, os, urllib.request, urllib.error
origin='http://127.0.0.1:18099'; token=os.environ['PHARA_RANK_FIXTURE_TOKEN']
def req(path, method='GET', body=None, status=200):
    headers={'Origin':origin,'X-Phara-Account':'1','Cookie':'phara_session='+token,'Content-Type':'application/json'}
    r=urllib.request.Request(origin+path,data=None if body is None else json.dumps(body).encode(),method=method,headers=headers)
    try:
        with urllib.request.urlopen(r,timeout=5) as res:
            assert res.status==status,(path,res.status,status)
            if path in ('/','/readyz'): return res.read()
            return json.load(res)
    except urllib.error.HTTPError as ex:
        assert ex.code==status,(path,ex.code,status)
        return None
assert b'Phara' in req('/')
assert req('/readyz')==b'ready\n'
nav=req('/api/auth/navigation'); assert nav['visibleTabs']==['tasks','overview'] and nav['recentSpaces']==[1] and 'tabOrder' not in nav
assert [n['id'] for n in req('/api/spaces/1/library/tree?kind=folder&id=1')['nodes']]==[2,1]
board=req('/api/spaces/1/tasks?board=1'); assert [n['id'] for n in board['tasks']]==[3,2,1] and board['tasks'][2]['version']==1 and board['tasks'][2]['statusId']==1
for p in ('/api/auth/rank-capabilities','/api/auth/navigation/tabs-order','/api/spaces/1/library/tree/order','/api/spaces/1/task-board-order'): req(p,status=404)
if os.environ['PHARA_OLD_WRITE']=='1':
    req('/api/auth/navigation/tabs','PUT',{'visibleTabs':['documents']}); assert req('/api/auth/navigation')['visibleTabs']==['documents']
    req('/api/spaces/1/library/tree/move','PUT',{'node':{'kind':'document','id':1},'expectedParent':{'kind':'folder','id':1},'parent':{'kind':'folder','id':2}}); assert [n['id'] for n in req('/api/spaces/1/library/tree?kind=folder&id=2')['nodes']]==[3,1]
    result=req('/api/spaces/1/tasks/1','PUT',{'version':1,'statusId':2}); assert result['statusId']==2 and result['version']==2
print('PASS exact historical binary normal HTTP legacy read'+('/write after pre-transition restore' if os.environ['PHARA_OLD_WRITE']=='1' else ' on schema 67'))
PY
}
start_old "$source_db" "$fixture_dir/old-data" "$fixture_dir/old.log"; verify_old 0; stop_old
archive="$fixture_dir/pre-transition.dump"
"${base[@]}" pg_dump -h 127.0.0.1 -U phara --format=custom --no-owner --no-acl "$source_db" > "$archive"
test -s "$archive"
for database in "$additive_db" "$rollback_db"; do "${base[@]}" pg_restore -h 127.0.0.1 -U phara --exit-on-error --no-owner --no-acl -d "$database" < "$archive"; done
# Additive DDL plus explicit synthetic sentinel in one transaction on the
# restored candidate DB. Sentinel 900067 is NOT a production migration number.
{ cat deploy/load/workspace-rail-order-fixture.sql deploy/load/library-sibling-rank-fixture.sql deploy/load/kanban-column-rank-fixture.sql; printf '\nINSERT INTO phara_schema_migrations(version) VALUES(900067);\n'; } | "${base[@]}" psql -h 127.0.0.1 -U phara -d "$additive_db" -X --single-transaction --set=ON_ERROR_STOP=1 >/dev/null
old_refuses(){ local command=$1 log="$fixture_dir/refuse-$1.log"; local rc=0; set +e; timeout 12s env -i PATH="/usr/bin:/bin" PGHOST=127.0.0.1 PGUSER=phara PGPASSWORD=fixture PGDATABASE="$additive_db" PGSSLMODE=disable PHARA_AUTH_KEY="$PHARA_AUTH_KEY" PHARA_BASE_URL=http://127.0.0.1:18099 PHARA_ADDR=127.0.0.1:18099 PHARA_DATA_DIR="$fixture_dir/old-data" PHARA_WEB_DIR="$fixture_dir/old/web/dist" "$old_binary" "$command" > "$log" 2>&1; rc=$?; set -e; test "$rc" -ne 0; test "$rc" -ne 124; grep -F 'schema version is 900067, expected 67' "$log"; if curl -fsS http://127.0.0.1:18099/readyz >/dev/null 2>&1; then echo 'historical instance incorrectly listening' >&2; exit 1; fi; }
old_refuses serve; old_refuses migrate
test "$("${base[@]}" psql -h 127.0.0.1 -U phara -d "$additive_db" -XAt -c 'SELECT max(version) FROM phara_schema_migrations')" = 900067
phara_go_run --rm --network host -v "$GITHUB_WORKSPACE:/src:ro" -w /src \
  -e PHARA_RANK_NORMAL_APP_REHEARSAL=1 -e PHARA_AUTH_KEY -e PHARA_RANK_FIXTURE_TOKEN -e PHARA_RANK_FIXTURE_READER_TOKEN -e PHARA_RANK_FIXTURE_WEB=/src/web/dist \
  -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture -e PGDATABASE="$additive_db" -e PGSSLMODE=disable \
  "$go_image" sh -ec 'files=$(go list -f "{{range .GoFiles}}{{println .}}{{end}}" ./internal/auth); if printf "%s\n" "$files" | grep -qx rank_normal_rehearsal.go; then echo "Tagged registration leaked into normal build" >&2; exit 1; fi; echo "PASS rank registrar excluded from ordinary build"; exec go test -mod=readonly -tags phara_rank_rehearsal ./cmd/phara -run "^TestRankedNormalAppRehearsal$" -count=1 -v'
old_refuses serve
# Restart the exact old binary against independently restored pre-transition DB,
# not by downgrading the additive schema or weakening its startup guard.
start_old "$rollback_db" "$fixture_dir/rollback-data" "$fixture_dir/rollback.log"; verify_old 1; stop_old
test "$("${base[@]}" psql -h 127.0.0.1 -U phara -d "$source_db" -XAt -c 'SELECT max(version) FROM phara_schema_migrations')" = 67
test "$("${base[@]}" psql -h 127.0.0.1 -U phara -d "$source_db" -XAt -c 'SELECT status_id||'"'"':'"'"'||version FROM phara_tasks WHERE id=1')" = 1:1
test "$("${base[@]}" psql -h 127.0.0.1 -U phara -d "$rollback_db" -XAt -c 'SELECT max(version) FROM phara_schema_migrations')" = 67
echo 'PASS actual exact e79 binary pre/post sentinel refusal, logical pre-transition restore/restart, legacy writes and tagged normal ranked app integration'
