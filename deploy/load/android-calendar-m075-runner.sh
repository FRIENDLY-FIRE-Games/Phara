#!/usr/bin/env bash
# Called only from exact disposable grouped successor compose fixture.
# Trust the fixture CA by adding it to the ordinary Conscrypt root set of this
# empty userdebug emulator; never change the app, provider, hostname verifier,
# TLS validation, production systems or any existing device.
set -euo pipefail
[[ "${RUNNER_ENVIRONMENT:-}" == github-hosted && "${GITHUB_ACTIONS:-}" == true && "${PHARA_MODE1_CURRENT_FIXTURE:-}" == 1 && "${PHARA_BUNDLED_UI:-}" == 1 && "${PHARA_MODE1_EXPECT_DELTA:-}" == 1 ]]
phase=${1:?};[[ $# == 1 && "$phase" =~ ^(initial|restart|changed|revoked|calendar-session-revoked|cleanup)$ ]]
extra=${PHARA_MODE1_EXTRA:?};[[ "$extra" == /* && -d "$extra" && ! -L "$extra" && "$(realpath "$extra")" == "$extra" ]]
work="$extra/android-runtime";serial=emulator-5554
export JAVA_HOME="${JAVA_HOME_17_X64:?}" PATH="${JAVA_HOME_17_X64}/bin:${ANDROID_HOME:?}/platform-tools:$ANDROID_HOME/emulator:$PATH"
exact_emulator(){
 [[ "$(adb devices | awk 'NR>1 && NF {print $1}')" == "$serial" ]]
 test "$(adb -s "$serial" shell getprop ro.kernel.qemu | tr -d '\r')" = 1
 test "$(adb -s "$serial" shell getprop ro.build.version.sdk | tr -d '\r')" = 36
 [[ "$(adb -s "$serial" shell getprop ro.build.type | tr -d '\r')" =~ ^(userdebug|eng)$ ]]
}
cleanup(){
 local code=0
 if [[ -d "$work" && ! -L "$work" ]];then
   if [[ -f "$work/cleanup.done" && ! -L "$work/cleanup.done" ]];then [[ "$(cat "$work/cleanup.done")" == PHARA_ANDROID_CLEANUP_COMPLETE ]];return;fi
   if [[ -s "$work/pid" ]];then pid=$(cat "$work/pid");[[ "$pid" =~ ^[1-9][0-9]*$ ]] || return 1
     if exact_emulator;then adb -s "$serial" emu kill >/dev/null 2>&1 || true;fi
     if kill -0 "$pid" 2>/dev/null;then [[ "$(tr '\0' '\n' </proc/"$pid"/cmdline | grep -Fx "$work/avd" | wc -l)" == 1 || "$(tr '\0' '\n' </proc/"$pid"/cmdline | grep -Fx phara-successor-actual | wc -l)" == 1 ]] || return 1;kill "$pid" || true;fi
   fi
   if [[ -s "$work/wrong.pid" ]];then pid=$(cat "$work/wrong.pid");[[ "$pid" =~ ^[1-9][0-9]*$ ]]||return 1
     if kill -0 "$pid" 2>/dev/null;then tr '\0' '\n' </proc/"$pid"/cmdline | grep -Fx "$work/wrong.py" >/dev/null || return 1;kill "$pid" || true;fi
   fi
   if [[ -f "$work/kvm.acl" ]];then
     [[ -c /dev/kvm && ! -L /dev/kvm && "$(stat -c '%d:%i:%t:%T' /dev/kvm)" == "$(cat "$work/kvm.identity")" ]]||return 1
     sudo -n setfacl --restore="$work/kvm.acl";getfacl -p -n /dev/kvm > "$work/kvm.restored";cmp "$work/kvm.acl" "$work/kvm.restored"||code=1
   fi
   if [[ "$code" == 0 ]];then (set -C;printf '%s
' PHARA_ANDROID_CLEANUP_COMPLETE > "$work/cleanup.done");fi
 fi
 return "$code"
}
if [[ "$phase" == cleanup ]];then cleanup;exit $?;fi
trap 'rc=$?; if [[ "$rc" != 0 ]];then cleanup || true;fi' EXIT
[[ "${PHARA_MODE1_ORIGIN:?}" == https://localhost:19443 && "${PHARA_MODE1_ACCOUNT:?}" =~ ^[1-9][0-9]*$ && "${PHARA_MODE1_TOKEN:?}" =~ ^[A-Za-z0-9_-]{43}$ && "${PHARA_MODE1_SPACE:?}" =~ ^[1-9][0-9]*$ && "${PHARA_MODE1_SCOPE:?}" =~ ^[0-9a-f-]{36}$ && "${PHARA_MODE1_CHANNEL:?}" =~ ^[0-9a-f-]{36}$ ]]
[[ "${PHARA_MODE1_FOLDER:?}" =~ ^[1-9][0-9]*$ && "${PHARA_MODE1_DOCUMENT:?}" =~ ^[1-9][0-9]*$ ]]
version=${PHARA_MODE1_VERSION:-1};[[ "$version" =~ ^[1-9][0-9]*$ ]]
[[ "${PHARA_MODE1_DISCUSSION_ROOT:?}" =~ ^[0-9a-f-]{36}$ && "${PHARA_MODE1_DISCUSSION_OTHER:?}" =~ ^[0-9a-f-]{36}$ && "$PHARA_MODE1_DISCUSSION_ROOT" != "$PHARA_MODE1_DISCUSSION_OTHER" ]]
if [[ "$phase" == initial ]];then
  [[ ! -e "$work" && ! -L "$work" && -s "$extra/ca.pem" ]]
  mkdir -m 700 "$work";mkdir -m 700 "$work/avd"
  [[ -c /dev/kvm && ! -L /dev/kvm && "$(stat -c '%t:%T' /dev/kvm)" == a:e8 && "$(uname -s)" == Linux && "$(uname -m)" == x86_64 ]]
  grep -qx 'ID=ubuntu' /etc/os-release
  if ! (test -r /dev/kvm && test -w /dev/kvm);then
    uid=$(id -u);[[ "$uid" =~ ^[1-9][0-9]*$ ]];command -v getfacl;command -v setfacl
    stat -c '%d:%i:%t:%T' /dev/kvm > "$work/kvm.identity";getfacl -p -n /dev/kvm > "$work/kvm.acl"
    mask=$(sed -n 's/^mask::\([rwx-]*\).*/\1/p' "$work/kvm.acl");if [[ -z "$mask" ]];then mask=$(sed -n 's/^group::\([rwx-]*\).*/\1/p' "$work/kvm.acl");fi
    [[ "$mask" =~ ^rw[x-]$ ]];sudo -n setfacl --no-mask -m "u:$uid:rw-,m::$mask" -- /dev/kvm;test -r /dev/kvm && test -w /dev/kvm
  fi
  sdk="$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager";avd="$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager";image='system-images;android-36;google_apis;x86_64'
  "$sdk" platform-tools emulator "$image";emulator -accel-check
  export ANDROID_AVD_HOME="$work/avd"
  [[ -z "$(adb devices | awk 'NR>1 && NF {print $1}')" ]]
  printf 'no\n' | "$avd" create avd --name phara-successor-actual --package "$image"
  emulator -avd phara-successor-actual -accel on -port 5554 -no-window -no-audio -no-snapshot -wipe-data -gpu swiftshader_indirect -no-boot-anim > "$work/emulator.log" 2>&1 & pid=$!;printf '%s\n' "$pid" > "$work/pid"
  ready=0;for ((i=0;i<120;i++));do kill -0 "$pid";if [[ "$(adb devices | awk -v s="$serial" '$1==s {print $2}')" == device ]]&&[[ "$(adb -s "$serial" shell getprop sys.boot_completed | tr -d '\r')" == 1 ]];then ready=1;break;fi;sleep 2;done;[[ "$ready" == 1 ]];exact_emulator
  # Exact original root set, no replacement of pre-existing trusted roots.
  CA_DIR=/apex/com.android.conscrypt/cacerts;STAGE=/data/local/tmp/phara-successor-ca
  hash=$(openssl x509 -in "$extra/ca.pem" -subject_hash_old -noout);[[ "$hash" =~ ^[0-9a-f]{8}$ ]]
  openssl x509 -in "$extra/ca.pem" -noout -text | grep -F 'CA:TRUE' >/dev/null
  adb -s "$serial" root >/dev/null;adb -s "$serial" wait-for-device;exact_emulator;test "$(adb -s "$serial" shell id -u | tr -d '\r')" = 0
  adb -s "$serial" shell "test -d $CA_DIR && test ! -e $CA_DIR/$hash.0 && test ! -e $STAGE && mkdir -m 0755 $STAGE && cp -a $CA_DIR/. $STAGE/"
  adb -s "$serial" push "$extra/ca.pem" "$STAGE/$hash.0" >/dev/null
  adb -s "$serial" shell "chown 0:0 $STAGE/$hash.0 && chmod 0644 $STAGE/$hash.0"
  # Preserve Conscrypt's normal root trust policy, including all original roots.
  # APEX remains unchanged on disk; bind only the disposable emulator process namespaces.
  adb -s "$serial" shell "set -eu; label=\$(ls -Zd $CA_DIR | awk '{print \$1}'); case \"\$label\" in u:object_r:*:s0) ;; *) exit 1;; esac; chcon \"\$label\" $STAGE; ref=\$(ls $CA_DIR | head -n1); label=\$(ls -Z $CA_DIR/\$ref | awk '{print \$1}'); case \"\$label\" in u:object_r:*:s0) ;; *) exit 1;; esac; chcon \"\$label\" $STAGE/$hash.0"
  adb -s "$serial" shell "set -eu; for x in zygote64 zygote webview_zygote; do for pid in \$(pidof \$x || true); do case \$pid in *[!0-9]*|'') exit 1;; esac; nsenter -t \$pid -m -- mount -o bind $STAGE $CA_DIR; nsenter -t \$pid -m -- cmp $STAGE/$hash.0 $CA_DIR/$hash.0; done; done"
  adb -s "$serial" unroot >/dev/null;adb -s "$serial" wait-for-device;exact_emulator;test "$(adb -s "$serial" shell id -u | tr -d '\r')" = 2000
  # Unrelated CA peer proves normal TLS validation still rejects.
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -keyout "$work/wrong.key" -out "$work/wrong.pem" -subj '/CN=localhost' -addext 'subjectAltName=DNS:localhost' >/dev/null 2>&1
  cat > "$work/wrong.py" <<'PY'
import http.server,ssl,sys
class WrongPeer(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200);self.send_header("Content-Type","application/json");self.send_header("Content-Length","2");self.end_headers();self.wfile.write(b"{}")
s=http.server.HTTPServer(("127.0.0.1",19444),WrongPeer)
ctx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);ctx.load_cert_chain(sys.argv[1],sys.argv[2]);s.socket=ctx.wrap_socket(s.socket,server_side=True);s.serve_forever()
PY
  python3 "$work/wrong.py" "$work/wrong.pem" "$work/wrong.key" >/dev/null 2>&1 & printf '%s\n' "$!" > "$work/wrong.pid"
  adb -s "$serial" reverse tcp:19443 tcp:19443;adb -s "$serial" reverse tcp:19444 tcp:19444
  app=${PHARA_ANDROID_ACTUAL_APK:?};testapk=${PHARA_ANDROID_ACTUAL_TEST_APK:?}
  for apk in "$app" "$testapk";do test -f "$apk" && test ! -L "$apk";done
  for package in games.friendlyfire.phara games.friendlyfire.phara.test;do if adb -s "$serial" shell pm path "$package"|grep -q '^package:';then exit 1;fi;done
  adb -s "$serial" install "$app";adb -s "$serial" install -t "$testapk"
  for package in games.friendlyfire.phara games.friendlyfire.phara.test;do
    installed=$(adb -s "$serial" shell pm path "$package"|tr -d '\r');[[ "$installed" =~ ^package:/data/app/[^[:space:]]+/base\.apk$ ]]
    adb -s "$serial" pull "${installed#package:}" "$work/installed.apk" >/dev/null
    if [[ "$package" == games.friendlyfire.phara ]];then cmp "$app" "$work/installed.apk";else cmp "$testapk" "$work/installed.apk";fi
  done
fi
exact_emulator
[[ "$(adb -s "$serial" shell id -u | tr -d '\r')" == 2000 ]]
run_phase(){
 local p=$1 actor=$PHARA_MODE1_ACCOUNT token=$PHARA_MODE1_TOKEN
 if [[ "$p" == editor-* ]];then actor=${PHARA_MODE1_EDITOR_ACCOUNT:?};token=${PHARA_MODE1_EDITOR_TOKEN:?};[[ "$actor" =~ ^[1-9][0-9]*$ && "$token" =~ ^[A-Za-z0-9_-]{43}$ ]];fi
 # Real separate application process on the same installed APK/profile.
 adb -s "$serial" shell am force-stop games.friendlyfire.phara
 timeout 210 adb -s "$serial" shell am instrument -w -r -e phase "$p" -e token "$token" -e scope "$PHARA_MODE1_SCOPE" -e channel "$PHARA_MODE1_CHANNEL" -e account "$actor" -e space "$PHARA_MODE1_SPACE" -e folder "$PHARA_MODE1_FOLDER" -e document "$PHARA_MODE1_DOCUMENT" -e version "$version" -e discussionRoot "$PHARA_MODE1_DISCUSSION_ROOT" -e discussionOther "$PHARA_MODE1_DISCUSSION_OTHER" games.friendlyfire.phara.test/games.friendlyfire.phara.AndroidActualBackendProbe | tee "$work/$p.log"
 grep -F "PASS actual installed Android bundled selected renderer backend phase=$p" "$work/$p.log"
 grep -Fx 'INSTRUMENTATION_CODE: -1' "$work/$p.log"
 if [[ "$p" == messenger-* ]];then grep -F "PASS actual installed Android discussion filters phase=$p" "$work/$p.log";fi
 adb -s "$serial" shell am force-stop games.friendlyfire.phara
}
case "$phase" in
 initial) run_phase workspace-initial;run_phase messenger-initial;run_phase editor-initial;;
 restart) run_phase workspace-restart;run_phase messenger-restart;run_phase editor-restart;;
 changed) run_phase workspace-changed;run_phase messenger-changed;;
 revoked) run_phase workspace-revoked;run_phase messenger-revoked;;
 calendar-session-revoked) run_phase calendar-session-revoked;cleanup;;
esac
echo "PASS Android actual successor phase=$phase"
