#!/usr/bin/env bash
# Real pg_dump/pg_restore on fresh named disposable CI fixture DBs only.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${PHARA_RANK_BACKUP_REHEARSAL:-} == 1 ]] || { echo 'Dedicated CI fixture only' >&2; exit 1; }
source deploy/load/self-hosted-go-cache.sh
pg_image=postgres:17.12@sha256:6114b760ee2297b648beb51c25a7beb32c5096e4a7c20d9f74191a58f6206934
base=(run --rm -i --network host -e PGPASSWORD=fixture "$pg_image")
docker "${base[@]}" createdb -h 127.0.0.1 -U phara phara_rank_compatibility_fixture
docker "${base[@]}" createdb -h 127.0.0.1 -U phara phara_rank_recovery_fixture
archive=$(mktemp "${RUNNER_TEMP:?}/phara-rank-fixture.XXXXXX")
cleanup() { rm -f -- "$archive"; docker rm -f phara-rank-recovery-ci >/dev/null 2>&1 || true; }
trap cleanup EXIT
phara_go_run --rm --name phara-rank-recovery-ci --network host \
  -v "$GITHUB_WORKSPACE:/src" -w /src \
  -e PHARA_RANK_SCHEMA_COMPATIBILITY_FIXTURE=1 -e PHARA_RANK_BACKUP_REHEARSAL=1 -e PGHOST=127.0.0.1 -e PGUSER=phara -e PGPASSWORD=fixture \
  -e PGDATABASE=phara_rank_compatibility_fixture -e PGSSLMODE=disable \
  golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e go test -mod=readonly ./internal/auth -run '^TestRankedSchemaCompatibilityFixture$' -count=1 -v &
fixture=$!
for i in $(seq 1 180); do
  if curl -fsS http://127.0.0.1:18098/fixture/backup-ready >/dev/null 2>&1; then break; fi
  kill -0 "$fixture" || { wait "$fixture"; exit 1; }
  sleep 1
done
curl -fsS http://127.0.0.1:18098/fixture/backup-ready >/dev/null
docker "${base[@]}" pg_dump -h 127.0.0.1 -U phara --format=custom --no-owner --no-acl phara_rank_compatibility_fixture > "$archive"
test -s "$archive"
sha256sum "$archive"
docker "${base[@]}" pg_restore -h 127.0.0.1 -U phara --exit-on-error --no-owner --no-acl -d phara_rank_recovery_fixture < "$archive"
curl -fsS -X POST http://127.0.0.1:18098/fixture/restore-done >/dev/null
wait "$fixture"
