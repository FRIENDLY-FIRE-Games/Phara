"use strict";
// Fixture-only native-host draft. No server supplies this distinct authority
// today. Do not import from main/preload/renderer or write to any real vault.
const {createHash,createCipheriv,createDecipheriv,randomBytes}=require("node:crypto");
const PURPOSE="private-snapshot-draft-v1",MAX_PLAIN=96*1024,MAX_BODY=64*1024,MAX_WRAP=8192,MAX_ENVELOPE=144*1024,MAX_TITLE=512,MAX_AGE=24*60*60*1000;
const digest=bytes=>createHash("sha256").update(bytes).digest("hex"),eq=(a,b)=>JSON.stringify(a)===JSON.stringify(b);
const unsafe=()=>Error("private-snapshot-unavailable");
function text(value,max){return typeof value==="string"&&value.length<=max&&!/[\u0000-\u0008\u000b-\u001f\u007f-\u009f\uD800-\uDFFF]/u.test(value)&&Buffer.byteLength(value,"utf8")<=max;}
function snapshotTarget(codec,value){
 const r=codec.strictCacheObject(value,["kind","version"],["spaceId","taskId","documentId","channelId","messageId"]);if(!r||!codec.validCacheInteger(r.version))return;
 if(r.kind==="task"&&codec.strictCacheObject(value,["kind","spaceId","taskId","version"])&&codec.validCacheInteger(r.spaceId)&&codec.validCacheInteger(r.taskId))return {kind:r.kind,spaceId:r.spaceId,taskId:r.taskId,version:r.version};
 if(r.kind==="document"&&codec.strictCacheObject(value,["kind","spaceId","documentId","version"])&&codec.validCacheInteger(r.spaceId)&&codec.validCacheInteger(r.documentId))return {kind:r.kind,spaceId:r.spaceId,documentId:r.documentId,version:r.version};
 if(r.kind==="message"&&codec.strictCacheObject(value,["kind","channelId","messageId","version"])&&codec.validCacheUUID(r.channelId)&&codec.validCacheUUID(r.messageId))return {kind:r.kind,channelId:r.channelId,messageId:r.messageId,version:r.version};
}
function snapshotKey(codec,value){try{const k=codec.strictCacheObject(value,["scope","tabId","target"]),scope=k&&codec.validateCacheScope(k.scope),target=k&&snapshotTarget(codec,k.target);if(scope&&scope.profile.platform!=="browser-memory"&&target&&codec.validCacheUUID(k.tabId))return {scope,tabId:k.tabId,target};}catch{return;}}
function encodeSnapshot(codec,value){try{
 const s=codec.strictCacheObject(value,["schema","target","text"],["title","messageSeq"]),target=s&&snapshotTarget(codec,s.target);if(!target||s.schema!==1||!text(s.text,MAX_BODY))return;
 let clean;if(target.kind==="message"){
  if(!codec.strictCacheObject(value,["schema","target","text","messageSeq"])||!codec.validCacheInteger(s.messageSeq)||[...s.text].length>4000)return;
  clean={schema:1,target,messageSeq:s.messageSeq,text:s.text};
 }else{
  if(!codec.strictCacheObject(value,["schema","target","title","text"])||!text(s.title,MAX_TITLE))return;
  clean={schema:1,target,title:s.title,text:s.text};
 }
 const bytes=Buffer.from(JSON.stringify(clean),"utf8");if(bytes.length<=MAX_PLAIN)return bytes;bytes.fill(0);
}catch{return;}}
function decodeSnapshot(codec,bytes){try{if(!Buffer.isBuffer(bytes)||bytes.length>MAX_PLAIN||!bytes.length)return;const s=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(bytes)),encoded=encodeSnapshot(codec,s);if(!encoded)return;try{if(bytes.equals(encoded))return s;}finally{encoded.fill(0);}}catch{return;}}
function clockPoint(codec,value){const c=codec.strictCacheObject(value,["bootId","wallMs","monoMs"]);if(c&&codec.validCacheUUID(c.bootId)&&codec.validCacheInteger(c.wallMs)&&codec.validCacheInteger(c.monoMs,0))return c;}
function elapsed(a,b){if(!a||!b||a.bootId!==b.bootId||b.wallMs<a.wallMs||b.monoMs<a.monoMs)return;const w=b.wallMs-a.wallMs,m=b.monoMs-a.monoMs;if(Math.abs(w-m)<=1000)return Math.max(w,m);}
// Deliberately incompatible with the existing UI receipt/grant. A future
// independent verifier MUST prove the exact private content digest and current
// per-object visibility/version under its real service ACL generation/lineage.
function privateProof(codec,value,key,now){try{
 const p=codec.strictCacheObject(value,["purpose","status","key","sessionBinding","sessionEpoch","authorityLineage","authorityEpoch","sessionExpiresAt","receiptExpiresAt","payloadDigest"]),k=p&&snapshotKey(codec,p.key);
 if(!p||!k||p.purpose!==PURPOSE||p.status!=="authorized"||!eq(k,key)||!codec.validCacheUUID(p.sessionBinding)||p.sessionEpoch!==k.scope.authGeneration||!codec.validCacheUUID(p.authorityLineage)||!codec.validCacheInteger(p.authorityEpoch)||!codec.validCacheInteger(p.sessionExpiresAt)||!codec.validCacheInteger(p.receiptExpiresAt)||p.receiptExpiresAt>p.sessionExpiresAt||p.receiptExpiresAt<=now.wallMs||p.receiptExpiresAt-now.wallMs>MAX_AGE||typeof p.payloadDigest!=="string"||!/^[a-f0-9]{64}$/.test(p.payloadDigest))return;
 return {purpose:PURPOSE,status:"authorized",key:k,sessionBinding:p.sessionBinding,sessionEpoch:p.sessionEpoch,authorityLineage:p.authorityLineage,authorityEpoch:p.authorityEpoch,sessionExpiresAt:p.sessionExpiresAt,receiptExpiresAt:p.receiptExpiresAt,payloadDigest:p.payloadDigest};
}catch{return;}}
function keep(a,b,expiry){const ms=elapsed(a,b);return ms!==undefined&&ms<=10_000&&Math.max(b.wallMs,a.wallMs+ms)<expiry;}
const aad=p=>Buffer.from(JSON.stringify([PURPOSE,p]),"utf8");
const wipe=r=>{for(const value of [r?.wrapped,r?.iv,r?.tag,r?.ciphertext])if(Buffer.isBuffer(value))value.fill(0);};
function validRecord(r){return Buffer.isBuffer(r?.iv)&&r.iv.length===12&&Buffer.isBuffer(r.tag)&&r.tag.length===16&&Buffer.isBuffer(r.wrapped)&&r.wrapped.length>0&&r.wrapped.length<=MAX_WRAP&&Buffer.isBuffer(r.ciphertext)&&r.ciphertext.length>0&&r.ciphertext.length<=MAX_PLAIN;}
// Crypto-only helpers for already validated HOST-private proof, shared by the
// synthetic in-memory model and the isolated hosted DPAPI persistence fixture.
// A structural proof alone is NOT authority; the caller must freshly verify it.
async function sealPrivateRecord(plain,p,protector,check=()=>{}){
 if(!Buffer.isBuffer(plain)||!plain.length||plain.length>MAX_PLAIN||p?.purpose!==PURPOSE||p.status!=="authorized"||digest(plain)!==p.payloadDigest)throw unsafe();
 const key=randomBytes(32),r={iv:randomBytes(12)};
 try{if(await protector.available()!==true)throw unsafe();check();r.wrapped=await protector.wrap(key);check();if(!Buffer.isBuffer(r.wrapped)||!r.wrapped.length||r.wrapped.length>MAX_WRAP)throw unsafe();const c=createCipheriv("aes-256-gcm",key,r.iv);c.setAAD(aad(p));r.ciphertext=Buffer.concat([c.update(plain),c.final()]);r.tag=c.getAuthTag();if(!validRecord(r))throw unsafe();return r;}catch(e){wipe(r);throw e;}finally{key.fill(0);}
}
async function openPrivateRecord(r,p,protector,check=()=>{}){
 if(!validRecord(r)||p?.purpose!==PURPOSE||p.status!=="authorized")throw unsafe();let key,plain,partial,success=false;
 try{if(await protector.available()!==true)throw unsafe();check();key=await protector.unwrap(r.wrapped);check();if(!Buffer.isBuffer(key)||key.length!==32)throw unsafe();const c=createDecipheriv("aes-256-gcm",key,r.iv);c.setAAD(aad(p));c.setAuthTag(r.tag);partial=c.update(r.ciphertext);plain=Buffer.concat([partial,c.final()]);if(digest(plain)!==p.payloadDigest)throw unsafe();success=true;return plain;}finally{if(Buffer.isBuffer(key))key.fill(0);partial?.fill(0);if(!success)plain?.fill(0);}
}
// Fixture envelope is distinct from metadata vault schema2 and contains no
// plaintext scope, digest or task fields. Strict bounded canonical base64 JSON.
function encodePrivateEnvelope(record){if(!validRecord(record))throw unsafe();const raw=Buffer.from(JSON.stringify({format:PURPOSE,iv:record.iv.toString("base64"),tag:record.tag.toString("base64"),wrapped:record.wrapped.toString("base64"),ciphertext:record.ciphertext.toString("base64")}),"utf8");if(raw.length>MAX_ENVELOPE)throw unsafe();return raw;}
function envelopePart(value,max,exact){if(typeof value!=="string"||value.length>Math.ceil(max/3)*4||!/^[A-Za-z0-9+/]+={0,2}$/.test(value))throw unsafe();const bytes=Buffer.from(value,"base64");if(!bytes.length||bytes.length>max||exact!==undefined&&bytes.length!==exact||bytes.toString("base64")!==value){bytes.fill(0);throw unsafe();}return bytes;}
function decodePrivateEnvelope(codec,raw){let r;try{if(!Buffer.isBuffer(raw)||!raw.length||raw.length>MAX_ENVELOPE)throw unsafe();const v=codec.strictCacheObject(JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw)),["format","iv","tag","wrapped","ciphertext"]);if(!v||v.format!==PURPOSE)throw unsafe();r={};r.iv=envelopePart(v.iv,12,12);r.tag=envelopePart(v.tag,16,16);r.wrapped=envelopePart(v.wrapped,MAX_WRAP);r.ciphertext=envelopePart(v.ciphertext,MAX_PLAIN);if(!raw.equals(encodePrivateEnvelope(r)))throw unsafe();return r;}catch{wipe(r);return undefined;}}

