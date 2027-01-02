#!/usr/bin/env bash
# Exact disposable hosted owner+writer+browser fixture only. Never live.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${PHARA_PLATFORM_COMPOSE_FIXTURE:-}" == 1 && "${PHARA_QUIET_MEASUREMENT_FIXTURE:-}" == 1 && "${PHARA_QUIET_MENTION_PAIR_FIXTURE:-}" == 1 && "${PHARA_QUIET_MENTION_TRANSPORT_FIXTURE:-}" == 1 && "${PHARA_QUIET_MENTION_BROWSER_FIXTURE:-}" == 1 && "${PHARA_QUIET_VIRGIN_PAIR_FIXTURE:-}" == 1 ]]
script=$(mktemp)
trap 'rm -f -- "$script"' EXIT
python3 - "$script" <<'PY'
import sys,os
ordinary=os.environ.get("PHARA_QUIET_MENTION_ORDINARY_STARTUP_FIXTURE")=="1"
name="TestProspectiveMentionActualOrdinaryStartupBrowserPair" if ordinary else "TestProspectiveMentionActualBrowserPair"
if ordinary: assert os.environ.get("PHARA_QUIET_FENCE_RUNTIME_FIXTURE")=="1"
from pathlib import Path
original=Path('deploy/load/quiet-prospective-measurement.sh').read_text()
# Reuse the guarded fresh Compose setup/cleanup only, not historical draft DDL.
split='# No services beyond migrations are started.'
assert original.count(split)==1
source=original.split(split)[0]
old='-e PHARA_WORKSPACE_M072_APPROVAL=31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02 migrate'
assert source.count(old)==1
source=source.replace(old,old[:-len(' migrate')]+' -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df migrate')
old='-e PHARA_MESSENGER_M011_APPROVAL=7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882 messenger-migrate'
assert source.count(old)==1
source=source.replace(old,old[:-len(' messenger-migrate')]+' -e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd messenger-migrate')
source+=r'''
# Exact registered 75/13 only, no extra table or manually fabricated ledger.
workspace_owner_fixture_db
dbid=$("${overlay[@]}" ps -q messenger-postgres)
[[ "$dbid" =~ ^[a-f0-9]{64}$ ]]
[[ $(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}:{{index .Config.Labels "com.docker.compose.service"}}:{{len .HostConfig.PortBindings}}' "$dbid") == "$project:messenger-postgres:0" ]]
owner(){ "${overlay[@]}" exec -T postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara -d phara "$@"; }
writer(){ "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_DB_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger -d messenger "$@"; }
[[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 75 ]]
[[ $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 13 ]]
[[ $(owner -c "SELECT count(*) FROM phara_accounts") == 0 ]]
[[ $(writer -c "SELECT count(*) FROM messenger_channels") == 0 ]]
owner -c "COMMENT ON DATABASE phara IS 'phara-signed-fence-synthetic-fixture'"
"${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_BOOTSTRAP_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger_bootstrap -d messenger -c "COMMENT ON DATABASE messenger IS 'phara-signed-fence-synthetic-fixture'"
for network in phara_default phara_messenger-data; do
  [[ $(docker network inspect -f '{{index .Labels "com.docker.compose.project"}}' "$network") == phara ]]
done
pair=$(docker create --label phara.quiet.fixture=pair --network phara_default --add-host app:127.0.0.1 --entrypoint /usr/local/bin/quiet-pair-fixture.test -e GITHUB_ACTIONS=true -e RUNNER_ENVIRONMENT=github-hosted -e PHARA_QUIET_VIRGIN_PAIR_FIXTURE=1 -e PHARA_QUIET_MENTION_PAIR_FIXTURE=1 -e PHARA_QUIET_MENTION_TRANSPORT_FIXTURE=1 -e PHARA_QUIET_MENTION_BROWSER_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE="$PHARA_PLATFORM_SCOPE" -e PHARA_PAIR_OWNER_PASSWORD="$POSTGRES_PASSWORD" -e PHARA_PAIR_WRITER_PASSWORD="$PHARA_MESSENGER_DB_PASSWORD" "$fixture_image_id" -test.run '^TestProspectiveMentionActualPairedAuthority$' -test.v -test.timeout=90s)
[[ "$pair" =~ ^[a-f0-9]{64}$ ]]
[[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == pair ]]
docker network connect phara_messenger-data "$pair"
[[ $(docker inspect -f '{{.Image}}:{{len .HostConfig.PortBindings}}' "$pair") == "$fixture_image_id:0" ]]
docker start "$pair" >/dev/null
pair_ip=$(docker inspect -f '{{with index .NetworkSettings.Networks "phara_default"}}{{.IPAddress}}{{end}}' "$pair")
[[ "$pair_ip" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
export PHARA_MENTION_PAIR_IP="$pair_ip"
echo 'MENTION_BROWSER_STAGE exact marked isolated pair validated'
if timeout --signal=TERM --kill-after=5s 65s node deploy/load/mention-browser-pair-review.mjs; then code=0; else code=$?; fi
if [[ "$code" == 0 ]]; then
  if state=$(timeout --signal=TERM --kill-after=5s 15s docker wait "$pair"); then
    [[ "$state" == 0 ]] || code=1
  else code=1; fi
fi
docker logs "$pair" >"$work/mention-browser-result.log" 2>&1 || code=1
cat "$work/mention-browser-result.log"
if ! grep -F -- '--- PASS: TestProspectiveMentionActualBrowserPair (' "$work/mention-browser-result.log"; then code=1; fi
if grep -F -- '--- SKIP: TestProspectiveMentionActualBrowserPair (' "$work/mention-browser-result.log"; then code=1; fi
rm -f -- "$work/mention-browser-result.log"
docker rm -f "$pair" >/dev/null
unset PHARA_MENTION_PAIR_IP
[[ "$code" == 0 ]]
'''
# YAML removes ten spaces, then this generated shell heredoc remains exact.
if ordinary:
    assert source.count("-e PHARA_QUIET_MENTION_BROWSER_FIXTURE=1")==1
    source=source.replace("-e PHARA_QUIET_MENTION_BROWSER_FIXTURE=1", "-e PHARA_QUIET_MENTION_BROWSER_FIXTURE=1 -e PHARA_QUIET_MENTION_ORDINARY_STARTUP_FIXTURE=1 -e PHARA_QUIET_FENCE_RUNTIME_FIXTURE=1")
    source=source.replace("TestProspectiveMentionActualBrowserPair",name)
assert source.count("TestProspectiveMentionActualPairedAuthority")==1
source=source.replace("TestProspectiveMentionActualPairedAuthority",name)
assert source.count("-e PHARA_QUIET_MENTION_TRANSPORT_FIXTURE=1")==1 and source.count("-e PHARA_QUIET_MENTION_BROWSER_FIXTURE=1")==1
Path(sys.argv[1]).write_text(source)
PY
bash -n "$script"
bash "$script"
