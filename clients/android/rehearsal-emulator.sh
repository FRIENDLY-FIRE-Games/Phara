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
# KVM is a kernel device (major 10, minor 232), not an arbitrary path.
if [[ ! -c /dev/kvm || -L /dev/kvm || "$(stat -c '%t:%T' /dev/kvm)" != a:e8 ]]; then
  echo 'Standard hosted runner has no exact /dev/kvm device; acceptance remains blocked.' >&2; exit 1
fi
test "$(uname -s)" = Linux
test "$(uname -m)" = x86_64
grep -qx 'ID=ubuntu' /etc/os-release
uid=$(id -u)
[[ "$uid" =~ ^[1-9][0-9]*$ ]]
work=$(mktemp -d "$RUNNER_TEMP/phara-android-acceptance.XXXXXXXX")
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
  [[ "$work" == "$RUNNER_TEMP"/phara-android-acceptance.* ]] && rm -rf -- "$work"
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
image='system-images;android-35;google_apis;x86_64'
sdkmanager="$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager"
avdmanager="$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager"
"$sdkmanager" 'platform-tools' 'emulator' "$image"
emulator -accel-check
export ANDROID_AVD_HOME="$work/avd"
mkdir "$ANDROID_AVD_HOME"
# Refuse to interact if another device is attached to this disposable runner.
[[ $(adb devices | awk 'NR>1 && NF {print $1}') == '' ]] || { echo 'Unexpected existing Android device.' >&2; exit 1; }
printf 'no\n' | "$avdmanager" create avd --name phara-acceptance --package "$image" --force
emulator -avd phara-acceptance -accel on -port 5554 -no-window -no-audio -no-snapshot -wipe-data -gpu swiftshader_indirect -writable-system -no-boot-anim > "$work/emulator.log" 2>&1 &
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
  test "$(adb -s "$serial" shell getprop ro.build.version.sdk | tr -d '\r')" = 35
  [[ $(adb -s "$serial" shell getprop ro.build.type | tr -d '\r') =~ ^(userdebug|eng)$ ]]
  test "$(adb devices | awk 'NR>1 && NF {print $1}')" = "$serial"
}
# Android 14+ may use the immutable Conscrypt APEX rather than the system
# certificate directory. The platform selects system only if the APEX CA
# directory is absent/empty. Never override this selection or mount over it.
require_system_ca_path(){
  local state
  state=$(adb -s "$serial" shell 'base=/apex/com.android.conscrypt; d="$base/cacerts"; if [ ! -d "$base" ] || [ ! -r "$base" ] || [ ! -x "$base" ]; then echo unknown; elif [ ! -e "$d" ]; then echo absent; elif [ ! -d "$d" ] || [ ! -r "$d" ] || [ ! -x "$d" ]; then echo unknown; else entries=$(ls -A "$d" 2>/dev/null) || { echo unknown; exit 0; }; if [ -n "$entries" ]; then echo nonempty; else echo empty; fi; fi' | tr -d '\r')
  case "$state" in
    absent|empty) echo "System CA fallback eligible (Conscrypt APEX directory $state); app TLS still required." ;;
    nonempty) echo 'BLOCKED: active nonempty Conscrypt APEX root store. Existing /system CA insertion cannot prove app-visible trust; will not alter APEX or override root-store selection.' >&2; return 1 ;;
    *) echo 'BLOCKED: cannot establish authoritative system CA fallback.' >&2; return 1 ;;
  esac
}
boot;check_emulator
provider=$(adb -s "$serial" shell dumpsys webviewupdate | sed -nE 's/.*Current WebView package \(name, version\): \(com\.google\.android\.webview, ([0-9]+(\.[0-9]+){3})\).*/\1/p' | tr -d '\r')
[[ "$provider" =~ ^[0-9]+(\.[0-9]+){3}$ ]] || { echo 'BLOCKED: unexpected official WebView provider.' >&2; exit 1; }
echo "Official API35 WebView provider: com.google.android.webview $provider"
require_system_ca_path
# The test CA enters only this ephemeral userdebug emulator. The installed APK,
# actual production certificate checks, WebView security configuration and user
# devices remain untouched. No TLS bypass is introduced in the app.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -keyout "$work/ca.key" -out "$work/ca.pem" -subj '/CN=Phara rehearsal fixture CA' -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign'
openssl req -new -newkey rsa:2048 -nodes -keyout "$work/leaf.key" -out "$work/leaf.csr" -subj '/CN=localhost'
printf 'subjectAltName=IP:127.0.0.1\nbasicConstraints=critical,CA:FALSE\nkeyUsage=critical,digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\n' > "$work/leaf.ext"
openssl x509 -req -in "$work/leaf.csr" -CA "$work/ca.pem" -CAkey "$work/ca.key" -CAcreateserial -days 1 -out "$work/leaf.pem" -extfile "$work/leaf.ext"
openssl verify -purpose sslserver -verify_ip 127.0.0.1 -CAfile "$work/ca.pem" "$work/leaf.pem"
hash=$(openssl x509 -in "$work/ca.pem" -subject_hash_old -noout)
[[ "$hash" =~ ^[a-f0-9]{8}$ ]]
adb -s "$serial" root;adb -s "$serial" wait-for-device
check_emulator
test "$(adb -s "$serial" shell id -u | tr -d '\r')" = 0
adb -s "$serial" disable-verity
adb -s "$serial" reboot;boot;check_emulator
require_system_ca_path
adb -s "$serial" root;adb -s "$serial" wait-for-device;check_emulator
adb -s "$serial" remount
adb -s "$serial" shell "test ! -e /system/etc/security/cacerts/$hash.0"
adb -s "$serial" push "$work/ca.pem" "/system/etc/security/cacerts/$hash.0"
adb -s "$serial" shell chown 0:0 "/system/etc/security/cacerts/$hash.0"
adb -s "$serial" shell chmod 0644 "/system/etc/security/cacerts/$hash.0"
# Verify the platform system CA file label rather than disabling SELinux.
# adb push on a writable overlay may not apply that label by itself.
if ! adb -s "$serial" shell ls -Z "/system/etc/security/cacerts/$hash.0" | grep -Eq 'u:object_r:system_security_cacerts_file:s0[[:space:]]'; then
  echo 'Synthetic CA needed its platform SELinux file context restored.'
