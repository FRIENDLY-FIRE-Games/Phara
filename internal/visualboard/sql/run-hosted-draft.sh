#!/usr/bin/env bash
# Disposable GitHub-hosted PostgreSQL only. No host ports, secrets, or live schema.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../../.." && pwd -P)
nonce=$(openssl rand -hex 6)
work=$(mktemp -d /tmp/phara-board-draft.XXXXXXXX)
[[ "$nonce" =~ ^[0-9a-f]{12}$ && "$work" =~ ^/tmp/phara-board-draft\.[A-Za-z0-9]{8}$ ]]
name="phara-board-draft-$nonce"
database="phara_visual_board_fixture_$nonce"
label="phara.visual-board-draft=$nonce"
if docker container inspect "$name" >/dev/null 2>&1; then exit 2; fi
container=
cleanup(){
    rc=$?; trap - EXIT
    if [[ -z "$container" && -f "$work/cid" ]]; then container=$(<"$work/cid"); fi
    if [[ "$container" =~ ^[0-9a-f]{64}$ ]] && [[ "$(docker container inspect -f '{{index .Config.Labels "phara.visual-board-draft"}}:{{.Name}}' "$container" 2>/dev/null || true)" == "$nonce:/$name" ]]; then
        docker rm -fv "$container" >/dev/null || rc=1
    fi
    if [[ "$work" =~ ^/tmp/phara-board-draft\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then
        rm -f -- "$work/cid" "$work/a.log" "$work/b.log" "$work/board.test"
        rmdir -- "$work" || rc=1
    fi
    exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Same exact PostgreSQL version as Phara CI, but truly isolated networking and
# no external database port; psql runs inside this disposable container.
docker run -d --name "$name" --cidfile "$work/cid" --label "$label" --network none \
    --memory 384m --env "POSTGRES_DB=$database" --env POSTGRES_USER=phara \
    --env POSTGRES_PASSWORD=fixture --env PGPORT=55689 \
    --mount "type=bind,src=$repo/internal/visualboard/sql,dst=/fixture,readonly" \
    postgres:17.12 postgres -p 55689 -c listen_addresses=127.0.0.1 -c shared_buffers=32MB >/dev/null
container=$(<"$work/cid")
[[ "$container" =~ ^[0-9a-f]{64}$ ]]
[[ "$(docker container inspect -f '{{index .Config.Labels "phara.visual-board-draft"}}:{{.Name}}:{{.HostConfig.NetworkMode}}' "$container")" == "$nonce:/$name:none" ]]
psql_run(){
    local app=$1; shift
    docker exec -i -e "PGAPPNAME=$app" -e PGPASSWORD=fixture "$container" \
        psql -X -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 55689 -U phara -d "$database" "$@"
}
for i in $(seq 1 60); do
    if psql_run admission -Atqc 'SELECT 1' >/dev/null 2>&1; then break; fi
    sleep 1
done
[[ "$(psql_run admission -Atqc 'SELECT current_database()')" == "$database" ]]
psql_run fixture -f /fixture/schema_draft_fixture.sql
# The single-session fixture rolled back; the concurrency fixture uses a new
# empty schema inside this same owned synthetic database, never public tables.
[[ "$(psql_run admission -Atqc "SELECT NOT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='visualboard_fixture') AND to_regclass('public.phara_spaces') IS NULL AND to_regclass('public.phara_accounts') IS NULL")" == t ]]
psql_run setup <<'SQL'
BEGIN;
CREATE SCHEMA visualboard_fixture;
SET LOCAL search_path=visualboard_fixture,pg_catalog;
CREATE TABLE phara_spaces (id bigint PRIMARY KEY);
CREATE TABLE phara_accounts (id bigint PRIMARY KEY);
INSERT INTO phara_spaces VALUES (1);
INSERT INTO phara_accounts VALUES (1),(2);
\i /fixture/schema_draft.sql
INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_edit) VALUES(1,true,true,true);
-- The lock holder itself observes the waiting backend, then releases. A slow
-- runner cannot miss a short fixed overlap; timeout is a hard test failure.
CREATE FUNCTION fixture_wait_for_blocked(waiter text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    FOR i IN 1..200 LOOP
        PERFORM pg_stat_clear_snapshot();
        IF EXISTS(SELECT 1 FROM pg_stat_activity w WHERE w.application_name=waiter AND w.wait_event_type='Lock' AND pg_backend_pid()=ANY(pg_blocking_pids(w.pid))) THEN
            RAISE NOTICE 'Observed blocked synthetic concurrent transaction';
            RETURN;
        END IF;
        PERFORM pg_sleep(0.1);
    END LOOP;
    RAISE EXCEPTION 'expected waiter was not blocked by fixture transaction';
END $$;
COMMIT;
SQL

# Wait until the holder is polling for its waiter. Its SQL function verifies
# PostgreSQL actual blocking relation and releases only after observing it.
wait_for_holder(){
    local holder=$1
    for i in $(seq 1 60); do
        if [[ "$(psql_run observe -Atqc "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE application_name='$holder' AND wait_event_type='Timeout' AND wait_event='PgSleep')")" == t ]]; then return 0; fi
        sleep 0.1
    done
    echo 'Expected fixture transaction did not acquire its lock' >&2; return 1
}
join_pair(){
    local a=$1 b=$2
    local rc=0
    wait "$a" || rc=1
    wait "$b" || rc=1
    if (( rc )); then cat -- "$work/a.log" "$work/b.log" >&2; return 1; fi
}

# Concurrent lazy-create: DISTINCT candidate UUIDs, same space. B waits on A's
# unique index and reads the one committed stable UUID, not its own candidate.
psql_run create_a >"$work/a.log" 2>&1 <<'SQL' &
BEGIN;
SET LOCAL search_path=visualboard_fixture,pg_catalog;
SET LOCAL statement_timeout='30s';
INSERT INTO phara_visual_boards(id,space_id) VALUES('10000000-0000-4000-8000-000000000001',1) ON CONFLICT(space_id) DO NOTHING;
SELECT fixture_wait_for_blocked('create_b');
COMMIT;
SQL
a=$!
wait_for_holder create_a
psql_run create_b >"$work/b.log" 2>&1 <<'SQL' &
BEGIN;
SET LOCAL search_path=visualboard_fixture,pg_catalog;
SET LOCAL statement_timeout='30s'; SET LOCAL lock_timeout='15s';
INSERT INTO phara_visual_boards(id,space_id) VALUES('10000000-0000-4000-8000-000000000002',1) ON CONFLICT(space_id) DO NOTHING;
DO $$ BEGIN
    IF (SELECT count(*) FROM phara_visual_boards WHERE space_id=1)<>1 OR
       (SELECT id FROM phara_visual_boards WHERE space_id=1)<>'10000000-0000-4000-8000-000000000001'::uuid THEN
        RAISE EXCEPTION 'concurrent lazy create changed stable board identity';
    END IF;
END $$;
COMMIT;
SQL
b=$!
join_pair "$a" "$b"
echo 'Concurrent one-board-per-space PASS (observed real lock wait)'

# Concurrent receipt replay: transaction A creates seq1 with typed result.
# B waits on the board lock, then sees the exact already committed receipt;
# it does not allocate another sequence or advance the object version.
psql_run operation_a >"$work/a.log" 2>&1 <<'SQL' &
BEGIN;
SET LOCAL search_path=visualboard_fixture,pg_catalog;
SET LOCAL statement_timeout='30s';
SELECT space_id FROM phara_board_policy WHERE space_id=1 FOR SHARE;
SELECT id FROM phara_visual_boards WHERE space_id=1 FOR UPDATE;
INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256)
VALUES('10000000-0000-4000-8000-000000000001',1,1,1,'10000000-0000-4000-8000-000000000010','10000000-0000-4000-8000-000000000011',decode(repeat('ab',32),'hex'));
INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation)
VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000020','sticky',1,0,0,100,100,0);
INSERT INTO phara_board_operation_targets VALUES('10000000-0000-4000-8000-000000000001',1,1,'10000000-0000-4000-8000-000000000020',1,'created');
SELECT fixture_wait_for_blocked('operation_retry');
COMMIT;
SQL
a=$!
wait_for_holder operation_a
psql_run operation_retry >"$work/b.log" 2>&1 <<'SQL' &
BEGIN;
SET LOCAL search_path=visualboard_fixture,pg_catalog;
SET LOCAL statement_timeout='30s'; SET LOCAL lock_timeout='15s';
SELECT space_id FROM phara_board_policy WHERE space_id=1 FOR SHARE;
SELECT id FROM phara_visual_boards WHERE space_id=1 FOR UPDATE;
DO $$
DECLARE
    r phara_board_operations%ROWTYPE;
