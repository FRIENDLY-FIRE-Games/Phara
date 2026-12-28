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
# Verify the existing service containers holding references to both exact
# named volumes. Docker refuses to remove volumes referenced by containers.
# Callers hold the exclusive deployment lock, so the verified anchors cannot
# be removed by another Phara deployment between inspect and probe creation.
# No mounts from these containers are inherited (the DB has an init-script
# bind); only the two explicitly verified named volumes may enter the probe.
messenger_attachment_volume_anchors() {
  local service name destination writable id view data i
  local -a ids=()
  view='{{json .Id}} {{json (index .Config.Labels "com.docker.compose.project")}} {{json (index .Config.Labels "com.docker.compose.service")}} {{json .State.Running}} {{json .Mounts}}'
  for i in 0 1; do
    if [[ "$i" == 0 ]]; then
      service=messenger-postgres; name=phara_messenger-postgres-data; destination=/var/lib/postgresql/data; writable=true
    else
      service=messenger; name=phara_messenger-attachment-space-probe; destination=/run/phara-messenger-space; writable=false
    fi
    id=$(docker container ls --no-trunc --filter label=com.docker.compose.project=phara --filter "label=com.docker.compose.service=$service" --format '{{.ID}}') || { printf '%s\n' 'Attachment preflight: anchor-list' >&2; return 1; }
    [[ "$id" =~ ^[0-9a-f]{64}$ ]] || { printf '%s\n' 'Attachment preflight: anchor-count-or-id' >&2; return 1; }
    data=$(docker container inspect --format "$view" "$id") || { printf '%s\n' 'Attachment preflight: anchor-inspect' >&2; return 1; }
    python3 -I - "$data" "$id" "$service" "$name" "$destination" "$writable" "$1" <<'PYTHON' || return 1
import json,sys
reason='anchor-identity'
try:
    raw,id,service,name,destination,writable,path=sys.argv[1:]; decoder=json.JSONDecoder(); fields=[]
    for _ in range(5):
        value,end=decoder.raw_decode(raw.lstrip()); raw=raw.lstrip()[end:];fields.append(value)
    actual,project,actual_service,running,mounts=fields
    if raw.strip() or actual!=id or project!='phara' or actual_service!=service or running is not True:raise ValueError()
    reason='anchor-mount-identity'
    if not isinstance(mounts,list) or any(not isinstance(row,dict) for row in mounts):raise ValueError()
    matches=[row for row in mounts if row.get('Name')==name or row.get('Source')==path or row.get('Destination')==destination]
    if len(matches)!=1:raise ValueError()
    row=matches[0]
    if row.get('Type')!='volume' or row.get('Driver')!='local' or row.get('Name')!=name or row.get('Source')!=path or row.get('Destination')!=destination or row.get('RW') is not (writable=='true'):raise ValueError()
except (ValueError,TypeError):
    print('Attachment preflight: '+reason,file=sys.stderr);sys.exit(1)
PYTHON
    ids+=("$id")
    shift
  done
  [[ "${ids[0]}" != "${ids[1]}" ]] || return 1
  printf '%s %s\n' "${ids[@]}"
}
# Verify exact existing Compose local-volume roots without asking the deploy
# account to traverse Docker's private directory. Named mounts are immutable
# rprivate, and unlike host binds they are supported below Docker's data root.
# Only root metadata is read, never any database file. Active anchored volume
# references under the deployment lock prevent implicit volume creation.
messenger_attachment_disk_preflight() {
  local db probe view paths_raw anchors anchors_after image revision identity image_id cid mounts operation result rc=0
  local -a paths
  # The deployment and maintenance entry points already hold FD 9 on
  # .deploy.lock. Refuse an invocation without that exclusive lock.
  flock -n 9 || { printf '%s\n' 'Attachment preflight: deploy-lock' >&2; return 1; }
  # Only fixed diagnostic codes; never print inspected metadata or env values.
  view='{{json .Driver}} {{json .Options}} {{json .Name}} {{json (index .Labels "com.docker.compose.project")}} {{json .Mountpoint}}'
  db=$(docker volume inspect --format "$view" phara_messenger-postgres-data) || { printf '%s\n' 'Attachment preflight: db-volume-inspect' >&2; return 1; }
  probe=$(docker volume inspect --format "$view" phara_messenger-attachment-space-probe) || { printf '%s\n' 'Attachment preflight: probe-volume-inspect' >&2; return 1; }
  paths_raw=$(python3 -I - "$db" "$probe" <<'PYTHON'
import json,posixpath,re,sys
try:
    parser=json.JSONDecoder(); paths=[]; reason='volume-metadata'
    for raw,expected in zip(sys.argv[1:],('phara_messenger-postgres-data','phara_messenger-attachment-space-probe'),strict=True):
        fields=[]
        for _ in range(5):
            value,end=parser.raw_decode(raw.lstrip()); raw=raw.lstrip()[end:];fields.append(value)
        driver,options,name,project,path=fields
        reason='volume-metadata'
        if raw.strip() or driver!='local' or options not in (None,{}) or name!=expected or project!='phara' or not isinstance(path,str) or not re.fullmatch(r'/[A-Za-z0-9_./-]+',path) or any(p in ('','.', '..') for p in path.split('/')[1:]) or posixpath.normpath(path)!=path or not path.endswith('/volumes/'+expected+'/_data') or path.endswith('/'):raise ValueError()
        paths.append(path)
    reason='volume-parent'
    if paths[0].rsplit('/',2)[0]!=paths[1].rsplit('/',2)[0]:raise ValueError()
    sys.stdout.buffer.write(('\n'.join(paths)+'\n').encode('ascii'))
except (ValueError,TypeError):
    print('Attachment preflight: '+reason,file=sys.stderr);sys.exit(1)
PYTHON
  ) || return 1
  mapfile -t paths <<< "$paths_raw"
  [[ ${#paths[@]} == 2 ]] || { printf '%s\n' 'Attachment preflight: volume-path-count' >&2; return 1; }
  anchors=$(messenger_attachment_volume_anchors "${paths[@]}") || return 1
  # Pin the already-installed active recovery tool by exact revision and image
  # ID; never use a tag selected by inherited shell state, never pull an image.
  messenger_private_file .messenger.release || { printf '%s\n' 'Attachment preflight: release-marker' >&2; return 1; }
  revision=$(<.messenger.release)
  [[ "$revision" =~ ^phara:([0-9a-f]{40}|[0-9a-f]{64})$ ]] || { printf '%s\n' 'Attachment preflight: release-revision' >&2; return 1; }
  revision=${revision#phara:}
  image=$(sed -n 's/^PHARA_MESSENGER_BACKUP_IMAGE=//p' .env) || { printf '%s\n' 'Attachment preflight: backup-image-config' >&2; return 1; }
  [[ "$image" == "phara-backup:$revision" ]] || { printf '%s\n' 'Attachment preflight: backup-image-tag' >&2; return 1; }
  identity=$(docker image inspect --format '{{.Id}} {{index .Config.Labels "org.opencontainers.image.revision"}} {{.Architecture}}:{{.Config.User}}' "$image") || { printf '%s\n' 'Attachment preflight: backup-image-inspect' >&2; return 1; }
  image_id=${identity%% *}
  [[ "$image_id" =~ ^sha256:[0-9a-f]{64}$ && "$identity" == "$image_id $revision amd64:10001:10001" ]] || { printf '%s\n' 'Attachment preflight: backup-image-identity' >&2; return 1; }
  operation=$(cat <<'PYTHON'
import os,stat,sys
try:
    targets=('/var/lib/postgresql/data','/run/phara-volume-probe')
    names=('phara_messenger-postgres-data','phara_messenger-attachment-space-probe')
    # mountinfo reports actual filesystem-relative source roots after resolving
    # the host paths. Require the exact inspected absolute root, common parent and
    # read-only mounts; reject symlink redirection or unexpected mount topology.
    # A filesystem-relative root differing from that absolute path is ambiguous
    # without privileged host traversal and therefore fails closed.
    reason='mountinfo-read'
    with open('/proc/self/mountinfo',encoding='ascii') as handle: info=[line.split() for line in handle]
    roots=[];devices=[]
    for target,name,source in zip(targets,names,sys.argv[1:],strict=True):
        reason='mount-record'
        records=[row for row in info if row[4]==target]
        if len(records)!=1 or any(row[4].startswith(target+'/') for row in info):raise ValueError()
        row=records[0];root=row[3];reason='mount-root-stat';actual=os.lstat(target)
        reason='mount-target'
        if not stat.S_ISDIR(actual.st_mode) or os.path.realpath(target)!=target:raise ValueError()
        reason='mount-propagation'
        if any(field.startswith(('shared:','master:','propagate_from:')) or field=='unbindable' for field in row[6:row.index('-')]):raise ValueError()
        reason='mount-readonly'
        if 'ro' not in row[5].split(','):raise ValueError()
        reason='mount-source-suffix'
        if not root.endswith('/volumes/'+name+'/_data'):raise ValueError()
        reason='mount-source-root'
        if root!=source:raise ValueError()
        reason='mount-device'
        if row[2]!=f'{os.major(actual.st_dev)}:{os.minor(actual.st_dev)}':raise ValueError()
        roots.append(root.rsplit('/',2)[0]);devices.append(actual.st_dev)
    reason='mount-common-device'
    if roots[0]!=roots[1] or devices[0]!=devices[1]:raise ValueError()
    reason='mount-statvfs'
    fs=os.statvfs(targets[1])
    reason='mount-statvfs-readonly'
    if not fs.f_flag & os.ST_RDONLY:raise ValueError()
    reason='mount-free-reserve'
    if fs.f_bavail*fs.f_frsize < (1<<30)+2*(8<<20)*4:raise ValueError()
    print('verified')
except (OSError,ValueError,TypeError,IndexError):
    print('Attachment preflight: '+reason,file=sys.stderr);sys.exit(1)
PYTHON
  ) || return 1
  # The backup image inherits PostgreSQL's VOLUME at this exact destination;
  # overriding it prevents creation of an unrelated anonymous volume.
  cid=$(docker create --pull never --network none --read-only --user 10001:10001 --cap-drop ALL \
    --security-opt no-new-privileges --pids-limit 16 --memory 64m --memory-swap 64m --cpus 0.25 \
    --mount "type=volume,source=phara_messenger-postgres-data,target=/var/lib/postgresql/data,readonly,volume-nocopy" \
    --mount "type=volume,source=phara_messenger-attachment-space-probe,target=/run/phara-volume-probe,readonly,volume-nocopy" \
    --entrypoint /usr/bin/python3 "$image_id" -I -B -c "$operation" "${paths[@]}") || { printf '%s\n' 'Attachment preflight: container-create' >&2; return 1; }
  [[ "$cid" =~ ^[0-9a-f]{64}$ ]] || { printf '%s\n' 'Attachment preflight: container-id' >&2; return 1; }
  # Reconfirm both exact active references and volume identities while the
  # newly-created probe also holds references. Fail without running it if the
  # anchors or metadata changed. No path or inspected metadata is printed.
  anchors_after=$(messenger_attachment_volume_anchors "${paths[@]}") || rc=1
  if [[ "$anchors_after" != "$anchors" || "$(docker volume inspect --format "$view" phara_messenger-postgres-data)" != "$db" || "$(docker volume inspect --format "$view" phara_messenger-attachment-space-probe)" != "$probe" ]]; then printf '%s\n' 'Attachment preflight: anchor-or-volume-drift' >&2; rc=1; fi
  mounts=$(docker container inspect --format '{{json .Mounts}}' "$cid") || { printf '%s\n' 'Attachment preflight: container-mount-inspect' >&2; rc=1; }
  if [[ "$rc" == 0 ]]; then
    python3 -I - "$mounts" "${paths[@]}" <<'PYTHON' || rc=1
import json,sys
reason='container-mount-shape'
try:
    mounts=json.loads(sys.argv[1]); names=('phara_messenger-postgres-data','phara_messenger-attachment-space-probe'); expected=dict(zip(('/var/lib/postgresql/data','/run/phara-volume-probe'),zip(names,sys.argv[2:],strict=True),strict=True))
    if not isinstance(mounts,list):raise ValueError()
    reason='container-mount-count'
    if len(mounts)!=2:raise ValueError()
    for row in mounts:
        reason='container-mount-shape'
        if not isinstance(row,dict):raise ValueError()
        reason='container-mount-type'
        if row.get('Type')!='volume' or row.get('Driver')!='local':raise ValueError()
        reason='container-mount-readonly'
        if row.get('RW') is not False:raise ValueError()
        reason='container-mount-propagation'
        if row.get('Propagation') not in (None,'','rprivate'):raise ValueError()
        reason='container-mount-target-source'
        destination=row.get('Destination'); source=(row.get('Name'),row.get('Source'))
        if destination not in expected or expected.pop(destination)!=source:raise ValueError()
    if expected:raise ValueError()
except (ValueError,TypeError,AttributeError):
    print('Attachment preflight: '+reason,file=sys.stderr);sys.exit(1)
PYTHON
  fi
  if [[ "$rc" == 0 ]]; then
    # Preserve the exact trailing newline using a sentinel, and reject any
    # unexpected stdout. stderr is not data; report the generic gate failure.
    result=$(timeout --signal=TERM --kill-after=5s 20s docker start --attach "$cid" && printf '.') || { printf '%s\n' 'Attachment preflight: container-start-or-probe' >&2; rc=1; }
    [[ "$result" == $'verified\n.' ]] || { printf '%s\n' 'Attachment preflight: container-output' >&2; rc=1; }
  fi
  # Only the newly-created ephemeral container and any unexpected anonymous
  # volume; Docker never removes named volumes with container rm --volumes.
  docker rm --force --volumes "$cid" >/dev/null || { printf '%s\n' 'Attachment preflight: container-cleanup' >&2; rc=1; }
  [[ "$rc" == 0 ]]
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
