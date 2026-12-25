"use strict";
// Test-only candidate. NOT imported by the host CLI, coordinator or broker.
// A positive result is a pure policy calculation, NOT permission to register,
// deliver GitHub credentials, provision network access or execute a release.
const {REPO,REPO_ID,validateQueuedReview}=require("./dispatch-policy.cjs");
const ROOT=".github/workflows/", DEPLOY=ROOT+"deploy-vps.yml", NATIVE=ROOT+"native-release-workflow.yml";
const predecessors=Object.freeze({
  deploy:[],prepare:["test-catalog"],windows:["test-catalog","prepare"],android:["test-catalog","prepare"],
  publish:["test-catalog","prepare","windows","android"],
  "cleanup-artifacts":["test-catalog","prepare","windows","android","publish"],
  "prune-releases":["test-catalog","prepare","windows","android","publish"]
});
const sha=s=>typeof s==="string"&&/^(?:[a-f0-9]{40}|[a-f0-9]{64})$/.test(s);
const positive=n=>Number.isSafeInteger(n)&&n>0;
const repo=r=>r?.id===REPO_ID&&r.full_name===REPO;
const requireMatch=(v,m)=>{if(!v)throw Error(m);};
function validateProductionCandidate(review,snapshot,approval){
  requireMatch(approval?.scope==="production-candidate"&&approval.runId===review?.runId&&approval.attempt===review?.attempt&&
    approval.jobId===review?.jobId&&approval.actorId===review?.actorId&&approval.triggeringActorId===review?.triggeringActorId&&
    approval.workflow===review?.workflow&&approval.jobName===review?.jobName&&approval.event===review?.event&&
    approval.mainSha===review?.headSha&&approval.workflowBlobSha===review?.workflowBlobSha&&sha(approval.mainSha),
    "Independent exact production review required");
  const result=validateQueuedReview(review,snapshot,{productionEnabled:true});
  requireMatch(result.kind==="production"&&Object.hasOwn(predecessors,review.jobName),"Production role required");
  requireMatch(review.headSha===review.eventSha&&review.headSha===review.sourceSha&&review.headSha===approval.mainSha&&
    review.pr==null&&review.baseSha==null&&Array.isArray(snapshot.run.pull_requests)&&snapshot.run.pull_requests.length===0,
    "Review one current main source and workflow SHA; no PR context");
  if(review.workflow===DEPLOY){
    requireMatch(review.jobName==="deploy"&&["push","workflow_dispatch"].includes(review.event)&&
      review.upstreamDeployRunId==null&&approval.upstream==null,"Standalone reviewed main deploy required");
  }else{
    // First production rollout only uses the automatic successful deployment
    // event. The existing hosted manual recovery path remains unchanged.
    const upstream=snapshot.upstream,blob=snapshot.upstreamWorkflowBlob,approved=approval.upstream;
    requireMatch(review.workflow===NATIVE&&review.event==="workflow_run"&&approved&&
      positive(approved.runId)&&positive(approved.attempt)&&sha(approved.workflowBlobSha)&&
      approved.runId===review.upstreamDeployRunId&&approved.mainSha===approval.mainSha&&
      upstream.id===approved.runId&&upstream.run_attempt===approved.attempt&&
      ["push","workflow_dispatch"].includes(upstream.event)&&Array.isArray(upstream.pull_requests)&&upstream.pull_requests.length===0&&
      blob?.type==="file"&&blob.path===DEPLOY&&blob.ref===approval.mainSha&&blob.sha===approved.workflowBlobSha&&
      repo(upstream.repository)&&repo(upstream.head_repository),"Exact reviewed successful main deploy event and blob required");
    const deployment=snapshot.upstreamJobs?.filter(j=>j.name==="deploy");
    requireMatch(Array.isArray(deployment)&&deployment.length===1&&deployment[0].run_id===approved.runId&&
      deployment[0].run_attempt===approved.attempt&&deployment[0].status==="completed"&&deployment[0].conclusion==="success",
      "Exact successful upstream deploy job required");
  }
  for(const name of predecessors[review.jobName]){
    const jobs=snapshot.jobs.filter(j=>j.name===name);
    requireMatch(jobs.length===1&&jobs[0].run_id===review.runId&&jobs[0].run_attempt===review.attempt&&
      jobs[0].status==="completed"&&jobs[0].conclusion==="success", "Exact same-attempt successful prerequisite required");
  }
  return Object.freeze({candidate:true,kind:result.kind,os:result.os,labels:result.labels,
    requiresVps:review.jobName==="deploy"||review.jobName==="publish",
    // Deliberately never returns a live activation flag/credential.
    liveAuthorization:false});
}
module.exports={validateProductionCandidate};
