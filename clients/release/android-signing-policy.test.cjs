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
  const deploy=readFileSync(path.join(root,".github/workflows/deploy-vps.yml"),"utf8").replace(/\r\n/g,"\n");
  const i=deploy.indexOf("\n  deploy:\n");assert.ok(i>0);
  const cleanup=deploy.indexOf("\n  cleanup-deployment-artifact:\n");assert.ok(cleanup>i);
  const build=deploy.slice(deploy.indexOf("\n  build:\n"),i),protectedJob=deploy.slice(i,cleanup);
  assert.doesNotMatch(deploy.slice(cleanup),/environment:|secrets\./);assert.match(deploy.slice(cleanup),/needs: \[build, deploy\]/);
  assert.doesNotMatch(build,/environment:|secrets\.|VPS_SSH_KEY/);
  assert.match(build,/docker build/);assert.match(build,/artifact-digest/);
  assert.match(protectedJob,/needs: build/);assert.match(protectedJob,/environment: production-deploy/);
  assert.doesNotMatch(protectedJob,/docker build|npm ci|gradle/);
  assert.match(protectedJob,/\.workflow_run\.head_sha == \$sha/);assert.match(protectedJob,/ARTIFACT_DIGEST  \$ARCHIVE/);
  assert.ok(protectedJob.indexOf("BACKUP_SHA  $RUNNER_TEMP")<protectedJob.indexOf("VPS_SSH_KEY:"));
});

test("post-maintenance 74/13 admits only explicit protected main dispatch; cleanup remains held",()=>{
  const deploy=readFileSync(path.join(root,".github/workflows/deploy-vps.yml"),"utf8").replace(/\r\n/g,"\n");
  const b=deploy.indexOf("\n  build:\n"),d=deploy.indexOf("\n  deploy:\n"),c=deploy.indexOf("\n  cleanup-deployment-artifact:\n");
  assert.ok(b>=0&&d>b&&c>d);
  const build=deploy.slice(b,d),protectedJob=deploy.slice(d,c),cleanup=deploy.slice(c);
  // No push, implicit dispatch, variable, or environment by itself can reach
  // production. The previously held schema has been exactly promoted.
  assert.deepEqual(protectedJob.match(/^    if:.*$/gm),["    if: ${{ github.repository == 'FRIENDLY-FIRE-Games/Phara' && github.ref == 'refs/heads/main' && github.event_name == 'workflow_dispatch' && inputs.same_schema_release == true }}"]);
  assert.deepEqual(cleanup.match(/^    if:.*$/gm),["    if: ${{ false }}"]);
  assert.match(deploy,/same_schema_release:\s*\n[^\n]*\n\s*type: boolean\s*\n\s*required: false\s*\n\s*default: false/);
  assert.match(protectedJob,/environment: production-deploy/);
  const alignment=protectedJob.indexOf("python3 -B -I deploy/test-controller-alignment-74-13.py");
  assert.ok(alignment>=0&&alignment<protectedJob.indexOf("VPS_SSH_KEY:"));
  assert.match(build,/^    if: github\.repository == 'FRIENDLY-FIRE-Games\/Phara' && github\.ref == 'refs\/heads\/main'$/m);
  assert.deepEqual(deploy.slice(deploy.indexOf("\njobs:\n")).match(/^  [\w-]+:$/gm),["  build:","  deploy:","  cleanup-deployment-artifact:"]);
  assert.deepEqual(build.match(/retention-days: \d+/g),["retention-days: 3","retention-days: 3"]);
  assert.match(cleanup,/\.workflow_run\.head_sha == \$sha/);
  assert.match(cleanup,/\.digest == \$digest/);
  assert.match(cleanup,/gh api --method DELETE/);
  assert.match(cleanup,/needs\.build\.outputs\.artifact_id/);
  assert.match(cleanup,/actions: write/);
});

test("transitional main build preserves exact official image and receipt artifacts without credentials",()=>{
  const deploy=readFileSync(path.join(root,".github/workflows/deploy-vps.yml"),"utf8").replace(/\r\n/g,"\n");
  const build=deploy.slice(deploy.indexOf("\n  build:\n"),deploy.indexOf("\n  deploy:\n"));
  const receipt=build.slice(build.indexOf("      - id: maintenance-receipt\n"),build.indexOf("      - id: maintenance-receipt-upload\n"));
  assert.ok(receipt.length>0);
  assert.doesNotMatch(build,/environment:|secrets\.|VPS_SSH_KEY|actions: write|gh api --method DELETE/);
  assert.match(receipt,/steps\.upload\.outputs\.artifact-id/);
  assert.match(receipt,/steps\.upload\.outputs\.artifact-digest/);
  assert.match(receipt,/git\/ref\/heads\/main/);
  assert.match(receipt,/\.workflow_run\.head_sha == \$sha/);
  assert.match(receipt,/\.workflow_run\.head_branch == "main"/);
  assert.match(receipt,/\.digest == \$digest/);
  assert.match(receipt,/\.workflow_run\.id == \$run/);
  assert.match(receipt,/APP_SHA  \$RUNNER_TEMP\/phara-image\.tar\.gz/);
  assert.match(receipt,/BACKUP_SHA  \$RUNNER_TEMP\/phara-backup-image\.tar\.gz/);
  assert.match(receipt,/verify-deploy-images\.py derive/);
  assert.match(receipt,/sha256sum "\$RUNNER_TEMP\/phara-deploy-identities\.json"/);
  assert.match(receipt,/BUILD ONLY/);
  assert.match(build,/name: phara-maintenance-receipt-\$\{\{ github\.run_attempt \}\}/);
  assert.match(build,/path: \$\{\{ runner\.temp \}\}\/phara-deploy-identities\.json/);
});
