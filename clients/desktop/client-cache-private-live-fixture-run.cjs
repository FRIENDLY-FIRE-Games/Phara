"use strict";
// Test entry point: actual live loopback receipt in same job; personal PC only
// ordinary Node synthetic protector/in-memory transport mode, never Electron.
const assert=require("node:assert/strict"),path=require("node:path"),{spawn}=require("node:child_process"),{randomBytes,createCipheriv,createDecipheriv}=require("node:crypto");
const {fixtureConfig,createLivePrivateTaskVerifier,executePrivateLiveMode}=require("./client-cache-private-live-fixture.cjs");
const {PRIVATE_FIXTURE_DIR,createHostedPrivateTaskFileFixture}=require("./client-cache-private-dpapi-fixture.cjs");
const {windowsSafeStorageProtector,vaultFileSystem}=require("./client-cache-store.cjs");
const PREFIX="phara-cache-dpapi-fixture-";
const modes=["write","read","revoke","write","expired"];
const markers=["write","read","revoke-after-unwrap-no-release","write","expired-before-unwrap"];
function hosted(){return process.platform==="win32"&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.RUNNER_OS==="Windows";}
async function readInput(){const parts=[];let n=0;for await(const chunk of process.stdin){n+=chunk.length;if(n>16*1024)throw Error("fixture input bounded");parts.push(chunk);}return JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(Buffer.concat(parts)));}
async function synthetic(input){
 assert.ok(!process.versions.electron);const codec=require("../../web/src/client-cache-domain.ts"),verify=createLivePrivateTaskVerifier(codec,input),secret=randomBytes(32);let current;
 const provider={available:async()=>true,wrap:async key=>{const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,iv);return Buffer.concat([iv,c.update(key),c.final(),c.getAuthTag()]);},unwrap:async sealed=>{const d=createDecipheriv("aes-256-gcm",secret,sealed.subarray(0,12));d.setAuthTag(sealed.subarray(-16));return Buffer.concat([d.update(sealed.subarray(12,-16)),d.final()]);}};
 const storage={async write(bytes){assert.equal(current,undefined);current=Buffer.from(bytes);},async read(){assert.ok(current);return Buffer.from(current);},async purge(){current?.fill(0);current=undefined;}};
 try{for(let i=0;i<modes.length;i++)assert.equal(await executePrivateLiveMode(codec,verify,storage,provider,modes[i]),markers[i]);assert.equal(current,undefined);console.log("private-live-boundary: PASS (synthetic protector)");}finally{secret.fill(0);await storage.purge();}
}
async function verifyBase(fs,base){const root=process.env.RUNNER_TEMP;assert.ok(root&&path.isAbsolute(root)&&!root.startsWith("\\\\"));const canonical=await fs.realpath(root);assert.ok(path.isAbsolute(base)&&path.basename(base).startsWith(PREFIX)&&path.dirname(base).toLowerCase()===canonical.toLowerCase()&&(await fs.realpath(base)).toLowerCase()===base.toLowerCase());}
async function child(){
 assert.ok(hosted()&&process.versions.electron);const [,,base,mode]=process.argv;assert.ok(modes.includes(mode));const fs=vaultFileSystem();await verifyBase(fs,base);const input=await readInput();
 const {app,safeStorage,BrowserWindow}=require("electron"),profile=path.join(base,"electron-profile"),logs=path.join(base,"logs"),crash=path.join(base,"crash");for(const dir of [profile,logs,crash])await fs.mkdir(dir,{recursive:true});
 app.setName("Phara-Synthetic-Live-Private-DPAPI-Only");app.setPath("userData",profile);app.setPath("sessionData",profile);app.setPath("logs",logs);app.setPath("crashDumps",crash);app.commandLine.appendSwitch("disable-background-networking");app.commandLine.appendSwitch("disable-gpu");
 try{await app.whenReady();assert.equal(BrowserWindow.getAllWindows().length,0);assert.equal(path.resolve(app.getPath("userData")).toLowerCase(),profile.toLowerCase());const codec=require(path.join(base,"codec.cjs")),verify=createLivePrivateTaskVerifier(codec,input),storage=await createHostedPrivateTaskFileFixture(base),provider=windowsSafeStorageProtector(safeStorage);const marker=await executePrivateLiveMode(codec,verify,storage,provider,mode);assert.equal(BrowserWindow.getAllWindows().length,0);console.log(`private-live-mode=${marker}`);app.exit(0);}catch{console.error(`private-live-mode-failed=${mode}`);app.exit(1);}
}
async function launch(input){
 assert.ok(hosted()&&!process.versions.electron);const codec=require("../../web/src/client-cache-domain.ts");fixtureConfig(codec,input);const fs=require("node:fs/promises"),root=await fs.realpath(process.env.RUNNER_TEMP),base=await fs.mkdtemp(path.join(root,PREFIX));await verifyBase(fs,base);const seen=new Set();
 try{await fs.mkdir(path.join(base,PRIVATE_FIXTURE_DIR),{mode:0o700});const esbuild=require("../../web/node_modules/esbuild");await esbuild.build({entryPoints:[path.resolve(__dirname,"../../web/src/client-cache-domain.ts")],bundle:true,format:"cjs",platform:"node",outfile:path.join(base,"codec.cjs")});const executable=require("electron");const bytes=Buffer.from(JSON.stringify(input),"utf8");
 try{for(let i=0;i<modes.length;i++)await new Promise((resolve,reject)=>{
  const env={...process.env};delete env.ELECTRON_RUN_AS_NODE;const p=spawn(executable,[__filename,base,modes[i]],{env,stdio:["pipe","pipe","pipe"],windowsHide:true});if(!p.pid||seen.has(p.pid)){p.kill();reject(Error("distinct fixture processes required"));return;}seen.add(p.pid);let output="",timedOut=false;
  const timer=setTimeout(()=>{timedOut=true;p.kill();},25_000);p.stdout.on("data",b=>{output+=b.toString();if(output.length>8192)p.kill();});p.stderr.on("data",()=>{});p.stdin.on("error",()=>{});p.once("error",()=>{clearTimeout(timer);reject(Error("fixture child unavailable"));});p.once("close",code=>{clearTimeout(timer);if(!timedOut&&code===0&&output.split(/\r?\n/).includes(`private-live-mode=${markers[i]}`)){console.log(`private-live-mode=${markers[i]}`);resolve();}else reject(Error(`fixture child failed: ${modes[i]}`));});p.stdin.end(bytes);
 });}finally{bytes.fill(0);}assert.equal(seen.size,modes.length);console.log("private-live-boundary: PASS (actual hosted DPAPI, distinct processes)");
 }finally{await verifyBase(fs,base);await fs.rm(base,{recursive:true,force:true});}
}
if(process.versions.electron)child().catch(()=>{console.error("private-live child refused");require("electron").app.exit(1);});else(async()=>{const mode=process.argv[2];if(mode==="hosted-dpapi"&&!hosted())throw Error("hosted required");if(!["synthetic","hosted-dpapi"].includes(mode))throw Error("fixture mode");const input=await readInput();if(mode==="synthetic")await synthetic(input);else await launch(input);})().catch(()=>{console.error("private-live-boundary: FAIL (redacted)");process.exitCode=1;});
