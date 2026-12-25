"use strict";
// Read-only admission check, not a dispatcher or registration script.
// Install a reviewed copy outside the checkout; never run PR-authored files on host.
const {spawnSync}=require("node:child_process");
const {REPO,profile,validateQueuedReview}=require("./dispatch-policy.cjs");
const API="repos/"+REPO;

function ghGet(path) {
  // Existing gh authentication stays in the user session. Discard stdout and
  // stderr on failure. Never print API response bodies, tokens or CLI argv logs.
  // This dispatcher is for the Windows host. Do not resolve an executable
  // from a PR checkout or arbitrary PATH and never enable gh debug output.
  if(process.platform!=="win32")throw Error("Read-only checker host must be Windows");
  const gh="C:\\Program Files\\GitHub CLI\\gh.exe";
  const env={...process.env};
  for(const key of ["GH_DEBUG","GH_TOKEN","GITHUB_TOKEN","GH_ENTERPRISE_TOKEN","GITHUB_ENTERPRISE_TOKEN"])delete env[key];
  const result=spawnSync(gh,["api","--method","GET",path],{
    cwd:"C:\\Program Files\\GitHub CLI",env,encoding:"utf8",stdio:["ignore","pipe","pipe"],windowsHide:true,timeout:30000,maxBuffer:8*1024*1024});
  if(result.error||result.status!==0)throw Error("Read-only GitHub request failed");
  try{return JSON.parse(result.stdout);}catch{throw Error("Malformed GitHub response");}
}
function snapshotPlan(review,options={}) {
  const role=profile(review,options);
  const plan={repo:API,forks:API+"/actions/permissions/fork-pr-workflows-private-repos",
    run:API+"/actions/runs/"+review.runId,workflow:API+"/actions/workflows/"+role.file,
    mainRef:API+"/git/ref/heads/main",blob:API+"/contents/"+review.workflow+"?ref="+review.eventSha};
  if(review.event==="pull_request"){
    if(!Number.isSafeInteger(review.pr)||review.pr<=0)throw Error("Require exact PR");
    plan.pr=API+"/pulls/"+review.pr;
    plan.mergeRef=API+"/git/ref/pull/"+review.pr+"/merge";
    plan.mergeCommit=API+"/git/commits/"+review.eventSha;
  }else if(review.event==="workflow_run"){
    if(!Number.isSafeInteger(review.upstreamDeployRunId)||review.upstreamDeployRunId<=0)throw Error("Require exact upstream run");
    plan.upstream=API+"/actions/runs/"+review.upstreamDeployRunId;
  }
  // Fetch the exact attempt jobs last: this is the most volatile resource.
  plan.raw=API+"/actions/runs/"+review.runId+"/attempts/"+review.attempt+"/jobs?per_page=100";
  return plan;
}
function assembleSnapshot(review,data) {
  const {raw,blob,...snapshot}=data;
  if(!Array.isArray(raw?.jobs)||raw.total_count!==raw.jobs.length)throw Error("Unexpected paginated job collection");
  return {...snapshot,jobs:raw.jobs,workflowBlob:{path:blob.path,type:blob.type,sha:blob.sha,ref:review.eventSha}};
}
function collectSnapshot(review,get=ghGet,options={}) {
  const data={};for(const [key,endpoint] of Object.entries(snapshotPlan(review,options)))data[key]=get(endpoint);
  return assembleSnapshot(review,data);
}
async function collectSnapshotAsync(review,get,options={}) {
  const data={};for(const [key,endpoint] of Object.entries(snapshotPlan(review,options)))data[key]=await get(endpoint);
  return assembleSnapshot(review,data);
}
function checkQueued(review,options={},get=ghGet){
  return validateQueuedReview(review,collectSnapshot(review,get,options),options);
}
module.exports={collectSnapshot,collectSnapshotAsync,checkQueued};
if(require.main===module){
  // Production is intentionally disallowed by this CLI. A future host
  // production broker must be separately reviewed and explicitly enabled.
  try{
    if(process.argv.length!==3)throw Error("Usage: node dispatch-check.cjs REVIEWED_JOB.json");
    const fs=require("node:fs");
    let review;
    try{review=JSON.parse(fs.readFileSync(process.argv[2],"utf8"));}
    catch{throw Error("Invalid reviewed job file");}
    const admitted=checkQueued(review);
    process.stdout.write(JSON.stringify({status:"admitted",...admitted})+"\n");
  }catch(error){process.stderr.write("Queue admission refused. "+(error instanceof Error && !/JSON|token|key|password/i.test(error.message)?error.message:"Invalid review or response")+"\n");process.exitCode=1;}
}
