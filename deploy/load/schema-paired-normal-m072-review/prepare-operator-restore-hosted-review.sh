#!/usr/bin/env bash
# Source-only entrypoint for an explicitly authorized GitHub-hosted synthetic job.
# Paired maintenance actual disposable rehearsal only; never executed on local/production hosts.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$(uname -s)" == Linux ]]
[[ "${PHARA_SCHEMA_PAIRED_HOSTED_FIXTURE:-}" == 1 && "${PHARA_QUIET_SCHEMA_SYNTHETIC:-}" == 1 && "${PHARA_PAIRED_MAINTENANCE_SYNTHETIC:-}" == 1 ]]
[[ "${PHARA_OPERATOR_RESTORE_SYNTHETIC:-}" == 1 && ! -e /opt/phara ]]
[[ -z "${DOCKER_HOST:-}" && -z "${DOCKER_CONTEXT:-}" && -z "${SSH_AUTH_SOCK:-}" ]]
[[ "${1:-}" =~ ^[0-9a-f]{64}$ && "$(git rev-parse HEAD)" == "$1" && -z "$(git status --porcelain --untracked-files=all)" ]]
[[ "$(docker context show)" == default && "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock && -z "$(docker ps -q)" ]]
root="$RUNNER_TEMP/.worktrees"
[[ ! -e "$root" ]]
mkdir -m 700 "$root"
(umask 022; git worktree add --detach "$root/old" ffe4c61b93ba5744c28b17e692ccf68de8f1c4f29acad4e97c3134e35990dc4c; git worktree add --detach "$root/target" "$1")
mkdir -m 700 "$root/local-test-cache" "$root/local-test-cache/go-mod" "$root/local-test-cache/go-build"
source_dir="$root/target/deploy/load/schema-paired-normal-m072-review"
(cd "$source_dir"; sha256sum --strict -c source.sha256; sha256sum --strict -c source.m011.sha256; sha256sum --strict -c source.m013.sha256; sha256sum --strict -c source.maintenance.sha256; sha256sum --strict -c source.operator-restore.sha256)
PG_REF=postgres@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57
PG_ID=sha256:4b444e65387d720c34e85ca9a6ae6b1c232d0d02d23f874dbaf8779a34c35359
GO_REF=golang@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
GO_ID=sha256:0a8feea804651ce50932b36253b27566fe2bdca8289455a324aae2da2375dbce
# Explicit public, immutable dependency warm only. No private checkout token/credential passed into containers.
docker pull --platform linux/amd64 "$PG_REF"
docker pull --platform linux/amd64 "$GO_REF"
[[ "$(docker image inspect --format '{{.Id}}' "$PG_REF")" == "$PG_ID" && "$(docker image inspect --format '{{.Id}}' "$GO_REF")" == "$GO_ID" ]]
for source in "$root/old" "$root/target"; do
docker run --rm --pull never --network bridge --user "$(id -u):$(id -g)" --read-only --tmpfs /tmp:rw,exec,nosuid,nodev,size=1073741824 --cap-drop ALL --security-opt no-new-privileges --cpus 2 --memory 2g -e HOME=/tmp -e GOTOOLCHAIN=local -e GOPROXY=https://proxy.golang.org -e GOSUMDB=sum.golang.org -e GOFLAGS=-mod=readonly -e GOMODCACHE=/go/pkg/mod -e GOCACHE=/local-cache --mount "type=bind,source=$source,target=/src,readonly" --mount "type=bind,source=$root/local-test-cache/go-mod,target=/go/pkg/mod" --mount "type=bind,source=$root/local-test-cache/go-build,target=/local-cache" -w /src --entrypoint sh "$GO_ID" -ec 'go mod download; go mod verify'
done
recipe="$RUNNER_TEMP/maintenance-fixture-backup.Dockerfile"
archive="$RUNNER_TEMP/maintenance-fixture-backup.tar.gz"
receipt="$RUNNER_TEMP/maintenance-fixture-backup-receipt.json"
python3 -B -I "$source_dir/hosted-backup-identity.review.py" recipe "$root/target" "$1" "$recipe"
docker build --platform linux/amd64 --pull=false --file "$recipe" --label "org.opencontainers.image.revision=$1" --label phara.fixture.schema-paired=true --tag "phara-backup:$1" "$root/target"
docker save "phara-backup:$1" | gzip -n > "$archive"
python3 -B -I "$source_dir/hosted-backup-identity.review.py" derive "$root/target" "$1" "$archive" > "$receipt"
chmod 600 "$receipt"
receipt_sha=$(sha256sum "$receipt" | cut -d' ' -f1)
# From here no dependency pulls or externally routed fixture network.
timeout --signal=TERM --kill-after=60s 50m python3 -B "$source_dir/run-operator-restore-hosted-review.py" --revision "$1" --old-source "$root/old" --cache "$root/local-test-cache" --backup-archive "$archive" --backup-receipt "$receipt" --backup-receipt-sha "$receipt_sha"
