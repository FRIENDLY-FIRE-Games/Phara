#!/usr/bin/env bash
# Focused private CI gate only. Requires existing isolated CI PostgreSQL service
# postgres:17.12, locked Go/npm dependencies and Playwright's reviewed browser.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_KANBAN_RANK_FIXTURE:-} == 1 ]] || { echo 'Dedicated CI fixture only' >&2; exit 1; }
source deploy/load/self-hosted-go-cache.sh
docker run --rm --network host -e PGPASSWORD=fixture postgres:17.12 createdb -h 127.0.0.1 -U phara phara_kanban_rank_fixture
cleanup() { docker rm -f phara-kanban-rank-ci >/dev/null 2>&1 || true; }
trap cleanup EXIT
phara_go_run --rm --name phara-kanban-rank-ci --network host \
  -v "$GITHUB_WORKSPACE:/src" -w /src \
  -e PHARA_KANBAN_RANK_FIXTURE=1 -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture \
  -e PGDATABASE=phara_kanban_rank_fixture -e PGSSLMODE=disable \
  golang:1.27-bookworm go test ./internal/auth -run '^TestKanban(ColumnRankFixture|RankNotRegistered)$' -count=1 -v &
fixture=$!
for i in $(seq 1 180); do
  if curl -fsS http://127.0.0.1:18097/fixture/ready >/dev/null 2>&1; then break; fi
  kill -0 "$fixture" || { wait "$fixture"; exit 1; }
  sleep 1
done
curl -fsS http://127.0.0.1:18097/fixture/ready >/dev/null
browser="$(command -v google-chrome || command -v chromium || true)"
PHARA_LOAD_BROWSER="$browser" node deploy/load/kanban-column-rank-browser.mjs
wait "$fixture"
