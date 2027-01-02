const {test}=require("node:test");
const assert=require("node:assert/strict");
const fs=require("node:fs"),path=require("node:path");
const root=path.resolve(__dirname,"../.."),read=relative=>fs.readFileSync(path.join(root,relative),"utf8");
const workflow=read(".github/workflows/native-release-workflow.yml");
const job=(id,next)=>{const a=workflow.indexOf(`\n  ${id}:\n`),b=workflow.indexOf(`\n  ${next}:\n`,a+1);assert.ok(a>=0&&b>a);return workflow.slice(a,b);};
test("explicit bundled rehearsal cannot activate production mode or publication",()=>{
 assert.match(workflow,/rehearsal_bundled_ui:[\s\S]*?default: false/);
 const prepare=job("prepare","windows");
 assert.match(prepare,/REHEARSAL_BUNDLED.*inputs\.rehearsal_bundled_ui == true/);
 assert.match(prepare,/REHEARSAL_BUNDLED" == true && "\$REHEARSAL" != true/);
 assert.match(prepare,/if \[\[ "\$REHEARSAL" == true \]\]; then[\s\S]*?BUNDLED_UI=0[\s\S]*?openssl genpkey[\s\S]*?BUNDLED_UI=1; acceptance=true/);
 assert.match(prepare,/release_public_key=%s/);
 assert.match(prepare,/if \[\[ "\$REHEARSAL" == true \]\]; then required=true; else required=\$\(node clients\/release\/change-gate\.cjs\)/);
 assert.match(job("publish","cleanup-artifacts"),/if: \$\{\{ needs\.prepare\.outputs\.release_required == 'true' && !\(github\.event_name == 'workflow_dispatch' && inputs\.rehearsal == true\) \}\}/);
 assert.match(job("windows","android-build"),/PHARA_RELEASE_PUBLIC_KEY: \$\{\{ needs\.prepare\.outputs\.release_public_key \}\}/);
 assert.match(job("android-build","android-sign"),/PHARA_RELEASE_PUBLIC_KEY: \$\{\{ needs\.prepare\.outputs\.release_public_key \}\}/);
});
test("rehearsal signer has no production credential references and emits verified test certificate",()=>{
 const signer=job("android-sign","android-install-acceptance");
 const stable=signer.slice(signer.indexOf("      - id: signed"),signer.indexOf("      - id: rehearsal_signed"));
 const rehearsal=signer.slice(signer.indexOf("      - id: rehearsal_signed"),signer.indexOf("      - id: upload"));
 assert.match(stable,/if: \$\{\{ !\(github\.event_name == 'workflow_dispatch' && inputs\.rehearsal == true\) \}\}/);
 assert.match(rehearsal,/if: \$\{\{ github\.event_name == 'workflow_dispatch' && inputs\.rehearsal == true \}\}/);
 assert.doesNotMatch(rehearsal,/secrets\.|PHARA_ANDROID_KEYSTORE|PHARA_ANDROID_STORE_PASSWORD/);
 assert.match(rehearsal,/openssl rand -hex 24/);assert.match(rehearsal,/keytool -genkeypair/);assert.match(rehearsal,/cert_sha=%s/);
 assert.match(rehearsal,/Signer #1 certificate SHA-256 digest/);
});
test("installed acceptance is hosted-only and verifies exact artifact, profile and isolated device",()=>{
 const win=job("windows","android-build"),android=job("android-install-acceptance","publish");
 assert.match(win,/if: needs\.prepare\.outputs\.acceptance == 'true'/);assert.match(win,/RUNNER_ENVIRONMENT -ne 'github-hosted'/);
 assert.match(win,/Start-Process -FilePath \$installer/);assert.match(win,/installed ASAR differs from exact build/);
 assert.match(win,/PHARA_SMOKE_PACKAGED_PATH = \$exe/);
 assert.match(android,/runs-on: ubuntu-24\.04/);assert.doesNotMatch(android,/environment:|secrets\./);
 assert.match(android,/needs\.android-sign\.outputs\.artifact_id/);assert.match(android,/needs\.android-sign\.outputs\.cert_sha/);
 assert.match(android,/sdkVersion:'28'/);assert.match(android,/rehearsal-emulator\.sh/);
 const smoke=read("clients/desktop/api-only-smoke.cjs"),emulator=read("clients/android/rehearsal-emulator.sh"),device=read("clients/android/rehearsal-device-smoke.py");
 assert.match(smoke,/packaged acceptance is hosted Windows only/);assert.match(smoke,/app must use disposable profile/);
 assert.match(smoke,/require\('\.\/fixture-windows-trust\.cjs'\)\.createFixtureLaunch\(cert,key,certificate/);
 assert.match(smoke,/args:\[\.\.\.fixtureLaunch\.args\],env:launchEnv/);
 assert.match(smoke,/chromiumAllowed:true,chromiumDenied:true,nodeAllowed:true,nodeDenied:true/);
 assert.match(smoke,/negativeRequests,0/);
 const trust=read("clients/desktop/fixture-windows-trust.cjs"),packaging=read("clients/desktop/package.json"),main=read("clients/desktop/main.cjs");
 assert.match(trust,/fixture TLS launch is hosted Windows only/);
 assert.match(trust,/certificate\.ca,false/);assert.match(trust,/DNS:localhost, IP Address:127\.0\.0\.1/);
 assert.match(trust,/raw\.equals\(certificate\.raw\)/);
 assert.match(trust,/createPublicKey\(createPrivateKey/);
 assert.match(trust,/createHash\('sha256'\)\.update\(spki\)\.digest\('base64'\)/);
 assert.match(trust,/--user-data-dir=\$\{profile\}/);assert.match(trust,/--ignore-certificate-errors-spki-list=\$\{pin\}/);
 assert.match(trust,/initial synthetic profile must be empty/);assert.match(trust,/GITHUB_ACTIONS/);
 assert.match(trust,/tls\.getCACertificates\('default'\)/);assert.match(trust,/tls\.setDefaultCACertificates\(\[\.\.\.list,rootPem\]\)/);
 assert.match(smoke,/app\.evaluate\(require\('\.\/fixture-windows-trust\.cjs'\)\.admitFixtureNodeCA/);assert.match(smoke,/await verifyPackagedTLS\(\);/);
 assert.doesNotMatch(trust,/X509Store|certutil|LocalMachine|CERT_SYSTEM_STORE_LOCAL_MACHINE/);
 assert.doesNotMatch(trust,/--ignore-certificate-errors(?:['"\`\s=]|$)|NODE_TLS_REJECT_UNAUTHORIZED\s*=(?!=)/);
 assert.doesNotMatch(packaging,/fixture-windows-trust|api-only-smoke/);
 assert.doesNotMatch(main,/ignore-certificate-errors|fixture-windows-trust|NODE_TLS_REJECT_UNAUTHORIZED|setDefaultCACertificates/);
 assert.match(emulator,/test -r \/dev\/kvm && test -w \/dev\/kvm/);assert.match(emulator,/ro\.kernel\.qemu/);assert.match(emulator,/test "\$\(adb devices/);assert.match(emulator,/installed\.apk/);
 assert.match(device,/hosted rehearsal only/);assert.match(device,/cross-port cookie leakage/);assert.match(device,/remote UI asset was fetched/);assert.match(device,/isolated remembered session after relaunch/);
 const cleanup=job("cleanup-artifacts","prune-releases");assert.match(cleanup,/needs\.android-install-acceptance\.result == 'success'/);
});

test("hosted KVM access is exact-device, uid-scoped and restored; installer waits only on its own bounded handle",()=>{
 const emulator=read("clients/android/rehearsal-emulator.sh"),win=job("windows","android-build");
 assert.ok(emulator.indexOf('test "${RUNNER_ENVIRONMENT:-}" = github-hosted')<emulator.indexOf('sudo -n setfacl'));
 assert.match(emulator,/! -c \/dev\/kvm \|\| -L \/dev\/kvm.*!= a:e8/);
 assert.match(emulator,/kvm_identity=\$\(stat -c '%d:%i:%t:%T' \/dev\/kvm\)/);
 assert.match(emulator,/\[\[ "\$mask" =~ \^rw\[x-\]\$ \]\]/);
 assert.match(emulator,/setfacl --no-mask -m "u:\$uid:rw-,m::\$mask" -- \/dev\/kvm/);
 assert.match(emulator,/setfacl --restore="\$work\/kvm\.acl"/);
 assert.match(emulator,/cmp -s "\$work\/kvm\.acl" "\$work\/kvm\.restored\.acl"/);
 assert.match(emulator,/emulator -accel-check/);
 assert.doesNotMatch(emulator,/chmod .*\/dev\/kvm|setfacl.*o::|emulator .* -no-accel/);
 assert.match(win,/\$process\.WaitForExit\(120000\)/);
 assert.doesNotMatch(win,/Start-Process -FilePath \$installer[^\n]*-Wait/);
});

test("native acceptance fixture edits trigger release catalog policy and mocked scoped TLS launch tests",()=>{
 const trigger=workflow.slice(workflow.indexOf("  pull_request:"),workflow.indexOf("concurrency:"));
 for(const fixture of ["clients/desktop/api-only-smoke.cjs","clients/desktop/fixture-windows-trust.cjs","clients/desktop/fixture-windows-trust.test.cjs","clients/android/rehearsal-device-smoke.py","clients/android/rehearsal-emulator.sh"]) assert.ok(trigger.includes("'"+fixture+"'"),fixture);
 assert.match(job("test-catalog","prepare"),/node --test[^\n]*clients\/desktop\/fixture-windows-trust\.test\.cjs/);
});


test("owner tag handoff is an early read-only summary, never a creation or rehearsal action",()=>{
 const prepare=job("prepare","windows"),publish=job("publish","cleanup-artifacts");
 const handoff=prepare.slice(prepare.indexOf("      - name: Report exact owner-created release tag required"));
 assert.match(handoff,/if: steps\.gate\.outputs\.required == 'true' && !\(github\.event_name == 'workflow_dispatch' && inputs\.rehearsal == true\)/);
 assert.match(handoff,/RELEASE_SHA: \$\{\{ steps\.version\.outputs\.sha \}\}/);
 assert.match(handoff,/PHARA_VERSION: \$\{\{ steps\.version\.outputs\.version \}\}/);
 assert.match(handoff,/>> "\$GITHUB_STEP_SUMMARY"/);
 assert.doesNotMatch(handoff,/gh api|git tag|git push|gh release|secrets\.|contents: write/);
 assert.match(publish,/Only the owner can create release tags; CI must never create or move them/);
 assert.match(publish,/gh api --method GET "repos\/\$GITHUB_REPOSITORY\/git\/ref\/tags\/\$tag"/);
 assert.match(publish,/--verify-tag/);
});


test("separate immutable mirror is retryable without signing, publication or write authority",()=>{
 const publish=job("publish","mirror"),mirror=job("mirror","cleanup-artifacts"),cleanup=job("cleanup-artifacts","prune-releases"),prune=workflow.slice(workflow.indexOf("\n  prune-releases:\n"));
 assert.match(publish,/PHARA_RELEASE_SIGNING_KEY/);assert.doesNotMatch(publish,/VPS_SSH_KEY|Publish authenticated update mirror over existing VPS SSH/);
 assert.match(mirror,/needs: \[prepare, android-sign, publish\]/);assert.match(mirror,/needs\.publish\.result == 'success'/);assert.match(mirror,/environment: production-release-publish/);assert.match(mirror,/contents: read/);assert.match(mirror,/timeout-minutes: 60/);
 assert.doesNotMatch(mirror,/contents: write|PHARA_RELEASE_SIGNING_KEY|gh release create|git push|git tag/);assert.match(mirror,/mirror-assets\.cjs release/);assert.match(mirror,/StrictHostKeyChecking=yes/);
 assert.match(cleanup,/needs\.mirror\.result == 'success'/);assert.match(prune,/needs\.mirror\.result == 'success'/);
});
