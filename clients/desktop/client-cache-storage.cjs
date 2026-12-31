"use strict";
// Host-only review candidate. Never import from a preload or attach to IPC.
// A trusted main-process caller must own the verified private userData root,
// current exact server/profile/account binding and per-record live authority.
const fs=require('node:fs');
const path=require('node:path');
const crypto=require('node:crypto');
const MAX_FILE=256*1024, MAX_RECORDS=8, MAX_SCOPES=8;
const MAGIC=Buffer.from('PCC1'), UUID=/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const uuid=v=>typeof v==='string'&&UUID.test(v)&&v!=='00000000-0000-0000-0000-000000000000';
const positive=v=>Number.isSafeInteger(v)&&v>0;
function strict(v,required,optional=[]){
 if(!v||typeof v!=='object'||![Object.prototype,null].includes(Object.getPrototypeOf(v)))return false;
 const own=Object.getOwnPropertyDescriptors(v),keys=Reflect.ownKeys(own);
 return required.every(k=>Object.hasOwn(own,k))&&keys.every(k=>typeof k==='string'&&(required.includes(k)||optional.includes(k))&&'value' in own[k]&&own[k].enumerable);
}
function scopeID(s){
 if(!strict(s,['origin','serverInstance','profile','accountId','authGeneration'])||!strict(s.profile,['platform','id'])||s.profile.platform!=='windows'||!uuid(s.serverInstance)||!uuid(s.profile.id)||!positive(s.accountId)||!positive(s.authGeneration)||typeof s.origin!=='string'||s.origin.length>512||!s.origin.startsWith('https://')||/[\\\s\p{Cc}\p{Cf}]/u.test(s.origin))throw Error('cache-scope');
 const u=new URL(s.origin);if(u.origin!==s.origin||u.protocol!=='https:'||u.username||u.password||u.port==='0'||u.hostname.endsWith('.'))throw Error('cache-scope');
 return JSON.stringify([1,s.origin,s.serverInstance,'windows',s.profile.id,s.accountId,s.authGeneration]);
}
// Deliberately only workspace navigation restoration first. No arbitrary JSON,
// credentials, text, DTO body, renderer paths or unknown cache subject.
function descriptor(v,bound){
 if(!strict(v,['key','permissionGeneration'])||!positive(v.permissionGeneration)||!strict(v.key,['scope','tabId','subject'])||scopeID(v.key.scope)!==bound||!uuid(v.key.tabId)||!strict(v.key.subject,['kind','spaceId'])||v.key.subject.kind!=='workspace-ui'||!positive(v.key.subject.spaceId))throw Error('cache-key');
 const {tabId,subject}=v.key;
 return {id:JSON.stringify([tabId,subject.spaceId]),tabId,spaceId:subject.spaceId,permissionGeneration:v.permissionGeneration};
}
function dto(v,spaceId){
 if(!strict(v,['schema','type','view','spaceId'],['documentId','folderId','tasks','scroll'])||v.schema!==1||v.type!=='workspace'||v.spaceId!==spaceId||!['overview','documents','tasks'].includes(v.view))throw Error('cache-record');
 const out={schema:1,type:'workspace',view:v.view,spaceId};
 for(const field of ['documentId','folderId'])if(Object.hasOwn(v,field)){if(v.view!=='documents'||!positive(v[field]))throw Error('cache-record');out[field]=v[field];}
 if(Object.hasOwn(v,'tasks')){if(v.view!=='tasks'||!strict(v.tasks,['layout'],['cardId'])||!['table','board','timeline','links','settings'].includes(v.tasks.layout))throw Error('cache-record');out.tasks={layout:v.tasks.layout};if(Object.hasOwn(v.tasks,'cardId')){if(!positive(v.tasks.cardId))throw Error('cache-record');out.tasks.cardId=v.tasks.cardId;}}
 if(Object.hasOwn(v,'scroll')){if(!strict(v.scroll,['anchorId','offset'])||!positive(v.scroll.anchorId)||!Number.isSafeInteger(v.scroll.offset)||Math.abs(v.scroll.offset)>100000)throw Error('cache-record');out.scroll={anchorId:v.scroll.anchorId,offset:v.scroll.offset};}
 return out;
}
function exactDir(dir){const st=fs.lstatSync(dir);if(!st.isDirectory()||st.isSymbolicLink()||fs.realpathSync.native(dir)!==dir)throw Error('cache-directory');}
function exactFile(file){const st=fs.lstatSync(file);if(!st.isFile()||st.isSymbolicLink()||st.nlink!==1||fs.realpathSync.native(file)!==file)throw Error('cache-file');return st;}
function createWindowsCacheStorage({privateRoot,scope,safeStorage,authorize,maxRecords=MAX_RECORDS,maxBytes=MAX_FILE}){
 // safeStorage must be Electron main-process safeStorage (DPAPI on Windows).
 // Test injects synthetic provider only; this factory is not a runtime entry.
 if(typeof authorize!=='function'||!safeStorage?.isEncryptionAvailable?.()||typeof safeStorage.encryptString!=='function'||typeof safeStorage.decryptString!=='function'||!Number.isSafeInteger(maxRecords)||maxRecords<1||maxRecords>MAX_RECORDS||!Number.isSafeInteger(maxBytes)||maxBytes<512||maxBytes>MAX_FILE)throw Error('cache-unavailable');
 const bound=scopeID(scope),scopeHash=crypto.createHash('sha256').update(bound).digest('hex');
 if(typeof privateRoot!=='string'||!path.isAbsolute(privateRoot)||path.resolve(privateRoot)!==privateRoot)throw Error('cache-directory');
 exactDir(privateRoot);
 const dir=path.join(privateRoot,'client-cache-v1');
 try{fs.mkdirSync(dir,{mode:0o700});}catch(e){if(e.code!=='EEXIST')throw e;}exactDir(dir);
 const file=path.join(dir,scopeHash+'.pcc');
 const check=record=>{if(!safeStorage.isEncryptionAvailable()||authorize(Object.freeze({scopeID:bound,tabId:record.tabId,spaceId:record.spaceId,permissionGeneration:record.permissionGeneration}))!==true)throw Error('cache-locked');};
 function inventory(){
  exactDir(dir);
  // Single main-process owner only; interrupted encrypted staging of this
  // exact scope is disposable, never delete other scopes or unknown files.
  for(const name of fs.readdirSync(dir))if(name.startsWith('.'+scopeHash+'.')&&/^\.[a-f0-9]{64}\.[a-f0-9]{32}\.tmp$/.test(name)){const orphan=path.join(dir,name);exactFile(orphan);fs.unlinkSync(orphan);}
  const entries=fs.readdirSync(dir);if(entries.length>MAX_SCOPES)throw Error('cache-quota');
  for(const name of entries){if(!/^[a-f0-9]{64}\.pcc$/.test(name))throw Error('cache-incomplete');const st=exactFile(path.join(dir,name));if(st.size<1||st.size>MAX_FILE)throw Error('cache-file');}
  return entries;
 }
 const aad=(prefix,wrapped)=>Buffer.concat([Buffer.from('phara-client-cache-v1\n'+bound+'\n','utf8'),prefix,wrapped]);
 function validateSnapshot(raw){
  const s=JSON.parse(raw);if(!strict(s,['schema','records'])||s.schema!==1||!Array.isArray(s.records)||s.records.length>MAX_RECORDS)throw Error('cache-record');const seen=new Set();
  return s.records.map(r=>{if(!strict(r,['tabId','spaceId','permissionGeneration','value'])||!uuid(r.tabId)||!positive(r.spaceId)||!positive(r.permissionGeneration))throw Error('cache-record');const id=JSON.stringify([r.tabId,r.spaceId]);if(seen.has(id))throw Error('cache-record');seen.add(id);return {id,tabId:r.tabId,spaceId:r.spaceId,permissionGeneration:r.permissionGeneration,value:dto(r.value,r.spaceId)};});
 }
 function load(){
  const files=inventory(); if(!files.includes(path.basename(file))){if(files.length>=MAX_SCOPES)throw Error('cache-quota');const key=crypto.randomBytes(32);try{const wrapped=safeStorage.encryptString(key.toString('base64url'));if(!Buffer.isBuffer(wrapped)||!wrapped.length||wrapped.length>4096)throw Error('cache-key');return {key,wrapped,records:[]};}catch(e){key.fill(0);throw e;}}
  const st=exactFile(file);if(st.size>maxBytes)throw Error('cache-quota');const raw=fs.readFileSync(file);if(raw.length!==st.size||raw.length<35||!raw.subarray(0,4).equals(MAGIC))throw Error('cache-record');
  const len=raw.readUInt16BE(4);if(len<1||len>4096||raw.length<=34+len)throw Error('cache-record');const prefix=raw.subarray(0,6),wrapped=raw.subarray(6,6+len),nonce=raw.subarray(6+len,18+len),tag=raw.subarray(18+len,34+len),ciphertext=raw.subarray(34+len);
  const keyText=safeStorage.decryptString(wrapped);if(typeof keyText!=='string'||!/^[A-Za-z0-9_-]{43}$/.test(keyText))throw Error('cache-key');const key=Buffer.from(keyText,'base64url');if(key.length!==32||key.toString('base64url')!==keyText){key.fill(0);throw Error('cache-key');}
  let plain;try{const dec=crypto.createDecipheriv('aes-256-gcm',key,nonce);dec.setAAD(aad(prefix,wrapped));dec.setAuthTag(tag);plain=Buffer.concat([dec.update(ciphertext),dec.final()]);return {key,wrapped,records:validateSnapshot(plain.toString('utf8')),nonce:Buffer.from(nonce)};}catch(e){key.fill(0);throw e;}finally{plain?.fill(0);}
 }
 function seal(state,records){
  const raw=Buffer.from(JSON.stringify({schema:1,records:records.map(({id,...r})=>r)}));const prefix=Buffer.alloc(6);MAGIC.copy(prefix);prefix.writeUInt16BE(state.wrapped.length,4);
  let nonce=crypto.randomBytes(12);while(state.nonce?.equals(nonce))nonce=crypto.randomBytes(12);
  try{const cipher=crypto.createCipheriv('aes-256-gcm',state.key,nonce);cipher.setAAD(aad(prefix,state.wrapped));const body=Buffer.concat([cipher.update(raw),cipher.final()]);return Buffer.concat([prefix,state.wrapped,nonce,cipher.getAuthTag(),body]);}finally{raw.fill(0);}
 }
 function save(state,records,record){
  let bytes=seal(state,records);while(bytes.length>maxBytes&&records.length>1){records.pop();bytes=seal(state,records);}if(bytes.length>maxBytes)throw Error('cache-quota');
  check(record);inventory();const staging=path.join(dir,'.'+scopeHash+'.'+crypto.randomBytes(16).toString('hex')+'.tmp');let fd,created=false;
  try{fd=fs.openSync(staging,'wx',0o600);created=true;fs.writeFileSync(fd,bytes);fs.fsyncSync(fd);fs.closeSync(fd);fd=undefined;check(record);exactDir(dir);if(fs.existsSync(file))exactFile(file);fs.renameSync(staging,file);created=false;exactFile(file);try{check(record);}catch(e){exactFile(file);fs.unlinkSync(file);throw e;}}
  finally{if(fd!==undefined)fs.closeSync(fd);if(created){exactFile(staging);fs.unlinkSync(staging);}}
 }
 function withState(input,operation){let state;try{const record=descriptor(input,bound);check(record);state=load();check(record);return operation(state,record);}catch{return undefined;}finally{state?.key.fill(0);}}
 return Object.freeze({
  put(input,value){return withState(input,(state,r)=>{const entry={...r,value:dto(value,r.spaceId)};const records=[entry,...state.records.filter(v=>v.id!==r.id)].slice(0,maxRecords);save(state,records,r);return true;})===true;},
  read(input){return withState(input,(state,r)=>{const found=state.records.find(v=>v.id===r.id&&v.permissionGeneration===r.permissionGeneration);if(!found)return undefined;check(r);if(state.records[0]!==found)save(state,[found,...state.records.filter(v=>v!==found)],r);check(r);return dto(found.value,r.spaceId);});},
  // Host-owned revocation path, no renderer access; no recursive removal.
  purge(){try{inventory();if(fs.existsSync(file)){exactFile(file);fs.unlinkSync(file);}return true;}catch{return false;}}
 });
}
module.exports={createWindowsCacheStorage};
