const {test}=require("node:test");
const assert=require("node:assert/strict");
const {readFileSync}=require("node:fs");
const path=require("node:path");
const root=path.resolve(__dirname,"../..");
const workflow=readFileSync(path.join(root,".github/workflows/native-release-workflow.yml"),"utf8");
const gradle=readFileSync(path.join(root,"clients/android/app/build.gradle"),"utf8");
function job(id,next){const start=workflow.indexOf(`\n  ${id}:\n`),end=workflow.indexOf(`\n  ${next}:\n`,start+1);assert.ok(start>=0&&end>start);return workflow.slice(start,end);}
test("Android build has no production signing environment or credential expressions",()=>{
  const build=job("android-build","android-sign");
  assert.doesNotMatch(build,/environment:|secrets\.|PHARA_ANDROID_KEYSTORE|PHARA_ANDROID_STORE_PASSWORD/);
  assert.match(build,/PHARA_ANDROID_UNSIGNED: '1'/);
  assert.match(build,/git rev-parse HEAD/);assert.match(build,/testReleaseUnitTest assembleRelease/);
  assert.match(build,/app-release-unsigned\.apk/);assert.match(build,/artifact-digest/);assert.match(build,/apk_sha=/);
  assert.match(gradle,/unsignedRelease && hasSigningInputs/);assert.match(gradle,/unsignedRelease \? null : signingConfigs\.release/);
});
test("protected signing uses official tooling, only exact current-run verified artifact, and no build dependencies",()=>{
  const signer=job("android-sign","android-install-acceptance");
  assert.match(signer,/environment:.*workflow_dispatch.*inputs\.rehearsal == true.*signing-rehearsal.*production-android-signing/);
  assert.match(signer,/needs: \[prepare, android-build\]/);
  assert.doesNotMatch(signer,/uses: actions\/checkout|uses: actions\/cache|gradle-8|assembleRelease|npm (?:ci|install)/i);
  assert.match(signer,/\.workflow_run\.id == \$run/);assert.match(signer,/\.workflow_run\.head_sha == \$sha/);
  assert.match(signer,/\.digest == \$digest/);assert.match(signer,/ARTIFACT_DIGEST  \$archive/);
  assert.match(signer,/APK_SHA  \$APK/);assert.match(signer,/APK_SHA  \$input/);
  assert.match(signer,/keytool -exportcert/);assert.match(signer,/ANDROID_CERT_SHA256/);
  assert.match(signer,/apksigner" sign/);assert.match(signer,/apksigner" verify --verbose --print-certs/);
  assert.match(signer,/--ks-pass env:PHARA_ANDROID_STORE_PASSWORD/);
  const step=signer.slice(signer.indexOf("      - id: signed"),signer.indexOf("      - id: upload"));
  assert.equal((signer.match(/secrets\./g)||[]).length,2);assert.equal((step.match(/secrets\./g)||[]).length,2);
  assert.match(step,/umask 077/);assert.match(step,/trap 'rm -f -- "\$keydir\/key.p12"/);assert.match(step,/unset PHARA_ANDROID_STORE_PASSWORD/);
});
test("publish depends on protected signer and verifies its exact APK before release",()=>{
  const publish=job("publish","cleanup-artifacts");
  assert.match(publish,/needs: \[prepare, windows, android-build, android-sign\]/);
  assert.match(publish,/if:.*!\(github\.event_name == 'workflow_dispatch' && inputs\.rehearsal == true\)/);
  assert.match(publish,/needs\.android-sign\.outputs\.artifact_id/);assert.match(publish,/needs\.android-sign\.outputs\.artifact_digest/);
  assert.match(publish,/needs\.android-sign\.outputs\.apk_sha/);
  assert.match(publish,/needs\.windows\.outputs\.artifact_digest/);assert.match(publish,/needs\.windows\.outputs\.installer_sha/);
  assert.match(publish,/attempts\/\$PREPARE_ATTEMPT\/jobs/);
  assert.match(publish,/native-publish-provenance\.py/);
  assert.ok(publish.indexOf("native-publish-provenance.py")<publish.indexOf("gh release create"));
  const provenance=readFileSync(path.join(root,"clients/release/native-publish-provenance.py"),"utf8");
  assert.match(provenance,/digest\(target\)==expected_file/);assert.match(provenance,/digest\(path\)==expected_zip/);
  assert.match(provenance,/SIGNED_UNSIGNED_SHA.*UNSIGNED_FILE_SHA/);
  assert.match(provenance,/PREPARE_CERT_SHA.*ANDROID_CERT_SHA.*CURRENT_CERT_SHA/);
  assert.match(publish,/git\/ref\/heads\/main/);
  assert.match(publish,/git\/ref\/tags\/\$tag/);assert.match(publish,/\.object\.type == "commit" and \.object\.sha == \$sha/);
  assert.match(publish,/--verify-tag/);assert.doesNotMatch(publish,/--target "\$RELEASE_SHA"/);
});

test("VPS image build and credential-bearing deploy use independent hosted jobs",()=>{
  const deploy=readFileSync(path.join(root,".github/workflows/deploy-vps.yml"),"utf8");
  const i=deploy.indexOf("\n  deploy:\n");assert.ok(i>0);
  const cleanup=deploy.indexOf("\n  cleanup-deployment-artifact:\n");assert.ok(cleanup>i);
  const build=deploy.slice(deploy.indexOf("\n  build:\n"),i),protectedJob=deploy.slice(i,cleanup);
  assert.doesNotMatch(deploy.slice(cleanup),/environment:|secrets\./);assert.match(deploy.slice(cleanup),/needs\.deploy\.result == 'success'/);
  assert.doesNotMatch(build,/environment:|secrets\.|VPS_SSH_KEY/);
  assert.match(build,/docker build/);assert.match(build,/artifact-digest/);
  assert.match(protectedJob,/needs: build/);assert.match(protectedJob,/environment: production-deploy/);
  assert.doesNotMatch(protectedJob,/docker build|npm ci|gradle/);
  assert.match(protectedJob,/\.workflow_run\.head_sha == \$sha/);assert.match(protectedJob,/ARTIFACT_DIGEST  \$ARCHIVE/);
  assert.ok(protectedJob.indexOf("BACKUP_SHA  $RUNNER_TEMP")<protectedJob.indexOf("VPS_SSH_KEY:"));
});

test("optional post-deploy artifact retention is bounded and default cleanup stays enabled",()=>{
  const deploy=readFileSync(path.join(root,".github/workflows/deploy-vps.yml"),"utf8");
  const cleanup=deploy.slice(deploy.indexOf("\n  cleanup-deployment-artifact:\n"));
  assert.match(cleanup,/if: \$\{\{ needs\.deploy\.result == 'success' && vars\.PHARA_RETAIN_DEPLOY_ARTIFACT != '1' \}\}/);
  assert.match(deploy,/retention-days: 1\r?\n/);
  assert.match(cleanup,/\.workflow_run\.head_sha == \$sha/);
  assert.match(cleanup,/gh api --method DELETE/);
});
