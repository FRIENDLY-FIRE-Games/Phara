#!/usr/bin/env bash
# Real Docker/Compose scratch contract, synthetic bytes only.
set -euo pipefail
repo=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
tmpbase=$(cd -- "${TMPDIR:-/tmp}" && pwd -P)
work=$(mktemp -d "$tmpbase/phara-scratch-test.XXXXXXXX")
volume=phara-scratch-test-${GITHUB_RUN_ID:-$$}-${GITHUB_RUN_ATTEMPT:-1}
created=0
cleanup() {
  if [[ $created == 1 ]]; then docker volume rm "$volume" >/dev/null; fi
  [[ "$work" == "$tmpbase"/phara-scratch-test.* && -d "$work" && ! -L "$work" ]] && rm -rf -- "$work"
}
trap cleanup EXIT
cp "$repo/deploy/workspace-local-backup.compose.yaml" "$work/workspace.yaml"
cp "$repo/deploy/messenger-backup.compose.yaml" "$work/messenger.yaml"
printf 'networks:\n  messenger-data: {}\n' > "$work/base.yaml"
printf 'FIXTURE=1\n' > "$work/.workspace-backup.auth.env"
printf 'FIXTURE=1\n' > "$work/.messenger-backup.env"
printf 'FIXTURE=1\n' > "$work/.messenger-backup.auth.env"
export POSTGRES_PASSWORD=fixture PHARA_WORKSPACE_RESTORE_PASSWORD=fixture PHARA_MESSENGER_DB_PASSWORD=fixture PHARA_PLATFORM_SCOPE=00000000-0000-4000-8000-000000000001
docker compose --project-name phara-scratch-fixture --project-directory "$work" --profile '*' -f "$work/workspace.yaml" config --format json > "$work/workspace.json"
docker compose --project-name phara-scratch-fixture --project-directory "$work" --profile '*' -f "$work/base.yaml" -f "$work/messenger.yaml" config --format json > "$work/messenger.json"
python3 - "$work" <<'PY'
import json,pathlib,sys
root=pathlib.Path(sys.argv[1])
opts='rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001'
for kind,names in [('workspace',['workspace-backup','workspace-restore']),('messenger',['messenger-backup','messenger-restore','messenger-local-backup','messenger-local-restore'])]:
    cfg=json.loads((root/(kind+'.json')).read_text())
    v=cfg['volumes']['recovery-scratch']
    assert v['driver']=='local' and v['driver_opts']=={'type':'tmpfs','device':'tmpfs','o':opts},v
    for name in names:
        s=cfg['services'][name]
        mounts=[m for m in s['volumes'] if m['target']=='/run/phara-messenger-scratch']
        assert len(mounts)==1 and mounts[0]['type']=='volume' and mounts[0]['source']=='recovery-scratch' and mounts[0]['volume']['nocopy'] is True,(name,mounts)
        assert not s.get('tmpfs') and s['read_only'] is True,name
PY
[[ "$volume" =~ ^phara-scratch-test-[0-9]+-[0-9]+$ ]]
if docker volume inspect "$volume" >/dev/null 2>&1; then echo 'Scratch fixture volume already exists' >&2; exit 1; fi
docker volume create --driver local --opt type=tmpfs --opt device=tmpfs --opt o=rw,noexec,nosuid,nodev,noswap,size=268435456,mode=0700,uid=10001,gid=10001 "$volume" >/dev/null
created=1
run=(docker run --rm --network none --read-only --memory 512m --memory-swap 512m --cap-drop ALL --security-opt no-new-privileges --user 10001:10001 --mount "type=volume,source=$volume,target=/run/phara-messenger-scratch,volume-nocopy" --entrypoint /bin/sh postgres:17.12 -ec)
"${run[@]}" 'p=/run/phara-messenger-scratch; grep " $p " /proc/self/mountinfo | grep -q " - tmpfs tmpfs .*noswap"; grep " $p " /proc/self/mountinfo | grep -q "nosuid,nodev,noexec"; test "$(cat /sys/fs/cgroup/memory.max)" = 536870912; test "$(cat /sys/fs/cgroup/memory.swap.max)" = 0; test "$(stat -c "%a %u:%g" "$p")" = "700 10001:10001"; test ! -e "$p/probe"; printf synthetic > "$p/probe"'
# No plaintext survives the last unmount, even if the first process left it behind.
"${run[@]}" 'test ! -e /run/phara-messenger-scratch/probe'
echo 'All six recovery service mounts validated; tmpfs is non-swappable and ephemeral.'
