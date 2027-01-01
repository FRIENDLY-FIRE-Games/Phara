#!/usr/bin/env bash
# Disposable hosted Compose-render proof only. No start, pull, volume or DB.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${PHARA_PAIRED_BACKUP_RENDER_FIXTURE:-}" == 1 && -z "${DOCKER_HOST:-}" && -z "${DOCKER_CONTEXT:-}" ]]
repo=$(cd -- "$(dirname -- "$0")/../.." && pwd -P)
root=$(cd -- "$RUNNER_TEMP" && pwd -P)
work=$(mktemp -d "$root/phara-paired-backup-render.XXXXXXXX")
trap '[[ "$work" == "$root"/phara-paired-backup-render.* && -d "$work" && ! -L "$work" ]] && rm -rf -- "$work"' EXIT
cp "$repo/deploy/workspace-local-backup.compose.yaml" "$work/workspace.yaml"
cp "$repo/deploy/messenger-backup.compose.yaml" "$work/messenger.yaml"
cp "$repo/deploy/schema-guards/paired-73-13-workspace-backup-only.compose.yaml" "$work/workspace-only.yaml"
cp "$repo/deploy/schema-guards/paired-73-13-messenger-backup-only.compose.yaml" "$work/messenger-only.yaml"
printf 'networks:\n  messenger-data:\n    internal: true\n' > "$work/base.yaml"
for f in .workspace-backup.auth.env .messenger-backup.env .messenger-backup.auth.env; do printf 'FIXTURE=1\n' > "$work/$f";done
export POSTGRES_PASSWORD=fixture PHARA_WORKSPACE_RESTORE_PASSWORD=fixture PHARA_MESSENGER_DB_PASSWORD=fixture PHARA_PLATFORM_SCOPE=00000000-0000-4000-8000-000000000001
export PHARA_MESSENGER_CHANNEL_INFO_ENABLED=true
for side in workspace messenger; do
  export PHARA_PAIRED_BACKUP_STORE="$work/$side-point"
  mkdir -m 700 "$PHARA_PAIRED_BACKUP_STORE"
  args=(docker compose --project-name phara-paired-backup-render --project-directory "$work" --profile '*')
  if [[ "$side" == messenger ]]; then args+=(-f "$work/base.yaml");fi
  args+=(-f "$work/$side.yaml")
  "${args[@]}" config --format json > "$work/$side-before.json"
  "${args[@]}" -f "$work/$side-only.yaml" config --format json > "$work/$side-after.json"
done
python3 - "$work" <<'PY'
import json,pathlib,sys
r=pathlib.Path(sys.argv[1])
for kind,services,target in [('workspace',['workspace-backup','workspace-restore'],'/run/phara-workspace-backups'),('messenger',['messenger-local-backup','messenger-local-restore'],'/run/phara-messenger-backups')]:
    before=json.loads((r/(kind+'-before.json')).read_text());after=json.loads((r/(kind+'-after.json')).read_text());assert set(before['services'])==set(after['services'])
    for name in services:
        v=after['services'][name]['volumes'];mounts=[m for m in v if m['target']==target];assert len(mounts)==1,name
        mount=mounts[0];assert mount['source']==str(r/(kind+'-point')) and mount['type']=='bind' and mount['bind']['create_host_path'] is False,name
        assert mount.get('read_only',False)==name.endswith('restore'),name
        assert after['services'][name]['read_only'] is True and not after['services'][name].get('ports'),name
        # All other service configuration and scratch/encrypted bind semantics
        # must remain identical; only ciphertext bind source changed.
        expected=[m for m in before['services'][name]['volumes'] if m['target']==target];assert len(expected)==1,name
        mount['source']=expected[0]['source']
    assert before==after,kind
print('PASS exact dedicated ciphertext bind override; no other compose changes')
PY
