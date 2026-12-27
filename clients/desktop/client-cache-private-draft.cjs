"use strict";
// Fixture-only native-host draft. No server supplies this distinct authority
// today. Do not import from main/preload/renderer or write to any real vault.
const {createHash,createCipheriv,createDecipheriv,randomBytes}=require("node:crypto");
const PURPOSE="private-snapshot-draft-v1",MAX_PLAIN=96*1024,MAX_BODY=64*1024,MAX_WRAP=8192,MAX_TITLE=512,MAX_AGE=24*60*60*1000;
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
  const controller=new AbortController(),signal=AbortSignal.any([controller.signal,AbortSignal.timeout(10000)]),initial=generation;pending=controller;let plain,key,candidate,success=false;
  const check=()=>{if(signal.aborted||initial!==generation)throw unsafe();};
  const sample=()=>{const p=clockPoint(codec,clock());if(!p)throw unsafe();return p;};
  const proof=async()=>{check();const start=sample(),value=await abortable(verifyLive({key:structuredClone(k),operation,signal}),signal);check();const end=sample(),p=privateProof(codec,value,k,end);if(!p||!keep(start,end,p.receiptExpiresAt))throw unsafe();return {p,at:end};};
  try{
   if(operation==="remember"){plain=encodeSnapshot(codec,input);if(!plain||!eq(decodeSnapshot(codec,plain)?.target,k.target))return fallback;}
   const first=await proof();check();if(record){const age=elapsed(record.checked,first.at);if(age===undefined||Math.max(first.at.wallMs,record.checked.wallMs+age)>=first.p.receiptExpiresAt)throw unsafe();}if(await protector.available()!==true)throw unsafe();check();
   if(operation==="remember"){
    if(digest(plain)!==first.p.payloadDigest)throw unsafe();key=randomBytes(32);candidate={iv:randomBytes(12)};candidate.wrapped=await protector.wrap(key);check();if(!Buffer.isBuffer(candidate.wrapped)||!candidate.wrapped.length||candidate.wrapped.length>MAX_WRAP)throw unsafe();
    const c=createCipheriv("aes-256-gcm",key,candidate.iv);c.setAAD(aad(first.p));candidate.ciphertext=Buffer.concat([c.update(plain),c.final()]);candidate.tag=c.getAuthTag();
   }else{
    if(!record)return fallback;key=await protector.unwrap(record.wrapped);check();if(!Buffer.isBuffer(key)||key.length!==32)throw unsafe();const c=createDecipheriv("aes-256-gcm",key,record.iv);c.setAAD(aad(first.p));c.setAuthTag(record.tag);const partial=c.update(record.ciphertext);try{plain=Buffer.concat([partial,c.final()]);}finally{partial.fill(0);}
    if(digest(plain)!==first.p.payloadDigest||!eq(decodeSnapshot(codec,plain)?.target,k.target))throw unsafe();
   }
   const last=await proof();check();const finalClock=sample();if(!eq(first.p,last.p)||!keep(first.at,last.at,last.p.receiptExpiresAt)||!keep(last.at,finalClock,last.p.receiptExpiresAt))throw unsafe();
   if(operation==="remember"){wipe(record);candidate.checked=finalClock;record=candidate;candidate=undefined;success=true;return true;}
   const result=decodeSnapshot(codec,plain);if(!result)throw unsafe();check();record.checked=finalClock;success=true;return result;
  }catch{if(initial===generation)purge();return fallback;}
  finally{plain?.fill(0);if(Buffer.isBuffer(key))key.fill(0);wipe(candidate);if(pending===controller)pending=undefined;if(!success)controller.abort();}
 }
 // Synthetic inspection returns only ciphertext copies, never the clear data/key;
 // testing tamper and bounds is done externally on these copies, no disk I/O.
 return Object.freeze({remember:(target,input)=>run("remember",target,input),restore:target=>run("restore",target),invalidate, encryptedFixtureBytes:()=>record?Buffer.concat([record.iv,record.tag,record.wrapped,record.ciphertext]):undefined});
}
module.exports={PURPOSE,MAX_PLAIN,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,createPrivateSnapshotDraft};
