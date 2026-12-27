#!/usr/bin/env bash
set -euo pipefail
umask 077
test "${RUNNER_ENVIRONMENT:-}" = github-hosted
test "${CI:-}" = true
test "${GITHUB_EVENT_NAME:-}" = pull_request
test "${PHARA_REHEARSAL_ACCEPTANCE:-}" = true
[[ $# == 0 ]]
for name in PHARA_ANDROID_KEYSTORE PHARA_ANDROID_STORE_PASSWORD PHARA_ANDROID_KEY_ALIAS PHARA_ANDROID_KEY_PASSWORD PHARA_ANDROID_KEYSTORE_B64 PHARA_RELEASE_PUBLIC_KEY; do
  [[ ! -v "$name" ]] || { echo 'Unexpected native release input in rehearsal-only job.' >&2; exit 1; }
done
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
work=$(mktemp -d "$RUNNER_TEMP/phara-bundled-pr.XXXXXXXX")
cleanup(){
  local status=$?
  if [[ "$work" == "$RUNNER_TEMP"/phara-bundled-pr.* ]]; then rm -rf -- "$work"; else status=1; fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
export JAVA_HOME="$JAVA_HOME_17_X64"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$PATH"
export GRADLE_USER_HOME="$work/gradle-home"
"$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager" 'platforms;android-36' 'build-tools;36.0.0'
curl --fail --silent --show-error --location --retry 3 --max-time 180 https://services.gradle.org/distributions/gradle-8.13-bin.zip -o "$work/gradle.zip"
echo "20f1b1176237254a6fc204d8434196fa11a4cfb387567519c61556e8710aed78  $work/gradle.zip" | sha256sum --check
unzip -q "$work/gradle.zip" -d "$work"
python3 -B clients/android/rehearsal-probe-diagnostics-test.py
python3 -B clients/android/rehearsal-system-ca-gate-test.py
npm --prefix web ci --ignore-scripts --no-audit --no-fund
npm --prefix web run build
node web/stage-native-ui.mjs android
export PHARA_BUILD_NUMBER=1 PHARA_BUNDLED_UI=1 PHARA_ANDROID_UNSIGNED=1
# Disposable embedded public key; the ephemeral RSA private key only traverses the pipe.
export PHARA_RELEASE_PUBLIC_KEY
PHARA_RELEASE_PUBLIC_KEY=$(openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 2>/dev/null | openssl pkey -pubout -outform DER | base64 -w0)
[[ "$PHARA_RELEASE_PUBLIC_KEY" =~ ^[A-Za-z0-9+/=]+$ ]]
"$work/gradle-8.13/bin/gradle" --no-daemon -p clients/android testReleaseUnitTest assembleRelease
unset PHARA_RELEASE_PUBLIC_KEY PHARA_ANDROID_UNSIGNED
unsigned=clients/android/app/build/outputs/apk/release/app-release-unsigned.apk
test -f "$unsigned"; test ! -L "$unsigned"
[[ $(stat -c '%s' "$unsigned") -gt 0 && $(stat -c '%s' "$unsigned") -le 536870912 ]]
tools="$ANDROID_HOME/build-tools/36.0.0"
if "$tools/apksigner" verify "$unsigned" >/dev/null 2>&1; then echo 'Expected unsigned APK.' >&2; exit 1; fi
"$tools/zipalign" -c -P 16 4 "$unsigned"
# Exact release-signed rehearsal app, not debug and no alternate manifest/trust config.
export PHARA_TEST_PASSWORD="$(openssl rand -hex 24)"
keytool -genkeypair -storetype PKCS12 -keystore "$work/key.p12" -storepass:env PHARA_TEST_PASSWORD -keypass:env PHARA_TEST_PASSWORD -alias phara -keyalg RSA -keysize 2048 -validity 1 -dname 'CN=Phara PR rehearsal only'
cert=$(keytool -exportcert -storetype PKCS12 -keystore "$work/key.p12" -storepass:env PHARA_TEST_PASSWORD -alias phara | sha256sum | cut -d' ' -f1)
[[ "$cert" =~ ^[a-f0-9]{64}$ ]]
apk="$work/Phara-rehearsal.apk"
"$tools/apksigner" sign --ks "$work/key.p12" --ks-type PKCS12 --ks-key-alias phara --ks-pass env:PHARA_TEST_PASSWORD --key-pass env:PHARA_TEST_PASSWORD --out "$apk" "$unsigned"
unset PHARA_TEST_PASSWORD
rm -- "$work/key.p12"
verification=$("$tools/apksigner" verify --verbose --print-certs "$apk")
test "$(grep -Ec '^Signer #[0-9]+ certificate SHA-256 digest:' <<< "$verification")" = 1
test "$(sed -n 's/^Signer #1 certificate SHA-256 digest: //p' <<< "$verification")" = "$cert"
grep -Eq '^Verified using v[23] scheme.*: true$' <<< "$verification"
"$tools/aapt" dump badging "$apk" | grep -F "package: name='games.friendlyfire.phara' versionCode='1' versionName='1.0.1'"
"$tools/aapt" dump badging "$apk" | grep -Fx "sdkVersion:'28'"
"$tools/zipalign" -c -P 16 4 "$apk"
export APK="$apk"
python3 - <<'PY'
import hashlib,json,os,pathlib,re,zipfile
source=pathlib.Path('clients/android/app/build/generated/pharaNativeAssets/native-ui')
with zipfile.ZipFile(os.environ['APK']) as apk:
    names=[entry.filename for entry in apk.infolist()]
    if len(names)!=len(set(names)): raise SystemExit('duplicate APK members')
    raw=apk.read('assets/native-ui/manifest.json')
    if raw!=(source/'manifest.json').read_bytes(): raise SystemExit('exact staged manifest mismatch')
    manifest=json.loads(raw)
    if manifest.get('schema')!=1 or len(manifest.get('assets',[]))!=23: raise SystemExit('bundle absent')
    expected={'assets/native-ui/manifest.json'}
    for item in manifest['assets']:
        file=item['file']
        if not isinstance(file,str) or not re.fullmatch(r'(?:messenger/)?[a-z][a-z0-9.-]+',file) or '..' in file: raise SystemExit('invalid bundled asset path')
        name='assets/native-ui/'+file; expected.add(name)
        info=apk.getinfo(name)
        if not isinstance(item['size'],int) or not 0<item['size']<=33554432 or info.file_size!=item['size']: raise SystemExit('packaged UI asset size mismatch')
        value=apk.read(name)
        if len(value)!=item['size'] or hashlib.sha256(value).hexdigest()!=item['sha256'] or value!=(source/file).read_bytes(): raise SystemExit('packaged UI asset hash mismatch')
    if {name for name in names if name.startswith('assets/native-ui/') and not name.endswith('/')}!=expected: raise SystemExit('unexpected bundled assets')
PY
export APK_SHA
APK_SHA=$(sha256sum "$apk" | cut -d' ' -f1)
# No publication, artifact upload, signing credentials or production variables.
bash clients/android/rehearsal-emulator.sh "$apk"
