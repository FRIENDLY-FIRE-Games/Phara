#!/usr/bin/env bash
# Explicit text-only deployment, sourced by vps.sh for normal enabled updates.
# Neither an unset marker nor a new application release enables this service.

messenger_fail() { printf '%s\n' "$1" >&2; exit 1; }
# Staged and installed as one explicit deployment artifact; missing or linked
# guard must fail closed instead of silently enabling an older update path.
voice_pilot_guard_path="$(dirname -- "${BASH_SOURCE[0]}")/voice-pilot-guard.sh"
[[ -f "$voice_pilot_guard_path" && ! -L "$voice_pilot_guard_path" ]] || messenger_fail 'Missing reviewed voice pilot deployment interlock.'
source "$voice_pilot_guard_path"
unset voice_pilot_guard_path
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
messenger_files=(compose.messenger.yaml deploy/workspace-postgres-topology.py deploy/voice-pilot-guard.sh deploy/vps.sh compose.voice-regular-direct.yaml compose.presence-private.review.yaml deploy/presence-private-managed-contract.py deploy/presence-private-managed-transition.py deploy/presence-private-managed-adapter.py deploy/voice-regular-managed-executor.py deploy/voice-regular-managed-contract.py deploy/voice-regular-ddns-runtime.py deploy/release-schema-gate.py deploy/schema-backup-receipt.py deploy/schema-maintenance-registry.py deploy/schema-maintenance-source.py deploy/schema-maintenance-runner.py deploy/release-schema-transition-review.py deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/verify-platform.sh deploy/provision-messenger.sh deploy/messenger-vps.sh .env.messenger.example deploy/messenger-backup.py deploy/messenger-backup.compose.yaml deploy/messenger-backup.env.example deploy/systemd/phara-messenger-backup.service deploy/systemd/phara-messenger-backup.timer deploy/systemd/phara-messenger-backup-status.service deploy/systemd/phara-messenger-backup-status.timer)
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
    allowed=required|{key for group in previous for key in group}|{"PHARA_MESSENGER_ATTACHMENTS_ENABLED","PHARA_MESSENGER_CHANNEL_INFO_ENABLED","PHARA_MESSENGER_DISCUSSIONS_ENABLED"}
    for feature in ("PHARA_MESSENGER_ATTACHMENTS_ENABLED","PHARA_MESSENGER_CHANNEL_INFO_ENABLED","PHARA_MESSENGER_DISCUSSIONS_ENABLED"):
        if values.get(feature,"false") not in {"true","false"}:raise ValueError()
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
# Verify the existing active service containers and exact local volume mounts.
# No mounts are created or inherited; the two fixed root metadata commands run
# inside these already-existing namespaces under the exclusive deploy lock.
# Both selected container/image identities and volume metadata are rechecked.
messenger_attachment_volume_anchors() {
  local service name destination writable id view data i image_id image_ref path
  local -a ids=()
  view='{{json .Id}} {{json (index .Config.Labels "com.docker.compose.project")}} {{json (index .Config.Labels "com.docker.compose.service")}} {{json .State.Running}} {{json .Image}} {{json .Config.Image}} {{json .Mounts}}'
  for i in 0 1; do
    if [[ "$i" == 0 ]]; then
      service=messenger-postgres; name=phara_messenger-postgres-data; destination=/var/lib/postgresql/data; writable=true; path=$1; image_id=$3; image_ref=postgres:17.12
    else
      service=messenger; name=phara_messenger-attachment-space-probe; destination=/run/phara-messenger-space; writable=false; path=$2; image_id=$4; image_ref=$5
    fi
    id=$(docker container ls --no-trunc --filter label=com.docker.compose.project=phara --filter "label=com.docker.compose.service=$service" --format '{{.ID}}') || { printf '%s\n' 'Attachment preflight: anchor-list' >&2; return 1; }
    [[ "$id" =~ ^[0-9a-f]{64}$ ]] || { printf '%s\n' 'Attachment preflight: anchor-count-or-id' >&2; return 1; }
    data=$(docker container inspect --format "$view" "$id") || { printf '%s\n' 'Attachment preflight: anchor-inspect' >&2; return 1; }
    python3 -I - "$data" "$id" "$service" "$name" "$destination" "$writable" "$path" "$image_id" "$image_ref" <<'PYTHON' || return 1
import json,sys
reason='anchor-identity'
try:
    raw,id,service,name,destination,writable,path,image_id,image_ref=sys.argv[1:]; decoder=json.JSONDecoder(); fields=[]
    for _ in range(7):
        value,end=decoder.raw_decode(raw.lstrip()); raw=raw.lstrip()[end:];fields.append(value)
    actual,project,actual_service,running,actual_image,actual_ref,mounts=fields
    if raw.strip() or actual!=id or project!='phara' or actual_service!=service or running is not True:raise ValueError()
    reason='anchor-image-identity'
    if actual_image!=image_id or actual_ref!=image_ref:raise ValueError()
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
  done
  [[ "${ids[0]}" != "${ids[1]}" ]] || return 1
  printf '%s %s\n' "${ids[@]}"
}
# Only root metadata is queried: no container/mount creation, host traversal,
# propagation setting, file contents, configuration or database queries.
messenger_attachment_disk_preflight() {
  local db probe view paths_raw anchors anchors_after image revision identity app_id db_identity db_id db_stat probe_stat
  local -a paths
  # Deployment and maintenance entry points already hold FD 9 on .deploy.lock.
  flock -n 9 || { printf '%s\n' 'Attachment preflight: deploy-lock' >&2; return 1; }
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
  [[ ${#paths[@]} == 2 ]] || return 1
  # Pin the ACTIVE application release, not the next deployment's shell tag.
  messenger_private_file .messenger.release || { printf '%s\n' 'Attachment preflight: release-marker' >&2; return 1; }
  image=$(<.messenger.release)
  [[ "$image" =~ ^phara:([0-9a-f]{40}|[0-9a-f]{64})$ ]] || return 1
  revision=${image#phara:}
  identity=$(docker image inspect --format '{{.Id}} {{index .Config.Labels "org.opencontainers.image.revision"}} {{.Architecture}}:{{.Config.User}}' "$image") || return 1
  app_id=${identity%% *}
  [[ "$app_id" =~ ^sha256:[0-9a-f]{64}$ && "$identity" == "$app_id $revision amd64:10001:10001" ]] || { printf '%s\n' 'Attachment preflight: app-image-identity' >&2; return 1; }
  db_identity=$(docker image inspect --format '{{.Id}} {{.Architecture}}' postgres:17.12) || return 1
  db_id=${db_identity%% *}
  [[ "$db_id" =~ ^sha256:[0-9a-f]{64}$ && "$db_identity" == "$db_id amd64" ]] || { printf '%s\n' 'Attachment preflight: db-image-identity' >&2; return 1; }
  anchors=$(messenger_attachment_volume_anchors "${paths[@]}" "$db_id" "$app_id" "$image") || return 1
  # Direct fixed stat commands only. No shell, privileged exec, environment
  # override, network request, new mount or payload read. A sentinel preserves
  # the literal final newline so arbitrary output cannot be accepted.
  db_stat=$(timeout --signal=TERM --kill-after=2s 5s docker exec --user 999:999 "${anchors%% *}" /usr/bin/stat --format='%d %f' -- /var/lib/postgresql/data && printf '.') || { printf '%s\n' 'Attachment preflight: db-root-stat' >&2; return 1; }
  probe_stat=$(timeout --signal=TERM --kill-after=2s 5s docker exec --user 10001:10001 "${anchors#* }" /usr/local/bin/phara-messenger attachment-space-probe && printf '.') || { printf '%s\n' 'Attachment preflight: probe-root-stat' >&2; return 1; }
  anchors_after=$(messenger_attachment_volume_anchors "${paths[@]}" "$db_id" "$app_id" "$image") || return 1
  if [[ "$anchors_after" != "$anchors" || "$(docker volume inspect --format "$view" phara_messenger-postgres-data)" != "$db" || "$(docker volume inspect --format "$view" phara_messenger-attachment-space-probe)" != "$probe" || "$(docker image inspect --format '{{.Id}} {{index .Config.Labels "org.opencontainers.image.revision"}} {{.Architecture}}:{{.Config.User}}' "$image")" != "$identity" || "$(docker image inspect --format '{{.Id}} {{.Architecture}}' postgres:17.12)" != "$db_identity" ]]; then printf '%s\n' 'Attachment preflight: anchor-or-volume-drift' >&2; return 1; fi
  python3 -I - "$db_stat" "$probe_stat" <<'PYTHON'
import re,sys
reason='stat-output'
try:
    db=re.fullmatch(r'([1-9][0-9]{0,19}) ([0-9a-f]{1,8})\n\.',sys.argv[1]); probe=re.fullmatch(r'([1-9][0-9]{0,19}) (0|[1-9][0-9]{0,19})\n\.',sys.argv[2])
    if not db or not probe:raise ValueError()
    dev,mode=int(db[1]),int(db[2],16); probe_dev,available=int(probe[1]),int(probe[2])
    if max(dev,probe_dev,available)>2**64-1:raise ValueError()
    reason='db-root-directory'
    if mode&0o170000!=0o040000:raise ValueError()
    reason='common-device'
    if dev!=probe_dev:raise ValueError()
    reason='free-reserve'
    if available < (1<<30)+2*(8<<20)*4:raise ValueError()
except (ValueError,TypeError,IndexError):
    print('Attachment preflight: '+reason,file=sys.stderr);sys.exit(1)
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
  # The private validated file is the sole source; neither inherited shell nor
  # the base .env may activate this independently reviewed capability.
  PHARA_MESSENGER_CHANNEL_INFO_ENABLED=$(sed -n 's/^PHARA_MESSENGER_CHANNEL_INFO_ENABLED=//p' .messenger.env)
  export PHARA_MESSENGER_CHANNEL_INFO_ENABLED="${PHARA_MESSENGER_CHANNEL_INFO_ENABLED:-false}"
  # Discussion list/follow capability is independent of quiet delivery.
  PHARA_MESSENGER_DISCUSSIONS_ENABLED=$(sed -n 's/^PHARA_MESSENGER_DISCUSSIONS_ENABLED=//p' .messenger.env)
  export PHARA_MESSENGER_DISCUSSIONS_ENABLED="${PHARA_MESSENGER_DISCUSSIONS_ENABLED:-false}"
  if [[ "$PHARA_MESSENGER_DISCUSSIONS_ENABLED" == true ]]; then
    [[ ! -e .schema-maintenance.transition && ! -L .schema-maintenance.transition && ! -e .schema-maintenance.recovery && ! -L .schema-maintenance.recovery ]] || messenger_fail 'Discussions must stay off during numbered maintenance.'
    messenger_marker .messenger.enabled || messenger_fail 'Discussions require an existing enabled Messenger release.'
    local discussion_query discussion_exact
    [[ -f deploy/release-schema-gate.py && ! -L deploy/release-schema-gate.py && $(python3 -B -I deploy/release-schema-gate.py messenger-label) == M013 ]] || messenger_fail 'Discussions require reviewed Messenger13.'
    discussion_query=$(python3 -B -I deploy/release-schema-gate.py messenger-sql) || messenger_fail 'Discussions schema pin unavailable.'
    discussion_exact=$("${messenger_active[@]}" exec -T -e 'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000' messenger-postgres psql -X -w -q -At -v ON_ERROR_STOP=1 -U phara_messenger_bootstrap -d messenger -c "$discussion_query" </dev/null 2>/dev/null) || messenger_fail 'Discussions exact Messenger13 ledger unavailable.'
    [[ "$discussion_exact" == t ]] || messenger_fail 'Discussions require exact live Messenger13.'
  fi
  if [[ "$PHARA_MESSENGER_CHANNEL_INFO_ENABLED" == true ]]; then
    [[ ! -e .schema-maintenance.transition && ! -L .schema-maintenance.transition && ! -e .schema-maintenance.recovery && ! -L .schema-maintenance.recovery ]] || messenger_fail 'Channel Info must stay off during numbered maintenance.'
    messenger_marker .messenger.enabled || messenger_fail 'Channel Info requires an existing enabled Messenger release.'
    local query exact
    [[ -f deploy/release-schema-gate.py && ! -L deploy/release-schema-gate.py && $(python3 -B -I deploy/release-schema-gate.py messenger-label) == M013 ]] || messenger_fail 'Channel Info requires reviewed Messenger13.'
    query=$(python3 -B -I deploy/release-schema-gate.py messenger-sql) || messenger_fail 'Channel Info schema pin unavailable.'
    exact=$("${messenger_active[@]}" exec -T -e 'PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000' messenger-postgres psql -X -w -q -At -v ON_ERROR_STOP=1 -U phara_messenger_bootstrap -d messenger -c "$query" </dev/null 2>/dev/null) || messenger_fail 'Channel Info exact Messenger13 ledger unavailable.'
    [[ "$exact" == t ]] || messenger_fail 'Channel Info requires exact live Messenger13.'
  fi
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
messenger_owner_separation_transition() {
  # One reviewed source-only transition; no generic override, credential or
  # cluster-role change. The normal active Compose/provision remain unchanged
  # until the usual successful release commit. Only the exact verifier file
  # may be installed early under the existing deployment lock.
  local stage=$1 added=0
  local old_compose=d83ab37ce08972b5a61564fa35b9f99efd024c592df87992d67383aca59492c4
  local old_provision=42abc9b44825c4b941e51c065dfded1a2faac4a7abb740c62f56b0a9f1cb2c94
  local new_compose=261126fcd4d20c1001aa89aae3eb35a787902cf15f6e9083250f0319aca81586
  local new_provision=ab167c5b0c22e1d349c60d200b80fab4b554a46ea9249fbface3d76d21a590b5
  local verifier=e156bb03578897a4d7d108c47cc955474c49c2081f5d0066f708a2c3cfc13646
  local file=deploy/verify-platform.sh
  [[ $(sha256sum -- compose.messenger.yaml | cut -d' ' -f1) == "$old_compose" && $(sha256sum -- deploy/provision-platform.sh | cut -d' ' -f1) == "$old_provision" &&
     $(sha256sum -- "$stage/compose.messenger.yaml" | cut -d' ' -f1) == "$new_compose" && $(sha256sum -- "$stage/deploy/provision-platform.sh" | cut -d' ' -f1) == "$new_provision" &&
     -f "$stage/$file" && ! -L "$stage/$file" && $(sha256sum -- "$stage/$file" | cut -d' ' -f1) == "$verifier" &&
     -f compose.yaml && ! -L compose.yaml && -f "$stage/compose.yaml" && ! -L "$stage/compose.yaml" ]] || return 1
  cmp -s -- compose.yaml "$stage/compose.yaml" || return 1
  flock -n 9 || return 1
  if [[ -e "$file" || -L "$file" ]]; then
    [[ -f "$file" && ! -L "$file" && $(sha256sum -- "$file" | cut -d' ' -f1) == "$verifier" ]] || return 1
  else
    install -m 0644 -- "$stage/$file" "$file" || return 1
    added=1
  fi
  [[ -f "$file" && ! -L "$file" && $(sha256sum -- "$file" | cut -d' ' -f1) == "$verifier" ]] || return 1
  local -a verify=("${messenger_compose[@]}" --file "$stage/compose.yaml" --file "$stage/compose.messenger.yaml")
  # Before any service stop/drain: use only the already configured, existing
  # platform runtime login and exact scope. Never invoke admin provisioning.
  if ! "${verify[@]}" config --quiet || ! "${verify[@]}" run --rm --no-deps --pull never -T platform-init; then
    if [[ "$added" == 1 && -f "$file" && ! -L "$file" && $(sha256sum -- "$file" | cut -d' ' -f1) == "$verifier" ]]; then rm -f -- "$file"; fi
    echo 'Existing platform runtime role was not verified; active provisioning and Compose unchanged.' >&2
    return 1
  fi
}
messenger_check_files() {
  local stage=$1 file
  for file in compose.messenger.yaml deploy/Caddyfile.messenger deploy/provision-platform.sh deploy/provision-messenger.sh; do
    [[ -f "$file" && ! -L "$file" && -f "$stage/$file" && ! -L "$stage/$file" ]] || messenger_fail 'Missing active or staged messenger deployment configuration.'
    if [[ "$file" != compose.messenger.yaml && "$file" != deploy/provision-platform.sh ]] && ! cmp -s -- "$file" "$stage/$file"; then messenger_fail 'Apply messenger proxy/provisioning changes in a separate maintenance window.'; fi
  done
  file=deploy/verify-platform.sh
  [[ -f "$stage/$file" && ! -L "$stage/$file" ]] || messenger_fail 'Missing staged platform runtime verifier.'
  if cmp -s -- deploy/provision-platform.sh "$stage/deploy/provision-platform.sh" && [[ -f "$file" && ! -L "$file" ]] && cmp -s -- "$file" "$stage/$file"; then return; fi
  messenger_owner_separation_transition "$stage" || messenger_fail 'Apply unreviewed messenger provisioning changes in a separate maintenance window.'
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
  "${messenger_active[@]}" up -d --wait --wait-timeout 120 --no-recreate "${WORKSPACE_SERVICE:-postgres}" messenger-postgres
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

# Image loading can temporarily reduce MemAvailable. Keep exactly the same
# recovery floor and hold callers' deployment lock while waiting, at most
# 48 five-second sleeps. The actual backup gate still rechecks the kernel.
messenger_wait_after_images() {
  local attempt
  for ((attempt=0; attempt<=48; attempt++)); do
    if messenger_memory_preflight 2>/dev/null; then
      if (( attempt > 0 )); then echo 'Recovery memory headroom recovered after image preparation.'; fi
      return 0
    fi
    if (( attempt == 0 )); then echo 'Waiting up to 240 seconds for recovery memory headroom after image preparation.' >&2; fi
    if (( attempt == 48 )); then return 1; fi
    sleep 5 || return 1
  done
  return 1
}

messenger_backup_run() {
  local action=$1 file backend service
  [[ "$action" == create || "$action" == status || "$action" == status-receipt ]] || return 1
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
  if [[ "$action" == status-receipt ]]; then
    local adapter=${2:-} stack=${3:-}
    [[ "$backend" == local && "$adapter" =~ ^/opt/phara/[.]release[.][a-zA-Z0-9]+/deploy/schema-backup-receipt[.]py$ && -f "$adapter" && ! -L "$adapter" && "$stack" =~ ^[0-9a-f]{64}$ ]] || return 1
    "${messenger_active[@]}" --file deploy/messenger-backup.compose.yaml run --rm --no-deps -T --entrypoint python3 -v "$adapter:/opt/phara/schema-backup-receipt.py:ro" "$service" -I /opt/phara/schema-backup-receipt.py messenger status "$stack"
  else
  "${messenger_active[@]}" --file deploy/messenger-backup.compose.yaml run --rm --no-deps -T "$service" "$action"
  fi
}
messenger_archive_delta_require_inactive() {
  local candidate
  if [[ -e .archive-delta-transition || -L .archive-delta-transition ]]; then
    messenger_fail 'Archive delta transition is unresolved; operator review required.'
  fi
  for candidate in .release.* .release-delta.*; do
    if [[ -e "$candidate" || -L "$candidate" ]]; then
      if [[ "$candidate" =~ ^\.release\.[a-f0-9]{32}$ || "$candidate" == .release-delta.* ]]; then
        messenger_fail 'Archive delta stage is unresolved; operator review required.'
      fi
    fi
  done
}
messenger_cli() {
  set -euo pipefail
  umask 077
  local action=${1:-} image
  [[ $# == 1 && ( "$action" == prepare || "$action" == enable || "$action" == disable || "$action" == backup-create || "$action" == backup-status ) ]] || messenger_fail 'Usage: deploy/messenger-vps.sh prepare|enable|disable|backup-create|backup-status'
  cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
  [[ -f .env && -f compose.yaml ]] || messenger_fail 'Deploy the base workspace first.'
  if [[ "$action" == backup-* ]]; then
    # Existing read/backup recovery path unchanged.
    exec 9>.deploy.lock
    flock -w 120 9
  else
    if [[ -e .deploy.lock || -L .deploy.lock ]]; then
      [[ -f .deploy.lock && ! -L .deploy.lock && $(stat -c '%u:%a:%h:%s' -- .deploy.lock) == "$(id -u):600:1:0" ]] || messenger_fail 'Invalid deployment mutex identity.'
    fi
    exec 9<>.deploy.lock
    flock -n 9
    [[ -f .deploy.lock && ! -L .deploy.lock && $(stat -c '%u:%a:%h:%s' -- .deploy.lock) == "$(id -u):600:1:0" && $(stat -Lc '%d:%i' "/proc/$$/fd/9") == "$(stat -c '%d:%i' -- .deploy.lock)" ]] || messenger_fail 'Deployment mutex identity changed.'
    messenger_archive_delta_require_inactive || exit 1
    voice_pilot_require_inactive || exit 1
  fi
  WORKSPACE_SERVICE=$(python3 -B -I deploy/workspace-postgres-topology.py "$PWD") || messenger_fail 'Workspace cluster selector refused.'
  [[ "$WORKSPACE_SERVICE" == postgres || "$WORKSPACE_SERVICE" == workspace-postgres ]] || messenger_fail 'Invalid workspace cluster selector.'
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
