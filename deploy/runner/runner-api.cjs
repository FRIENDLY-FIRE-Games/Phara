"use strict";
// Common trusted host broker interface. No top-level network or runner calls.
// A live instance is only for a separately approved exact one-shot CI job.
const {spawn}=require("node:child_process");
const {REPO,profile,validateQueuedReview}=require("./dispatch-policy.cjs");
const {collectSnapshotAsync}=require("./dispatch-check.cjs");
const API="repos/"+REPO;
const positive=n=>Number.isSafeInteger(n)&&n>0;
const demand=(v,message)=>{if(!v)throw Error(message);};
const ownName=name=>typeof name==="string"&&/^phara-(linux|sandbox)-[a-f0-9]{32}$/.test(name);
const sameLabels=(a,b)=>Array.isArray(a)&&a.length===b.length&&a.every(x=>typeof x==="string")&&
  new Set(a.map(x=>x.toLowerCase())).size===b.length&&b.every(x=>a.some(y=>y.toLowerCase()===x));
const queued=(job,review,labels)=>job?.id===review.jobId&&job.run_id===review.runId&&job.run_attempt===review.attempt&&
  job.name===review.jobName&&job.status==="queued"&&!job.runner_id&&job.conclusion==null&&sameLabels(job.labels,labels);
function verifyReserved(runner,labels){
  demand(ownName(runner?.name)&&(runner.id===undefined||positive(runner.id)),"Exact reserved runner required");
  const os=runner.name.startsWith("phara-sandbox-")?"windows":"linux";
  const core=["self-hosted","phara-"+os,"phara-ci"];
  demand(Array.isArray(labels)&&labels.length===4&&core.every(l=>labels.includes(l))&&
    labels.filter(l=>typeof l==="string"&&/^phara-[1-9][0-9]*-[1-9][0-9]*-[a-z0-9-]+$/.test(l)).length===1,
    "Exact CI runner labels required");
}
function matchingRegistryLabels(runner,expected){
  const actual=runner.labels?.map(l=>String(l.name).toLowerCase());
  if(!Array.isArray(actual)||new Set(actual).size!==actual.length)return false;
  const os=expected.includes("phara-linux")?"linux":"windows";
  return expected.every(l=>actual.includes(l))&&actual.every(l=>expected.includes(l)||l===os||l==="x64");
}
const readUnavailable=()=>Object.assign(Error("Read-only GitHub request unavailable"),{code:"github-read-unavailable"});
function wait(ms,signal){
  return new Promise((resolve,reject)=>{
    if(signal?.aborted){reject(readUnavailable());return;}
    const cancel=()=>{clearTimeout(timer);reject(readUnavailable());};
    const timer=setTimeout(()=>{signal?.removeEventListener("abort",cancel);resolve();},ms);
    signal?.addEventListener("abort",cancel,{once:true});
  });
}
function createRunnerApi(request,{backoff=wait}={}){
  demand(typeof request==="function","Trusted transport required");
  async function get(endpoint,signal){
    // Transient read failures must not kill a healthy assigned job. Retry
    // GET only, bounded per observation; never retry POST/DELETE.
    for(let attempt=0;attempt<3;attempt++){
      if(signal?.aborted)throw readUnavailable();
      try{return await request("GET",endpoint,undefined,signal);}
      catch{if(attempt===2||signal?.aborted)throw readUnavailable();await backoff(1000*2**attempt,signal);}
    }
    throw readUnavailable();
  }
  async function checkQueued(review,signal){
    profile(review); // production always false
    const snapshot=await collectSnapshotAsync(review,path=>get(path,signal));
    return validateQueuedReview(review,snapshot);
  }
  async function readJob(review,signal){
    profile(review);return get(API+"/actions/jobs/"+review.jobId,signal);
  }
  async function issueJit({review,runnerName,verifyOwned,recordRunner,deliver,signal}){
    const role=profile(review);
    const reserved={name:runnerName};verifyReserved(reserved,role.labels);
    demand(runnerName.startsWith(role.os==="windows"?"phara-sandbox-":"phara-linux-")&&
      typeof verifyOwned==="function"&&typeof recordRunner==="function"&&typeof deliver==="function",
      "Exact owned guest callbacks required");
    demand(!signal?.aborted&&await verifyOwned(signal)===true,"Guest identity changed");
    const admission=await checkQueued(review,signal);
    // Last read before POST; do not mint if another runner already claimed it.
    const job=await readJob(review,signal);
    demand(!signal?.aborted&&queued(job,review,admission.labels),"Exact queued job no longer available");
    let result,secret;
    try{
      result=await request("POST",API+"/actions/runners/generate-jitconfig",
        {name:runnerName,runner_group_id:1,labels:admission.labels,work_folder:"_work"},signal);
      demand(result?.runner?.name===runnerName&&positive(result.runner.id),"Unexpected registered runner identity");
      const owned={id:result.runner.id,name:runnerName};
      // Persist nonsecret identity immediately, before validating/delivering JIT.
      recordRunner(owned);
      demand(typeof result.encoded_jit_config==="string"&&
        /^[A-Za-z0-9_+/=-]{128,65536}$/.test(result.encoded_jit_config),"Invalid JIT configuration");
      secret=Buffer.from(result.encoded_jit_config,"ascii");result.encoded_jit_config=undefined;
      demand(!signal?.aborted&&await verifyOwned(signal)===true,"Guest disappeared after registration");
      demand(await deliver(secret,admission.expectedGuest,signal)===true,"JIT handoff not acknowledged");
      return owned;
    }finally{
      if(secret)secret.fill(0);
      if(result&&typeof result==="object")result.encoded_jit_config=undefined;
    }
  }
  async function locate(runner,labels,signal){
    verifyReserved(runner,labels);
    const matches=[];
    for(let page=1;page<=10;page++){
      const data=await get(API+"/actions/runners?per_page=100&page="+page,signal);
      demand(Array.isArray(data?.runners)&&data.runners.length<=100,"Unexpected runner registry response");
      for(const row of data.runners){
        if(row.name===runner.name||runner.id!==undefined&&row.id===runner.id){
          demand(row.name===runner.name&&positive(row.id)&&(runner.id===undefined||runner.id===row.id)&&
            matchingRegistryLabels(row,labels),"Runner registry identity mismatch");
          matches.push(row);
        }
      }
      if(data.runners.length<100){
        demand(matches.length<=1,"Duplicate runner identity");
        return matches[0];
      }
    }
    throw Error("Runner registry pagination limit");
  }
  // Called only after independently proving the exact disposable guest is
  // stopped/reset. Never delete an online or busy runner, even if name matches.
  async function unregister({review,runner,labels,verifyStopped,signal}){
    demand(sameLabels(labels,profile(review).labels),"Reviewed runner labels changed");
    demand(typeof verifyStopped==="function"&&await verifyStopped(signal)===true,"Guest stop not verified");
    const row=await locate(runner,labels,signal);
    if(!row)return;
    demand(row.status==="offline"&&row.busy===false&&!signal?.aborted,"Runner still online or busy");
    demand(await verifyStopped(signal)===true&&!signal?.aborted,"Guest stop no longer verified");
    await request("DELETE",API+"/actions/runners/"+row.id,undefined,signal);
  }
  async function verifyRunnerAbsent(review,runner,labels,signal){
    demand(sameLabels(labels,profile(review).labels),"Reviewed runner labels changed");
    return !(await locate(runner,labels,signal));
  }
  return {checkQueued,readJob,issueJit,unregister,verifyRunnerAbsent};
}

