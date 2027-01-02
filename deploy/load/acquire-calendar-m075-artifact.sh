#!/usr/bin/env bash
# Disposable hosted fixture only: read the reviewed immutable successor pin,
# download the exact official successfully deployed artifact and tag its app.
set -euo pipefail
[[ "$GITHUB_ACTIONS" == true && "$RUNNER_ENVIRONMENT" == github-hosted && "$GITHUB_REPOSITORY" == FRIENDLY-FIRE-Games/Phara && "$GITHUB_REPOSITORY_ID" == 1480755663 ]]
root=$(cd "$(dirname "$0")/../.." && pwd -P)
cd "$root"
pin=$(node clients/release/native-calendar-m075-fixture-server.cjs)
field(){ jq -er --arg key "$1" '.[$key]' <<< "$pin"; }
server=$(field source);tree=$(field tree);run=$(field deployRun);attempt=$(field attempt);artifact=$(field artifactId);zipsha=$(field artifactSHA256);appsha=$(field appArchiveSHA256);backupsha=$(field backupArchiveSHA256);config=$(field appConfigID);manifest=$(field appManifestID)
[[ "$(git -C server-under-test rev-parse HEAD)" == "$server" && "$(git -C server-under-test rev-parse HEAD^{tree})" == "$tree" ]]
work=$(mktemp -d);trap 'rm -rf -- "$work"' EXIT
# A successful build alone is insufficient. Verify exact actual deploy and
# original attempt before reading bytes; no fixture variable supplies pins.
[[ $(jq -er '.schema.workspace' <<< "$pin") == 75 && $(jq -er '.schema.messenger' <<< "$pin") == 13 ]]
gh api "repos/$GITHUB_REPOSITORY/commits/$server" | jq -e --arg sha "$server" --arg tree "$tree" '.sha==$sha and .commit.tree.sha==$tree and .commit.verification.verified==true and .commit.verification.reason=="valid"' >/dev/null
gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run" > "$work/run.json"
gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run/attempts/$attempt/jobs?per_page=100" > "$work/jobs.json"
node - "$work/run.json" "$work/jobs.json" <<'JS'
const fs=require('node:fs'),{actualDeployment,exactJob}=require('./clients/release/deployment-gate.cjs'),{requireServer}=require('./clients/release/native-calendar-m075-fixture-server.cjs'),s=requireServer(),r=JSON.parse(fs.readFileSync(process.argv[2])),jobs=JSON.parse(fs.readFileSync(process.argv[3]));if(r.id!==s.deployRun||r.run_attempt!==s.attempt||r.event!=='workflow_dispatch'||!actualDeployment(r,jobs,s.source)||!exactJob(jobs,r,'build',['Build release (no deployment credentials)','Build-only exact official artifact receipt (no deployment credentials)'])||!exactJob(jobs,r,'deploy',['Verify exact post-maintenance 75/13 controller sources before SSH','Verify the exact deployment artifact on a fresh runner','Deploy over SSH','Check public HTTPS']))throw Error('exact successful original deployment required');
JS
gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$artifact" | jq -e --arg sha "$server" --arg digest "sha256:$zipsha" --arg name "phara-deploy-$attempt" --argjson run "$run" --argjson artifact "$artifact" '.id==$artifact and .name==$name and .workflow_run.id==$run and .workflow_run.head_sha==$sha and .workflow_run.head_branch=="main" and .workflow_run.repository_id==1480755663 and .workflow_run.head_repository_id==1480755663 and .digest==$digest and .expired==false' >/dev/null
gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$artifact/zip" > "$work/images.zip"
printf '%s  %s\n' "$zipsha" "$work/images.zip" | sha256sum -c -
python3 - "$work" "$appsha" "$backupsha" <<'PY'
import pathlib,sys,zipfile,hashlib
p=pathlib.Path(sys.argv[1]);hashes={'phara-image.tar.gz':sys.argv[2],'phara-backup-image.tar.gz':sys.argv[3]}
with zipfile.ZipFile(p/'images.zip') as z:
    assert sorted(z.namelist())==sorted(hashes)
    for name,want in hashes.items():
        h=hashlib.sha256();info=z.getinfo(name);assert not info.is_dir() and 0<info.file_size<1024*1024*1024
        with z.open(info) as r,(p/name).open('xb') as f:
            while data:=r.read(1024*1024):h.update(data);f.write(data)
        assert h.hexdigest()==want
PY
if docker image inspect "phara:$server" >/dev/null 2>&1 || docker image inspect phara:ci >/dev/null 2>&1;then exit 2;fi
docker image load -i "$work/phara-image.tar.gz"
[[ "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "phara:$server")" == "$server" ]]
image=$(docker image inspect --format '{{.Id}}' "phara:$server")
[[ "$image" == "$config" || "$image" == "$manifest" ]]
docker image tag "$image" phara:ci
docker image rm "phara:$server"
postgres=postgres:17.12@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57
docker pull "$postgres"; docker tag "$postgres" postgres:17.12
[[ "$(docker image inspect --format '{{.Id}}' "$postgres")" == "$(docker image inspect --format '{{.Id}}' postgres:17.12)" ]]
echo 'PASS exact official successor deployed artifact and image acquired for disposable fixture'
