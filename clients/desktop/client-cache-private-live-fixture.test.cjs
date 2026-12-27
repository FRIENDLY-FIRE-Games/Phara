"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),{randomBytes,createCipheriv,createDecipheriv,createHash}=require("node:crypto");
const codec=require("../../web/src/client-cache-domain.ts");
const {fixtureConfig,executePrivateLiveMode}=require("./client-cache-private-live-fixture.cjs");
const {PURPOSE,encodeSnapshot,snapshotKey}=require("./client-cache-private-draft.cjs");
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const input={origin:"https://127.0.0.1:55449",ca:"-----BEGIN CERTIFICATE-----\nfixture\n-----END CERTIFICATE-----\n",cookie:"A".repeat(43),serverScope:id(1),accountId:4,profileId:id(2),tabId:id(3),spaceId:1,taskId:12,version:4};
test("live fixture configuration allows only literal HTTPS loopback, bounded single pin/canonical session and exact IDs",()=>{
 assert.deepEqual(fixtureConfig(codec,input),input);for(const override of [{origin:"https://outside.invalid:55449"},{origin:"http://127.0.0.1:55449"},{origin:"https://127.0.0.1:55449/"},{origin:"https://127.0.0.1"},{ca:input.ca+input.ca},{ca:"no certificate"},{cookie:"short"},{taskId:0},{profileId:"legacy"},{version:0},{payloadDigest:"caller claim"}])assert.throws(()=>fixtureConfig(codec,{...input,...override}));
});
test("provider-bound flow verifies current proof before disk read, after unwrap, revocation purge, and expiry denies before unwrap",async()=>{
 const raw=encodeSnapshot(codec,{schema:1,target:{kind:"task",spaceId:1,taskId:12,version:4},title:"synthetic",text:"only test"});const key=snapshotKey(codec,{scope:{origin:input.origin,serverInstance:input.serverScope,profile:{platform:"windows",id:input.profileId},accountId:input.accountId,authGeneration:1},tabId:input.tabId,target:{kind:"task",spaceId:1,taskId:12,version:4}});const now=Date.now(),proof={purpose:PURPOSE,status:"authorized",key,sessionBinding:id(5),sessionEpoch:1,authorityLineage:id(6),authorityEpoch:1,sessionExpiresAt:now+60000,receiptExpiresAt:now+30000,payloadDigest:createHash("sha256").update(raw).digest("hex")};
 const events=[],secret=randomBytes(32);let current;
 const provider={available:async()=>true,wrap:async key=>{events.push("wrap");const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,iv);return Buffer.concat([iv,c.update(key),c.final(),c.getAuthTag()]);},unwrap:async sealed=>{events.push("unwrap");const d=createDecipheriv("aes-256-gcm",secret,sealed.subarray(0,12));d.setAuthTag(sealed.subarray(-16));return Buffer.concat([d.update(sealed.subarray(12,-16)),d.final()]);}};
 const storage={async write(bytes){events.push("write");current=Buffer.from(bytes);},async read(){events.push("read");return Buffer.from(current);},async purge(){events.push("purge");current?.fill(0);current=undefined;}};
 const allow=async operation=>{events.push(operation);return {proof,...(operation==="enroll"?{raw:Buffer.from(raw)}:{})};};
 assert.equal(await executePrivateLiveMode(codec,allow,storage,provider,"write"),"write");assert.deepEqual(events,["enroll","wrap","write","inspect"]);events.length=0;
 assert.equal(await executePrivateLiveMode(codec,allow,storage,provider,"read"),"read");assert.deepEqual(events,["inspect","read","unwrap","inspect"]);events.length=0;
 let calls=0;assert.equal(await executePrivateLiveMode(codec,async()=>{events.push("inspect");return ++calls===1?{proof}:{denied:true};},storage,provider,"revoke"),"revoke-after-unwrap-no-release");assert.deepEqual(events,["inspect","read","unwrap","inspect","purge"]);assert.equal(current,undefined);
 await executePrivateLiveMode(codec,allow,storage,provider,"write");events.length=0;assert.equal(await executePrivateLiveMode(codec,async()=>{events.push("inspect");return {denied:true};},storage,provider,"expired"),"expired-before-unwrap");assert.deepEqual(events,["inspect","purge"]);assert.equal(current,undefined);raw.fill(0);secret.fill(0);
});
