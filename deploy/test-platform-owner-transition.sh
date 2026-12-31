#!/usr/bin/env bash
# Disposable command-level transition contract, no real Docker or service calls.
set -euo pipefail
umask 077
repo=$(cd -- "$(dirname -- "$0")/.." && pwd -P)
tmpbase=$(cd -- "${TMPDIR:-/tmp}" && pwd -P)
work=$(mktemp -d "$tmpbase/phara-platform-owner-transition.XXXXXXXX")
cleanup(){ [[ "$work" == "$tmpbase"/phara-platform-owner-transition.* && -d "$work" && ! -L "$work" ]] && rm -rf -- "$work"; }
trap cleanup EXIT
mkdir -p "$work/active/deploy" "$work/stage/deploy"
old=08f46346282dd5775abf5ee5c53fbf76932396dd754988551f9e882afdda5850
# Historical owner separation admits only this exact already reviewed pair.
# Current normal Compose can evolve independently and must not broaden that guard.
target=d6e89616dfa0a636ecb3f3c98abec1e58069f61de06c8124655a877c36468b12
for file in compose.yaml deploy/Caddyfile.messenger deploy/provision-messenger.sh; do
  cp "$repo/$file" "$work/active/$file";cp "$repo/$file" "$work/stage/$file"
done
for file in compose.messenger.yaml deploy/provision-platform.sh; do
  git -C "$repo" show "$old:$file" > "$work/active/$file"
  git -C "$repo" show "$target:$file" > "$work/stage/$file"
done
git -C "$repo" show "$target:deploy/verify-platform.sh" > "$work/stage/deploy/verify-platform.sh"
# Source the actual gate, mock only its external Compose and lock operations.
source "$repo/deploy/messenger-vps.sh"
flock(){ [[ $# == 2 && $1 == -n && $2 == 9 ]]; }
fake_compose(){
  [[ $1 == --file && $2 == "$work/stage/compose.yaml" && $3 == --file && $4 == "$work/stage/compose.messenger.yaml" ]]
  shift 4
  case "$*" in
    'config --quiet') printf 'config\n' >> "$work/log";;
    'run --rm --no-deps --pull never -T platform-init') printf 'runtime-verify\n' >> "$work/log"; [[ ${MOCK_VERIFY_FAIL:-0} == 0 ]];;
    *) return 1;;
  esac
}
messenger_compose=(fake_compose)
cd "$work/active"
: > "$work/log"
if (MOCK_VERIFY_FAIL=1 messenger_check_files "$work/stage"); then exit 1;fi
[[ ! -e deploy/verify-platform.sh && $(<"$work/log") == $'config\nruntime-verify' ]]
git -C "$repo" show "$old:compose.messenger.yaml" | cmp -s - compose.messenger.yaml
git -C "$repo" show "$old:deploy/provision-platform.sh" | cmp -s - deploy/provision-platform.sh
: > "$work/log"
printf '\n# changed\n' >> "$work/stage/deploy/verify-platform.sh"
if (messenger_check_files "$work/stage"); then exit 1;fi
[[ ! -s "$work/log" && ! -e deploy/verify-platform.sh ]]
git -C "$repo" show "$target:deploy/verify-platform.sh" > "$work/stage/deploy/verify-platform.sh"
# The current later default-off configuration is NOT the old owner's reviewed
# provisioning pair. It must refuse before runtime verification on legacy active.
cp "$repo/compose.messenger.yaml" "$work/stage/compose.messenger.yaml"
if ! cmp -s "$repo/compose.messenger.yaml" <(git -C "$repo" show "$target:compose.messenger.yaml"); then
  if (messenger_check_files "$work/stage"); then exit 1;fi
  [[ ! -s "$work/log" && ! -e deploy/verify-platform.sh ]]
fi
git -C "$repo" show "$target:compose.messenger.yaml" > "$work/stage/compose.messenger.yaml"
# Active Compose mismatch cannot use the exact legacy transition.
printf '\n# changed\n' >> compose.messenger.yaml
if (messenger_check_files "$work/stage"); then exit 1;fi
[[ ! -s "$work/log" && ! -e deploy/verify-platform.sh ]]
git -C "$repo" show "$old:compose.messenger.yaml" > compose.messenger.yaml
messenger_check_files "$work/stage"
[[ $(<"$work/log") == $'config\nruntime-verify' ]]
cmp -s deploy/verify-platform.sh "$work/stage/deploy/verify-platform.sh"
git -C "$repo" show "$old:compose.messenger.yaml" | cmp -s - compose.messenger.yaml
git -C "$repo" show "$old:deploy/provision-platform.sh" | cmp -s - deploy/provision-platform.sh
# Simulate the ordinary later successful release file commit; repeated exact
# deployment has no special transition path and refuses future verifier drift.
cp "$work/stage/compose.messenger.yaml" compose.messenger.yaml
cp "$work/stage/deploy/provision-platform.sh" deploy/provision-platform.sh
: > "$work/log"
messenger_check_files "$work/stage"
[[ ! -s "$work/log" ]]
printf '\n# changed\n' >> deploy/verify-platform.sh
if (messenger_check_files "$work/stage"); then exit 1;fi
[[ ! -s "$work/log" ]]
echo 'PASS exact source-pair verifier-only transition, preflight refusal preserves active legacy files, drift refused'
