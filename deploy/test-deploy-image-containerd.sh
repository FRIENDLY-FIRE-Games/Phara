#!/usr/bin/env bash
# Hosted-only isolated daemon. No registry/container execution, no production or
# system daemon configuration changes. Existing Docker is only a scratch source.
set -euo pipefail
umask 077
[[ "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${CI:-}" == true ]]
[[ $(uname -s) == Linux && $(uname -m) == x86_64 ]]
test -d "$RUNNER_TEMP"
unset DOCKER_HOST DOCKER_CONTEXT
work=$(mktemp -d "$RUNNER_TEMP/phara-image-store.XXXXXXXX")
[[ "$work" == "$RUNNER_TEMP"/phara-image-store.* && ! -L "$work" ]]
cleanup(){
  local status=$? pid binary cleanup_ok=true
  for binary in dockerd containerd; do
    if [[ -f "$work/$binary.pid" && ! -L "$work/$binary.pid" ]]; then
      pid=$(sudo -n cat "$work/$binary.pid") || { cleanup_ok=false; continue; }
      if [[ "$pid" =~ ^[1-9][0-9]+$ ]] && sudo -n test -e "/proc/$pid/cmdline"; then
        if sudo -n cat "/proc/$pid/cmdline" | tr '\0' '\n' | grep -Fx "$work/$binary.json" >/dev/null ||
           sudo -n cat "/proc/$pid/cmdline" | tr '\0' '\n' | grep -Fx "$work/$binary.toml" >/dev/null; then
          sudo -n kill -TERM "$pid" || cleanup_ok=false
          for _ in {1..20}; do sudo -n test -e "/proc/$pid/cmdline" || break; sleep 1; done
          if sudo -n test -e "/proc/$pid/cmdline"; then cleanup_ok=false; fi
        else
          echo 'Refuse cleanup of an unowned daemon process.' >&2; cleanup_ok=false
        fi
      fi
    fi
  done
  if [[ "$status" != 0 ]]; then
    for binary in dockerd containerd; do [[ -f "$work/$binary.log" ]] && tail -n 25 "$work/$binary.log" >&2 || true; done
  fi
  if [[ "$work" == "$RUNNER_TEMP"/phara-image-store.* && -d "$work" && ! -L "$work" && "$cleanup_ok" == true ]]; then
    sudo -n rm -rf -- "$work" || status=1
  elif [[ "$cleanup_ok" != true ]]; then status=1; fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
printf 'version = 2\n' > "$work/containerd.toml"
printf '{"features":{"containerd-snapshotter":true}}\n' > "$work/dockerd.json"
sudo -n bash -c 'echo $$ > "$1"; shift; exec "$@"' -- "$work/containerd.pid" "$(command -v containerd)" \
  --config "$work/containerd.toml" --root "$work/containerd-root" --state "$work/containerd-state" \
  --address "$work/containerd.sock" > "$work/containerd.log" 2>&1 &
for _ in {1..30}; do test -S "$work/containerd.sock" && break; sleep 1; done
test -S "$work/containerd.sock"
sudo -n bash -c 'echo $$ > "$1"; shift; exec "$@"' -- "$work/dockerd.pid" "$(command -v dockerd)" \
  --config-file "$work/dockerd.json" --host "unix://$work/docker.sock" --group "$(id -gn)" \
  --data-root "$work/docker-data" --exec-root "$work/docker-exec" --pidfile "$work/docker-engine.pid" \
  --containerd "$work/containerd.sock" --containerd-namespace phara-fixture --containerd-plugins-namespace phara-fixture-plugins \
  --bridge none --iptables=false --ip6tables=false --ip-forward=false --ip-masq=false > "$work/dockerd.log" 2>&1 &
for _ in {1..30}; do docker --host "unix://$work/docker.sock" info >/dev/null 2>&1 && break; sleep 1; done
docker --host "unix://$work/docker.sock" info --format '{{json .DriverStatus}}' | grep -F 'io.containerd.snapshotter.v1'
PHARA_TEST_CONTAINERD_HOST="unix://$work/docker.sock" python3 -B deploy/test-deploy-image-identities-docker.py
