#!/usr/bin/env bash
# Exact disposable hosted owner+writer+browser fixture only. Invoked by a
# separate CI workflow after building the exact predecessor/current binaries
# and installing pinned browser dependencies. Never use on a live runner.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true && "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${PHARA_PLATFORM_COMPOSE_FIXTURE:-}" == 1 && "${PHARA_QUIET_MEASUREMENT_FIXTURE:-}" == 1 && "${PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE:-}" == 1 ]]
script=$(mktemp)
trap 'rm -f -- "$script"' EXIT
python3 - "$script" <<'PY'
import sys
from pathlib import Path
source=Path('deploy/load/quiet-prospective-measurement.sh').read_text()
assert source.count('PHARA_QUIET_PAIR_FIXTURE')==2
assert source.count('TestProspectiveRingActualPairedRuntime')==1
source=source.replace('PHARA_QUIET_PAIR_FIXTURE','PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE').replace('TestProspectiveRingActualPairedRuntime','TestWorkspaceAlertActualAuthenticatedBrowserPairReview')
marker_owner=r'CREATE TABLE public.quiet_owner_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_owner_synthetic_fixture VALUES(true);'
marker_writer=r'CREATE TABLE public.quiet_writer_synthetic_fixture (singleton boolean PRIMARY KEY CHECK(singleton));\nINSERT INTO public.quiet_writer_synthetic_fixture VALUES(true);'
a=source.splitlines()
old_owner=[i for i,line in enumerate(a) if marker_owner in line and 'VALUES(73)' in line and line.endswith('| owner')]
old_writer=[i for i,line in enumerate(a) if marker_writer in line and 'VALUES(12)' in line and line.endswith('| writer')]
assert len(old_owner)==len(old_writer)==1 and old_writer[0]==old_owner[0]+1
a[old_owner[0]:old_writer[0]+1]=[
  '  "${base[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-next -e PHARA_WORKSPACE_M073_APPROVAL=be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78 migrate migrate',
  '  "${overlay[@]}" run --rm --no-deps --entrypoint /usr/local/bin/phara-messenger-next -e PHARA_MESSENGER_M012_APPROVAL=3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85 -e PHARA_MESSENGER_M013_APPROVAL=247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd messenger-migrate migrate',
  '  [[ $(owner -c "SELECT max(version) FROM phara_schema_migrations") == 73 ]]',
  '  [[ $(writer -c "SELECT max(version) FROM messenger_schema_migrations") == 13 ]]',
  '  owner -c "COMMENT ON DATABASE phara IS \'phara-signed-fence-synthetic-fixture\'"',
  '  "${overlay[@]}" exec -T -e PGPASSWORD="$PHARA_MESSENGER_BOOTSTRAP_PASSWORD" messenger-postgres psql -XAtq -v ON_ERROR_STOP=1 -U phara_messenger_bootstrap -d messenger -c "COMMENT ON DATABASE messenger IS \'phara-signed-fence-synthetic-fixture\'"'
]
source='\n'.join(a)+'\n'
assert source.count('-e PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE=')==1
source=source.replace('-e PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE=', '-e PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE=1 -e PHARA_QUIET_VIRGIN_PAIR_FIXTURE=1 -e PHARA_QUIET_WRITER_SCOPE=')
old='  if docker start -a "$pair"; then code=0; else code=$?; fi\n  docker rm "$pair" >/dev/null\n  [[ "$code" == 0 ]]'
assert source.count(old)==1
source=source.replace(old,r'''  [[ $(docker inspect -f '{{.Image}}:{{len .HostConfig.PortBindings}}' "$pair") == "$fixture_image_id:0" ]]
  [[ $(docker inspect -f '{{index .Config.Labels "phara.quiet.fixture"}}' "$pair") == pair ]]
  docker start "$pair" >/dev/null
  pair_ip=$(docker inspect -f '{{with index .NetworkSettings.Networks "phara_default"}}{{.IPAddress}}{{end}}' "$pair")
  [[ "$pair_ip" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]
  export PHARA_WORKSPACE_ALERT_PAIR_IP="$pair_ip"
  if node deploy/load/workspace-alert-browser-pair-review.mjs; then code=0; else code=$?; fi
  if [[ "$code" == 0 ]]; then
    if state=$(timeout --signal=TERM --kill-after=5s 15s docker wait "$pair"); then
      [[ "$state" == 0 ]] || code=1
    else code=1; fi
  fi
  docker logs "$pair" >"$work/workspace-alert-browser-result.log" 2>&1 || code=1
  cat "$work/workspace-alert-browser-result.log"
  if ! grep -F -- '--- PASS: TestWorkspaceAlertActualAuthenticatedBrowserPairReview (' "$work/workspace-alert-browser-result.log"; then code=1; fi
  if grep -F -- '--- SKIP: TestWorkspaceAlertActualAuthenticatedBrowserPairReview (' "$work/workspace-alert-browser-result.log"; then code=1; fi
  rm -f -- "$work/workspace-alert-browser-result.log"
  docker rm -f "$pair" >/dev/null
  unset PHARA_WORKSPACE_ALERT_PAIR_IP
  [[ "$code" == 0 ]]''')
Path(sys.argv[1]).write_text(source)
PY
bash "$script"