BEGIN
    SELECT * INTO STRICT r FROM phara_board_operations WHERE board_id='10000000-0000-4000-8000-000000000001' AND generation=1 AND actor_id=1 AND op_id='10000000-0000-4000-8000-000000000011';
    IF r.seq<>1 OR r.request_sha256<>decode(repeat('ab',32),'hex') OR r.request_sha256=decode(repeat('cd',32),'hex') OR
       (SELECT revision FROM phara_visual_boards WHERE id=r.board_id)<>1 OR
       (SELECT count(*) FROM phara_board_operation_targets WHERE board_id=r.board_id AND seq=r.seq AND object_revision=1 AND action='created')<>1 OR
       (SELECT count(*) FROM phara_board_operations WHERE board_id=r.board_id)<>1 THEN
        RAISE EXCEPTION 'concurrent retry did not see original committed receipt';
    END IF;
END $$;
COMMIT;
SQL
b=$!
join_pair "$a" "$b"
psql_run verify <<'SQL'
SET search_path=visualboard_fixture,pg_catalog;
DO $$ BEGIN
    IF (SELECT count(*) FROM phara_visual_boards)<>1 OR (SELECT revision FROM phara_visual_boards)<>1 OR
       (SELECT count(*) FROM phara_board_operations)<>1 OR (SELECT count(*) FROM phara_board_operation_targets)<>1 OR
       (SELECT revision FROM phara_board_objects)<>1 THEN RAISE EXCEPTION 'retry mutated the board'; END IF;
