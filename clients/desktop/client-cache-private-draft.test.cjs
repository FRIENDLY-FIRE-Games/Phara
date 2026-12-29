"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),{createHash,randomBytes,createCipheriv,createDecipheriv}=require("node:crypto");
const codec=require("../../web/src/client-cache-domain.ts");
const {PURPOSE,MAX_PLAIN,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,createPrivateSnapshotDraft}=require("./client-cache-private-draft.cjs");
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const now=1_800_000_000_000,scope={origin:"https://fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3},tabId=id(3);
const task={schema:1,target:{kind:"task",spaceId:11,taskId:12,version:4},title:"PRIVATE synthetic title",text:"Synthetic task body 🔒\nplain text"};
const doc={schema:1,target:{kind:"document",spaceId:11,documentId:12,version:4},title:"PRIVATE synthetic document",text:"Published synthetic text"};
const message={schema:1,target:{kind:"message",channelId:id(11),messageId:id(12),version:4},messageSeq:50,text:"PRIVATE synthetic message"};
const hash=s=>createHash("sha256").update(encodeSnapshot(codec,s)).digest("hex");
function fixture(snapshot=task){
 const state={scope,tabId,snapshot,calls:0,delta:0,monoDelta:0,boot:id(99),authorityLineage:id(40),authorityEpoch:8,sessionBinding:id(5),sessionExpiresAt:now+60_000,receiptExpiresAt:now+30_000,override:null,available:true};
 const secret=randomBytes(32);const protector={available:async()=>state.available,wrap:async key=>{const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,iv);return Buffer.concat([iv,c.update(key),c.final(),c.getAuthTag()]);},unwrap:async sealed=>{const d=createDecipheriv("aes-256-gcm",secret,sealed.subarray(0,12));d.setAuthTag(sealed.subarray(-16));return Buffer.concat([d.update(sealed.subarray(12,-16)),d.final()]);}};
 const proof=()=>({purpose:PURPOSE,status:"authorized",key:{scope:state.scope,tabId:state.tabId,target:state.snapshot.target},sessionBinding:state.sessionBinding,sessionEpoch:state.scope.authGeneration,authorityLineage:state.authorityLineage,authorityEpoch:state.authorityEpoch,sessionExpiresAt:state.sessionExpiresAt,receiptExpiresAt:state.receiptExpiresAt,payloadDigest:hash(state.snapshot)});
 const verifyLive=async req=>{state.calls++;assert.ok(!("payloadDigest" in req)&&!("payload" in req));return state.override?state.override(req,proof()):proof();};
 const options={enabled:true,codec,scope,tabId,protector,verifyLive,clock:()=>({bootId:state.boot,wallMs:now+state.delta,monoMs:1000+state.delta+state.monoDelta})},make=more=>createPrivateSnapshotDraft({...options,...more});
 return {state,proof,protector,make,host:make()};
}
test("strict canonical bounded task, published document and message projections preserve inert Unicode plain text",()=>{
 for(const value of [task,doc,message]){const raw=encodeSnapshot(codec,value);assert.ok(raw&&raw.length<=MAX_PLAIN);assert.deepEqual(decodeSnapshot(codec,raw),value);assert.equal(decodeSnapshot(codec,Buffer.concat([raw,Buffer.from(" ")])),undefined);assert.equal(decodeSnapshot(codec,Buffer.concat([Buffer.from("\ufeff"),raw])),undefined);}
 assert.equal(decodeSnapshot(codec,Buffer.from('{"schema":1,"schema":1}')),undefined);
 for(const value of [{...task,body:{type:"doc"}},{...task,receiptToken:"secret"},{...task,attachments:[]},{...task,description:"unexpected"},{...task,text:"A".repeat(65_537)},{...task,text:"\u0000"},{...task,text:"\ud800"},{...doc,target:{...doc.target,version:0}},{...message,text:"🙂".repeat(4001)},{...message,title:"not message"},{...message,messageSeq:0},{...message,target:{...message.target,threadRootId:id(41)}},{...task,target:{...task.target,taskId:Number.MAX_SAFE_INTEGER+1}}])assert.equal(encodeSnapshot(codec,value),undefined);
 const accessor={...task};Object.defineProperty(accessor,"text",{enumerable:true,get(){throw Error("never evaluate getter");}});assert.equal(encodeSnapshot(codec,accessor),undefined);
});
test("draft disabled by default, UI metadata receipt cannot authorize content, and no browser-memory persistence",async()=>{
 const f=fixture();assert.equal(await f.make({enabled:false}).remember(task.target,task),false);assert.equal(await f.make({verifyLive:undefined}).restore(task.target),undefined);assert.equal(await f.make({scope:{...scope,profile:{platform:"browser-memory",id:id(2)}}}).remember(task.target,task),false);assert.equal(f.state.calls,0);
 f.state.override=()=>({status:"authorized",key:{scope,tabId,subject:{kind:"workspace-ui",spaceId:11}},sessionBinding:id(5),sessionEpoch:3,permissionLineage:id(40),permissionEpoch:8,sessionExpiresAt:now+60000,receiptExpiresAt:now+30000,metadataDigest:hash(task),previouslyAuthorized:true});assert.equal(await f.host.remember(task.target,task),false);assert.equal(f.host.encryptedFixtureBytes(),undefined);
});
test("AES-GCM ciphertext and wrapped key only, exact independent digest before and after each operation",async()=>{
 for(const snapshot of [task,doc,message]){const f=fixture(snapshot);assert.equal(await f.host.remember(snapshot.target,snapshot),true);assert.equal(f.state.calls,2);const encrypted=f.host.encryptedFixtureBytes();assert.ok(encrypted&&!encrypted.includes(Buffer.from(snapshot.text))&&!encrypted.includes(Buffer.from(scope.origin)));assert.deepEqual(await f.host.restore(snapshot.target),snapshot);assert.equal(f.state.calls,4);f.host.invalidate();assert.equal(f.host.encryptedFixtureBytes(),undefined);assert.equal(await f.host.restore(snapshot.target),undefined);assert.equal(await f.host.remember(snapshot.target,snapshot),false);}
});
test("foreign origin port/server/profile/account/auth-generation/tab/object/version and digest all deny",async()=>{
 for(const changed of [p=>({...p,key:{...p.key,scope:{...scope,origin:"https://fixture.invalid:9443"}}}),p=>({...p,key:{...p.key,scope:{...scope,serverInstance:id(9)}}}),p=>({...p,key:{...p.key,scope:{...scope,profile:{platform:"android",id:id(2)}}}}),p=>({...p,key:{...p.key,scope:{...scope,accountId:8}}}),p=>({...p,key:{...p.key,scope:{...scope,authGeneration:4}}}),p=>({...p,key:{...p.key,tabId:id(8)}}),p=>({...p,key:{...p.key,target:{...task.target,spaceId:13}}}),p=>({...p,key:{...p.key,target:{...task.target,version:5}}}),p=>({...p,payloadDigest:"a".repeat(64)}),p=>({...p,sessionEpoch:4}),p=>({...p,credential:"secret"})]){const f=fixture();f.state.override=(_req,p)=>changed(p);assert.equal(await f.host.remember(task.target,task),false);assert.equal(f.host.encryptedFixtureBytes(),undefined);}
});
test("same ID new version/digest, same numeric epoch under other lineage, session rotation and membership/ACL changes purge",async()=>{
 for(const update of [s=>s.authorityEpoch++,s=>s.authorityLineage=id(41),s=>s.sessionBinding=id(6),s=>s.receiptExpiresAt--,s=>s.sessionExpiresAt--,s=>s.snapshot={...task,text:"different authenticated current content"}]){const f=fixture();assert.ok(await f.host.remember(task.target,task));update(f.state);assert.equal(await f.host.restore(task.target),undefined);assert.equal(f.host.encryptedFixtureBytes(),undefined);}
 const f=fixture();assert.ok(await f.host.remember(task.target,task));f.state.snapshot={...task,target:{...task.target,version:5}};assert.equal(await f.host.restore(task.target),undefined);assert.equal(f.host.encryptedFixtureBytes(),undefined);
});
test("deny/unavailable/clock rollback/expired receipt and wrong wrapped key cannot decrypt or release",async()=>{
 for(const changed of [f=>f.state.override=()=>({status:"denied"}),f=>f.state.override=()=>undefined,f=>f.state.override=()=>{throw Error("offline")},f=>f.state.receiptExpiresAt=now,f=>f.state.available=false,f=>f.protector.unwrap=async()=>randomBytes(32)]){const f=fixture();assert.ok(await f.host.remember(task.target,task));changed(f);assert.equal(await f.host.restore(task.target),undefined);assert.equal(f.host.encryptedFixtureBytes(),undefined);}
 for(const mutate of [s=>s.delta=-1,s=>s.monoDelta=-1,s=>s.boot=id(98)]){const f=fixture();assert.ok(await f.host.remember(task.target,task));let calls=0;f.state.override=(_req,p)=>{if(++calls===2)mutate(f.state);return p;};assert.equal(await f.host.restore(task.target),undefined);assert.equal(f.host.encryptedFixtureBytes(),undefined);}
});
test("revoked during second proof or asynchronous key wrap cannot commit or release; logout is terminal",async()=>{
 let f=fixture();let calls=0;f.state.override=(_req,p)=>++calls===1?p:{...p,authorityEpoch:p.authorityEpoch+1};assert.equal(await f.host.remember(task.target,task),false);assert.equal(f.host.encryptedFixtureBytes(),undefined);
 f=fixture();assert.ok(await f.host.remember(task.target,task));calls=0;f.state.override=(_req,p)=>++calls===1?p:{status:"denied"};assert.equal(await f.host.restore(task.target),undefined);assert.equal(f.host.encryptedFixtureBytes(),undefined);
 f=fixture();let entered,release;const start=new Promise(r=>entered=r),hold=new Promise(r=>release=r),wrap=f.protector.wrap;f.protector.wrap=async key=>{entered();await hold;return wrap(key);};const pending=f.host.remember(task.target,task);await start;f.host.invalidate();release();assert.equal(await pending,false);assert.equal(f.host.encryptedFixtureBytes(),undefined);assert.equal(await f.host.remember(task.target,task),false);
 f=fixture();assert.ok(await f.host.remember(task.target,task));let ready,finish;const wait=new Promise(r=>ready=r),late=new Promise(r=>finish=r);f.state.override=async(_req,p)=>{ready();await late;return p;};const reading=f.host.restore(task.target);await wait;f.host.invalidate();assert.equal(await reading,undefined);finish();assert.equal(f.host.encryptedFixtureBytes(),undefined);
});
test("malformed protector and oversized/foreign payload no fallback; exact single-record scope replacement",async()=>{
 const f=fixture();f.protector.wrap=async()=>"not a buffer";assert.equal(await f.host.remember(task.target,task),false);assert.equal(f.host.encryptedFixtureBytes(),undefined);
 const g=fixture();assert.equal(await g.host.remember(task.target,doc),false);assert.equal(g.state.calls,0);assert.ok(await g.host.remember(task.target,task));g.state.snapshot=doc;assert.ok(await g.host.remember(doc.target,doc));assert.deepEqual(await g.host.restore(doc.target),doc);assert.equal(await g.host.restore(task.target),undefined);assert.equal(g.host.encryptedFixtureBytes(),undefined);
});

test("clock rollback or boot change between operations cannot reopen encrypted record",async()=>{
 for(const mutate of [s=>s.delta=-1,s=>s.monoDelta=-1,s=>s.boot=id(98)]){const f=fixture();assert.ok(await f.host.remember(task.target,task));mutate(f.state);assert.equal(await f.host.restore(task.target),undefined);assert.equal(f.host.encryptedFixtureBytes(),undefined);}
});
