"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict"),fs=require("node:fs"),path=require("node:path"),os=require("node:os"),crypto=require("node:crypto");
const {verifyBundle,loadApprovedReview,resourceProvider,runApprovedOneShot}=require("./one-shot-ci.cjs");
const {FileLeaseStore}=require("./coordinator.cjs"),{REPO,REPO_ID,profile}=require("./dispatch-policy.cjs");
const S=c=>c.repeat(40),sha=v=>crypto.createHash("sha256").update(v).digest("hex");
const review={runId:12,attempt:1,jobId:42,actorId:7,triggeringActorId:8,workflow:".github/workflows/native-windows-ci.yml",
  jobName:"windows-installer",event:"pull_request",pr:9,headSha:S("a"),eventSha:S("b"),sourceSha:S("b"),baseSha:S("c"),workflowBlobSha:S("d")};
const linux={vmId:"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb",checkpointId:"12345678-1111-2222-3333-123456789abc"};
const names=["one-shot-ci.cjs","dispatch-policy.cjs","dispatch-check.cjs","coordinator.cjs","runner-api.cjs","linux-adapter.cjs","windows-adapter.cjs"];
function temp(t){
 const dir=fs.mkdtempSync(path.join(os.tmpdir(),"phara-one-shot-"));
 t.after(()=>{for(const entry of fs.readdirSync(dir,{withFileTypes:true})){
   assert.ok(entry.isFile());fs.unlinkSync(path.join(dir,entry.name));}
   fs.rmdirSync(dir);
 });
 return dir;
}
test("exact host bundle manifest covers all code, changed/missing/extra files refused",t=>{
 const dir=temp(t),files={};
 for(const n of names){const data="fixture:"+n;fs.writeFileSync(path.join(dir,n),data);files[n]=sha(data);}
 const manifest=JSON.stringify({schema:1,linux,files});
 fs.writeFileSync(path.join(dir,"manifest.json"),manifest);
 assert.deepEqual(verifyBundle(dir,sha(manifest)).linux,linux);
 // The independently pinned hash binds the local operator's exact VM and
 // checkpoint. No host-specific fixture is shipped in this repository.
 for(const ids of [{...linux,vmId:"00000000-0000-0000-0000-000000000000"},
   {...linux,checkpointId:"not-a-guid"},{...linux,checkpointId:linux.vmId}]){
   const invalid=JSON.stringify({schema:1,linux:ids,files});
   fs.writeFileSync(path.join(dir,"manifest.json"),invalid);
   assert.throws(()=>verifyBundle(dir,sha(invalid)),/Exact reviewed Linux checkpoint/);
 }
 const other=JSON.stringify({schema:1,linux:{...linux,vmId:"cccccccc-1111-2222-3333-dddddddddddd"},files});
 fs.writeFileSync(path.join(dir,"manifest.json"),other);
 assert.throws(()=>verifyBundle(dir,sha(manifest)),/manifest hash/);
 fs.writeFileSync(path.join(dir,"manifest.json"),manifest);
 assert.throws(()=>verifyBundle(dir,"a".repeat(64)),/manifest hash/);
 fs.writeFileSync(path.join(dir,"linux-adapter.cjs"),"modified");
 assert.throws(()=>verifyBundle(dir,sha(manifest)),/Unreviewed bundle file/);
 fs.writeFileSync(path.join(dir,"linux-adapter.cjs"),"fixture:linux-adapter.cjs");
 fs.writeFileSync(path.join(dir,"unreviewed.cjs"),"unexpected");
 assert.throws(()=>verifyBundle(dir,sha(manifest)),/Unreviewed bundle file/);
 fs.unlinkSync(path.join(dir,"unreviewed.cjs"));fs.unlinkSync(path.join(dir,"windows-adapter.cjs"));
 assert.throws(()=>verifyBundle(dir,sha(manifest)),/missing/);
});
test("approved review filename and exact CI scope, no arbitrary path/fields/production",t=>{
 const dir=temp(t),name="12-1-42.json",file=path.join(dir,name);
 fs.writeFileSync(file,JSON.stringify(review));assert.deepEqual(loadApprovedReview(dir,name),review);
 assert.throws(()=>loadApprovedReview(dir,"../"+name));
 fs.writeFileSync(file,JSON.stringify({...review,jobId:99}));assert.throws(()=>loadApprovedReview(dir,name),/filename/);
 fs.writeFileSync(file,JSON.stringify({...review,jitConfig:"secret"}));assert.throws(()=>loadApprovedReview(dir,name),/fields/);
 fs.writeFileSync(file,JSON.stringify({...review,event:"push",workflow:".github/workflows/deploy-vps.yml",jobName:"deploy"}));
 assert.throws(()=>loadApprovedReview(dir,name),/Production/);
});
test("admission resource provider proves both platforms idle; running checks RAM only",async()=>{
 const calls=[];const platforms={linux:{inspectActive:async()=>{calls.push("linux");return false;}},
   windows:{inspectActive:async()=>{calls.push("windows");return true;}}};
 const resources=resourceProvider({platforms,stateDirectory:"ignored",readHost:()=>({availableBytes:100,freeDiskBytes:200})});
 assert.equal((await resources(undefined,{phase:"admission"})).activeGuest,true);
 assert.deepEqual(calls,["linux","windows"]);
 assert.equal((await resources(undefined,{phase:"running"})).activeGuest,true);assert.equal(calls.length,2);
 platforms.windows.inspectActive=async()=>null;
 await assert.rejects(resources(undefined,{phase:"admission"}),/unavailable/);
});
function admitted(r) {const role=profile(r);return {...role,expectedGuest:{repository:REPO,repositoryId:REPO_ID,
 runId:r.runId,attempt:r.attempt,jobName:r.jobName,event:r.event,eventSha:r.eventSha,workflowSha:r.eventSha,
 sourceSha:r.sourceSha,workflow:r.workflow,workflowRef:REPO+"/"+r.workflow+"@refs/pull/"+r.pr+"/merge",
 ref:"refs/pull/"+r.pr+"/merge",actorId:r.actorId,triggeringActorId:r.triggeringActorId,actor:"fixture",triggeringActor:"reviewer",
 headSha:r.headSha,baseSha:r.baseSha,prNumber:r.pr,upstream:null,upstreamDeployRunId:null}};}
