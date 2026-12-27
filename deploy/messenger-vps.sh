#!/usr/bin/env bash
# Explicit text-only deployment, sourced by vps.sh for normal enabled updates.
# Neither an unset marker nor a new application release enables this service.

messenger_fail() { printf '%s\n' "$1" >&2; exit 1; }
messenger_private_file() {
  [[ -f "$1" && ! -L "$1" && $(stat -c '%u:%a' -- "$1") == "$(id -u):600" ]]
}
messenger_marker() {
  messenger_private_file "$1" && [[ $(<"$1") == text-v1 ]]
}
messenger_write_marker() {
  local temporary
  temporary=$(mktemp "./.messenger-marker.XXXXXXXX")
  printf 'text-v1\n' > "$temporary"
  mv -f -- "$temporary" "$1"
}
messenger_mode() {
  if [[ -e .messenger.transition || -L .messenger.transition ]]; then
    messenger_fail 'Messenger maintenance is incomplete; recover with deploy/messenger-vps.sh disable before deploying.'
  fi
  if [[ -e .messenger.enabled || -L .messenger.enabled ]]; then
    messenger_marker .messenger.enabled || messenger_fail 'Invalid messenger enable marker.'
    MESSENGER_MODE=enabled
  else MESSENGER_MODE=disabled
  fi
}
messenger_files=(compose.messenger.yaml deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/provision-messenger.sh deploy/messenger-vps.sh .env.messenger.example deploy/messenger-backup.py deploy/messenger-backup.compose.yaml deploy/messenger-backup.env.example deploy/systemd/phara-messenger-backup.service deploy/systemd/phara-messenger-backup.timer deploy/systemd/phara-messenger-backup-status.service deploy/systemd/phara-messenger-backup-status.timer)
# Values are deliberately restricted to literal formats; never source this file,
# accept custom Compose keys, interpolate shell variables, or print a secret.
messenger_env_scope() {
  messenger_private_file .messenger.env || messenger_fail 'Set a private, owned 0600 .messenger.env before messenger maintenance.'
  python3 -I - .messenger.env <<'PY'
import base64, datetime, re, sys
from pathlib import Path
try:
    with Path(sys.argv[1]).open("rb") as handle: raw=handle.read(16385)
    if len(raw)>16384: raise ValueError()
    values={}
    for line in raw.decode('ascii').splitlines():
        if not line or line.startswith('#'): continue
        key, value=line.split('=',1)
        if key in values: raise ValueError()
        values[key]=value
    scope='PHARA_PLATFORM_SCOPE'
    passwords={'PHARA_PLATFORM_DB_PASSWORD','PHARA_MESSENGER_BOOTSTRAP_PASSWORD','PHARA_MESSENGER_DB_PASSWORD'}
    keys={'PHARA_PLATFORM_SIGNING_SEED','PHARA_PLATFORM_PUBLIC_KEY','PHARA_GATEWAY_KEY','PHARA_PLATFORM_SERVICE_KEY','PHARA_IDENTITY_WEBHOOK_KEY'}
    ids={'PHARA_PLATFORM_SIGNING_KEY_ID','PHARA_IDENTITY_WEBHOOK_KEY_ID'}
    previous=(('PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_ID','PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY','PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_UNTIL'),('PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_ID','PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY','PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_UNTIL'))
    required={scope}|passwords|keys|ids
    allowed=required|{key for group in previous for key in group}|{"PHARA_MESSENGER_ATTACHMENTS_ENABLED"}
    if values.get("PHARA_MESSENGER_ATTACHMENTS_ENABLED","false") not in {"true","false"}:raise ValueError()
    if not required<=values.keys()<=allowed: raise ValueError()
    if not re.fullmatch(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}',values[scope]) or values[scope]=='00000000-0000-0000-0000-000000000000': raise ValueError()
    if any(not re.fullmatch(r'[0-9a-f]{64}',values[k]) for k in passwords) or len({values[k] for k in passwords})!=len(passwords): raise ValueError()
    def key(value):
        if not re.fullmatch(r'[A-Za-z0-9+/]{43}=',value) or len(base64.b64decode(value,validate=True))!=32: raise ValueError()
    def key_id(value):
        if not re.fullmatch(r'[A-Za-z0-9_-]{1,48}',value): raise ValueError()
    for k in keys: key(values[k])
    for k in ids: key_id(values[k])
    if len({values[k] for k in keys})!=len(keys): raise ValueError()
    for id_,key_,until in previous:
        group=[values.get(k,'') for k in (id_,key_,until)]
        if any(group):
            if not all(group): raise ValueError()
            key_id(group[0]);key(group[1]);
            parsed=datetime.datetime.fromisoformat(group[2].replace('Z','+00:00'))
            if parsed.tzinfo is None: raise ValueError()
    print(values[scope])
except (OSError,ValueError,UnicodeError):
    print('Invalid .messenger.env; check the documented literal keys and formats.',file=sys.stderr)
    sys.exit(1)
PY
}
# Only compare metadata of the exact two local Compose volumes. The probe
# volume is deliberately empty/read-only and never mounts database files into
# messenger. Reject options/bind mounts or different backing filesystems.
messenger_attachment_disk_preflight() {
  local db probe view
  view='{{json .Driver}} {{json .Options}} {{json .Name}} {{json (index .Labels "com.docker.compose.project")}} {{json .Mountpoint}}'
  db=$(docker volume inspect --format "$view" phara_messenger-postgres-data) || return 1
  probe=$(docker volume inspect --format "$view" phara_messenger-attachment-space-probe) || return 1
  python3 -I - "$db" "$probe" <<'PYTHON'
import json,os,stat,sys
try:
    parser=json.JSONDecoder(); paths=[]
    for raw,expected in zip(sys.argv[1:],('phara_messenger-postgres-data','phara_messenger-attachment-space-probe')):
        fields=[]
        for _ in range(5):
            value,end=parser.raw_decode(raw.lstrip()); raw=raw.lstrip()[end:];fields.append(value)
        driver,options,name,project,path=fields
        if raw.strip() or driver!='local' or options not in (None,{}) or name!=expected or project!='phara' or not isinstance(path,str) or not path.startswith('/') or not path.endswith('/volumes/'+expected+'/_data') or os.path.realpath(path)!=path or not stat.S_ISDIR(os.stat(path).st_mode):raise ValueError()
        paths.append(path)
    if os.stat(paths[0]).st_dev!=os.stat(paths[1]).st_dev:raise ValueError()
    fs=os.statvfs(paths[1]);
    if fs.f_bavail*fs.f_frsize < (1<<30)+2*(8<<20)*4:raise ValueError()
except (OSError,ValueError,TypeError):
    print('Messenger attachments require verified local same-filesystem volumes and free-space reserve.',file=sys.stderr);sys.exit(1)
PYTHON
}
messenger_compose_setup() {
  MESSENGER_SCOPE=$(messenger_env_scope) || exit 1
  # Compose shell environment has priority over env files. Only the local,
  # validated literal file may supply these values.
  unset PHARA_PLATFORM_SCOPE PHARA_PLATFORM_DB_PASSWORD PHARA_MESSENGER_BOOTSTRAP_PASSWORD PHARA_MESSENGER_DB_PASSWORD \
    PHARA_PLATFORM_SIGNING_KEY_ID PHARA_PLATFORM_SIGNING_SEED PHARA_PLATFORM_PUBLIC_KEY PHARA_GATEWAY_KEY PHARA_PLATFORM_SERVICE_KEY PHARA_IDENTITY_WEBHOOK_KEY_ID PHARA_IDENTITY_WEBHOOK_KEY \
    PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_ID PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY_UNTIL \
    PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_ID PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY PHARA_IDENTITY_PREVIOUS_WEBHOOK_KEY_UNTIL
  # No inherited shell or base .env flag can activate messenger uploads.
  PHARA_MESSENGER_ATTACHMENTS_ENABLED=$(sed -n 's/^PHARA_MESSENGER_ATTACHMENTS_ENABLED=//p' .messenger.env)
  export PHARA_MESSENGER_ATTACHMENTS_ENABLED="${PHARA_MESSENGER_ATTACHMENTS_ENABLED:-false}"
  if [[ "$PHARA_MESSENGER_ATTACHMENTS_ENABLED" == true ]]; then messenger_attachment_disk_preflight || messenger_fail 'Messenger attachment disk topology not verified.'; fi
  messenger_base=(docker compose --project-name phara --project-directory "$PWD" --env-file .env --file compose.yaml)
  messenger_compose=(docker compose --project-name phara --project-directory "$PWD" --env-file .env --env-file .messenger.env)
  messenger_active=("${messenger_compose[@]}" --file compose.yaml --file compose.messenger.yaml)
}
messenger_scope_check() {
  local actual
  actual=$("$@" run --rm --no-deps -T --entrypoint /usr/local/bin/phara-platform migrate scope) || return 1
  [[ "$actual" == "$MESSENGER_SCOPE" ]] || { echo 'Messenger server scope does not match the existing workspace.' >&2; return 1; }
}
messenger_mount_check() {
  local expected=$1 cid mount
  shift
  cid=$("$@" ps --all --quiet caddy) || return 1
  [[ -z "$cid" ]] && return 0
  mount=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/etc/caddy/Caddyfile"}}{{.Source}}{{end}}{{end}}' "$cid") || return 1
  [[ "$mount" == "$PWD/$expected" ]] || { echo 'Caddy deployment mode differs from the protected messenger marker; review maintenance state.' >&2; return 1; }
}
messenger_validate_stage() {
  local stage=$1 file
  [[ ! -L deploy && ! -L deploy/systemd ]] || messenger_fail 'Unexpected deployment directory link.'
  [[ -f "$stage/deploy/backup.py" && ! -L "$stage/deploy/backup.py" && ! -L deploy/messenger-backup-common.py ]] || messenger_fail 'Missing reviewed messenger backup common code.'
  for file in "${messenger_files[@]}"; do
    [[ -f "$stage/$file" && ! -L "$stage/$file" && ! -L "$file" ]] || messenger_fail 'Incomplete or invalid messenger deployment files.'
  done
}
messenger_install_files() {
  local stage=$1 commit=$2 file temporary
  messenger_validate_stage "$stage"
  for file in "${messenger_files[@]}"; do
    if ! cmp -s -- "$stage/$file" "$file"; then install -D -m 0644 -- "$stage/$file" "$file"; fi
  done
  # The existing workspace backup module is reused by an exact separate copy;
  # never overwrite an installed workspace backup script.
  if ! cmp -s -- "$stage/deploy/backup.py" deploy/messenger-backup-common.py; then install -D -m 0644 -- "$stage/deploy/backup.py" deploy/messenger-backup-common.py; fi
  temporary=$(mktemp './.messenger-release.XXXXXXXX')
  printf 'phara:%s\n' "$commit" > "$temporary"
  mv -f -- "$temporary" .messenger.release
}
messenger_check_files() {
  local stage=$1 file
  for file in compose.messenger.yaml deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/provision-messenger.sh; do
    [[ -f "$file" && ! -L "$file" && -f "$stage/$file" && ! -L "$stage/$file" ]] || messenger_fail 'Missing active or staged messenger deployment configuration.'
    if [[ "$file" != compose.messenger.yaml ]] && ! cmp -s -- "$file" "$stage/$file"; then messenger_fail 'Apply messenger proxy/provisioning changes in a separate maintenance window.'; fi
  done
}
messenger_public_origin() {
  local origin
  origin=$(sed -nE 's@^PHARA_BASE_URL=(https://[a-zA-Z0-9.-]+/?)$@\1@p' .env)
  [[ "$origin" =~ ^https://[a-zA-Z0-9.-]+/?$ ]] || { echo 'Set one literal HTTPS PHARA_BASE_URL in .env.' >&2; return 1; }
  printf '%s\n' "${origin%/}"
}
messenger_public_health() {
  local mode=$1 origin ready code
  origin=$(messenger_public_origin) || return 1
  ready=$(curl --fail --silent --show-error --proto '=https' --connect-timeout 5 --max-time 10 --retry 4 --retry-delay 2 --retry-all-errors "$origin/readyz") || return 1
  [[ "$ready" == ready ]] || return 1
  if [[ "$mode" == enabled ]]; then
    code=$(curl --silent --show-error --proto '=https' --connect-timeout 5 --max-time 10 --output /dev/null --write-out '%{http_code}' "$origin/api/platform/services") || return 1
    [[ "$code" == 401 ]] || return 1
    code=$(curl --silent --show-error --proto '=https' --connect-timeout 5 --max-time 10 --output /dev/null --write-out '%{http_code}' "$origin/api/messenger/v1/session") || return 1
    [[ "$code" == 401 ]] || return 1
    code=$(curl --silent --show-error --proto '=https' --connect-timeout 5 --max-time 10 --output /dev/null --write-out '%{http_code}' "$origin/internal/platform/ticket") || return 1
    [[ "$code" == 404 ]] || return 1
  fi
}
messenger_migrate() {
  messenger_scope_check "$@" || return 1
  "$@" run --rm --no-deps -T platform-init || return 1
  "$@" run --rm --no-deps -T messenger-migrate
}
messenger_prepare() {
  "${messenger_active[@]}" config --quiet
  messenger_mount_check deploy/Caddyfile "${messenger_base[@]}"
  messenger_scope_check "${messenger_active[@]}"
  "${messenger_active[@]}" up -d --wait --wait-timeout 120 --no-recreate postgres messenger-postgres
  messenger_migrate "${messenger_active[@]}"
  # Validate the optional Caddy config without listening on any host port, and
  # suppress expanded configuration/error text which could contain the key.
  "${messenger_active[@]}" run --rm --no-deps -T --entrypoint caddy caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1 || messenger_fail 'Messenger Caddy configuration validation failed.'
}
messenger_disable_route() {
  "${messenger_base[@]}" up -d --wait --wait-timeout 60 --no-deps --force-recreate caddy || return 1
  messenger_public_health disabled || return 1
  "${messenger_active[@]}" stop messenger platform || return 1
  rm -f -- .messenger.enabled .messenger.transition
  echo 'Text messenger disabled; databases, configuration and release mirror retained.'
}
# Same exact memory floor before expensive image loads and again at the real
# backup gate. No fallback or reduction after image preparation.
messenger_memory_preflight() {
  local available
  available=$(awk '/^MemAvailable:/{print $2}' /proc/meminfo) || return 1
  [[ "$available" =~ ^[0-9]+$ && "$available" -ge 786432 ]] || { echo 'Insufficient memory headroom for bounded messenger recovery scratch.' >&2; return 1; }
}

messenger_backup_run() {
  local action=$1 file backend service
  [[ "$action" == create || "$action" == status ]] || return 1
  messenger_private_file .messenger-backup.env || { echo 'Set an owned 0600 .messenger-backup.env for approved independent storage.' >&2; return 1; }
  messenger_private_file .messenger-backup.auth.env || { echo 'Set an independent owned 0600 messenger backup authentication key file.' >&2; return 1; }
  python3 -I - .messenger-backup.auth.env <<'PY' || return 1
import re,sys
from pathlib import Path
try:
    with Path(sys.argv[1]).open('rb') as handle: raw=handle.read(128)
    if not re.fullmatch(rb'PHARA_MESSENGER_BACKUP_AUTH_KEY=[0-9a-f]{64}\n?',raw) or b'='+b'0'*64 in raw: raise ValueError()
except (OSError,ValueError):
    print('Invalid independent messenger backup authentication key file.',file=sys.stderr);sys.exit(1)
PY
  # Backup has a 512 MiB cgroup memory bound (including 256 MiB private tmpfs).
  # Retain headroom for workspace, PostgreSQL and the operating system.
  messenger_memory_preflight || return 1
  for file in deploy/messenger-backup.compose.yaml deploy/messenger-backup.py deploy/messenger-backup-common.py; do [[ -f "$file" && ! -L "$file" ]] || return 1; done
  # Only the documented literal storage keys are accepted, never sourced.
  backend=$(python3 -I - .messenger-backup.env <<'PY'
import re,sys
from pathlib import Path
try:
    with Path(sys.argv[1]).open('rb') as f:raw=f.read(16385)
    if len(raw)>16384:raise ValueError()
    selector='PHARA_MESSENGER_BACKUP_BACKEND'
    allowed={selector,'PHARA_BACKUP_BUCKET','PHARA_BACKUP_PREFIX','PHARA_BACKUP_ENDPOINT','AWS_DEFAULT_REGION','AWS_ACCESS_KEY_ID','AWS_SECRET_ACCESS_KEY','AWS_SESSION_TOKEN'}
    values={}
    for line in raw.decode('ascii').splitlines():
        if not line or line.startswith('#'):continue
        k,v=line.split('=',1)
        if k not in allowed or k in values or not re.fullmatch(r'[A-Za-z0-9_./:+\-=]*',v):raise ValueError()
        values[k]=v
    backend=values.get(selector,'s3')
    if backend=='local':
        if set(values)!={selector}:raise ValueError()
        print(backend);sys.exit(0)
    if backend!='s3':raise ValueError()
    required={'PHARA_BACKUP_BUCKET','PHARA_BACKUP_PREFIX','AWS_DEFAULT_REGION','AWS_ACCESS_KEY_ID','AWS_SECRET_ACCESS_KEY'}
    if not all(values.get(k) for k in required) or not values['PHARA_BACKUP_PREFIX'].rstrip('/').endswith('/messenger'):raise ValueError()
    # Do not accidentally publish into the existing workspace prefix.
    if Path('.backup.env').is_file():
        matches=[]
        with Path('.backup.env').open('r',encoding='utf-8') as f:
            for line in f:
                match=re.fullmatch(r'\s*(?:export\s+)?PHARA_BACKUP_PREFIX\s*=\s*([^\s#]+)\s*(?:#.*)?',line)
                if match:matches.append(match.group(1).strip("'\""))
        if len(matches)!=1 or matches[0].rstrip('/')==values['PHARA_BACKUP_PREFIX'].rstrip('/'):raise ValueError()
    print(backend)
except (OSError,ValueError,UnicodeError):
    print('Invalid .messenger-backup.env for independent storage.',file=sys.stderr);sys.exit(1)
PY
  ) || return 1
  case "$backend" in
    s3) service=messenger-backup;;
    local)
      [[ -d .messenger-backups && ! -L .messenger-backups && $(stat -c '%u:%g:%a' -- .messenger-backups) == 10001:10001:700 ]] || { echo 'Prepare the dedicated private local messenger backup directory (10001:10001, 0700).' >&2; return 1; }
      [[ -s .backup.recipients && -f .backup.recipients && ! -L .backup.recipients ]] || { echo 'Set the regular public age recipients file for local messenger backup.' >&2; return 1; }
      service=messenger-local-backup;;
    *) return 1;;
  esac
  "${messenger_active[@]}" --file deploy/messenger-backup.compose.yaml run --rm --no-deps -T "$service" "$action"
}
messenger_cli() {
  set -euo pipefail
  umask 077
  local action=${1:-} image
  [[ $# == 1 && ( "$action" == prepare || "$action" == enable || "$action" == disable || "$action" == backup-create || "$action" == backup-status ) ]] || messenger_fail 'Usage: deploy/messenger-vps.sh prepare|enable|disable|backup-create|backup-status'
  cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
  [[ -f .env && -f compose.yaml ]] || messenger_fail 'Deploy the base workspace first.'
  exec 9>.deploy.lock
  if [[ "$action" == backup-* ]]; then flock -w 120 9; else flock -n 9; fi
  messenger_private_file .messenger.release || messenger_fail 'Deploy the reviewed messenger-capable main first.'
  image=$(sed -nE 's/^PHARA_IMAGE=(phara:([0-9a-f]{40}|[0-9a-f]{64}))$/\1/p' .env)
  [[ "$image" =~ ^phara:([0-9a-f]{40}|[0-9a-f]{64})$ && "$image" == "$(<.messenger.release)" ]] || messenger_fail 'The active image and messenger deployment files differ.'
  export PHARA_IMAGE=$image
  messenger_compose_setup
  if [[ "$action" == backup-* ]]; then messenger_backup_run "${action#backup-}"; return; fi
  docker image inspect --format '{{.Id}}' "$PHARA_IMAGE" >/dev/null
  if [[ "$action" == disable ]]; then
    if [[ -e .messenger.enabled || -L .messenger.enabled ]]; then messenger_marker .messenger.enabled || messenger_fail 'Invalid messenger enable marker.'; fi
    if [[ -e .messenger.transition || -L .messenger.transition ]]; then messenger_marker .messenger.transition || messenger_fail 'Invalid messenger maintenance marker.'; fi
    if [[ ! -e .messenger.enabled && ! -e .messenger.transition ]]; then messenger_mount_check deploy/Caddyfile "${messenger_base[@]}" || exit 1; echo 'Text messenger is already disabled.'; return; fi
    messenger_write_marker .messenger.transition
    messenger_disable_route || messenger_fail 'Messenger rollback is incomplete; inspect health and retry disable.'
    return
  fi
  messenger_mode
  [[ "$MESSENGER_MODE" == disabled ]] || messenger_fail 'Messenger is already enabled; ordinary release deploys update it.'
  messenger_prepare
  if [[ "$action" == prepare ]]; then echo 'Text messenger database and configuration prepared; public workspace unchanged.'; return; fi
  # The independent encrypted message recovery point is required before any
  # user can enter the new service. K2 supplies this optional backup service.
  [[ -f deploy/messenger-backup.compose.yaml ]] || messenger_fail 'Configure and verify independent messenger backup before activation.'
  messenger_backup_run status || messenger_fail 'A verifiable fresh messenger backup is required.'
  messenger_write_marker .messenger.transition
  trap 'rc=$?; trap - EXIT; if [[ $rc != 0 ]]; then messenger_disable_route || echo "Messenger rollback requires operator recovery." >&2; fi; exit "$rc"' EXIT
  trap 'exit 1' INT TERM
  "${messenger_active[@]}" up -d --wait --wait-timeout 120 --no-deps platform messenger
  "${messenger_active[@]}" up -d --wait --wait-timeout 60 --no-deps --force-recreate caddy
  messenger_public_health enabled
  messenger_write_marker .messenger.enabled
  rm -f -- .messenger.transition
  trap - EXIT INT TERM
  echo 'Text messenger enabled. Voice remains off.'
}
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then messenger_cli "$@"; fi
