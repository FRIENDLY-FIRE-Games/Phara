"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),fs=require("node:fs");
const codec=require("../../web/src/client-cache-domain.ts");
const {fixture,id,now}=require("./client-cache-cold-host-test-support.cjs");
const {sealColdFixture}=require("./client-cache-cold-host-fixture.cjs");
function make(t){const f=fixture(codec);t.after(()=>{f.provider.destroy();f.state.bytes?.fill(0);});return f;}
const noRead=f=>{assert.equal(f.state.calls.read,0);assert.equal(f.state.calls.unwrap,0);};
test("dormant default, strict main frame, canonical route and no guest payload never touch storage or authority",async t=>{
 const f=make(t);await f.seed();
 for(const opts of [{enabled:false},{verifyLive:undefined},{readWitness:undefined},{readEchoes:undefined},{storage:undefined}]){
  assert.equal(await f.make(opts).restore(f.event),undefined);
 }
 const host=f.make();assert.equal(await host.restore(f.event,{key:f.proof().key}),undefined);
 assert.equal(await host.restore({...f.event,senderFrame:{...f.frame,routingId:23}}),undefined);
 assert.equal(await host.restore({...f.event,senderFrame:{...f.frame,url:"https://cold-fixture.invalid:8444/"}}),undefined);
 const url=f.frame.url;for(const suffix of ["&message="+id(99),"&channel="+id(21),"&service=launcher","&unknown=1","#private"]){f.frame.url=url+suffix;assert.equal(await host.restore(f.event),undefined);}
 f.frame.url=url;f.state.cookie="invalid";assert.equal(await host.restore(f.event),undefined);f.state.cookie="A".repeat(43);
 f.server.profileId="legacy";assert.equal(await host.restore(f.event),undefined);
 noRead(f);assert.equal(f.state.calls.witness,0);assert.equal(f.state.calls.live,0);
});
test("fresh current witness, both exact echoes and same live record gate first read and second release",async t=>{
 const f=make(t);await f.seed();let seen;
 f.state.witnessOverride=async(req,r)=>{if(req.phase==="before")seen=req.challenge;else assert.notEqual(req.challenge,seen);return r;};
 f.state.liveOverride=(req,r)=>{if(req.phase==="before")noRead(f);else assert.equal(f.state.calls.unwrap,1);return r;};
 assert.deepEqual(await f.make().restore(f.event),f.value);
 assert.deepEqual(f.state.calls,{witness:2,echoes:2,live:2,read:1,purge:0,wrap:1,unwrap:1});
});
test("absent or stale/malformed witness, mixed echo, foreign or expired proof deny before file read/unwrap",async t=>{
 const f=make(t);await f.seed();
 for(const transform of [()=>undefined,(_q,r)=>({...r,challenge:id(999)}),(_q,r)=>({...r,recovery:{...r.recovery,phase:"pending"}}),(_q,r)=>({...r,recovery:{...r.recovery,generation:0}}),(_q,r)=>({...r,recovery:{...r.recovery,workspaceLineage:r.recovery.messengerLineage}})]){
  f.state.witnessOverride=transform;assert.equal(await f.make().restore(f.event),undefined);noRead(f);
 }
 f.state.witnessOverride=null;
 for(const transform of [()=>undefined,(_q,r)=>({...r,challenge:id(999)}),(_q,r)=>({...r,echoes:r.echoes.reverse()}),(_q,r)=>({...r,echoes:[r.echoes[0],{...r.echoes[1],generation:2}]}),(_q,r)=>({...r,echoes:[r.echoes[0]]})]){
  f.state.echoOverride=transform;assert.equal(await f.make().restore(f.event),undefined);noRead(f);
 }
 f.state.echoOverride=null;
 for(const transform of [()=>undefined,(_q,r)=>({...r,challenge:id(999)}),(_q,r)=>({...r,recovery:{...r.recovery,generation:2}}),(_q,r)=>({...r,proof:{...r.proof,key:{...r.proof.key,scope:{...r.proof.key.scope,accountId:8}}}}),(_q,r)=>({...r,proof:{...r.proof,key:{...r.proof.key,scope:{...r.proof.key.scope,origin:"https://cold-fixture.invalid:8444"}}}}),(_q,r)=>({...r,proof:{...r.proof,key:{...r.proof.key,scope:{...r.proof.key.scope,serverInstance:id(111)}}}}),(_q,r)=>({...r,proof:{...r.proof,receiptExpiresAt:now}})]){
  f.state.liveOverride=transform;assert.equal(await f.make().restore(f.event),undefined);noRead(f);
 }
 f.state.liveOverride=null;assert.deepEqual(await f.make().restore(f.event),f.value);
});
test("new recovery incarnation and both lineages fence ciphertext even when exact object receipt is unchanged",async t=>{
 const f=make(t);await f.seed();Object.assign(f.state.recovery,{incarnation:id(55),generation:2,workspaceLineage:id(56),messengerLineage:id(57),attempt:id(58)});
 assert.equal(await f.make().restore(f.event),undefined);
 assert.equal(f.state.calls.read,1);assert.equal(f.state.calls.unwrap,1);assert.equal(f.state.calls.purge,1);assert.equal(f.state.bytes,undefined);
});
test("authoritative revoked/hidden/deleted receipt and expired/attachment projection deny without release",async t=>{
 const f=make(t);await f.seed();
 f.state.liveOverride=req=>({status:"denied",challenge:req.challenge});assert.equal(await f.make().restore(f.event),undefined);noRead(f);assert.equal(f.state.calls.purge,1);
 f.state.liveOverride=null;await f.seed();f.state.receiptExpiresAt=now;assert.equal(await f.make().restore(f.event),undefined);noRead(f);
 f.state.receiptExpiresAt=now+30000;let attempted=false;
 await assert.rejects(sealColdFixture({enabled:true,codec,proof:f.proof(),recovery:f.state.recovery,value:{...f.value,attachments:[{id:id(88)}]},protector:{available:()=>true,wrap:async()=>{attempted=true;throw Error("must not wrap");}},clock:f.clock}));
 assert.equal(attempted,false);
});
test("post-unwrap witness/echo/session/clock changes purge and cannot release",async t=>{
 for(const modify of [
  f=>{f.state.witnessOverride=(req,r)=>req.phase==="after"?undefined:r;},
  f=>{f.state.echoOverride=(req,r)=>req.phase==="after"?{...r,echoes:[r.echoes[0],{...r.echoes[1],generation:2}]}:r;},
  f=>{f.state.liveOverride=(req,r)=>req.phase==="after"?{status:"denied",challenge:req.challenge}:r;},
  f=>{f.state.liveOverride=(req,r)=>req.phase==="after"?{...r,proof:{...r.proof,sessionBinding:id(82)}}:r;},
  f=>{f.state.liveOverride=(req,r)=>{if(req.phase==="after")f.state.delta=-1;return r;};},
 ]){
  const f=make(t);await f.seed();modify(f);assert.equal(await f.make().restore(f.event),undefined);
  assert.equal(f.state.calls.unwrap,1);assert.equal(f.state.calls.purge,1);assert.equal(f.state.bytes,undefined);
 }
});
test("async scope/cookie rotation, stale completion and host-only cancel cannot release",async t=>{
 for(const mutate of [f=>f.state.selectionGeneration++,f=>f.entry.documentGeneration++,f=>f.state.cookie="B".repeat(43),f=>f.rotateProfile(),f=>f.entry.context.accountId=9,f=>f.state.activeEntry=null]){
  const f=make(t);await f.seed();let entered,release;const started=new Promise(r=>entered=r),hold=new Promise(r=>release=r);
  f.state.readOverride=async()=>{entered();await hold;};const task=f.make().restore(f.event);await started;mutate(f);release();
  assert.equal(await task,undefined);assert.equal(f.state.calls.unwrap,0);assert.equal(f.state.calls.purge,1);
 }
 const during=make(t);await during.seed();let unwrapped,finishUnwrap;const unwrapEntered=new Promise(r=>unwrapped=r),unwrapHeld=new Promise(r=>finishUnwrap=r);
 during.state.unwrapOverride=async()=>{unwrapped();await unwrapHeld;};const unwrapping=during.make().restore(during.event);await unwrapEntered;during.state.cookie="B".repeat(43);finishUnwrap();
 assert.equal(await unwrapping,undefined);assert.equal(during.state.calls.unwrap,1);assert.equal(during.state.calls.purge,1);
 const f=make(t);await f.seed();let entered,release;const started=new Promise(r=>entered=r),hold=new Promise(r=>release=r);
 f.state.witnessOverride=async(_req,r)=>{entered();await hold;return r;};const host=f.make(),task=host.restore(f.event);await started;await host.invalidate();assert.equal(await task,undefined);release();noRead(f);assert.equal(f.state.calls.purge,1);
});
test("host fixture not included in package and no ordinary preload/main import",()=>{
 const pkg=require("./package.json");assert.ok(!pkg.build.files.some(name=>name.startsWith("client-cache-cold-host")));
 for(const file of ["main.cjs","preload.cjs","shell-preload.cjs"]){assert.ok(!fs.readFileSync(require.resolve("./"+file),"utf8").includes("client-cache-cold-host"));}
});
