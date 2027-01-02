#!/usr/bin/env bash
# Disposable command-level deployment contract. Never invokes real Docker or curl.
set -euo pipefail
umask 077
repo=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
python3 -B "$repo/deploy/test-workspace-postgres-topology.py"
python3 -B "$repo/deploy/test-voice-regular-managed-contract.py"
python3 -B "$repo/deploy/test-voice-regular-managed-executor.py"
python3 -B "$repo/deploy/test-voice-regular-ddns-runtime.py"
python3 -B "$repo/deploy/test-release-schema-gate.py"
python3 -B "$repo/deploy/test-controller-alignment-75-13.py"
python3 -B "$repo/deploy/test-release-schema-transition-review.py"
python3 -B "$repo/deploy/test-schema-maintenance-source.py"
python3 -B "$repo/deploy/test-schema-maintenance-runner.py"
tmpbase=$(cd -- "${TMPDIR:-/tmp}" && pwd -P)
work=$(mktemp -d "$tmpbase/phara-messenger-vps-test.XXXXXXXX")
cleanup(){ [[ "$work" == "$tmpbase"/phara-messenger-vps-test.* && -d "$work" && ! -L "$work" ]] && rm -rf -- "$work"; }
trap cleanup EXIT
mkdir "$work/bin" "$work/root"
root="$work/root"; export MOCK_ROOT="$root" MOCK_LOG="$work/commands" MOCK_MOUNT="$work/mount" MOCK_SCOPE=00000000-0000-4000-8000-000000000001
# Mocks are scoped to this process's temporary PATH only.
cat > "$work/bin/docker" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "$MOCK_LOG"
if [[ $1 == volume ]]; then
 [[ $2 == inspect && ${MOCK_VOLUME_CASE:-missing} != missing ]] || exit 1
 name=${!#}; path="/var/lib/docker/volumes/$name/_data"; driver=local; options=null; project=phara
 case ${MOCK_VOLUME_CASE:-valid} in
  foreign) project=other;; option) options='{"device":"/foreign"}';; driver) driver=foreign;; noncanonical) path="/var/lib/docker/../docker/volumes/$name/_data";; injected) path="/var/lib/docker,readonly/volumes/$name/_data";; mismatched) [[ $name == *probe ]] && path="/other/volumes/$name/_data";;
 esac
 printf '"%s" %s "%s" "%s" "%s"\n' "$driver" "$options" "$name" "$project" "$path"
 exit 0
