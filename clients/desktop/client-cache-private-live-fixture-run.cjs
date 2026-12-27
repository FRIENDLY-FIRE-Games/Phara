"use strict";
// Test entry point: actual live loopback receipt in same job; personal PC only
// ordinary Node synthetic protector/in-memory transport mode, never Electron.
const phase=name=>process.stdout.write(`private-live-phase=${name}\n`);
phase(process.versions.electron?"child-module-entry":"runner-module-entry");
const assert=require("node:assert/strict"),path=require("node:path"),{spawn}=require("node:child_process"),{randomBytes,createCipheriv,createDecipheriv}=require("node:crypto");
const {fixtureConfig,fixtureKind,fixtureMarker,createLivePrivateVerifier,executePrivateLiveMode}=require("./client-cache-private-live-fixture.cjs");
const {PRIVATE_FIXTURE_DIR,DOCUMENT_FIXTURE_DIR,createHostedPrivateTaskFileFixture,createHostedPrivateDocumentFileFixture}=require("./client-cache-private-dpapi-fixture.cjs");
const {windowsSafeStorageProtector}=require("./client-cache-store.cjs");
const {pipeName,pipePath,boundedInput,parentFrame,readHostedPipe}=require("./client-cache-private-live-transport.cjs");
const PREFIX="phara-cache-dpapi-fixture-";
const modes=["write","read","revoke","write","expired"];
const childPhases=new Set(["child-module-entry","child-entry","child-arguments","child-owned-base","child-input","child-profile","child-ready","child-codec","child-storage","child-provider","child-wire-first","child-wire-next","child-mode-complete","child-refused"]);
const markers=["write","read","revoke-after-unwrap-no-release","write","expired-before-unwrap"];
function hosted(){return process.platform==="win32"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.RUNNER_OS==="Windows";}
const readInput=()=>boundedInput(process.stdin);
async function synthetic(input){
 assert.ok(!process.versions.electron);const codec=require("../../web/src/client-cache-domain.ts"),verify=createLivePrivateVerifier(codec,input),secret=randomBytes(32);let current;
 const provider={available:async()=>true,wrap:async key=>{const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,iv);return Buffer.concat([iv,c.update(key),c.final(),c.getAuthTag()]);},unwrap:async sealed=>{const d=createDecipheriv("aes-256-gcm",secret,sealed.subarray(0,12));d.setAuthTag(sealed.subarray(-16));return Buffer.concat([d.update(sealed.subarray(12,-16)),d.final()]);}};
 const storage={async write(bytes){assert.equal(current,undefined);current=Buffer.from(bytes);},async read(){assert.ok(current);return Buffer.from(current);},async purge(){current?.fill(0);current=undefined;}};
 try{for(let i=0;i<modes.length;i++)assert.equal(await executePrivateLiveMode(codec,verify,storage,provider,modes[i]),markers[i]);assert.equal(current,undefined);console.log(`${fixtureMarker(input)}: PASS (synthetic protector)`);}finally{secret.fill(0);await storage.purge();}
}
async function verifyBase(fs,base){const root=process.env.RUNNER_TEMP;assert.ok(root&&path.isAbsolute(root)&&!root.startsWith("\\\\"));const canonical=await fs.realpath(root);assert.ok(path.isAbsolute(base)&&path.basename(base).startsWith(PREFIX)&&path.dirname(base).toLowerCase()===canonical.toLowerCase()&&(await fs.realpath(base)).toLowerCase()===base.toLowerCase());}
async function child(){
 phase("child-entry");assert.ok(hosted()&&process.versions.electron);const [,,base,mode,name,documentKind]=process.argv;assert.ok(modes.includes(mode)&&(process.argv.length===5||process.argv.length===6&&documentKind==="document"));pipePath(name);phase("child-arguments");const fs=require("original-fs"),root=process.env.RUNNER_TEMP;assert.ok(root&&path.isAbsolute(root)&&!root.startsWith("\\\\"));assert.ok(path.isAbsolute(base)&&path.basename(base).startsWith(PREFIX)&&path.dirname(base).toLowerCase()===fs.realpathSync(root).toLowerCase()&&fs.realpathSync(base).toLowerCase()===base.toLowerCase());phase("child-owned-base");
 const {app,safeStorage,BrowserWindow}=require("electron"),profile=path.join(base,"electron-profile"),logs=path.join(base,"logs"),crash=path.join(base,"crash");for(const dir of [profile,logs,crash])fs.mkdirSync(dir,{recursive:true});
 app.setName("Phara-Synthetic-Live-Private-DPAPI-Only");app.setPath("userData",profile);app.setPath("sessionData",profile);app.setPath("logs",logs);app.setPath("crashDumps",crash);app.commandLine.appendSwitch("disable-background-networking");app.commandLine.appendSwitch("disable-gpu");
 phase("child-profile");try{const input=await readHostedPipe(name);assert.equal(fixtureKind(input),documentKind??"task");phase("child-input");await app.whenReady();assert.equal(BrowserWindow.getAllWindows().length,0);assert.equal(path.resolve(app.getPath("userData")).toLowerCase(),profile.toLowerCase());phase("child-ready");const codec=require(path.join(base,"codec.cjs")),verify=createLivePrivateVerifier(codec,input);phase("child-codec");const storage=await (documentKind==="document"?createHostedPrivateDocumentFileFixture(base):createHostedPrivateTaskFileFixture(base));phase("child-storage");const provider=windowsSafeStorageProtector(safeStorage);phase("child-provider");let checks=0;const marker=await executePrivateLiveMode(codec,operation=>{phase(checks++===0?"child-wire-first":"child-wire-next");return verify(operation);},storage,provider,mode);assert.equal(BrowserWindow.getAllWindows().length,0);phase("child-mode-complete");console.log(`private-live-mode=${marker}`);app.exit(0);}catch{phase("child-refused");app.exit(1);}
}
// A new same-user, exact local PID-checked .NET pipe for each Electron child.
// Electron 45 Windows deliberately returns EOF for process.stdin. Do not patch
// Electron, pass data in argv/env, or create a credential file to bypass it.
function runHostedChild(executable,base,mode,marker,bytes,seen,kind){return new Promise((resolve,reject)=>{
 const name=pipeName(base,mode),env={...process.env};delete env.ELECTRON_RUN_AS_NODE;
 let child,frame,output="",errors="",pipeOutput="",pipeDone=false,childDone=false,pipeClosed=false,childClosed=true,failed=false,complete=false,ready=false,peer=false,done=false;
 const helper=spawn("pwsh",["-NoLogo","-NoProfile","-NonInteractive","-File",path.resolve(__dirname,"../../deploy/load/client-cache-live-private-pipe.ps1"),"-PipeName",name],{env,stdio:["pipe","pipe","pipe"],windowsHide:true});
 const timer=setTimeout(()=>{phase("runner-child-timeout");finish(false);},25_000);
 function finish(ok){if(done)return;if(!ok&&!failed){failed=true;if(!pipeClosed){helper.stdin.destroy();helper.kill();}if(!childClosed)child.kill();}check();}
 function check(){if(done||!pipeClosed||!childClosed)return;done=true;clearTimeout(timer);frame?.fill(0);if(failed||!pipeDone||!childDone)reject(Error("fixture child/pipe failed"));else{console.log(`private-live-mode=${marker}`);resolve();}}
 helper.on("error",()=>{phase("runner-pipe-error");finish(false);});helper.stdin.on("error",()=>{phase("runner-pipe-error");finish(false);});helper.stderr.on("data",()=>{});
 helper.stdout.on("data",b=>{if(failed)return;pipeOutput+=b.toString();if(pipeOutput.length>8192){finish(false);return;}let at;while((at=pipeOutput.indexOf("\n"))>=0){const line=pipeOutput.slice(0,at).replace(/\r$/,"" );pipeOutput=pipeOutput.slice(at+1);if(["pipe-ready","pipe-input","pipe-peer","pipe-complete","pipe-refused"].some(value=>line===`private-live-phase=${value}`))console.log(line);if(line==="private-live-phase=pipe-ready"){if(ready){finish(false);return;}ready=true;startChild();}else if(line==="private-live-phase=pipe-peer"){if(!ready||peer){finish(false);return;}peer=true;}else if(line==="private-live-phase=pipe-complete"){if(!peer||complete){finish(false);return;}complete=true;}else if(line==="private-live-phase=pipe-refused"){finish(false);return;}}});
 helper.once("close",code=>{pipeClosed=true;pipeDone=code===0&&complete;if(!pipeDone){phase("runner-pipe-error");finish(false);}check();});
 function startChild(){if(done||failed)return;phase("runner-spawn");child=spawn(executable,[__filename,base,mode,name,...(kind==="document"?[kind]:[])],{env,stdio:["ignore","pipe","pipe"],windowsHide:true});childClosed=false;child.once("error",()=>{phase("runner-spawn-error");finish(false);});
  child.stdout.on("data",b=>{output+=b.toString();if(output.length>8192)finish(false);});child.stderr.on("data",b=>{if(errors.length<8192)errors+=b.toString().slice(0,8192-errors.length);});
  child.once("close",code=>{childClosed=true;for(const line of [...output.split(/\r?\n/),...errors.split(/\r?\n/)]){const prefix="private-live-phase=";if(line.startsWith(prefix)&&childPhases.has(line.slice(prefix.length)))console.log(line);}phase(code===0?"runner-child-zero-exit":"runner-child-nonzero-exit");if(code!==0||!output.split(/\r?\n/).includes(`private-live-mode=${marker}`)){finish(false);return;}childDone=true;check();});
  if(!child.pid||seen.has(child.pid)){finish(false);return;}seen.add(child.pid);phase("runner-child-pid");frame=parentFrame(child.pid,bytes);helper.stdin.end(frame,()=>{phase("runner-pipe-input-ended");frame.fill(0);});
 }
});}
async function launch(input){
 phase("runner-hosted-check");assert.ok(hosted()&&!process.versions.electron);const codec=require("../../web/src/client-cache-domain.ts");fixtureConfig(codec,input);phase("runner-config");const fs=require("node:fs/promises"),root=await fs.realpath(process.env.RUNNER_TEMP),base=await fs.mkdtemp(path.join(root,PREFIX));await verifyBase(fs,base);phase("runner-owned-base");const seen=new Set();
 try{await fs.mkdir(path.join(base,fixtureKind(input)==="document"?DOCUMENT_FIXTURE_DIR:PRIVATE_FIXTURE_DIR),{mode:0o700});const esbuild=require("../../web/node_modules/esbuild");await esbuild.build({entryPoints:[path.resolve(__dirname,"../../web/src/client-cache-domain.ts")],bundle:true,format:"cjs",platform:"node",outfile:path.join(base,"codec.cjs")});phase("runner-codec-bundled");const executable=require("electron");assert.ok(typeof executable==="string"&&path.isAbsolute(executable)&&require("node:fs").existsSync(executable));phase("runner-electron-found");const bytes=Buffer.from(JSON.stringify(input),"utf8");
 try{for(let i=0;i<modes.length;i++)await runHostedChild(executable,base,modes[i],markers[i],bytes,seen,fixtureKind(input));}finally{bytes.fill(0);}assert.equal(seen.size,modes.length);console.log(`${fixtureMarker(input)}: PASS (actual hosted DPAPI, distinct processes)`);
 }finally{await verifyBase(fs,base);await fs.rm(base,{recursive:true,force:true});}
}
if(process.versions.electron)child().catch(()=>{phase("child-refused");require("electron").app.exit(1);});else(async()=>{phase("runner-entry");const mode=process.argv[2];if(mode==="hosted-dpapi"&&!hosted())throw Error("hosted required");if(!["synthetic","hosted-dpapi"].includes(mode))throw Error("fixture mode");const input=await readInput();phase("runner-input");if(mode==="synthetic")await synthetic(input);else await launch(input);})().catch(()=>{console.error("private-live-boundary: FAIL (redacted)");process.exitCode=1;});
