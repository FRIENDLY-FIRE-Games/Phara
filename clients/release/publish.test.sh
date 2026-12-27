#!/usr/bin/env bash
set -euo pipefail
temp=$(mktemp -d)
trap 'rm -rf -- "$temp"' EXIT
mkdir "$temp/stage" "$temp/releases"
printf 'windows' > "$temp/stage/Phara-Setup.exe"
printf 'android' > "$temp/stage/Phara.apk"
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$temp/test.pem" 2>/dev/null
export PHARA_RELEASE_SIGNING_KEY="$(cat "$temp/test.pem")"
export PHARA_RELEASE_PUBLIC_KEY="$(openssl pkey -in "$temp/test.pem" -pubout -outform DER | base64 -w0)"
publisher=deploy/publish-client-release.sh
stage="$temp/stage"
root="$temp/releases"
builds="$root/builds"
node clients/release/manifest.cjs "$stage" 7
bash "$publisher" "$stage" 1.0.7 "$root"
cmp "$stage/Phara.apk" "$builds/1.0.7/Phara.apk"
cmp "$stage/latest.json" "$root/latest.json"
bash "$publisher" "$stage" 1.0.7 "$root"
printf 'tampered' > "$stage/Phara.apk"
if bash "$publisher" "$stage" 1.0.7 "$root"; then echo 'tampered accepted'; exit 1; fi
printf 'android' > "$stage/Phara.apk"
node clients/release/manifest.cjs "$stage" 6
if bash "$publisher" "$stage" 1.0.6 "$root"; then echo 'rollback accepted'; exit 1; fi
test -f "$builds/1.0.7/Phara.apk"
# A Windows map is optional for old releases, but unknown metadata fields,
# bad signed map shape, or mismatching block hashes must never publish.
node clients/release/manifest.cjs "$stage" 8 >/dev/null
cp "$stage/latest.json" "$temp/good-catalog.json"
node -e 'const fs=require("fs"),file=process.argv[1],data=JSON.parse(fs.readFileSync(file));const map=Buffer.from(data.windows.delta.map,"base64");map[4]^=1;data.windows.delta.map=map.toString("base64");fs.writeFileSync(file,JSON.stringify(data))' "$stage/latest.json"
if bash "$publisher" "$stage" 1.0.8 "$root"; then echo 'wrong block digest accepted'; exit 1; fi
cp "$temp/good-catalog.json" "$stage/latest.json"
node -e 'const fs=require("fs"),file=process.argv[1],data=JSON.parse(fs.readFileSync(file));data.android.delta=data.windows.delta;fs.writeFileSync(file,JSON.stringify(data))' "$stage/latest.json"
if bash "$publisher" "$stage" 1.0.8 "$root"; then echo 'Android delta accepted'; exit 1; fi
cp "$temp/good-catalog.json" "$stage/latest.json"
node -e 'const fs=require("fs"),file=process.argv[1],data=JSON.parse(fs.readFileSync(file));delete data.windows.delta;fs.writeFileSync(file,JSON.stringify(data))' "$stage/latest.json"
# Older shape is retained and validated through the same immutable directory
# checks; subsequent existing tests publish the next full signed package.
mkdir "$temp/legacy-shape"
cp "$stage/Phara-Setup.exe" "$stage/Phara.apk" "$stage/latest.json" "$temp/legacy-shape/"
mkdir "$temp/legacy-mirror"
bash "$publisher" "$temp/legacy-shape" 1.0.8 "$temp/legacy-mirror"
test -f "$temp/legacy-mirror/builds/1.0.8/Phara-Setup.exe"

# An exact, independently signed disposable fixture at each old/future path.
make_release() {
  local where=$1 build=$2
  mkdir "$where"
  printf 'windows' > "$where/Phara-Setup.exe"
  printf 'android' > "$where/Phara.apk"
  node clients/release/manifest.cjs "$where" "$build" >/dev/null
  rm -- "$where/SHA256SUMS"
}
make_release "$temp/outside" 1
ln -s "$temp/outside" "$builds/1.0.1"
make_release "$builds/1.0.2" 2
rm -- "$builds/1.0.2/Phara.apk"
ln -s "$temp/outside/Phara.apk" "$builds/1.0.2/Phara.apk"
make_release "$builds/1.0.3" 3
rm -- "$builds/1.0.3/Phara.apk"
ln "$temp/outside/Phara.apk" "$builds/1.0.3/Phara.apk"
make_release "$builds/1.0.4" 4
printf 'unknown' > "$builds/1.0.4/extra"
make_release "$builds/1.0.5" 5
mkdir "$builds/1.0.6"
printf 'partial' > "$builds/1.0.6/Phara.apk"
make_release "$builds/1.0.8" 8
printf 'corrupt' > "$builds/1.0.8/Phara.apk"
make_release "$builds/1.0.99" 99
mkdir "$builds/.install.incomplete" "$builds/1.0.0007" "$builds/unknown"

