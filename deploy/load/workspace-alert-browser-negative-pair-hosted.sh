#!/usr/bin/env bash
# Exact disposable hosted owner+writer+browser fixture only. Invoked by a
# separate CI workflow after building the exact predecessor/current binaries
# and installing pinned browser dependencies. Never use on a live runner.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${PHARA_PLATFORM_COMPOSE_FIXTURE:-}" == 1 && "${PHARA_QUIET_MEASUREMENT_FIXTURE:-}" == 1 && "${PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE:-}" == 1 && "${PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE:-}" == 1 ]]
script=$(mktemp)
trap 'rm -f -- "$script"' EXIT
python3 - "$script" <<'PY'
import sys
from pathlib import Path
source=Path('deploy/load/quiet-prospective-measurement.sh').read_text()
assert source.count('PHARA_QUIET_PAIR_FIXTURE')==2, 'expected exact paired flag occurrences'
assert source.count('TestProspectiveRingActualPairedRuntime')==1, 'expected exact paired runtime test'
source=source.replace('PHARA_QUIET_PAIR_FIXTURE','PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE').replace('TestProspectiveRingActualPairedRuntime','TestWorkspaceAlertActualNegativeBrowserPairReview')
marker_owner=r'CREATE TABLE public.quiet_owner_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_owner_synthetic_fixture VALUES(true);'
marker_writer=r'CREATE TABLE public.quiet_writer_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_writer_synthetic_fixture VALUES(true);'
a=source.splitlines()
old_owner=[i for i,line in enumerate(a) if marker_owner in line and 'VALUES(73)' in line and line.endswith('| owner')]
old_writer=[i for i,line in enumerate(a) if marker_writer in line and 'VALUES(12)' in line and line.endswith('| writer')]
assert len(old_owner)==len(old_writer)==1 and old_writer[0]==old_owner[0]+1, 'expected one adjacent exact paired registry block'
a[old_owner[0]:old_writer[0]+1]=[
  '  "${base[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-next -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 -e PHARA_WORKSPACE_M074_APPROVAL=f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149 -e PHARA_WORKSPACE_M075_APPROVAL=608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df migrate migrate',
  '  "${overlay[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-messenger-next -e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd messenger-migrate migrate',
  '  [[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 75 ]]',
  '  [[ $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 13 ]]',
  '  owner -c "COMMENT ON DATABASE phara IS \'phara-signed-fence-synthetic-fixture\'"',
  '  "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_BOOTSTRAP_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger_bootstrap -d messenger -c "COMMENT ON DATABASE messenger IS \'phara-signed-fence-synthetic-fixture\'"'
]
source='\n'.join(a)+'\n'
assert source.count('-e PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE=')==1, 'expected exact paired container environment'
source=source.replace('-e PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE=', '-e PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE=1 -e PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE=1 -e PHARA_QUIET_VIRGIN_PAIR_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE=')
assert source.count("-test.run '^TestWorkspaceAlertActualNegativeBrowserPairReview$' -test.v -test.timeout=90s")==1, 'exact negative test timeout'
source=source.replace("-test.run '^TestWorkspaceAlertActualNegativeBrowserPairReview$' -test.v -test.timeout=90s","-test.run '^TestWorkspaceAlertActualNegativeBrowserPairReview$' -test.v -test.timeout=120s")
# Both historical paired and registry fixtures share the same 3-line
# start/remove/wait block. Address only the label-guarded paired block,
# preserving the independent registry label and its untouched execution.
old=r'''  [[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == pair ]]
  docker network connect phara_messenger-data "$pair"
  if docker start -a "$pair"; then code=0; else code=$?; fi
  docker rm "$pair" >/dev/null
  [[ "$code" == 0 ]]'''
registry=r'''  [[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == registry ]]
  docker network connect phara_messenger-data "$pair"
  if docker start -a "$pair"; then code=0; else code=$?; fi
  docker rm "$pair" >/dev/null
  [[ "$code" == 0 ]]'''
assert source.count(old)==1 and source.count(registry)==1, 'expected independent exact pair and registry execution blocks'
source=source.replace(old,r'''  [[ $(docker inspect -f '{{.Image}}:{{len .HostConfig.PortBindings}}' "$pair") == "$fixture_image_id:0" ]]
  [[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == pair ]]
  docker network connect phara_messenger-data "$pair"
  echo 'ALERT_BROWSER_STAGE exact private pair container validated; starting tagged test'
  docker start "$pair" >/dev/null
  pair_ip=$(docker inspect -f '{{with index .NetworkSettings.Networks "phara_default"}}{{.IPAddress}}{{end}}' "$pair")
  [[ "$pair_ip" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
  export PHARA_WORKSPACE_ALERT_PAIR_IP="$pair_ip"
  echo 'ALERT_BROWSER_STAGE starting actual loopback browser proxy fixture'
  if timeout --signal=TERM --kill-after=5s 85s node deploy/load/workspace-alert-browser-negative-pair-review.mjs; then code=0; else code=$?; fi
  echo "ALERT_BROWSER_STAGE browser process exit=$code"
  if [[ "$code" == 0 ]]; then
    if state=$(timeout --signal=TERM --kill-after=5s 15s docker wait "$pair"); then
      [[ "$state" == 0 ]] || code=1
    else code=1; fi
  fi
  docker logs "$pair" >"$work/workspace-alert-browser-result.log" 2>&1 || code=1
  cat "$work/workspace-alert-browser-result.log"
  if ! grep -F -- '--- PASS: TestWorkspaceAlertActualNegativeBrowserPairReview (' "$work/workspace-alert-browser-result.log"; then code=1; fi
  if grep -F -- '--- SKIP: TestWorkspaceAlertActualNegativeBrowserPairReview (' "$work/workspace-alert-browser-result.log"; then code=1; fi
  rm -f -- "$work/workspace-alert-browser-result.log"
  docker rm -f "$pair" >/dev/null
  unset PHARA_WORKSPACE_ALERT_PAIR_IP
  [[ "$code" == 0 ]]''')
assert source.count(registry)==1 and source.count('ALERT_BROWSER_STAGE exact private pair container validated')==1, 'registry must remain untouched, browser pair replaced once'
print('ALERT_BROWSER_STAGE exact fixture transform validated (pair only; registry unchanged)')
Path(sys.argv[1]).write_text(source)
PY
bash "$script"
