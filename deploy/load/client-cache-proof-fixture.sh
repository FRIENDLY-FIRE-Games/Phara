#!/usr/bin/env bash
# Disposable hosted-only fixture. No user/production DB, cert trust-store change,
# persistent service, runtime route, secrets or production migration activation.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted && ${RUNNER_OS:-} == Linux ]] || { echo 'Hosted Linux fixture required' >&2; exit 1; }
[[ ${GITHUB_RUN_ID:-} =~ ^[0-9]+$ && ${GITHUB_RUN_ATTEMPT:-} =~ ^[0-9]+$ ]] || { echo 'Exact hosted run identity required' >&2; exit 1; }
[[ $(node -p 'process.versions.node.split(".")[0]') == 24 ]] || { echo 'Node 24 required' >&2; exit 1; }
# Use the exact Go toolchain from go.mod, through Go's verified toolchain
# distribution. No new setup action/version or arbitrary downloaded executable.
export GOTOOLCHAIN=go1.27.5
[[ $(go env GOVERSION) == go1.27.5 ]] || { echo 'Exact Go toolchain required' >&2; exit 1; }
name="phara-cache-proof-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}"
owned=''
cleanup() {
  if [[ $owned =~ ^[0-9a-f]{64}$ ]]; then docker rm -f "$owned" >/dev/null || true; fi
}
trap cleanup EXIT
# Existing exact PostgreSQL fixture image/version; fixed loopback nondefault port,
# collision fails instead of contacting any preexisting database.
owned=$(docker run --detach --rm --name "$name" --memory=768m --cpus=2 \
  -p 127.0.0.1:55439:5432 \
  -e POSTGRES_DB=phara_restoration_authority_fixture \
  -e POSTGRES_USER=phara_fixture -e POSTGRES_PASSWORD=fixture \
  postgres:17.12 -c shared_buffers=64MB -c max_connections=12)
[[ $owned =~ ^[0-9a-f]{64}$ ]] || { echo 'Owned PostgreSQL identity missing' >&2; exit 1; }
[[ $(docker port "$owned" 5432/tcp) == '127.0.0.1:55439' ]] || { echo 'Exact loopback mapping missing' >&2; exit 1; }
ready=false
for _ in $(seq 1 30); do
  if docker exec "$owned" pg_isready -h 127.0.0.1 -U phara_fixture -d phara_restoration_authority_fixture >/dev/null 2>&1; then ready=true; break; fi
  sleep 1
done
[[ $ready == true ]] || { echo 'Owned PostgreSQL unavailable' >&2; exit 1; }
export DATABASE_URL='postgres://phara_fixture:fixture@127.0.0.1:55439/phara_restoration_authority_fixture?sslmode=disable'
export PHARA_AUTH_KEY='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='
# Force empty fixture-only schema and explicit local-only test opt-in.
go run ./cmd/phara migrate
export PHARA_TEST_RESTORATION_AUTHORITY_FIXTURE=1
export PHARA_TEST_RESTORATION_AUTHORITY_DATABASE_URL="$DATABASE_URL"
if ! output=$(go test ./internal/auth -run '^TestWorkspaceRestorationAuthorityDraftFixture$' -count=1 -v 2>&1); then printf '%s\n' "$output" >&2; exit 1; fi
printf '%s\n' "$output"
grep -Fq 'actual PG + TLS + host adapter + encrypted vault with revoke/rejoin PASS' <<<"$output"
grep -Eq '^--- PASS: TestWorkspaceRestorationAuthorityDraftFixture ' <<<"$output"
