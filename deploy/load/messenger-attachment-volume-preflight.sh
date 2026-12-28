#!/usr/bin/env bash
# Real mount/capacity admission fixture, only on the disposable hosted runner.
# No production volumes, PostgreSQL service, real data or outbound network.
set -eEuo pipefail
umask 077
phase=runner-guard
trap 'printf "Attachment fixture failure: %s\\n" "$phase" >&2' ERR
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
phase=docker-endpoint
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
phase=fixture-revision
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
[[ "$revision" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]
image="phara-backup:$revision"
phase=fixture-image
image_id=$(docker image inspect --format '{{.Id}}' phara-backup:ci)
[[ "$image_id" =~ ^sha256:[0-9a-f]{64}$ && "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image_id")" == "$revision" ]]
phase=fixture-collision
if docker image inspect "$image" >/dev/null 2>&1; then echo 'Attachment fixture collision: image' >&2; exit 2; fi
volumes=(phara_messenger-postgres-data phara_messenger-attachment-space-probe)
for name in "${volumes[@]}"; do if docker volume inspect "$name" >/dev/null 2>&1; then echo 'Attachment fixture collision: volume' >&2; exit 2; fi; done
phase=fixture-scratch
work=$(mktemp -d /tmp/phara-attachment-preflight.XXXXXXXX)
nonce=$(openssl rand -hex 6)
[[ "$work" =~ ^/tmp/phara-attachment-preflight\.[A-Za-z0-9]{8}$ && "$nonce" =~ ^[0-9a-f]{12}$ ]]
label="phara.attachment-preflight=$nonce"
anchors=("phara-attachment-anchor-db-$nonce" "phara-attachment-anchor-probe-$nonce")
cleanup(){
  rc=$?;trap - EXIT ERR
  if [[ "$rc" != 0 ]]; then printf 'Attachment fixture stopped: %s\n' "$phase" >&2; fi
  for name in "${anchors[@]}"; do
    if [[ "$(docker container inspect --format '{{index .Config.Labels "phara.attachment-preflight"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker rm -fv "$name" >/dev/null || rc=1; fi
  done
  for name in "${volumes[@]}"; do
    if [[ "$(docker volume inspect --format '{{index .Labels "phara.attachment-preflight"}}' "$name" 2>/dev/null || true)" == "$nonce" ]]; then docker volume rm "$name" >/dev/null || rc=1; fi
  done
  if [[ "$(docker image inspect --format '{{.Id}}' "$image" 2>/dev/null || true)" == "$image_id" ]]; then docker image rm "$image" >/dev/null || rc=1; fi
  if [[ "$work" =~ ^/tmp/phara-attachment-preflight\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then rm -rf -- "$work" || rc=1; fi
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
phase=fixture-tag
docker image tag "$image_id" "$image"
phase=fixture-volume-create
for name in "${volumes[@]}"; do
  docker volume create --driver local --label com.docker.compose.project=phara --label "$label" "$name" >/dev/null
  [[ "$(docker volume inspect --format '{{index .Labels "phara.attachment-preflight"}}' "$name")" == "$nonce" ]]
done
# Mimic the private PostgreSQL volume root; the admission process (UID 10001)
# can stat the root path but cannot traverse it or read a file in it.
phase=fixture-private-db-root
docker run --rm --pull never --network none --read-only --user 0:0 --cap-drop ALL --cap-add CHOWN --security-opt no-new-privileges \
  --memory 64m --memory-swap 64m --pids-limit 16 \
  --mount "type=volume,source=${volumes[0]},target=/var/lib/postgresql/data,volume-nocopy" \
  --entrypoint /usr/bin/python3 "$image_id" -I -B -c 'import os; p="/var/lib/postgresql/data"; os.chmod(p,0o700); os.chown(p,999,999)'
phase=fixture-volume-anchors
for service in messenger-postgres messenger; do
  [[ -z "$(docker container ls --all --filter label=com.docker.compose.project=phara --filter "label=com.docker.compose.service=$service" --format '{{.ID}}')" ]]
done
for name in "${anchors[@]}"; do if docker container inspect "$name" >/dev/null 2>&1; then exit 2; fi; done
# These synthetic idle containers model the exact production service references
# without launching PostgreSQL or reading a single file inside either volume.
anchor_args=(--detach --pull never --network none --read-only --user 10001:10001 --cap-drop ALL --security-opt no-new-privileges --pids-limit 16 --memory 64m --memory-swap 64m --label com.docker.compose.project=phara --label "$label")
docker run "${anchor_args[@]}" --name "${anchors[0]}" --label com.docker.compose.service=messenger-postgres \
  --mount "type=volume,source=${volumes[0]},target=/var/lib/postgresql/data,volume-nocopy" \
  --entrypoint /usr/bin/python3 "$image_id" -I -B -c 'import time; time.sleep(120)' >/dev/null
docker run "${anchor_args[@]}" --name "${anchors[1]}" --label com.docker.compose.service=messenger \
  --tmpfs /var/lib/postgresql/data:ro,noexec,nosuid,nodev,size=1m \
  --mount "type=volume,source=${volumes[1]},target=/run/phara-messenger-space,readonly,volume-nocopy" \
  --entrypoint /usr/bin/python3 "$image_id" -I -B -c 'import time; time.sleep(120)' >/dev/null
# Prove the daemon refuses to remove either referenced synthetic volume.
for name in "${volumes[@]}"; do
  [[ "$(docker volume inspect --format '{{index .Labels "phara.attachment-preflight"}}' "$name")" == "$nonce" ]]
  if docker volume rm "$name" >/dev/null 2>&1; then echo 'Attachment fixture unexpected mutation: anchored volume removal succeeded' >&2; exit 1;fi
done
phase=fixture-config
cd "$work"
exec 9>.deploy.lock
flock -n 9
printf 'phara:%s\n' "$revision" > .messenger.release
printf 'PHARA_MESSENGER_BACKUP_IMAGE=%s\n' "$image" > .env
source "$repo/deploy/messenger-vps.sh"
phase=fixture-admission
printf 'Attachment fixture: setup verified; checking isolated metadata probe.\n'
volumes_before=$(docker volume ls -q | sort)
containers_before=$(docker ps -aq | sort)
messenger_attachment_disk_preflight
phase=fixture-cleanup-invariant
[[ "$(docker volume ls -q | sort)" == "$volumes_before" && "$(docker ps -aq | sort)" == "$containers_before" ]]
# A missing existing volume fails without creating a replacement or container.
phase=fixture-missing-volume
[[ "$(docker container inspect --format '{{index .Config.Labels "phara.attachment-preflight"}}' "${anchors[1]}")" == "$nonce" ]]
docker rm -fv "${anchors[1]}" >/dev/null
containers_before=$(docker ps -aq | sort)
phase=fixture-missing-anchor
if messenger_attachment_disk_preflight; then echo 'Attachment fixture unexpected success: missing anchor' >&2; exit 1;fi
[[ "$(docker volume ls -q | sort)" == "$volumes_before" && "$(docker ps -aq | sort)" == "$containers_before" ]]
phase=fixture-missing-volume
docker volume rm "${volumes[1]}" >/dev/null
if messenger_attachment_disk_preflight; then echo 'Attachment fixture unexpected success: missing volume' >&2; exit 1;fi
if docker volume inspect "${volumes[1]}" >/dev/null 2>&1; then echo 'Attachment fixture unexpected mutation: volume recreated' >&2; exit 1;fi
[[ "$(docker ps -aq | sort)" == "$containers_before" ]]
echo 'Actual read-only Messenger volume topology admission and cleanup passed.'
