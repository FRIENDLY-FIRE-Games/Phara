#!/usr/bin/env bash
# Exact official build-only artifacts, not arbitrary name/latest lookup.
# GH_TOKEN is needed only for this acquisition; never pass it to Docker.
set -euo pipefail
umask 077
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${GITHUB_REPOSITORY:-}" == FRIENDLY-FIRE-Games/Phara ]]
[[ -z "${DOCKER_HOST:-}" && -z "${DOCKER_CONTEXT:-}" && -z "${SSH_AUTH_SOCK:-}" ]]
[[ ! -e /opt/phara && "$(docker context show)" == default && "$(docker context inspect default --format '{{.Endpoints.docker.Host}}')" == unix:///var/run/docker.sock && -z "$(docker ps -q)" ]]
product=c5d693a358b6bb33d6e3a6de71f78bc106147a8c91c770c4a1755544d0770505
run=53156266749
repo=1480755663
image_art=18408327083
receipt_art=18407634123
image_zip_sha=e21dfa8c4ba1576a7e785ddf18a5abc75e3336319f351f28ee0def3661b2feb9
receipt_zip_sha=16a5507c9581b3f0e9719b5fc24965002649d97427a928cfc1860a656c30b0b4
app_sha=3e7066dbdb34eedf397ca04a247161efdd348c2a1fceca9d6032298e854291c0
backup_sha=fb3893802aa0b467ea2a90ebf78ec00681121d1c78313cac8f71ab6742c926ed
receipt_sha=c867bd2ccc6a39f4506d52e1105f16d68d6bffa9f73f37e6b3c606ea4693ddcd
gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run/attempts/1" | jq -e --arg sha "$product" --argjson run "$run" --argjson repo "$repo" '.id==$run and .run_attempt==1 and .path==".github/workflows/deploy-vps.yml" and .repository.id==$repo and .head_repository.id==$repo and .head_branch=="main" and .head_sha==$sha and .event=="push" and .conclusion=="success"' >/dev/null
gh api "repos/$GITHUB_REPOSITORY/actions/runs/$run/attempts/1/jobs?per_page=100" | jq -e --arg sha "$product" --argjson run "$run" '.total_count==(.jobs|length) and ([.jobs[]|select(.name=="build" and .id==164606450753 and .head_sha==$sha and .run_id==$run and .status=="completed" and .conclusion=="success")]|length)==1 and ([.jobs[]|select(.name=="deploy" and .conclusion=="skipped")]|length)==1 and ([.jobs[]|select(.name=="cleanup-deployment-artifact" and .conclusion=="skipped")]|length)==1' >/dev/null
stage="$RUNNER_TEMP/official-final-74"
[[ ! -e "$stage" ]];mkdir -m 700 "$stage"
download(){
  local id=$1 name=$2 digest=$3 size=$4 out=$5
  gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$id" | jq -e --arg name "$name" --arg digest "sha256:$digest" --arg sha "$product" --argjson id "$id" --argjson run "$run" --argjson repo "$repo" --argjson size "$size" '.id==$id and .name==$name and .digest==$digest and .expired==false and .size_in_bytes==$size and .workflow_run.id==$run and .workflow_run.repository_id==$repo and .workflow_run.head_repository_id==$repo and .workflow_run.head_branch=="main" and .workflow_run.head_sha==$sha' >/dev/null
  gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$id/zip" > "$out"
  printf '%s\n' "$digest  $out" | sha256sum --strict -c
}
download "$image_art" phara-deploy-1 "$image_zip_sha" 242780931 "$stage/images.zip"
download "$receipt_art" phara-maintenance-receipt-1 "$receipt_zip_sha" 3299 "$stage/receipt.zip"
python3 -IB - "$stage" <<'PY'
import os,pathlib,shutil,stat,sys,zipfile
stage=pathlib.Path(sys.argv[1])
for archive,expected in (('images.zip',{'phara-image.tar.gz','phara-backup-image.tar.gz'}),('receipt.zip',{'phara-deploy-identities.json'})):
    with zipfile.ZipFile(stage/archive) as z:
        entries=z.infolist()
        maximum=1048576 if archive=='receipt.zip' else 1073741824
        if len(entries)!=len(expected) or {e.filename for e in entries}!=expected or any(e.is_dir() or stat.S_ISLNK(e.external_attr>>16) or not 0<e.file_size<=maximum for e in entries) or sum(e.file_size for e in entries)>maximum:
            raise SystemExit('unexpected exact artifact contents')
        for e in entries:
            with z.open(e) as src,(stage/e.filename).open('xb') as dst:
                shutil.copyfileobj(src,dst)
PY
printf '%s\n' "$app_sha  $stage/phara-image.tar.gz" "$backup_sha  $stage/phara-backup-image.tar.gz" "$receipt_sha  $stage/phara-deploy-identities.json" | sha256sum --strict -c
# Re-derive receipt in new private directory using exact official verifier.
# No image extraction beyond bounded zip members, no command from artifact.
mv -- "$stage/phara-deploy-identities.json" "$stage/official-receipt.json"
git show "$product:deploy/verify-deploy-images.py" > "$stage/verify-deploy-images.py"
test "$(git hash-object "$stage/verify-deploy-images.py")" = "$(git rev-parse "$product:deploy/verify-deploy-images.py")"
python3 -IB "$stage/verify-deploy-images.py" derive "$stage" "$product" "$app_sha" "$backup_sha" "$run" 1 "$image_art" "$image_zip_sha"
cmp -- "$stage/official-receipt.json" "$stage/phara-deploy-identities.json"
printf '%s\n' "$receipt_sha  $stage/phara-deploy-identities.json" | sha256sum --strict -c
echo 'PASS exact official build-only artifact ZIPs and independently derived receipt; no production action'