function abortable(promise,signal){if(signal.aborted)return Promise.reject(unsafe());return new Promise((resolve,reject)=>{const stop=()=>reject(unsafe());signal.addEventListener("abort",stop,{once:true});Promise.resolve(promise).then(resolve,reject).finally(()=>signal.removeEventListener("abort",stop));});}
/**
 * One bounded encrypted in-memory fixture record, no disk/storage path or IPC.
 * `verifyLive` is an explicit trusted host-side future interface; no existing
 * implementation. `protector` is fixture-supplied key wrap/unwrap, no actual
 * provider invoked, fallback or persistent keys. Never accept these from guest.
 */
function createPrivateSnapshotDraft({enabled=false,codec,scope,tabId,verifyLive,protector,clock}){
 const normalized=codec?.validateCacheScope(scope),configured=enabled===true&&normalized&&normalized.profile.platform!=="browser-memory"&&codec.validCacheUUID(tabId)&&typeof verifyLive==="function"&&typeof protector?.available==="function"&&typeof protector?.wrap==="function"&&typeof protector?.unwrap==="function"&&typeof clock==="function";
 let record,pending,generation=0,closed=false;
 function purge(){generation++;pending?.abort();wipe(record);record=undefined;}
 function invalidate(){closed=true;purge();}
 async function run(operation,target,input){const fallback=operation==="remember"?false:undefined;if(!configured||closed||pending)return fallback;const k=snapshotKey(codec,{scope:normalized,tabId,target});if(!k)return fallback;
  const controller=new AbortController(),signal=AbortSignal.any([controller.signal,AbortSignal.timeout(10000)]),initial=generation;pending=controller;let plain,candidate,success=false;
  const check=()=>{if(signal.aborted||initial!==generation)throw unsafe();};
  const sample=()=>{const p=clockPoint(codec,clock());if(!p)throw unsafe();return p;};
  const proof=async()=>{check();const start=sample(),value=await abortable(verifyLive({key:structuredClone(k),operation,signal}),signal);check();const end=sample(),p=privateProof(codec,value,k,end);if(!p||!keep(start,end,p.receiptExpiresAt))throw unsafe();return {p,at:end};};
  try{
   if(operation==="remember"){plain=encodeSnapshot(codec,input);if(!plain||!eq(decodeSnapshot(codec,plain)?.target,k.target))return fallback;}
   const first=await proof();check();if(record){const age=elapsed(record.checked,first.at);if(age===undefined||Math.max(first.at.wallMs,record.checked.wallMs+age)>=first.p.receiptExpiresAt)throw unsafe();}if(operation==="remember"){candidate=await sealPrivateRecord(plain,first.p,protector,check);check();}else{
    if(!record)return fallback;plain=await openPrivateRecord(record,first.p,protector,check);check();if(!eq(decodeSnapshot(codec,plain)?.target,k.target))throw unsafe();
   }
   const last=await proof();check();const finalClock=sample();if(!eq(first.p,last.p)||!keep(first.at,last.at,last.p.receiptExpiresAt)||!keep(last.at,finalClock,last.p.receiptExpiresAt))throw unsafe();
   if(operation==="remember"){wipe(record);candidate.checked=finalClock;record=candidate;candidate=undefined;success=true;return true;}
   const result=decodeSnapshot(codec,plain);if(!result)throw unsafe();check();record.checked=finalClock;success=true;return result;
  }catch{if(initial===generation)purge();return fallback;}
  finally{plain?.fill(0);wipe(candidate);if(pending===controller)pending=undefined;if(!success)controller.abort();}
 }
 // Synthetic inspection returns only ciphertext copies, never the clear data/key;
 // testing tamper and bounds is done externally on these copies, no disk I/O.
 return Object.freeze({remember:(target,input)=>run("remember",target,input),restore:target=>run("restore",target),invalidate, encryptedFixtureBytes:()=>record?Buffer.concat([record.iv,record.tag,record.wrapped,record.ciphertext]):undefined});
}
module.exports={PURPOSE,MAX_PLAIN,MAX_ENVELOPE,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,createPrivateSnapshotDraft,sealPrivateRecord,openPrivateRecord,encodePrivateEnvelope,decodePrivateEnvelope,wipePrivateRecord:wipe};
