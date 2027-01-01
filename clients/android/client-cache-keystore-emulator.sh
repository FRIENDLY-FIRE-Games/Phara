#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
# Disposable hosted fixture only. Never target a personal runner or device.
test "${GITHUB_ACTIONS:-}" = true
test "${RUNNER_ENVIRONMENT:-}" = github-hosted
test "${CI:-}" = true
test "${PHARA_CACHE_FIXTURE_ACCEPTANCE:-}" = true
api=${PHARA_CACHE_FIXTURE_API:?Explicit acceptance API required}
case "$api" in 28|33) ;; *) echo 'Only the reviewed API28/API33 Google APIs images are allowed.' >&2; exit 1;; esac
test "$(uname -s)" = Linux
test "$(uname -m)" = x86_64
grep -qx 'ID=ubuntu' /etc/os-release
apk=${1:?Missing synthetic app APK}
test_apk=${2:?Missing synthetic instrumentation APK}
cold_apk=${3:?Missing isolated cold packaged APK}
cold_id=games.friendlyfire.phara.coldpackagedfixture
cold_runner=games.friendlyfire.phara.ColdPackagedFixtureRunner
app_id=games.friendlyfire.phara.cachefixture
test_id=$app_id.test
runner=games.friendlyfire.phara.AndroidCacheFixtureRunner
serial=emulator-5554
export JAVA_HOME="${JAVA_HOME_17_X64:?Missing hosted Java 17}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH"
phase=apk-signature-app
trap 'rc=$?; echo "Android cache fixture failed phase=$phase status=$rc" >&2; exit "$rc"' ERR
apksigner="$ANDROID_HOME/build-tools/36.0.0/apksigner"
apkanalyzer="$ANDROID_HOME/cmdline-tools/latest/bin/apkanalyzer"
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
echo "Android cache API $api: exact app signature"
test -f "$apk"; test ! -L "$apk"; "$apksigner" verify --verbose "$apk"
phase=apk-signature-test
echo "Android cache API $api: exact test signature"
test -f "$test_apk"; test ! -L "$test_apk"; "$apksigner" verify --verbose "$test_apk"
phase=manifest-xml
echo "Android cache API $api: signed APK manifest identity and instrumentation"
# Official SDK XML manifest, not optional aapt badging lines or attribute order.
python3 -B "$script_dir/client_cache_manifest.py" "$apkanalyzer" "$apk" "$test_apk"
phase=cold-package-signature
test -f "$cold_apk"; test ! -L "$cold_apk"
"$apksigner" verify --verbose "$cold_apk"
python3 -B "$script_dir/cold-packaged/check-apk.py" "$apkanalyzer" "$cold_apk" fixture
cold_sha=$(sha256sum "$cold_apk" | cut -d' ' -f1)
phase=kvm-guard
echo "Android cache API $api: isolated KVM guard"
# Exact KVM character device only; never chmod or open access for others.
if [[ ! -c /dev/kvm || -L /dev/kvm || "$(stat -c '%t:%T' /dev/kvm)" != a:e8 ]]; then
  echo 'Hosted runner has no exact KVM device; Android Keystore acceptance blocked.' >&2; exit 1
