"use strict";
// Hosted-only builder/installer orchestration. Own unique fixture app,
// explicit package files and ephemeral integrity signature; not Authenticode.
const assert=require("node:assert/strict"),path=require("node:path"),fs=require("node:fs"),{spawn}=require("node:child_process"),{generateKeyPairSync,randomUUID}=require("node:crypto");
const C=require("./client-cache-cold-packaged-contract.cjs"),fsp=fs.promises;
function childEnv(extra={}){
 const env={};
 for(const k of ["PATH","Path","OS","PATHEXT","HOMEDRIVE","HOMEPATH","USERNAME","USERDOMAIN","ProgramData","CommonProgramFiles","SystemRoot","WINDIR","SystemDrive","ComSpec","COMSPEC","TEMP","TMP","HOME","USERPROFILE","LOCALAPPDATA","APPDATA","ProgramFiles","ProgramFiles(x86)","ProgramW6432","PROCESSOR_ARCHITECTURE","NUMBER_OF_PROCESSORS","RUNNER_TEMP","RUNNER_ENVIRONMENT","RUNNER_OS","GITHUB_ACTIONS","GITHUB_RUN_ID","GITHUB_RUN_ATTEMPT","CI","npm_config_cache","ELECTRON_CACHE","ELECTRON_BUILDER_CACHE","HTTPS_PROXY","HTTP_PROXY","NO_PROXY"]){
  if(process.env[k]!==undefined)env[k]=process.env[k];
 }
 return {...env,CSC_IDENTITY_AUTO_DISCOVERY:"false",...extra};
}
function run(file,args,{cwd,env=childEnv(),timeout=120000,label}={}){
 return new Promise((resolve,reject)=>{
  const p=spawn(file,args,{cwd,env,stdio:["ignore","pipe","pipe"],windowsHide:true});
  let bytes=0,failed=false,finished=false;
  const stop=()=>{failed=true;if(!finished)p.kill();};
  const timer=setTimeout(stop,timeout);
  for(const stream of [p.stdout,p.stderr])stream.on("data",chunk=>{bytes+=chunk.length;if(bytes>8*1024*1024)stop();});
  p.once("error",()=>{clearTimeout(timer);failed=true;reject(Error(label+" refused"));});
  p.once("close",code=>{finished=true;clearTimeout(timer);if(failed||code!==0)reject(Error(label+" refused (bounded/redacted)"));else resolve(p.pid);});
 });
}
async function archiveEntries(archive,stage){
 const asar=require("@electron/asar"),names=asar.listPackage(archive).map(name=>name.replaceAll("\\","/").replace(/^\/+/,"")).sort();
 assert.deepEqual(names,C.ENTRIES);
 const entries=[];
 for(const name of names){
  const raw=asar.extractFile(archive,name);assert.ok(raw.length>0&&raw.length<=4*1024*1024);
  if(name==="package.json"){
   const value=JSON.parse(raw);const expected=C.packageMetadata();
   for(const key of ["name","version","main","productName"])assert.equal(value[key],expected[key]);
   assert.ok(!value.dependencies||Object.keys(value.dependencies).length===0);
   assert.ok(!value.scripts||Object.keys(value.scripts).length===0);
  }else if(stage)assert.ok(raw.equals(await fsp.readFile(path.join(stage,name))));
  entries.push({name,size:raw.length,sha256:C.hash(raw)});
 }
 return entries;
}
function resultChecks(mode){
 return ["installed-identity","actual-file-guest-denial","no-guest-storage",...(mode==="write"?["actual-dpapi-write"]:["cold-no-witness-denial","actual-dpapi-read","stale-selection-denial","post-unwrap-denial-purge"]),"neutral-local-dom"];
}
async function runInstalled(base,manifest,pub,mode,installedExe){
 await C.baseGuard(fs,base);const resultPath=path.join(base,mode+"-result.json");
 assert.equal(await fsp.lstat(resultPath).then(()=>true,error=>error.code==="ENOENT"?false:Promise.reject(error)),false);
 const challenge=randomUUID();let pid;
 try{pid=await run(installedExe,[],{cwd:path.dirname(installedExe),env:childEnv({PHARA_COLD_FIXTURE_BASE:base,PHARA_COLD_FIXTURE_NONCE:manifest.nonce,PHARA_COLD_FIXTURE_CHALLENGE:challenge,PHARA_COLD_FIXTURE_MODE:mode,PHARA_COLD_FIXTURE_PUBLIC_KEY:pub}),timeout:60000,label:"installed "+mode});}
 catch(error){
  const phaseFile=path.join(base,mode+"-phase.txt");
  try{const info=await fsp.lstat(phaseFile);if(info.isFile()&&!info.isSymbolicLink()&&info.size<=32){const phase=await fsp.readFile(phaseFile,"utf8");if(["preflight","manifest","app-ready","provider","guest-window","guest-probe","write","read","stale","postcheck","result"].includes(phase))console.error("cold-installed-refused-phase="+mode+"/"+phase);}}catch{}
  throw error;
 }
 const info=await fsp.lstat(resultPath);assert.ok(info.isFile()&&!info.isSymbolicLink()&&info.size>0&&info.size<=4096);
 const result=JSON.parse(await fsp.readFile(resultPath,"utf8"));
 assert.deepEqual(result,{schema:1,purpose:C.PURPOSE,mode,challenge,pid,archive:manifest.archive.sha256,checks:resultChecks(mode)});
 console.log("cold-packaged-fixture=PASS-"+mode+" (actual installed binary, DPAPI, actual file-origin guest denied, synthetic authority)");
 return pid;
}
async function launch(){
 assert.ok(C.hosted(),"hosted-only disposable Windows fixture");
 C.assertOrdinaryPackageExclusion(require("./package.json"));
 const root=await fsp.realpath(process.env.RUNNER_TEMP),base=await fsp.mkdtemp(path.join(root,C.PREFIX));await C.baseGuard(fs,base);
 let stageName="prepare";
 try{
  const stage=path.join(base,"stage"),out=path.join(base,"dist"),install=path.join(base,"installed"),configPath=path.join(base,"builder.json");
  await fsp.mkdir(stage,{mode:0o700});
  const generated=new Set(["codec.cjs","package.json"]);
  for(const name of C.ENTRIES)if(!generated.has(name))await fsp.copyFile(path.join(__dirname,name),path.join(stage,name),fs.constants.COPYFILE_EXCL);
  await fsp.writeFile(path.join(stage,"package.json"),JSON.stringify(C.packageMetadata()),{flag:"wx",mode:0o600});
  const esbuild=require("../../web/node_modules/esbuild");
  await esbuild.build({entryPoints:[path.resolve(__dirname,"../../web/src/client-cache-domain.ts")],bundle:true,format:"cjs",platform:"node",outfile:path.join(stage,"codec.cjs")});
  assert.deepEqual((await fsp.readdir(stage)).sort(),C.ENTRIES);
  const pkg=require("electron/package.json"),builderPkg=require("electron-builder/package.json"),electronExe=require("electron");
  assert.equal(pkg.version,C.VERSION);assert.equal(builderPkg.version,"26.18.0");
  assert.ok(path.isAbsolute(electronExe)&&fs.existsSync(electronExe));
  const electronDist=path.dirname(electronExe),builderRoot=path.dirname(require.resolve("electron-builder/package.json")),bin=typeof builderPkg.bin==="string"?builderPkg.bin:builderPkg.bin["electron-builder"],builderCli=path.resolve(builderRoot,bin);
  assert.ok(builderCli.startsWith(builderRoot+path.sep)&&fs.existsSync(builderCli));
  const config={appId:C.APP_ID,productName:C.PRODUCT,electronVersion:C.VERSION,electronDist,asar:true,npmRebuild:false,forceCodeSigning:false,
    directories:{output:out},files:C.ENTRIES,
    win:{target:["nsis"],executableName:C.PRODUCT},nsis:{artifactName:C.INSTALLER,oneClick:true,perMachine:false,allowElevation:false,createDesktopShortcut:false,createStartMenuShortcut:false,runAfterFinish:false,packElevateHelper:false,deleteAppDataOnUninstall:false}};
  await fsp.writeFile(configPath,JSON.stringify(config),{flag:"wx",mode:0o600});
  stageName="fixture-nsis-build";console.log("cold-packaged-phase=fixture-nsis-build");
  await run(process.execPath,[builderCli,"--projectDir",stage,"--config",configPath,"--win","nsis","--x64","--publish","never"],{cwd:stage,timeout:240000,label:stageName});
  const unpacked=path.join(out,"win-unpacked"),installer=path.join(out,C.INSTALLER),exe=path.join(unpacked,C.EXE),archive=path.join(unpacked,"resources","app.asar");
  const nonce=randomUUID(),manifest={schema:1,purpose:C.PURPOSE,nonce,appId:C.APP_ID,product:C.PRODUCT,electron:C.VERSION,
    installer:await C.physicalFile(fs,installer,512*1024*1024,1000000),exe:await C.physicalFile(fs,exe,512*1024*1024,1000000),
    archive:await C.physicalFile(fs,archive,16*1024*1024),entries:await archiveEntries(archive,stage),runtime:await C.runtimeTree(fs,unpacked)};
  const keys=generateKeyPairSync("ed25519"),pub=keys.publicKey.export({format:"der",type:"spki"}).toString("base64"),signed=C.signManifest(manifest,keys.privateKey);
  await fsp.writeFile(path.join(base,"fixture-manifest.json"),signed.raw,{flag:"wx",mode:0o600});
  await fsp.writeFile(path.join(base,"fixture-manifest.sig"),signed.signature,{flag:"wx",mode:0o600});
  const exact=C.verifyManifest(signed.raw,signed.signature,pub,nonce);
  assert.deepEqual(await C.physicalFile(fs,installer,512*1024*1024,1000000),exact.installer);
  stageName="fixture-silent-install";console.log("cold-packaged-phase=fixture-silent-install");
  assert.equal(await fsp.lstat(install).then(()=>true,error=>error.code==="ENOENT"?false:Promise.reject(error)),false);
  await run(installer,["/S","/D="+install],{cwd:base,label:stageName});
  await C.baseGuard(fs,base);assert.equal((await fsp.realpath(install)).toLowerCase(),install.toLowerCase());
  const installedExe=path.join(install,C.EXE),installedArchive=path.join(install,"resources","app.asar");
  stageName="installed-runtime-integrity";
  assert.deepEqual(await C.physicalFile(fs,installedExe,512*1024*1024,1000000),exact.exe);
  assert.deepEqual(await C.physicalFile(fs,installedArchive,16*1024*1024),exact.archive);
  assert.deepEqual(await C.runtimeTree(fs,install,{installed:true}),exact.runtime);
  assert.deepEqual(await archiveEntries(installedArchive,stage),exact.entries);
  console.log("cold-packaged-fixture=PASS-integrity (ephemeral signed installer, EXE, ASAR and exact runtime tree; not Authenticode)");
  await fsp.mkdir(path.join(base,require("./client-cache-private-dpapi-fixture.cjs").MESSAGE_FIXTURE_DIR),{mode:0o700});
  stageName="installed-write";
  const first=await runInstalled(base,exact,pub,"write",installedExe);
  stageName="installed-read";
  const second=await runInstalled(base,exact,pub,"read",installedExe);assert.ok(first&&second&&first!==second);
  console.log("cold-packaged-fixture=PASS (distinct installed processes; actual DPAPI and file-origin guest denial; synthetic witness only)");
 }catch(error){throw Error("cold packaged fixture refused at "+stageName,{cause:error});}
 finally{
  // Installer registration exists only in this disposable hosted user's VM;
  // do not execute an unmanifested generated uninstaller or touch other apps.
  // Destroy only the exact owned temporary artifact/state root.
  await C.baseGuard(fs,base);await fsp.rm(base,{recursive:true,force:true});
 }
}
if(require.main===module)launch().catch(error=>{console.error(error.message);process.exitCode=1;});
module.exports={archiveEntries,resultChecks};
