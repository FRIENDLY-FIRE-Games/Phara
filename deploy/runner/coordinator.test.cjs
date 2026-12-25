"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict"),fs=require("node:fs"),path=require("node:path"),os=require("node:os");
const {FileLeaseStore,createCoordinator,bounded}=require("./coordinator.cjs");
const {REPO,REPO_ID,profile}=require("./dispatch-policy.cjs");
const GiB=1024**3, S=s=>s.repeat(40);
const review={runId:12,attempt:1,jobId:42,actorId:7,triggeringActorId:7,workflow:".github/workflows/ci.yml",
  jobName:"checks",event:"pull_request",pr:9,headSha:S("a"),eventSha:S("b"),sourceSha:S("b"),baseSha:S("c"),workflowBlobSha:S("d")};
const linux={vmId:"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb",checkpointId:"12345678-1111-2222-3333-123456789abc"};
const guest={os:"linux",...linux};
function admitted(r) {const role=profile(r);return {...role,expectedGuest:{repository:REPO,repositoryId:REPO_ID,
  runId:r.runId,attempt:r.attempt,jobName:r.jobName,event:r.event,eventSha:r.eventSha,workflowSha:r.eventSha,
  sourceSha:r.sourceSha,workflow:r.workflow,workflowRef:REPO+"/"+r.workflow+"@refs/pull/"+r.pr+"/merge",
  ref:"refs/pull/"+r.pr+"/merge",actorId:r.actorId,triggeringActorId:r.triggeringActorId,actor:"fixture-author",triggeringActor:"fixture-author",
  headSha:r.headSha,baseSha:r.baseSha,prNumber:r.pr,upstream:null,
  upstreamDeployRunId:r.upstreamDeployRunId??null}};}
