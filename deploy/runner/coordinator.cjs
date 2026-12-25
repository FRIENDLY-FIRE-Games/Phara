"use strict";
// Ordinary-user, dependency-injected coordinator. Importing this module never
// starts guests, makes GitHub calls, requests elevation or registers a runner.
const fs=require("node:fs"),path=require("node:path"),crypto=require("node:crypto");
const {REPO,REPO_ID,profile,enoughMemory}=require("./dispatch-policy.cjs");
const GIB=1024**3,GUID=/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;
const REVIEW_FIELDS=["runId","attempt","jobId","actorId","triggeringActorId","workflow","jobName","event","pr",
  "headSha","baseSha","eventSha","sourceSha","workflowBlobSha","upstreamDeployRunId"];
const CI_TIMEOUTS={"ci.yml":30,"dependency-upgrade.yml":20,"mixed-load-rehearsal.yml":30,
  "native-android-ci.yml":30,"native-windows-ci.yml":30,"security.yml":10,
  "native-release-workflow.yml":10,"self-hosted-canary.yml":5};
const safeReview=review=>Object.fromEntries(REVIEW_FIELDS.filter(k=>review[k]!==undefined&&
  (k!=="pr"&&k!=="baseSha"||review.event==="pull_request")&&
  (k!=="upstreamDeployRunId"||review.event==="workflow_run")).map(k=>[k,review[k]]));
const nonce=()=>crypto.randomBytes(16).toString("hex");
const ownerIdentity=()=>({pid:process.pid,startedAt:Math.round(Date.now()-process.uptime()*1000),nonce:nonce()});
const sameOwner=(a,b)=>Boolean(a&&b&&Number.isSafeInteger(a.pid)&&a.pid>0&&Number.isSafeInteger(a.startedAt)&&typeof a.nonce==="string"&&a.pid===b.pid&&a.startedAt===b.startedAt&&a.nonce===b.nonce);
const fail=(code,stuck=false)=>Object.assign(new Error(code),{coordinatorCode:code,stuck});
const safeCode=error=>typeof error?.coordinatorCode==="string"&&/^[a-z-]+$/.test(error.coordinatorCode)
  ?error.coordinatorCode:"adapter-failure";
const demand=(value,code)=>{if(!value)throw fail(code);};
const sameLabels=(a,b)=>Array.isArray(a)&&a.length===b.length&&a.every(x=>typeof x==="string")&&
  new Set(a.map(x=>x.toLowerCase())).size===b.length&&b.every(x=>a.some(y=>y.toLowerCase()===x));
const positive=n=>Number.isSafeInteger(n)&&n>0;
const sameJob=(a,r)=>a?.id===r.jobId&&a.run_id===r.runId&&a.run_attempt===r.attempt&&a.name===r.jobName;
const sleep=ms=>new Promise(resolve=>setTimeout(resolve,ms));

// Use only in a host user-local ACL-protected directory outside any checkout.
// A stale lock is deliberately not removed automatically: an external
// controller must prove the old PID/start-time is dead. Lease remains intact.
class FileLeaseStore {
  constructor(directory) {
    this.dir=path.resolve(directory);fs.mkdirSync(this.dir,{recursive:true});
    const actual=fs.realpathSync(this.dir);
    demand(fs.lstatSync(this.dir).isDirectory()&&!fs.lstatSync(this.dir).isSymbolicLink()&&
      (process.platform==="win32"?actual.toLowerCase()===this.dir.toLowerCase():actual===this.dir),"lease-directory-not-owned-path");
    this.lock=path.join(this.dir,"controller.lock");this.file=path.join(this.dir,"active.json");
    this.recoveryLock=path.join(this.dir,"recovery.lock");this.owner=undefined;
  }
  readFile(file) {try{
      const meta=fs.lstatSync(file);demand(meta.isFile()&&!meta.isSymbolicLink()&&meta.size<=65536,"invalid-lease-file");
      return JSON.parse(fs.readFileSync(file,"utf8"));
    }catch(error){if(error.code==="ENOENT")return undefined;throw fail("invalid-lease-file");}}
  acquire(owner=ownerIdentity()) {
    if(this.owner)return false;
    let fd;
    try{fd=fs.openSync(this.lock,"wx",0o600);fs.writeFileSync(fd,JSON.stringify(owner));fs.fsyncSync(fd);}
    catch(error){if(error.code==="EEXIST")return false;throw fail("lock-acquire-failed");}
    finally{if(fd!==undefined)fs.closeSync(fd);}
    this.owner=owner;return true;
  }
  assertOwner(){demand(this.owner&&sameOwner(this.readFile(this.lock),this.owner),"lock-owner-changed");}
  read(){return this.readFile(this.file);}
  write(lease){
    this.assertOwner();const temp=path.join(this.dir,"active-"+nonce()+".tmp");let fd;
    try{fd=fs.openSync(temp,"wx",0o600);fs.writeFileSync(fd,JSON.stringify(lease));fs.fsyncSync(fd);
      fs.closeSync(fd);fd=undefined;fs.renameSync(temp,this.file);}
    finally{if(fd!==undefined)fs.closeSync(fd);if(fs.existsSync(temp))fs.unlinkSync(temp);}
  }
  clear(){this.assertOwner();try{fs.unlinkSync(this.file);}catch(error){if(error.code!=="ENOENT")throw error;}}
  release(){this.assertOwner();fs.unlinkSync(this.lock);this.owner=undefined;}
  inspect(){return {owner:this.readFile(this.lock),lease:this.read()};}
  // Explicit recovery operation. The proof callback is a trusted host adapter
  // (PID AND start-time comparison), not a process name or a timeout guess.
  async releaseDeadOwner(expected, verifyDead) {
    let fd;
    try{fd=fs.openSync(this.recoveryLock,"wx",0o600);}
    catch(error){if(error.code==="EEXIST")return false;throw fail("recovery-lock-failed");}
    try{
      const actual=this.readFile(this.lock);
      if(!sameOwner(actual,expected)||await verifyDead(actual)!==true)return false;
      if(!sameOwner(this.readFile(this.lock),expected))return false;
      fs.unlinkSync(this.lock);return true;
    }finally{fs.closeSync(fd);fs.unlinkSync(this.recoveryLock);}
  }
}