test("approved one-shot uses common broker and exact owned adapter, never generic write",async t=>{
 const store=new FileLeaseStore(temp(t)),guest={os:"windows",sandboxId:"11111111-2222-3333-4444-555555555555"};
 let done=false,owned,steps=[];
 const platform={ready:true,inspectActive:async()=>false,
  prepare:async({recordGuest})=>{steps.push("prepare");recordGuest(guest);return guest;},
  verifyOwned:async(g)=>{assert.deepEqual(g,guest);return !done;},
  deliverJit:async({guest:g,secret,expectedGuest,review:r})=>{
    assert.deepEqual(g,guest);assert.ok(Buffer.isBuffer(secret));assert.equal(expectedGuest.jobName,"windows-installer");
    assert.equal(r.jobId,42);steps.push("deliver");return true;},
  stopReset:async g=>{assert.deepEqual(g,guest);steps.push("reset");done=true;},
  verifyStopped:async g=>{assert.deepEqual(g,guest);return done;},verifyNoPendingOperations:async()=>true};
 const api={checkQueued:async r=>admitted(r),
  readJob:async()=>({id:42,run_id:12,run_attempt:1,name:review.jobName,labels:profile(review).labels,status:"completed",conclusion:"success",runner_id:owned.id,runner_name:owned.name}),
  issueJit:async({runnerName,recordRunner,deliver,verifyOwned})=>{
    assert.equal(await verifyOwned(),true);owned={id:99,name:runnerName};recordRunner(owned);steps.push("record");
    assert.equal(await deliver(Buffer.from("synthetic"),admitted(review).expectedGuest),true);return owned;},
  unregister:async({review:r,runner,verifyStopped})=>{
    assert.equal(r.jobId,42);assert.deepEqual(runner,owned);assert.equal(await verifyStopped(),true);steps.push("unregister");},
  verifyRunnerAbsent:async()=>true};
 // An unready Linux execution adapter must still supply real inventory.
 // It is never invoked to prepare/register a reviewed Windows-only job.
 const unavailableLinux={...platform,ready:false,prepare:async()=>assert.fail("Linux prepare forbidden")};
 let linuxInventory=false;
 unavailableLinux.inspectActive=async()=>{if(linuxInventory===null)throw Error("unknown Linux inventory");return linuxInventory;};
 const giB=1024**3,platforms={windows:platform,linux:unavailableLinux};
 const resources=resourceProvider({platforms,stateDirectory:"ignored",readHost:()=>({availableBytes:16*giB,freeDiskBytes:120*giB})});
 linuxInventory=true;
 assert.equal((await runApprovedOneShot({review,api,platforms,store,linux,resources})).status,"idle");
 linuxInventory=null;
 assert.equal((await runApprovedOneShot({review,api,platforms,store,linux,resources})).status,"blocked");
 assert.deepEqual(steps,[]);
 linuxInventory=false;
 const result=await runApprovedOneShot({review,api,platforms,store,linux,resources});
 assert.equal(result.status,"success");assert.deepEqual(steps,["prepare","record","deliver","reset","unregister"]);
 assert.equal(store.read(),undefined);
 platform.ready=false;
 await assert.rejects(runApprovedOneShot({review,api,platforms,store,linux,resources}),/not ready/);
});
