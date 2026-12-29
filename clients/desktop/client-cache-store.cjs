"use strict";
// Host-only proposed Windows UI restoration vault. Not imported by main/preload.
// A trusted host must supply the already-reviewed shared codec and live authority.
const path=require("node:path");
// Electron patches node:fs for virtual ASAR entries. A physical vault must never
// use virtual/archive path semantics. No fallback if native original-fs is absent.
function vaultFileSystem(runtime=process.versions,load=require){const api=load(runtime.electron?"original-fs":"node:fs");if(!api?.promises)throw Error("private-ui-cache-filesystem-unavailable");return api.promises;}
const fs=vaultFileSystem();
const {randomBytes,randomUUID,createCipheriv,createDecipheriv,createHash}=require("node:crypto");
const DIRECTORY="private-ui-restoration-v1",FILE="vault-v1.bin",SCHEMA=2;
const MAX_RECORDS=8,MAX_PLAIN=256*1024,MAX_ENVELOPE=384*1024,MAX_WRAPPED=8192,MAX_PENDING=16,MAX_AGE=24*60*60*1000;
const MAX_CLOCK_DRIFT=1000,LIVE_AGE=30_000;
const STAGING=/^\.vault-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.tmp$/;
const error=()=>Error("private-ui-cache-unavailable");
const safeInteger=(v,min=1,max=Number.MAX_SAFE_INTEGER)=>Number.isSafeInteger(v)&&v>=min&&v<=max;
const sha256=raw=>createHash("sha256").update(raw,"utf8").digest("hex");
const digest=v=>typeof v==="string"&&/^[0-9a-f]{64}$/.test(v);
const uuid=v=>typeof v==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v)&&v!=="00000000-0000-0000-0000-000000000000";
const exact=(value,names)=>{if(!value||typeof value!=="object"||![Object.prototype,null].includes(Object.getPrototypeOf(value)))return false;const props=Object.getOwnPropertyDescriptors(value),keys=Reflect.ownKeys(props);return keys.length===names.length&&keys.every(k=>typeof k==="string"&&names.includes(k)&&"value" in props[k]&&props[k].enumerable);};
function b64(raw,max,expected){if(typeof raw!=="string"||raw.length>Math.ceil(max/3)*4||!/^[A-Za-z0-9+/]+={0,2}$/.test(raw))throw error();const b=Buffer.from(raw,"base64");if(!b.length||b.length>max||expected!==undefined&&b.length!==expected||b.toString("base64")!==raw)throw error();return b;}
function windowsSafeStorageProtector(safeStorage,platform=process.platform){
 // Electron 45+ async provider; lazy initialization after ready. No deprecated
 // sync path, non-Windows, plaintext, or unavailable-provider fallback.
 const available=async()=>{try{return platform==="win32"&&typeof safeStorage?.isAsyncEncryptionAvailable==="function"&&typeof safeStorage.encryptStringAsync==="function"&&typeof safeStorage.decryptStringAsync==="function"&&await safeStorage.isAsyncEncryptionAvailable()===true;}catch{return false;}};
 return {available,async wrap(key){if(!await available()||!Buffer.isBuffer(key)||key.length!==32)throw error();const sealed=await safeStorage.encryptStringAsync(key.toString("base64"));if(!Buffer.isBuffer(sealed)||!sealed.length||sealed.length>MAX_WRAPPED)throw error();return sealed;},async unwrap(sealed){if(!await available()||!Buffer.isBuffer(sealed)||!sealed.length||sealed.length>MAX_WRAPPED)throw error();const opened=await safeStorage.decryptStringAsync(sealed);if(!exact(opened,["result","shouldReEncrypt"])||opened.shouldReEncrypt!==false)throw error();return b64(opened.result,32,32);}};
}
function clock(p){if(!exact(p,["bootId","wallMs","monoMs"])||!uuid(p.bootId)||!safeInteger(p.wallMs)||!safeInteger(p.monoMs,0))return;return {...p};}
function elapsed(a,b){if(!a||!b||a.bootId!==b.bootId||b.wallMs<a.wallMs||b.monoMs<a.monoMs)return;const dw=b.wallMs-a.wallMs,dm=b.monoMs-a.monoMs;if(Math.abs(dw-dm)>MAX_CLOCK_DRIFT)return;return Math.max(dw,dm);}
function authorized(codec,source,key){try{
 const s=source();if(!exact(s,["key","bindingId","sessionBinding","sessionEpoch","permissionEpoch","permissionLineage","sessionExpiresAt","receiptExpiresAt","previouslyAuthorized","metadataDigest","liveAuthorization","clock"])||!uuid(s.bindingId)||!uuid(s.sessionBinding)||!safeInteger(s.sessionEpoch)||!safeInteger(s.permissionEpoch)||!uuid(s.permissionLineage)||!safeInteger(s.receiptExpiresAt)||s.receiptExpiresAt>s.sessionExpiresAt||!safeInteger(s.sessionExpiresAt)||s.previouslyAuthorized!==true||!digest(s.metadataDigest))return;
 const bound=codec.validateCacheKey(s.key),id=bound&&codec.cacheKeyID(bound);if(!bound||bound.scope.authGeneration!==s.sessionEpoch||bound.scope.profile.platform!=="windows"||id!==codec.cacheKeyID(key))return;
 const checked=clock(s.liveAuthorization),now=clock(s.clock),age=elapsed(checked,now);if(age===undefined||age>LIVE_AGE)return;const effective=Math.max(now.wallMs,checked.wallMs+age);if(!safeInteger(effective)||effective>=s.receiptExpiresAt)return;
 return {key:bound,id,scopeId:codec.cacheScopeID(bound.scope),bindingId:s.bindingId,sessionBinding:s.sessionBinding,sessionEpoch:s.sessionEpoch,permissionEpoch:s.permissionEpoch,permissionLineage:s.permissionLineage,sessionExpiresAt:s.sessionExpiresAt,receiptExpiresAt:s.receiptExpiresAt,metadataDigest:s.metadataDigest,clock:now,effective};
}catch{return;}}
function sameAuthority(a,b){return !!b&&a.id===b.id&&a.bindingId===b.bindingId&&a.sessionBinding===b.sessionBinding&&a.sessionEpoch===b.sessionEpoch&&a.permissionEpoch===b.permissionEpoch&&a.permissionLineage===b.permissionLineage&&a.receiptExpiresAt===b.receiptExpiresAt&&a.sessionExpiresAt===b.sessionExpiresAt&&a.metadataDigest===b.metadataDigest&&elapsed(a.clock,b.clock)!==undefined&&b.effective>=a.effective;}
function aad(scopeId){return Buffer.from(JSON.stringify(["phara-private-ui-restoration",SCHEMA,scopeId]),"utf8");}
async function protect(protector,scopeId,plain){
 if(!await protector.available()||!Buffer.isBuffer(plain)||plain.length>MAX_PLAIN)throw error();const key=randomBytes(32),nonce=randomBytes(12); // fresh data key per atomic vault replacement
 try{const wrapper=await protector.wrap(key);if(!Buffer.isBuffer(wrapper)||!wrapper.length||wrapper.length>MAX_WRAPPED)throw error();const c=createCipheriv("aes-256-gcm",key,nonce);c.setAAD(aad(scopeId));const encrypted=Buffer.concat([c.update(plain),c.final()]);const envelope=Buffer.from(JSON.stringify({schema:SCHEMA,wrapped:wrapper.toString("base64"),nonce:nonce.toString("base64"),tag:c.getAuthTag().toString("base64"),ciphertext:encrypted.toString("base64")}),"utf8");if(envelope.length>MAX_ENVELOPE)throw error();return envelope;}
 finally{key.fill(0);}
}
async function unprotect(protector,scopeId,envelope){
 if(!await protector.available()||!Buffer.isBuffer(envelope)||!envelope.length||envelope.length>MAX_ENVELOPE)throw error();const e=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(envelope));if(!exact(e,["schema","wrapped","nonce","tag","ciphertext"])||e.schema!==SCHEMA)throw error();
 const wrapped=b64(e.wrapped,MAX_WRAPPED),nonce=b64(e.nonce,12,12),tag=b64(e.tag,16,16),ciphertext=b64(e.ciphertext,MAX_PLAIN);const key=await protector.unwrap(wrapped);let partial;
 try{if(!Buffer.isBuffer(key)||key.length!==32)throw error();const d=createDecipheriv("aes-256-gcm",key,nonce);d.setAAD(aad(scopeId));d.setAuthTag(tag);partial=d.update(ciphertext);return Buffer.concat([partial,d.final()]);}
 finally{if(Buffer.isBuffer(key))key.fill(0);partial?.fill(0);}
}
function decodeVault(codec,scopeId,plain){
 const v=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(plain));if(!exact(v,["schema","scope","records"])||v.schema!==SCHEMA||codec.cacheScopeID(v.scope)!==scopeId||!Array.isArray(v.records)||v.records.length>MAX_RECORDS)throw error();
 const records=[],seen=new Set();for(const r of v.records){
  if(!exact(r,["key","sessionBinding","sessionEpoch","permissionEpoch","permissionLineage","receiptExpiresAt","verifiedAt","expiresAt","sessionExpiresAt","metadataDigest","view"])||!uuid(r.sessionBinding)||!safeInteger(r.sessionEpoch)||!safeInteger(r.permissionEpoch)||!uuid(r.permissionLineage)||!safeInteger(r.receiptExpiresAt)||r.receiptExpiresAt>r.sessionExpiresAt||r.expiresAt>r.receiptExpiresAt||!safeInteger(r.verifiedAt)||!safeInteger(r.expiresAt)||!safeInteger(r.sessionExpiresAt)||!digest(r.metadataDigest)||r.expiresAt<=r.verifiedAt||r.expiresAt-r.verifiedAt>MAX_AGE||r.expiresAt>r.sessionExpiresAt)throw error();
  const key=codec.validateCacheKey(r.key),id=key&&codec.cacheKeyID(key),encoded=codec.encodeUIRestoration(r.view),view=encoded&&codec.decodeUIRestoration(encoded);if(!key||!id||seen.has(id)||codec.cacheScopeID(key.scope)!==scopeId||!view||sha256(encoded)!==r.metadataDigest||!codec.matchesRestore(key,view))throw error();seen.add(id);records.push({...r,key,view});
 }return {schema:SCHEMA,scope:codec.validateCacheScope(v.scope),records};
}
function encodeVault(v){const plain=Buffer.from(JSON.stringify(v),"utf8");if(plain.length>MAX_PLAIN){plain.fill(0);return;}return plain;}
function liveRecord(r,a){return r.sessionBinding===a.sessionBinding&&r.sessionEpoch===a.sessionEpoch&&r.permissionLineage===a.permissionLineage&&r.permissionEpoch===a.permissionEpoch&&r.receiptExpiresAt===a.receiptExpiresAt&&r.sessionExpiresAt===a.sessionExpiresAt&&r.verifiedAt<=a.effective&&r.expiresAt>a.effective;}
function samePath(a,b){return process.platform==="win32"?a.toLowerCase()===b.toLowerCase():a===b;}
// Use exact native integer identity, not rounded JS numbers; fail closed if
// the filesystem cannot supply a stable file ID. Codes contain no paths/data.
const PATH_CODES=new Set(["CACHE_DIR_SHAPE","CACHE_DIR_REALPATH","CACHE_DIR_CANONICAL","CACHE_DIR_ANCESTOR_STAT","CACHE_DIR_ANCESTOR_LINK","CACHE_DIR_IDENTITY","CACHE_FILE_STAT","CACHE_FILE_UNSAFE","CACHE_FILE_SIZE","CACHE_FILE_OPEN","CACHE_FILE_IDENTITY","CACHE_FILE_TRUNCATED","CACHE_FILE_CHANGED"]);
const OS_CODES=new Set(["ENOENT","EACCES","EPERM","ENOTDIR","EINVAL","EIO","EBUSY","UNKNOWN","ERR_INVALID_ARG_TYPE","ERR_INVALID_ARG_VALUE","ERR_INVALID_STATE"]);
function pathError(code,cause,depth){const e=error();e.code=code;if(OS_CODES.has(cause?.code))e.osCode=cause.code;if(Number.isInteger(depth)&&depth>=0&&depth<=64)e.depth=depth;return e;}
function pathDiagnostic(e){return PATH_CODES.has(e?.code)?[e.code,OS_CODES.has(e.osCode)?e.osCode:undefined,Number.isInteger(e.depth)&&e.depth>=0&&e.depth<=64?`depth-${e.depth}`:undefined].filter(Boolean).join("/"):OS_CODES.has(e?.code)?e.code:"redacted";}
function validIdentity(s){return !!s&&typeof s.dev==="bigint"&&s.dev>=0n&&typeof s.ino==="bigint"&&s.ino>0n;}
function sameIdentity(a,b){return validIdentity(a)&&validIdentity(b)&&a.dev===b.dev&&a.ino===b.ino;}
const nativeStat={bigint:true};
async function directoryIdentity(dir){
 const resolved=path.resolve(dir);if(!samePath(resolved,dir)||path.basename(dir)!==DIRECTORY)throw pathError("CACHE_DIR_SHAPE");let actual;
 try{actual=await fs.realpath(dir);}catch(e){throw pathError("CACHE_DIR_REALPATH",e);}
 if(typeof actual!=="string"||!samePath(actual,dir))throw pathError("CACHE_DIR_CANONICAL");
 // Reject symlink/junction ancestors, not just the leaf. Do not ignore drive root.
 let first,depth=0;for(let current=dir;;){let s;try{s=await fs.lstat(current,nativeStat);}catch(e){throw pathError("CACHE_DIR_ANCESTOR_STAT",e,depth);}
  if(!s.isDirectory()||s.isSymbolicLink())throw pathError("CACHE_DIR_ANCESTOR_LINK",undefined,depth);if(depth===0)first=s;const parent=path.dirname(current);if(parent===current)break;current=parent;depth++;
 }
 let last;try{last=await fs.lstat(dir,nativeStat);}catch(e){throw pathError("CACHE_DIR_IDENTITY",e);}
 if(!last.isDirectory()||last.isSymbolicLink()||!sameIdentity(first,last))throw pathError("CACHE_DIR_IDENTITY");return last;
}
async function regular(filename){let info;try{info=await fs.lstat(filename,nativeStat);}catch(e){if(e.code==="ENOENT")return;throw pathError("CACHE_FILE_STAT",e);}
 if(!info.isFile()||info.isSymbolicLink()||info.nlink!==1n||!validIdentity(info))throw pathError("CACHE_FILE_UNSAFE");return info;
}
async function boundedRead(filename){
 const pre=await regular(filename);if(!pre)return;if(pre.size<1n||pre.size>BigInt(MAX_ENVELOPE))throw pathError("CACHE_FILE_SIZE");let h;try{h=await fs.open(filename,"r");}catch(e){throw pathError("CACHE_FILE_OPEN",e);}try{
  const opened=await h.stat(nativeStat);if(!opened.isFile()||opened.nlink!==1n||!sameIdentity(pre,opened)||opened.size!==pre.size)throw pathError("CACHE_FILE_IDENTITY");const bytes=Buffer.alloc(Number(pre.size));let used=0;while(used<bytes.length){const {bytesRead}=await h.read(bytes,used,bytes.length-used,used);if(!bytesRead)throw pathError("CACHE_FILE_TRUNCATED");used+=bytesRead;}const after=await regular(filename),end=await h.stat(nativeStat);if(!after||!sameIdentity(pre,after)||!sameIdentity(pre,end)||end.size!==pre.size||after.size!==pre.size||end.mtimeMs!==pre.mtimeMs||after.mtimeMs!==pre.mtimeMs)throw pathError("CACHE_FILE_CHANGED");return bytes;
 }finally{await h.close();}
}
/**
 * One fixed encrypted vault for one currently authenticated scope. No IPC,
 * no path/key from renderer, no cold/offline auth, no installer data. Future
 * host supplies an app-private, already-created local directory and trusted
 * codec/current live authority. Foreign/corrupt vault fails closed until an
 * explicit host purge. Other scopes are not persistently retained in v1.
 */
