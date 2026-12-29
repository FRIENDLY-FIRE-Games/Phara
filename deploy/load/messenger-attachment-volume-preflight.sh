#!/usr/bin/env bash
# Real fixed root-stat commands against the already-running isolated Compose
# fixture (actual PostgreSQL and scratch Phara images), hosted CI only.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "$#" == 0 && "$(uname -s)" == Linux ]]
[[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]]
[[ -z "${DOCKER_CONTEXT:-}" || "$DOCKER_CONTEXT" == default ]]
[[ "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
revision=$(git -C "$repo" rev-parse HEAD)
[[ "$revision" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]
work=$(mktemp -d /tmp/phara-attachment-preflight.XXXXXXXX)
[[ "$work" =~ ^/tmp/phara-attachment-preflight\.[A-Za-z0-9]{8}$ ]]
cleanup(){
  rc=$?;trap - EXIT
  if [[ "$work" =~ ^/tmp/phara-attachment-preflight\.[A-Za-z0-9]{8}$ && -d "$work" && ! -L "$work" ]]; then rm -rf -- "$work" || rc=1; fi
  exit "$rc"
}
trap cleanup EXIT
cd "$work"
exec 9>.deploy.lock
flock -n 9
printf 'phara:%s\n' "$revision" > .messenger.release
source "$repo/deploy/messenger-vps.sh"
volumes_before=$(docker volume ls -q | sort)
containers_before=$(docker ps -aq | sort)
messenger_attachment_disk_preflight
[[ "$(docker volume ls -q | sort)" == "$volumes_before" && "$(docker ps -aq | sort)" == "$containers_before" ]]
# Actual binary in the actual scratch service: arguments are rejected, and an
# existing workspace container without this fixed probe mount cannot pass.
service_id(){ docker container ls --no-trunc --filter label=com.docker.compose.project=phara --filter "label=com.docker.compose.service=$1" --format '{{.ID}}'; }
messenger_id=$(service_id messenger); workspace_id=$(service_id app)
[[ "$messenger_id" =~ ^[0-9a-f]{64}$ && "$workspace_id" =~ ^[0-9a-f]{64}$ && "$messenger_id" != "$workspace_id" ]]
if timeout 5s docker exec --user 10001:10001 "$messenger_id" /usr/local/bin/phara-messenger attachment-space-probe /unexpected >/dev/null 2>&1; then exit 1;fi
if timeout 5s docker exec --user 10001:10001 "$workspace_id" /usr/local/bin/phara-messenger attachment-space-probe >/dev/null 2>&1; then exit 1;fi
printf 'phara:%064d\n' 0 > .messenger.release
if messenger_attachment_disk_preflight; then exit 1;fi
[[ "$(docker volume ls -q | sort)" == "$volumes_before" && "$(docker ps -aq | sort)" == "$containers_before" ]]
echo 'Actual existing-service root metadata admission passed; no new containers or mounts.'
