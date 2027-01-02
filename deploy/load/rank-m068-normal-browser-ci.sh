#!/usr/bin/env bash
# Actual normal ranked OFF/ON browser regression on immutable candidate M071 image.
# Disposable GitHub-hosted internal-only network; no host ports or real data.
set -Eeuo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && $(uname -s) == Linux && $# == 0 ]]
[[ -z ${DOCKER_HOST:-} || $DOCKER_HOST == unix:///var/run/docker.sock ]]
[[ -z ${DOCKER_CONTEXT:-} || $DOCKER_CONTEXT == default ]]
[[ $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
[[ $(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' phara:ci) == "$revision" ]]
pg_image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
browser=mcr.microsoft.com/playwright@sha256:3f936b2fe433744e8e63bb238a2659b9eb1fdd201d7aa65e4c43f2a84726f97c
[[ $(docker image inspect -f '{{.Architecture}}' "$browser") == amd64 ]]
[[ $(node -p "require('$repo/deploy/load/node_modules/playwright-core/package.json').version") == 1.65.2 ]]
nonce=$(openssl rand -hex 6); [[ $nonce =~ ^[a-f0-9]{12}$ ]]; prefix="phara-m068-browser-$nonce"; label="phara.m068.browser=$nonce"; net="$prefix-net"; pg="$prefix-pg"; app=''
remove_app(){ if [[ -n "$app" && $(docker container inspect -f '{{index .Config.Labels "phara.m068.browser"}}' "$app" 2>/dev/null || true) == "$nonce" ]]; then docker rm -f "$app" >/dev/null; fi; app=''; }
cleanup(){ rc=$?; trap - EXIT; remove_app || rc=1; if [[ $(docker container inspect -f '{{index .Config.Labels "phara.m068.browser"}}' "$pg" 2>/dev/null || true) == "$nonce" ]]; then docker rm -f "$pg" >/dev/null || rc=1; fi; if [[ $(docker network inspect -f '{{index .Labels "phara.m068.browser"}}' "$net" 2>/dev/null || true) == "$nonce" ]]; then docker network rm "$net" >/dev/null || rc=1; fi; exit "$rc"; }
trap cleanup EXIT; trap 'exit 130' INT; trap 'exit 143' TERM
for c in "$pg" "$prefix-off" "$prefix-on"; do if docker container inspect "$c" >/dev/null 2>&1; then exit 2; fi; done
if docker network inspect "$net" >/dev/null 2>&1; then exit 2; fi
docker network create --internal --label "$label" "$net" >/dev/null
[[ $(docker network inspect -f '{{.Internal}}:{{index .Labels "phara.m068.browser"}}' "$net") == "true:$nonce" ]]
docker run -d --pull never --name "$pg" --label "$label" --network "$net" --network-alias postgres --user 999:999 --cap-drop ALL --security-opt no-new-privileges --memory 768m --memory-swap 768m \
 --tmpfs /var/lib/postgresql/data:rw,nosuid,nodev,size=536870912,uid=999,gid=999,mode=0700 --tmpfs /var/run/postgresql:rw,nosuid,nodev,size=16777216,uid=999,gid=999,mode=0750 \
 -e POSTGRES_DB=postgres -e POSTGRES_USER=postgres -e POSTGRES_PASSWORD=fixture --mount "type=bind,source=$repo/cmd/phara/migrations,target=/migrations,readonly" "$pg_image" >/dev/null
[[ $(docker inspect -f '{{.HostConfig.NetworkMode}}:{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.m068.browser"}}' "$pg") == "${net}:0:$nonce" ]]
for _ in $(seq 1 40); do if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null 2>&1; then break; fi; sleep .5; done
docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -d postgres >/dev/null
docker exec "$pg" psql -Xq -v ON_ERROR_STOP=1 -U postgres -d postgres -c "CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD 'fixture'"
docker exec "$pg" psql -Xq -v ON_ERROR_STOP=1 -U postgres -d postgres -c 'CREATE DATABASE phara OWNER phara'
if docker exec "$pg" cat /proc/net/route | grep -Eq '^[^[:space:]]+[[:space:]]+00000000[[:space:]]'; then echo 'Forbidden PG default route' >&2; exit 1; fi
docker exec "$pg" sh -ec 'for f in /migrations/*.sql; do case "$f" in */068_*) break;; esac; cat "$f"; printf "\n"; done | psql -Xq -1 -v ON_ERROR_STOP=1 -U phara -d phara' >/dev/null
export PHARA_RANK_FIXTURE_TOKEN=$(openssl rand 32 | base64 -w0 | tr '+/' '-_' | tr -d '=') PHARA_AUTH_KEY=$(openssl rand -base64 32)
digest=$(printf '%s' "$PHARA_RANK_FIXTURE_TOKEN" | sha256sum | cut -d' ' -f1)
docker exec -i "$pg" psql -Xq -1 -v ON_ERROR_STOP=1 -v digest="$digest" -U phara -d phara >/dev/null <<'SQL'
INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()); INSERT INTO phara_teams(name) VALUES('Editors'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1);
INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor');
INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES(decode(:'digest','hex'),1,now()+interval '1 hour'); INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['overview','documents','tasks'],ARRAY[1]::bigint[]);
INSERT INTO phara_folders(space_id,name) VALUES(1,'A'),(1,'B'); INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,1),(1,2,1);
INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Zeta','{}',1),(2,1,'Alpha','{}',1),(3,1,'Beta','{}',1);
INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',3,true);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false); INSERT INTO phara_task_transitions VALUES(1,1,2),(1,2,1);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,1,'Two',1,1),(1,3,2,'Three',1,1);
INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;
SQL
app_db=(-e PGHOST=postgres -e PGPORT=5432 -e PGDATABASE=phara -e PGUSER=phara -e PGPASSWORD=fixture -e PGSSLMODE=disable)
docker run --rm --pull never --network "$net" --cap-drop ALL --security-opt no-new-privileges --user 10001:10001 --read-only "${app_db[@]}" -e PHARA_WORKSPACE_M069_APPROVAL=205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3 -e PHARA_WORKSPACE_M070_APPROVAL=86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675 -e PHARA_WORKSPACE_M071_APPROVAL=41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01 -e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02 -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df phara:ci migrate >/dev/null
[[ $(docker exec "$pg" psql -XAt -U phara -d phara -c 'SELECT max(version) FROM phara_schema_migrations') == 75 ]]
for mode in off on; do
 app="$prefix-$mode"; flag=0; [[ $mode == on ]] && flag=1
 docker run -d --pull never --name "$app" --label "$label" --network "$net" --cap-drop ALL --security-opt no-new-privileges --user 10001:10001 --read-only --memory 512m --memory-swap 512m \
   --tmpfs /data:rw,nosuid,nodev,size=16777216,uid=10001,gid=10001,mode=0700 --tmpfs /tmp:rw,nosuid,nodev,size=16777216,mode=1777 --tmpfs /releases:rw,nosuid,nodev,size=16777216,uid=10001,gid=10001,mode=0700 \
   "${app_db[@]}" -e PHARA_AUTH_KEY -e PHARA_BASE_URL=http://127.0.0.1:18100 -e PHARA_ADDR=127.0.0.1:18100 -e PHARA_WEB_DIR=/app/web/dist -e PHARA_DATA_DIR=/data -e PHARA_CLIENT_RELEASE_DIR=/releases -e PHARA_TASKS_ENABLED=1 -e "PHARA_RANKED_ORDER_ENABLED=$flag" phara:ci serve >/dev/null
 [[ $(docker inspect -f '{{.HostConfig.NetworkMode}}:{{len .HostConfig.PortBindings}}:{{index .Config.Labels "phara.m068.browser"}}' "$app") == "${net}:0:$nonce" ]]
 for _ in $(seq 1 40); do if docker exec "$app" /usr/local/bin/phara check http://127.0.0.1:18100/readyz >/dev/null 2>&1; then break; fi; sleep .5; done
 docker exec "$app" /usr/local/bin/phara check http://127.0.0.1:18100/readyz >/dev/null
 app_id=$(docker inspect -f '{{.Id}}' "$app"); [[ $app_id =~ ^[a-f0-9]{64}$ ]]
 docker run --rm --pull never --network "container:$app_id" --cap-drop ALL --security-opt no-new-privileges --user 10001:10001 --read-only --memory 1g --memory-swap 1g --shm-size 256m --tmpfs /tmp:rw,nosuid,nodev,size=268435456,mode=1777 \
   -e HOME=/tmp -e XDG_CACHE_HOME=/tmp/cache -e XDG_CONFIG_HOME=/tmp/config -e PLAYWRIGHT_BROWSERS_PATH=/ms-playwright -e PHARA_RANK_M068_LOCAL_BROWSER=1 -e PHARA_RANK_LOCAL_ORIGIN=http://127.0.0.1:18100 -e "PHARA_RANK_LOCAL_MODE=$mode" -e PHARA_RANK_FIXTURE_TOKEN -e PHARA_DND_PLAYWRIGHT=/opt/playwright-core -e PHARA_RANK_LOCAL_BROWSER_TOOLCHAIN=official-1.65.2 \
   --mount "type=bind,source=$repo/deploy/load/node_modules/playwright-core,target=/opt/playwright-core,readonly" --mount "type=bind,source=$repo/deploy/load/rank-m068-local-browser.mjs,target=/test.mjs,readonly" --entrypoint sh "$browser" -ec 'if grep -Eq "^[^[:space:]]+[[:space:]]+00000000[[:space:]]" /proc/net/route; then echo "Forbidden default route" >&2; exit 1; fi; exec node /test.mjs'
 remove_app
done
query(){ docker exec "$pg" psql -XAt -U phara -d phara -c "$1"; }
[[ $(query "SELECT array_to_string(tab_order,',') FROM phara_navigation_preferences WHERE account_id=1") == overview,tasks,documents ]]
[[ $(query "SELECT string_agg(node_id::text,',' ORDER BY rank) FROM phara_tree_rank WHERE parent_kind='folder' AND parent_id=1") == 1,2 ]]
[[ $(query "SELECT string_agg(task_id::text,',' ORDER BY rank) FROM phara_kanban_rank WHERE status_id=1") == 1,2 ]]
echo 'PASS actual candidate M071 normal rank browser OFF/ON and exact persisted PG order; no host ports.'