fi
uid=$(id -u)
[[ "$uid" =~ ^[1-9][0-9]*$ ]]
temp=$(realpath -- "${RUNNER_TEMP:?Missing hosted temp}")
work=$(mktemp -d "$temp/phara-android-cache.XXXXXXXX")
pid=''; kvm_restore=false
kvm_identity=$(stat -c '%d:%i:%t:%T' /dev/kvm)
cleanup(){
  local status=$?
  # Only terminate this script's exact emulator process. No broad adb kill-server.
  if [[ -n "$pid" ]]; then
    kill "$pid" 2>/dev/null || true
    for ((i=0;i<20;i++)); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done
    if kill -0 "$pid" 2>/dev/null; then kill -KILL "$pid" 2>/dev/null || true; fi
    wait "$pid" 2>/dev/null || true
  fi
  if [[ "$kvm_restore" == true ]]; then
    if [[ -c /dev/kvm && ! -L /dev/kvm && "$(stat -c '%d:%i:%t:%T' /dev/kvm)" == "$kvm_identity" ]] &&
       sudo -n setfacl --restore="$work/kvm.acl" &&
       getfacl -p -n /dev/kvm > "$work/kvm.restored.acl" && cmp -s "$work/kvm.acl" "$work/kvm.restored.acl"; then
      echo 'Exact hosted KVM ACL restored.'
    else
      echo 'Could not verify restoration of original KVM ACL.' >&2; status=1
    fi
  fi
  [[ "$work" == "$temp"/phara-android-cache.* && ! -L "$work" ]] && rm -rf -- "$work"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
# Same reviewed ACL strategy as rehearsal-emulator.sh: preserve effective mask.
if ! (test -r /dev/kvm && test -w /dev/kvm); then
  command -v getfacl >/dev/null && command -v setfacl >/dev/null
  getfacl -p -n /dev/kvm > "$work/kvm.acl"
  mask=$(sed -n 's/^mask::\([rwx-]*\)$/\1/p' "$work/kvm.acl")
  if [[ -z "$mask" ]]; then mask=$(sed -n 's/^group::\([rwx-]*\)$/\1/p' "$work/kvm.acl"); fi
  [[ "$mask" =~ ^rw[x-]$ ]] || { echo 'Cannot grant current UID KVM access without widening another principal.' >&2; exit 1; }
  kvm_restore=true
  sudo -n setfacl --no-mask -m "u:$uid:rw-,m::$mask" -- /dev/kvm
  test -r /dev/kvm && test -w /dev/kvm
fi
# Exact allowlisted official Google APIs x86_64 images; API33 is the existing rehearsal, API28 the Android 9 minimum.
phase=sdk-image
echo "Android cache API $api: exact SDK image"
image="system-images;android-$api;google_apis;x86_64"
"$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager" 'platform-tools' 'emulator' "$image"
props="$ANDROID_HOME/system-images/android-$api/google_apis/x86_64/source.properties"
test -f "$props" && test ! -L "$props"
properties=$(tr -d '\r' < "$props")
grep -Fxq "AndroidVersion.ApiLevel=$api" <<< "$properties"
grep -Fxq 'SystemImage.Abi=x86_64' <<< "$properties"
grep -Fxq 'SystemImage.TagId=google_apis' <<< "$properties"
emulator -accel-check
export ANDROID_AVD_HOME="$work/avd"
mkdir "$ANDROID_AVD_HOME"
# Fail rather than access any already attached physical or virtual device.
[[ $(adb devices | awk 'NR>1 && NF {print $1}') == '' ]] || { echo 'Unexpected existing Android device.' >&2; exit 1; }
printf 'no\n' | "$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager" create avd --name phara-cache-fixture --package "$image" --force
emulator -avd phara-cache-fixture -accel on -port 5554 -no-window -no-audio -no-snapshot -wipe-data -gpu swiftshader_indirect -no-boot-anim -memory 2048 -cores 2 > "$work/emulator.log" 2>&1 &
pid=$!
boot(){
  timeout 240 adb -s "$serial" wait-for-device
  for ((i=0;i<120;i++)); do
    kill -0 "$pid" || return 1
    if [[ $(adb -s "$serial" shell getprop sys.boot_completed | tr -d '\r') == 1 ]]; then return; fi
    sleep 2
  done
  echo 'Emulator boot timed out.' >&2; return 1
}
check_emulator(){
  kill -0 "$pid"
  test "$(adb devices | awk 'NR>1 && NF {print $1}')" = "$serial"
  test "$(adb -s "$serial" shell getprop ro.kernel.qemu | tr -d '\r')" = 1
  test "$(adb -s "$serial" shell getprop ro.build.version.sdk | tr -d '\r')" = "$api"
  [[ $(adb -s "$serial" shell getprop ro.build.type | tr -d '\r') =~ ^(userdebug|eng)$ ]]
}
phase=emulator-boot
echo "Android cache API $api: owned emulator boot"
boot; check_emulator
# No root, CA install, WebView launch, browser, network service or device data.
phase=fixture-install
echo "Android cache API $api: exact synthetic package install"
packages=$(adb -s "$serial" shell pm list packages | tr -d '\r')
for package in "$app_id" "$test_id" "$cold_id"; do
  if grep -Fxq "package:$package" <<< "$packages"; then echo 'Fixture package already exists' >&2; exit 1; fi
done
check_emulator
timeout 90 adb -s "$serial" install "$apk"
check_emulator
timeout 90 adb -s "$serial" install "$test_apk"
check_emulator
run_phase(){
  local phase=$1
  check_emulator
  timeout 90 adb -s "$serial" shell am instrument -w -e isolated-cache-fixture 1 -e expected-api "$api" -e phase "$phase" "$test_id/$runner" | tr -d '\r' | tee "$work/$phase.log"
  grep -Fxq "INSTRUMENTATION_RESULT: cache-fixture=PASS-$phase" "$work/$phase.log"
  grep -Fxq "INSTRUMENTATION_RESULT: cache-fixture-api=$api" "$work/$phase.log"
  grep -Fxq "INSTRUMENTATION_RESULT: cache-fixture-schema=2" "$work/$phase.log"
  grep -Fxq "INSTRUMENTATION_RESULT: private-task-keystore=PASS-$phase" "$work/$phase.log"
  grep -Fxq 'INSTRUMENTATION_RESULT: private-task-purpose=private-snapshot-draft-v1' "$work/$phase.log"
  grep -Fxq 'INSTRUMENTATION_CODE: -1' "$work/$phase.log"
  if grep -Eq '^INSTRUMENTATION_(FAILED|ABORTED):' "$work/$phase.log"; then return 1; fi
}
phase=provider-write
run_phase write
# Instrumentation ends its process, then explicitly force-stop only exact test app
# on the owned emulator to establish restart semantics (data/key are retained).
check_emulator
adb -s "$serial" shell am force-stop "$app_id"
adb -s "$serial" shell command -v pidof > /dev/null
adb -s "$serial" shell "if pidof '$app_id' >/dev/null; then exit 1; else exit 0; fi"
phase=provider-restart-read
run_phase read
write_pid=$(sed -n 's/^INSTRUMENTATION_RESULT: cache-fixture-pid=//p' "$work/write.log")
read_pid=$(sed -n 's/^INSTRUMENTATION_RESULT: cache-fixture-pid=//p' "$work/read.log")
[[ "$write_pid" =~ ^[1-9][0-9]*$ && "$read_pid" =~ ^[1-9][0-9]*$ && "$write_pid" != "$read_pid" ]]
check_emulator
# Same owned emulator, actual fresh PG/TLS route, no cross-job proof artifacts.
# Opt-in draft; separate test-only hosted job must explicitly select it.
if [[ ${PHARA_CACHE_LIVE_RECEIPT_ACCEPTANCE:-} == true ]]; then
  phase=provider-live-receipt
  PHARA_TEST_PRIVATE_LIVE_ANDROID=1 bash "$script_dir/../../deploy/load/client-cache-proof-fixture.sh"
  check_emulator
fi
phase=cold-packaged-install
check_emulator
timeout 90 adb -s "$serial" install "$cold_apk"
installed_path=$(adb -s "$serial" shell pm path "$cold_id" | tr -d '\r')
[[ "$installed_path" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
adb -s "$serial" pull "${installed_path#package:}" "$work/cold-installed.apk" >/dev/null
test "$(sha256sum "$work/cold-installed.apk" | cut -d' ' -f1)" = "$cold_sha"
"$apksigner" verify --verbose "$work/cold-installed.apk"
echo "PASS signed exact installed fixture APK SHA256"
for cold_phase in write read; do
  phase=cold-packaged-$cold_phase
  check_emulator
  timeout 120 adb -s "$serial" shell am instrument -w -e isolated 1 -e api "$api" -e phase "$cold_phase" "$cold_id/$cold_runner" | tr -d '\r' | tee "$work/cold-$cold_phase.log"
  grep -Fxq "INSTRUMENTATION_RESULT: cold-packaged-android=PASS-$cold_phase" "$work/cold-$cold_phase.log"
  grep -Fxq "INSTRUMENTATION_RESULT: cold-packaged-api=$api" "$work/cold-$cold_phase.log"
  grep -Fxq 'INSTRUMENTATION_CODE: -1' "$work/cold-$cold_phase.log"
  adb -s "$serial" shell am force-stop "$cold_id"
  adb -s "$serial" shell "if pidof '$cold_id' >/dev/null; then exit 1; else exit 0; fi"
done
cold_write=$(sed -n 's/^INSTRUMENTATION_RESULT: cold-packaged-pid=//p' "$work/cold-write.log")
cold_read=$(sed -n 's/^INSTRUMENTATION_RESULT: cold-packaged-pid=//p' "$work/cold-read.log")
[[ "$cold_write" =~ ^[1-9][0-9]*$ && "$cold_read" =~ ^[1-9][0-9]*$ && "$cold_write" != "$cold_read" ]]
adb -s "$serial" uninstall "$cold_id"
echo "PASS installed Android cold fixture API $api: exact signed APK, distinct processes, actual Keystore and local WebView denial; synthetic witness only"
adb -s "$serial" uninstall "$test_id"
adb -s "$serial" uninstall "$app_id"
echo "PASS actual Android Keystore UI metadata vault schema 2 API $api: separate processes, atomic replacement, tamper rejection and purge."
echo "PASS actual Android Keystore private-task payload API $api: separate process IDs; synthetic content proof, tamper rejection and exact purge."