function fixtures(t,overrides={}){
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),"phara-coordinator-"));
  t.after(()=>{for(const entry of fs.readdirSync(dir,{withFileTypes:true})){
    assert.ok(entry.isFile());fs.unlinkSync(path.join(dir,entry.name));}
    fs.rmdirSync(dir);
  });
  const store=new FileLeaseStore(dir),calls=[];
  let runner,stopped=false,poll=0, clock=1000;
  const adapter={ready:true,
    async prepare({recordGuest}){calls.push("prepare");recordGuest(guest);return guest;},
    async verifyOwned(g){calls.push("verifyOwned");return JSON.stringify(g)===JSON.stringify(guest)&&!stopped;},
    async register({runnerName,recordRunner}){
      calls.push("register");runner={id:99,name:runnerName};
      recordRunner({...runner,jitConfig:"MUST_NOT_PERSIST"});
      return runner;
    },
    async verifyStopped(g){calls.push("verifyStopped");assert.deepEqual(g,guest);return stopped;},
    async stopReset(g){calls.push("stopReset");assert.deepEqual(g,guest);stopped=true;},
    async unregister(r,labels){calls.push("unregister");assert.deepEqual(r,runner);assert.deepEqual(labels,profile(review).labels);assert.equal(stopped,true);},
    async verifyRunnerAbsent(r){calls.push("verifyRunnerAbsent");assert.deepEqual(r,runner);return true;},
    async verifyNoPendingOperations(){calls.push("verifyNoPendingOperations");return true;},
    ...overrides.adapter,
  };
  const ctx=()=>({id:42,run_id:12,run_attempt:1,name:"checks",labels:profile(review).labels,runner_id:runner?.id,runner_name:runner?.name});
  const options={store,linux,adapters:{linux:adapter},
    checkQueued:async(r)=>{calls.push("checkQueued");return admitted(r);},
    readJob:async()=>{calls.push("readJob");return {...ctx(),status:++poll<2?"in_progress":"completed",conclusion:poll<2?null:"success"};},
    resources:async()=>({availableBytes:16*GiB,freeDiskBytes:120*GiB,activeGuest:false}),
    now:()=>clock,delay:async(ms)=>{clock+=ms;},pollMs:5,operationMs:1000,graceMs:10,
    ...overrides.options,
  };
  return {store,calls,adapter,options,make:()=>createCoordinator(options),context:ctx,
    setRunner:r=>{runner=r;},runner:()=>runner};
}
test("success verifies queue twice, exact assigned job, reset before unregister, then clears lease",async t=>{
  const f=fixtures(t);assert.deepEqual(await f.make().runNext([review]),{status:"success",reason:"success",jobId:42});
  assert.equal(f.calls.filter(x=>x==="checkQueued").length,2);
  assert.ok(f.calls.indexOf("stopReset")<f.calls.indexOf("unregister"));
  assert.equal(f.store.read(),undefined);assert.equal(f.store.inspect().owner,undefined);
});
test("no adapter boot with production, low memory, active guest or unavailable adapter",async t=>{
  const f=fixtures(t,{options:{resources:async()=>({availableBytes:9*GiB,freeDiskBytes:120*GiB,activeGuest:false})}});
  assert.equal((await f.make().runNext([review])).status,"idle");assert.ok(!f.calls.includes("prepare"));
  f.options.resources=async()=>({availableBytes:16*GiB,freeDiskBytes:120*GiB,activeGuest:true});
  assert.equal((await f.make().runNext([review])).status,"idle");
  const calls=f.calls.length;
  assert.equal((await f.make().runNext([{...review,workflow:".github/workflows/deploy-vps.yml",jobName:"deploy",event:"push"}])).status,"idle");
  assert.equal(f.calls.length,calls);
  f.adapter.ready=false;assert.equal((await f.make().runNext([review])).status,"idle");
});
test("stale queue after guest boot cleans exact guest without registration",async t=>{
  const f=fixtures(t);let checks=0;
  f.options.checkQueued=async r=>{if(++checks>1)throw Error("SHOULD_NOT_LOG");return admitted(r);};
  const result=await f.make().runNext([review]);assert.equal(result.status,"failed");assert.equal(result.reason,"adapter-failure");
  assert.ok(f.calls.includes("stopReset"));assert.ok(!f.calls.includes("register"));assert.equal(f.store.read(),undefined);
});
test("wrong assigned runner fails closed; only our reserved runner is removed",async t=>{
  const f=fixtures(t);f.options.readJob=async()=>({...f.context(),runner_id:444,runner_name:"someone-else",status:"in_progress"});
  const result=await f.make().runNext([review]);assert.equal(result.reason,"other-runner-assigned");
  assert.ok(f.calls.includes("stopReset"));assert.ok(f.calls.includes("unregister"));assert.equal(f.store.read(),undefined);
});
test("unresponsive registration retains blocked lease, no cleanup race, subsequent dispatch refused",async t=>{
  const f=fixtures(t,{adapter:{register:async({runnerName})=>{assert.match(runnerName,/^phara-linux-[a-f0-9]{32}$/);return new Promise(()=>{});}},
    options:{registerMs:10,graceMs:10}});
  const result=await f.make().runNext([review]);assert.deepEqual(result,{status:"blocked",reason:"operation-timeout"});
  const lease=f.store.read();assert.equal(lease.phase,"blocked");assert.match(lease.runner.name,/^phara-linux-/);
  assert.equal(lease.runner.id,undefined);assert.ok(!f.calls.includes("stopReset"));
  assert.deepEqual(await f.make().runNext([review]),{status:"blocked",reason:"existing-lease"});
});
test("adapter timeout which settles after abort safely resets and unregisters owned runner",async t=>{
  const f=fixtures(t,{options:{registerMs:10,graceMs:50}});
  f.adapter.register=async({signal,runnerName,recordRunner})=>{
    const runner={id:99,name:runnerName};f.setRunner(runner);recordRunner(runner);
    return new Promise(resolve=>signal.addEventListener("abort",()=>resolve(runner),{once:true}));
  };
  assert.equal((await f.make().runNext([review])).reason,"operation-timeout");
  assert.ok(f.calls.includes("stopReset"));assert.ok(f.calls.includes("unregister"));assert.equal(f.store.read(),undefined);
});
test("unknown guest after prepare failure stays blocked and does not stop another VM",async t=>{
  const f=fixtures(t,{adapter:{prepare:async()=>{throw Error("JIT_OR_SECRET_NOT_LOGGED");}}});
  const result=await f.make().runNext([review]);assert.equal(result.reason,"guest-ownership-unknown");
  assert.equal(f.store.read().phase,"blocked");assert.ok(!JSON.stringify(f.store.read()).includes("JIT_OR_SECRET"));
  assert.ok(!f.calls.includes("stopReset"));
});
test("one lock and explicit stale-owner proof; recovery never reboots or mints",async t=>{
  const f=fixtures(t),other=new FileLeaseStore(f.store.dir);
  const old={pid:12345,startedAt:1,nonce:"old-owner"};
  assert.equal(f.store.acquire(old),true);assert.equal(other.acquire(),false);
  const runner={id:99,name:"phara-linux-"+"1".repeat(32)};f.setRunner(runner);
  f.store.write({review,os:"linux",guest,runner,labels:profile(review).labels,createdAt:1000,deadline:5000,phase:"observing"});
  assert.equal(await other.releaseDeadOwner(old,async()=>false),false);
  assert.equal(await other.releaseDeadOwner(old,async()=>true),true);
  f.options.store=other;
  assert.deepEqual(await f.make().recoverActiveLease(),{status:"blocked",reason:"recovery-review-required"});
  assert.equal((await f.make().recoverActiveLease({approved:true})).status,"success");
  assert.ok(f.calls.includes("verifyNoPendingOperations"));assert.ok(!f.calls.includes("prepare"));assert.ok(!f.calls.includes("register"));
  assert.equal(other.read(),undefined);
});
test("durable lease excludes secret fields and blocked cleanup prevents another guest",async t=>{
  const f=fixtures(t,{adapter:{verifyRunnerAbsent:async()=>false}});
  const result=await f.make().runNext([{...review,jitConfig:"NOT_ALLOWED"}]);
  assert.equal(result.reason,"runner-still-registered");
  const data=JSON.stringify(f.store.read());assert.ok(!data.includes("NOT_ALLOWED"));assert.ok(!data.includes("MUST_NOT_PERSIST"));
  assert.equal((await f.make().runNext([review])).status,"blocked");
});

