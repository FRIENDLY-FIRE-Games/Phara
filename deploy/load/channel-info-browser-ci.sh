#!/usr/bin/env bash
# One current ChannelInfo compiled browser gate. Dedicated GitHub-hosted
# disposable job only; exact reviewed source, no production or external runtime.
set -Eeuo pipefail
umask 077
phase=preflight
mark_phase(){ phase=$1; printf "Channel Info fixture phase: %s\n" "$phase"; }
mark_phase preflight
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${PHARA_CHANNEL_INFO_BROWSER_CI:-} == 1 && $(uname -s) == Linux && $# == 1 ]]
[[ -z ${DOCKER_HOST:-} && -z ${DOCKER_CONTEXT:-} && -z ${SSH_AUTH_SOCK:-} ]]
[[ $(docker context show) == default && $(docker context inspect default --format '{{.Endpoints.docker.Host}}') == unix:///var/run/docker.sock && -z $(docker ps -q) ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$1; [[ $revision =~ ^[a-f0-9]{64}$ && $(git -C "$repo" rev-parse HEAD) == "$revision" && -z $(git -C "$repo" status --porcelain --untracked-files=all) ]]
review=2483caf557d2c858b490f091e3b5e2d53fd1afe4c597a9bf2a506e94843193d7
git -C "$repo" merge-base --is-ancestor "$review" "$revision"
# Exact tested product, lockfiles, migration/allocator/auth/browser source.
# Only this isolated orchestration/docs may change after the reviewed browser SHA.
git -C "$repo" diff --quiet "$review" "$revision" -- cmd internal web go.mod go.sum deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/load/package.json deploy/load/package-lock.json deploy/load/channel-favorite-browser-caddy-review.py deploy/load/channel-info-metadata-browser-review.mjs
[[ $(node --version) == v24.22.3 && $(sha256sum "$repo/web/package-lock.json"|cut -d' ' -f1) == 2d4f0b6dbc990e39ed5a2d37bbecc6f0bb9fb3571f3808f8311028b5f3cf509a ]]
root=$(realpath -- "${RUNNER_TEMP:?}"); [[ -d $root && ! -L $RUNNER_TEMP ]]
run=$(mktemp -d "$root/channel-info-browser.XXXXXXXX"); [[ $(realpath -- "$run") == "$run" && $run == "$root/channel-info-browser."* ]]
nonce=$(openssl rand -hex 12); [[ $nonce =~ ^[a-f0-9]{24}$ ]]; prefix="phara-channel-info-$nonce"; label="phara.channel.info.browser=$nonce"
workspace="$prefix-workspace"; messenger="$prefix-messenger"; server="$prefix-server"; caddy="$prefix-caddy"; browser="$prefix-browser"; warm="$prefix-warm"; compile="$prefix-compile"
# Go downloads deliberately make module directories non-writable. Only after
# exact container cleanup, restore owner-write on owned physical cache dirs.
prepare_module_cache_removal(){
 local cache="$run/go-mod"
 [[ $(realpath -- "$run") == "$run" && $run == "$root/channel-info-browser."* && ! -L $run && -O $run && -d $cache && ! -L $cache && -O $cache && $(realpath -- "$cache") == "$cache" ]] || return 1
 find -P "$cache" -xdev -type d -user "$(id -u)" -exec chmod u+w -- {} +
}
cleanup(){
 local rc=$? n id actual; trap - EXIT INT TERM;set +e
 if [[ $rc != 0 ]];then printf "Channel Info fixture failed phase: %s\n" "$phase" >&2;fi
 mark_phase cleanup
 for n in "$browser" "$caddy" "$server" "$messenger" "$workspace" "$compile" "$warm";do
  if id=$(docker container inspect -f '{{.Id}}' "$n" 2>/dev/null); then
   actual=$(docker container inspect -f '{{index .Config.Labels "phara.channel.info.browser"}}' "$id" 2>/dev/null)
   if [[ $id =~ ^[a-f0-9]{64}$ && $actual == "$nonce" ]];then docker rm -f -v "$id" >/dev/null||rc=1;else rc=1;fi
  fi
 done
 [[ -z $(docker ps -aq --filter "label=$label") ]]||rc=1
 if [[ $rc == 0 && $(realpath -- "$run") == "$run" && $run == "$root/channel-info-browser."* && ! -L $run ]];then
  if prepare_module_cache_removal;then rm -rf -- "$run"||rc=1;else rc=1;fi
 elif [[ $rc == 0 ]];then rc=1
 fi
 if [[ $rc != 0 ]];then echo 'Channel Info synthetic run retained; no unrelated resource removed' >&2;fi
 exit "$rc"
}
trap cleanup EXIT;trap 'exit 130' INT;trap 'exit 143' TERM
for n in "$workspace" "$messenger" "$server" "$caddy" "$browser" "$warm" "$compile";do ! docker container inspect "$n" >/dev/null 2>&1 || exit 2;done
PG_REF=postgres@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57;PG_ID=sha256:4b444e65387d720c34e85ca9a6ae6b1c232d0d02d23f874dbaf8779a34c35359
GO_REF=golang@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e;GO_ID=sha256:0a8feea804651ce50932b36253b27566fe2bdca8289455a324aae2da2375dbce
CADDY_REF=caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0;CADDY_ID=sha256:5813f7eb9b94fac4970f9f576695fe1ed1d53d41586fd3eaa350caf7c4627d9c
BROWSER_REF=mcr.microsoft.com/playwright@sha256:3f936b2fe433744e8e63bb238a2659b9eb1fdd201d7aa65e4c43f2a84726f97c;BROWSER_ID=sha256:e2cad1601112bf23b873066e51e9789f1039ad7ab3fe89d9d2c17c2704a4eef2
mark_phase image-pins
# Separate public dependency warming only. No private checkout or credential mount.
for ref in "$PG_REF" "$GO_REF" "$CADDY_REF" "$BROWSER_REF";do docker pull --platform linux/amd64 "$ref";done
for pair in "$PG_REF|$PG_ID" "$GO_REF|$GO_ID" "$CADDY_REF|$CADDY_ID" "$BROWSER_REF|$BROWSER_ID";do ref=${pair%|*};id=${pair#*|};[[ $(docker image inspect -f '{{.Id}}|{{.Architecture}}|{{.Os}}' "$ref") == "$id|amd64|linux" ]];done
src="$run/source";mod="$run/go-mod";build="$run/go-build";out="$run/out";home="$run/home"
mkdir -m 700 "$src" "$mod" "$build" "$out" "$home" "$run/npm-cache"
mark_phase locked-web-build
# Archive exact Git bytes, not any working-tree untracked credentials.
git -C "$repo" archive "$revision" | tar -x -C "$src"
# Public lockfile install in isolated temporary home, no scripts/credential env.
# npm rejects using the same pathname for both configuration layers, even
# /dev/null. Distinct empty files preserve the original no-credential policy.
: > "$home/npm-user.npmrc"; : > "$home/npm-global.npmrc"
public_npm=(env -i "PATH=$PATH" "HOME=$home" "npm_config_cache=$run/npm-cache" "npm_config_userconfig=$home/npm-user.npmrc" "npm_config_globalconfig=$home/npm-global.npmrc" npm_config_registry=https://registry.npmjs.org)
"${public_npm[@]}" npm ci --prefix "$src/web" --ignore-scripts --no-audit --no-fund
"${public_npm[@]}" npm ci --prefix "$src/deploy/load" --ignore-scripts --no-audit --no-fund
[[ $(node -p "require('$src/deploy/load/node_modules/playwright-core/package.json').version") == 1.65.2 ]]
"${public_npm[@]}" npm_config_offline=true npm run build --prefix "$src/web"
[[ -f "$src/web/dist/messenger/app.js" && -f "$src/web/dist/messenger/index.html" ]]
uid=$(id -u);gid=$(id -g);[[ $uid -gt 0 ]]
# Build Go test once from verified source; module network is available ONLY for
# the public warmup, never in the actual disposable runtime namespace.
go_env=(-e HOME=/tmp -e GOTOOLCHAIN=local -e GOFLAGS=-mod=readonly -e GOMODCACHE=/go/pkg/mod -e GOCACHE=/local-cache -e CGO_ENABLED=0 -e GOMAXPROCS=4)
go_mounts=(--mount "type=bind,source=$src,target=/source,readonly" --mount "type=bind,source=$build,target=/local-cache")
mark_phase public-go-module-warm
timeout --signal=TERM --kill-after=15s 6m docker run --rm --name "$warm" --label "$label" --pull never --network bridge --user "$uid:$gid" --read-only --tmpfs /tmp:rw,exec,nosuid,nodev,size=1073741824 --cap-drop ALL --security-opt no-new-privileges --cpus 2 --memory 2g "${go_env[@]}" -e GOPROXY=https://proxy.golang.org -e GOSUMDB=sum.golang.org "${go_mounts[@]}" --mount "type=bind,source=$mod,target=/go/pkg/mod" -w /source --entrypoint sh "$GO_ID" -ec 'go mod download; go mod verify'
mark_phase offline-go-compile
timeout --signal=TERM --kill-after=15s 5m docker run --rm --name "$compile" --label "$label" --pull never --network none --user "$uid:$gid" --read-only --tmpfs /tmp:rw,exec,nosuid,nodev,size=1073741824 --cap-drop ALL --security-opt no-new-privileges --cpus 2 --memory 2g "${go_env[@]}" -e GOPROXY=off -e GOSUMDB=off "${go_mounts[@]}" --mount "type=bind,source=$mod,target=/go/pkg/mod,readonly" --mount "type=bind,source=$out,target=/out" -w /source --entrypoint sh "$GO_ID" -ec 'go test -c -trimpath -tags channelpreferencesreview -o /out/channel-info.test ./cmd/phara'
[[ -s "$out/channel-info.test" ]]
mark_phase caddy-transform
python3 -B -I "$src/deploy/load/channel-favorite-browser-caddy-review.py" > "$out/Caddyfile"
[[ $(sha256sum "$out/Caddyfile"|cut -d' ' -f1) == ea95a54ebd176d117cc5d93b70d2d8a9f680c8f9f7d4b03a5f28e24fb058702d ]]
# Actual isolated dual PostgreSQL cluster runtime: first network-none namespace
# has only loopback, all remaining workloads join that exact ID. No host ports.
mark_phase fixed-pg-start
pg_common=(--pull never --label "$label" --user 999:999 --cap-drop ALL --security-opt no-new-privileges --memory 768m --memory-swap 768m --tmpfs /var/lib/postgresql/data:rw,nosuid,nodev,size=536870912,uid=999,gid=999,mode=0700 --tmpfs /var/run/postgresql:rw,nosuid,nodev,size=16777216,uid=999,gid=999,mode=0750 -e POSTGRES_PASSWORD=fixture-admin -e POSTGRES_INITDB_ARGS='--auth-host=scram-sha-256 --auth-local=trust --locale=C --encoding=UTF8')
wid=$(docker run -d --name "$workspace" --network none "${pg_common[@]}" -e POSTGRES_USER=phara_cluster_admin -e POSTGRES_DB=phara_tasks_fixture "$PG_ID" -p 55432 -c listen_addresses=127.0.0.1)
[[ $wid =~ ^[a-f0-9]{64}$ ]]
check_container(){ local n=$1 mode=$2 image=$3 id;id=$(docker container inspect -f '{{.Id}}' "$n");[[ $id =~ ^[a-f0-9]{64}$ && $(docker inspect -f '{{.HostConfig.NetworkMode}}|{{len .HostConfig.PortBindings}}|{{index .Config.Labels "phara.channel.info.browser"}}|{{.Image}}' "$id") == "$mode|0|$nonce|$image" ]]; }
check_container "$workspace" none "$PG_ID"
mid=$(docker run -d --name "$messenger" --network "container:$wid" "${pg_common[@]}" -e POSTGRES_USER=phara_messenger_bootstrap -e POSTGRES_DB=phara_messenger_fixture "$PG_ID" -p 55433 -c listen_addresses=127.0.0.1)
[[ $mid =~ ^[a-f0-9]{64}$ ]];check_container "$messenger" "container:$wid" "$PG_ID"
[[ $(docker exec "$wid" sh -ec 'wc -l < /proc/net/route') == 1 && $(docker exec "$mid" sh -ec 'wc -l < /proc/net/route') == 1 ]]
ready_pg(){ local id=$1 port=$2 role=$3 db=$4;for _ in $(seq 1 60);do if docker exec "$id" pg_isready -h 127.0.0.1 -p "$port" -U "$role" -d "$db" >/dev/null 2>&1;then return 0;fi;sleep .5;done;return 1; }
mark_phase fixed-pg-ready
ready_pg "$wid" 55432 phara_cluster_admin phara_tasks_fixture;ready_pg "$mid" 55433 phara_messenger_bootstrap phara_messenger_fixture
mark_phase fixed-pg-markers
w_nonce=$(openssl rand -hex 32);m_nonce=$(openssl rand -hex 32);[[ $w_nonce =~ ^[a-f0-9]{64}$ && $m_nonce =~ ^[a-f0-9]{64}$ && $w_nonce != "$m_nonce" ]]
psqlw(){ docker exec -i -e PGPASSWORD=fixture-admin "$wid" psql -XAtq -w -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 55432 -U phara_cluster_admin -d phara_tasks_fixture "$@"; }
psqlm(){ docker exec -i -e PGPASSWORD=fixture-admin "$mid" psql -XAtq -w -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 55433 -U phara_messenger_bootstrap -d phara_messenger_fixture "$@"; }
[[ $(psqlw -c "SELECT current_database()='phara_tasks_fixture' AND current_user='phara_cluster_admin' AND inet_server_addr()='127.0.0.1'::inet AND inet_server_port()=55432 AND current_setting('server_version_num')='170012' AND NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara') AND NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='phara')") == t ]]
[[ $(psqlm -c "SELECT current_database()='phara_messenger_fixture' AND current_user='phara_messenger_bootstrap' AND inet_server_addr()='127.0.0.1'::inet AND inet_server_port()=55433 AND current_setting('server_version_num')='170012' AND NOT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara_messenger') AND NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='messenger')") == t ]]
psqlw -v "nonce=$w_nonce" <<'SQL'
BEGIN;
CREATE ROLE phara LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD 'fixture';
CREATE TABLE public.phara_fixed_fixture_marker(singleton boolean PRIMARY KEY CHECK(singleton),nonce text NOT NULL CHECK(nonce ~ '^[a-f0-9]{64}$'));
INSERT INTO public.phara_fixed_fixture_marker VALUES(true, :'nonce');
COMMIT;
SQL
psqlm -v "nonce=$m_nonce" <<'SQL'
BEGIN;
CREATE ROLE phara_messenger LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD 'fixture';
CREATE TABLE public.phara_fixed_messenger_fixture_marker(singleton boolean PRIMARY KEY CHECK(singleton),nonce text NOT NULL CHECK(nonce ~ '^[a-f0-9]{64}$'));
INSERT INTO public.phara_fixed_messenger_fixture_marker VALUES(true, :'nonce');
COMMIT;
SQL
# Only exact fixture scopes passed to the actual normal Go fixed allocators.
mark_phase go-fixture-server
server_id=$(docker run -d --pull never --name "$server" --label "$label" --network "container:$wid" --user "$uid:$gid" --read-only --tmpfs /tmp:rw,exec,nosuid,nodev,size=1073741824 --cap-drop ALL --security-opt no-new-privileges --memory 1g --cpus 2 -e HOME=/tmp -e GOMAXPROCS=4 -e PHARA_CHANNEL_INFO_BROWSER_FIXTURE=1 -e PHARA_CHANNEL_INFO_WEB_DIR=/source/web/dist -e "PHARA_FIXED_WORKSPACE_FIXTURE_NONCE=$w_nonce" -e "PHARA_FIXED_MESSENGER_FIXTURE_NONCE=$m_nonce" -e PHARA_TEST_TASKS_DATABASE_URL=postgres://phara_cluster_admin:fixture-admin@127.0.0.1:55432/phara_tasks_fixture?sslmode=disable -e PHARA_TEST_MESSENGER_DATABASE_URL=postgres://phara_messenger_bootstrap:fixture-admin@127.0.0.1:55433/phara_messenger_fixture?sslmode=disable --mount "type=bind,source=$src,target=/source,readonly" --mount "type=bind,source=$out,target=/out,readonly" -w /source/cmd/phara --entrypoint /out/channel-info.test "$GO_ID" -test.v -test.run '^TestChannelInfoMetadataReviewBrowserServer$' -test.timeout=200s)
[[ $server_id =~ ^[a-f0-9]{64}$ ]];check_container "$server" "container:$wid" "$GO_ID"
for _ in $(seq 1 100);do if grep -Fq 'actual current Workspace72/Messenger11 browser review listeners ready' <<< "$(docker logs "$server" 2>&1)";then break;fi;[[ $(docker inspect -f '{{.State.Running}}' "$server") == true ]];sleep .5;done
grep -Fq 'actual current Workspace72/Messenger11 browser review listeners ready' <<< "$(docker logs "$server" 2>&1)"
# Existing Caddy gateway with only isolated address substitutions. Synthetic key
# is the deterministic dedicated fixture key, not any user or service secret.
mark_phase isolated-caddy
gateway=$(python3 -B -c 'import base64;print(base64.b64encode(bytes([1])*32).decode())')
caddy_id=$(docker run -d --pull never --name "$caddy" --label "$label" --network "container:$wid" --user "$uid:$gid" --read-only --tmpfs /tmp:rw,nosuid,nodev,size=268435456 --cap-drop ALL --security-opt no-new-privileges --memory 256m -e HOME=/tmp -e XDG_CONFIG_HOME=/tmp/config -e XDG_DATA_HOME=/tmp/data -e PHARA_SITE=http://127.0.0.1:19081 -e "PHARA_GATEWAY_KEY=$gateway" --mount "type=bind,source=$out/Caddyfile,target=/etc/caddy/Caddyfile,readonly" --entrypoint caddy "$CADDY_ID" run --config /etc/caddy/Caddyfile --adapter caddyfile)
[[ $caddy_id =~ ^[a-f0-9]{64}$ ]];check_container "$caddy" "container:$wid" "$CADDY_ID"
# One browser run only. Real signed HTTP flow, no response interception.
mark_phase compiled-browser
timeout --signal=TERM --kill-after=15s 150s docker run --name "$browser" --pull never --label "$label" --network "container:$wid" --user "$uid:$gid" --read-only --tmpfs /tmp:rw,exec,nosuid,nodev,size=536870912 --shm-size 256m --cap-drop ALL --security-opt no-new-privileges --memory 2g --cpus 2 -e HOME=/tmp -e PHARA_CHANNEL_INFO_BROWSER_FIXTURE=1 --mount "type=bind,source=$src,target=/source,readonly" --mount "type=bind,source=$src/deploy/load/node_modules,target=/deps,readonly" --entrypoint sh "$BROWSER_ID" -ec '
 [ "$(wc -l < /proc/net/route)" = 1 ] || exit 2
 export PHARA_LOAD_BROWSER=$(node -p "require(\"/deps/playwright-core\").chromium.executablePath()")
 test -x "$PHARA_LOAD_BROWSER"
 "$PHARA_LOAD_BROWSER" --no-sandbox --version | grep -F "159.0.8154.6"
 node -e "(async()=>{for(let i=0;i<40;i++){try{if((await fetch(\"http://127.0.0.1:19081/readyz\",{signal:AbortSignal.timeout(1000)})).ok)return}catch{};await new Promise(r=>setTimeout(r,250))}process.exit(1)})()"
 exec node /source/deploy/load/channel-info-metadata-browser-review.mjs
' | tee "$run/browser.log"
check_container "$browser" "container:$wid" "$BROWSER_ID"
grep -Fxq 'PASS actual current compiled ChannelInfo desktop/mobile OFF/ON via signed Caddy+Workspace72/Messenger11: durable header/handle/favorite, held HTTP ACK, stale CAS, membership/DM, draft and account scope' "$run/browser.log"
mark_phase go-allocator-cleanup
[[ $(timeout 30s docker wait "$server") == 0 ]]
docker logs "$server" > "$run/go.log" 2>&1
grep -Eq '^--- PASS: TestChannelInfoMetadataReviewBrowserServer \([0-9.]+s\)$' "$run/go.log";! grep -Eq '^--- SKIP:|^--- FAIL:' "$run/go.log"
# Actual allocator OID-bound cleanup already executed; verify both fixed DBs
# absent and original markers/ordinary roles still exact before container cleanup.
mark_phase fixed-pg-cleanup-verification
[[ $(psqlw -v "nonce=$w_nonce" <<'SQL'
SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='phara') AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara' AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND (SELECT count(*) FROM public.phara_fixed_fixture_marker)=1 AND EXISTS(SELECT 1 FROM public.phara_fixed_fixture_marker WHERE singleton AND nonce=:'nonce');
SQL
) == t ]]
[[ $(psqlm -v "nonce=$m_nonce" <<'SQL'
SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='messenger') AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara_messenger' AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND (SELECT count(*) FROM public.phara_fixed_messenger_fixture_marker)=1 AND EXISTS(SELECT 1 FROM public.phara_fixed_messenger_fixture_marker WHERE singleton AND nonce=:'nonce');
SQL
) == t ]]
echo 'PASS exact current isolated ChannelInfo compiled browser plus both fixed allocator cleanups; no host ports.'
