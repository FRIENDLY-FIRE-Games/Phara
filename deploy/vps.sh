#!/usr/bin/env bash
set -euo pipefail
umask 077

stage=${1:?Missing release directory}
commit=${2:?Missing commit hash}
receipt_sha=${3:-}
retry_only=false
[[ $# == 2 || $# == 3 || ( $# == 4 && $4 == verify-current-rebuild ) ]]
if [[ $# == 4 ]]; then retry_only=true; fi
[[ "$commit" =~ ^([0-9a-f]{40}|[0-9a-f]{64})$ ]]
[[ $# == 2 || "$receipt_sha" =~ ^[0-9a-f]{64}$ ]]
if [[ $(uname -m) != x86_64 ]]; then
  echo 'The release requires an x86_64 VPS.' >&2
  exit 1
fi

cd -- "$(dirname -- "$stage")"
if [[ ! -f .env ]]; then
  echo 'Configure /opt/phara/.env before deploying.' >&2
  exit 1
fi
# BEGIN exact archive-delta transition guard (same existing deployment mutex)
if [[ -e .deploy.lock || -L .deploy.lock ]]; then
  [[ -f .deploy.lock && ! -L .deploy.lock && $(stat -c '%u:%a:%h:%s' -- .deploy.lock) == "$(id -u):600:1:0" ]] || { echo 'Invalid deployment mutex identity.' >&2; exit 1; }
fi
collect_archive_delta_stages() {
  local candidate
  archive_delta_stages=()
  shopt -s nullglob
  for candidate in .release.* .release-delta.*; do
    if [[ "$candidate" =~ ^\.release\.[a-f0-9]{32}$ || "$candidate" == .release-delta.* ]]; then archive_delta_stages+=("$candidate"); fi
  done
  shopt -u nullglob
}
archive_delta_marker=.archive-delta-transition
if [[ -e "$archive_delta_marker" || -L "$archive_delta_marker" ]]; then
  # Only the exact stage whose owning wrapper already holds FD9 can continue.
  # Independent probes must see both original and per-stage locks held. A new
  # descriptor opening the same lock cannot adopt an unrelated held lock.
  collect_archive_delta_stages
  archive_delta_name=$(basename -- "$stage")
  [[ -f "$archive_delta_marker" && ! -L "$archive_delta_marker" && $(stat -c '%u:%a:%h' -- "$archive_delta_marker") == "$(id -u):600:1" && "$archive_delta_name" =~ ^\.release\.[a-f0-9]{32}$ && "$receipt_sha" =~ ^[a-f0-9]{64}$ && -d "$stage" && ! -L "$stage" && $(realpath -e -- "$stage") == "$PWD/$archive_delta_name" && $(stat -c '%u:%a' -- "$stage") == "$(id -u):700" && ${#archive_delta_stages[@]} == 1 && ${archive_delta_stages[0]:-} == "$archive_delta_name" ]] || { echo 'Unresolved archive delta transition; operator review required.' >&2; exit 1; }
  cmp -s -- "$archive_delta_marker" <(printf 'PHARA_ARCHIVE_DELTA_V1\nstage=%s\nsource=%s\nreceipt=%s\n' "$archive_delta_name" "$commit" "$receipt_sha") || { echo 'Archive delta transition marker does not match exact release.' >&2; exit 1; }
  [[ -f .deploy.lock && ! -L .deploy.lock && -e /proc/$$/fd/9 && $(stat -Lc '%d:%i' "/proc/$$/fd/9") == "$(stat -c '%d:%i' -- .deploy.lock)" ]] || { echo 'Archive delta requires inherited original deployment FD9.' >&2; exit 1; }
  exec {archive_delta_probe}<>.deploy.lock
  [[ $(stat -Lc '%d:%i' "/proc/$$/fd/$archive_delta_probe") == "$(stat -c '%d:%i' -- .deploy.lock)" ]] || { echo 'Deployment mutex probe identity mismatch.' >&2; exit 1; }
  if flock -n -E 75 "$archive_delta_probe"; then flock -u "$archive_delta_probe"; echo 'Archive delta deployment mutex was not already held.' >&2; exit 1; else [[ $? == 75 ]] || { echo 'Deployment mutex probe failed.' >&2; exit 1; }; fi
  exec {archive_delta_probe}>&-
  archive_delta_stage_lock="$stage/.transfer.lock"
  [[ -f "$archive_delta_stage_lock" && ! -L "$archive_delta_stage_lock" && $(stat -c '%u:%a:%h:%s' -- "$archive_delta_stage_lock") == "$(id -u):600:1:5" ]] || { echo 'Invalid archive delta stage lock.' >&2; exit 1; }
  exec {archive_delta_probe}<>"$archive_delta_stage_lock"
  [[ $(stat -Lc '%d:%i' "/proc/$$/fd/$archive_delta_probe") == "$(stat -c '%d:%i' -- "$archive_delta_stage_lock")" ]] || { echo 'Stage lock probe identity mismatch.' >&2; exit 1; }
  if flock -n -E 75 "$archive_delta_probe"; then flock -u "$archive_delta_probe"; echo 'Archive delta stage lock is not held by its owning wrapper.' >&2; exit 1; else [[ $? == 75 ]] || { echo 'Stage lock probe failed.' >&2; exit 1; }; fi
  exec {archive_delta_probe}>&-
  flock -n 9 || { echo 'Archive delta FD9 is not the held deployment mutex.' >&2; exit 1; }
  cmp -s -- "$archive_delta_marker" <(printf 'PHARA_ARCHIVE_DELTA_V1\nstage=%s\nsource=%s\nreceipt=%s\n' "$archive_delta_name" "$commit" "$receipt_sha") || { echo 'Archive delta marker changed under lock.' >&2; exit 1; }
  python3 -B -I - "$stage" "$archive_delta_name" "$commit" "$receipt_sha" <<'PY_DELTA_STATE' || { echo 'Archive delta stage is not exact committing state.' >&2; exit 1; }
import json, os, re, stat, sys
from pathlib import Path
p=Path(sys.argv[1])/'phara-transfer-state.json';s=p.lstat()
if not (p.resolve()==p and stat.S_ISREG(s.st_mode) and s.st_uid==os.geteuid() and stat.S_IMODE(s.st_mode)==0o600 and s.st_nlink==1 and 0<s.st_size<=8192):raise SystemExit(1)
fd=os.open(p,os.O_RDONLY|os.O_NOFOLLOW|os.O_CLOEXEC)
with os.fdopen(fd,'rb') as f:
    a=os.fstat(f.fileno())
    if (a.st_dev,a.st_ino,a.st_size)!=(s.st_dev,s.st_ino,s.st_size):raise SystemExit(1)
    raw=f.read(8193)
try:tx=json.loads(raw)
except (ValueError,TypeError):raise SystemExit(1)
if not (len(raw)==s.st_size and type(tx) is dict and json.dumps(tx,sort_keys=True,separators=(',',':'),ensure_ascii=True).encode('ascii')==raw and set(tx)=={'token','sourceSha','receiptSha256','manifestSha256','bundleSha256','created','phase'} and tx['token']==sys.argv[2].removeprefix('.release.') and tx['sourceSha']==sys.argv[3] and tx['receiptSha256']==sys.argv[4] and tx['phase']=='committing' and type(tx['created']) is int and tx['created']>0 and all(isinstance(tx[k],str) and re.fullmatch(r'[a-f0-9]{64}',tx[k]) for k in ('manifestSha256','bundleSha256'))):raise SystemExit(1)
PY_DELTA_STATE
else
  exec 9<>.deploy.lock
  flock -n 9
  collect_archive_delta_stages
  [[ ! -e "$archive_delta_marker" && ! -L "$archive_delta_marker" && ${#archive_delta_stages[@]} == 0 ]] || { echo 'Unresolved archive delta stage; operator review required.' >&2; exit 1; }
fi
[[ -f .deploy.lock && ! -L .deploy.lock && $(stat -c '%u:%a:%h:%s' -- .deploy.lock) == "$(id -u):600:1:0" && $(stat -Lc '%d:%i' "/proc/$$/fd/9") == "$(stat -c '%d:%i' -- .deploy.lock)" ]] || { echo 'Deployment mutex identity changed.' >&2; exit 1; }
# END exact archive-delta transition guard
if [[ "$retry_only" == true ]]; then
  # Only the existing ordinary full-upload mktemp stage can request this
  # verification shortcut. Never use an inherited delta transition or cache.
  [[ "$PWD" == /opt/phara && "$stage" =~ ^/opt/phara/\.release\.[A-Za-z0-9]{8}$ && -d "$stage" && ! -L "$stage" && $(realpath -e -- "$stage") == "$stage" && $(stat -c '%u:%a' -- "$stage") == "$(id -u):700" && ! -e "$archive_delta_marker" && ! -L "$archive_delta_marker" ]] || { echo 'Invalid current retry stage.' >&2; exit 1; }
fi
source "$stage/deploy/messenger-vps.sh"
managed_presence=false
if [[ -e .presence-private.enabled || -L .presence-private.enabled || -e .presence-private.transition || -L .presence-private.transition || -e .presence-private.rollback || -L .presence-private.rollback ]]; then
  [[ -f .presence-private.enabled && ! -L .presence-private.enabled && ! -e .presence-private.transition && ! -L .presence-private.transition && ! -e .presence-private.rollback && ! -L .presence-private.rollback && "$receipt_sha" =~ ^[a-f0-9]{64}$ && -f "$stage/deploy/presence-private-managed-adapter.py" && ! -L "$stage/deploy/presence-private-managed-adapter.py" ]] || messenger_fail 'Private Presence maintenance is incomplete; recover before updating.'
  # This is deliberately false in the review source; ordinary OFF unchanged.
  python3 -B -I "$stage/deploy/presence-private-managed-adapter.py" supported || messenger_fail 'Managed Presence continuation is not approved.'
  managed_presence=true
fi
managed_regular_voice=false
if [[ -f .voice-regular.enabled && ! -L .voice-regular.enabled && -d .voice-regular-managed && ! -L .voice-regular-managed && -f .voice-regular-managed/config.json && ! -L .voice-regular-managed/config.json && -f .voice-regular-managed/regular-direct.env && ! -L .voice-regular-managed/regular-direct.env ]]; then
  for marker in .voice-pilot.enabled .voice-pilot.transition .voice-pilot.rollback .voice-regular.transition .voice-regular.rollback .schema-maintenance.transition .schema-maintenance.recovery; do
    [[ ! -e "$marker" && ! -L "$marker" ]] || messenger_fail 'Voice maintenance is incomplete; recover before updating.'
  done
  [[ -f "$stage/deploy/voice-regular-managed-executor.py" && ! -L "$stage/deploy/voice-regular-managed-executor.py" && -f "$stage/deploy/voice-regular-managed-contract.py" && ! -L "$stage/deploy/voice-regular-managed-contract.py" && -f "$stage/compose.voice-regular-direct.yaml" && ! -L "$stage/compose.voice-regular-direct.yaml" ]] || messenger_fail 'Managed voice release assets are missing.'
  managed_regular_voice=true
else
  voice_pilot_require_inactive || exit 1
fi
messenger_mode
messenger_validate_stage "$stage"
WORKSPACE_SERVICE=$(python3 -B -I "$stage/deploy/workspace-postgres-topology.py" "$PWD" "$stage") || messenger_fail 'Workspace cluster selector refused.'
[[ "$WORKSPACE_SERVICE" == postgres || "$WORKSPACE_SERVICE" == workspace-postgres ]] || messenger_fail 'Invalid workspace cluster selector.'
if [[ "$managed_regular_voice" == true && "$MESSENGER_MODE" != enabled ]]; then
  messenger_fail 'Managed voice requires the existing enabled Messenger topology.'
fi
if [[ "$managed_presence" == true && ( "$managed_regular_voice" != true || "$MESSENGER_MODE" != enabled ) ]]; then
  messenger_fail 'Managed Presence requires exact existing regular Voice and Messenger topology.'
fi
presence_op() {
  local operation=$1 origin
  origin=$(messenger_public_origin) || return 1
  python3 -B -I "$stage/deploy/presence-private-managed-adapter.py" "$operation" "$stage" "$commit" "$origin" "$receipt_sha"
}
managed_voice_op() {
  local operation=$1 origin
  origin=$(messenger_public_origin) || return 1
  if [[ "$managed_presence" == true ]]; then
    python3 -B -I "$stage/deploy/voice-regular-managed-executor.py" "$operation" "$stage" "$commit" "$origin" --presence-transition "$receipt_sha"
  else
    python3 -B -I "$stage/deploy/voice-regular-managed-executor.py" "$operation" "$stage" "$commit" "$origin"
  fi
}
managed_combined_exit() {
  local rc=$?
  trap - EXIT INT TERM
  if [[ "$rc" != 0 ]]; then
    # Before Voice drains, normalization owns failure; after Voice commit,
    # optional Presence rollback must never invoke old Voice recovery.
    if [[ -f .voice-regular.transition && ! -L .voice-regular.transition ]]; then
      managed_voice_op recover || echo 'Managed voice recovery requires operator attention; marker retained.' >&2
    fi
    if [[ -f .presence-private.transition && ! -L .presence-private.transition ]]; then
      if presence_op mark-failure; then
        presence_op recover-target || echo 'Managed Presence recovery requires operator attention; sticky marker retained.' >&2
      fi
    fi
  fi
  exit "$rc"
}
managed_voice_exit() {
  local rc=$?
  trap - EXIT INT TERM
  if [[ "$rc" != 0 ]]; then
    managed_voice_op recover || echo 'Managed voice recovery requires operator attention; marker retained.' >&2
  fi
  exit "$rc"
}
if [[ "$managed_regular_voice" == true && -f .messenger.release && ! -L .messenger.release && $(<.messenger.release) == "phara:$commit" ]]; then
  # A retry of the exact official artifact after an already-committed release
  # is verification, not deployment. No import, writer stop, migrate, file
  # replacement, image pruning or service recreation is permitted here.
  [[ "$receipt_sha" =~ ^[a-f0-9]{64}$ && -f "$stage/phara-deploy-identities.json" && ! -L "$stage/phara-deploy-identities.json" && -f "$stage/deploy/verify-deploy-images.py" && ! -L "$stage/deploy/verify-deploy-images.py" ]] || messenger_fail 'Current release requires verified artifact receipt.'
  [[ $(sha256sum "$stage/phara-deploy-identities.json" | cut -d' ' -f1) == "$receipt_sha" ]] || messenger_fail 'Current release receipt digest mismatch.'
  for file in compose.yaml deploy/Caddyfile "${messenger_files[@]}"; do
    [[ -f "$file" && ! -L "$file" && -f "$stage/$file" && ! -L "$stage/$file" ]] && cmp -s -- "$file" "$stage/$file" || messenger_fail 'Current release source differs from verified artifact.'
  done
  for pair in 'deploy/messenger-backup-common.py:deploy/backup.py' 'deploy/workspace-backup-common.py:deploy/backup.py' 'deploy/workspace-backup-storage.py:deploy/messenger-backup.py' 'deploy/workspace-local-backup.py:deploy/workspace-local-backup.py'; do
    file=${pair%%:*}; staged=${pair#*:}
    [[ -f "$file" && ! -L "$file" && -f "$stage/$staged" && ! -L "$stage/$staged" ]] && cmp -s -- "$file" "$stage/$staged" || messenger_fail 'Current recovery helper differs from verified artifact.'
  done
  [[ $(grep -Ec '^[[:space:]]*(export[[:space:]]+)?PHARA_MESSENGER_BACKUP_IMAGE[[:space:]]*[:=]' .env) == 1 ]] && grep -Fxq "PHARA_MESSENGER_BACKUP_IMAGE=phara-backup:$commit" .env || messenger_fail 'Current backup image setting differs.'
  if [[ "$retry_only" == true ]]; then
    # The helper reads only exact already-present tags and reconstructs both
    # archive files. The ordinary verifier and independent Presence check
    # below STILL hash both original archive bytes on the VPS.
    rebuild_rc=0
    python3 -B -I "$stage/deploy/verify-deploy-images.py" rebuild-present "$stage" "$commit" "$receipt_sha" || rebuild_rc=$?
    case "$rebuild_rc" in
      0) echo 'Exact current original archive bytes reconstructed locally.' ;;
      10) echo PHARA_CURRENT_REBUILD_SAFE_FALLBACK; exit 10 ;; # no import or service operation occurred
      *) messenger_fail 'Current release local archive reconstruction refused.' ;;
    esac
  fi
  python3 -B -I "$stage/deploy/verify-deploy-images.py" verify-present "$stage" "$commit" || messenger_fail 'Current release image identity verification failed.'
  messenger_compose_setup
  messenger_mount_check deploy/Caddyfile.messenger "${messenger_active[@]}"
  if [[ "$managed_presence" == true ]]; then presence_op verify-current; else managed_voice_op verify-current; fi
  messenger_public_health enabled
  echo 'Current official release verified; no deployment changes performed.'
  exit 0
fi
# The source-only retry must never enter an ordinary deployment, even after
# an intervening release. This exact prewrite outcome permits full transfer.
if [[ "$retry_only" == true ]]; then echo PHARA_CURRENT_REBUILD_SAFE_FALLBACK; exit 10; fi
if [[ "$managed_regular_voice" == true ]]; then
  if [[ "$managed_presence" == true ]]; then presence_op inspect-current; else managed_voice_op check; fi
fi

compose=(docker compose --project-name phara --project-directory "$PWD" --env-file .env)
release=("${compose[@]}" --file "$stage/compose.yaml")
export PHARA_IMAGE="phara:$commit"
dependencies=("$WORKSPACE_SERVICE" caddy)
if [[ "$MESSENGER_MODE" == enabled ]]; then
  messenger_compose_setup
  messenger_check_files "$stage"
  compose=("${messenger_compose[@]}")
  active=("${compose[@]}" --file compose.yaml --file compose.messenger.yaml)
  release=("${compose[@]}" --file "$stage/compose.yaml" --file "$stage/compose.messenger.yaml")
  dependencies+=(messenger-postgres)
  messenger_mount_check deploy/Caddyfile.messenger "${active[@]}"
else
  active=("${compose[@]}" --file compose.yaml)
  if [[ -f compose.yaml ]]; then messenger_mount_check deploy/Caddyfile "${active[@]}"; fi
fi
# The immutable client packages are published separately, outside application backups.
install -d -m 0755 client-releases
"${release[@]}" config --quiet
sed -E '/^[[:space:]]*(export[[:space:]]+)?PHARA_IMAGE[[:space:]]*[:=]/d' .env > "$stage/next.env"
printf '\nPHARA_IMAGE=%s\n' "$PHARA_IMAGE" >> "$stage/next.env"

if [[ -f compose.yaml ]]; then
  active_dependencies=$("${active[@]}" config --hash "${dependencies[@]}" | sort)
  release_dependencies=$("${release[@]}" config --hash "${dependencies[@]}" | sort)
  if [[ "$active_dependencies" != "$release_dependencies" ]]; then
    echo 'Apply PostgreSQL or Caddy configuration changes in a separate maintenance window.' >&2
    exit 1
  fi
fi
if [[ -e deploy/Caddyfile ]] && ! cmp -s deploy/Caddyfile "$stage/deploy/Caddyfile"; then
  echo 'Apply Caddyfile changes in a separate maintenance window.' >&2
  exit 1
fi

if [[ "$MESSENGER_MODE" == enabled ]]; then
  messenger_memory_preflight || messenger_fail 'Wait for sufficient recovery memory before preparing release images.'
fi

# The hosted verifier derives exact content-addressed identities from the
# authenticated image archives. Only that staged receipt permits reuse; old
# explicitly supplied manual packages still take the original load path.
verified_images=false
if [[ -n "$receipt_sha" || -e "$stage/phara-deploy-identities.json" || -L "$stage/phara-deploy-identities.json" ]]; then
  [[ "$receipt_sha" =~ ^[0-9a-f]{64}$ && -f "$stage/phara-deploy-identities.json" && ! -L "$stage/phara-deploy-identities.json" && -f "$stage/deploy/verify-deploy-images.py" && ! -L "$stage/deploy/verify-deploy-images.py" ]] || messenger_fail 'Invalid deployment image identity receipt.'
  [[ $(sha256sum "$stage/phara-deploy-identities.json" | cut -d' ' -f1) == "$receipt_sha" ]] || messenger_fail 'Deployment image identity receipt digest mismatch.'
  if [[ -f "$stage/deploy/prune-phara-images.py" && ! -L "$stage/deploy/prune-phara-images.py" ]]; then
    python3 -B -I "$stage/deploy/prune-phara-images.py" ensure-local "$stage" "$commit" "$receipt_sha" || messenger_fail 'Deployment image identity verification failed.'
  else
    python3 -I "$stage/deploy/verify-deploy-images.py" ensure "$stage" "$commit" || messenger_fail 'Deployment image identity verification failed.'
  fi
  verified_images=true
fi
if [[ "$managed_regular_voice" == true && "$verified_images" != true ]]; then
  messenger_fail 'Managed voice requires the verified staged image identity receipt.'
fi
if [[ "$verified_images" != true ]]; then docker image load --input "$stage/phara-image.tar.gz"; fi
docker image inspect --format '{{.Id}}' "$PHARA_IMAGE"
# Load the separately verified backup tool image while the deployment lock is held.
# An existing workspace image setting is never overwritten. The old messenger
# image remains active until the new release and .env are committed together.
if [[ -e "$stage/phara-backup-image.tar.gz" || -L "$stage/phara-backup-image.tar.gz" ]]; then
  [[ -f "$stage/phara-backup-image.tar.gz" && ! -L "$stage/phara-backup-image.tar.gz" ]] || messenger_fail 'Invalid messenger backup image archive.'
  backup_image="phara-backup:$commit"
  if [[ "$verified_images" != true ]]; then docker image load --input "$stage/phara-backup-image.tar.gz"; fi
  backup_revision=$(docker image inspect --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}' "$backup_image")
  [[ "$backup_revision" == "$commit" ]] || messenger_fail 'Messenger backup image revision mismatch.'
  [[ $(docker image inspect --format '{{.Architecture}}:{{.Config.User}}' "$backup_image") == amd64:10001:10001 ]] || messenger_fail 'Messenger backup image identity mismatch.'
  sed -E '/^[[:space:]]*(export[[:space:]]+)?PHARA_MESSENGER_BACKUP_IMAGE[[:space:]]*[:=]/d' "$stage/next.env" > "$stage/backup.next.env"
  printf '\nPHARA_MESSENGER_BACKUP_IMAGE=%s\n' "$backup_image" >> "$stage/backup.next.env"
  mv -f -- "$stage/backup.next.env" "$stage/next.env"
fi
# Image import/reuse has completed, but the existing services are still
# running. Do not start or stop services until recovery headroom returns.
if [[ "$MESSENGER_MODE" == enabled ]]; then
  messenger_wait_after_images || messenger_fail 'Insufficient recovery memory after image preparation; services unchanged.'
fi
if [[ ! -f deploy/Caddyfile ]]; then
  install -D -m 0644 "$stage/deploy/Caddyfile" deploy/Caddyfile
fi

# Numbered schema changes are explicit, operator-approved maintenance. The verified
# normal release may reuse an already migrated database, never initiate it after
# stopping healthy writers. Missing, partial, future or unreadable ledgers deny.
workspace_schema_ready_for_ordinary_release() {
  local exact query
  [[ -f "$stage/deploy/release-schema-gate.py" && ! -L "$stage/deploy/release-schema-gate.py" ]] || return 1
  query=$(python3 -B -I "$stage/deploy/release-schema-gate.py" workspace-sql) || return 1
  exact=$("${release[@]}" exec -T -e 'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000' "$WORKSPACE_SERVICE" \
    psql -X -w -q -At -v ON_ERROR_STOP=1 -U phara -d phara -c "$query" </dev/null 2>/dev/null) || return 1
  [[ "$exact" == t ]]
}
require_workspace_schema_pre_stop() {
  local label
  label=$(python3 -B -I "$stage/deploy/release-schema-gate.py" workspace-label) || messenger_fail 'Missing reviewed workspace schema pin.'
  [[ "$label" =~ ^M[0-9]{3,4}$ ]] || messenger_fail 'Invalid reviewed workspace schema pin.'
  workspace_schema_ready_for_ordinary_release || messenger_fail "Ordinary deployment requires exact workspace $label; complete separately approved maintenance before stopping writers."
}

require_messenger_schema_pre_stop() {
  local exact query label
  query=$(python3 -B -I "$stage/deploy/release-schema-gate.py" messenger-sql) || messenger_fail 'Missing reviewed Messenger schema pin.'
  label=$(python3 -B -I "$stage/deploy/release-schema-gate.py" messenger-label) || messenger_fail 'Missing reviewed Messenger schema label.'
  [[ "$label" =~ ^M[0-9]{3,4}$ ]] || messenger_fail 'Invalid Messenger schema label.'
  exact=$("${release[@]}" exec -T -e 'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000' messenger-postgres     psql -X -w -q -At -v ON_ERROR_STOP=1 -U phara_messenger_bootstrap -d messenger -c "$query" </dev/null 2>/dev/null) || messenger_fail 'Cannot verify exact Messenger schema before stopping writers.'
  [[ "$exact" == t ]] || messenger_fail "Ordinary deployment requires exact Messenger $label; complete paired maintenance before stopping writers."
}

if [[ "$MESSENGER_MODE" == enabled ]]; then
  "${release[@]}" up -d --wait --wait-timeout 120 --no-recreate "$WORKSPACE_SERVICE" messenger-postgres
  messenger_scope_check "${release[@]}"
  require_workspace_schema_pre_stop
  require_messenger_schema_pre_stop
  messenger_backup_run status || messenger_fail 'Verify a fresh encrypted messenger backup before updating the service.'
  if [[ "$managed_regular_voice" == true ]]; then
    if [[ "$managed_presence" == true ]]; then
      trap managed_combined_exit EXIT
      trap 'exit 1' INT TERM
      # Preserve both exact pre-stop schema checks, verified artifact,
      # recovery memory and backup gates before app/Messenger recreation.
      presence_op normalize
      managed_voice_op check
    else
      trap managed_voice_exit EXIT
      trap 'exit 1' INT TERM
    fi
    managed_voice_op drain
  fi
  "${release[@]}" stop app platform messenger
  "${release[@]}" run --rm --no-deps -T migrate
  messenger_migrate "${release[@]}"
  "${release[@]}" up -d --wait --wait-timeout 120 --no-deps app platform messenger
  "${release[@]}" up -d --wait --wait-timeout 60 --no-deps --no-recreate caddy
  messenger_public_health enabled
else
  "${release[@]}" up -d --wait --wait-timeout 120 --no-recreate "$WORKSPACE_SERVICE"
  require_workspace_schema_pre_stop
  previous_app=$("${release[@]}" ps --all --quiet app)
  if [[ -n "$previous_app" ]]; then
    docker inspect --format 'Previous application image: {{.Config.Image}}' "$previous_app"
    "${release[@]}" stop app
  fi
  "${release[@]}" run --rm --no-deps -T migrate
  "${release[@]}" up -d --wait --wait-timeout 120 --no-deps app
  "${release[@]}" up -d --wait --wait-timeout 60 --no-deps --no-recreate caddy

fi

# Persist the exact optional assets even when disabled; this installs files,
# not containers. Explicit activation is a separate maintenance operation.
messenger_install_files "$stage" "$commit"
mv -f -- "$stage/compose.yaml" compose.yaml
mv -f -- "$stage/next.env" .env
if [[ "$managed_regular_voice" == true ]]; then
  managed_voice_op finish
  if [[ "$managed_presence" == true ]]; then
    presence_op record-target
    presence_op reapply
  fi
  trap - EXIT INT TERM
fi

# No rollback image retention. Only after the new configuration is committed
# and public HTTPS is verified again, clean old Phara tags under this same lock.
# Cleanup is best effort; ambiguity never turns a successful deploy into a rollback.
if [[ -f "$stage/deploy/prune-phara-images.py" && ! -L "$stage/deploy/prune-phara-images.py" ]] && messenger_public_health "$MESSENGER_MODE"; then
  if ! python3 -I "$stage/deploy/prune-phara-images.py" "$commit"; then
    echo 'Warning: Phara Docker image cleanup incomplete; deployment remains committed.' >&2
  fi
else
  echo 'Warning: Phara Docker image cleanup skipped; post-commit public health or helper unavailable.' >&2
fi
