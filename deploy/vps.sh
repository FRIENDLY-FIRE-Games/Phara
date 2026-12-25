#!/usr/bin/env bash
set -euo pipefail
umask 077

stage=${1:?Missing release directory}
commit=${2:?Missing commit hash}
[[ "$commit" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]
if [[ $(uname -m) != x86_64 ]]; then
  echo 'The release requires an x86_64 VPS.' >&2
  exit 1
fi

cd -- "$(dirname -- "$stage")"
if [[ ! -f .env ]]; then
  echo 'Configure /opt/phara/.env before deploying.' >&2
  exit 1
fi
exec 9>.deploy.lock
flock -n 9

compose=(docker compose --project-name phara --project-directory "$PWD" --env-file .env)
release=("${compose[@]}" --file "$stage/compose.yaml")
export PHARA_IMAGE="phara:$commit"
# The immutable client packages are published separately, outside application backups.
install -d -m 0755 client-releases
"${release[@]}" config --quiet
sed -E '/^[[:space:]]*(export[[:space:]]+)?PHARA_IMAGE[[:space:]]*[:=]/d' .env > "$stage/next.env"
printf '\nPHARA_IMAGE=%s\n' "$PHARA_IMAGE" >> "$stage/next.env"

if [[ -f compose.yaml ]]; then
  active_dependencies=$("${compose[@]}" --file compose.yaml config --hash postgres caddy | sort)
  release_dependencies=$("${release[@]}" config --hash postgres caddy | sort)
  if [[ "$active_dependencies" != "$release_dependencies" ]]; then
    echo 'Apply PostgreSQL or Caddy configuration changes in a separate maintenance window.' >&2
    exit 1
  fi
fi
if [[ -e deploy/Caddyfile ]] && ! cmp -s deploy/Caddyfile "$stage/deploy/Caddyfile"; then
  echo 'Apply Caddyfile changes in a separate maintenance window.' >&2
  exit 1
fi

docker image load --input "$stage/phara-image.tar.gz"
docker image inspect --format '{{.Id}}' "$PHARA_IMAGE"
if [[ ! -f deploy/Caddyfile ]]; then
  install -D -m 0644 "$stage/deploy/Caddyfile" deploy/Caddyfile
fi

"${release[@]}" up -d --wait --wait-timeout 120 --no-recreate postgres
previous_app=$("${release[@]}" ps --all --quiet app)
if [[ -n "$previous_app" ]]; then
  docker inspect --format 'Previous application image: {{.Config.Image}}' "$previous_app"
  "${release[@]}" stop app
fi
"${release[@]}" run --rm --no-deps -T migrate
"${release[@]}" up -d --wait --wait-timeout 120 --no-deps app
"${release[@]}" up -d --wait --wait-timeout 60 --no-deps --no-recreate caddy

mv -f -- "$stage/compose.yaml" compose.yaml
mv -f -- "$stage/next.env" .env
