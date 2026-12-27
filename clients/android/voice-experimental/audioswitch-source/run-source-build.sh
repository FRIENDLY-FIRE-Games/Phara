#!/usr/bin/env bash
# This script is invoked only by the dedicated GitHub-hosted experimental job.
set -euo pipefail
[[ ${RUNNER_ENVIRONMENT:-} == github-hosted && ${GITHUB_ACTIONS:-} == true ]]
root=$(cd -- "$(dirname -- "$0")" && pwd -P)
: "${RUNNER_TEMP:?}" "${JAVA_HOME_11_X64:?}" "${ANDROID_HOME:?}" "${GITHUB_OUTPUT:?}" "${GITHUB_ENV:?}"
version=039a35aefab7747c557242fa216c9ea11743b604
source="$RUNNER_TEMP/voice-audioswitch-upstream"
repro="$RUNNER_TEMP/voice-audioswitch-repro"
review="$RUNNER_TEMP/voice-review/source"
repo="$RUNNER_TEMP/reviewed-audioswitch-maven"
mkdir -- "$source" "$repro"
mkdir -p -- "$review"
git -C "$source" init -q
# Public exact commit only. No checkout, upstream wrapper, build script or hooks.
git -C "$source" -c credential.helper= -c http.followRedirects=false -c protocol.file.allow=never -c protocol.ext.allow=never fetch --depth=1 --no-tags https://github.com/davidliu/audioswitch.git "$version"
test "$(git -C "$source" rev-parse FETCH_HEAD)" = "$version"
export JAVA_HOME="$JAVA_HOME_11_X64"
export PATH="$JAVA_HOME/bin:$PATH"
export GRADLE_USER_HOME="$RUNNER_TEMP/voice-audioswitch-gradle-home"
gradle="$RUNNER_TEMP/gradle-7.6.1/bin/gradle"
[[ -x "$gradle" ]]
python3 "$root/source-build.py" toolchain "$JAVA_HOME" "$ANDROID_HOME" "$review/toolchain.reviewed.sha256"
first="$repro/project-first"
second="$repro/project-second"
python3 "$root/source-build.py" stage "$source" "$first"
args=(--no-daemon --no-build-cache -PpharaAudioSource=true)
copy_review() {
  mkdir -p -- "$review/gradle"
  cp -- "$first/gradle/verification-metadata.xml" "$review/gradle/verification-metadata.xml"
  cp -- "$first/gradle.lockfile" "$review/gradle.lockfile"
  test ! -e "$first/gradle/verification-keyring.keys" && test ! -e "$first/gradle/verification-keyring.gpg"
}
if [[ ! -e "$first/gradle/verification-metadata.xml" && ! -e "$first/gradle.lockfile" && ! -e "$first/toolchain.reviewed.sha256" ]]; then
  "$gradle" "${args[@]}" -p "$first" -PpharaAudioReviewOnly=true --write-verification-metadata sha256,sha512 --write-locks pharaDependencyInventory
  test -s "$first/gradle/verification-metadata.xml" && test -s "$first/gradle.lockfile"
  python3 "$root/source-build.py" verify-metadata "$first/gradle/verification-metadata.xml"
  copy_review
  echo 'review=true' >> "$GITHUB_OUTPUT"
  echo 'ready=false' >> "$GITHUB_OUTPUT"
  echo '::notice::Source-only toolchain/dependency inventory prepared; independent review required before compilation'
  exit 0
fi
# Partial review was already rejected by stage; compare toolchain exact, never generate locks in build mode.
cmp -- "$first/toolchain.reviewed.sha256" "$review/toolchain.reviewed.sha256"
# The first real strict build identified an exact detached AGP lint tool missing
# from the reviewed inventory. Generate only an additive candidate in the staged
# copy, never regenerate approved inputs or build with unreviewed new dependencies.
if ! grep -Fq 'artifact name="lint-gradle-30.4.1.jar"' "$first/gradle/verification-metadata.xml"; then
  echo "bf3aecbf39a05fb44b12d362ad08e404feda1c6147b23e0c3cb840d5d98b5f08  $first/gradle/verification-metadata.xml" | sha256sum --check
  echo "3cb448a05302d7810eee14f2b3d59728393048b6cdaeb05c2a58263fd4e95a60  $first/gradle.lockfile" | sha256sum --check
  "$gradle" "${args[@]}" -p "$first" -PpharaAudioReviewOnly=true --write-verification-metadata sha256,sha512 --write-locks pharaDependencyInventory
  python3 "$root/source-build.py" verify-lint-supplement "$root/gradle/verification-metadata.xml" "$first/gradle/verification-metadata.xml" "$root/gradle.lockfile" "$first/gradle.lockfile"
  copy_review
  echo 'review=true' >> "$GITHUB_OUTPUT"
  echo 'ready=false' >> "$GITHUB_OUTPUT"
  echo '::notice::Exact AGP detached lint supplement requires independent review; no source or SDK compilation performed'
  exit 0
fi
"$gradle" "${args[@]}" -p "$first" --dependency-verification strict pharaDependencyInventory
python3 "$root/source-build.py" stage "$source" "$second"
# Independent project trees and local Gradle homes; only copy the reviewed resolved input cache.
second_home="$RUNNER_TEMP/voice-audioswitch-gradle-home-second"
test ! -e "$second_home"
cp -a -- "$GRADLE_USER_HOME" "$second_home"
for project in "$first" "$second"; do
  if [[ "$project" == "$second" ]]; then export GRADLE_USER_HOME="$second_home"; fi
  "$gradle" "${args[@]}" --offline --dependency-verification strict --rerun-tasks -p "$project" assembleRelease
  cmp -- "$project/gradle/verification-metadata.xml" "$root/gradle/verification-metadata.xml"
  cmp -- "$project/gradle.lockfile" "$root/gradle.lockfile"
done
python3 "$root/source-build.py" package \
  "$first/build/outputs/aar/phara-audioswitch-source-release.aar" \
  "$second/build/outputs/aar/phara-audioswitch-source-release.aar" \
  "$first/LICENSE.txt" "$repo" "$review/audioswitch.reviewed.sha256"
echo "PHARA_AUDIO_REPO=$repo" >> "$GITHUB_ENV"
echo 'ready=true' >> "$GITHUB_OUTPUT"
if [[ -s "$root/../audioswitch.reviewed.sha256" ]]; then
  cmp -- "$root/../audioswitch.reviewed.sha256" "$review/audioswitch.reviewed.sha256"
  echo 'artifact_reviewed=true' >> "$GITHUB_OUTPUT"
else
  echo 'artifact_reviewed=false' >> "$GITHUB_OUTPUT"
  echo 'review=true' >> "$GITHUB_OUTPUT"
  echo '::notice::Two source builds reproduced; candidate AAR/POM pins need independent review'
fi
