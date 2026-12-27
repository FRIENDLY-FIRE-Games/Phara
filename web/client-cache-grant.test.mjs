import test from "node:test";
import assert from "node:assert/strict";
import {generateKeyPairSync,sign,verify} from "node:crypto";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/client-cache-grant.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {validateCacheGrant,decodeCacheGrant,canonicalGrantBytes,decideCacheRead,GRANT_MAX_MS,GRANT_MAX_BYTES}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope={origin:"https://grant-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"android",id:id(2)},accountId:7,authGeneration:3};
const key={scope,tabId:id(3),subject:{kind:"messenger-ui",channelId:id(4)}};
const otherKey={...key,subject:{kind:"messenger-ui",channelId:id(5)}};
const now=1_800_000_000_000,boot=id(7),point=(delta=0)=>({bootId:boot,wallMs:now+delta,monoMs:100_000+delta});
const record={key,permissionGeneration:9};
const p={schema:1,purpose:"phara-cache-read-v1",grantId:id(8),keyId:id(9),scope,sessionBinding:id(10),revocationGeneration:11,issuedAt:now,expiresAt:now+GRANT_MAX_MS,sessionExpiresAt:now+3_600_000,records:[record]};
// Ephemeral synthetic Ed25519 fixture; no real key, storage, server or credentials.
const {privateKey,publicKey}=generateKeyPairSync("ed25519");
const envelope=(payload=p)=>({algorithm:"ed25519-v1",payload,signature:sign(null,canonicalGrantBytes(payload),privateKey).toString("base64url")});
const grant=envelope();
const snap=()=>({scope,bindingId:id(12),sessionBinding:p.sessionBinding,sessionExpiresAt:p.sessionExpiresAt,revocationGeneration:p.revocationGeneration,revoked:false,record:{...record,previouslyAuthorized:true},clock:point(5_000),grantReceipt:{grantId:p.grantId,received:point(1000),highWater:point(3000)},pinnedKeyId:p.keyId});
function fixture(state=snap(),duringVerify){let calls=0,lastInput;const source={snapshot:()=>state,verifySignature:async input=>{calls++;lastInput=input;const valid=input.expectedKeyId===p.keyId&&input.algorithm==="ed25519-v1"&&verify(null,input.message,publicKey,Buffer.from(input.signature,"base64url"));if(duringVerify)duringVerify(state);return valid;}};return {state,source,calls:()=>calls,input:()=>lastInput};}
const status=async(k,f,g=grant,allow=true)=>(await decideCacheRead(k,f.source,g,allow)).status;
test("strict canonical bounded signed envelope: exact scope records, duplicate/foreign IDs and unknown payloads rejected",()=>{
 assert.ok(validateCacheGrant(grant));assert.ok(decodeCacheGrant(JSON.stringify(grant)));
 const second={key:otherKey,permissionGeneration:10},a={...p,records:[record,second]},b={...p,records:[second,record]};assert.deepEqual(canonicalGrantBytes(a),canonicalGrantBytes(b));assert.equal(envelope(a).signature,envelope(b).signature);
 for(const bad of [{...p,purpose:"network-write"},{...p,schema:2},{...p,keyId:"https://evil.invalid/key"},{...p,token:"secret"},{...p,expiresAt:p.issuedAt},{...p,expiresAt:p.issuedAt+GRANT_MAX_MS+1},{...p,sessionExpiresAt:p.expiresAt-1},{...p,revocationGeneration:0},{...p,records:[]},{...p,records:[record,record]},{...p,records:[{key:{...key,scope:{...scope,origin:"https://grant-fixture.invalid:9443"}},permissionGeneration:9}]},{...p,records:Array.from({length:17},(_,i)=>({key:{...key,tabId:id(100+i)},permissionGeneration:9}))},{...p,records:[{...record,permissionGeneration:0}]},{...p,scope:{...scope,profile:{platform:"browser-memory",id:id(2)}}}])assert.equal(validateCacheGrant({...grant,payload:bad}),undefined);
 for(const bad of [{...grant,algorithm:"none"},{...grant,signature:"A".repeat(85)},{...grant,signature:"A".repeat(85)+"B"},{...grant,signature:grant.signature+"="},{...grant,publicKey:"untrusted"}])assert.equal(validateCacheGrant(bad),undefined);
 assert.equal(decodeCacheGrant("x".repeat(GRANT_MAX_BYTES+1)),undefined);assert.equal(decodeCacheGrant("{"),undefined);
});
test("default disabled grant, cold start neutral until fast verified current auth and record access",async()=>{
 const cold=fixture();assert.equal(await status(key,cold,grant,false),"auth-check-required");// structural decision stays neutral
 assert.equal((await decideCacheRead(key,cold.source)).status,"auth-check-required");assert.equal(cold.calls(),0);
 const live=fixture({...snap(),grantReceipt:undefined,pinnedKeyId:undefined,liveAuthorization:point(4000)});assert.equal((await decideCacheRead(key,live.source)).status,"read-live");assert.equal(live.calls(),0);
 const old=fixture({...snap(),clock:point(60_000),liveAuthorization:point(1000),grantReceipt:undefined});assert.equal(await decideCacheRead(key,old.source).then(v=>v.status),"auth-check-required");
 const lost=fixture({...snap(),liveAuthorization:point(4000),record:{...record,previouslyAuthorized:false}});assert.equal(await status(key,lost),"locked");
 const rev=fixture({...snap(),liveAuthorization:point(4000),revoked:true});assert.equal(await status(key,rev),"locked");
});
test("real synthetic pinned signature permits exact read only; tampering and verifier failure fail closed",async()=>{
 const f=fixture();const result=await decideCacheRead(key,f.source,grant,true);assert.equal(result.status,"read-granted");assert.deepEqual(result.observedClock,point(5000));assert.equal(f.calls(),1);assert.deepEqual(f.input().message,canonicalGrantBytes(p));assert.equal(f.input().expectedKeyId,p.keyId);assert.deepEqual(Object.keys(result).sort(),["observedClock","status"]);
 const altered=fixture();assert.equal(await status(key,altered,{...grant,payload:{...p,expiresAt:p.expiresAt-1000}}),"auth-check-required");assert.equal(altered.calls(),1);
 const wrong=fixture({...snap(),pinnedKeyId:id(99)});assert.equal(await status(key,wrong),"auth-check-required");assert.equal(wrong.calls(),0);
 const error=fixture();error.source.verifySignature=async()=>{throw Error("unavailable")};assert.equal(await status(key,error),"auth-check-required");
});
test("foreign origin port/account/profile/instance/auth generation/tab/query and revoked permission do not read",async()=>{
 const variants=[{...scope,origin:"https://grant-fixture.invalid:9443"},{...scope,serverInstance:id(99)},{...scope,profile:{...scope.profile,id:id(99)}},{...scope,accountId:8},{...scope,authGeneration:4}];
 for(const foreign of variants){const foreignKey={...key,scope:foreign},f=fixture({...snap(),scope:foreign,record:{...record,key:foreignKey,previouslyAuthorized:true}});assert.equal(await status(foreignKey,f),"auth-check-required");assert.equal(f.calls(),0);}
 assert.equal(await status({...key,tabId:id(88)},fixture()),"locked");assert.equal(await status(otherKey,fixture()),"locked");
 for(const state of [{...snap(),sessionBinding:id(55)},{...snap(),revocationGeneration:12},{...snap(),record:{...record,permissionGeneration:10,previouslyAuthorized:true}},{...snap(),sessionExpiresAt:p.sessionExpiresAt+1},{...snap(),grantReceipt:undefined}]){const f=fixture(state);assert.equal(await status(key,f),"auth-check-required");assert.equal(f.calls(),0);}
});
test("expiry, clock rollback, high-water rollback, boot changes and uncertainty never extend lease",async()=>{
 for(const state of [
  {...snap(),clock:point(GRANT_MAX_MS)}, // strict expiry
  {...snap(),clock:{...point(GRANT_MAX_MS),wallMs:p.expiresAt-1}}, // wall behind monotonic; still expires
  {...snap(),clock:{...point(5000),wallMs:now+2500}}, // wall rollback/drift
  {...snap(),clock:{...point(5000),monoMs:point(2000).monoMs}}, // monotonic below high-water
  {...snap(),clock:{...point(5000),bootId:id(99)}}, // reboot
  {...snap(),clock:point(2000)}, // both axes older than high-water
  {...snap(),clock:{...point(5000),wallMs:now+20_000}}, // uncertainty
  {...snap(),grantReceipt:{...snap().grantReceipt,received:point(-1)}}, // future-issued
  {...snap(),grantReceipt:{...snap().grantReceipt,received:point(31_000),highWater:point(32_000)},clock:point(33_000)} // stale receipt
 ])assert.equal(await status(key,fixture(state)),"auth-check-required");
 const sessionExpired=fixture({...snap(),clock:point(4_000_000)});assert.equal(await status(key,sessionExpired),"locked");
});
test("asynchronous signature completion rechecks binding, generation, revocation, anchor and expiry",async()=>{
 for(const mutate of [s=>s.revoked=true,s=>s.bindingId=id(77),s=>s.revocationGeneration++,s=>s.record.permissionGeneration++,s=>s.sessionBinding=id(77),s=>s.pinnedKeyId=id(77),s=>s.clock=point(2000),s=>s.scope={...scope,accountId:8}]){const f=fixture(snap(),mutate);assert.equal(await status(key,f),"locked");assert.equal(f.calls(),1);}
 for(const mutate of [s=>s.clock=point(GRANT_MAX_MS),s=>s.grantReceipt={...s.grantReceipt,received:point(2000)},s=>s.grantReceipt={...s.grantReceipt,highWater:point(2000)},s=>s.grantReceipt=undefined]){const f=fixture(snap(),mutate);assert.equal(await status(key,f),"auth-check-required");assert.equal(f.calls(),1);}
});
