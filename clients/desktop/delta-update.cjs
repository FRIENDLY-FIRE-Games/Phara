"use strict";
const fs=require("node:fs/promises");
const path=require("node:path");
const {createHash}=require("node:crypto");
const {canonicalOrigin}=require("./server-url.cjs");
const {validateRelease,downloadVerified,realDirectory,ordinaryFile,removeOwnedFile}=require("./release.cjs");
const {MAX_SIZE,scanBlocks,verifiedBlocks}=require("./delta-blockmap.cjs");
const CACHE_FILE="installer.cache", STAGE_FILE="installer.next", HEADER_MAX=4096;
const MAX_RANGES=64, MAX_DELTA_FRACTION=.5, IDLE_MS=60000, TOTAL_MS=30*60000;
function sessionCheck(signal){if(signal?.aborted)throw Error("session-expired");}
function unsafe(error){return ["session-expired","invalid-release-path","untrusted-release-origin","invalid-download-origin"].includes(error?.message);}
async function writeAll(file,bytes,offset){let n=0;while(n<bytes.length){const {bytesWritten}=await file.write(bytes,n,bytes.length-n,offset+n);if(!bytesWritten)throw Error("download-storage-failed");n+=bytesWritten;}}
async function readAll(file,length,offset){const bytes=Buffer.alloc(length);let n=0;while(n<length){const {bytesRead}=await file.read(bytes,n,length-n,offset+n);if(!bytesRead)throw Error("invalid-cache");n+=bytesRead;}return bytes;}
function identity(info){return {dev:info.dev,ino:info.ino,size:info.size,mtime:info.mtimeMs,ctime:info.ctimeMs};}
function sameIdentity(a,b){return a.dev===b.dev&&a.ino===b.ino&&a.size===b.size&&a.mtime===b.mtime&&a.ctime===b.ctime;}
async function ordinary(filename){await realDirectory(path.dirname(filename));try{return await ordinaryFile(filename);}catch(error){if(error.code==="ENOENT")return undefined;throw error;}}
async function safeDirectory(directory){await realDirectory(path.dirname(directory));await fs.mkdir(directory,{mode:0o700}).catch(error=>{if(error.code!=="EEXIST")throw error;});await realDirectory(directory);}
async function openCache(directory,release,key,signal){
 await safeDirectory(directory);const filename=path.join(directory,CACHE_FILE),before=await ordinary(filename);if(!before||before.size>MAX_SIZE+HEADER_MAX+4||before.size<5)throw Error("cache-missing");
 const file=await fs.open(filename,"r");try{
  const info=await file.stat();if(!info.isFile()||info.nlink!==1||info.ino!==before.ino||info.dev!==before.dev||info.size!==before.size)throw Error("unsafe-cache");
  const header=(await readAll(file,4,0)).readUInt32BE();if(!header||header>HEADER_MAX||4+header>=info.size)throw Error("invalid-cache");
  const old=JSON.parse((await readAll(file,header,4)).toString("utf8"));validateRelease(old,old.version,0,key);
  if(old.build>release.build||old.build===release.build&&(old.sha256!==release.sha256||old.size!==release.size)||old.size!==info.size-header-4)throw Error("invalid-cache");const position=header+4;
  const scan=await scanBlocks(file.createReadStream({start:position,end:info.size-1,autoClose:false,highWaterMark:256*1024}),old.size,signal);
  if(scan.sha256!==old.sha256)throw Error("invalid-cache");return {file,position,blocks:scan.blocks};
 }catch(error){await file.close();throw error;}
}
async function replaceCache(directory,installer,release,signal,{proof,beforeCommit,assertScope}={}){
 await safeDirectory(directory);const filename=path.join(directory,CACHE_FILE),staging=path.join(directory,STAGE_FILE);
 // No recursive cleanup or path from server metadata. Both names are fixed,
 // existing links/special files are rejected. Only one committed cache survives.
 await ordinary(filename);const stale=await ordinary(staging);if(stale)await removeOwnedFile(staging,stale,await realDirectory(directory));
 const meta={platform:release.platform,version:release.version,build:release.build,size:release.size,sha256:release.sha256,signature:release.signature,downloadPath:release.downloadPath};const json=Buffer.from(JSON.stringify(meta));if(json.length>HEADER_MAX)throw Error("invalid-cache");
 const header=Buffer.alloc(4);header.writeUInt32BE(json.length);let output,input,created,parent,owned=false;
 try{
  if(proof)await assertInstallerIdentity(installer,proof);
  parent=await realDirectory(directory);output=await fs.open(staging,"wx",0o600);owned=true;created=await output.stat();const installerInfo=await ordinary(installer);if(!installerInfo||installerInfo.size!==release.size)throw Error("invalid-package");input=await fs.open(installer,"r");const info=await input.stat();if(!info.isFile()||info.nlink!==1||!sameIdentity(identity(info),identity(installerInfo))||proof&&!sameIdentity(identity(info),proof.file))throw Error("invalid-package");
  await writeAll(output,header,0);await writeAll(output,json,4);let size=0;const sha=createHash("sha256");
  for await(const part of input.createReadStream({autoClose:false,highWaterMark:256*1024})){sessionCheck(signal);if(size+part.length>release.size)throw Error("invalid-package");sha.update(part);await writeAll(output,part,4+json.length+size);size+=part.length;}
  if(size!==release.size||sha.digest("hex")!==release.sha256)throw Error("invalid-package");sessionCheck(signal);await output.sync();await output.close();output=undefined;
  if(proof){await assertInstallerIdentity(installer,proof);await beforeCommit?.();await assertInstallerIdentity(installer,proof);sessionCheck(signal);}
  await ordinary(filename);const currentStage=await ordinary(staging),currentParent=await realDirectory(directory);if(!currentStage||currentStage.ino!==created.ino||currentStage.dev!==created.dev||currentParent.ino!==parent.ino||currentParent.dev!==parent.dev)throw Error("unsafe-update-path");sessionCheck(signal);assertScope?.();await fs.rename(staging,filename);owned=false;
 }finally{await input?.close().catch(()=>{});await output?.close().catch(()=>{});if(owned)await removeOwnedFile(staging,created,parent);}
}
function planBlocks(current,old){
 const byHash=new Map(old.map(block=>[`${block.length}:${block.sha256}`,block.offset]));const plan=[];let missing=0,ranges=0;
 for(const block of current){const oldOffset=byHash.get(`${block.length}:${block.sha256}`);if(oldOffset!==undefined){plan.push({...block,oldOffset});continue;}
  missing+=block.length;const prev=plan.at(-1);if(prev&&prev.oldOffset===undefined){prev.length+=block.length;}else{plan.push({offset:block.offset,length:block.length});ranges++;}}
 return {plan,missing,ranges};
}
async function range(fetcher,url,start,length,total,overall,source,deadline,append,idleMs){
 const controller=new AbortController(),signal=AbortSignal.any([overall,controller.signal]);let timer,reader,response,received=0;
 const watch=()=>{clearTimeout(timer);timer=setTimeout(()=>controller.abort(),idleMs);timer.unref?.();};
 const end=start+length-1;
 try{
  watch();response=await fetcher(url,{offset:start,end,signal});sessionCheck(source);if(deadline.aborted)throw Error("delta-timeout");
  if(response.status===401||response.status===403)throw Error("session-expired");
  const contentLength=response.headers.get("content-length"),encoding=response.headers.get("content-encoding");
  if(response.status!==206||response.headers.get("content-range")!==`bytes ${start}-${end}/${total}`||contentLength!==null&&(!/^\d+$/.test(contentLength)||Number(contentLength)!==length)||encoding&&encoding.toLowerCase()!=="identity"||!response.body)throw Error("invalid-delta-range");
  reader=response.body.getReader();while(true){const part=await reader.read();sessionCheck(source);if(deadline.aborted)throw Error("delta-timeout");if(part.done)break;if(!part.value?.length)continue;clearTimeout(timer);const bytes=Buffer.from(part.value);if(received+bytes.length>length)throw Error("invalid-delta-range");await append(bytes);received+=bytes.length;watch();}
  if(received!==length)throw Error("invalid-delta-range");
 }finally{clearTimeout(timer);controller.abort();if(reader){await reader.cancel().catch(()=>{});reader.releaseLock();}else await response?.body?.cancel().catch(()=>{});}
}
async function reconstruct(fetcher,release,directory,cacheDirectory,key,report,origin,{signal,idleMs=IDLE_MS,totalMs=TOTAL_MS}={}){
 if(canonicalOrigin(origin)!==origin||release.downloadPath!==`/api/client-releases/windows/${release.version}/download`)throw Error("invalid-download-origin");
 const target=verifiedBlocks(release,key);sessionCheck(signal);report({stage:"verifying"});const old=await openCache(cacheDirectory,release,key,signal);
 const output=path.join(directory,"Phara-Setup.exe");let file,created,parent,owned=false,complete=false;
 try{
  const {plan,missing,ranges}=planBlocks(target,old.blocks);if(missing>release.size*MAX_DELTA_FRACTION||ranges>MAX_RANGES)throw Error("delta-not-beneficial");
  const deadline=AbortSignal.timeout(totalMs),overall=signal?AbortSignal.any([signal,deadline]):deadline;
  parent=await realDirectory(directory);file=await fs.open(output,"wx",0o600);owned=true;created=await file.stat();let written=0,downloaded=0;const sha=createHash("sha256");
  const append=async bytes=>{sessionCheck(signal);if(deadline.aborted)throw Error("delta-timeout");if(written+bytes.length>release.size)throw Error("invalid-package");await writeAll(file,bytes,written);sha.update(bytes);written+=bytes.length;};
  if(missing)report({stage:"downloading",received:0,total:missing});
  for(const block of plan){sessionCheck(signal);if(block.offset!==written)throw Error("invalid-block-map");
   if(block.oldOffset!==undefined){const bytes=await readAll(old.file,block.length,old.position+block.oldOffset);if(createHash("sha256").update(bytes).digest("hex")!==block.sha256)throw Error("invalid-cache");await append(bytes);}
   else await range(fetcher,origin+release.downloadPath,block.offset,block.length,release.size,overall,signal,deadline,async bytes=>{await append(bytes);downloaded+=bytes.length;report({stage:"downloading",received:downloaded,total:missing});},idleMs);
  }
  report({stage:"verifying"});sessionCheck(signal);if(written!==release.size||downloaded!==missing||sha.digest("hex")!==release.sha256)throw Error("invalid-package");await file.close();file=undefined;complete=true;return output;
 }finally{await old.file.close().catch(()=>{});await file?.close().catch(()=>{});if(owned&&!complete)await removeOwnedFile(output,created,parent);}
}
function fallbackReason(error){
 // The renderer receives only stable categories, never OS errors, paths,
 // server responses, account information or other exception text.
 switch(error?.message){
 case "cache-missing":return "cache-missing";
 case "invalid-cache":return "cache-invalid";
 case "unsafe-cache":case "unsafe-update-path":return "cache-unavailable";
 case "invalid-block-map":case "invalid-block-map-signature":return "map-invalid";
 case "delta-not-beneficial":return "insufficient-reuse";
 case "invalid-delta-range":case "delta-timeout":return "range-failed";
 default:return "delta-failed";
 }
}
async function downloadWithDelta(fetcher,release,directory,cacheDirectory,key,report,origin,opts={}){
 // Authenticate the unchanged complete-file v1 signature at this boundary,
 // regardless of whether the optional map or previously cached file is valid.
 validateRelease(release,release.version,0,key);let installer,mode="delta",fallback,cache;
 const progress=event=>report({...event,mode,...(fallback?{fallback}:{}),...(cache?{cache}:{})});
 if(release.delta)try{installer=await reconstruct(fetcher,release,directory,cacheDirectory,key,progress,origin,opts);}catch(error){sessionCheck(opts.signal);if(unsafe(error))throw error;fallback=fallbackReason(error);}
 else fallback="map-missing";
 if(!installer){mode="full";await realDirectory(directory);installer=await downloadVerified(fetcher,release,directory,progress,origin,opts); }
 sessionCheck(opts.signal);await fetcher.assertSession?.();
 progress({stage:"caching"});
 try{await replaceCache(cacheDirectory,installer,release,opts.signal);cache="saved";}catch(error){sessionCheck(opts.signal);if(unsafe(error)||error?.message==="invalid-package")throw error;cache="unavailable";/* Optional cache storage may not block an independently verified installer. */}
 sessionCheck(opts.signal);await fetcher.assertSession?.();progress({stage:"verifying"});return installer;
}
async function cleanCacheStaging(directory){try{await realDirectory(path.dirname(directory));const parent=await realDirectory(directory),staging=path.join(directory,STAGE_FILE),info=await ordinary(staging);if(info)await removeOwnedFile(staging,info,parent);}catch{/* Cache is optional. Unknown files are not touched. */}}
async function verifyInstaller(filename,release,key,signal){
 validateRelease(release,release.version,0,key);sessionCheck(signal);const parent=await realDirectory(path.dirname(filename)),before=await ordinary(filename);if(!before||before.size!==release.size)throw Error("invalid-package");const file=await fs.open(filename,"r");
 try{const info=await file.stat();if(!info.isFile()||info.nlink!==1||!sameIdentity(identity(info),identity(before)))throw Error("invalid-package");let size=0;const sha=createHash("sha256");for await(const part of file.createReadStream({autoClose:false,highWaterMark:256*1024})){sessionCheck(signal);size+=part.length;if(size>release.size)throw Error("invalid-package");sha.update(part);}if(size!==release.size||sha.digest("hex")!==release.sha256||!sameIdentity(identity(await file.stat()),identity(before)))throw Error("invalid-package");sessionCheck(signal);const proof={file:identity(before),parent:{dev:parent.dev,ino:parent.ino}};await assertInstallerIdentity(filename,proof);return proof;}finally{await file.close();}
}
async function assertInstallerIdentity(filename,proof){const parent=await realDirectory(path.dirname(filename)),file=await ordinary(filename);if(!file||parent.dev!==proof.parent.dev||parent.ino!==proof.parent.ino||!sameIdentity(identity(file),proof.file))throw Error("invalid-package");}
// Local catalog bytes are untrusted. JSON.parse validates syntax; the token
// walk rejects duplicate object keys (including escaped aliases).
function parseSeedCatalog(text,version,key){
 const catalog=JSON.parse(text),stack=[];let previous;
 for(const token of text.match(/"(?:[^"\\]|\\.)*"|[{}\[\]:,]|[^{}\[\]:,\s"]+/g)||[]){
  if(token==="{")stack.push(new Set());else if(token==="[")stack.push(null);
  else if(token==="}"||token==="]")stack.pop();
  else if(token===":"){const keys=stack.at(-1),name=JSON.parse(previous);if(!keys||keys.has(name))throw Error("invalid-catalog");keys.add(name);}
  previous=token;
 }
 if(!catalog||Object.getPrototypeOf(catalog)!==Object.prototype||Object.keys(catalog).sort().join(",")!=="android,windows")throw Error("invalid-catalog");
 const value=catalog.windows;if(!value||Object.getPrototypeOf(value)!==Object.prototype||Object.keys(value).some(k=>!["platform","version","build","size","sha256","signature","delta"].includes(k)))throw Error("invalid-catalog");
 return validateRelease({...value,downloadPath:`/api/client-releases/windows/${version}/download`},version,0,key);
}
async function readSeedCatalog(filename,version,key,signal){
 if(path.basename(filename).toLowerCase()!=="latest.json")throw Error("invalid-catalog");
 sessionCheck(signal);const before=await ordinary(filename);if(!before||before.size<1||before.size>16384)throw Error("invalid-catalog");
 const file=await fs.open(filename,"r");try{
  const info=await file.stat();if(!info.isFile()||info.nlink!==1||!sameIdentity(identity(info),identity(before)))throw Error("invalid-catalog");
  const text=new TextDecoder("utf-8",{fatal:true}).decode(await readAll(file,before.size,0));
  const after=await ordinary(filename);if(!after||!sameIdentity(identity(after),identity(before))||!sameIdentity(identity(await file.stat()),identity(before)))throw Error("invalid-catalog");
  sessionCheck(signal);return parseSeedCatalog(text,version,key);
 }finally{await file.close();}
}
async function restoreInstallerCache(directory,installer,release,version,key,{signal,assertSession,assertScope}){
 if(path.basename(installer).toLowerCase()!=="phara-setup.exe")throw Error("invalid-package");
 validateRelease(release,version,0,key);assertScope();await assertSession();assertScope();
 const proof=await verifyInstaller(installer,release,key,signal);
 // Only verified bytes are copied into the sole atomic staging file; never
 // execute, rename, delete, or send the explicitly selected source.
 await replaceCache(directory,installer,release,signal,{proof,assertScope,beforeCommit:async()=>{assertScope();await assertSession();assertScope();}});
 assertScope();
}
function handoffDirectory(tempRoot,userData){return path.join(tempRoot,`phara-update-handoff-${createHash("sha256").update(path.resolve(userData)).digest("hex").slice(0,20)}`);}
async function cleanInstallerHandoff(tempRoot,userData,strict=false){
 const directory=handoffDirectory(tempRoot,userData),filename=path.join(directory,"Phara-Setup.exe");
 try{await realDirectory(tempRoot);let info;try{info=await realDirectory(directory);}catch(error){if(error.code==="ENOENT")return;throw error;}
  if(!info.isDirectory()||info.isSymbolicLink())throw Error("unsafe-handoff");const names=await fs.readdir(directory);if(names.some(name=>name!=="Phara-Setup.exe"))throw Error("unsafe-handoff");
  const installer=await ordinary(filename);if(installer)await removeOwnedFile(filename,installer,info);const current=await realDirectory(directory);if(current.dev!==info.dev||current.ino!==info.ino)throw Error("unsafe-handoff");await fs.rmdir(directory);
 }catch(error){if(strict)throw Error("download-storage-failed",{cause:error});}
}
async function prepareInstallerHandoff(tempRoot,userData){await realDirectory(tempRoot);await cleanInstallerHandoff(tempRoot,userData,true);const directory=handoffDirectory(tempRoot,userData);await fs.mkdir(directory,{mode:0o700});await realDirectory(directory);return directory;}
module.exports={restoreInstallerCache,parseSeedCatalog,readSeedCatalog,downloadWithDelta,planBlocks,cleanCacheStaging,verifyInstaller,assertInstallerIdentity,prepareInstallerHandoff,cleanInstallerHandoff};
