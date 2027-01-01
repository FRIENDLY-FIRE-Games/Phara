#!/usr/bin/env bash
# Exact official API36 fixture, no real device or TLS trust change.
set -euo pipefail
[[ "$RUNNER_ENVIRONMENT" == github-hosted && "$GITHUB_ACTIONS" == true && "$PHARA_MODE0_ANDROID_FIXTURE" == 1 && "$PHARA_BUNDLED_UI" == 0 ]]
apk=$1
export PHARA_REHEARSAL_ACCEPTANCE=true
export APK_SHA=$(sha256sum "$apk" | cut -d' ' -f1)
script=$(mktemp)
trap 'rm -f -- "$script"' EXIT
python3 - "$script" <<'PY'
from pathlib import Path
import sys
original=Path('clients/android/rehearsal-emulator.sh').read_text()
cut='# The test CA enters only this ephemeral userdebug emulator.'
assert original.count(cut)==1
source=original.split(cut)[0]
assert source.count("system-images;android-33;google_apis;x86_64")==1
source=source.replace("system-images;android-33;google_apis;x86_64","system-images;android-36;google_apis;x86_64")
assert source.count("\" = 33")==1
source=source.replace("\" = 33","\" = 36")
needle='  local status=$?'
assert source.count(needle)==1
source=source.replace(needle,needle+r'''
  if [[ "$status" != 0 ]];then
    echo 'MODE0_PROVIDER_BOOT_DIAGNOSTICS (bounded, synthetic runner only)' >&2
    adb devices -l >&2 || true
    if [[ -f "$work/emulator.log" ]];then tail -n 100 "$work/emulator.log" >&2;fi
  fi''')
start=source.index('boot(){')
end=source.index('check_emulator(){',start)
source=source[:start]+r'''boot(){
  # Require the exact launched emulator still alive during transport and boot.
  # A dead emulator or a different device is not an acceptance result.
  for ((i=0;i<120;i++)); do
    if ! kill -0 "$pid" 2>/dev/null;then echo 'Official emulator exited before ADB transport.' >&2;return 1;fi
    if [[ "$(adb devices | awk -v s="$serial" '$1==s {print $2}')" == device ]];then break;fi
    if ((i%15==0));then echo "MODE0_PROVIDER_STAGE waiting for $serial ($i)";adb devices -l;fi
    sleep 2
  done
  [[ "$(adb devices | awk -v s="$serial" '$1==s {print $2}')" == device ]] || { echo 'Official emulator ADB transport timed out.' >&2;return 1; }
  for ((i=0;i<120;i++));do
    kill -0 "$pid" 2>/dev/null || { echo 'Official emulator exited during boot.' >&2;return 1; }
    if [[ $(adb -s "$serial" shell getprop sys.boot_completed | tr -d '\\r') == 1 ]];then return;fi
    sleep 2
  done
  echo 'Official emulator boot timed out.' >&2;return 1
}
'''.replace(r'\\r',r'\r')+source[end:]
source+=r'''
# Exact signed release-mode APK (unchanged) installed only on synthetic emulator.
if adb -s "$serial" shell pm path games.friendlyfire.phara | grep -q '^package:';then echo 'Unexpected installed Phara.' >&2;exit 1;fi
adb -s "$serial" shell input keyevent 82
adb -s "$serial" install "$apk"
installed=$(adb -s "$serial" shell pm path games.friendlyfire.phara | tr -d '\r')
[[ "$installed" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
adb -s "$serial" pull "${installed#package:}" "$work/installed.apk"
echo "$APK_SHA  $work/installed.apk" | sha256sum --check
echo 'MODE0_PROVIDER_STAGE exact installed APK bytes and API36 emulator verified'
python3 deploy/load/native-mode0-android-provider-review.py
'''
Path(sys.argv[1]).write_text(source)
PY
bash -n "$script"
bash "$script" "$apk"