// On timeout ask the adapter to abort. It MUST settle before cleanup;
// otherwise a delayed launch/register might race the teardown. Retain the
// lease and block all later work instead of guessing that abort succeeded.
async function bounded(operation,limitMs,graceMs) {
  const controller=new AbortController();let timer,grace;
  const pending=Promise.resolve().then(()=>operation(controller.signal)).then(
    value=>({done:true,value}),error=>({done:true,error,failed:true}));
  const timeout=new Promise(resolve=>{timer=setTimeout(()=>resolve({done:false}),limitMs);});
  let result=await Promise.race([pending,timeout]);clearTimeout(timer);
  if(!result.done){
    controller.abort();
    result=await Promise.race([pending,new Promise(resolve=>{grace=setTimeout(()=>resolve({done:false}),graceMs);})]);
    clearTimeout(grace);throw fail("operation-timeout",!result.done);
  }
  if(result.failed)throw result.error;
  return result.value;
}
function validatedGuest(os,value,linux) {
  if(os==="linux"){
    demand(value?.os==="linux"&&GUID.test(value.vmId??"")&&GUID.test(value.checkpointId??"")&&
      value.vmId.toLowerCase()===String(linux?.vmId??"").toLowerCase()&&
      value.checkpointId.toLowerCase()===String(linux?.checkpointId??"").toLowerCase(),"guest-identity-mismatch");
    return {os,vmId:value.vmId,checkpointId:value.checkpointId};
  }
  demand(value?.os==="windows"&&GUID.test(value.sandboxId??""),"guest-identity-mismatch");
  return {os,sandboxId:value.sandboxId};
}
function limitsFor(admission){
  demand(admission.kind==="ci"&&Object.hasOwn(CI_TIMEOUTS,admission.file),"production-disabled");
  return (CI_TIMEOUTS[admission.file]+5)*60_000;
}
function sameGuest(a,b){return a?.os===b?.os&&JSON.stringify(a)===JSON.stringify(b);}
function validateAdmission(review,value) {
  const role=profile(review),expected=value?.expectedGuest;
  const ref=review.event==="pull_request"?"refs/pull/"+review.pr+"/merge":
    role.file==="self-hosted-canary.yml"?"refs/heads/ops/self-hosted-actions":"refs/heads/main";
  demand(value?.kind==="ci"&&value.os===role.os&&sameLabels(value.labels,role.labels)&&value.file===role.file&&
    expected?.repository===REPO&&expected.repositoryId===REPO_ID&&expected.runId===review.runId&&
    expected.attempt===review.attempt&&expected.jobName===review.jobName&&expected.event===review.event&&
    expected.eventSha===review.eventSha&&expected.workflowSha===review.eventSha&&expected.sourceSha===review.sourceSha&&
    expected.workflow===review.workflow&&expected.workflowRef===REPO+"/"+review.workflow+"@"+ref&&
    expected.ref===ref&&expected.actorId===review.actorId&&expected.triggeringActorId===review.triggeringActorId&&
    typeof expected.actor==="string"&&/^[A-Za-z0-9][A-Za-z0-9-]{0,99}(?:\[bot\])?$/.test(expected.actor)&&
    typeof expected.triggeringActor==="string"&&/^[A-Za-z0-9][A-Za-z0-9-]{0,99}(?:\[bot\])?$/.test(expected.triggeringActor)&&
    expected.headSha===review.headSha&&expected.baseSha===(review.baseSha??null)&&
    expected.prNumber===(review.pr??null)&&expected.upstreamDeployRunId===(review.upstreamDeployRunId??null)&&
    (review.event==="workflow_run"?expected.upstream?.runId===review.upstreamDeployRunId&&expected.upstream.sourceSha===review.sourceSha&&
      expected.upstream.workflow===".github/workflows/deploy-vps.yml":expected.upstream===null),"admission-mismatch");
  return value;
}

