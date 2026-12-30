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
function publishedAttempt(inputs,run,jobs,buildAttempt){
  requireThat(run?.id===inputs.run&&run.run_number===inputs.runNumber&&run.run_attempt===buildAttempt&&run.head_sha===inputs.sha&&run.head_branch==="main"&&run.path===WORKFLOW&&run.head_repository?.id===REPO_ID&&run.head_repository?.full_name===REPO&&run.repository?.id===REPO_ID&&run.repository?.full_name===REPO&&["workflow_run","workflow_dispatch"].includes(run.event),"Original publication run identity differs");
  // Original run may have failed solely in the mirror. Its specific protected
  // publish job must have completed successfully; never rebuild or resign it.
  requireThat(Array.isArray(jobs?.jobs)&&jobs.total_count===jobs.jobs.length,"Incomplete original job list");
  const matching=jobs.jobs.filter(job=>job.name==="publish");
  requireThat(matching.length===1&&matching[0].run_id===inputs.run&&matching[0].head_sha===inputs.sha&&matching[0].status==="completed"&&matching[0].conclusion==="success","Original protected publish job not verified");
  const steps=(matching[0].steps??[]).filter(s=>s.name==="Sign release manifest and publish GitHub Release");
  requireThat(steps.length===1&&steps[0].conclusion==="success","Original protected release step not verified");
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
  publishedAttempt(inputs,io.run(buildAttempt),io.jobs(buildAttempt),buildAttempt);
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