END $$;
SQL
echo 'Concurrent receipt retry PASS (observed real lock wait, exact one sequence)'

# Compile the actual Go repository test with the same standard Go image as
# Phara CI and no credentials. Execute the static binary INSIDE the already
# isolated PostgreSQL container: no PG host port or external DB connection.
docker run --rm -e CGO_ENABLED=0 -e GOTOOLCHAIN=local -e GOPROXY=https://proxy.golang.org -e GOSUMDB=sum.golang.org \
    --mount "type=bind,src=$repo,dst=/src,readonly" --mount "type=bind,src=$work,dst=/out" -w /src \
    golang:1.27-bookworm go test -mod=readonly -c -o /out/board.test ./internal/visualboard
[[ -f "$work/board.test" && ! -L "$work/board.test" ]]
docker cp "$work/board.test" "$container:/tmp/board.test"
docker exec -e GITHUB_ACTIONS=true -e RUNNER_ENVIRONMENT=github-hosted \
    -e "PHARA_BOARD_TEST_DSN=postgres://phara:fixture@127.0.0.1:55689/$database?sslmode=disable" \
    "$container" /tmp/board.test -test.run '^(TestRepositoryHostedDraft|TestDraftPresentation|TestCollaboration.*|TestPresentationRepositoryPlan|TestDraftLiveHTTPDecode|TestTransformAdmissionRequiresBoundRepository|TestDraftGoYjsProjectionIsNotValidation|TestDraftTextObjectRequest)$' -test.v -test.count=1
