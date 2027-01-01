"use strict";
// TEST-ONLY dormant host contract. No production transport, external witness,
// cache route, IPC registration, preload, packaging, renderer or real profile.
// The verifier/witness/echo adapters below are trusted synthetic fixture inputs.
const {randomUUID}=require("node:crypto");
const {verifyGuest}=require("./ipc-security.cjs");
const {getSessionCookie}=require("./update-source.cjs");
const {PURPOSE,MAX_ENVELOPE,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,sealPrivateRecord,openPrivateRecord,encodePrivateEnvelope,decodePrivateEnvelope,wipePrivateRecord}=require("./client-cache-private-draft.cjs");
const FORMAT="private-cold-recovery-fixture-v1",UNAVAILABLE=()=>Error("cold-private-fixture-unavailable"),same=(a,b)=>JSON.stringify(a)===JSON.stringify(b);
const bootId=randomUUID(),hostClock=()=>({bootId,wallMs:Date.now(),monoMs:Math.floor(performance.now())});
const must=value=>{if(!value)throw UNAVAILABLE();};
function recovery(codec,value){
 const r=codec.strictCacheObject(value,["scope","incarnation","generation","phase","workspaceLineage","messengerLineage","attempt"]);if(!r||r.phase!=="active"||!codec.validCacheInteger(r.generation))return;
 const ids=[r.scope,r.incarnation,r.workspaceLineage,r.messengerLineage,r.attempt];if(!ids.every(codec.validCacheUUID)||new Set(ids).size!==ids.length)return;
 return {scope:r.scope,incarnation:r.incarnation,generation:r.generation,phase:r.phase,workspaceLineage:r.workspaceLineage,messengerLineage:r.messengerLineage,attempt:r.attempt};
}
function exactEchoes(codec,value,expected){
 if(!Array.isArray(value)||value.length!==2)return false;
 return ["workspace","messenger"].every((service,i)=>{
  const e=codec.strictCacheObject(value[i],["service","scope","incarnation","generation","lineage"]);
  return !!e&&e.service===service&&e.scope===expected.scope&&e.incarnation===expected.incarnation&&e.generation===expected.generation&&e.lineage===expected[service+"Lineage"];
 });
}
function targetOf(codec,value){
 const t=codec.strictCacheObject(value,["kind","version"],["spaceId","taskId","documentId","channelId","messageId"]);if(!t||!codec.validCacheInteger(t.version))return;
 if(t.kind==="task"&&codec.strictCacheObject(value,["kind","spaceId","taskId","version"])&&codec.validCacheInteger(t.spaceId)&&codec.validCacheInteger(t.taskId))return {kind:t.kind,spaceId:t.spaceId,taskId:t.taskId,version:t.version};
 if(t.kind==="document"&&codec.strictCacheObject(value,["kind","spaceId","documentId","version"])&&codec.validCacheInteger(t.spaceId)&&codec.validCacheInteger(t.documentId))return {kind:t.kind,spaceId:t.spaceId,documentId:t.documentId,version:t.version};
 if(t.kind==="message"&&codec.strictCacheObject(value,["kind","channelId","messageId","version"])&&codec.validCacheUUID(t.channelId)&&codec.validCacheUUID(t.messageId))return {kind:t.kind,channelId:t.channelId,messageId:t.messageId,version:t.version};
}
function allowedRoute(entry,target){
 const url=new URL(entry.view.webContents.mainFrame.url),q=url.searchParams,msg=target.kind==="message",expected=msg?"messenger":"workspace",subject=msg?"channel":"space",id=msg?target.channelId:String(target.spaceId);
 if(url.hash||url.origin!==entry.server.origin||[...q.keys()].some(k=>![subject,"service","nativeInstance"].includes(k)))return false;
 if(q.getAll(subject).length!==1||q.get(subject)!==id||q.getAll("service").length>1||q.has("service")&&q.get("service")!==expected||q.getAll("nativeInstance").length>1||q.has("nativeInstance")&&q.get("nativeInstance")!==entry.tab.id)return false;
 return msg?["/messenger","/messenger/"].includes(url.pathname)&&entry.context?.service==="messenger":
  url.pathname==="/"&&(entry.context?.service===undefined||entry.context.service==="workspace")&&entry.context?.spaceId===target.spaceId;
}
function sample(codec,clock){const c=codec.strictCacheObject(clock(),["bootId","wallMs","monoMs"]);must(c&&codec.validCacheUUID(c.bootId)&&codec.validCacheInteger(c.wallMs)&&codec.validCacheInteger(c.monoMs,0));return c;}
function timely(a,b,expiry){
 if(a.bootId!==b.bootId||b.wallMs<a.wallMs||b.monoMs<a.monoMs)return false;
 const dw=b.wallMs-a.wallMs,dm=b.monoMs-a.monoMs;
 return Math.abs(dw-dm)<=1000&&Math.max(dw,dm)<=10000&&Math.max(b.wallMs,a.wallMs+Math.max(dw,dm))<expiry;
}
function abortable(promise,signal){
 if(signal.aborted)return Promise.reject(UNAVAILABLE());
 return new Promise((resolve,reject)=>{
  const stop=()=>reject(UNAVAILABLE());signal.addEventListener("abort",stop,{once:true});
  Promise.resolve(promise).then(resolve,reject).finally(()=>signal.removeEventListener("abort",stop));
 });
}
function boundProof(proof,r){return {...proof,coldRecovery:r};}
function encodeColdEnvelope(record){
 const e=JSON.parse(encodePrivateEnvelope(record).toString("utf8")),raw=Buffer.from(JSON.stringify({...e,format:FORMAT}),"utf8");
 must(raw.length<=MAX_ENVELOPE);return raw;
}
function decodeColdEnvelope(codec,raw){
 let record;try{
  must(Buffer.isBuffer(raw)&&raw.length>0&&raw.length<=MAX_ENVELOPE);
  const e=codec.strictCacheObject(JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw)),["format","iv","tag","wrapped","ciphertext"]);
  must(e?.format===FORMAT);
  record=decodePrivateEnvelope(codec,Buffer.from(JSON.stringify({...e,format:PURPOSE}),"utf8"));
  must(record&&raw.equals(encodeColdEnvelope(record)));return record;
 }catch{wipePrivateRecord(record);return undefined;}
}
// Fixture-only seeding helper, not a remember route. Caller is the owned test
// harness with an already authorized synthetic proof; no external enrollment.
async function sealColdFixture({enabled=false,codec,proof,recovery:rawRecovery,value,protector,clock=hostClock}){
 let plain,record;try{
  must(enabled===true);const r=recovery(codec,rawRecovery),now=sample(codec,clock),key=snapshotKey(codec,proof?.key);
  must(r&&key&&key.scope.profile.platform==="windows"&&key.scope.serverInstance===r.scope);
  const p=privateProof(codec,proof,key,now);
  must(p);plain=encodeSnapshot(codec,value);
  must(plain&&same(decodeSnapshot(codec,plain)?.target,key.target));
  record=await sealPrivateRecord(plain,boundProof(p,r),protector);
  return encodeColdEnvelope(record);
 }finally{plain?.fill(0);wipePrivateRecord(record);}
}
/**
 * One disposable encrypted record, restore-only host contract. The call
 * contains no guest args; context and selection are host fixture-owned.
 * readWitness/readEchoes are independently observed synthetic inputs, NOT
 * authenticated provider implementations. verifyLive MUST be independently
 * current to the selected exact synthetic session/ACL/record, not derived
 * from local cache or renderer hints. No offline or grant path.
 */
