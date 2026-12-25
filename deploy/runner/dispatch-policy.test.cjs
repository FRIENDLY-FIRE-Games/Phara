"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict");
const {REPO,REPO_ID,profile,validateQueuedReview,enoughMemory}=require("./dispatch-policy.cjs");
const ref={id:REPO_ID,full_name:REPO};
const S=(s)=>s.repeat(40);
function scenario() {
  const review={runId:12,attempt:2,jobId:42,actorId:7,triggeringActorId:8,
    workflow:".github/workflows/ci.yml",jobName:"checks",event:"pull_request",pr:9,
    headSha:S("a"),eventSha:S("b"),sourceSha:S("b"),baseSha:S("c"),workflowBlobSha:S("d")};
  const snapshot={
    repo:{...ref,private:true,allow_forking:false,default_branch:"main"},
    forks:{run_workflows_from_fork_pull_requests:false,send_secrets_and_variables:false,send_write_tokens_to_workflows:false},
    run:{id:12,run_attempt:2,event:"pull_request",head_sha:S("a"),repository:ref,head_repository:ref,
      actor:{id:7,login:"fixture-author"},triggering_actor:{id:8,login:"fixture-reviewer"},status:"queued",conclusion:null,workflow_id:5,path:review.workflow,
      head_branch:"feat/test",pull_requests:[{number:9}]},
    workflow:{id:5,path:review.workflow,state:"active"},
    workflowBlob:{path:review.workflow,type:"file",sha:S("d"),ref:S("b")},
    pr:{number:9,state:"open",draft:false,head:{sha:S("a"),ref:"feat/test",repo:ref},base:{ref:"main",sha:S("c"),repo:ref},merge_commit_sha:S("b")},
    mainRef:{ref:"refs/heads/main",object:{type:"commit",sha:S("c")}},
    mergeRef:{ref:"refs/pull/9/merge",object:{type:"commit",sha:S("b")}},
    mergeCommit:{sha:S("b"),parents:[{sha:S("c")},{sha:S("a")}]},
    jobs:[{id:42,run_id:12,run_attempt:2,name:"checks",status:"queued",labels:profile(review).labels,runner_id:null,conclusion:null}],
  };
  return {review,snapshot};
}
test("exact reviewed PR and one queued matching job",()=>{
  const {review,snapshot}=scenario();const result=validateQueuedReview(review,snapshot);
  assert.deepEqual(result.labels,["self-hosted","phara-linux","phara-ci","phara-12-2-checks"]);
  assert.equal(result.expectedGuest.workflowRef,REPO+"/.github/workflows/ci.yml@refs/pull/9/merge");
});
test("reject any changed workflow blob, merge ref, actor, repo or fork policy",()=>{
  for(const mutate of [
    s=>s.workflowBlob.sha=S("f"),s=>s.mergeRef.object.sha=S("f"),s=>s.mainRef.object.sha=S("f"),
    s=>s.mergeCommit.parents.reverse(),s=>s.run.triggering_actor.id=99,s=>s.repo.allow_forking=true,
    s=>s.run.head_repository={id:9,full_name:REPO},s=>s.forks.send_secrets_and_variables=true,
    s=>s.pr.draft=true,s=>s.run.pull_requests=[],s=>s.jobs[0].labels.push("unexpected"),
    s=>s.jobs[0].runner_id=99,s=>s.jobs.push({...s.jobs[0],id:99}),
    s=>s.jobs[0].status="in_progress",s=>s.run.run_attempt=3
  ]) {const {review,snapshot}=scenario();mutate(snapshot);assert.throws(()=>validateQueuedReview(review,snapshot));}
});
test("workflow/job allowlist, production off by default, canary branch",()=>{
  const {review,snapshot}=scenario();
  assert.throws(()=>profile({...review,workflow:".github/workflows/evil.yml"}));
  assert.throws(()=>profile({...review,workflow:".github/workflows/deploy-vps.yml",jobName:"deploy",event:"push"}),/Production/);
  const canary={...review,workflow:".github/workflows/self-hosted-canary.yml",jobName:"windows-canary",event:"push",headSha:S("b")};
  snapshot.run={...snapshot.run,path:canary.workflow,event:"push",head_sha:S("b"),head_branch:"ops/self-hosted-actions"};
  snapshot.workflow.path=canary.workflow;snapshot.workflowBlob.path=canary.workflow;
  snapshot.jobs[0]={...snapshot.jobs[0],name:canary.jobName,labels:profile(canary).labels};
  assert.equal(validateQueuedReview(canary,snapshot).os,"windows");
  snapshot.run.head_branch="main";assert.throws(()=>validateQueuedReview(canary,snapshot));
});
test("production workflow_run requires exact upstream successful deployment",()=>{
  const {review,snapshot}=scenario();
  const prod={...review,workflow:".github/workflows/native-release-workflow.yml",jobName:"publish",event:"workflow_run",
    headSha:S("b"),sourceSha:S("a"),upstreamDeployRunId:101};
  const cfg={productionEnabled:true};
  snapshot.run={...snapshot.run,path:prod.workflow,event:prod.event,head_sha:S("b"),head_branch:"main"};
  snapshot.workflow.path=prod.workflow;snapshot.workflowBlob.path=prod.workflow;
  snapshot.mainRef.object.sha=S("b");
  snapshot.jobs[0]={...snapshot.jobs[0],name:prod.jobName,labels:profile(prod,cfg).labels};
  snapshot.upstream={id:101,path:".github/workflows/deploy-vps.yml",status:"completed",conclusion:"success",
    head_branch:"main",head_sha:S("a"),repository:ref,head_repository:ref};
  assert.equal(validateQueuedReview(prod,snapshot,cfg).kind,"production");
  snapshot.upstream.conclusion="failure";assert.throws(()=>validateQueuedReview(prod,snapshot,cfg));
});
test("host memory/disk gates and one guest only",()=>{
  const GiB=1024**3;
  assert.equal(enoughMemory("linux",10*GiB,false,100*GiB),true);
  assert.equal(enoughMemory("windows",11*GiB,false,100*GiB),false);
  assert.equal(enoughMemory("windows",12*GiB,false,50*GiB),true);
  assert.equal(enoughMemory("linux",32*GiB,true,100*GiB),false);
  assert.equal(enoughMemory("linux",32*GiB,false,99*GiB),false);
});