class WindowsUIRestorationStore {
 constructor({directory,protector,codec,authority}){
  if(typeof directory!=="string"||!path.isAbsolute(directory)||path.basename(directory)!==DIRECTORY||directory.startsWith("\\\\")||!samePath(path.resolve(directory),directory))throw error();
  this.directory=directory;this.file=path.join(directory,FILE);this.protector=protector;this.codec=codec;this.authority=authority;this.tail=Promise.resolve();this.generation=0;this.queued=0;
 }
 _key(value){const key=this.codec.validateCacheKey(value);if(!key||key.scope.profile.platform!=="windows"||!['workspace-ui','messenger-ui'].includes(key.subject.kind))return;return key;}
 _assertCurrent(key,first,generation){if(generation!==this.generation)throw error();const a=authorized(this.codec,this.authority,key);if(!sameAuthority(first,a))throw error();return a;}
 async _current(key,first,generation){if(generation!==this.generation||!await this.protector.available())throw error();return this._assertCurrent(key,first,generation);}
 _submit(task){const next=this.tail.then(task,task);this.tail=next.then(()=>{},()=>{});return next;}
 _operation(value,work,fallback){let key,first;try{key=this._key(value);if(!key||this.queued>=MAX_PENDING)return Promise.resolve(fallback);first=authorized(this.codec,this.authority,key);if(!first)return Promise.resolve(fallback);}catch{return Promise.resolve(fallback);}
  const generation=this.generation;this.queued++;return this._submit(async()=>{try{await this._current(key,first,generation);return await work(key,first,generation);}catch{return fallback;}finally{this.queued--;}});
 }
 async _load(a){const dir=await directoryIdentity(this.directory),bytes=await boundedRead(this.file);if(!sameIdentity(dir,await directoryIdentity(this.directory)))throw pathError("CACHE_DIR_IDENTITY");if(!bytes)return {dir,vault:{schema:SCHEMA,scope:a.key.scope,records:[]}};let plain;try{plain=await unprotect(this.protector,a.scopeId,bytes);return {dir,vault:decodeVault(this.codec,a.scopeId,plain)};}finally{plain?.fill(0);}}
 read(value){return this._operation(value,async(key,first,generation)=>{
  const {vault}=await this._load(first),current=await this._current(key,first,generation),r=vault.records.find(item=>this.codec.cacheKeyID(item.key)===current.id);
  if(!r||!liveRecord(r,current)||r.permissionEpoch!==current.permissionEpoch||r.metadataDigest!==current.metadataDigest)return;
  this._assertCurrent(key,first,generation);return this.codec.validateUIRestoration(r.view);
 },undefined);}
 write(value,metadata){let raw;try{raw=this.codec.encodeUIRestoration(metadata);if(!raw)return Promise.resolve(false);}catch{return Promise.resolve(false);}
  return this._operation(value,async(key,first,generation)=>{
   const view=this.codec.decodeUIRestoration(raw);if(!view||sha256(raw)!==first.metadataDigest||!this.codec.matchesRestore(key,view))return false;
   const {dir,vault}=await this._load(first),current=await this._current(key,first,generation);
   const expiresAt=Math.min(current.receiptExpiresAt,current.effective+MAX_AGE);if(!safeInteger(expiresAt)||expiresAt<=current.effective)return false;
   vault.records=vault.records.filter(r=>this.codec.cacheKeyID(r.key)!==current.id&&liveRecord(r,current));vault.records.push({key,sessionBinding:current.sessionBinding,sessionEpoch:current.sessionEpoch,permissionEpoch:current.permissionEpoch,permissionLineage:current.permissionLineage,receiptExpiresAt:current.receiptExpiresAt,verifiedAt:current.effective,expiresAt,sessionExpiresAt:current.sessionExpiresAt,metadataDigest:current.metadataDigest,view});
   while(vault.records.length>MAX_RECORDS)vault.records.shift();let plain=encodeVault(vault);while(!plain&&vault.records.length>1){vault.records.shift();plain=encodeVault(vault);}if(!plain)return false;
   let encrypted;try{encrypted=await protect(this.protector,current.scopeId,plain);}finally{plain.fill(0);}
   const committed=await this._replace(dir,encrypted,key,first,generation);try{await this._current(key,first,generation);this._assertCurrent(key,first,generation);}catch{try{const info=await regular(this.file);if(info&&sameIdentity(info,committed)&&sameIdentity(dir,await directoryIdentity(this.directory)))await fs.unlink(this.file);}catch{/* stale encrypted vault still cannot be read; host purge required */}return false;}return true;
  },false);
 }
 async _replace(dir,encrypted,key,first,generation){
  if(!sameIdentity(dir,await directoryIdentity(this.directory)))throw pathError("CACHE_DIR_IDENTITY");const staging=path.join(this.directory,`.vault-${randomUUID()}.tmp`);let made=false,committed=false,handle;
  try{handle=await fs.open(staging,"wx",0o600);made=true;await handle.writeFile(encrypted);await handle.sync();await handle.close();handle=undefined;
   if(!sameIdentity(dir,await directoryIdentity(this.directory)))throw pathError("CACHE_DIR_IDENTITY");await regular(this.file);await this._current(key,first,generation);const identity=await regular(staging);if(!identity)throw error();await this._current(key,first,generation);this._assertCurrent(key,first,generation);await fs.rename(staging,this.file);committed=true;return identity;
  }finally{await handle?.close().catch(()=>{});if(made&&!committed)try{if(sameIdentity(dir,await directoryIdentity(this.directory))&&await regular(staging))await fs.unlink(staging);}catch{/* encrypted orphan, future host purge only */}}
 }
 /** Host-only logout/revoke/disposal. Cancels queued operations before removing exact owned files. */
 purge(){this.generation++;return this._submit(async()=>{try{
  const dir=await directoryIdentity(this.directory);if(await regular(this.file)){if(!sameIdentity(dir,await directoryIdentity(this.directory)))throw pathError("CACHE_DIR_IDENTITY");await fs.unlink(this.file);}const names=await fs.readdir(this.directory);if(names.length>MAX_PENDING+MAX_RECORDS+1)return false;
  for(const name of names){if(!STAGING.test(name))continue;const filename=path.join(this.directory,name);if(!sameIdentity(dir,await directoryIdentity(this.directory)))throw pathError("CACHE_DIR_IDENTITY");if(await regular(filename))await fs.unlink(filename);}
  return sameIdentity(dir,await directoryIdentity(this.directory));
 }catch{return false;}});}
}
module.exports={WindowsUIRestorationStore,windowsSafeStorageProtector,vaultFileSystem,pathDiagnostic,DIRECTORY,FILE,MAX_RECORDS,MAX_PLAIN,MAX_ENVELOPE,MAX_AGE};
