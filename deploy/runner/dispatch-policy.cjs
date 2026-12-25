"use strict";
// Pure admission policy for a trusted HOST copy, never execute a PR checkout
// on the host. No API calls, processes, filesystem or secret handling here.
const REPO = "FRIENDLY-FIRE-Games/Phara", REPO_ID = 1480755663;
const ROOT = ".github/workflows/";
const CI = Object.freeze({
  "ci.yml": { checks: "linux", events: ["pull_request"] },
  "dependency-upgrade.yml": { rehearsal: "linux", events: ["pull_request", "workflow_dispatch"] },
  "mixed-load-rehearsal.yml": { rehearsal: "linux", events: ["workflow_dispatch"] },
  "native-android-ci.yml": { "android-apk": "linux", events: ["pull_request", "workflow_dispatch"] },
  "native-windows-ci.yml": { "windows-installer": "windows", events: ["pull_request", "workflow_dispatch"] },
  "security.yml": { dependencies: "linux", events: ["pull_request", "workflow_dispatch"] },
  "native-release-workflow.yml": { "test-catalog": "linux", events: ["pull_request", "workflow_dispatch", "workflow_run"] },
  "self-hosted-canary.yml": { "linux-canary": "linux", "windows-canary": "windows", events: ["push"] },
});
const PROD = Object.freeze({
  "deploy-vps.yml": { deploy: "linux", events: ["push", "workflow_dispatch"] },
  "native-release-workflow.yml": { prepare: "linux", windows: "windows", android: "linux", publish: "linux",
    "cleanup-artifacts": "linux", "prune-releases": "linux", events: ["workflow_run", "workflow_dispatch"] },
});
const positive = n => Number.isSafeInteger(n) && n > 0;
const sha = s => typeof s === "string" && /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/.test(s);
const own = (o,k) => Object.hasOwn(o,k);
const login = s => typeof s==="string" && /^[A-Za-z0-9][A-Za-z0-9-]{0,99}(?:\[bot\])?$/.test(s);
function requireMatch(value, message) { if (!value) throw new Error(message); }
function sameLabels(given, expected) {
  return Array.isArray(given) && given.length === expected.length &&
    given.every(x=>typeof x==="string") && new Set(given.map(x=>x.toLowerCase())).size===expected.length &&
    expected.every(x=>given.some(y=>y.toLowerCase()===x));
}
function profile(review, { productionEnabled=false } = {}) {
  requireMatch(review && positive(review.runId) && positive(review.attempt) && positive(review.jobId) &&
    positive(review.actorId) && positive(review.triggeringActorId) &&
    sha(review.headSha) && sha(review.eventSha) && sha(review.sourceSha) && sha(review.workflowBlobSha),
  "Exact reviewed identity required");
  requireMatch(typeof review.workflow==="string" && review.workflow.startsWith(ROOT), "Workflow not allowed");
  const file=review.workflow.slice(ROOT.length);
  const job=review.jobName;
  let kind, os, entry;
  if (own(CI,file) && own(CI[file],job) && job!=="events") {
    kind="ci";entry=CI[file];os=entry[job];
  } else if (own(PROD,file) && own(PROD[file],job) && job!=="events") {
    requireMatch(productionEnabled===true, "Production dispatch disabled");
    kind="production";entry=PROD[file];os=entry[job];
  } else throw new Error("Workflow/job not allowed");
  requireMatch(entry.events.includes(review.event), "Event not allowed");
  return {kind,os,file,labels:["self-hosted","phara-"+os,"phara-"+kind,"phara-"+review.runId+"-"+review.attempt+"-"+job]};
}
function sameRepo(ref) { return ref?.id===REPO_ID && ref.full_name===REPO; }
function validateQueuedReview(review, snapshot, options = {}) {
  const role=profile(review,options);
  const {repo,forks,run,workflow,jobs,workflowBlob,pr,mainRef,mergeRef,mergeCommit,upstream}=snapshot ?? {};
  requireMatch(sameRepo(repo) && repo.private===true && repo.allow_forking===false && repo.default_branch==="main",
    "Repository trust settings changed");
  requireMatch(forks?.run_workflows_from_fork_pull_requests===false && forks.send_secrets_and_variables===false &&
    forks.send_write_tokens_to_workflows===false, "Fork workflow policy changed");
  requireMatch(workflow?.path===review.workflow && workflow.state==="active" &&
    run?.workflow_id===workflow.id && run.path===review.workflow && positive(workflow.id), "Workflow identity changed");
  requireMatch(run?.id===review.runId && run.run_attempt===review.attempt && run.event===review.event &&
    run.head_sha===review.headSha && sameRepo(run.repository) && sameRepo(run.head_repository) &&
    run.actor?.id===review.actorId && run.triggering_actor?.id===review.triggeringActorId &&
    login(run.actor.login) && login(run.triggering_actor.login) &&
    ["queued","in_progress","waiting","pending","requested"].includes(run.status) && run.conclusion==null,
    "Reviewed run changed or completed");
  requireMatch(workflowBlob?.path===review.workflow && workflowBlob.type==="file" &&
    workflowBlob.sha===review.workflowBlobSha && workflowBlob.ref===review.eventSha,
    "Workflow blob at reviewed event SHA changed");
  const currentMain=mainRef?.ref==="refs/heads/main" && mainRef.object?.type==="commit" ? mainRef.object.sha : undefined;
  if (review.event==="pull_request") {
    requireMatch(role.kind==="ci" && positive(review.pr) && sha(review.baseSha) &&
      pr?.number===review.pr && pr.state==="open" && pr.draft===false &&
      pr.head?.sha===review.headSha && pr.head.ref===run.head_branch && sameRepo(pr.head.repo) &&
      pr.base?.ref==="main" && pr.base.sha===review.baseSha && sameRepo(pr.base.repo) &&
      currentMain===review.baseSha && pr.merge_commit_sha===review.eventSha &&
      Array.isArray(run.pull_requests) && run.pull_requests.length===1 && run.pull_requests[0].number===review.pr,
      "PR or base changed; review the new merge SHA");
    requireMatch(mergeRef?.ref==="refs/pull/"+review.pr+"/merge" && mergeRef.object?.type==="commit" &&
      mergeRef.object.sha===review.eventSha && review.sourceSha===review.eventSha &&
      mergeCommit?.sha===review.eventSha && Array.isArray(mergeCommit.parents) &&
      mergeCommit.parents.length===2 && mergeCommit.parents[0].sha===review.baseSha &&
      mergeCommit.parents[1].sha===review.headSha, "PR checkout merge commit changed");
  } else if (role.file==="self-hosted-canary.yml") {
    requireMatch(review.event==="push" && run.head_branch==="ops/self-hosted-actions" &&
      review.eventSha===review.headSha && review.sourceSha===review.headSha,
      "Only reviewed canary branch push allowed");
  } else {
    requireMatch(run.head_branch==="main" && review.eventSha===review.headSha && currentMain===review.eventSha,
      "Only current reviewed main allowed");
    if (review.event==="workflow_run") {
      requireMatch(positive(review.upstreamDeployRunId) && upstream?.id===review.upstreamDeployRunId &&
        upstream.path===ROOT+"deploy-vps.yml" && upstream.status==="completed" && upstream.conclusion==="success" &&
        upstream.head_branch==="main" && upstream.head_sha===review.sourceSha && sameRepo(upstream.repository) &&
        sameRepo(upstream.head_repository), "Exact successful upstream deployment required");
    } else {
      requireMatch(review.sourceSha===review.eventSha, "Main source SHA mismatch");
    }
  }
  requireMatch(Array.isArray(jobs), "Jobs missing");
  const candidates=jobs.filter(job=>sameLabels(job.labels,role.labels) && job.status==="queued");
  requireMatch(candidates.length===1 && candidates[0].id===review.jobId &&
    candidates[0].run_id===review.runId && candidates[0].run_attempt===review.attempt &&
    candidates[0].name===review.jobName && !candidates[0].runner_id && candidates[0].conclusion==null,
    "Exact one unassigned queued job required");
  const ref=review.event==="pull_request" ? "refs/pull/"+review.pr+"/merge" :
    role.file==="self-hosted-canary.yml" ? "refs/heads/ops/self-hosted-actions" : "refs/heads/main";
  return { ...role, expectedGuest: { repository:REPO, repositoryId:REPO_ID,
    runId:review.runId, attempt:review.attempt, jobName:review.jobName,
    event:review.event, eventSha:review.eventSha, workflowSha:review.eventSha, sourceSha:review.sourceSha,
    workflow:review.workflow, workflowRef: REPO+"/"+review.workflow+"@"+ref,ref,
    actorId:review.actorId,triggeringActorId:review.triggeringActorId,actor:run.actor.login,triggeringActor:run.triggering_actor.login,
    headSha:review.headSha,baseSha:review.event==="pull_request"?review.baseSha:null,
    prNumber:review.event==="pull_request"?review.pr:null,
    upstreamDeployRunId:review.upstreamDeployRunId??null,
    upstream:review.event==="workflow_run"?{runId:review.upstreamDeployRunId,sourceSha:review.sourceSha,workflow:ROOT+"deploy-vps.yml"}:null } };
}
// Only a host pre-flight gate, not a credential or actual job hook.
function enoughMemory(os, availableBytes, activeGuest, freeDiskBytes) {
  return !activeGuest && Number.isSafeInteger(availableBytes) && Number.isSafeInteger(freeDiskBytes) &&
    (os==="linux" || os==="windows") && availableBytes >= (os==="windows"?12:10)*1024**3 &&
    freeDiskBytes >= (os==="windows"?50:100)*1024**3;
}
module.exports={REPO,REPO_ID,profile,validateQueuedReview,enoughMemory};
