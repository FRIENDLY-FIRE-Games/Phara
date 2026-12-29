"use strict";
// Hosted Windows only. Two Electron main-process-only invocations; no window,
// no Phara main/preload/runtime or user profile. Uses actual safeStorage DPAPI.
const assert=require("node:assert/strict"),path=require("node:path"),fs=require(process.versions.electron?"original-fs":"node:fs"),fsp=fs.promises;
const {spawn}=require("node:child_process"),{createHash,randomBytes}=require("node:crypto");
const {WindowsUIRestorationStore,windowsSafeStorageProtector,pathDiagnostic,DIRECTORY,FILE}=require("./client-cache-store.cjs");
const {createWindowsUIRestorationHost}=require("./client-cache-host.cjs");
const {PRIVATE_FIXTURE_DIR,MESSAGE_FIXTURE_DIR,runPrivateTaskPersistenceFixture,createHostedPrivateMessageFileFixture}=require("./client-cache-private-dpapi-fixture.cjs");
const {fixture:coldHostFixture}=require("./client-cache-cold-host-test-support.cjs");
const PREFIX="phara-cache-dpapi-fixture-";
function hosted(){return process.platform==="win32"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.RUNNER_OS==="Windows";}
function runnerTemp(){const value=process.env.RUNNER_TEMP;assert.ok(value&&path.isAbsolute(value)&&!value.startsWith("\\\\"),"canonical hosted runner temp required");return fs.realpathSync(value);}
function verifyTemp(base){assert.equal(path.dirname(path.resolve(base)).toLowerCase(),runnerTemp().toLowerCase());assert.ok(path.basename(base).startsWith(PREFIX));assert.equal(fs.realpathSync(base).toLowerCase(),path.resolve(base).toLowerCase());}
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope={origin:"https://dpapi-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3};
const key={scope,tabId:id(3),subject:{kind:"workspace-ui",spaceId:11}},view={schema:1,type:"workspace",view:"tasks",spaceId:11,tasks:{layout:"board",cardId:987654321}};
const now=1_800_000_000_000,point=(delta=0)=>({bootId:id(50),wallMs:now+delta,monoMs:100_000+delta}); // synthetic trusted clock/authority only
function authority(mode,codec){return {key,bindingId:id(mode==="write"?4:8),sessionBinding:id(5),sessionEpoch:scope.authGeneration,permissionEpoch:9,permissionLineage:id(60),sessionExpiresAt:now+60_000,receiptExpiresAt:now+60_000,previouslyAuthorized:true,metadataDigest:createHash("sha256").update(codec.encodeUIRestoration(view)).digest("hex"),liveAuthorization:point(0),clock:point(1000)};}
// Read-only comparison on the exact owned fixture path. No directory names,
// inode numbers, or provider data in logs. Original-fs alone is authoritative.
async function probeDirectory(api,directory,mode){let stage="canonical",depth=0;try{
 const real=await api.realpath(directory);if(typeof real!=="string"||real.toLowerCase()!==directory.toLowerCase())return "canonical-mismatch";
 stage="ancestor";let first;for(let current=directory;;){const s=await api.lstat(current,{bigint:true});if(!s.isDirectory()||s.isSymbolicLink())return `ancestor-rejected/depth-${depth}`;if(depth===0)first=s;const parent=path.dirname(current);if(parent===current)break;current=parent;depth++;}
 stage="vault-entry";let entry;try{entry=await api.lstat(path.join(directory,FILE),{bigint:true});}catch(e){if(e.code!=="ENOENT")throw e;}
 if(mode==="write"&&entry||mode==="read"&&(!entry||!entry.isFile()||entry.isSymbolicLink()||entry.nlink!==1n))return "unexpected-vault-entry";
 stage="directory-identity";const last=await api.lstat(directory,{bigint:true});if(typeof first.dev!=="bigint"||typeof first.ino!=="bigint"||first.ino<=0n||last.dev!==first.dev||last.ino!==first.ino)return "identity-rejected";
 return "physical-directory-ok";
 }catch(e){return `${stage}/${pathDiagnostic(e)}${stage==="ancestor"?`/depth-${Math.min(depth,64)}`:""}`;}}
// Actual DPAPI + host broker with only synthetic trusted session/selection evidence.
// No WebContentsView, renderer, real network, real cookies or app profile.
async function brokerFixture(base,mode,codec,provider){
 const directory=path.join(base,"host-broker",DIRECTORY),server={id:id(70),origin:scope.origin,profileId:scope.profile.id},tab={id:key.tabId},frame={processId:11,routingId:22,url:scope.origin+"/?space=11"},contents={mainFrame:frame,isDestroyed:()=>false};
 const entry={server,tab,view:{webContents:contents},documentGeneration:1,context:{signedIn:true,accountId:scope.accountId,spaceId:11}},event={sender:contents,senderFrame:frame},registry={get:value=>value===server.id?server:undefined,tab:(s,value)=>s===server&&value===tab.id?tab:undefined};
 const cookie="A".repeat(43),session={cookies:{get:async()=>[{secure:true,httpOnly:true,hostOnly:true,path:"/",value:cookie}]}},auth=authority(mode,codec);let calls=0,denied=false;
 const options={enabled:true,codec,protector:provider,directory,readContext:()=>({entry,registry,activeEntry:entry,available:true,validated:true,session,epoch:1,selectionGeneration:1,workspaceView:"tasks",subject:key.subject,metadata:view}),clock:()=>point(1000),verifyLive:async request=>{calls++;assert.equal(request.cookie,cookie);assert.equal(request.origin,server.origin);assert.equal(request.accountHint,scope.accountId);assert.equal(request.profileId,server.profileId);assert.equal(request.tabId,tab.id);request.assertCurrent();return denied?{status:"denied"}:{status:"authorized",key,sessionBinding:auth.sessionBinding,sessionEpoch:auth.sessionEpoch,permissionEpoch:auth.permissionEpoch,permissionLineage:auth.permissionLineage,sessionExpiresAt:auth.sessionExpiresAt,receiptExpiresAt:auth.receiptExpiresAt,metadataDigest:auth.metadataDigest,previouslyAuthorized:true};}};
 const broker=createWindowsUIRestorationHost(options);
 assert.equal(await createWindowsUIRestorationHost({...options,verifyLive:undefined}).invoke(event,"restore"),undefined);assert.equal(await broker.invoke(event,"restore",{key}),undefined);assert.equal(await broker.invoke({...event,senderFrame:{...frame,routingId:23}},"remember"),false);assert.equal(calls,0);
 if(mode==="write"){assert.equal(await broker.invoke(event,"remember"),true);assert.equal(calls,2);const encrypted=await fsp.readFile(path.join(directory,FILE));assert.ok(!encrypted.includes(Buffer.from(cookie)));assert.ok(!encrypted.includes(Buffer.from('"cardId"')));assert.equal(JSON.parse(encrypted.toString("utf8")).schema,2,"schema2 envelope");}
 else{assert.equal((await broker.invoke(event,"restore"))?.tasks?.cardId,view.tasks.cardId);assert.equal(calls,2);auth.permissionLineage=id(61);const fresh=createWindowsUIRestorationHost(options);assert.equal(await fresh.invoke(event,"restore"),undefined);assert.equal(calls,3);assert.deepEqual(await fsp.readdir(directory),[]);assert.equal(await fresh.invoke(event,"remember"),true);assert.equal(calls,5);denied=true;assert.equal(await fresh.invoke(event,"restore"),undefined);assert.equal(calls,6);assert.deepEqual(await fsp.readdir(directory),[]);}
}
// Actual DPAPI across distinct no-window processes, only synthetic host/session,
// exact witness and echo callbacks, not packaged app bridge or production trust.
async function coldHostDPAPIFixture(base,mode,codec,provider){
 const backing=await createHostedPrivateMessageFileFixture(base),f=coldHostFixture(codec,provider,backing);
 if(mode==="write"){await f.seed();assert.equal(f.state.calls.wrap,1);console.log("private-cold-host-dpapi=PASS-write (actual native provider, synthetic witness)");return;}
 f.state.witnessOverride=()=>undefined;assert.equal(await f.make().restore(f.event),undefined);
 assert.equal(f.state.calls.read,0);assert.equal(f.state.calls.unwrap,0);
 f.state.witnessOverride=null;assert.deepEqual(await f.make().restore(f.event),f.value);
 assert.equal(f.state.calls.read,1);assert.equal(f.state.calls.unwrap,1);
 f.state.liveOverride=(req,r)=>req.phase==="after"?{status:"denied",challenge:req.challenge}:r;
 assert.equal(await f.make().restore(f.event),undefined);assert.equal(f.state.calls.unwrap,2);assert.equal(f.state.calls.purge,1);
 assert.deepEqual(await fsp.readdir(path.join(base,MESSAGE_FIXTURE_DIR)),[]);
 console.log("private-cold-host-dpapi=PASS-read (actual native provider, synthetic witness; gate before unwrap and postcheck purge)");
}
async function child(){
 if(!hosted())throw Error("hosted Windows DPAPI fixture only");const [, , base, mode]=process.argv;verifyTemp(base);assert.ok(mode==="write"||mode==="read");
 const {app,safeStorage,BrowserWindow}=require("electron");const profile=path.join(base,"electron-profile"),logs=path.join(base,"logs"),crash=path.join(base,"crash");for(const dir of [profile,logs,crash])fs.mkdirSync(dir,{recursive:true});
 app.setName("Phara-Synthetic-DPAPI-Only");app.setPath("userData",profile);app.setPath("sessionData",profile);app.setPath("logs",logs);app.setPath("crashDumps",crash);app.commandLine.appendSwitch("disable-background-networking");app.commandLine.appendSwitch("disable-gpu");
 let phase="app-ready";
 const marker=(name)=>{phase=name;console.log(`DPAPI ${mode}: ${name}`);};
 try{
  await app.whenReady();assert.equal(BrowserWindow.getAllWindows().length,0,"no window or renderer");assert.equal(path.resolve(app.getPath("userData")).toLowerCase(),profile.toLowerCase(),"fixture profile");
  marker("codec-valid");const codec=require(path.join(base,"codec.cjs")),directory=path.join(base,DIRECTORY),provider=windowsSafeStorageProtector(safeStorage);
  assert.ok(codec.validateCacheKey(key)&&codec.encodeUIRestoration(view)&&codec.matchesRestore(key,view),"fixture key/view rejected");
  // Fixed, sanitized phase traces only; never raw provider error, path, key or metadata.
  const trace=(target,name)=>{const inner=target[name].bind(target);target[name]=async(...args)=>{try{return await inner(...args);}catch(e){console.error(`DPAPI ${mode}: ${phase}: ${name} rejected (${pathDiagnostic(e)})`);throw e;}};};
  trace(provider,"wrap");trace(provider,"unwrap");const store=new WindowsUIRestorationStore({directory,codec,protector:provider,authority:()=>authority(mode,codec)});for(const name of ["_current","_load","_replace"])trace(store,name);
  marker("async-provider-availability");if(!await provider.available()){assert.equal(await store.write(key,view),false,"unavailable provider must not persist");if(mode==="write")assert.deepEqual(await fsp.readdir(directory),[],"unavailable provider wrote a file");throw Error("Windows async safeStorage unavailable; fail-closed");}
  marker("async-provider-roundtrip");const probe=randomBytes(32);let unwrapped;try{const wrapped=await provider.wrap(probe);unwrapped=await provider.unwrap(wrapped);assert.deepEqual(unwrapped,probe,"native provider roundtrip failed");}finally{probe.fill(0);unwrapped?.fill(0);}
  marker("physical-filesystem-probe");console.log(`DPAPI ${mode}: original-fs ${await probeDirectory(fsp,directory,mode)}; patched-fs ${await probeDirectory(require("node:fs/promises"),directory,mode)}`);
  if(mode==="write"){
   marker("vault-write");assert.equal(await store.write(key,view),true,"store failed to write after successful native provider probe");
   marker("encrypted-file");const disk=await fsp.readFile(path.join(directory,FILE));assert.ok(!disk.includes(Buffer.from(scope.origin)));assert.ok(!disk.includes(Buffer.from('"cardId"')));assert.equal(JSON.parse(disk.toString("utf8")).schema,2,"schema2 envelope");assert.deepEqual(await fsp.readdir(directory),[FILE]);
  }else{
   marker("vault-restart-read");const restored=await store.read(key);assert.equal(restored?.tasks?.cardId,view.tasks.cardId,"restart could not decrypt and validate exact authorized record");
   marker("tamper-rejection");const f=path.join(directory,FILE),envelope=JSON.parse(await fsp.readFile(f,"utf8"));const tag=Buffer.from(envelope.tag,"base64");tag[0]^=1;envelope.tag=tag.toString("base64");await fsp.writeFile(f,JSON.stringify(envelope));assert.equal(await store.read(key),undefined);assert.equal(await store.write(key,view),false);
   marker("purge");assert.equal(await store.purge(),true,"purge failed");assert.deepEqual(await fsp.readdir(directory),[]);
  }
  marker("host-broker-proof");await brokerFixture(base,mode,codec,provider);
  marker("private-task-dpapi-proof");await runPrivateTaskPersistenceFixture(base,mode,codec,provider); marker("cold-host-dpapi-proof");await coldHostDPAPIFixture(base,mode,codec,provider);
  marker("no-renderer");assert.equal(BrowserWindow.getAllWindows().length,0);app.exit(0);
 }catch(error){console.error(`Hosted UI-cache DPAPI fixture failed: ${mode}/${phase}`);app.exit(1);}
}
function runChild(executable,base,mode){return new Promise((resolve,reject)=>{
 const env={...process.env};delete env.ELECTRON_RUN_AS_NODE;const p=spawn(executable,[__filename,base,mode],{env,stdio:"inherit",windowsHide:true});
 let timedOut=false;const timer=setTimeout(()=>{timedOut=true;p.kill();},30_000);p.once("error",e=>{clearTimeout(timer);reject(e);});p.once("exit",code=>{clearTimeout(timer);!timedOut&&code===0?resolve():reject(Error(timedOut?"DPAPI fixture timeout":"DPAPI child failed"));});
});}
async function launch(){
 if(!hosted())throw Error("hosted Windows DPAPI fixture only; never run on personal PC");const base=await fsp.mkdtemp(path.join(runnerTemp(),PREFIX));verifyTemp(base);
 try{
  await fsp.mkdir(path.join(base,DIRECTORY),{mode:0o700});await fsp.mkdir(path.join(base,PRIVATE_FIXTURE_DIR),{mode:0o700});await fsp.mkdir(path.join(base,MESSAGE_FIXTURE_DIR),{mode:0o700});await fsp.mkdir(path.join(base,"host-broker"),{mode:0o700});await fsp.mkdir(path.join(base,"host-broker",DIRECTORY),{mode:0o700});const esbuild=require("../../web/node_modules/esbuild");await esbuild.build({entryPoints:[path.resolve(__dirname,"../../web/src/client-cache-domain.ts")],bundle:true,format:"cjs",platform:"node",outfile:path.join(base,"codec.cjs")});
  const executable=require("electron");assert.ok(fs.existsSync(executable));await runChild(executable,base,"write");await runChild(executable,base,"read");console.log("PASS hosted Windows safeStorage: DPAPI wrapped AES UI vault survives separate no-window Electron processes, exact live scope, tamper rejection and purge; synthetic schema2 host-broker proof, changed lineage and denial");console.log("PASS hosted Windows DPAPI private task snapshot across separate processes; synthetic authority only, distinct format, tamper/lineage denial and purge");
 }finally{verifyTemp(base);await fsp.rm(base,{recursive:true,force:true});}
}
if(process.versions.electron)child().catch(e=>{console.error("Hosted DPAPI fixture failed:",e.message);require("electron").app.exit(1);});else launch().catch(e=>{console.error("Hosted DPAPI fixture failed:",e.message);process.exitCode=1;});
