#!/usr/bin/env bash
# Source-only entrypoint for an explicitly authorized GitHub-hosted synthetic job.
# Exact final 9f02 official 72/11 -> 74/13 recovery and authenticated readiness; hosted only.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$(uname -s)" == Linux ]]
[[ "${PHARA_SCHEMA_PAIRED_HOSTED_FIXTURE:-}" == 1 && "${PHARA_QUIET_SCHEMA_SYNTHETIC:-}" == 1 && "${PHARA_PAIRED_MAINTENANCE_SYNTHETIC:-}" == 1 && "${PHARA_PAIRED_MAINTENANCE_MEDIA_SYNTHETIC:-}" == 1 && "${PHARA_FINAL_9F02_74_SYNTHETIC:-}" == 1 ]]
[[ -z "${DOCKER_HOST:-}" && -z "${DOCKER_CONTEXT:-}" && -z "${SSH_AUTH_SOCK:-}" ]]
[[ "${1:-}" =~ ^[0-9a-f]{64}$ && "$(git rev-parse HEAD)" == "$1" && -z "$(git status --porcelain --untracked-files=all)" ]]
[[ "$(docker context show)" == default && "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock && -z "$(docker ps -q)" ]]
product=9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c
fixture_dir="$PWD/deploy/load/schema-paired-normal-m072-review"
root="$RUNNER_TEMP/.worktrees"
[[ ! -e "$root" ]]
mkdir -m 700 "$root"
(umask 022; git worktree add --detach "$root/old" e18d3d6276430d857f4da5ea544a117c699c8311bf9115a0125b35cc63cd0e06; git worktree add --detach "$root/target" "$product"; git worktree add --detach "$root/fixture" a45ecfd91f709314e8666c68af86fa4a09d30db72842b21e86b50337db6dea12)
mkdir -m 700 "$root/local-test-cache" "$root/local-test-cache/go-mod" "$root/local-test-cache/go-build"
source_dir="$root/target/deploy/load/schema-paired-normal-m072-review"
(cd "$root/fixture/deploy/load/schema-paired-normal-m072-review"; sha256sum --strict -c source.sha256; sha256sum --strict -c source.m011.sha256; sha256sum --strict -c source.m013.sha256; sha256sum --strict -c source.maintenance.sha256; sha256sum --strict -c source.integrated-media.sha256)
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
# Artifact transport and receipt were independently verified by the prior
# credential-free acquisition step; verify them again from the exact product.
official="$RUNNER_TEMP/official-final-9f02-74"
archive="$official/phara-backup-image.tar.gz"
receipt="$official/phara-deploy-identities.json"
receipt_sha=b089f231a7069f292e9f89907630133b95f8c21408f6675fbc10a00cb7d6edfb
printf '%s\n' "$receipt_sha  $receipt" | sha256sum --strict -c
python3 -IB "$root/target/deploy/verify-deploy-images.py" ensure "$official" "$product"
python3 -IB "$root/target/deploy/verify-deploy-images.py" verify-present "$official" "$product"
export PHARA_INTEGRATED_TARGET_IMAGE=$(docker image inspect -f '{{.Id}}' "phara:$product")
[[ "$PHARA_INTEGRATED_TARGET_IMAGE" == sha256:5c12a4429fd8f33cfd60d80af16c5e33f050c6d5fe86660962cca7cc9ecd9828 ]]
[[ $(docker image inspect -f '{{.Id}}' "phara-backup:$product") == sha256:a81d4afca81e3ac1ca7d2011b26d894abd57bd0707b9fe6feaa398718ba7f6a2 ]]
# Only the old runtime is rebuilt from its exact admitted source. The target
# app and backup images are never rebuilt or retagged in this test.
source="$root/old"; revision=$(git -C "$source" rev-parse HEAD); tag="phara-integrated-media:$revision"
docker build --platform linux/amd64 --label "org.opencontainers.image.revision=$revision" --tag "$tag" "$source" >/dev/null
[[ $(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}:{{.Config.User}}' "$tag") == "$revision:10001:10001" ]]
export PHARA_INTEGRATED_OLD_IMAGE=$(docker image inspect -f '{{.Id}}' "$tag")
[[ "$PHARA_INTEGRATED_OLD_IMAGE" =~ ^sha256:[0-9a-f]{64}$ ]]
sfu_ref=livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c
sfu_child=livekit/livekit-server@sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f
docker buildx imagetools inspect --raw "$sfu_ref" > "$RUNNER_TEMP/paired-sfu-index.json"
docker buildx imagetools inspect --raw "$sfu_child" > "$RUNNER_TEMP/paired-sfu-child.json"
docker pull --platform linux/amd64 "$sfu_ref" >/dev/null
docker image inspect -f '{"id":{{json .Id}},"os":{{json .Os}},"architecture":{{json .Architecture}},"repoDigests":{{json .RepoDigests}}}' "$sfu_ref" > "$RUNNER_TEMP/paired-sfu-image.json"
export PHARA_INTEGRATED_SFU_ID=$(python3 -IB "$root/target/deploy/load/messenger-ordinary-sfu-image.py" "$RUNNER_TEMP/paired-sfu-index.json" "$RUNNER_TEMP/paired-sfu-child.json" "$RUNNER_TEMP/paired-sfu-image.json")
[[ $PHARA_INTEGRATED_SFU_ID =~ ^sha256:[a-f0-9]{64}$ ]]
docker pull --platform linux/amd64 caddy:2.11.9-alpine >/dev/null
export PHARA_INTEGRATED_CADDY_ID=$(docker image inspect -f '{{.Id}}' caddy:2.11.9-alpine)
[[ $PHARA_INTEGRATED_CADDY_ID =~ ^sha256:[a-f0-9]{64}$ ]]
# Read-only HTTPS readiness reuses the already proven isolated ingress,
# no duplicate browser installation or decoded audio scenarios.
export GITHUB_WORKSPACE="$root/target"
for bin in certutil openssl curl ip nsenter setpriv sudo;do command -v "$bin" >/dev/null;done
# From here no dependency pulls or externally routed fixture network.
timeout --signal=TERM --kill-after=60s 75m python3 -B "$fixture_dir/run-final-official-9f02-hosted-review.py" --revision "$product" --product-source "$root/target" --old-source "$root/old" --fixture-source "$root/fixture" --cache "$root/local-test-cache" --backup-archive "$archive" --backup-receipt "$receipt" --backup-receipt-sha "$receipt_sha"
