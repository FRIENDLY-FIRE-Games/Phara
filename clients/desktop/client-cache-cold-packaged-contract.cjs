"use strict";
// Test-only exact artifact contract. No production trust or Authenticode
// certificate. Ephemeral manifest signature belongs to disposable CI runner.
const assert=require("node:assert/strict"),path=require("node:path"),{createHash,createPublicKey,sign,verify}=require("node:crypto");
const PURPOSE="phara-cold-packaged-fixture-v1",APP_ID="games.friendlyfire.phara.coldcachefixture",PRODUCT="PharaColdCacheFixture",EXE=PRODUCT+".exe",INSTALLER=PRODUCT+"-Setup.exe",VERSION="45.8.2";
const PREFIX="phara-cache-dpapi-fixture-";
const ENTRIES=Object.freeze(["client-cache-cold-host-fixture.cjs","client-cache-cold-host-test-support.cjs","client-cache-cold-packaged-contract.cjs","client-cache-cold-packaged-main.cjs","client-cache-cold-packaged-preload.cjs","client-cache-cold-packaged.html","client-cache-private-dpapi-fixture.cjs","client-cache-private-draft.cjs","client-cache-store.cjs","codec.cjs","dock-layout.cjs","ipc-security.cjs","package.json","registry.cjs","server-url.cjs","update-source.cjs"].sort());
const DOMAIN=Buffer.from(PURPOSE+"\n"),MAX_MANIFEST=65536;
const hash=raw=>createHash("sha256").update(raw).digest("hex"),exact=(v,keys)=>v&&typeof v==="object"&&!Array.isArray(v)&&Object.getPrototypeOf(v)===Object.prototype&&Object.keys(v).sort().join("\0")===keys.slice().sort().join("\0");
const uuid=v=>typeof v==="string"&&/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/.test(v);
function hosted(env=process.env,platform=process.platform){return platform==="win32"&&env.GITHUB_ACTIONS==="true"&&env.RUNNER_ENVIRONMENT==="github-hosted"&&env.RUNNER_OS==="Windows"&&env.CI==="true"&&/^[0-9]+$/.test(env.GITHUB_RUN_ID??"")&&/^[0-9]+$/.test(env.GITHUB_RUN_ATTEMPT??"");}
function digestShape(v,name,max,min=1){
 assert.ok(exact(v,["name","size","sha256"])&&v.name===name&&Number.isSafeInteger(v.size)&&v.size>=min&&v.size<=max&&typeof v.sha256==="string"&&/^[a-f0-9]{64}$/.test(v.sha256));
 return {name:v.name,size:v.size,sha256:v.sha256};
}
function normalizedManifest(v){
 assert.ok(exact(v,["schema","purpose","nonce","appId","product","electron","installer","exe","archive","entries","runtime"])&&v.schema===1&&v.purpose===PURPOSE&&uuid(v.nonce)&&v.appId===APP_ID&&v.product===PRODUCT&&v.electron===VERSION&&Array.isArray(v.entries)&&v.entries.length===ENTRIES.length);
 const entries=ENTRIES.map((name,i)=>digestShape(v.entries[i],name,4*1024*1024));
 const exe=digestShape(v.exe,EXE,512*1024*1024,1000000),archive=digestShape(v.archive,"app.asar",16*1024*1024);
 assert.ok(Array.isArray(v.runtime)&&v.runtime.length>=2&&v.runtime.length<=512);
 const runtime=v.runtime.map(item=>{assert.ok(runtimeName(item?.name));return digestShape(item,item.name,512*1024*1024,0);});
 assert.deepEqual(runtime.map(r=>r.name),[...new Set(runtime.map(r=>r.name))].sort());
 assert.deepEqual(runtime.find(r=>r.name===EXE),exe);
 assert.deepEqual(runtime.find(r=>r.name==="resources/app.asar"),{...archive,name:"resources/app.asar"});
 return {schema:1,purpose:PURPOSE,nonce:v.nonce,appId:APP_ID,product:PRODUCT,electron:VERSION,
   installer:digestShape(v.installer,INSTALLER,512*1024*1024,1000000),exe,archive,entries,runtime};
}
function manifestBytes(v){const raw=Buffer.from(JSON.stringify(normalizedManifest(v)),"utf8");assert.ok(raw.length<=MAX_MANIFEST);return raw;}
function signManifest(v,key){assert.equal(key.asymmetricKeyType,"ed25519");const raw=manifestBytes(v);return {raw,signature:sign(null,Buffer.concat([DOMAIN,raw]),key)};}
function verifyManifest(raw,sig,publicKey,nonce){
 assert.ok(Buffer.isBuffer(raw)&&raw.length>0&&raw.length<=MAX_MANIFEST&&Buffer.isBuffer(sig)&&sig.length===64&&uuid(nonce));
 assert.ok(typeof publicKey==="string"&&publicKey.length<=256&&/^[A-Za-z0-9+/]+={0,2}$/.test(publicKey));
 const der=Buffer.from(publicKey,"base64");assert.ok(der.toString("base64")===publicKey);const key=createPublicKey({key:der,format:"der",type:"spki"});assert.equal(key.asymmetricKeyType,"ed25519");
 assert.ok(verify(null,Buffer.concat([DOMAIN,raw]),key,sig));const v=normalizedManifest(JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw)));assert.ok(raw.equals(manifestBytes(v))&&v.nonce===nonce);return v;
}
async function physicalFile(fs,file,max,min=1){
 const canonical=await fs.promises.realpath(file);assert.equal(path.resolve(canonical).toLowerCase(),path.resolve(file).toLowerCase());
 const pre=await fs.promises.lstat(file,{bigint:true});assert.ok(pre.isFile()&&!pre.isSymbolicLink()&&pre.size>=BigInt(min)&&pre.size<=BigInt(max));
 const h=await fs.promises.open(file,"r");try{
  const opened=await h.stat({bigint:true});assert.ok(opened.isFile()&&opened.dev===pre.dev&&opened.ino===pre.ino&&opened.size===pre.size);
  const digest=createHash("sha256");let size=0;for await(const chunk of h.createReadStream({autoClose:false})){size+=chunk.length;assert.ok(size<=max);digest.update(chunk);}
  const end=await h.stat({bigint:true}),last=await fs.promises.lstat(file,{bigint:true});assert.ok(size===Number(pre.size)&&end.dev===pre.dev&&end.ino===pre.ino&&end.size===pre.size&&end.mtimeMs===pre.mtimeMs&&last.dev===pre.dev&&last.ino===pre.ino&&last.mtimeMs===pre.mtimeMs&&last.size===pre.size);
  return {name:path.basename(file),size,sha256:digest.digest("hex")};
 }finally{await h.close();}
}
function runtimeName(value){return typeof value==="string"&&value.length<=240&&value.split("/").every(part=>part.length>=1&&/^[A-Za-z0-9_][A-Za-z0-9._ -]*$/.test(part)&&!/[. ]$/.test(part));}
async function runtimeTree(fs,root,{installed=false}={}){
 const files=[];let total=0;
 async function walk(directory,prefix){
  const canonical=await fs.promises.realpath(directory);assert.equal(canonical.toLowerCase(),directory.toLowerCase());
  const info=await fs.promises.lstat(directory);assert.ok(info.isDirectory()&&!info.isSymbolicLink());
  for(const entry of await fs.promises.readdir(directory,{withFileTypes:true})){
   const relative=prefix?prefix+"/"+entry.name:entry.name;assert.ok(runtimeName(relative)&&!entry.isSymbolicLink());
   const physical=path.join(directory,entry.name);
   if(entry.isDirectory()){await walk(physical,relative);continue;}
   assert.ok(entry.isFile());
   // NSIS writes exactly its own generated uninstaller, not part of the
   // pre-install runtime tree. Never execute it from this fixture.
   if(installed&&relative==="Uninstall "+PRODUCT+".exe")continue;
   const digest=await physicalFile(fs,physical,512*1024*1024,0);
   total+=digest.size;assert.ok(total<=1024*1024*1024&&files.length<512);
   files.push({...digest,name:relative});
  }
 }
 await walk(root,"");files.sort((a,b)=>a.name<b.name?-1:a.name>b.name?1:0);return files;
}
async function baseGuard(fs,base,env=process.env){
 assert.ok(hosted(env)&&typeof env.RUNNER_TEMP==="string"&&path.isAbsolute(env.RUNNER_TEMP)&&!env.RUNNER_TEMP.startsWith("\\\\")&&path.isAbsolute(base));
 const root=await fs.promises.realpath(env.RUNNER_TEMP),real=await fs.promises.realpath(base);
 assert.equal(root.toLowerCase(),path.dirname(real).toLowerCase());assert.equal(path.resolve(base).toLowerCase(),real.toLowerCase());
 assert.ok(path.basename(base).startsWith(PREFIX)&&!/[\s"]/u.test(base));const s=await fs.promises.lstat(base);assert.ok(s.isDirectory()&&!s.isSymbolicLink());return real;
}
function assertOrdinaryPackageExclusion(pkg){
 assert.ok(Array.isArray(pkg?.build?.files)&&pkg.build.files.every(name=>typeof name==="string"&&!/[*?{}\[\]!]/.test(name)));
 assert.ok(pkg.build.files.every(name=>!/(?:^|\/)client-cache-(?:cold-host|cold-packaged|private-dpapi)/.test(name)));
}
function packageMetadata(){return {name:"phara-cold-cache-disposable-fixture",version:"0.0.1",private:true,productName:PRODUCT,description:"Hosted synthetic cold private cache fixture only",author:"Phara fixture",main:"client-cache-cold-packaged-main.cjs"};}
module.exports={PURPOSE,APP_ID,PRODUCT,EXE,INSTALLER,VERSION,PREFIX,ENTRIES,MAX_MANIFEST,hash,uuid,hosted,manifestBytes,signManifest,verifyManifest,physicalFile,runtimeTree,baseGuard,assertOrdinaryPackageExclusion,packageMetadata};
