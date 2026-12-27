#!/usr/bin/env bash
set -euo pipefail
umask 077
# This script MUST NOT be run against a physical device or a personal runner.
test "${RUNNER_ENVIRONMENT:-}" = github-hosted
test "${CI:-}" = true
test "${PHARA_REHEARSAL_ACCEPTANCE:-}" = true
apk=${1:?Missing verified rehearsal APK}
[[ "$APK_SHA" =~ ^[a-f0-9]{64}$ ]]
test -f "$apk"
test ! -L "$apk"
echo "$APK_SHA  $apk" | sha256sum --check
test -r /dev/kvm && test -w /dev/kvm || { echo 'Standard hosted runner has no usable KVM; acceptance remains blocked.' >&2; exit 1; }
export JAVA_HOME="${JAVA_HOME_17_X64:?Missing hosted Java 17}"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$PATH"
image='system-images;android-33;google_apis;x86_64'
sdkmanager="$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager"
avdmanager="$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager"
"$sdkmanager" 'platform-tools' 'emulator' "$image"
work=$(mktemp -d "$RUNNER_TEMP/phara-android-acceptance.XXXXXXXX")
export ANDROID_AVD_HOME="$work/avd"
mkdir "$ANDROID_AVD_HOME"
serial=emulator-5554
pid=''
cleanup(){
  if [[ -n "$pid" ]]; then adb -s "$serial" emu kill >/dev/null 2>&1 || true; kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  # Only the exact mktemp-owned hosted fixture directory is removed.
  [[ "$work" == "$RUNNER_TEMP"/phara-android-acceptance.* ]] && rm -rf -- "$work"
}
trap cleanup EXIT
# Refuse to interact if another device is attached to this disposable runner.
[[ $(adb devices | awk 'NR>1 && NF {print $1}') == '' ]] || { echo 'Unexpected existing Android device.' >&2; exit 1; }
printf 'no\n' | "$avdmanager" create avd --name phara-acceptance --package "$image" --force
emulator -avd phara-acceptance -port 5554 -no-window -no-audio -no-snapshot -wipe-data -gpu swiftshader_indirect -writable-system -no-boot-anim > "$work/emulator.log" 2>&1 &
pid=$!
boot(){
  timeout 240 adb -s "$serial" wait-for-device
  for ((i=0;i<120;i++)); do
    if [[ $(adb -s "$serial" shell getprop sys.boot_completed | tr -d '\r') == 1 ]]; then return; fi
    sleep 2
  done
  echo 'Emulator boot timed out.' >&2; return 1
}
check_emulator(){
  test "$(adb -s "$serial" shell getprop ro.kernel.qemu | tr -d '\r')" = 1
  test "$(adb -s "$serial" shell getprop ro.build.version.sdk | tr -d '\r')" = 33
  [[ $(adb -s "$serial" shell getprop ro.build.type | tr -d '\r') =~ ^(userdebug|eng)$ ]]
  test "$(adb devices | awk 'NR>1 && NF {print $1}')" = "$serial"
}
boot;check_emulator
# The test CA enters only this ephemeral userdebug emulator. The installed APK,
# actual production certificate checks, WebView security configuration and user
# devices remain untouched. No TLS bypass is introduced in the app.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -keyout "$work/ca.key" -out "$work/ca.pem" -subj '/CN=Phara rehearsal fixture CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign'
openssl req -new -newkey rsa:2048 -nodes -keyout "$work/leaf.key" -out "$work/leaf.csr" -subj '/CN=localhost'
printf 'subjectAltName=IP:127.0.0.1\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\n' > "$work/leaf.ext"
openssl x509 -req -in "$work/leaf.csr" -CA "$work/ca.pem" -CAkey "$work/ca.key" -CAcreateserial -days 1 -out "$work/leaf.pem" -extfile "$work/leaf.ext"
hash=$(openssl x509 -in "$work/ca.pem" -subject_hash_old -noout)
[[ "$hash" =~ ^[a-f0-9]{8}$ ]]
adb -s "$serial" root;adb -s "$serial" wait-for-device
check_emulator
test "$(adb -s "$serial" shell id -u | tr -d '\r')" = 0
adb -s "$serial" disable-verity
adb -s "$serial" reboot;boot;check_emulator
adb -s "$serial" root;adb -s "$serial" wait-for-device;check_emulator
adb -s "$serial" remount
adb -s "$serial" shell "test ! -e /system/etc/security/cacerts/$hash.0"
adb -s "$serial" push "$work/ca.pem" "/system/etc/security/cacerts/$hash.0"
adb -s "$serial" shell chmod 0644 "/system/etc/security/cacerts/$hash.0"
adb -s "$serial" reboot;boot;check_emulator
adb -s "$serial" shell "test -f /system/etc/security/cacerts/$hash.0"
# Exact signed APK (no overwrite of an existing package) and actual install.
if adb -s "$serial" shell pm path games.friendlyfire.phara | grep -q '^package:'; then echo 'Unexpected installed Phara.' >&2; exit 1; fi
adb -s "$serial" install "$apk"
installed=$(adb -s "$serial" shell pm path games.friendlyfire.phara | tr -d '\r')
[[ "$installed" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
adb -s "$serial" pull "${installed#package:}" "$work/installed.apk"
echo "$APK_SHA  $work/installed.apk" | sha256sum --check
export FIXTURE_CERT="$work/leaf.pem" FIXTURE_KEY="$work/leaf.key"
python3 clients/android/rehearsal-device-smoke.py
