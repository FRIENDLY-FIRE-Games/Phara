#!/usr/bin/env bash
# Explicitly opt-in; run only on a fresh isolated fixture PostgreSQL service.
set -euo pipefail
if [[ "${GITHUB_ACTIONS:-}" != true && "${PHARA_LOCAL_SYNTHETIC:-}" != 1 ]]; then
  echo 'Refusing: set PHARA_LOCAL_SYNTHETIC=1 only for freshly provisioned isolated fixture databases.' >&2
  exit 2
fi
: "${PHARA_TEST_PLATFORM_DATABASE_URL:?missing disposable fixture DSN}"
: "${PHARA_TEST_MESSENGER_DATABASE_URL:?missing disposable fixture DSN}"
# The Go harness independently parses and requires exact loopback fixture
# database names. Never print DSNs, and never create/drop or connect to a VPS.
if [[ -r /proc/meminfo ]]; then
  free_kib=$(awk '/^MemAvailable:/ {print $2}' /proc/meminfo)
  if [[ ! "$free_kib" =~ ^[0-9]+$ || "$free_kib" -lt 2097152 ]]; then
    echo 'Refusing: fewer than 2 GiB available memory on the isolated runner.' >&2
    exit 2
  fi
fi
export PHARA_MESSENGER_LOAD=1
# Optional variables (bounded and validated in Go): messages=100000,
# users=50, cycles=16, pace_ms=250. No hosted resources are created here.
go test ./cmd/phara -run '^TestPlatformContracts$' -v -count=1 -timeout 8m
