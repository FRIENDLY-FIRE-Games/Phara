"use strict";
// Actual installed fixture entry, NOT Phara main, preload or release. No TLS,
// login, network, production auth, native profile or package trust override.
const assert=require("node:assert/strict"),path=require("node:path"),fs=require("original-fs");
const {app,safeStorage,BrowserWindow,ipcMain,session}=require("electron");
const {pathToFileURL}=require("node:url");
const C=require("./client-cache-cold-packaged-contract.cjs");
let phase="preflight";
async function run(){
 assert.ok(C.hosted()&&app.isPackaged&&process.versions.electron===C.VERSION);
 const {PHARA_COLD_FIXTURE_BASE:base,PHARA_COLD_FIXTURE_NONCE:nonce,PHARA_COLD_FIXTURE_CHALLENGE:challenge,PHARA_COLD_FIXTURE_MODE:mode,PHARA_COLD_FIXTURE_PUBLIC_KEY:pub}=process.env;
 assert.ok(C.uuid(nonce)&&C.uuid(challenge)&&["write","read"].includes(mode));
 // Synchronous path preflight before yielding to Electron app.ready.
 assert.ok(typeof process.env.RUNNER_TEMP==="string"&&path.isAbsolute(process.env.RUNNER_TEMP)&&typeof base==="string"&&path.isAbsolute(base)&&!/[\s"]/u.test(base));
 const root=fs.realpathSync(process.env.RUNNER_TEMP),real=fs.realpathSync(base);
 assert.equal(root.toLowerCase(),path.dirname(real).toLowerCase());assert.equal(path.resolve(base).toLowerCase(),real.toLowerCase());assert.ok(path.basename(base).startsWith(C.PREFIX));
 const install=path.join(base,"installed"),expectedExe=path.join(install,C.EXE),expectedAsar=path.join(install,"resources","app.asar");
 assert.equal(fs.realpathSync(process.execPath).toLowerCase(),expectedExe.toLowerCase());assert.equal(app.getAppPath().toLowerCase(),expectedAsar.toLowerCase());
 // Before app.ready choose only exact disposable, non-product path.
 const profile=path.join(base,"fixture-profile"),logs=path.join(base,"fixture-logs"),crash=path.join(base,"fixture-crash");
 for(const dir of [profile,logs,crash]){
  fs.mkdirSync(dir,{recursive:true});assert.equal(fs.realpathSync(dir).toLowerCase(),dir.toLowerCase());assert.ok(!fs.lstatSync(dir).isSymbolicLink());
 }
 app.setName(C.PRODUCT);app.setAppUserModelId(C.APP_ID);app.setPath("userData",profile);app.setPath("sessionData",profile);app.setPath("logs",logs);app.setPath("crashDumps",crash);
 app.commandLine.appendSwitch("disable-background-networking");app.commandLine.appendSwitch("disable-gpu");
 await C.baseGuard(fs,base);
 const phaseFile=path.join(base,mode+"-phase.txt");fs.writeFileSync(phaseFile,"preflight",{flag:"wx",mode:0o600});
 const mark=name=>{phase=name;fs.writeFileSync(phaseFile,name);};
 mark("manifest");
 const manifestPath=path.join(base,"fixture-manifest.json"),signaturePath=path.join(base,"fixture-manifest.sig");
 for(const [file,max] of [[manifestPath,C.MAX_MANIFEST],[signaturePath,64]]){
  const info=await fs.promises.lstat(file);assert.ok(info.isFile()&&!info.isSymbolicLink()&&info.nlink===1&&info.size>0&&info.size<=max&&(await fs.promises.realpath(file)).toLowerCase()===file.toLowerCase());
 }
 const manifest=C.verifyManifest(await fs.promises.readFile(manifestPath),await fs.promises.readFile(signaturePath),pub,nonce);
 assert.deepEqual(await C.physicalFile(fs,expectedExe,512*1024*1024,1000000),manifest.exe);
 assert.deepEqual(await C.physicalFile(fs,expectedAsar,16*1024*1024),manifest.archive);
 mark("app-ready");await app.whenReady();assert.equal(app.getPath("userData").toLowerCase(),profile.toLowerCase());
 const codec=require("./codec.cjs"),{windowsSafeStorageProtector}=require("./client-cache-store.cjs"),{createHostedPrivateMessageFileFixture,MESSAGE_FIXTURE_DIR}=require("./client-cache-private-dpapi-fixture.cjs"),{fixture}=require("./client-cache-cold-host-test-support.cjs");
 mark("provider");const provider=windowsSafeStorageProtector(safeStorage);assert.equal(await provider.available(),true);
 const backing=await createHostedPrivateMessageFileFixture(base),f=fixture(codec,provider,backing);
 let window,handled=0,unexpectedNetwork=0;
 try{
  // Actual installed BrowserWindow with exact local ASAR file and fixture-only
  // preload. No HTTPS mock/route/CA; a real file-origin guest is untrusted.
  mark("guest-window");const html=path.join(app.getAppPath(),"client-cache-cold-packaged.html"),url=pathToFileURL(html).href;
  const partition=session.fromPartition("cold-fixture-isolated-"+challenge);
  partition.setPermissionRequestHandler((_contents,_permission,callback)=>callback(false));
  partition.setPermissionCheckHandler(()=>false);
  partition.webRequest.onBeforeRequest({urls:["<all_urls>"]},(details,callback)=>{const allowed=details.url===url;if(!allowed)unexpectedNetwork++;callback({cancel:!allowed});});
  const host=f.make();
  ipcMain.handle("cold-fixture:restore",(event,...args)=>{handled++;return host.restore(event,...args);});
  window=new BrowserWindow({show:false,webPreferences:{session:partition,preload:path.join(app.getAppPath(),"client-cache-cold-packaged-preload.cjs"),sandbox:true,contextIsolation:true,nodeIntegration:false}});
  window.webContents.setWindowOpenHandler(()=>({action:"deny"}));
  window.webContents.on("will-navigate",e=>e.preventDefault());
  await window.loadFile(html);assert.equal(window.webContents.getURL(),url);
  mark("guest-probe");const negative=await window.webContents.executeJavaScript(`(async()=>({
    noArgs:(await window.coldFixtureGuest.restore())===undefined,
    guestArgs:(await window.coldFixtureGuest.restore({scope:"untrusted"}))===undefined,
    neutral:document.body.textContent.trim()==="Neutral synthetic fixture"
  }))()`);
  assert.deepEqual(negative,{noArgs:true,guestArgs:true,neutral:true});assert.equal(handled,2);
  assert.equal(f.state.calls.read,0);assert.equal(f.state.calls.unwrap,0);assert.equal(f.state.calls.witness,0);assert.equal(unexpectedNetwork,0);
  const checks=["installed-identity","actual-file-guest-denial","no-guest-storage"];
  if(mode==="write"){
   mark("write");await f.seed();assert.equal(f.state.calls.wrap,1);checks.push("actual-dpapi-write");
  }else{
   // Positive path deliberately remains synthetic host graph, not the actual
   // file renderer or any live authenticated network route.
   mark("read");f.state.witnessOverride=()=>undefined;assert.equal(await f.make().restore(f.event),undefined);
   assert.equal(f.state.calls.read,0);assert.equal(f.state.calls.unwrap,0);
   f.state.witnessOverride=null;assert.deepEqual(await f.make().restore(f.event),f.value);
   assert.equal(f.state.calls.read,1);assert.equal(f.state.calls.unwrap,1);
   checks.push("cold-no-witness-denial","actual-dpapi-read");
   mark("stale");let entered,release;const started=new Promise(r=>entered=r),held=new Promise(r=>release=r);
   f.state.readOverride=async()=>{entered();await held;};const delayed=f.make().restore(f.event);await started;f.state.selectionGeneration++;release();
   assert.equal(await delayed,undefined);assert.equal(f.state.calls.unwrap,1);assert.equal(f.state.calls.purge,1);
   checks.push("stale-selection-denial");
   mark("postcheck");f.state.readOverride=null;await f.seed();
   f.state.liveOverride=(req,r)=>req.phase==="after"?{status:"denied",challenge:req.challenge}:r;
   assert.equal(await f.make().restore(f.event),undefined);assert.equal(f.state.calls.unwrap,2);assert.equal(f.state.calls.purge,2);
   assert.deepEqual(await fs.promises.readdir(path.join(base,MESSAGE_FIXTURE_DIR)),[]);
   checks.push("post-unwrap-denial-purge");
  }
  assert.equal(await window.webContents.executeJavaScript("document.body.textContent.trim()"),"Neutral synthetic fixture");
  assert.equal(unexpectedNetwork,0);checks.push("neutral-local-dom");
  ipcMain.removeHandler("cold-fixture:restore");window.destroy();window=undefined;
  assert.equal(BrowserWindow.getAllWindows().length,0);
  mark("result");const result={schema:1,purpose:C.PURPOSE,mode,challenge,pid:process.pid,archive:manifest.archive.sha256,checks};
  const h=await fs.promises.open(path.join(base,mode+"-result.json"),"wx",0o600);try{await h.writeFile(JSON.stringify(result));await h.sync();}finally{await h.close();}
 }finally{ipcMain.removeHandler("cold-fixture:restore");if(window&&!window.isDestroyed())window.destroy();}
}
run().then(()=>app.exit(0),()=>{console.error("cold installed fixture refused at "+phase+" (redacted)");app.exit(1);});
