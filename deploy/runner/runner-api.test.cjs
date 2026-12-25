"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict");
const {REPO,REPO_ID,profile}=require("./dispatch-policy.cjs");
const {createRunnerApi}=require("./runner-api.cjs");
const API="repos/"+REPO,S=c=>c.repeat(40),ref={id:REPO_ID,full_name:REPO};
const review={runId:12,attempt:1,jobId:42,actorId:7,triggeringActorId:8,workflow:".github/workflows/native-windows-ci.yml",
  jobName:"windows-installer",event:"pull_request",pr:9,headSha:S("a"),eventSha:S("b"),sourceSha:S("b"),baseSha:S("c"),workflowBlobSha:S("d")};
const name="phara-sandbox-"+"f".repeat(32),runner={id:99,name};
const labels=profile(review).labels;
const queued={id:42,run_id:12,run_attempt:1,name:review.jobName,status:"queued",runner_id:null,conclusion:null,labels};
const syntheticJit="a".repeat(256);
function mock({finalJob=queued,registry=[],jit=syntheticJit,failGet=0,failPost=false}={}){
 const calls=[],events=[];
 const routes=new Map([
  [API,{...ref,private:true,allow_forking:false,default_branch:"main"}],
  [API+"/actions/permissions/fork-pr-workflows-private-repos",{run_workflows_from_fork_pull_requests:false,send_secrets_and_variables:false,send_write_tokens_to_workflows:false}],
  [API+"/actions/runs/12",{id:12,run_attempt:1,event:"pull_request",head_sha:S("a"),repository:ref,head_repository:ref,
    actor:{id:7,login:"fixture-author"},triggering_actor:{id:8,login:"fixture-reviewer"},status:"queued",conclusion:null,
    workflow_id:5,path:review.workflow,head_branch:"feat/test",pull_requests:[{number:9}]}],
  [API+"/actions/workflows/native-windows-ci.yml",{id:5,path:review.workflow,state:"active"}],
  [API+"/git/ref/heads/main",{ref:"refs/heads/main",object:{type:"commit",sha:S("c")}}],
  [API+"/contents/"+review.workflow+"?ref="+review.eventSha,{path:review.workflow,type:"file",sha:S("d")}],
  [API+"/pulls/9",{number:9,state:"open",draft:false,head:{sha:S("a"),ref:"feat/test",repo:ref},
    base:{ref:"main",sha:S("c"),repo:ref},merge_commit_sha:S("b")}],
  [API+"/git/ref/pull/9/merge",{ref:"refs/pull/9/merge",object:{type:"commit",sha:S("b")}}],
  [API+"/git/commits/"+review.eventSha,{sha:S("b"),parents:[{sha:S("c")},{sha:S("a")}]}],
  [API+"/actions/runs/12/attempts/1/jobs?per_page=100",{total_count:1,jobs:[queued]}],
  [API+"/actions/jobs/42",finalJob],
 ]);
 const request=async(method,path,body)=>{
  calls.push({method,path,body});
  if(method==="GET"){
    if(failGet-->0)throw Error("transient test");
    if(path===API+"/actions/runners?per_page=100&page=1")return {runners:registry};
    assert.ok(routes.has(path));return routes.get(path);
  }
  if(method==="POST"){
    assert.equal(path,API+"/actions/runners/generate-jitconfig");
    assert.deepEqual(body,{name,runner_group_id:1,labels,work_folder:"_work"});
    if(failPost)throw Error("lost write response");
    return {runner,encoded_jit_config:jit};
  }
  if(method==="DELETE"){assert.equal(path,API+"/actions/runners/99");registry.splice(0,registry.length);return null;}
  throw Error("Unexpected request");
 };
 const api=createRunnerApi(request,{backoff:async()=>{}});
 let buffer;
 const issue=overrides=>api.issueJit({review,runnerName:name,verifyOwned:async()=>true,
  recordRunner:r=>{assert.deepEqual(r,runner);events.push("record");},
  deliver:async(secret,expected)=>{assert.equal(events[0],"record");assert.equal(secret.toString("ascii"),syntheticJit);
    assert.equal(expected.ref,"refs/pull/9/merge");assert.equal(expected.actorId,7);assert.equal(expected.triggeringActor,"fixture-reviewer");
    buffer=secret;events.push("deliver");return true;},...overrides});
 return {api,calls,events,issue,buffer:()=>buffer};
}
test("exact final GET then one JIT POST, record ID before delivery, zero secret buffer",async()=>{
 const m=mock();
 assert.deepEqual(await m.issue(),runner);
 const post=m.calls.findIndex(c=>c.method==="POST");
 assert.equal(m.calls[post-1].path,API+"/actions/jobs/42");
 assert.deepEqual(m.events,["record","deliver"]);assert.ok(m.buffer().every(byte=>byte===0));
 assert.ok(!JSON.stringify(m.calls).includes(syntheticJit));
});
test("no write if queue changed, ownership changed or production selected",async()=>{
 for(const item of [
   {mock:mock({finalJob:{...queued,status:"in_progress",runner_id:123}}),args:{}},
   {mock:mock(),args:{verifyOwned:async()=>false}},
   {mock:mock(),args:{review:{...review,workflow:".github/workflows/deploy-vps.yml",jobName:"deploy",event:"push"}}}
 ]) {
   await assert.rejects(item.mock.issue(item.args));
   assert.ok(item.mock.calls.every(c=>c.method==="GET"));
 }
});
test("invalid JIT still records own ID; transient GET retries, POST never retries",async()=>{
 const bad=mock({jit:"bad"});await assert.rejects(bad.issue());assert.deepEqual(bad.events,["record"]);
 const ok=mock({failGet:2});assert.deepEqual(await ok.issue(),runner);
 const lost=mock({failPost:true});await assert.rejects(lost.issue());
 assert.equal(lost.calls.filter(c=>c.method==="POST").length,1);
});
function row(changes={}){
 return {...runner,status:"offline",busy:false,labels:[...labels,"Windows","X64"].map(name=>({name})),...changes};
}
test("unregister only exact reserved offline runner after owned guest stop, absent is idempotent",async()=>{
 const m=mock({registry:[row()]});
 await m.api.unregister({review,runner,labels,verifyStopped:async()=>true});
 assert.equal(await m.api.verifyRunnerAbsent(review,runner,labels),true);
 await m.api.unregister({review,runner,labels,verifyStopped:async()=>true});
 assert.equal(m.calls.filter(c=>c.method==="DELETE").length,1);
});
test("refuse busy/online/mismatched runner, wrong labels, unverified stop; no delete",async()=>{
 for(const registry of [[row({busy:true})],[row({status:"online"})],[row({id:101})],
   [row({labels:[{name:"other"}]})],[row({name:"different"})]]){
  const m=mock({registry});await assert.rejects(m.api.unregister({review,runner,labels,verifyStopped:async()=>true}));
  assert.ok(m.calls.every(c=>c.method==="GET"));
 }
 const m=mock({registry:[row()]});
 await assert.rejects(m.api.unregister({review,runner,labels,verifyStopped:async()=>false}));
 await assert.rejects(m.api.unregister({review,runner,labels:[...labels.slice(0,3),"phara-99-1-windows-installer"],verifyStopped:async()=>true}));
 assert.equal(m.calls.length,0);
});
