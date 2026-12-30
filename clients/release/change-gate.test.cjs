"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict");
const {createHash,generateKeyPairSync,sign}=require("node:crypto");
const {readFileSync,mkdtempSync,writeFileSync,mkdirSync,renameSync,rmSync}=require("node:fs");
const {execFileSync}=require("node:child_process");
const path=require("node:path"),os=require("node:os");
const {signedPayload}=require("./manifest.cjs");
const {encodeBlocks,deltaPayload}=require("../desktop/delta-blockmap.cjs");
const {modeOf,notes,changesServerOnly,decision}=require("./change-gate.cjs");
const {selectPrunable}=require("./retention.cjs");
const {privateKey,publicKey}=generateKeyPairSync("rsa",{modulusLength:2048});
const key=publicKey.export({format:"der",type:"spki"}).toString("base64");
const sha="b".repeat(40),previous="a".repeat(40),cert="c".repeat(64),repo="FRIENDLY-FIRE-Games/Phara",tag="v1.0.301";
const hash=b=>createHash("sha256").update(b).digest("hex");
const raw=(file,status="M",oldMode="100644",newMode="100644")=>Buffer.from(`:${oldMode} ${newMode} 1234567 abcdef0 ${status}\0${file}\0`);
function fixture(){
 const inputs={event:"workflow_run",sha,repo,repoId:"1480755663",key,mode:"0",cert},catalog={},sumLines=[],files=new Map(),assets=[];
 const asset=(name,bytes)=>{const a={id:assets.length+1,name,size:bytes.length,state:"uploaded",digest:`sha256:${hash(bytes)}`};assets.push(a);files.set(a.id,bytes);};
 for(const [platform,name] of [["windows","Phara-Setup.exe"],["android","Phara.apk"]]){
  const bytes=Buffer.from(platform),r={platform,version:tag.slice(1),build:301,size:bytes.length,sha256:hash(bytes)};
  r.signature=sign("sha256",Buffer.from(signedPayload(r)),privateKey).toString("base64");catalog[platform]=r;asset(name,bytes);sumLines.push(`${r.sha256}  ${name}`);
 }
 const catalogBytes=Buffer.from(JSON.stringify(catalog,null,2)+"\n");asset("latest.json",catalogBytes);sumLines.push(`${hash(catalogBytes)}  latest.json`);asset("SHA256SUMS",Buffer.from(sumLines.join("\n")+"\n"));
 const latest={id:4,tag_name:tag,draft:false,prerelease:false,immutable:true,name:"Phara 1.0.301",author:{login:"github-actions[bot]"},published_at:"2026-12-27T00:00:00Z",body:notes(previous,"0",key,cert),assets};
 const ref={ref:`refs/tags/${tag}`,object:{type:"commit",sha:previous}};
 const run={id:1,head_sha:previous,head_branch:"main",head_repository:{full_name:repo,id:1480755663},repository:{full_name:repo,id:1480755663},path:".github/workflows/native-release-workflow.yml",event:"workflow_run",status:"completed",conclusion:"success",run_number:3,run_attempt:1};
 const jobs=[{name:"publish",conclusion:"success",steps:[{name:"Sign release manifest and publish GitHub Release",conclusion:"success"},{name:"Publish authenticated update mirror over existing VPS SSH",conclusion:"success"}]}];
 const io={publicRepo:()=>true,main:()=>sha,head:()=>sha,latest:()=>structuredClone(latest),releases:()=>[structuredClone(latest)],tag:()=>ref,ancestor:()=>true,diff:()=>raw("deploy/backup.py"),download:id=>files.get(id),runs:()=>[run],jobs:()=>jobs};
 return {inputs,io,latest,ref,run,jobs,files};
}
test("server-only backup/storage and docs/tests skip; client/API/unknown always build",()=>{
 for(const p of ["deploy/backup.py","deploy/systemd/phara-messenger-backup.timer","internal/auth/upload_space_linux.go","internal/auth/mail.go","README.md","docs/setup.md","cmd/phara/tasks_test.go"]){const {inputs,io}=fixture();io.diff=()=>raw(p);assert.equal(decision(inputs,io),false,p);}
 for(const p of ["web/src/app.css","web/src/phara-icon.svg","web/package-lock.json","clients/android/app/build.gradle","clients/desktop/main.cjs","go.mod","go.sum",".github/workflows/deploy-vps.yml","cmd/phara/http.go","internal/auth/http.go","internal/auth/upload_space.go","internal/auth/client_releases.go","internal/messenger/voice_http.go","cmd/phara/migrations/067.sql","docs/native-api.md","deploy/publish-client-release.sh","deploy/vps.sh","deploy/load/package-lock.json","unknown.md"]){const {inputs,io}=fixture();io.diff=()=>raw(p);assert.equal(decision(inputs,io),true,p);}
 assert.equal(changesServerOnly(Buffer.concat([raw("README.md"),raw("web/src/app.css")])),false);
 assert.equal(changesServerOnly(raw("docs/new.md","A","000000","100644")),true);
 assert.equal(changesServerOnly(raw("docs/removed.md","D","100644","000000")),true);
 assert.equal(changesServerOnly(Buffer.concat([raw("docs/removed.md","D","100644","000000"),raw("docs/new.md","A","000000","100644")])),false);
 assert.equal(changesServerOnly(raw("docs/new.md","T","100644","100755")),false);
 assert.equal(changesServerOnly(raw("docs/new.md","M","100644","120000")),false);
 assert.equal(changesServerOnly(Buffer.from(":100644 100644 a b R100\0docs/old.md\0docs/new.md\0")),false);
 assert.equal(changesServerOnly(Buffer.from("invalid")),false);
});
test("only reviewed server-delivered messenger UI paths skip in explicit legacy mode",()=>{
 const paths=["deploy/load/messenger-voice-ui.mjs","web/messenger-voice-h.test.mjs","web/src/messenger/app.ts","web/src/messenger/index.html","web/src/messenger/messenger.css","web/src/messenger/voice-client.ts","web/src/messenger/voice-panel.css","web/src/messenger/voice-panel.ts","web/src/messenger/voice-shell.ts"];
 const diff=Buffer.concat(paths.map(p=>raw(p)));
 assert.equal(changesServerOnly(diff,"0"),true);assert.equal(changesServerOnly(diff,"1"),false);assert.equal(changesServerOnly(diff,undefined),false);assert.equal(changesServerOnly(diff,"unknown"),false);
 const f=fixture();f.io.diff=()=>diff;assert.equal(decision(f.inputs,f.io),false);
 f.latest.body=notes(previous,"1",key,cert);assert.equal(decision({...f.inputs,mode:"1"},f.io),true);f.latest.body=notes(previous,"0",key,cert);
 for(const mode of [undefined,"","2","false"])assert.equal(decision({...f.inputs,mode},f.io),true);
 for(const p of ["web/src/phara-icon.svg","web/stage-native-ui.mjs","web/package.json","web/package-lock.json","web/src/client-updates.ts","web/src/messenger/new-module.ts","clients/desktop/main.cjs","clients/android/app/build.gradle","clients/release/change-gate.cjs",".github/workflows/native-release-workflow.yml"]){f.io.diff=()=>Buffer.concat([diff,raw(p)]);assert.equal(decision(f.inputs,f.io),true,p);}
 assert.equal(changesServerOnly(raw(paths[0],"M","100644","100755"),"0"),false);
 assert.equal(changesServerOnly(raw(paths[0],"A","000000","100644"),"0"),false);assert.equal(changesServerOnly(raw(paths[0],"D","100644","000000"),"0"),false);
 assert.equal(changesServerOnly(Buffer.from(":100644 100644 a b R100\0"+paths[0]+"\0"+paths[1]+"\0"),"0"),false);
});
test("real git merge compares complete deployed tree, not the last parent; rename cannot skip",()=>{
 const dir=mkdtempSync(path.join(os.tmpdir(),"phara-release-gate-"));
 try{
  const git=(...args)=>execFileSync("git",["-C",dir,...args],{stdio:["ignore","pipe","ignore"]});
  git("init","-b","main");git("config","user.name","Fixture");git("config","user.email","fixture@example.test");git("config","commit.gpgsign","false");
  mkdirSync(path.join(dir,"docs"));mkdirSync(path.join(dir,"web"));writeFileSync(path.join(dir,"docs/old.md"),"same contents\n");writeFileSync(path.join(dir,"web/app.js"),"old\n");git("add",".");git("commit","-m","base");const base=git("rev-parse","HEAD").toString().trim();
  git("checkout","-b","topic");writeFileSync(path.join(dir,"web/app.js"),"new\n");git("commit","-am","client change");git("checkout","main");writeFileSync(path.join(dir,"README.md"),"server docs\n");git("add",".");git("commit","-m","docs only");const docs=git("rev-parse","HEAD").toString().trim();
  const diff=(a,b)=>git("diff","--raw","-z","--find-renames","--no-ext-diff",a,b,"--");assert.equal(changesServerOnly(diff(base,docs)),true);
  git("merge","--no-ff","topic","-m","merge topic");assert.equal(changesServerOnly(diff(base,"HEAD")),false);
  const merged=git("rev-parse","HEAD").toString().trim();renameSync(path.join(dir,"docs/old.md"),path.join(dir,"docs/new.md"));git("add","-A");git("commit","-m","rename");assert.equal(changesServerOnly(diff(merged,"HEAD")),false);
  assert.equal(changesServerOnly(diff("HEAD","HEAD")),true);
 }finally{rmSync(dir,{recursive:true,force:true});}
});
test("manual and rehearsal always build, invalid mode or mode transition never skip",()=>{
 for(const event of ["workflow_dispatch","pull_request"]){const {inputs}=fixture();assert.equal(decision({...inputs,event},{}),true);}
 assert.equal(modeOf(undefined),"0");assert.equal(modeOf(""),"0");assert.throws(()=>modeOf("true"));
 const {inputs,io,latest}=fixture();assert.equal(decision({...inputs,mode:"1"},io),true);assert.equal(decision({...inputs,mode:"unknown"},io),true);
 latest.body=notes(previous,"1",key,cert);assert.equal(decision({...inputs,mode:"1"},io),false);assert.equal(decision(inputs,io),true);
});
test("missing prior release, unsigned/forged metadata, invalid tag, stale main or ancestry never skip",()=>{
 const mutations=[f=>f.io.latest=()=>null,f=>f.latest.body=`Windows and Android packages for the successfully deployed web commit ${previous}.`,f=>f.latest.name="manual",f=>f.latest.author.login="owner",f=>f.latest.draft=true,f=>f.latest.prerelease=true,f=>f.latest.immutable=false,f=>delete f.latest.immutable,f=>f.latest.immutable="true",f=>f.latest.assets.pop(),f=>f.latest.assets[0].digest=undefined,f=>f.latest.assets[0].size=99,f=>f.latest.assets[2].digest="sha256:"+"d".repeat(64),f=>f.ref.object.sha=sha,f=>f.ref.object.type="tag",f=>f.io.ancestor=()=>false,f=>f.io.publicRepo=()=>false,f=>f.inputs.repoId="1480755664",f=>delete f.inputs.repoId,f=>f.io.head=()=>previous,f=>f.io.main=()=>previous,f=>f.inputs.cert="",f=>f.inputs.cert="d".repeat(64),f=>f.inputs.key="invalid",f=>f.io.download=()=>Buffer.from("bad"),f=>f.io.releases=()=>[],f=>f.io.releases=()=>[{...f.latest,assets:[]}],f=>f.io.releases=()=>[{...f.latest,immutable:false}],f=>f.io.releases=()=>[f.latest,{...f.latest,id:5,tag_name:"v1.0.401"}],f=>{f.io.latest=()=>{throw Error("offline")}},f=>{let count=0;f.io.latest=()=>++count===1?structuredClone(f.latest):{...f.latest,id:5}},f=>{let count=0;f.io.latest=()=>++count===1?structuredClone(f.latest):{...f.latest,immutable:false}}];
 for(const mutate of mutations){const f=fixture();mutate(f);assert.equal(decision(f.inputs,f.io),true,mutate.toString());}
});
test("partial publish or mirror failure, wrong workflow source/build/attempt, or ambiguous job never skip",()=>{
 for(const mutate of [f=>f.io.runs=()=>[],f=>f.run.head_sha=sha,f=>f.run.head_repository.id=1,f=>delete f.run.head_repository.id,f=>f.run.repository.id=1,f=>f.run.run_attempt=2,f=>f.run.event="pull_request",f=>f.run.conclusion="failure",f=>f.jobs[0].steps[1].conclusion="failure",f=>f.jobs[0].conclusion="skipped",f=>f.io.jobs=()=>[],f=>f.io.jobs=()=>[...f.jobs,...f.jobs]]){const f=fixture();mutate(f);assert.equal(decision(f.inputs,f.io),true,mutate.toString());}
});
test("split mirror retry preserves exact original publication and requires exact successful mirror receipt",()=>{
 const f=fixture();f.run.run_attempt=2;const publication=[{name:"publish",conclusion:"success",steps:[{name:"Sign release manifest and publish GitHub Release",conclusion:"success"}]}],mirror=[{name:"mirror",conclusion:"success",steps:[{name:"Download and authenticate published release assets",conclusion:"success"},{name:"Publish authenticated update mirror over existing VPS SSH",conclusion:"success"}]}];
 f.io.jobs=(id,attempt)=>{assert.equal(id,1);return attempt===1?publication:mirror;};assert.equal(decision(f.inputs,f.io),false);
 mirror[0].steps[0].conclusion="failure";assert.equal(decision(f.inputs,f.io),true);mirror[0].steps[0].conclusion="success";
 publication[0].conclusion="failure";assert.equal(decision(f.inputs,f.io),true);publication[0].conclusion="success";
 mirror.push(structuredClone(mirror[0]));assert.equal(decision(f.inputs,f.io),true);mirror.pop();
 f.io.jobs=(id,attempt)=>attempt===1?publication:[];assert.equal(decision(f.inputs,f.io),true);
 f.run.run_attempt=1;f.io.jobs=()=>[...publication,...mirror];assert.equal(decision(f.inputs,f.io),false);
});
test("optional signed Windows delta shares publisher shape and 16KiB bound; invalid delta or unknown assets cannot skip",()=>{
 function deltaFixture(){
  const f=fixture(),catalogAsset=f.latest.assets.find(a=>a.name==="latest.json"),sumsAsset=f.latest.assets.find(a=>a.name==="SHA256SUMS");
  const catalog=JSON.parse(f.files.get(catalogAsset.id)),r=catalog.windows,map=encodeBlocks([{length:r.size,sha256:r.sha256}]);
  r.delta={version:1,map,signature:sign("sha256",Buffer.from(deltaPayload(r,map)),privateKey).toString("base64")};
  function update(length){
   let bytes=Buffer.from(JSON.stringify(catalog,null,2)+"\n");
   if(length)bytes=Buffer.concat([bytes,Buffer.alloc(length-bytes.length,32)]);
   const sums=Buffer.from(f.files.get(sumsAsset.id).toString().replace(/^[a-f0-9]{64}  latest\.json$/m,`${hash(bytes)}  latest.json`));
   for(const [a,b] of [[catalogAsset,bytes],[sumsAsset,sums]]){a.size=b.length;a.digest=`sha256:${hash(b)}`;f.files.set(a.id,b);}
  }
  return {...f,catalog,update};
 }
 const valid=deltaFixture();valid.update();assert.equal(decision(valid.inputs,valid.io),false);
 valid.update(16384);assert.equal(decision(valid.inputs,valid.io),false,"exact 16KiB metadata allowed");
 valid.update(16385);assert.equal(decision(valid.inputs,valid.io),true,"oversized metadata cannot skip");
 for(const mutate of [f=>f.catalog.windows.delta.signature=Buffer.alloc(256).toString("base64"),f=>f.catalog.windows.delta.map="bad",f=>f.catalog.windows.delta.version=2,f=>f.catalog.android.delta=f.catalog.windows.delta,f=>f.catalog.windows.unrecognized=true]){
  const f=deltaFixture();mutate(f);f.update();assert.equal(decision(f.inputs,f.io),true,mutate.toString());
 }
 valid.update();valid.latest.assets.push({id:9,name:"unknown-delta.bin",size:1,state:"uploaded",digest:"sha256:"+"d".repeat(64)});
 assert.equal(decision(valid.inputs,valid.io),true,"unrecognized asset set must not skip");
});
test("new metadata remains compatible with generated retention; gate jobs never require production env",()=>{
 const {latest}=fixture(),releases=[301,201,101,71,61,51].map((n,i)=>({...latest,id:i+1,tag_name:`v1.0.${n}`,immutable:false,name:`Phara 1.0.${n}`}));
 assert.deepEqual(selectPrunable(releases,releases[0],tag),[{id:6,tag:"v1.0.51"}]);
 const workflow=readFileSync(path.join(__dirname,"../../.github/workflows/native-release-workflow.yml"),"utf8");
 const section=(a,b)=>workflow.slice(workflow.indexOf(`\n  ${a}:\n`),workflow.indexOf(`\n  ${b}:\n`));
 assert.doesNotMatch(section("prepare","windows"),/environment:|secrets\.|contents: write/);
 assert.match(section("prepare","windows"),/actions: read/);
 assert.match(section("prepare","windows"),/test "\$GITHUB_REPOSITORY_ID" = 1480755663/);
 for(const [a,b] of [["windows","android-build"],["android-build","android-sign"],["android-sign","publish"],["publish","cleanup-artifacts"]])assert.match(section(a,b),/if:.*needs\.prepare\.outputs\.release_required == 'true'/);
 assert.match(section("android-sign","publish"),/test "\$EXPECTED_CERT" = "\$ANDROID_CERT_SHA256"/);
 assert.match(section("publish","cleanup-artifacts"),/PHARA_ANDROID_CERT_SHA256: \$\{\{ needs\.android-sign\.outputs\.cert_sha \}\}/);
 assert.match(workflow,/clients\/release\/change-gate\.test\.cjs/);
 assert.match(section("prepare","windows"),/test -f web\/stage-native-ui\.mjs\s+test -f clients\/desktop\/verify-native-ui-package\.cjs\s+test -f clients\/android\/app\/src\/main\/java\/games\/friendlyfire\/phara\/NativeUIAssets\.java/);
 const windows=section("windows","android-build"),android=section("android-build","android-sign");
 for(const build of [windows,android])assert.equal((build.match(/PHARA_BUNDLED_UI: \$\{\{ needs\.prepare\.outputs\.bundled_ui \}\}/g)||[]).length,1);
 assert.match(windows,/if \(\$env:PHARA_BUNDLED_UI -eq '1'\)/);
 assert.match(windows,/node clients\/desktop\/verify-native-ui-package\.cjs clients\/desktop\/dist\/win-unpacked\/resources\/app\.asar/);
 assert.match(android,/node web\/stage-native-ui\.mjs android/);
 assert.match(android,/cmp <\(unzip -p "\$apk" assets\/native-ui\/manifest\.json\) clients\/android\/app\/build\/generated\/pharaNativeAssets\/native-ui\/manifest\.json/);
 const gradle=readFileSync(path.join(__dirname,"../android/app/build.gradle"),"utf8");
 assert.match(gradle,/minSdk \(nativeUI \? 28 : 26\)/);
});
