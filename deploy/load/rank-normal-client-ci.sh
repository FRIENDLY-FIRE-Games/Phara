#!/usr/bin/env bash
# Only disposable hosted PostgreSQL + normal browser, no historical binary rerun.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_RANK_CLIENT_HOST:-} == 1 ]] || exit 1
source deploy/load/self-hosted-go-cache.sh
pg_image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
go_image=golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
additive_db=phara_rank_startup_additive_fixture
control=$(mktemp -d "${RUNNER_TEMP:?}/phara-rank-host.XXXXXX")
server_pid=''
cleanup(){ if [[ -n "$server_pid" ]]; then touch "$control/done"; wait "$server_pid" || true; fi; rm -rf -- "$control"; }
trap cleanup EXIT
base=(docker run --rm -i --network host -e PGPASSWORD=fixture "$pg_image")
"${base[@]}" createdb -h 127.0.0.1 -U phara "$additive_db"
npm --prefix web run build
export PHARA_AUTH_KEY=$(openssl rand -base64 32)
export PHARA_RANK_FIXTURE_TOKEN=$(python3 -c 'import base64; print(base64.urlsafe_b64encode(bytes(range(32))).decode().rstrip("="))')
export PHARA_RANK_FIXTURE_READER_TOKEN=$(python3 -c 'import base64; print(base64.urlsafe_b64encode(bytes(range(32,64))).decode().rstrip("="))')
editor_hash=$(printf '%s' "$PHARA_RANK_FIXTURE_TOKEN" | sha256sum | cut -d' ' -f1)
reader_hash=$(printf '%s' "$PHARA_RANK_FIXTURE_READER_TOKEN" | sha256sum | cut -d' ' -f1)
phara_go_run --rm --network host -v "$GITHUB_WORKSPACE:/src:ro" -w /src -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture -e PGDATABASE="$additive_db" -e PGSSLMODE=disable "$go_image" go run -mod=readonly ./cmd/phara migrate
"${base[@]}" psql -h 127.0.0.1 -U phara -d "$additive_db" -X --single-transaction --set=ON_ERROR_STOP=1 -v editor_hash="$editor_hash" -v reader_hash="$reader_hash" <<'SQL'
INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('reader@example.test',now());
INSERT INTO phara_teams(name) VALUES('Editors'),('Readers'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(2,2);
INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor'),(1,2,'reader');
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES(decode(:'editor_hash','hex'),1,now()+interval '1 hour'),(decode(:'reader_hash','hex'),2,now()+interval '1 hour');
INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['overview','documents','tasks'],ARRAY[1]::bigint[]);
INSERT INTO phara_folders(space_id,name) VALUES(1,'A'),(1,'B'); INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,1),(1,2,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Zeta','{}',1),(2,1,'Alpha','{}',1),(3,1,'Beta','{}',1);
INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',3,true);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false); INSERT INTO phara_task_transitions VALUES(1,1,2),(1,2,1);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,1,'Two',1,1),(1,3,2,'Three',1,1);
INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;
SQL
{ cat deploy/load/workspace-rail-order-fixture.sql deploy/load/library-sibling-rank-fixture.sql deploy/load/kanban-column-rank-fixture.sql; printf '\nINSERT INTO phara_schema_migrations(version) VALUES(900067);\n'; } | "${base[@]}" psql -h 127.0.0.1 -U phara -d "$additive_db" -X --single-transaction --set=ON_ERROR_STOP=1 >/dev/null
phara_go_run --rm --network host -v "$GITHUB_WORKSPACE:/src:ro" -v "$control:/control:ro" -w /src -e PHARA_RANK_NORMAL_APP_REHEARSAL=1 -e PHARA_RANK_CLIENT_HOST=1 -e PHARA_RANK_CLIENT_MODE_DIR=/control -e PHARA_AUTH_KEY -e PHARA_RANK_FIXTURE_WEB=/src/web/dist -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture -e PGDATABASE="$additive_db" -e PGSSLMODE=disable "$go_image" go test -mod=readonly -tags phara_rank_rehearsal ./cmd/phara -run '^TestRankedClientHostRehearsal$' -count=1 -v > "$control/server.log" 2>&1 & server_pid=$!
for i in $(seq 1 180); do if curl -fsS http://127.0.0.1:18100/readyz >/dev/null 2>&1; then break; fi; if ! kill -0 "$server_pid" 2>/dev/null; then cat "$control/server.log" >&2; exit 1; fi; sleep 1; done
curl -fsS http://127.0.0.1:18100/readyz
PHARA_RANK_CLIENT_CONTROL="$control" node deploy/load/rank-normal-client-browser.mjs
touch "$control/done"; wait "$server_pid"; server_pid=''; cat "$control/server.log"
