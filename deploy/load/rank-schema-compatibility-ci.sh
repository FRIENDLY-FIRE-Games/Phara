#!/usr/bin/env bash
# Focused synthetic schema compatibility only. Fresh named CI database, never
# an application or production database. No migration is registered by this.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_RANK_SCHEMA_COMPATIBILITY_FIXTURE:-} == 1 ]] || { echo 'Dedicated CI fixture only' >&2; exit 1; }
source deploy/load/self-hosted-go-cache.sh
docker run --rm --network host -e PGPASSWORD=fixture postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934 createdb -h 127.0.0.1 -U phara phara_rank_compatibility_fixture
phara_go_run --rm --network host \
  -v "$GITHUB_WORKSPACE:/src" -w /src \
  -e PHARA_RANK_SCHEMA_COMPATIBILITY_FIXTURE=1 -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture \
  -e PGDATABASE=phara_rank_compatibility_fixture -e PGSSLMODE=disable \
  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go test -mod=readonly ./internal/auth -run '^TestRankedSchemaCompatibilityFixture$' -count=1 -v
