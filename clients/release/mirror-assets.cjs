"use strict";
// Read-only acquisition of the exact immutable, already-published release.
// This helper has no signing, publication, SSH or release mutation authority.
const {execFileSync,spawnSync}=require("node:child_process");
const {createHash}=require("node:crypto");
const {createReadStream,readFileSync,lstatSync,openSync,closeSync,mkdirSync}=require("node:fs");
const path=require("node:path");
const {provenance,sameRelease,tagMatches,catalogMatches}=require("./change-gate.cjs");
const REPO="FRIENDLY-FIRE-Games/Phara",REPO_ID=1480755663,WORKFLOW=".github/workflows/native-release-workflow.yml";
const SHA=/^(?:[a-f0-9]{40}|[a-f0-9]{64})$/,HASH=/^[a-f0-9]{64}$/,MAX=512*1024*1024;
class MirrorRefused extends Error {}
function requireThat(value,reason){if(!value)throw new MirrorRefused(reason);}
function validate(inputs){
  requireThat(inputs.repo===REPO&&inputs.repoId===String(REPO_ID)&&SHA.test(inputs.sha)&&HASH.test(inputs.cert)&&["0","1"].includes(inputs.mode),"Invalid exact published source inputs");
  const {build,run,runNumber,attempt}=inputs,buildAttempt=build%100;
  requireThat([build,run,runNumber,attempt].every(Number.isSafeInteger)&&build>0&&build<=2100000000&&run>0&&runNumber>0&&attempt>0&&attempt<100&&buildAttempt>0&&buildAttempt<=attempt&&Math.floor(build/100)===runNumber&&inputs.version===`1.0.${build}`,"Invalid exact published build/run inputs");
  return buildAttempt;
}
function timestamp(value){
  requireThat(typeof value==="string"&&/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/.test(value),"Invalid protected job timestamp");
  const parsed=Date.parse(value);
  requireThat(Number.isFinite(parsed)&&new Date(parsed).toISOString()===value.replace("Z",".000Z"),"Invalid protected job timestamp");
  return parsed;
}
function executionEvidence(job){
  // GitHub may synthesize a NEW job and check-run ID when rerunning only a
  // downstream job. Created-at and run_attempt then describe the new record,
  // not the old execution. Canonicalize only complete execution evidence.
  const started=timestamp(job.started_at),completed=timestamp(job.completed_at);
  requireThat(Number.isSafeInteger(job.runner_id)&&job.runner_id>0&&started<=completed&&Array.isArray(job.steps)&&job.steps.length>0&&job.steps.length<=100,"Incomplete protected execution evidence");
  const seen=new Set(),steps=job.steps.map(step=>{
    requireThat(Number.isSafeInteger(step.number)&&step.number>0&&!seen.has(step.number)&&typeof step.name==="string"&&step.name.length>0&&step.status==="completed"&&typeof step.conclusion==="string"&&step.conclusion.length>0,"Invalid protected execution step");
    seen.add(step.number);
    let from=null,to=null;
    if(step.started_at!==null||step.completed_at!==null){
      from=timestamp(step.started_at);to=timestamp(step.completed_at);
      requireThat(started<=from&&from<=to&&to<=completed,"Protected step outside job execution");
    }
    requireThat(step.conclusion!=="success"||from!==null,"Successful protected step without execution times");
    return [step.number,step.name,step.status,step.conclusion,from,to];
  }).sort((a,b)=>a[0]-b[0]);
  return {runner:job.runner_id,started,completed,status:job.status,conclusion:job.conclusion,steps};
}
function publishedAttempt(inputs,io,buildAttempt,policy=null){
  // The producer build is immutable, but the protected publish job may succeed
  // on a later failed-jobs rerun. Examine only this exact workflow run and the
  // bounded interval from its authenticated producer attempt to this attempt.
  const attempts=new Map(),executed=[];let event,successful=0,previousEnd=0;
  const protectedSteps=policy?.steps||["Authenticate exact original producer attempt and signed release bytes","Sign release manifest and publish GitHub Release"];
  for(let attempt=buildAttempt;attempt<=inputs.attempt;attempt++){
    const run=io.run(attempt),jobs=io.jobs(attempt);
    requireThat(run?.id===inputs.run&&run.run_number===inputs.runNumber&&run.run_attempt===attempt&&run.head_sha===inputs.sha&&run.head_branch==="main"&&run.path===(policy?.workflow||WORKFLOW)&&run.head_repository?.id===REPO_ID&&run.head_repository?.full_name===REPO&&run.repository?.id===REPO_ID&&run.repository?.full_name===REPO&&(policy?run.event==="workflow_dispatch":["workflow_run","workflow_dispatch"].includes(run.event))&&(event===undefined||run.event===event),"Publication run identity differs");
    event=run.event;
    const runStart=timestamp(run.run_started_at),runUpdated=timestamp(run.updated_at);
    requireThat(runStart>=previousEnd&&runUpdated>=runStart&&(run.status==="completed"||(attempt===inputs.attempt&&run.status==="in_progress")),"Invalid protected publication attempt interval");
    const runEnd=run.status==="completed"?runUpdated:Date.now();
    previousEnd=runEnd;
    requireThat(Array.isArray(jobs?.jobs)&&jobs.total_count===jobs.jobs.length,"Incomplete publication job list");
    const matching=jobs.jobs.filter(job=>job.name==="publish");
    requireThat(matching.length<=1,"Ambiguous protected publish job");
    if(!matching.length)continue;
    const job=matching[0],actual=job.run_attempt;
    requireThat(Number.isSafeInteger(job.id)&&job.id>0&&job.run_id===inputs.run&&job.head_sha===inputs.sha&&Number.isSafeInteger(actual)&&actual>=buildAttempt&&actual<=attempt&&job.status==="completed","Protected publish job identity differs");
    const evidence=executionEvidence(job),created=timestamp(job.created_at);
    const record={id:job.id,created,evidence};
    if(actual!==attempt){
      // An original record reported again with its old attempt must retain
      // its exact ID, creation time and complete verified execution evidence.
      requireThat(attempts.has(actual)&&JSON.stringify(attempts.get(actual))===JSON.stringify(record),"Reused protected publish job differs");
      continue;
    }
    requireThat(![...attempts.values()].some(old=>old.id===job.id),"Protected publish job ID reused across attempts");
    requireThat(runStart<=created&&created<=runEnd,"Protected publication record outside attempt");
    if(evidence.completed<runStart){
      // A new record with an execution wholly before this attempt is only
      // a copy if an earlier actual execution was already independently
      // verified in its own time window, with the same runner, conclusion,
      // job timestamps and ALL numbered step names/outcomes/timestamps.
      const copies=executed.filter(old=>JSON.stringify(old)===JSON.stringify(evidence));
      requireThat(copies.length===1,"Unverified copied protected publish execution");
      attempts.set(actual,record);
      continue;
    }
    requireThat(created<=evidence.started&&runStart<=evidence.started&&evidence.completed<=runEnd,"Protected execution outside its own attempt");
    attempts.set(actual,record);
    executed.push(evidence);
    const steps=protectedSteps.map(name=>(job.steps??[]).filter(s=>s.name===name));
    const passed=matches=>matches.length===1&&matches[0].status==="completed"&&matches[0].conclusion==="success";
    if(job.conclusion==="success"){
      requireThat(steps.every(passed),"Protected publication authentication or release step not verified");
      successful++;
    }else{
      requireThat(!passed(steps[1]),"Ambiguous completed release step in unsuccessful job");
    }
  }
  requireThat(successful===1,"Exactly one protected successful publication required");
}
async function verifyFile(file,asset){
  const info=lstatSync(file);
  requireThat(info.isFile()&&info.nlink===1&&info.size===asset.size&&info.size>0&&info.size<=MAX,"Published asset size/type mismatch");
  const sha=createHash("sha256");let size=0;
  for await(const chunk of createReadStream(file)){size+=chunk.length;requireThat(size<=asset.size,"Published asset grew beyond metadata");sha.update(chunk);}
  requireThat(size===asset.size&&`sha256:${sha.digest("hex")}`===asset.digest,"Published asset digest mismatch");
}
async function acquire(inputs,io,directory){
  const buildAttempt=validate(inputs);
  requireThat(io.publicRepo()&&io.head()===inputs.sha,"Wrong exact local published source or repository");
  publishedAttempt(inputs,io,buildAttempt);
  const latest=io.latest(),source=provenance(latest,io.releases(),inputs);
  requireThat(source&&source.sha===inputs.sha&&source.build===inputs.build&&source.tag===`v${inputs.version}`&&tagMatches(io.tag(source.tag),source),"Exact latest immutable release provenance unavailable");
  // A fresh job owns this empty directory. All names/IDs/digests come from the
  // verified immutable GitHub release, not arbitrary local files or URLs.
  mkdirSync(directory,{recursive:false});
  for(const name of ["latest.json","SHA256SUMS","Phara-Setup.exe","Phara.apk"]){
    const asset=source.assets.find(a=>a.name===name),file=path.join(directory,name);
    await io.download(asset.id,file);
    await verifyFile(file,asset);
    if(name==="SHA256SUMS")requireThat(catalogMatches(source,readFileSync(path.join(directory,"latest.json")),readFileSync(file),inputs.key),"Published signed catalog or checksum manifest mismatch");
  }
  requireThat(sameRelease(io.latest(),latest)&&tagMatches(io.tag(source.tag),source)&&io.publicRepo(),"Published release identity changed or superseded during acquisition");
  return source;
}
module.exports={acquire,publishedAttempt};
if(require.main===module){
  const e=process.env,number=value=>/^[1-9][0-9]*$/.test(value??"")?Number(value):NaN;
  const inputs={repo:e.GITHUB_REPOSITORY,repoId:e.GITHUB_REPOSITORY_ID,sha:e.RELEASE_SHA,build:number(e.PHARA_BUILD_NUMBER),version:e.PHARA_VERSION,run:number(e.GITHUB_RUN_ID),runNumber:number(e.GITHUB_RUN_NUMBER),attempt:number(e.GITHUB_RUN_ATTEMPT),key:e.PHARA_RELEASE_PUBLIC_KEY,mode:e.PHARA_BUNDLED_UI_RELEASE,cert:e.PHARA_ANDROID_CERT_SHA256};
  const base=`repos/${REPO}`;
  const run=(cmd,args,maxBuffer=8*1024*1024)=>execFileSync(cmd,args,{maxBuffer,timeout:60000,stdio:["ignore","pipe","ignore"]});
  const api=(endpoint,...args)=>JSON.parse(run("gh",["api",`${base}/${endpoint}`,...args]));
  const io={publicRepo:()=>{const r=JSON.parse(run("gh",["api",base]));return r.full_name===REPO&&r.id===REPO_ID&&r.private===false&&r.visibility==="public";},head:()=>run("git",["rev-parse","HEAD"]).toString().trim(),run:a=>api(`actions/runs/${inputs.run}/attempts/${a}`),jobs:a=>api(`actions/runs/${inputs.run}/attempts/${a}/jobs?per_page=100`),latest:()=>api("releases/latest"),releases:()=>api("releases?per_page=100","--paginate","--slurp").flat(),tag:t=>api(`git/ref/tags/${t}`),download:(id,file)=>{
    const fd=openSync(file,"wx",0o600);
    try{const p=spawnSync("gh",["api",`${base}/releases/assets/${id}`,"-H","Accept: application/octet-stream"],{timeout:300000,stdio:["ignore",fd,"ignore"]});requireThat(p.status===0&&!p.error,"Published asset download refused");}finally{closeSync(fd);}
  }};
  // Explicit fresh local directory; never overwrite another run's files.
  if(process.argv.length!==3||process.argv[2]!=="release"){console.error("Invalid published mirror directory");process.exitCode=1;}
  else acquire(inputs,io,"release").then(source=>console.log(`Verified immutable published ${source.tag} assets and signed catalog (no signing or release mutation).`)).catch(error=>{console.error("Published mirror acquisition refused:",error instanceof MirrorRefused?error.message:"exact release/run identity or asset unavailable");process.exitCode=1;});
}
