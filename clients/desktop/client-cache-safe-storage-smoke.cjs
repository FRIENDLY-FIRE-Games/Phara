"use strict";
// Hosted Windows only. Two Electron main-process-only invocations; no window,
// no Phara main/preload/runtime or user profile. Uses actual safeStorage DPAPI.
const assert=require("node:assert/strict"),path=require("node:path"),os=require("node:os"),fs=require("node:fs"),fsp=require("node:fs/promises");
const {spawn}=require("node:child_process"),{createHash}=require("node:crypto");
const {WindowsUIRestorationStore,windowsSafeStorageProtector,DIRECTORY,FILE}=require("./client-cache-store.cjs");
const PREFIX="phara-cache-dpapi-fixture-";
function hosted(){return process.platform==="win32"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.RUNNER_OS==="Windows";}
function verifyTemp(base){assert.equal(path.dirname(path.resolve(base)).toLowerCase(),fs.realpathSync(os.tmpdir()).toLowerCase());assert.ok(path.basename(base).startsWith(PREFIX));assert.equal(fs.realpathSync(base).toLowerCase(),path.resolve(base).toLowerCase());}
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope={origin:"https://dpapi-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3};
const key={scope,tabId:id(3),subject:{kind:"workspace-ui",spaceId:11}},view={schema:1,type:"workspace",view:"tasks",spaceId:11,tasks:{layout:"board",cardId:987654321}};
const now=1_800_000_000_000,point=(delta=0)=>({bootId:id(50),wallMs:now+delta,monoMs:100_000+delta}); // synthetic trusted clock/authority only
function authority(mode,codec){return {key,bindingId:id(mode==="write"?4:8),sessionBinding:id(5),revocationGeneration:6,permissionGeneration:9,sessionExpiresAt:now+60_000,previouslyAuthorized:true,metadataDigest:createHash("sha256").update(codec.encodeUIRestoration(view)).digest("hex"),liveAuthorization:point(0),clock:point(1000)};}
async function child(){
 if(!hosted())throw Error("hosted Windows DPAPI fixture only");const [, , base, mode]=process.argv;verifyTemp(base);assert.ok(mode==="write"||mode==="read");
 const {app,safeStorage,BrowserWindow}=require("electron");const profile=path.join(base,"electron-profile"),logs=path.join(base,"logs"),crash=path.join(base,"crash");for(const dir of [profile,logs,crash])fs.mkdirSync(dir,{recursive:true});
 app.setName("Phara-Synthetic-DPAPI-Only");app.setPath("userData",profile);app.setPath("sessionData",profile);app.setPath("logs",logs);app.setPath("crashDumps",crash);app.commandLine.appendSwitch("disable-background-networking");app.commandLine.appendSwitch("disable-gpu");
 try{
  await app.whenReady();assert.equal(BrowserWindow.getAllWindows().length,0,"no window or renderer");assert.equal(path.resolve(app.getPath("userData")).toLowerCase(),profile.toLowerCase());
  const codec=require(path.join(base,"codec.cjs")),directory=path.join(base,DIRECTORY),store=new WindowsUIRestorationStore({directory,codec,protector:windowsSafeStorageProtector(safeStorage),authority:()=>authority(mode,codec)});
  if(!safeStorage.isEncryptionAvailable()){assert.equal(await store.write(key,view),false);throw Error("Windows safeStorage unavailable; cache failed closed");}
  if(mode==="write"){assert.equal(await store.write(key,view),true);const disk=await fsp.readFile(path.join(directory,FILE));assert.ok(!disk.includes(Buffer.from(scope.origin)));assert.ok(!disk.includes(Buffer.from('"cardId"')));assert.deepEqual(await fsp.readdir(directory),[FILE]);}
  else{const restored=await store.read(key);assert.equal(restored?.tasks?.cardId,view.tasks.cardId);const f=path.join(directory,FILE),envelope=JSON.parse(await fsp.readFile(f,"utf8"));const tag=Buffer.from(envelope.tag,"base64");tag[0]^=1;envelope.tag=tag.toString("base64");await fsp.writeFile(f,JSON.stringify(envelope));assert.equal(await store.read(key),undefined);assert.equal(await store.write(key,view),false);assert.equal(await store.purge(),true);assert.deepEqual(await fsp.readdir(directory),[]);}
  assert.equal(BrowserWindow.getAllWindows().length,0);app.exit(0);
 }catch(error){console.error("Hosted UI-cache DPAPI fixture failed:",error.message);app.exit(1);}
}
function runChild(executable,base,mode){return new Promise((resolve,reject)=>{
 const env={...process.env};delete env.ELECTRON_RUN_AS_NODE;const p=spawn(executable,[__filename,base,mode],{env,stdio:"inherit",windowsHide:true});
 let timedOut=false;const timer=setTimeout(()=>{timedOut=true;p.kill();},30_000);p.once("error",e=>{clearTimeout(timer);reject(e);});p.once("exit",code=>{clearTimeout(timer);!timedOut&&code===0?resolve():reject(Error(timedOut?"DPAPI fixture timeout":"DPAPI child failed"));});
});}
async function launch(){
 if(!hosted())throw Error("hosted Windows DPAPI fixture only; never run on personal PC");const base=await fsp.mkdtemp(path.join(fs.realpathSync(os.tmpdir()),PREFIX));verifyTemp(base);
 try{
  await fsp.mkdir(path.join(base,DIRECTORY),{mode:0o700});const esbuild=require("../../web/node_modules/esbuild");await esbuild.build({entryPoints:[path.resolve(__dirname,"../../web/src/client-cache-domain.ts")],bundle:true,format:"cjs",platform:"node",outfile:path.join(base,"codec.cjs")});
  const executable=require("electron");assert.ok(fs.existsSync(executable));await runChild(executable,base,"write");await runChild(executable,base,"read");console.log("PASS hosted Windows safeStorage: DPAPI wrapped AES UI vault survives separate no-window Electron processes, exact live scope, tamper rejection and purge");
 }finally{verifyTemp(base);await fsp.rm(base,{recursive:true,force:true});}
}
if(process.versions.electron)child().catch(e=>{console.error("Hosted DPAPI fixture failed:",e.message);require("electron").app.exit(1);});else launch().catch(e=>{console.error("Hosted DPAPI fixture failed:",e.message);process.exitCode=1;});
