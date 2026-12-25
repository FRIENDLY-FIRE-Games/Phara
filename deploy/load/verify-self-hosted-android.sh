#!/usr/bin/env bash
# The disposable self-hosted Android image must already contain the exact
# owner-approved SDK package installation and SDKManager-generated license.
# This script only verifies; it never creates/accepts a license or installs SDK.
set -euo pipefail
[[ "${RUNNER_ENVIRONMENT:-}" == self-hosted && "${RUNNER_OS:-}" == Linux ]]
: "${JAVA_HOME_17_X64:?JDK 17 required}" "${ANDROID_HOME:?Android SDK required}"
: "${PHARA_ANDROID_SDK_LICENSE_SHA1:?Owner-approved SDKManager license digest required}"
[[ "$PHARA_ANDROID_SDK_LICENSE_SHA1" =~ ^[a-f0-9]{40}$ ]]
test -x "$JAVA_HOME_17_X64/bin/java"
java_version=$("$JAVA_HOME_17_X64/bin/java" -version 2>&1)
grep -Eq '^(openjdk|java) version "17([.]|")' <<<"$java_version"
test -x "$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager"
grep -Eq '^Pkg.Revision[[:space:]]*=[[:space:]]*22\.0[[:space:]]*$' "$ANDROID_HOME/cmdline-tools/latest/source.properties"
license="$ANDROID_HOME/licenses/android-sdk-license"
test -s "$license"
# Clean image has one actual SDKManager-generated accepted hash. Compare to the
# out-of-band reviewed public digest; never write a synthetic acceptance record.
accepted=$(grep -E '[^[:space:]]' "$license")
test "$accepted" = "$PHARA_ANDROID_SDK_LICENSE_SHA1"
platform="$ANDROID_HOME/platforms/android-36"
grep -Eq '^AndroidVersion.ApiLevel[[:space:]]*=[[:space:]]*36[[:space:]]*$' "$platform/source.properties"
grep -Eq '^Pkg.Revision[[:space:]]*=[[:space:]]*2[[:space:]]*$' "$platform/source.properties"
test -s "$platform/android.jar"
tools="$ANDROID_HOME/build-tools/36.0.0"
grep -Eq '^Pkg.Revision[[:space:]]*=[[:space:]]*36\.0\.0[[:space:]]*$' "$tools/source.properties"
for executable in aapt aapt2 apksigner zipalign; do test -x "$tools/$executable"; done
echo 'PASS preinstalled reviewed Android SDK API 36 r02, build-tools 36.0.0 and Java 17'