fi
adb -s "$serial" shell restorecon "/system/etc/security/cacerts/$hash.0"
adb -s "$serial" reboot;boot;check_emulator
require_system_ca_path
adb -s "$serial" shell "test -f /system/etc/security/cacerts/$hash.0"
test "$(adb -s "$serial" shell stat -c '%u:%g:%a' "/system/etc/security/cacerts/$hash.0" | tr -d '\r')" = '0:0:644'
adb -s "$serial" shell ls -Z "/system/etc/security/cacerts/$hash.0" | grep -Eq 'u:object_r:system_security_cacerts_file:s0[[:space:]]'
adb -s "$serial" exec-out cat "/system/etc/security/cacerts/$hash.0" > "$work/installed-ca.pem"
cmp -s "$work/ca.pem" "$work/installed-ca.pem"
echo 'Verified exact synthetic CA bytes, permissions and SELinux context after reboot.'
# Exact signed APK (no overwrite of an existing package) and actual install.
if adb -s "$serial" shell pm path games.friendlyfire.phara | grep -q '^package:'; then echo 'Unexpected installed Phara.' >&2; exit 1; fi
adb -s "$serial" install "$apk"
installed=$(adb -s "$serial" shell pm path games.friendlyfire.phara | tr -d '\r')
[[ "$installed" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
adb -s "$serial" pull "${installed#package:}" "$work/installed.apk"
echo "$APK_SHA  $work/installed.apk" | sha256sum --check
export FIXTURE_CERT="$work/leaf.pem" FIXTURE_KEY="$work/leaf.key" FIXTURE_CA="$work/ca.pem"
python3 clients/android/rehearsal-device-smoke.py