test("two coordinator calls share the exclusive lock; no overlap",async t=>{
  const f=fixtures(t);let release,started;
  const gate=new Promise(resolve=>{release=resolve;}),entered=new Promise(resolve=>{started=resolve;});
  f.adapter.prepare=async({recordGuest})=>{recordGuest(guest);started();await gate;return guest;};
  const first=f.make().runNext([review]);await entered;
  assert.deepEqual(await f.make().runNext([review]),{status:"locked"});
  release();assert.equal((await first).status,"success");
});
test("resource pressure after registration resets only owned guest",async t=>{
  const f=fixtures(t);let checks=0;
  f.options.resources=async()=>({availableBytes:(++checks===1?16:4)*GiB,freeDiskBytes:120*GiB,activeGuest:false});
  assert.equal((await f.make().runNext([review])).reason,"host-resource-pressure");
  assert.ok(f.calls.includes("stopReset"));assert.ok(f.calls.includes("unregister"));
});
test("mismatched expected guest metadata never reaches adapter",async t=>{
  const f=fixtures(t);
  f.options.checkQueued=async r=>{const a=admitted(r);a.expectedGuest.eventSha=S("f");return a;};
  assert.equal((await f.make().runNext([review])).status,"idle");assert.ok(!f.calls.includes("prepare"));
});

test("transient read-only status outages do not terminate a healthy guest",async t=>{
  const f=fixtures(t);let polls=0;
  f.options.readJob=async()=>{
    if(++polls<3){const e=Error("network");e.code="github-read-unavailable";throw e;}
    return {...f.context(),status:"completed",conclusion:"success"};
  };
  assert.equal((await f.make().runNext([review])).status,"success");
  assert.equal(polls,3);assert.ok(f.calls.includes("stopReset"));
});