fi
if [[ $1 == container ]]; then
 if [[ $2 == ls ]]; then
  [[ ${MOCK_VOLUME_CASE:-} != anchorabsent ]] || exit 0
  if [[ "$*" == *'label=com.docker.compose.service=workspace-postgres'* ]]; then exit 0
  elif [[ "$*" == *'label=com.docker.compose.service=messenger-postgres'* ]]; then printf '%064d\n' 11
  elif [[ ${MOCK_VOLUME_CASE:-} == anchordrift ]] && grep -q '^exec --user 10001:10001 ' "$MOCK_LOG"; then printf '%064d\n' 13
  else printf '%064d\n' 12;fi
  exit 0
 fi
 [[ $2 == inspect && "$*" == *'.State.Running'* ]]
 id=${!#}; project=phara; running=true
 if [[ "$id" == "$(printf '%064d' 11)" ]]; then service=messenger-postgres; name=phara_messenger-postgres-data; destination=/var/lib/postgresql/data; rw=true; image_id=$(printf 'sha256:%064d' 9); image_ref=postgres:17.12
 else service=messenger; name=phara_messenger-attachment-space-probe; destination=/run/phara-messenger-space; rw=false; image_id=$(printf 'sha256:%064d' 8); image_ref=$(<.messenger.release);fi
 source=/var/lib/docker/volumes/$name/_data
 [[ ${MOCK_VOLUME_CASE:-} != anchorforeign ]] || project=foreign
 [[ ${MOCK_VOLUME_CASE:-} != anchorstopped ]] || running=false
 [[ ${MOCK_VOLUME_CASE:-} != anchorwrong ]] || source=/unexpected
 [[ ${MOCK_VOLUME_CASE:-} != anchorimage ]] || image_id=$(printf 'sha256:%064d' 1)
 printf '"%s" "%s" "%s" %s "%s" "%s" [{"Type":"volume","Driver":"local","Name":"%s","Source":"%s","Destination":"%s","RW":%s}]\n' "$id" "$project" "$service" "$running" "$image_id" "$image_ref" "$name" "$source" "$destination" "$rw"
 exit 0
fi
if [[ $1 == exec ]]; then
 [[ ${MOCK_VOLUME_CASE:-} != runfail ]] || exit 1
 if [[ "$*" == *'--user 999:999'* ]]; then
  mode=41c0; [[ ${MOCK_VOLUME_CASE:-} != symlink ]] || mode=a1ff
  printf '2049 %s\n' "$mode"
 else
  dev=2049; free=1140850688
  [[ ${MOCK_VOLUME_CASE:-} != wrongdevice ]] || dev=2050
  [[ ${MOCK_VOLUME_CASE:-} != lowspace ]] || free=1140850687
  [[ ${MOCK_VOLUME_CASE:-} != overflow ]] || free=18446744073709551616
  printf '%s %s\n' "$dev" "$free"
 fi
 [[ ${MOCK_VOLUME_CASE:-} != extra ]] || printf 'unexpected\n'
 exit 0
fi
if [[ $1 == image ]]; then
 if [[ $2 == inspect ]]; then
  if [[ "$*" == *'postgres:17.12' && "$*" == *'.Architecture'* ]]; then printf 'sha256:%064d amd64\n' 9
  elif [[ "$*" == *'.Id'* && "$*" == *'org.opencontainers.image.revision'* ]]; then
   tag=${!#}; revision="${tag#*:}"; [[ ${MOCK_VOLUME_CASE:-} != imagedrift ]] || revision=wrong
   printf 'sha256:%064d %s amd64:10001:10001\n' 8 "$revision"
  elif [[ "$*" == *'org.opencontainers.image.revision'* ]]; then
   tag=${!#}; if [[ ${MOCK_BACKUP_IMAGE_DRIFT:-0} == 1 ]]; then echo wrong;else echo "${tag#*:}";fi
  elif [[ "$*" == *'.Architecture'* ]]; then echo 'amd64:10001:10001'; else echo 'sha256:fixture';fi
 fi
 exit 0
fi
if [[ $1 == inspect ]]; then
 if [[ "$*" == *'Previous application image'* ]]; then echo 'Previous application image: phara:fixture'; else cat "$MOCK_MOUNT"; fi
 exit 0
fi
[[ $1 == compose ]]; shift
mode=base
while [[ $# -gt 0 ]]; do
 case $1 in --project-name|--project-directory|--env-file) shift 2;; --file) [[ $2 == *compose.messenger.yaml ]] && mode=messenger; shift 2;; *) break;; esac
done
case $1 in
 config) if [[ $2 == --hash ]]; then shift 2;for name in "$@"; do echo "$name fixture-hash";done;fi;;
 ps) [[ "$*" == *caddy* ]] && echo fixture-caddy || echo fixture-app;;
 run) if [[ "$*" == *'migrate scope' ]]; then echo "$MOCK_SCOPE"; elif [[ ( "$*" == *'messenger-backup status' || "$*" == *'messenger-local-backup status' ) && ${MOCK_BACKUP_FAIL:-0} == 1 ]]; then exit 1;fi;;
 up) if [[ "$*" == *'--force-recreate caddy'* ]]; then if [[ $mode == messenger ]]; then echo "$MOCK_ROOT/deploy/Caddyfile.messenger" > "$MOCK_MOUNT";else echo "$MOCK_ROOT/deploy/Caddyfile" > "$MOCK_MOUNT";fi;fi;;
 exec)
   case ${5:-} in
     postgres|workspace-postgres) db=phara; role=phara; table=phara_schema_migrations; version=75; ledger=${MOCK_WORKSPACE_LEDGER:-exact};;
     messenger-postgres) db=messenger; role=phara_messenger_bootstrap; table=messenger_schema_migrations; version=13; ledger=${MOCK_MESSENGER_LEDGER:-exact};;
     *) exit 1;;
   esac
   query="SELECT current_database()='$db' AND current_user='$role' AND session_user='$role' AND (SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,$version)) FROM public.$table)"
   [[ $# == 18 && "$*" == "exec -T -e PGOPTIONS=-c default_transaction_read_only=on -c statement_timeout=5000 $5 psql -X -w -q -At -v ON_ERROR_STOP=1 -U $role -d $db -c $query" && ${!#} == "$query" ]] || exit 1
   case "$ledger" in exact) echo t;; old|partial|future|live10|live11|live12) echo f;; missing|unreadable) exit 1;; extra) printf 't\nunexpected\n';; *) exit 1;; esac;;
 stop) :;;
 *) echo "Unexpected synthetic Docker operation: $1" >&2;exit 1;;