// Fixed installed host gh.exe, no shell, host-auth session only. Child exits
// before promise settles, so coordinator cannot race an unfinished API call.
function createHostRunnerApi(){
  demand(process.platform==="win32","Host must be Windows");
  const exe="C:\\Program Files\\GitHub CLI\\gh.exe",cwd="C:\\Program Files\\GitHub CLI";
  const request=(method,endpoint,body,signal)=>new Promise((resolve,reject)=>{
    if(signal?.aborted){reject(Error("Host request aborted"));return;}
    const env={...process.env};
    for(const key of ["GH_DEBUG","GH_TOKEN","GITHUB_TOKEN","GH_ENTERPRISE_TOKEN","GITHUB_ENTERPRISE_TOKEN"])delete env[key];
    const args=["api","--method",method,endpoint,...(body===undefined?[]:["--input","-"])];
    const child=spawn(exe,args,{cwd,env,windowsHide:true,stdio:[body===undefined?"ignore":"pipe","pipe","pipe"]});
    let chunks=[],size=0,failed=false,closed=false;
    const abort=()=>{failed=true;if(!closed)child.kill();};
    const timer=setTimeout(abort,30000);
    signal?.addEventListener("abort",abort,{once:true});
    child.stdout.on("data",chunk=>{
      size+=chunk.length;
      if(size>8*1024*1024){abort();return;}chunks.push(chunk);
    });
    child.stderr.on("data",()=>{});
    child.on("error",()=>{failed=true;});
    if(body!==undefined){
      child.stdin.on("error",abort);child.stdin.end(JSON.stringify(body));
    }
    child.on("close",code=>{
      closed=true;clearTimeout(timer);signal?.removeEventListener("abort",abort);
      let bytes;
      try{
        demand(!failed&&code===0&&!signal?.aborted,"GitHub request refused");
        bytes=Buffer.concat(chunks,size);
        if(method==="DELETE"&&bytes.length===0)resolve(null);
        else resolve(JSON.parse(bytes.toString("utf8")));
      }catch{reject(Error("GitHub request refused"));}
      finally{if(bytes)bytes.fill(0);for(const chunk of chunks)chunk.fill(0);chunks=[];}
    });
  });
  return createRunnerApi(request);
}
module.exports={createRunnerApi,createHostRunnerApi};
