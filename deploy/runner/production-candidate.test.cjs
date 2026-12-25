"use strict";
const {test}=require("node:test"),assert=require("node:assert/strict");
const {REPO,REPO_ID,profile}=require("./dispatch-policy.cjs");
const {validateProductionCandidate}=require("./production-candidate.cjs");
const S=a=>a.repeat(40),ref={id:REPO_ID,full_name:REPO};
function fixture(jobName="publish"){
 const deploy=jobName==="deploy",workflow=".github/workflows/"+(deploy?"deploy-vps.yml":"native-release-workflow.yml"),event=deploy?"push":"workflow_run";
 const review={runId:123,attempt:1,jobId:456,actorId:7,triggeringActorId:8,workflow,jobName,event,
  headSha:S("a"),eventSha:S("a"),sourceSha:S("a"),workflowBlobSha:S("b"),...(deploy?{}:{upstreamDeployRunId:99})};
 const approval={scope:"production-candidate",runId:review.runId,attempt:review.attempt,jobId:review.jobId,actorId:7,triggeringActorId:8,
  workflow,jobName,event,mainSha:S("a"),workflowBlobSha:S("b"),...(deploy?{}:{upstream:{runId:99,attempt:2,mainSha:S("a"),workflowBlobSha:S("c")}})};
 const completed=(name,id)=>({name,id,run_id:123,run_attempt:1,status:"completed",conclusion:"success"});
 const jobs=[{name:jobName,id:456,run_id:123,run_attempt:1,status:"queued",conclusion:null,runner_id:null,labels:profile(review,{productionEnabled:true}).labels}];
 const needed={deploy:[],prepare:["test-catalog"],windows:["test-catalog","prepare"],android:["test-catalog","prepare"],publish:["test-catalog","prepare","windows","android"],"cleanup-artifacts":["test-catalog","prepare","windows","android","publish"],"prune-releases":["test-catalog","prepare","windows","android","publish"]};
 needed[jobName].forEach((n,i)=>jobs.push(completed(n,i+1)));
 const snapshot={repo:{...ref,private:true,allow_forking:false,default_branch:"main"},forks:{run_workflows_from_fork_pull_requests:false,send_secrets_and_variables:false,send_write_tokens_to_workflows:false},
  run:{id:123,run_attempt:1,event,head_sha:S("a"),head_branch:"main",repository:ref,head_repository:ref,status:"in_progress",conclusion:null,
   actor:{id:7,login:"fixture-author"},triggering_actor:{id:8,login:"fixture-reviewer"},workflow_id:5,path:workflow,pull_requests:[]},
  workflow:{id:5,path:workflow,state:"active"},workflowBlob:{type:"file",path:workflow,ref:S("a"),sha:S("b")},
  mainRef:{ref:"refs/heads/main",object:{type:"commit",sha:S("a")}},jobs,
  upstream:{id:99,run_attempt:2,event:"push",path:".github/workflows/deploy-vps.yml",status:"completed",conclusion:"success",head_branch:"main",head_sha:S("a"),repository:ref,head_repository:ref,pull_requests:[]},
  upstreamWorkflowBlob:{type:"file",path:".github/workflows/deploy-vps.yml",ref:S("a"),sha:S("c")},
  upstreamJobs:[{id:98,name:"deploy",run_id:99,run_attempt:2,status:"completed",conclusion:"success"}]};
 return {review,snapshot,approval};
}
test("pure exact current-main production candidates, nothing enabled",()=>{
 for(const name of ["deploy","prepare","windows","android","publish","cleanup-artifacts","prune-releases"]){
  const {review,snapshot,approval}=fixture(name),result=validateProductionCandidate(review,snapshot,approval);
  assert.equal(result.kind,"production");assert.equal(result.liveAuthorization,false);assert.equal(result.os,name==="windows"?"windows":"linux");
  assert.deepEqual(result.labels,["self-hosted","phara-"+result.os,"phara-production","phara-123-1-"+name]);
  assert.equal(result.requiresVps,["deploy","publish"].includes(name));assert.throws(()=>profile(review),/disabled/);
 }
});
test("no stale source, PR, ambiguous approval, wrong blob, actor, job or upstream",()=>{
 for(const mutate of [
  x=>x.approval=null,x=>x.approval.jobId++,x=>x.approval.actorId++,x=>x.approval.mainSha=S("d"),x=>x.review.sourceSha=S("d"),
  x=>x.review.pr=10,x=>x.snapshot.run.pull_requests.push({number:10}),x=>x.snapshot.run.head_branch="feature",x=>x.snapshot.mainRef.object.sha=S("d"),
  x=>x.snapshot.workflowBlob.sha=S("d"),x=>x.snapshot.upstream.run_attempt++,x=>x.snapshot.upstream.conclusion="failure",x=>x.snapshot.upstream.event="pull_request",
  x=>x.snapshot.upstream.head_repository={id:1,full_name:REPO},x=>x.snapshot.upstreamWorkflowBlob.sha=S("d"),x=>x.snapshot.upstreamJobs[0].conclusion="failure",
  x=>x.snapshot.jobs[0].labels[2]="phara-ci",x=>x.snapshot.jobs[0].runner_id=1,x=>x.snapshot.jobs[1].run_attempt++,x=>x.snapshot.jobs[1].conclusion="cancelled",
  x=>x.snapshot.jobs.push({...x.snapshot.jobs[1],id:99}),x=>x.review.event="workflow_dispatch"
 ]){const x=fixture();mutate(x);assert.throws(()=>validateProductionCandidate(x.review,x.snapshot,x.approval));}
});
test("release cleanup cannot delete after failed/missing publish; production candidate not accessible through CI adapter",()=>{
 for(const name of ["cleanup-artifacts","prune-releases"]){const x=fixture(name);x.snapshot.jobs.find(j=>j.name==="publish").conclusion="failure";assert.throws(()=>validateProductionCandidate(x.review,x.snapshot,x.approval),/prerequisite/);}
 const {review}=fixture("deploy");const {loadApprovedReview}=require("./one-shot-ci.cjs");assert.equal(typeof loadApprovedReview,"function");assert.throws(()=>profile(review),/disabled/);
});