test("read-only API collector uses exact authorized endpoints and no unreviewed workflow path",()=>{
 const {review,snapshot}=scenario();
 const {checkQueued}=require("./dispatch-check.cjs");
 const prefix="repos/"+REPO;
 const endpoints=new Map([
   [prefix,snapshot.repo],[prefix+"/actions/permissions/fork-pr-workflows-private-repos",snapshot.forks],
   [prefix+"/actions/runs/12",snapshot.run],[prefix+"/actions/workflows/ci.yml",snapshot.workflow],
   [prefix+"/actions/runs/12/attempts/2/jobs?per_page=100",{total_count:1,jobs:snapshot.jobs}],
   [prefix+"/git/ref/heads/main",snapshot.mainRef],[prefix+"/contents/.github/workflows/ci.yml?ref="+review.eventSha,snapshot.workflowBlob],
   [prefix+"/pulls/9",snapshot.pr],[prefix+"/git/ref/pull/9/merge",snapshot.mergeRef],
   [prefix+"/git/commits/"+review.eventSha,snapshot.mergeCommit],
 ]);
 const seen=[];
 const get=path=>{seen.push(path);assert.ok(endpoints.has(path));return endpoints.get(path);};
 assert.equal(checkQueued(review,{},get).os,"linux");
 assert.equal(seen.length,endpoints.size);
 seen.length=0;assert.throws(()=>checkQueued({...review,workflow:".github/workflows/../../evil"}, {},get));
 assert.equal(seen.length,0);
});