esac
exit 0
MOCK
cat > "$work/bin/curl" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
u=${!#}; case "$u" in https://phara-fixture.invalid/readyz) if [[ ${MOCK_READY_FAIL:-0} == 1 ]]; then exit 1;else echo ready;fi;; https://phara-fixture.invalid/api/platform/services) echo 401;; https://phara-fixture.invalid/api/messenger/v1/session) if [[ ${MOCK_HTTP_FAIL:-0} == 1 ]]; then echo 503;else echo 401;fi;; https://phara-fixture.invalid/internal/platform/ticket) echo 404;; *) exit 1;; esac
MOCK
cat > "$work/bin/flock" <<'MOCK'
#!/usr/bin/env bash
# The real lock remains in the reviewed production script; no live lock here.
exit 0
MOCK
# The capacity policy is tested synthetically on both Linux and MSYS; the
# production helper still reads the real kernel MemAvailable and fails closed.
export MOCK_REAL_AWK=$(command -v awk) MOCK_MEMORY_WAIT_LOG="$work/memory-waits"
: > "$MOCK_MEMORY_WAIT_LOG"
cat > "$work/bin/awk" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
if [[ $# == 2 && $1 == '/^MemAvailable:/{print $2}' && $2 == /proc/meminfo ]]; then
  if [[ ${MOCK_MISSING_MEMORY:-0} == 1 ]]; then exit 0; fi
  if [[ ${MOCK_LOW_MEMORY:-0} == 1 ]]; then echo 524288; exit 0; fi
  if grep -Eq '^image load|^verified-image-stage$' "$MOCK_LOG"; then
    case ${MOCK_POST_IMAGE_MEMORY:-} in
      permanent) echo 786431; exit 0;;
      transient|drop-at-gate)
        if [[ $(wc -l < "$MOCK_MEMORY_WAIT_LOG") -lt 2 ]] || { [[ $MOCK_POST_IMAGE_MEMORY == drop-at-gate ]] && grep -q 'run .*migrate scope' "$MOCK_LOG"; }; then echo 786431; else echo 786432; fi
        exit 0;;
    esac
  fi
  echo 1048576
else exec "$MOCK_REAL_AWK" "$@";fi
MOCK
cat > "$work/bin/sleep" <<'MOCK'
#!/usr/bin/env bash
# Count the exact bounded wait without sleeping or changing host memory.
set -euo pipefail
[[ $# == 1 && $1 == 5 ]]
printf '%s\n' "$1" >> "$MOCK_MEMORY_WAIT_LOG"
MOCK
chmod +x "$work/bin/docker" "$work/bin/curl" "$work/bin/flock" "$work/bin/awk" "$work/bin/sleep"
# MSYS lacks Linux permission emulation and python3 name on some Windows hosts;
# only fixtures use this optional metadata shim, never the deployed scripts.
if [[ ${MSYSTEM:-} == MINGW* || $(uname -s) == MINGW* || $(uname -s) == MSYS* ]]; then
 cat > "$work/bin/stat" <<'MOCK'
#!/usr/bin/env bash
if [[ $1 == -c && $2 == '%u:%g:%a' && $3 == -- && $4 == .messenger-backups && -d $4 && ! -L $4 ]]; then
 printf '10001:10001:700\n'; exit 0
fi
[[ $1 == -c && $2 == '%u:%a' && $3 == -- && -f $4 && ! -L $4 ]]
printf '%s:600\n' "$(id -u)"
MOCK
 cat > "$work/bin/python3" <<'MOCK'
#!/usr/bin/env bash
MSYS2_ARG_CONV_EXCL='/var/lib/docker/volumes/;/var/lib/postgresql/data;/run/phara-messenger-space' exec python "$@"
MOCK
 chmod +x "$work/bin/stat" "$work/bin/python3"
else
 export MOCK_REAL_STAT=$(command -v stat)
 cat > "$work/bin/stat" <<'MOCK'
#!/usr/bin/env bash
if [[ $1 == -c && $2 == '%u:%g:%a' && $3 == -- && $4 == .messenger-backups && -d $4 && ! -L $4 ]]; then
 printf '10001:10001:700\n'; exit 0
fi
exec "$MOCK_REAL_STAT" "$@"
MOCK
 chmod +x "$work/bin/stat"
fi
export PATH="$work/bin:$PATH"
mkdir -p "$root/deploy" "$root/client-releases"
for f in compose.yaml deploy/Caddyfile;do cp "$repo/$f" "$root/$f";done
printf 'keep unchanged\n' > "$root/client-releases/latest.json"
printf '%s\n' "$root/deploy/Caddyfile" > "$MOCK_MOUNT"
sha1=$(printf 'a%.0s' {1..64});sha2=$(printf 'b%.0s' {1..64});sha3=$(printf 'c%.0s' {1..64})
printf 'PHARA_BASE_URL=https://phara-fixture.invalid\nPHARA_IMAGE=phara:%s\n' "$sha1" > "$root/.env"
stage(){ local name=$1 f;mkdir -p "$root/$name/deploy";for f in compose.yaml compose.messenger.yaml deploy/workspace-postgres-topology.py deploy/Caddyfile deploy/Caddyfile.messenger deploy/vps.sh deploy/prune-phara-images.py deploy/messenger-vps.sh deploy/voice-pilot-guard.sh compose.voice-regular-direct.yaml compose.presence-private.review.yaml deploy/presence-private-managed-contract.py deploy/presence-private-managed-transition.py deploy/presence-private-managed-adapter.py deploy/voice-regular-managed-executor.py deploy/voice-regular-managed-contract.py deploy/voice-regular-ddns-runtime.py deploy/release-schema-gate.py deploy/schema-backup-receipt.py deploy/schema-maintenance-registry.py deploy/schema-maintenance-source.py deploy/schema-maintenance-runner.py deploy/release-schema-transition-review.py deploy/provision-platform.sh deploy/verify-platform.sh deploy/provision-messenger.sh .env.messenger.example deploy/backup.py deploy/messenger-backup.py deploy/messenger-backup.compose.yaml deploy/messenger-backup.env.example deploy/systemd/phara-messenger-backup.service deploy/systemd/phara-messenger-backup.timer deploy/systemd/phara-messenger-backup-status.service deploy/systemd/phara-messenger-backup-status.timer;do mkdir -p "$(dirname -- "$root/$name/$f")"; cp "$repo/$f" "$root/$name/$f";done;
 # The actual independent cleanup helper has its own synthetic Docker tests.
 # This recorder verifies invocation happens only after the deployment commit.
 cat > "$root/$name/deploy/prune-phara-images.py" <<'MOCK'
import hashlib,os,sys
from pathlib import Path
if sys.argv[1]=='ensure-local':
    assert len(sys.argv)==5
    stage,commit,digest=sys.argv[2:]
    assert hashlib.sha256((Path(stage)/'phara-deploy-identities.json').read_bytes()).hexdigest()==digest
    assert len(commit)==64
    with open(os.environ['MOCK_LOG'],'a') as log: log.write('verified-image-stage\n')
    sys.exit(0)
commit=sys.argv[1]
assert f'PHARA_IMAGE=phara:{commit}' in Path('.env').read_text().splitlines()
assert Path('compose.yaml').is_file() and Path('.messenger.release').read_text().strip()==f'phara:{commit}'
Path('.cleanup-observed').write_text(commit+'\n')
sys.exit(1 if os.environ.get('MOCK_PRUNE_FAIL')=='1' else 0)
MOCK
 touch "$root/$name/phara-image.tar.gz"
}
cd "$root"
printf 'PHARA_BACKUP_IMAGE=workspace:fixture\n' >> .env
stage bad-backup-image;touch bad-backup-image/phara-backup-image.tar.gz
if MOCK_BACKUP_IMAGE_DRIFT=1 bash bad-backup-image/deploy/vps.sh "$root/bad-backup-image" "$sha1"; then exit 1;fi
! grep -Eq 'stop app|up .*app' "$MOCK_LOG"
! grep -q '^PHARA_MESSENGER_BACKUP_IMAGE=' .env
[[ ! -e .cleanup-observed ]]
: > "$MOCK_LOG"
# Existing healthy non-Messenger deployment cannot stop writers on old, partial,
# future, missing, unreadable, or ambiguous workspace ledger. No pin forwarded.
for ledger in old partial future missing unreadable extra; do
  : > "$MOCK_LOG"; stage "workspace-$ledger"
  if MOCK_WORKSPACE_LEDGER="$ledger" bash "workspace-$ledger/deploy/vps.sh" "$root/workspace-$ledger" "$sha2"; then exit 1;fi
  grep -q 'exec .*generate_series(1,75)' "$MOCK_LOG"
  ! grep -Eq 'stop app|up .*app|run .*migrate|PHARA_(WORKSPACE|MESSENGER)_M[0-9]+_APPROVAL' "$MOCK_LOG"
  grep -Fxq "PHARA_IMAGE=phara:$sha1" .env
  [[ ! -e .cleanup-observed ]]
done
: > "$MOCK_LOG"
stage disabled;touch disabled/phara-backup-image.tar.gz
bash disabled/deploy/vps.sh "$root/disabled" "$sha1"
grep -Fxq "PHARA_MESSENGER_BACKUP_IMAGE=phara-backup:$sha1" .env
grep -Fxq 'PHARA_BACKUP_IMAGE=workspace:fixture' .env
[[ ! -e .messenger.enabled && $(<.messenger.release) == "phara:$sha1" ]]
[[ $(<.cleanup-observed) == "$sha1" ]]
! grep -Eq 'up .*messenger-postgres|run .*messenger-migrate|stop .*messenger' "$MOCK_LOG"
python3 -I - <<'PY'
import base64, os
with open('.messenger.env','w') as f:
    values={'PHARA_PLATFORM_SCOPE':os.environ['MOCK_SCOPE'],'PHARA_PLATFORM_SIGNING_KEY_ID':'fixture-ticket','PHARA_IDENTITY_WEBHOOK_KEY_ID':'fixture-hook'}
    for i,k in enumerate(('PHARA_PLATFORM_DB_PASSWORD','PHARA_MESSENGER_BOOTSTRAP_PASSWORD','PHARA_MESSENGER_DB_PASSWORD'),1): values[k]=('%02x'%i)*32
    for i,k in enumerate(('PHARA_PLATFORM_SIGNING_SEED','PHARA_PLATFORM_PUBLIC_KEY','PHARA_GATEWAY_KEY','PHARA_PLATFORM_SERVICE_KEY','PHARA_IDENTITY_WEBHOOK_KEY'),4): values[k]=base64.b64encode(bytes([i])*32).decode()
    for k,v in values.items(): f.write(f'{k}={v}\n')
PY
chmod 600 .messenger.env
# An inherited flag cannot activate uploads; explicit opt-in requires verified
# *local* probe/DB volume topology before any service changes.
: > "$MOCK_LOG"
PHARA_MESSENGER_ATTACHMENTS_ENABLED=true bash deploy/messenger-vps.sh prepare
! grep -q '^volume inspect' "$MOCK_LOG"
printf 'PHARA_MESSENGER_ATTACHMENTS_ENABLED=true\n' >> .messenger.env
: > "$MOCK_LOG"
if bash deploy/messenger-vps.sh prepare; then exit 1;fi
! grep -Eq 'up .*messenger-postgres|run .*messenger-migrate' "$MOCK_LOG"
# No new container or mount is created. Only the exact existing active service
# image identities allow the two bounded fixed non-root metadata commands.
source deploy/messenger-vps.sh
: > "$MOCK_LOG"
MOCK_VOLUME_CASE=valid messenger_attachment_disk_preflight
grep -q '^exec --user 999:999 .* /usr/bin/stat --format=%d %f -- /var/lib/postgresql/data$' "$MOCK_LOG"
grep -q '^exec --user 10001:10001 .* /usr/local/bin/phara-messenger attachment-space-probe$' "$MOCK_LOG"
! grep -Eq '^create |^run |^rm |^exec .*--privileged|^exec .*--env' "$MOCK_LOG"
for bad in foreign option driver noncanonical injected mismatched imagedrift anchorabsent anchorforeign anchorstopped anchorwrong anchorimage; do
  : > "$MOCK_LOG"
  if MOCK_VOLUME_CASE="$bad" messenger_attachment_disk_preflight; then exit 1;fi
  ! grep -q '^exec ' "$MOCK_LOG"
done
for bad in symlink wrongdevice lowspace overflow anchordrift runfail extra; do
  : > "$MOCK_LOG"
  if MOCK_VOLUME_CASE="$bad" messenger_attachment_disk_preflight; then exit 1;fi
  ! grep -Eq '^create |^run |^rm ' "$MOCK_LOG"
done
sed -i '/^PHARA_MESSENGER_ATTACHMENTS_ENABLED=/d' .messenger.env
: > "$MOCK_LOG"
bash deploy/messenger-vps.sh prepare
[[ ! -e .messenger.enabled && $(<"$MOCK_MOUNT") == "$root/deploy/Caddyfile" ]]
grep -q 'run .*platform-init' "$MOCK_LOG";grep -q 'run .*messenger-migrate' "$MOCK_LOG"
! grep -Eq 'up .*platform messenger|force-recreate caddy' "$MOCK_LOG"
if bash deploy/messenger-vps.sh enable; then exit 1; fi
[[ ! -e .messenger.enabled && ! -e .messenger.transition ]]
# Simulated K2 status provider, not a real backup or network call.
cat > .messenger-backup.env <<'FIXTURE'
PHARA_BACKUP_BUCKET=fixture
PHARA_BACKUP_PREFIX=fixture/messenger
PHARA_BACKUP_ENDPOINT=https://fixture.invalid
AWS_DEFAULT_REGION=fixture
AWS_ACCESS_KEY_ID=fixture
AWS_SECRET_ACCESS_KEY=fixture
FIXTURE
chmod 600 .messenger-backup.env
# No actual credentials; fixed synthetic format fixture.
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
printf 'PHARA_MESSENGER_BACKUP_AUTH_KEY=%064d\n' 0 > .messenger-backup.auth.env
chmod 600 .messenger-backup.auth.env
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
printf 'PHARA_MESSENGER_BACKUP_AUTH_KEY=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n' > .messenger-backup.auth.env
# A low-capacity host must be denied before a backup container is started.
: > "$MOCK_LOG"
if MOCK_LOW_MEMORY=1 bash deploy/messenger-vps.sh backup-status; then exit 1; fi
! grep -Eq 'run .*messenger-backup status' "$MOCK_LOG"
: > "$MOCK_LOG"
if MOCK_MISSING_MEMORY=1 bash deploy/messenger-vps.sh backup-status; then exit 1; fi
! grep -Eq 'run .*messenger-backup status' "$MOCK_LOG"

touch deploy/messenger-backup.compose.yaml
if MOCK_BACKUP_FAIL=1 bash deploy/messenger-vps.sh enable; then exit 1; fi
[[ ! -e .messenger.enabled && ! -e .messenger.transition ]]
if MOCK_HTTP_FAIL=1 bash deploy/messenger-vps.sh enable; then exit 1; fi
[[ ! -e .messenger.enabled && ! -e .messenger.transition && $(<"$MOCK_MOUNT") == "$root/deploy/Caddyfile" ]]
bash deploy/messenger-vps.sh enable
[[ $(<.messenger.enabled) == text-v1 && ! -e .messenger.transition && $(<"$MOCK_MOUNT") == "$root/deploy/Caddyfile.messenger" ]]
# Channel Info uses one private literal, not inherited or .env configuration.
: > "$MOCK_LOG"
(PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true;export PHARA_MESSENGER_CHANNEL_INFO_ENABLED;messenger_compose_setup;[[ $PHARA_MESSENGER_CHANNEL_INFO_ENABLED == false ]])
[[ ! -s $MOCK_LOG ]]
for value in TRUE '' 1;do
  printf 'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=%s\n' "$value" >> .messenger.env
  : > "$MOCK_LOG";if (messenger_compose_setup);then exit 1;fi;[[ ! -s $MOCK_LOG ]]
  sed -i '/^PHARA_MESSENGER_CHANNEL_INFO_ENABLED=/d' .messenger.env
done
printf 'PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true\n' >> .messenger.env
for ledger in live10 live11 live12 partial future unreadable extra;do
  : > "$MOCK_LOG";if (export MOCK_MESSENGER_LEDGER="$ledger";messenger_compose_setup);then exit 1;fi
  grep -q 'exec .*generate_series(1,13)' "$MOCK_LOG";! grep -Eq 'stop |up |run ' "$MOCK_LOG"
done
for marker in .schema-maintenance.transition .schema-maintenance.recovery;do
  touch "$marker";: > "$MOCK_LOG";if (messenger_compose_setup);then exit 1;fi;[[ ! -s $MOCK_LOG ]];rm -- "$marker"
done
: > "$MOCK_LOG";(messenger_compose_setup;[[ $PHARA_MESSENGER_CHANNEL_INFO_ENABLED == true ]]);grep -q 'exec .*generate_series(1,13)' "$MOCK_LOG";! grep -Eq 'stop |up |run ' "$MOCK_LOG"
sed -i '/^PHARA_MESSENGER_CHANNEL_INFO_ENABLED=/d' .messenger.env
# M013 Discussions is an independent private literal. It never trusts a
# shell/ordinary .env value, enables optional delivery, or touches services.
: > "$MOCK_LOG"
(PHARA_MESSENGER_DISCUSSIONS_ENABLED=true;export PHARA_MESSENGER_DISCUSSIONS_ENABLED;messenger_compose_setup;[[ $PHARA_MESSENGER_DISCUSSIONS_ENABLED == false && $PHARA_MESSENGER_CHANNEL_INFO_ENABLED == false ]])
[[ ! -s $MOCK_LOG ]]
for value in TRUE '' 1;do
  printf 'PHARA_MESSENGER_DISCUSSIONS_ENABLED=%s\n' "$value" >> .messenger.env
  : > "$MOCK_LOG";if (messenger_compose_setup);then exit 1;fi;[[ ! -s $MOCK_LOG ]]
  sed -i '/^PHARA_MESSENGER_DISCUSSIONS_ENABLED=/d' .messenger.env
done
printf 'PHARA_MESSENGER_DISCUSSIONS_ENABLED=true\n' >> .messenger.env
for ledger in live10 live11 live12 partial future unreadable extra;do
  : > "$MOCK_LOG";if (export MOCK_MESSENGER_LEDGER="$ledger";messenger_compose_setup);then exit 1;fi
  grep -q 'exec .*generate_series(1,13)' "$MOCK_LOG";! grep -Eq 'stop |up |run ' "$MOCK_LOG"
done
for marker in .schema-maintenance.transition .schema-maintenance.recovery;do
  touch "$marker";: > "$MOCK_LOG";if (messenger_compose_setup);then exit 1;fi;[[ ! -s $MOCK_LOG ]];rm -- "$marker"
done
: > "$MOCK_LOG";(messenger_compose_setup;[[ $PHARA_MESSENGER_DISCUSSIONS_ENABLED == true && $PHARA_MESSENGER_CHANNEL_INFO_ENABLED == false ]]);grep -q 'exec .*generate_series(1,13)' "$MOCK_LOG";! grep -Eq 'stop |up |run ' "$MOCK_LOG"
sed -i '/^PHARA_MESSENGER_DISCUSSIONS_ENABLED=/d' .messenger.env
# The exact same pre-stop refusal protects all three enabled writers, after
# existing scope verification and before backup status or the ordinary migrator.
for ledger in old partial future missing unreadable extra; do
  : > "$MOCK_LOG"; stage "enabled-workspace-$ledger"
  if MOCK_WORKSPACE_LEDGER="$ledger" bash "enabled-workspace-$ledger/deploy/vps.sh" "$root/enabled-workspace-$ledger" "$sha2"; then exit 1;fi
  grep -q 'run .*migrate scope' "$MOCK_LOG"
  grep -q 'exec .*generate_series(1,75)' "$MOCK_LOG"
  ! grep -Eq 'generate_series\(1,13\)|run .*messenger.*backup status|stop app|up .*app|run .* -T migrate$|run .*messenger-migrate|PHARA_(WORKSPACE|MESSENGER)_M[0-9]+_APPROVAL' "$MOCK_LOG"
  [[ $(<.messenger.release) == "phara:$sha1" ]]
done
# The exact new Messenger ledger is an independent pre-stop gate. Workspace
# passes first; no backup status, old/new writers or approval pins follow a refusal.
# live10/live11/live12 explicitly model complete previous ledgers.
for ledger in live10 live11 live12 old partial future missing unreadable extra; do
  : > "$MOCK_LOG"; stage "enabled-messenger-$ledger"
  if MOCK_MESSENGER_LEDGER="$ledger" bash "enabled-messenger-$ledger/deploy/vps.sh" "$root/enabled-messenger-$ledger" "$sha2"; then exit 1;fi
  grep -q 'run .*migrate scope' "$MOCK_LOG"
  grep -q 'exec .*generate_series(1,75)' "$MOCK_LOG"
  grep -q 'exec .*generate_series(1,13)' "$MOCK_LOG"
  ! grep -Eq 'run .*messenger.*backup status|stop app|up .*app|run .* -T migrate$|run .*messenger-migrate|PHARA_(WORKSPACE|MESSENGER)_M[0-9]+_APPROVAL' "$MOCK_LOG"
  [[ $(<.messenger.release) == "phara:$sha1" ]]
done
# Low/missing memory must abort enabled updates before any Docker image load;
# the independent actual backup status gate below remains mandatory.
: > "$MOCK_LOG";stage blocked-memory
if MOCK_LOW_MEMORY=1 bash blocked-memory/deploy/vps.sh "$root/blocked-memory" "$sha2"; then exit 1; fi
! grep -Eq 'image load|stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"
: > "$MOCK_LOG"
if MOCK_MISSING_MEMORY=1 bash blocked-memory/deploy/vps.sh "$root/blocked-memory" "$sha2"; then exit 1; fi
! grep -Eq 'image load|stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"
[[ $(<.messenger.release) == "phara:$sha1" ]]
# A receipt without its separately authenticated argument cannot request reuse.
: > "$MOCK_LOG";stage blocked-receipt
printf '{}\n' > "$root/blocked-receipt/phara-deploy-identities.json"
cp "$repo/deploy/verify-deploy-images.py" "$root/blocked-receipt/deploy/verify-deploy-images.py"
cp "$repo/deploy/prune-phara-images.py" "$root/blocked-receipt/deploy/prune-phara-images.py"
if bash blocked-receipt/deploy/vps.sh "$root/blocked-receipt" "$sha2"; then exit 1; fi
! grep -Eq 'image load|stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"
if bash blocked-receipt/deploy/vps.sh "$root/blocked-receipt" "$sha2" "$(printf 'd%.0s' {1..64})"; then exit 1; fi
! grep -Eq 'image load|stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"
if bash blocked-receipt/deploy/vps.sh "$root/blocked-receipt" "$sha2" "$(sha256sum "$root/blocked-receipt/phara-deploy-identities.json" | cut -d' ' -f1)"; then exit 1; fi
! grep -Eq 'image load|stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"

: > "$MOCK_LOG";stage blocked-backup
if MOCK_BACKUP_FAIL=1 bash blocked-backup/deploy/vps.sh "$root/blocked-backup" "$sha2"; then exit 1; fi
! grep -Eq 'stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"
[[ $(<.messenger.release) == "phara:$sha1" && $(<.cleanup-observed) == "$sha1" ]]
# The pre-load floor passes, but import temporarily reduces memory. Permanent
# low memory exhausts the fixed wait with no service changes or recovery call.
: > "$MOCK_LOG";: > "$MOCK_MEMORY_WAIT_LOG";stage post-image-low
cp .env "$work/pre-wait.env";touch post-image-low/phara-backup-image.tar.gz
if MOCK_POST_IMAGE_MEMORY=permanent bash post-image-low/deploy/vps.sh "$root/post-image-low" "$sha2"; then exit 1; fi
grep -q '^image load .*phara-image.tar.gz' "$MOCK_LOG";grep -q '^image load .*phara-backup-image.tar.gz' "$MOCK_LOG"
[[ $(wc -l < "$MOCK_MEMORY_WAIT_LOG") -eq 48 ]]
! grep -Eq ' up | stop | run ' "$MOCK_LOG"
cmp -s .env "$work/pre-wait.env"
[[ $(<.messenger.release) == "phara:$sha1" && $(<.cleanup-observed) == "$sha1" ]]
# A second drop during the scope check cannot bypass the actual backup gate.
: > "$MOCK_LOG";: > "$MOCK_MEMORY_WAIT_LOG";stage post-image-drop
if MOCK_POST_IMAGE_MEMORY=drop-at-gate bash post-image-drop/deploy/vps.sh "$root/post-image-drop" "$sha2"; then exit 1; fi
[[ $(wc -l < "$MOCK_MEMORY_WAIT_LOG") -eq 2 ]]
grep -q 'run .*migrate scope' "$MOCK_LOG"
! grep -Eq 'run .*messenger.*backup status|stop app platform messenger|run .*messenger-migrate' "$MOCK_LOG"
cmp -s .env "$work/pre-wait.env"
[[ $(<.messenger.release) == "phara:$sha1" && $(<.cleanup-observed) == "$sha1" ]]
# The exact verified-image route is delegated to the separate receipt verifier
# fixture (its real verifier has independent tests); then recovery passes at
# the unchanged threshold and status is still required before stopping.
: > "$MOCK_LOG";: > "$MOCK_MEMORY_WAIT_LOG";stage enabled
printf '{"fixture":"verified-image-route"}\n' > enabled/phara-deploy-identities.json
cp "$repo/deploy/verify-deploy-images.py" enabled/deploy/verify-deploy-images.py
touch enabled/phara-backup-image.tar.gz
receipt=$(sha256sum enabled/phara-deploy-identities.json | cut -d' ' -f1)
MOCK_POST_IMAGE_MEMORY=transient bash enabled/deploy/vps.sh "$root/enabled" "$sha2" "$receipt"
[[ $(wc -l < "$MOCK_MEMORY_WAIT_LOG") -eq 2 ]]
grep -q '^verified-image-stage$' "$MOCK_LOG"
! grep -q '^image load' "$MOCK_LOG"
python3 -I - <<'PY'
import os
from pathlib import Path
lines=Path(os.environ['MOCK_LOG']).read_text().splitlines()
verified=lines.index('verified-image-stage')
status=next(i for i,s in enumerate(lines) if 'run ' in s and 'messenger-backup status' in s)
stop=next(i for i,s in enumerate(lines) if 'stop app platform messenger' in s)
workspace=next(i for i,s in enumerate(lines) if 'exec -T -e PGOPTIONS=' in s and 'generate_series(1,75)' in s)
messenger=next(i for i,s in enumerate(lines) if 'exec -T -e PGOPTIONS=' in s and 'generate_series(1,13)' in s)
ordinary=next(i for i,s in enumerate(lines) if s.endswith('run --rm --no-deps -T migrate'))
assert verified < workspace < messenger < status < stop < ordinary
import re
assert all(not re.search(r'PHARA_(?:WORKSPACE|MESSENGER)_M[0-9]+_APPROVAL',s) for s in lines)
PY
grep -q 'up .*postgres messenger-postgres' "$MOCK_LOG";grep -q 'stop app platform messenger' "$MOCK_LOG";grep -q 'run .*messenger-migrate' "$MOCK_LOG";grep -q 'up .*app platform messenger' "$MOCK_LOG";grep -q 'no-recreate caddy' "$MOCK_LOG"
[[ $(<.messenger.release) == "phara:$sha2" && $(<.messenger.enabled) == text-v1 ]]
[[ $(<.cleanup-observed) == "$sha2" ]]
: > "$MOCK_LOG";stage pilot-blocked
for marker in .voice-pilot.enabled .voice-pilot.transition .voice-pilot.rollback .voice-regular.enabled .voice-regular.transition .voice-regular.rollback .schema-maintenance.transition .schema-maintenance.recovery .presence-private.enabled .presence-private.transition .presence-private.rollback; do
  touch "$marker"
  if bash pilot-blocked/deploy/vps.sh "$root/pilot-blocked" "$sha3"; then exit 1;fi
  if bash deploy/messenger-vps.sh disable; then exit 1;fi
  if bash deploy/messenger-vps.sh prepare; then exit 1;fi
  [[ ! -s "$MOCK_LOG" && -e .messenger.enabled && $(<"$MOCK_MOUNT") == "$root/deploy/Caddyfile.messenger" ]]
  rm -- "$marker"
done
# Even a well-formed receipt argument cannot enable the staged review
# adapter while its compiled mutation approval remains false.
touch .presence-private.enabled
receipt_fixture=$(printf '%064d' 1)
if bash pilot-blocked/deploy/vps.sh "$root/pilot-blocked" "$sha3" "$receipt_fixture"; then exit 1;fi
[[ ! -s "$MOCK_LOG" && -e .presence-private.enabled ]]
rm -- .presence-private.enabled
# Windows Git Bash can emulate symlinks by copying their target and cannot make
# a dangling link without OS permissions. Linux CI always executes this gate.
if [[ $(uname -s) == Linux ]]; then
  ln -s missing .voice-pilot.enabled
  if bash pilot-blocked/deploy/vps.sh "$root/pilot-blocked" "$sha3"; then exit 1;fi
  [[ ! -s "$MOCK_LOG" ]]; rm -- .voice-pilot.enabled
fi
: > "$MOCK_LOG";stage changed;echo '# changed' >> changed/deploy/Caddyfile.messenger
if bash changed/deploy/vps.sh "$root/changed" "$sha3"; then exit 1; fi
! grep -Eq 'stop |image load' "$MOCK_LOG"
[[ $(<.cleanup-observed) == "$sha2" ]]
bash deploy/messenger-vps.sh disable
[[ ! -e .messenger.enabled && ! -e .messenger.transition && $(<"$MOCK_MOUNT") == "$root/deploy/Caddyfile" && $(<client-releases/latest.json) == 'keep unchanged' ]]
# In disabled mode failed post-commit public readiness skips cleanup, while
# an ordinary cleanup error cannot undo a healthy committed deployment.
rm -f -- .cleanup-observed
stage post-health-fail
MOCK_READY_FAIL=1 bash post-health-fail/deploy/vps.sh "$root/post-health-fail" "$sha3"
[[ ! -e .cleanup-observed && $(<.messenger.release) == "phara:$sha3" ]]
grep -Fxq "PHARA_IMAGE=phara:$sha3" .env
stage cleanup-fail
MOCK_PRUNE_FAIL=1 bash cleanup-fail/deploy/vps.sh "$root/cleanup-fail" "$sha2"
[[ $(<.cleanup-observed) == "$sha2" && $(<.messenger.release) == "phara:$sha2" ]]
grep -Fxq "PHARA_IMAGE=phara:$sha2" .env
printf 'PHARA_BACKUP_PREFIX=fixture/messenger\n' > .backup.env
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
rm -f -- .backup.env
# Local is explicit, never a fallback for malformed/failed S3. Separate local
# service must be selected only after the fixed storage/recipients preflight.
: > "$MOCK_LOG"
printf 'PHARA_MESSENGER_BACKUP_BACKEND=local\nPHARA_BACKUP_PREFIX=fixture/messenger\n' > .messenger-backup.env
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
! grep -Eq 'run .*messenger.*backup status' "$MOCK_LOG"
printf 'PHARA_MESSENGER_BACKUP_BACKEND=other\n' > .messenger-backup.env
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
printf 'PHARA_MESSENGER_BACKUP_BACKEND=local\n' > .messenger-backup.env
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
mkdir .messenger-backups;chmod 700 .messenger-backups
if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
printf 'synthetic public recipients fixture\n' > .backup.recipients
if MOCK_LOW_MEMORY=1 bash deploy/messenger-vps.sh backup-create; then exit 1; fi
! grep -Eq 'run .*messenger-local-backup' "$MOCK_LOG"
bash deploy/messenger-vps.sh backup-create
bash deploy/messenger-vps.sh backup-status
grep -q 'run .*messenger-local-backup create' "$MOCK_LOG";grep -q 'run .*messenger-local-backup status' "$MOCK_LOG"
if MOCK_BACKUP_FAIL=1 bash deploy/messenger-vps.sh enable; then exit 1; fi
[[ ! -e .messenger.enabled && ! -e .messenger.transition ]]
if [[ ${MSYSTEM:-} != MINGW* && $(uname -s) != MINGW* && $(uname -s) != MSYS* ]]; then
 mv .messenger-backups .messenger-backups.fixture;ln -s .messenger-backups.fixture .messenger-backups
 : > "$MOCK_LOG"
 if bash deploy/messenger-vps.sh backup-status; then exit 1; fi
 ! grep -Eq 'run .*messenger-local-backup' "$MOCK_LOG"
fi
printf 'PHARA_IMAGE=evil\n' >> .messenger.env
if bash deploy/messenger-vps.sh prepare; then exit 1; fi
printf 'text-v1\n' > .messenger.transition;chmod 600 .messenger.transition
stage blocked
if bash blocked/deploy/vps.sh "$root/blocked" "$sha3"; then exit 1; fi
[[ $(<.messenger.release) == "phara:$sha2" ]]
echo 'PASS simulated disabled/prepare/backup gate/enable/failed public check rollback/enabled update/config guard/disable/release preservation/invalid env/interrupted maintenance/post-commit cleanup ordering and failure isolation'
