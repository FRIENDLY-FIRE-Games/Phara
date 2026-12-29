#!/usr/bin/env bash
set -euo pipefail
umask 077
# This script MUST NOT be run against a physical device or a personal runner.
test "${RUNNER_ENVIRONMENT:-}" = github-hosted
test "${CI:-}" = true
test "${GITHUB_EVENT_NAME:-}" = pull_request
test "${GITHUB_BASE_REF:-}" = integration/native-api-next-2026-12-29
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
test "${PHARA_REHEARSAL_PROVIDER_PROBE:-}" = true
[[ $# == 0 ]] # Never accepts a production or arbitrary APK.
for name in PHARA_ANDROID_KEYSTORE PHARA_ANDROID_STORE_PASSWORD PHARA_ANDROID_KEY_ALIAS PHARA_ANDROID_KEY_PASSWORD PHARA_ANDROID_KEYSTORE_B64 PHARA_RELEASE_PUBLIC_KEY; do
  [[ ! -v "$name" ]] || { echo 'Unexpected native release input in provider-only job.' >&2; exit 1; }
done
# KVM is a kernel device (major 10, minor 232), not an arbitrary path.
if [[ ! -c /dev/kvm || -L /dev/kvm || "$(stat -c '%t:%T' /dev/kvm)" != a:e8 ]]; then
  echo 'Standard hosted runner has no exact /dev/kvm device; acceptance remains blocked.' >&2; exit 1
fi
test "$(uname -s)" = Linux
test "$(uname -m)" = x86_64
grep -qx 'ID=ubuntu' /etc/os-release
uid=$(id -u)
[[ "$uid" =~ ^[1-9][0-9]*$ ]]
work=$(mktemp -d "$RUNNER_TEMP/phara-webview-compatibility.XXXXXXXX")
serial=emulator-5554
pid=''
kvm_restore=false
kvm_identity=$(stat -c '%d:%i:%t:%T' /dev/kvm)
cleanup(){
  local status=$?
  if [[ -n "$pid" ]]; then adb -s "$serial" emu kill >/dev/null 2>&1 || true; kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  if [[ "$kvm_restore" == true ]]; then
    # Restore only the exact original character device, never another node.
    if [[ -c /dev/kvm && ! -L /dev/kvm && "$(stat -c '%d:%i:%t:%T' /dev/kvm)" == "$kvm_identity" ]] &&
       sudo -n setfacl --restore="$work/kvm.acl" &&
       getfacl -p -n /dev/kvm > "$work/kvm.restored.acl" && cmp -s "$work/kvm.acl" "$work/kvm.restored.acl"; then
      echo 'Rehearsal KVM ACL restored.'
    else
      echo 'Could not verify restoration of the original KVM ACL.' >&2; status=1
    fi
  fi
  # Only the exact mktemp-owned hosted fixture directory is removed.
  [[ "$work" == "$RUNNER_TEMP"/phara-webview-compatibility.* ]] && rm -rf -- "$work"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
if ! (test -r /dev/kvm && test -w /dev/kvm); then
  echo 'Exact hosted /dev/kvm exists, but runner uid cannot read/write it.'
  command -v getfacl >/dev/null && command -v setfacl >/dev/null
  getfacl -p -n /dev/kvm > "$work/kvm.acl"
  # Preserve the existing effective mask. Refuse rather than widen rights
  # for any other named user/group or the owning group.
  mask=$(sed -n 's/^mask::\([rwx-]*\).*/\1/p' "$work/kvm.acl")
  if [[ -z "$mask" ]]; then mask=$(sed -n 's/^group::\([rwx-]*\).*/\1/p' "$work/kvm.acl"); fi
  [[ "$mask" =~ ^rw[x-]$ ]] || { echo 'Existing KVM ACL mask cannot grant this uid rw without widening other access.' >&2; exit 1; }
  kvm_restore=true
  sudo -n setfacl --no-mask -m "u:$uid:rw-,m::$mask" -- /dev/kvm
  test -r /dev/kvm && test -w /dev/kvm
  echo 'Temporary KVM ACL granted only to the current hosted runner uid.'
fi
export JAVA_HOME="${JAVA_HOME_17_X64:?Missing hosted Java 17}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH"
image='system-images;android-33;google_apis;x86_64'
sdkmanager="$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager"
avdmanager="$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager"
"$sdkmanager" 'platform-tools' 'emulator' 'platforms;android-36' 'build-tools;36.0.0' "$image"
emulator -accel-check
# Build only independent synthetic APK, with identical AGP/AndroidX WebKit versions.
curl --fail --silent --show-error --location --retry 3 --max-time 180 https://services.gradle.org/distributions/gradle-8.13-bin.zip -o "$work/gradle.zip"
echo "20f1b1176237254a6fc204d8434196fa11a4cfb387567519c61556e8710aed78  $work/gradle.zip" | sha256sum --check
unzip -q "$work/gradle.zip" -d "$work"
export GRADLE_USER_HOME="$work/gradle-home"
export ANDROID_USER_HOME="$work/android-user"
mkdir "$ANDROID_USER_HOME"
"$work/gradle-8.13/bin/gradle" --no-daemon -p clients/android/provider-probe assembleDebug
apk=clients/android/provider-probe/app/build/outputs/apk/debug/app-debug.apk
test -f "$apk"; test ! -L "$apk"
[[ $(stat -c '%s' "$apk") -gt 0 && $(stat -c '%s' "$apk") -le 16777216 ]]
"$ANDROID_HOME/build-tools/36.0.0/apksigner" verify "$apk"
permissions=$("$ANDROID_HOME/build-tools/36.0.0/aapt" dump permissions "$apk")
if grep -Fq android.permission.INTERNET <<< "$permissions"; then echo "Offline provider probe unexpectedly requests Internet." >&2; exit 1; fi
sha=$(sha256sum "$apk" | cut -d' ' -f1)
export ANDROID_AVD_HOME="$work/avd"
mkdir "$ANDROID_AVD_HOME"
[[ $(adb devices | awk 'NR>1 && NF {print $1}') == '' ]] || { echo 'Unexpected existing Android device.' >&2; exit 1; }
printf 'no\n' | "$avdmanager" create avd --name phara-webview-probe --package "$image" --force
emulator -avd phara-webview-probe -accel on -port 5554 -no-window -no-audio -no-snapshot -wipe-data -gpu swiftshader_indirect -no-boot-anim > "$work/emulator.log" 2>&1 &
pid=$!
timeout 240 adb -s "$serial" wait-for-device
for ((i=0;i<120;i++)); do
  if [[ $(adb -s "$serial" shell getprop sys.boot_completed | tr -d '\r') == 1 ]]; then break; fi
  sleep 2
done
test "$(adb -s "$serial" shell getprop sys.boot_completed | tr -d '\r')" = 1
test "$(adb -s "$serial" shell getprop ro.kernel.qemu | tr -d '\r')" = 1
test "$(adb -s "$serial" shell getprop ro.build.version.sdk | tr -d '\r')" = 33
[[ $(adb -s "$serial" shell getprop ro.build.type | tr -d '\r') =~ ^(userdebug|eng)$ ]]
test "$(adb devices | awk 'NR>1 && NF {print $1}')" = "$serial"
package=games.friendlyfire.phara.rehearsalprobe
for forbidden in games.friendlyfire.phara "$package"; do
  if adb -s "$serial" shell pm path "$forbidden" | grep -q '^package:'; then echo 'Unexpected prior Phara package.' >&2; exit 1; fi
done
adb -s "$serial" install "$apk"
installed=$(adb -s "$serial" shell pm path "$package" | tr -d '\r')
[[ "$installed" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
adb -s "$serial" pull "${installed#package:}" "$work/installed.apk"
echo "$sha  $work/installed.apk" | sha256sum --check
adb -s "$serial" shell dumpsys webviewupdate > "$work/provider.txt"
if ! timeout 60 adb -s "$serial" shell am instrument -w -r "$package/.ProviderProbe" > "$work/probe.txt" 2>&1; then
  echo 'Synthetic instrumentation command failed or timed out.' >&2; exit 1
fi
python3 clients/android/provider-probe/verify-result.py "$work/provider.txt" "$work/probe.txt"
# TLS is not exercised: no CA modifications, network permission, or production APK.
echo 'PASS actual official WebView provider capability and two distinct profile identities (TLS not tested).'