function createCoordinator({store,checkQueued,readJob,resources,adapters={},linux,
  now=Date.now,delay=sleep,pollMs=5000,prepareMs=12*60_000,registerMs=2*60_000,
  operationMs=60_000,graceMs=5000}){
  demand(store&&typeof checkQueued==="function"&&typeof readJob==="function"&&typeof resources==="function","bad-coordinator-config");
  const bound=(fn,ms=operationMs)=>bounded(fn,ms,graceMs);
  function put(lease,phase,reason){
    lease.phase=phase;lease.updatedAt=now();if(reason)lease.reason=reason;else delete lease.reason;
    store.write(lease);
  }
  function adapterFor(os){
    const adapter=adapters[os];
    return adapter?.ready===true&&["prepare","verifyOwned","register","stopReset","verifyStopped","unregister","verifyRunnerAbsent",
      "verifyNoPendingOperations"].every(k=>typeof adapter[k]==="function")?adapter:undefined;
  }
  async function observe(lease,admission){
    demand(lease.runner&&positive(lease.runner.id),"runner-identity-missing");
    while(now()<lease.deadline){
      const available=await bound(signal=>resources(signal,{phase:"running"}));
      demand(available.availableBytes>=5*GIB,"host-resource-pressure");
      let job;
      try{job=await bound(signal=>readJob(lease.review,signal));}
      catch(error){
        if(!error?.stuck&&(error?.code==="github-read-unavailable"||error?.coordinatorCode==="operation-timeout")){
          await delay(Math.min(pollMs,Math.max(1,lease.deadline-now())));continue;
        }
        throw error;
      }
      demand(sameJob(job,lease.review)&&sameLabels(job.labels,admission.labels),"job-identity-mismatch");
      const assigned=job.runner_id!=null&&job.runner_id!==0;
      if(assigned)demand(job.runner_id===lease.runner.id&&job.runner_name===lease.runner.name,"other-runner-assigned");
      if(job.status==="completed"){
        if(!assigned)return "completed-without-owned-runner";
        return job.conclusion==="success"?"success":"job-not-successful";
      }
      demand(["queued","in_progress","waiting","pending","requested"].includes(job.status),"unexpected-job-state");
      if(job.status==="in_progress")demand(assigned,"runner-identity-missing");
      await delay(Math.min(pollMs,Math.max(1,lease.deadline-now())));
    }
    throw fail("job-timeout");
  }
  async function cleanup(lease,adapter){
    // If prepare did not record exact ownership, never search/stop arbitrary
    // VMs. Block pending work until an operator verifies what was created.
    demand(lease.guest,"guest-ownership-unknown");
    const guest=validatedGuest(lease.os,lease.guest,linux);
    put(lease,"cleanup");
    if(await bound(signal=>adapter.verifyStopped(guest,signal))!==true){
      demand(await bound(signal=>adapter.verifyOwned(guest,signal))===true,"guest-ownership-unknown");
      await bound(signal=>adapter.stopReset(guest,signal));
      demand(await bound(signal=>adapter.verifyStopped(guest,signal))===true,"guest-not-reset");
    }
    // Stop/reset first. The exact random reserved name and labels are stored
    // before JIT registration starts, even if its response was lost.
    if(lease.runner){
      await bound(signal=>adapter.unregister(lease.runner,lease.labels,signal,lease.review,guest));
      demand(await bound(signal=>adapter.verifyRunnerAbsent(lease.runner,lease.labels,signal,lease.review,guest))===true,"runner-still-registered");
    }
    store.clear();
  }
  async function runNext(reviews){
    if(!store.acquire())return {status:"locked"};
    try{
      if(store.read())return {status:"blocked",reason:"existing-lease"};
      let selected;
      // Only explicit approved immutable tuples; no scan/auto-approval of repo
      // branches. Oldest approved run/attempt/job first; skip stale/non-ready.
      for(const input of [...(reviews??[])].sort((a,b)=>a.runId-b.runId||a.attempt-b.attempt||a.jobId-b.jobId)){
        let r,admission;
        try{
          r=safeReview(input);profile(r); // production always false
          admission=validateAdmission(r,await bound(signal=>checkQueued(r,signal)));
        }catch(error){if(error?.stuck)return {status:"blocked",reason:"checker-unresponsive"};continue;}
        const adapter=adapterFor(admission.os);if(!adapter)continue;
        let host;try{host=await bound(signal=>resources(signal,{phase:"admission"}));}catch(error){return {status:"blocked",reason:safeCode(error)};}
        if(!enoughMemory(admission.os,host.availableBytes,host.activeGuest,host.freeDiskBytes))continue;
        selected={review:r,admission,adapter};break;
      }
      if(!selected)return {status:"idle"};
      const {review,admission,adapter}=selected;
      const lease={review,os:admission.os,labels:admission.labels,createdAt:now(),deadline:0};
      put(lease,"preparing");
      let recording=true,outcome="adapter-failure",stuck=false;
      try{
        const returned=await bound(signal=>adapter.prepare({review,admission,signal,
          recordGuest(value){
            demand(recording&&!lease.guest,"invalid-guest-record");
            lease.guest=validatedGuest(lease.os,value,linux);put(lease,"guest-owned");
          }}),prepareMs);
        demand(lease.guest&&sameGuest(lease.guest,validatedGuest(lease.os,returned,linux)),"guest-ownership-unknown");
        demand(await bound(signal=>adapter.verifyOwned(lease.guest,signal))===true,"guest-ownership-unknown");
        // Job may have changed while the guest was booting. Re-admit before
        // reserving/minting JIT. Adapter rechecks immediately at its API call.
        const fresh=validateAdmission(review,await bound(signal=>checkQueued(review,signal)));
        lease.runner={name:"phara-"+(lease.os==="windows"?"sandbox":"linux")+"-"+nonce()};
        lease.deadline=now()+registerMs+limitsFor(fresh);
        put(lease,"registering");
        const runner=await bound(signal=>adapter.register({review,admission:fresh,guest:lease.guest,
          runnerName:lease.runner.name,signal,
          recordRunner(value){
            demand(recording&&!lease.runner.id&&positive(value?.id)&&value.name===lease.runner.name,"runner-identity-mismatch");
            lease.runner.id=value.id;put(lease,"runner-registered");
          }}),registerMs);
        demand(lease.runner.id===runner?.id&&lease.runner.name===runner?.name,"runner-identity-mismatch");
        lease.deadline=now()+limitsFor(fresh);put(lease,"observing");
        outcome=await observe(lease,fresh);
      }catch(error){outcome=safeCode(error);stuck=Boolean(error?.stuck);}
      finally{recording=false;}
      if(stuck){put(lease,"blocked",outcome);return {status:"blocked",reason:outcome};}
      try{await cleanup(lease,adapter);}
      catch(error){put(lease,"blocked",safeCode(error));return {status:"blocked",reason:safeCode(error)};}
      return {status:outcome==="success"?"success":"failed",reason:outcome,jobId:review.jobId};
    }finally{store.release();}
  }
  // Recover an explicitly reviewed lease after the previous host process is
  // proven dead. Never prepare or register again. Only observe an already
  // issued runner, or stop/reset that exact owned guest then unregister.
  async function recoverActiveLease({approved=false}={}){
    if(!approved)return {status:"blocked",reason:"recovery-review-required"};
    if(!store.acquire())return {status:"locked"};
    try{
      const lease=store.read();if(!lease)return {status:"idle"};
      let role,adapter;
      try{
        role=profile(lease.review);adapter=adapterFor(role.os);
        demand(adapter&&lease.os===role.os&&sameLabels(lease.labels,role.labels)&&lease.guest,"invalid-lease");
        validatedGuest(lease.os,lease.guest,linux);
        demand(!lease.runner||/^phara-(?:linux|sandbox)-[a-f0-9]{32}$/.test(lease.runner.name)&&
          (lease.runner.id===undefined||positive(lease.runner.id)),"invalid-lease");
        demand(await bound(signal=>adapter.verifyNoPendingOperations(lease.guest,signal))===true,"pending-adapter-operation");
        let outcome="recovered-without-reattempt";
        if(positive(lease.runner?.id)&&Number.isSafeInteger(lease.deadline)&&lease.deadline>now()&&
          lease.deadline<=lease.createdAt+prepareMs+registerMs+limitsFor(role)+4*operationMs){
          // No admission check here (job may legitimately be assigned); verify
          // exact actual runner identity while observing. No new mint/boot.
          try{outcome=await observe(lease,role);}catch(error){if(error?.stuck)throw error;outcome=safeCode(error);}
        }
        await cleanup(lease,adapter);return {status:outcome==="success"?"success":"recovered",reason:outcome};
      }catch(error){put(lease,"blocked",safeCode(error));return {status:"blocked",reason:safeCode(error)};}
    }finally{store.release();}
  }
  return {runNext,recoverActiveLease};
}
module.exports={FileLeaseStore,createCoordinator,bounded};
