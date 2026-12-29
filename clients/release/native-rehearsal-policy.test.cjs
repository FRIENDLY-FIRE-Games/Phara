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
 assert.match(smoke,/require\('\.\/fixture-windows-trust\.cjs'\)\.createFixtureTrust\(cert,certificate\)/);
 assert.match(smoke,/fixtureTrust\.install\(\)/);assert.match(smoke,/function removeFixtureTrust\(\)\{fixtureTrust\?\.remove\(\);\}/);
 assert.match(smoke,/finally\{[\s\S]*?removeFixtureTrust\(\)/);
 const trust=read("clients/desktop/fixture-windows-trust.cjs");
 assert.match(trust,/fixture trust is hosted Windows only/);
 assert.match(trust,/X509Store\]::new\('Root','CurrentUser'\)/);
 assert.match(trust,/const thumb=certificate\.fingerprint\.replaceAll\(':',''\),sha256=certificate\.fingerprint256/);
 assert.match(trust,/certificate\.ca,false/);assert.match(trust,/DNS:localhost, IP Address:127\.0\.0\.1/);
 assert.match(trust,/if\(attempted\|\|present\(\)\)throw/);
 assert.match(trust,/raw\.equals\(certificate\.raw\)/);
 assert.match(trust,/\$store\.Add\(\$certificate\)/);
 assert.match(trust,/\$store\.Remove\(\$matches\[0\]\)/);
 assert.match(trust,/ReadWrite, OpenExistingOnly/);assert.match(trust,/GetCertContentType\(\$der\)/);
 assert.match(trust,/PHARA_FIXTURE_CERT_DER/);assert.match(trust,/GITHUB_ACTIONS/);
 assert.match(trust,/if\(result==='preexisting'\)\{attempted=false/);
 assert.doesNotMatch(trust,/certutil\.exe|RunAs|\bForce\b/);
 assert.match(trust,/if\(present\(\)\)throw Error\('fixture certificate remains after cleanup'\)/);
 assert.doesNotMatch(trust,/LocalMachine|CERT_SYSTEM_STORE_LOCAL_MACHINE|ignore-certificate-errors|NODE_TLS_REJECT_UNAUTHORIZED/);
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

test("native acceptance fixture edits trigger release catalog policy and mocked current-user trust tests",()=>{
 const trigger=workflow.slice(workflow.indexOf("  pull_request:"),workflow.indexOf("concurrency:"));
 for(const fixture of ["clients/desktop/api-only-smoke.cjs","clients/desktop/fixture-windows-trust.cjs","clients/desktop/fixture-windows-trust.test.cjs","clients/android/rehearsal-device-smoke.py","clients/android/rehearsal-emulator.sh"]) assert.ok(trigger.includes("'"+fixture+"'"),fixture);
 assert.match(job("test-catalog","prepare"),/node --test[^\n]*clients\/desktop\/fixture-windows-trust\.test\.cjs/);
});

test("PR-only bundled Android acceptance preserves exact ordinary TLS and fails closed before unsupported APEX trust",()=>{
 const pr=read(".github/workflows/android-bundled-rehearsal-ci.yml"),script=read("clients/android/rehearsal-pr.sh"),emulator=read("clients/android/rehearsal-emulator.sh"),device=read("clients/android/rehearsal-device-smoke.py");
 assert.match(pr,/pull_request:\s*\n\s*branches: \[main\]/); assert.match(pr,/runs-on: ubuntu-24\.04/); assert.match(pr,/contents: read/); assert.match(pr,/persist-credentials: false/); assert.doesNotMatch(pr,/environment:|secrets\.|pull_request_target|workflow_dispatch|contents: write/);
 assert.match(script,/test "\$\{GITHUB_EVENT_NAME:-\}" = pull_request/);assert.match(script,/PHARA_ANDROID_UNSIGNED=1/);assert.match(script,/testReleaseUnitTest assembleRelease/);assert.match(script,/openssl rand -hex 24/);assert.match(script,/keytool -genkeypair/);assert.match(script,/rm -- "\$work\/key\.p12"/);assert.match(script,/packaged UI asset hash mismatch/);assert.match(script,/bash clients\/android\/rehearsal-emulator\.sh "\$apk"/);assert.doesNotMatch(script,/secrets\.|git push|gh release|network_security_config|debug-overrides|PHARA_BUNDLED_UI_RELEASE/);
 assert.match(emulator,/system-images;android-35;google_apis;x86_64/);assert.match(emulator,/base=\/apex\/com\.android\.conscrypt; d="\$base\/cacerts"/);assert.match(emulator,/nonempty\) echo 'BLOCKED:[^\n]+return 1/);assert.match(emulator,/\*\) echo 'BLOCKED:[^\n]+return 1/);
 assert.ok(emulator.indexOf("\nrequire_system_ca_path\n# The test CA enters")<emulator.indexOf('adb -s "$serial" root;'));
 assert.match(emulator,/reboot;boot;check_emulator\nrequire_system_ca_path\nadb -s "\$serial" root/);assert.match(emulator,/reboot;boot;check_emulator\nrequire_system_ca_path\nadb -s "\$serial" shell "test -f/);
 assert.doesNotMatch(emulator,/setenforce|system\.certs\.enabled|mount --bind|nsenter|ignore-certificate-errors|NODE_TLS_REJECT_UNAUTHORIZED/);
 assert.match(device,/getprop", "ro\.build\.version\.sdk"\) != "35"/);assert.match(device,/verify_guest_reverse\(name,port\)/);assert.match(device,/wait_probe_dispatch\(name,baseline\)/);
});