function createColdPrivateFixtureHost({enabled=false,codec,readContext,readWitness,readEchoes,verifyLive,storage,protector,clock=hostClock}={}){
 const configured=enabled===true&&!!codec&&[readContext,readWitness,readEchoes,verifyLive,clock,storage?.read,storage?.purge,protector?.available,protector?.unwrap].every(f=>typeof f==="function");
 let generation=0,closed=false,pending,cleanup;
 function capture(event){
  const c=readContext(event),entry=verifyGuest(event,c?.entry,c?.registry),server=entry.server,tab=entry.tab,frame=entry.view.webContents.mainFrame;
  const target=targetOf(codec,c.target);
  must(c.activeEntry===entry&&c.available===true&&c.validated===true&&!entry.error&&c.registry.get(server.id)===server&&c.registry.tab(server,tab.id)===tab&&c.session&&
    codec.canonicalCacheOrigin(server.origin)===server.origin&&codec.validCacheUUID(server.profileId)&&codec.validCacheUUID(tab.id)&&codec.validCacheInteger(c.epoch,0)&&
    codec.validCacheInteger(entry.documentGeneration,0)&&codec.validCacheInteger(c.selectionGeneration)&&entry.context?.signedIn===true&&codec.validCacheInteger(entry.context.accountId)&&
    target&&frame.url===event.senderFrame.url&&allowedRoute(entry,target));
  return {entry,server,tab,session:c.session,origin:server.origin,profileId:server.profileId,tabId:tab.id,accountId:entry.context.accountId,epoch:c.epoch,documentGeneration:entry.documentGeneration,selectionGeneration:c.selectionGeneration,url:frame.url,target};
 }
 function unchanged(a,b){
  return a.entry===b.entry&&a.server===b.server&&a.tab===b.tab&&a.session===b.session&&a.origin===b.origin&&a.profileId===b.profileId&&a.tabId===b.tabId&&
   a.accountId===b.accountId&&a.epoch===b.epoch&&a.documentGeneration===b.documentGeneration&&a.selectionGeneration===b.selectionGeneration&&a.url===b.url&&same(a.target,b.target);
 }
 function close(){closed=true;generation++;pending?.controller.abort();}
 function purge(){
  if(!configured)return Promise.resolve(false);
  if(!cleanup)cleanup=Promise.resolve().then(()=>storage.purge()).then(value=>value!==false,()=>false);
  return cleanup;
 }
 // Only trusted host may invalidate; no guest purge/storage API. Wait for
 // an in-flight storage/crypto call to finish before actual cleanup; the
 // synchronous closed/generation fence wins immediately.
 async function invalidate(){const previous=pending;close();if(previous)await previous.finished;return purge();}
 async function restore(event,...payload){
  if(!configured||closed||pending||payload.length!==0)return undefined;
  let original;try{original=capture(event);}catch{return undefined;}
  const controller=new AbortController(),signal=AbortSignal.any([controller.signal,AbortSignal.timeout(10000)]),initial=generation;
  let pinnedCookie,plain,encrypted,record,accessed=false,definitive=false,done;const finished=new Promise(resolve=>{done=resolve;});
  pending={controller,finished};const check=()=>must(!signal.aborted&&!closed&&generation===initial&&unchanged(original,capture(event)));
  const cookie=async()=>{check();const value=await abortable(getSessionCookie(original.session,original.origin),signal);check();must(value&&(pinnedCookie===undefined||pinnedCookie===value.value));pinnedCookie=value.value;};
  const observe=async phase=>{
   await cookie();const started=sample(codec,clock),challenge=randomUUID();
   const request={phase,challenge,signal};
   const w=codec.strictCacheObject(await abortable(readWitness(request),signal),["challenge","recovery"]);
   check();const r=w&&w.challenge===challenge&&recovery(codec,w.recovery);must(r);
   const e=codec.strictCacheObject(await abortable(readEchoes({...request,scope:r.scope}),signal),["challenge","echoes"]);
   check();must(e&&e.challenge===challenge&&exactEchoes(codec,e.echoes,r));
   const response=await abortable(verifyLive({...request,origin:original.origin,profileId:original.profileId,tabId:original.tabId,accountHint:original.accountId,
     target:{...original.target},cookie:pinnedCookie,session:original.session,recovery:{...r},assertCurrent:check}),signal);
   check();await cookie();
   if(codec.strictCacheObject(response,["status","challenge"])?.status==="denied"&&response.challenge===challenge){definitive=true;throw UNAVAILABLE();}
   const v=codec.strictCacheObject(response,["status","challenge","recovery","proof"]);
   must(v?.status==="authorized"&&v.challenge===challenge&&same(recovery(codec,v.recovery),r));
   const key=snapshotKey(codec,v.proof?.key),now=sample(codec,clock);
   must(key&&key.scope.origin===original.origin&&key.scope.profile.platform==="windows"&&key.scope.profile.id===original.profileId&&key.scope.accountId===original.accountId&&
    key.scope.serverInstance===r.scope&&key.tabId===original.tabId&&same(key.target,original.target));
   const p=privateProof(codec,v.proof,key,now);
   must(p&&timely(started,now,p.receiptExpiresAt));return {p,r,now};
  };
  try{
   const first=await observe("before");await cookie();check();
   accessed=true;encrypted=await storage.read();await cookie();check();
   must(timely(first.now,sample(codec,clock),first.p.receiptExpiresAt));
   record=decodeColdEnvelope(codec,encrypted);must(record);
   const counted={available:async()=>{await cookie();return protector.available();},unwrap:async wrapped=>{await cookie();let k;try{k=await protector.unwrap(wrapped);await cookie();return k;}catch(error){if(Buffer.isBuffer(k))k.fill(0);throw error;}}};
   plain=await openPrivateRecord(record,boundProof(first.p,first.r),counted,check);check();await cookie();
   const result=decodeSnapshot(codec,plain);must(result&&same(result.target,original.target));
   const last=await observe("after");await cookie();check();
   must(same(first.p,last.p)&&same(first.r,last.r)&&timely(first.now,last.now,last.p.receiptExpiresAt)&&timely(last.now,sample(codec,clock),last.p.receiptExpiresAt));
   // Trusted host-only result; no actual IPC or renderer. A future host must
   // repeat the final generation fence immediately before any actual reply.
   check();return result;
  }catch{
   if((accessed||definitive)&&generation===initial){close();await purge();}
   return undefined;
  }finally{
   plain?.fill(0);if(Buffer.isBuffer(encrypted))encrypted.fill(0);wipePrivateRecord(record);
   controller.abort();if(pending?.controller===controller)pending=undefined;done();
  }
 }
 return Object.freeze({restore,invalidate});
}
module.exports={FORMAT,createColdPrivateFixtureHost,sealColdFixture};
