"use strict";
// Test-only client of actual loopback TLS Go fixture. No app, renderer, cookie
// jar, external URL, trusted OS CA change, persisted credential or reusable proof.
const https=require("node:https"),{randomUUID,createHash}=require("node:crypto"),assert=require("node:assert/strict");
const {PURPOSE,MAX_PLAIN,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,sealPrivateRecord,openPrivateRecord,encodePrivateEnvelope,decodePrivateEnvelope,wipePrivateRecord}=require("./client-cache-private-draft.cjs");
const PATH="/fixture/private-task-snapshot-proof-v1",MAX_RESPONSE=144*1024;
const fail=()=>Error("private-live-fixture-unavailable"),hash=raw=>createHash("sha256").update(raw).digest("hex"),same=(a,b)=>JSON.stringify(a)===JSON.stringify(b);
function fixtureConfig(codec,value){
 const c=codec.strictCacheObject(value,["origin","ca","cookie","serverScope","accountId","profileId","tabId","spaceId","taskId","version"]);if(!c||codec.canonicalCacheOrigin(c.origin)!==c.origin||!/^https:\/\/127\.0\.0\.1:[1-9][0-9]{3,4}$/.test(c.origin)||typeof c.ca!=="string"||c.ca.length>8192||!/^-----BEGIN CERTIFICATE-----\r?\n[\s\S]+\r?\n-----END CERTIFICATE-----\r?\n?$/.test(c.ca)||c.ca.indexOf("-----BEGIN CERTIFICATE-----",1)!==-1||typeof c.cookie!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(c.cookie)||!codec.validCacheUUID(c.serverScope)||!codec.validCacheUUID(c.profileId)||!codec.validCacheUUID(c.tabId)||![c.accountId,c.spaceId,c.taskId,c.version].every(v=>codec.validCacheInteger(v)))throw fail();
 return c;
}
function readBase64(value){if(typeof value!=="string"||value.length>Math.ceil(MAX_PLAIN/3)*4||!/^[A-Za-z0-9+/]+={0,2}$/.test(value))throw fail();const raw=Buffer.from(value,"base64");if(!raw.length||raw.length>MAX_PLAIN||raw.toString("base64")!==value){raw.fill(0);throw fail();}return raw;}
function requestTLS(config,body){return new Promise((resolve,reject)=>{
 const raw=Buffer.from(JSON.stringify(body),"utf8"),signal=AbortSignal.timeout(10_000);let done=false;const finish=(error,value)=>{if(done)return;done=true;error?reject(fail()):resolve(value);};
 const req=https.request(config.origin+PATH,{method:"POST",agent:false,ca:config.ca,rejectUnauthorized:true,signal,headers:{Origin:config.origin,"X-Phara-Account":String(config.accountId),Cookie:`__Host-phara_session=${config.cookie}`,"Content-Type":"application/json","Content-Length":raw.length,"Accept-Encoding":"identity"}},response=>{
  if(!response.socket.authorized||response.headers["cache-control"]!=="no-store"||![200,403].includes(response.statusCode)||response.statusCode===200&&response.headers["content-type"]!=="application/json"){response.destroy();finish(true);return;}
  let length=0;const chunks=[];response.on("data",chunk=>{length+=chunk.length;if(length>MAX_RESPONSE){response.destroy();finish(true);}else chunks.push(chunk);});response.on("error",()=>finish(true));response.on("aborted",()=>finish(true));response.on("end",()=>{try{if(response.statusCode===403){if(length!==0)throw fail();finish(false,{denied:true});return;}finish(false,JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(Buffer.concat(chunks))));}catch{finish(true);}});
 });req.on("error",()=>finish(true));req.end(raw);
});}
function createLivePrivateTaskVerifier(codec,input){const c=fixtureConfig(codec,input),target={kind:"task",spaceId:c.spaceId,taskId:c.taskId,version:c.version};return async operation=>{
 if(!["enroll","inspect"].includes(operation))throw fail();const nonce=randomUUID(),r=await requestTLS(c,{nonce,operation,profileId:c.profileId,tabId:c.tabId,spaceId:c.spaceId,taskId:c.taskId,version:c.version});if(codec.strictCacheObject(r,["denied"])?.denied===true)return {denied:true};
 const p=codec.strictCacheObject(r,["nonce","purpose","origin","serverScope","profileId","tabId","accountId","spaceId","taskId","version","sessionBinding","sessionEpoch","authorityLineage","authorityEpoch","sessionExpiresAt","receiptExpiresAt","payloadDigest"],operation==="enroll"?["payload"]:[]);
 if(!p||p.nonce!==nonce||p.purpose!==PURPOSE||p.origin!==c.origin||p.serverScope!==c.serverScope||p.profileId!==c.profileId||p.tabId!==c.tabId||p.accountId!==c.accountId||p.spaceId!==c.spaceId||p.taskId!==c.taskId||p.version!==c.version)throw fail();
 const key=snapshotKey(codec,{scope:{origin:p.origin,serverInstance:p.serverScope,profile:{platform:"windows",id:p.profileId},accountId:p.accountId,authGeneration:p.sessionEpoch},tabId:p.tabId,target});if(!key)throw fail();
 const proof=privateProof(codec,{purpose:p.purpose,status:"authorized",key,sessionBinding:p.sessionBinding,sessionEpoch:p.sessionEpoch,authorityLineage:p.authorityLineage,authorityEpoch:p.authorityEpoch,sessionExpiresAt:p.sessionExpiresAt,receiptExpiresAt:p.receiptExpiresAt,payloadDigest:p.payloadDigest},key,{wallMs:Date.now()});if(!proof)throw fail();
 if(operation==="inspect")return {proof};const raw=readBase64(p.payload);if(hash(raw)!==proof.payloadDigest||!same(decodeSnapshot(codec,raw)?.target,target)){raw.fill(0);throw fail();}return {proof,raw};
};}
// All modes run the same actual wire adapter and AEAD core. Only the provider
// and encrypted storage differ between local synthetic and hosted actual DPAPI.
async function executePrivateLiveMode(codec,verify,storage,provider,mode){
 const startWall=Date.now(),startMono=performance.now();let raw,record,opened,wrapped=0,unwrapped=0;
 const counted={available:()=>provider.available(),wrap:key=>{wrapped++;return provider.wrap(key);},unwrap:bytes=>{unwrapped++;return provider.unwrap(bytes);}};
 const timely=expiry=>{const wall=Date.now(),mono=performance.now()-startMono,elapsed=wall-startWall;if(elapsed<0||mono<0||Math.abs(elapsed-mono)>1000||Math.max(elapsed,mono)>20_000||Math.max(wall,startWall+mono)>=expiry)throw fail();};
 try{
  if(!["write","read","revoke","expired"].includes(mode))throw fail();const first=await verify(mode==="write"?"enroll":"inspect");
  if(mode==="expired"){assert.equal(first.denied,true);assert.equal(unwrapped,0);await storage.purge();return "expired-before-unwrap";}
  if(first.denied||!first.proof)throw fail();if(mode==="write")raw=first.raw;timely(first.proof.receiptExpiresAt);
  if(mode==="write"){
   if(!Buffer.isBuffer(raw))throw fail();const value=decodeSnapshot(codec,raw);if(!value)throw fail();record=await sealPrivateRecord(raw,first.proof,counted);const envelope=encodePrivateEnvelope(record);assert.ok(!envelope.includes(raw)&&!envelope.includes(Buffer.from(value.title))&&!envelope.includes(Buffer.from(value.text))&&!envelope.includes(Buffer.from(first.proof.payloadDigest)));await storage.write(envelope);
   const last=await verify("inspect");assert.ok(!last.denied&&same(first.proof,last.proof));timely(last.proof.receiptExpiresAt);assert.equal(wrapped,1);return "write";
  }
  assert.equal(first.raw,undefined);const encrypted=await storage.read();record=decodePrivateEnvelope(codec,encrypted);if(!record)throw fail();opened=await openPrivateRecord(record,first.proof,counted);assert.equal(unwrapped,1);
  const last=await verify("inspect");if(mode==="revoke"){assert.equal(last.denied,true);opened.fill(0);opened=undefined;await storage.purge();return "revoke-after-unwrap-no-release";}
  assert.ok(!last.denied&&same(first.proof,last.proof));timely(last.proof.receiptExpiresAt);const value=decodeSnapshot(codec,opened);assert.ok(value&&same(value.target,first.proof.key.target));assert.equal(hash(opened),last.proof.payloadDigest);return "read";
 }catch(error){await storage.purge().catch(()=>{});throw error;}finally{raw?.fill(0);opened?.fill(0);wipePrivateRecord(record);}
}
module.exports={fixtureConfig,createLivePrivateTaskVerifier,executePrivateLiveMode};