# A newly signed same-version but different package cannot mutate immutable
# content, update the pointer or prune even an otherwise valid old release.
printf 'different' > "$stage/Phara.apk"
node clients/release/manifest.cjs "$stage" 7
if bash "$publisher" "$stage" 1.0.7 "$root"; then echo 'different retry accepted'; exit 1; fi
test -d "$builds/1.0.5"
cmp "$builds/1.0.7/latest.json" "$root/latest.json"

# Publish 9 atomically, prune only verified canonical lower versions 5 and 7.
printf 'android-new' > "$stage/Phara.apk"
node clients/release/manifest.cjs "$stage" 9
bash "$publisher" "$stage" 1.0.9 "$root"
cmp "$stage/latest.json" "$root/latest.json"
cmp "$stage/latest.json" "$builds/1.0.9/latest.json"
cmp "$stage/Phara.apk" "$builds/1.0.9/Phara.apk"
test ! -e "$builds/1.0.5"
test ! -e "$builds/1.0.7"
test -L "$builds/1.0.1"
test -L "$builds/1.0.2/Phara.apk"
test "$builds/1.0.3/Phara.apk" -ef "$temp/outside/Phara.apk"
test -f "$builds/1.0.4/extra"
test -f "$builds/1.0.6/Phara.apk"
test -f "$builds/1.0.8/Phara.apk"
test -f "$builds/1.0.99/latest.json"
test -d "$builds/.install.incomplete"
test -d "$builds/1.0.0007"
test -d "$builds/unknown"
test "$(cat "$temp/outside/Phara.apk")" = android
bash "$publisher" "$stage" 1.0.9 "$root"
cmp "$stage/latest.json" "$root/latest.json"

# Unsafe current target and pointer must fail before pruning.
make_release "$builds/1.0.5" 5
node clients/release/manifest.cjs "$stage" 10
ln -s "$temp/outside" "$builds/1.0.10"
if bash "$publisher" "$stage" 1.0.10 "$root"; then echo 'linked target accepted'; exit 1; fi
test -d "$builds/1.0.5"
cmp "$builds/1.0.9/latest.json" "$root/latest.json"
mkdir "$temp/unsafe-root"
ln -s "$temp/outside/latest.json" "$temp/unsafe-root/latest.json"
if bash "$publisher" "$stage" 1.0.10 "$temp/unsafe-root"; then echo 'linked pointer accepted'; exit 1; fi
test -L "$temp/unsafe-root/latest.json"
mkdir "$temp/unsafe-lock"
ln -s "$temp/outside/latest.json" "$temp/unsafe-lock/.publish.lock"
if bash "$publisher" "$stage" 1.0.10 "$temp/unsafe-lock"; then echo 'linked lock accepted'; exit 1; fi
test -L "$temp/unsafe-lock/.publish.lock"
test -f "$temp/outside/latest.json"
# Fault-inject only the final pointer rename of a newer release. Its
# complete installed target must remain retryable without deleting the old
# verified point (or changing the current pointer).
node clients/release/manifest.cjs "$stage" 11
mkdir "$temp/bin"
export REAL_MV="$(command -v mv)" FAIL_POINTER="$root/latest.json"
cat > "$temp/bin/mv" <<'MOCK'
#!/usr/bin/env bash
if [[ "$1" == -f && "${@: -1}" == "$FAIL_POINTER" ]]; then exit 23; fi
exec "$REAL_MV" "$@"
MOCK
chmod +x "$temp/bin/mv"
if PATH="$temp/bin:$PATH" bash "$publisher" "$stage" 1.0.11 "$root"; then echo 'failed pointer rename accepted'; exit 1; fi
test -d "$builds/1.0.5"
cmp "$builds/1.0.9/latest.json" "$root/latest.json"
cmp "$builds/1.0.11/latest.json" "$stage/latest.json"
bash "$publisher" "$stage" 1.0.11 "$root"
cmp "$stage/latest.json" "$root/latest.json"
test ! -e "$builds/1.0.5"
test ! -e "$builds/1.0.9"
test -L "$builds/1.0.10"
test -d "$builds/1.0.99"
# Fault-inject hash corruption immediately after a successful pointer swap.
# Post-publication verification must fail closed, retaining the prior release.
node clients/release/manifest.cjs "$stage" 12
export CORRUPT_PACKAGE="$builds/1.0.12/Phara.apk"
cat > "$temp/bin/mv" <<'MOCK'
#!/usr/bin/env bash
set -e
"$REAL_MV" "$@"
if [[ "$1" == -f && "${@: -1}" == "$FAIL_POINTER" ]]; then printf 'corrupt' > "$CORRUPT_PACKAGE"; fi
MOCK
if PATH="$temp/bin:$PATH" bash "$publisher" "$stage" 1.0.12 "$root"; then echo 'post-pointer corruption accepted'; exit 1; fi
test -d "$builds/1.0.11"
cmp "$builds/1.0.12/latest.json" "$root/latest.json"
echo "PASS immutable publication, idempotency, hash tampering, downgrade rejection, verified keep-latest-only and unsafe entries preserved"
