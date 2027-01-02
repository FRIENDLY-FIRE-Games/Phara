#!/usr/bin/env bash
# Exact official API36 fixture, no real device or TLS trust change.
set -euo pipefail
[[ "$RUNNER_ENVIRONMENT" == github-hosted && "$GITHUB_ACTIONS" == true && "$PHARA_MODE1_ANDROID_FIXTURE" == 1 && "$PHARA_BUNDLED_UI" == 1 ]]
apk=$1
export TEST_APK=$2
export TEST_APK_SHA=$(sha256sum "$TEST_APK" | cut -d' ' -f1)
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
assert source.count(' -writable-system')==1
source=source.replace(' -writable-system','')
assert source.count("system-images;android-33;google_apis;x86_64")==1
source=source.replace("system-images;android-33;google_apis;x86_64","system-images;android-36;google_apis;x86_64")
assert source.count("\" = 33")==1
source=source.replace("\" = 33","\" = 36")
needle='  local status=$?'
assert source.count(needle)==1
source=source.replace(needle,needle+r'''
  if [[ "$status" != 0 ]];then
    echo 'MODE1_PROVIDER_BOOT_DIAGNOSTICS (bounded, synthetic runner only)' >&2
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
    if ((i%15==0));then echo "MODE1_PROVIDER_STAGE waiting for $serial ($i)";adb devices -l;fi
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
# No adb root, writable system, remount, certificate or trust store changes.
test "$(adb -s "$serial" shell id -u | tr -d '\r')" = 2000
for package in games.friendlyfire.phara games.friendlyfire.phara.test;do
  if adb -s "$serial" shell pm path "$package" | grep -q '^package:';then exit 1;fi
done
adb -s "$serial" install "$apk"
adb -s "$serial" install -t "$TEST_APK"
for package in games.friendlyfire.phara games.friendlyfire.phara.test;do
  installed=$(adb -s "$serial" shell pm path "$package" | tr -d '\r')
  [[ "$installed" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
  adb -s "$serial" pull "${installed#package:}" "$work/installed.apk"
  if [[ "$package" == games.friendlyfire.phara ]];then sha=$APK_SHA;else sha=$TEST_APK_SHA;fi
  echo "$sha  $work/installed.apk" | sha256sum --check
done
adb -s "$serial" shell dumpsys webviewupdate | grep -F 'Current WebView package'
adb -s "$serial" logcat -c
for phase in prepare restart;do
  timeout 90 adb -s "$serial" shell am instrument -w -r -e phase "$phase" games.friendlyfire.phara.test/games.friendlyfire.phara.TaskPageProviderStoreProbe | tee "$work/$phase.log"
  grep -F "PASS actual Android cache fixture phase=$phase bundled-assets local-only" "$work/$phase.log"
  grep -Fx 'INSTRUMENTATION_CODE: -1' "$work/$phase.log"
  adb -s "$serial" shell am force-stop games.friendlyfire.phara
done
adb -s "$serial" logcat -d -s PharaCacheFixture:I | tee "$work/cache.log"
grep -F 'PASS actual host-only Strict Secure HttpOnly provider cookie proof and cross-profile/lax/non-HttpOnly/domain/wrong-port route denial (no cookie values)' "$work/cache.log"
grep -F 'PASS actual AndroidKeyStore nonexportable AES-GCM, distinct nonce, opaque private noBackup record and profile/port/account/space scope' "$work/cache.log"
grep -F 'PASS actual process restart encrypted records, tamper and cross-profile ciphertext denied, stale write and exact namespace key/file removal' "$work/cache.log"
grep -F 'PASS Messenger durable broker synthetic prepare with real AndroidKeyStore and no persisted receipt token' "$work/cache.log"
grep -F 'PASS Messenger durable broker synthetic restart with real AndroidKeyStore and no persisted receipt token' "$work/cache.log"
grep -F 'PASS Messenger joined-list synthetic prepare with real AndroidKeyStore conditional 200/304 and denial' "$work/cache.log"
grep -F 'PASS Messenger joined-list synthetic restart with real AndroidKeyStore conditional 200/304 and denial' "$work/cache.log"
grep -F 'PASS actual library AndroidKeyStore six fixed DTOs/namespace, saved manual draft checks, profile isolation, opaque encryption and fresh nonce' "$work/cache.log"
grep -F 'PASS actual library process-restart DTOs, tamper/cross-profile denial, exact namespace key/file removal and purge' "$work/cache.log"
grep -F 'PASS actual bounded Board complete DTO encrypted record, no partial scene' "$work/cache.log"
grep -F 'PASS actual bounded Board process-restart DTO and exact namespace purge' "$work/cache.log"
grep -F 'PASS Workspace personal navigation/inbox/unread synthetic prepare with real AndroidKeyStore conditional exact ETag and role/denial' "$work/cache.log"
grep -F 'PASS Workspace personal navigation/inbox/unread synthetic restart with real AndroidKeyStore conditional exact ETag and role/denial' "$work/cache.log"
grep -F 'PASS actual task detail DTO/role and nonexportable encrypted selected record plus raw changed-row delta reconstruction' "$work/cache.log"
grep -F 'PASS actual task detail process restart, profile isolation, and exact task record removal' "$work/cache.log"
grep -F 'PASS Messenger older bounded body-only 200/304 prepare with real AndroidKeyStore, fresh cursor/receipts and no persisted capability' "$work/cache.log"
grep -F 'PASS Messenger older bounded body-only 200/304 restart with real AndroidKeyStore, fresh cursor/receipts and no persisted capability' "$work/cache.log"
grep -F 'PASS Messenger discussion synthetic prepare with actual raw profile cookie proof, AndroidKeyStore conditional 200/304 and scoped ciphertext/denial' "$work/cache.log"
grep -F 'PASS Messenger discussion synthetic restart with actual raw profile cookie proof, AndroidKeyStore conditional 200/304 and scoped ciphertext/denial' "$work/cache.log"
echo 'ANDROID_CACHE_LOCAL_ONLY no remote authentication, no TLS trust change, no live 304, no microphone, no selected renderer/backend proof'
'''
Path(sys.argv[1]).write_text(source)
PY
bash -n "$script"
bash "$script" "$apk"
