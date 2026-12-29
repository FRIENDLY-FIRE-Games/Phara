#!/usr/bin/env bash
# Focused opt-in CI gate only. Requires existing isolated CI PostgreSQL service
# postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934, locked Go/npm dependencies and Playwright's reviewed browser.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_KANBAN_RANK_FIXTURE:-} == 1 ]] || { echo 'Dedicated CI fixture only' >&2; exit 1; }
source deploy/load/self-hosted-go-cache.sh
docker run --rm --network host -e PGPASSWORD=fixture postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934 createdb -h 127.0.0.1 -U phara phara_kanban_rank_fixture
cleanup() { docker rm -f phara-kanban-rank-ci >/dev/null 2>&1 || true; }
trap cleanup EXIT
phara_go_run --rm --name phara-kanban-rank-ci --network host \
  -v "$GITHUB_WORKSPACE:/src" -w /src \
  -e PHARA_KANBAN_RANK_FIXTURE=1 -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture \
  -e PGDATABASE=phara_kanban_rank_fixture -e PGSSLMODE=disable \
  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go test -mod=readonly ./internal/auth -run '^TestKanban(ColumnRankFixture|RankNotRegistered)$' -count=1 -v &
fixture=$!
for i in $(seq 1 180); do
  if curl -fsS http://127.0.0.1:18097/fixture/ready >/dev/null 2>&1; then break; fi
  kill -0 "$fixture" || { wait "$fixture"; exit 1; }
  sleep 1
done
curl -fsS http://127.0.0.1:18097/fixture/ready >/dev/null
if [[ ${PHARA_RANK_USE_LOCKED_BROWSER:-} == 1 ]]; then
  env -u PHARA_LOAD_BROWSER -u PHARA_DND_BROWSER node deploy/load/kanban-column-rank-browser.mjs
else
  browser="$(command -v google-chrome || command -v chromium || true)"
  PHARA_LOAD_BROWSER="$browser" node deploy/load/kanban-column-rank-browser.mjs
fi
wait "$fixture"
