"use strict";
// Test-only client of actual loopback TLS Go fixture. No app, renderer, cookie
// jar, external URL, trusted OS CA change, persisted credential or reusable proof.
const https=require("node:https"),{randomUUID,createHash}=require("node:crypto"),assert=require("node:assert/strict");
const {PURPOSE,MAX_PLAIN,MAX_ENVELOPE,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,sealPrivateRecord,openPrivateRecord,encodePrivateEnvelope,decodePrivateEnvelope,wipePrivateRecord}=require("./client-cache-private-draft.cjs");
const PATH="/fixture/private-task-snapshot-proof-v1",DOCUMENT_PATH="/fixture/private-document-snapshot-proof-v1",DOCUMENT_ENVELOPE="private-document-snapshot-fixture-envelope-v1",MESSAGE_PATH="/fixture/private-message-snapshot-proof-v1",MESSAGE_ENVELOPE="private-message-snapshot-fixture-envelope-v1",MAX_RESPONSE=144*1024;
const fixtureKind=c=>Object.hasOwn(c??{},"messageId")?"message":Object.hasOwn(c??{},"documentId")?"document":"task";
const targetKeys=kind=>kind==="message"?["channelId","messageId"]:["spaceId",kind==="document"?"documentId":"taskId"];
const fixtureMarker=c=>fixtureKind(c)==="message"?"private-live-message-boundary":fixtureKind(c)==="document"?"private-live-document-boundary":"private-live-boundary";
const fail=()=>Error("private-live-fixture-unavailable"),hash=raw=>createHash("sha256").update(raw).digest("hex"),same=(a,b)=>JSON.stringify(a)===JSON.stringify(b);
function fixtureConfig(codec,value){
 const kind=fixtureKind(value),keys=targetKeys(kind);const c=codec.strictCacheObject(value,["origin","ca","cookie","serverScope","accountId","profileId","tabId",...keys,"version"]);if(!c||codec.canonicalCacheOrigin(c.origin)!==c.origin||!/^https:\/\/127\.0\.0\.1:[1-9][0-9]{3,4}$/.test(c.origin)||typeof c.ca!=="string"||c.ca.length>8192||!/^-----BEGIN CERTIFICATE-----\r?\n[\s\S]+\r?\n-----END CERTIFICATE-----\r?\n?$/.test(c.ca)||c.ca.indexOf("-----BEGIN CERTIFICATE-----",1)!==-1||typeof c.cookie!=="string"||!/^[A-Za-z0-9_-]{43}$/.test(c.cookie)||!codec.validCacheUUID(c.serverScope)||!codec.validCacheUUID(c.profileId)||!codec.validCacheUUID(c.tabId)||![c.accountId,c.version].every(v=>codec.validCacheInteger(v))||!keys.every(k=>kind==="message"?codec.validCacheUUID(c[k]):codec.validCacheInteger(c[k])))throw fail();
 return c;
}
function readBase64(value){if(typeof value!=="string"||value.length>Math.ceil(MAX_PLAIN/3)*4||!/^[A-Za-z0-9+/]+={0,2}$/.test(value))throw fail();const raw=Buffer.from(value,"base64");if(!raw.length||raw.length>MAX_PLAIN||raw.toString("base64")!==value){raw.fill(0);throw fail();}return raw;}
function requestTLS(config,body,path){return new Promise((resolve,reject)=>{
 const raw=Buffer.from(JSON.stringify(body),"utf8"),signal=AbortSignal.timeout(10_000);let done=false;const finish=(error,value)=>{if(done)return;done=true;error?reject(fail()):resolve(value);};
 const req=https.request(config.origin+path,{method:"POST",agent:false,ca:config.ca,rejectUnauthorized:true,signal,headers:{Origin:config.origin,"X-Phara-Account":String(config.accountId),Cookie:`__Host-phara_session=${config.cookie}`,"Content-Type":"application/json","Content-Length":raw.length,"Accept-Encoding":"identity"}},response=>{
  if(!response.socket.authorized||response.headers["cache-control"]!=="no-store"||![200,403].includes(response.statusCode)||response.statusCode===200&&response.headers["content-type"]!=="application/json"){response.destroy();finish(true);return;}
  let length=0;const chunks=[];response.on("data",chunk=>{length+=chunk.length;if(length>MAX_RESPONSE){response.destroy();finish(true);}else chunks.push(chunk);});response.on("error",()=>finish(true));response.on("aborted",()=>finish(true));response.on("end",()=>{try{if(response.statusCode===403){if(length!==0)throw fail();finish(false,{denied:true});return;}finish(false,JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(Buffer.concat(chunks))));}catch{finish(true);}});
 });req.on("error",()=>finish(true));req.end(raw);
});}
function createLivePrivateTaskVerifier(codec,input){return createPrivateVerifier(codec,input,"task");}
function createLivePrivateDocumentVerifier(codec,input){return createPrivateVerifier(codec,input,"document");}
function createLivePrivateMessageVerifier(codec,input){return createPrivateVerifier(codec,input,"message");}
function createLivePrivateVerifier(codec,input){return createPrivateVerifier(codec,input,fixtureKind(input));}
function createPrivateVerifier(codec,input,kind){const c=fixtureConfig(codec,input);if(fixtureKind(c)!==kind)throw fail();const keys=targetKeys(kind),fields=Object.fromEntries(keys.map(k=>[k,c[k]])),path=kind==="message"?MESSAGE_PATH:kind==="document"?DOCUMENT_PATH:PATH,target={kind,...fields,version:c.version};return async operation=>{
 if(!["enroll","inspect"].includes(operation))throw fail();const nonce=randomUUID(),r=await requestTLS(c,{nonce,operation,profileId:c.profileId,tabId:c.tabId,...fields,version:c.version},path);if(codec.strictCacheObject(r,["denied"])?.denied===true)return {denied:true};
 const p=codec.strictCacheObject(r,["nonce","purpose","origin","serverScope","profileId","tabId","accountId",...keys,"version","sessionBinding","sessionEpoch","authorityLineage","authorityEpoch","sessionExpiresAt","receiptExpiresAt","payloadDigest"],operation==="enroll"?["payload"]:[]);
 if(!p||p.nonce!==nonce||p.purpose!==PURPOSE||p.origin!==c.origin||p.serverScope!==c.serverScope||p.profileId!==c.profileId||p.tabId!==c.tabId||p.accountId!==c.accountId||!keys.every(k=>p[k]===c[k])||p.version!==c.version)throw fail();
 const key=snapshotKey(codec,{scope:{origin:p.origin,serverInstance:p.serverScope,profile:{platform:"windows",id:p.profileId},accountId:p.accountId,authGeneration:p.sessionEpoch},tabId:p.tabId,target});if(!key)throw fail();
 const proof=privateProof(codec,{purpose:p.purpose,status:"authorized",key,sessionBinding:p.sessionBinding,sessionEpoch:p.sessionEpoch,authorityLineage:p.authorityLineage,authorityEpoch:p.authorityEpoch,sessionExpiresAt:p.sessionExpiresAt,receiptExpiresAt:p.receiptExpiresAt,payloadDigest:p.payloadDigest},key,{wallMs:Date.now()});if(!proof)throw fail();
 if(operation==="inspect")return {proof};const raw=readBase64(p.payload);if(hash(raw)!==proof.payloadDigest||!same(decodeSnapshot(codec,raw)?.target,target)||kind==="document"&&!exactDocumentVector(codec,raw,target)||kind==="message"&&!exactMessageVector(codec,raw,target)){raw.fill(0);throw fail();}return {proof,raw};
};}
// Distinct test envelope marker and exact actual synthetic publication vector.
function exactDocumentVector(codec,raw,target){if(target?.kind!=="document")return false;const expected=encodeSnapshot(codec,{schema:1,target,title:"<Published fixture 🔒>",text:"First \"plain\"\n\n\n\nLast 🔒"});try{return !!expected&&Buffer.isBuffer(raw)&&raw.equals(expected);}finally{expected?.fill(0);}}
function exactMessageVector(codec,raw,target){if(target?.kind!=="message")return false;const expected=encodeSnapshot(codec,{schema:1,target,messageSeq:1,text:"<Plain fixture 🔒>"});try{return !!expected&&Buffer.isBuffer(raw)&&raw.equals(expected);}finally{expected?.fill(0);}}
function encodeFixtureEnvelope(record,format){const raw=encodePrivateEnvelope(record),value=JSON.parse(raw.toString("utf8"));const result=Buffer.from(JSON.stringify({...value,format}));if(result.length>MAX_ENVELOPE)throw fail();return result;}
function decodeFixtureEnvelope(codec,raw,format){try{if(!Buffer.isBuffer(raw)||raw.length>MAX_ENVELOPE||!raw.length)return;const value=JSON.parse(new TextDecoder("utf-8",{fatal:true}).decode(raw));if(value?.format!==format)return;const record=decodePrivateEnvelope(codec,Buffer.from(JSON.stringify({...value,format:PURPOSE})));if(!record)return;try{if(raw.equals(encodeFixtureEnvelope(record,format)))return record;}catch{}wipePrivateRecord(record);}catch{}}
const encodeDocumentEnvelope=r=>encodeFixtureEnvelope(r,DOCUMENT_ENVELOPE),decodeDocumentEnvelope=(c,r)=>decodeFixtureEnvelope(c,r,DOCUMENT_ENVELOPE);
const encodeMessageEnvelope=r=>encodeFixtureEnvelope(r,MESSAGE_ENVELOPE),decodeMessageEnvelope=(c,r)=>decodeFixtureEnvelope(c,r,MESSAGE_ENVELOPE);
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
   if(!Buffer.isBuffer(raw))throw fail();const value=decodeSnapshot(codec,raw);if(!value)throw fail();const kind=first.proof.key.target.kind,document=kind==="document",message=kind==="message";if(document&&!exactDocumentVector(codec,raw,first.proof.key.target)||message&&!exactMessageVector(codec,raw,first.proof.key.target))throw fail();record=await sealPrivateRecord(raw,first.proof,counted);const envelope=message?encodeMessageEnvelope(record):document?encodeDocumentEnvelope(record):encodePrivateEnvelope(record);assert.ok(!envelope.includes(raw)&&(!Object.hasOwn(value,"title")||!envelope.includes(Buffer.from(value.title)))&&!envelope.includes(Buffer.from(value.text))&&!envelope.includes(Buffer.from(first.proof.payloadDigest)));await storage.write(envelope);
   const last=await verify("inspect");assert.ok(!last.denied&&same(first.proof,last.proof));timely(last.proof.receiptExpiresAt);assert.equal(wrapped,1);return "write";
  }
  assert.equal(first.raw,undefined);const encrypted=await storage.read();record=first.proof.key.target.kind==="message"?decodeMessageEnvelope(codec,encrypted):first.proof.key.target.kind==="document"?decodeDocumentEnvelope(codec,encrypted):decodePrivateEnvelope(codec,encrypted);if(!record)throw fail();opened=await openPrivateRecord(record,first.proof,counted);assert.equal(unwrapped,1);
  const last=await verify("inspect");if(mode==="revoke"){assert.equal(last.denied,true);opened.fill(0);opened=undefined;await storage.purge();return "revoke-after-unwrap-no-release";}
  assert.ok(!last.denied&&same(first.proof,last.proof));timely(last.proof.receiptExpiresAt);const value=decodeSnapshot(codec,opened);assert.ok(value&&same(value.target,first.proof.key.target));assert.equal(hash(opened),last.proof.payloadDigest);if(first.proof.key.target.kind==="document"&&!exactDocumentVector(codec,opened,first.proof.key.target)||first.proof.key.target.kind==="message"&&!exactMessageVector(codec,opened,first.proof.key.target))throw fail();return "read";
 }catch(error){await storage.purge().catch(()=>{});throw error;}finally{raw?.fill(0);opened?.fill(0);wipePrivateRecord(record);}
}
module.exports={fixtureConfig,fixtureKind,fixtureMarker,createLivePrivateTaskVerifier,createLivePrivateDocumentVerifier,createLivePrivateMessageVerifier,createLivePrivateVerifier,exactDocumentVector,exactMessageVector,encodeDocumentEnvelope,decodeDocumentEnvelope,encodeMessageEnvelope,decodeMessageEnvelope,executePrivateLiveMode};
