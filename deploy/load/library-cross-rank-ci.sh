#!/usr/bin/env bash
# Focused GitHub-hosted CI only; fresh disposable DB and loopback fixture.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_TREE_RANK_FIXTURE:-} == 1 ]] || { echo 'Dedicated CI fixture only' >&2; exit 1; }
source deploy/load/self-hosted-go-cache.sh
docker run --rm --network host -e PGPASSWORD=fixture postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934 createdb -h 127.0.0.1 -U phara phara_tree_rank_fixture
cleanup() { docker rm -f phara-tree-rank-ci >/dev/null 2>&1 || true; }
trap cleanup EXIT
phara_go_run --rm --name phara-tree-rank-ci --network host \
  -v "$GITHUB_WORKSPACE:/src" -w /src \
  -e PHARA_TREE_RANK_FIXTURE=1 -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture \
  -e PGDATABASE=phara_tree_rank_fixture -e PGSSLMODE=disable \
  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go test -mod=readonly ./internal/auth -run '^Test(LibrarySiblingRankFixture|SiblingRankNotRegistered)$' -count=1 -v &
fixture=$!
for i in $(seq 1 180); do
  if curl -fsS http://127.0.0.1:18096/fixture/ready >/dev/null 2>&1; then break; fi
  kill -0 "$fixture" || { wait "$fixture"; exit 1; }
  sleep 1
done
curl -fsS http://127.0.0.1:18096/fixture/ready >/dev/null
env -u PHARA_LOAD_BROWSER -u PHARA_DND_BROWSER node deploy/load/library-sibling-rank-browser.mjs
wait "$fixture"
