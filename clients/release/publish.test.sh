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
node clients/release/manifest.cjs "$temp/stage" 7
bash deploy/publish-client-release.sh "$temp/stage" 1.0.7 "$temp/releases"
cmp "$temp/stage/Phara.apk" "$temp/releases/builds/1.0.7/Phara.apk"
cmp "$temp/stage/latest.json" "$temp/releases/latest.json"
bash deploy/publish-client-release.sh "$temp/stage" 1.0.7 "$temp/releases"
printf 'tampered' > "$temp/stage/Phara.apk"
if bash deploy/publish-client-release.sh "$temp/stage" 1.0.7 "$temp/releases"; then echo 'tampered accepted'; exit 1; fi
printf 'android' > "$temp/stage/Phara.apk"
node clients/release/manifest.cjs "$temp/stage" 6
if bash deploy/publish-client-release.sh "$temp/stage" 1.0.6 "$temp/releases"; then echo 'rollback accepted'; exit 1; fi
test -f "$temp/releases/builds/1.0.7/Phara.apk"
echo "PASS immutable publication, idempotency, hash tampering, downgrade rejection"
