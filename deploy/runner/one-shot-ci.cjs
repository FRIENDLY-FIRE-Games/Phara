"use strict";
// Source only until explicitly installed as a reviewed host bundle.
// Importing never runs a job, contacts GitHub, or requests elevation.
const fs=require("node:fs"),path=require("node:path"),os=require("node:os"),crypto=require("node:crypto");
const {profile}=require("./dispatch-policy.cjs");
const {FileLeaseStore,createCoordinator}=require("./coordinator.cjs");
const {createHostRunnerApi}=require("./runner-api.cjs");
const GUID=/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i;
const NONZERO_GUID=value=>typeof value==="string"&&GUID.test(value)&&value!=="00000000-0000-0000-0000-000000000000";
const SHA256=/^[a-f0-9]{64}$/;
const REQUIRED=["one-shot-ci.cjs","dispatch-policy.cjs","dispatch-check.cjs","coordinator.cjs","runner-api.cjs",
  "linux-adapter.cjs","windows-adapter.cjs"];
const REVIEW_KEYS=new Set(["runId","attempt","jobId","actorId","triggeringActorId","workflow","jobName","event","pr",
  "headSha","baseSha","eventSha","sourceSha","workflowBlobSha","upstreamDeployRunId"]);
const fail=message=>{throw Error(message);};
const equalPath=(a,b)=>process.platform==="win32"?a.toLowerCase()===b.toLowerCase():a===b;
const digest=bytes=>crypto.createHash("sha256").update(bytes).digest("hex");
function verifiedDir(directory){
  const absolute=path.resolve(directory),st=fs.lstatSync(absolute);
  if(!st.isDirectory()||st.isSymbolicLink()||!equalPath(fs.realpathSync(absolute),absolute))fail("Unverified host directory");
  return absolute;
}
function readBounded(file,maximum){
  const st=fs.lstatSync(file);
  if(!st.isFile()||st.isSymbolicLink()||st.size>maximum||!equalPath(fs.realpathSync(file),path.resolve(file)))fail("Unverified host file");
  return fs.readFileSync(file);
}
function allowedRelative(relative){
  return typeof relative==="string"&&relative.length<=160&&
    relative.split("/").every(part=>/^[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(part)&&part!==".."&&part!==".")&&
    !relative.includes(":");
}
function verifyBundle(directory,expectedManifestHash){
  const root=verifiedDir(directory);
  if(!SHA256.test(expectedManifestHash??""))fail("Exact reviewed bundle hash required");
  const raw=readBounded(path.join(root,"manifest.json"),64*1024);
  if(digest(raw)!==expectedManifestHash)fail("Reviewed bundle manifest hash changed");
  let manifest;try{manifest=JSON.parse(raw.toString("utf8"));}catch{fail("Invalid bundle manifest");}
  if(manifest?.schema!==1||!manifest.files||typeof manifest.files!=="object"||Array.isArray(manifest.files)||
    Object.keys(manifest).sort().join(",")!=="files,linux,schema")fail("Invalid bundle manifest");
  const linux=manifest.linux;
  if(!NONZERO_GUID(linux?.vmId)||!NONZERO_GUID(linux?.checkpointId)||linux.vmId.toLowerCase()===linux.checkpointId.toLowerCase()||
    Object.keys(linux).sort().join(",")!=="checkpointId,vmId")fail("Exact reviewed Linux checkpoint required");
  const files=Object.keys(manifest.files);
  if(files.length<REQUIRED.length||files.length>150||new Set(files.map(x=>x.toLowerCase())).size!==files.length||
    !REQUIRED.every(x=>files.includes(x)))fail("Incomplete reviewed code bundle");
  for(const name of files){
    if(!allowedRelative(name)||!SHA256.test(manifest.files[name]??""))fail("Invalid bundle file identity");
  }
  const actual=[];
  function walk(dir,prefix=""){
    for(const entry of fs.readdirSync(dir,{withFileTypes:true})){
      const rel=prefix+entry.name,child=path.join(dir,entry.name);
      if(!allowedRelative(rel)||entry.isSymbolicLink())fail("Unexpected bundle path");
      if(entry.isDirectory()){
        if(!files.some(name=>name.startsWith(rel+"/")))fail("Unreviewed bundle directory");
        verifiedDir(child);walk(child,rel+"/");
      }
      else if(entry.isFile()){
        if(rel==="manifest.json")continue;
        if(!Object.hasOwn(manifest.files,rel)||digest(readBounded(child,2*1024*1024))!==manifest.files[rel])fail("Unreviewed bundle file");
        actual.push(rel);if(actual.length>150)fail("Bundle too large");
      }else fail("Unexpected bundle path");
    }
  }
  walk(root);
  if(actual.length!==files.length)fail("Reviewed bundle file missing");
  return {root,linux:{vmId:linux.vmId,checkpointId:linux.checkpointId}};
}
function loadApprovedReview(directory,filename){
  const dir=verifiedDir(directory);
  if(typeof filename!=="string"||!/^([1-9][0-9]*)-([1-9][0-9]*)-([1-9][0-9]*)\.json$/.test(filename))fail("Exact reviewed job filename required");
  let review;try{review=JSON.parse(readBounded(path.join(dir,filename),32*1024).toString("utf8"));}catch{fail("Invalid approved review file");}
  if(!review||Array.isArray(review)||typeof review!=="object"||Object.keys(review).some(k=>!REVIEW_KEYS.has(k)))fail("Invalid approved review fields");
  profile(review); // refuses production
  if(filename!==review.runId+"-"+review.attempt+"-"+review.jobId+".json")fail("Review filename does not match job");
  if(review.event==="pull_request"&&(!Number.isSafeInteger(review.pr)||review.pr<=0||
    typeof review.baseSha!=="string"||!/^(?:[a-f0-9]{40}|[a-f0-9]{64})$/.test(review.baseSha)))fail("Missing exact PR review");
  if(review.event==="workflow_run"&&(!Number.isSafeInteger(review.upstreamDeployRunId)||review.upstreamDeployRunId<=0))fail("Missing reviewed upstream run");
  return review;
}
function wrapPlatform(platform,api){
  if(!platform)return undefined;
  const methods=["inspectActive","prepare","verifyOwned","deliverJit","stopReset","verifyStopped","verifyNoPendingOperations"];
  if(!methods.every(k=>typeof platform[k]==="function"))fail("Platform lifecycle adapter incomplete");
  return {ready:platform.ready===true,
    prepare:args=>platform.prepare(args),
    verifyOwned:(guest,signal)=>platform.verifyOwned(guest,signal),
    register:({review,guest,runnerName,signal,recordRunner})=>api.issueJit({review,runnerName,signal,recordRunner,
      verifyOwned:s=>platform.verifyOwned(guest,s),
      deliver:(secret,expectedGuest,s)=>platform.deliverJit({guest,secret,expectedGuest,review,signal:s})}),
    stopReset:(guest,signal)=>platform.stopReset(guest,signal),
    verifyStopped:(guest,signal)=>platform.verifyStopped(guest,signal),
    unregister:(runner,labels,signal,review,guest)=>api.unregister({review,runner,labels,signal,
      verifyStopped:s=>platform.verifyStopped(guest,s)}),
    verifyRunnerAbsent:(runner,labels,signal,review)=>api.verifyRunnerAbsent(review,runner,labels,signal),
    verifyNoPendingOperations:(guest,signal)=>platform.verifyNoPendingOperations(guest,signal)};
}
function resourceProvider({platforms,stateDirectory,readHost=()=>{
  const free=fs.statfsSync(stateDirectory,{bigint:true});
  return {availableBytes:os.freemem(),freeDiskBytes:Number(free.bsize*free.bavail)};
}}){
  return async(signal,{phase="admission"}={})=>{
    if(signal?.aborted)fail("Resource check aborted");
    const host=readHost();
    if(phase==="running")return {...host,activeGuest:true};
    // Both platform inspections are necessary, even for an unavailable build
    // adapter. An unknown platform is not evidence that no guest is active.
    let activeGuest=false;
    for(const kind of ["linux","windows"]){
      const platform=platforms[kind];
      if(typeof platform?.inspectActive!=="function")fail("Guest inventory unavailable");
      const active=await platform.inspectActive(signal);
      if(typeof active!=="boolean")fail("Guest inventory unavailable");
      activeGuest=activeGuest||active;
    }
    return {...host,activeGuest};
  };
}
async function runApprovedOneShot({review,api,platforms,store,linux,resources,operationMs=120000}){
  const role=profile(review);
  const adapters={linux:wrapPlatform(platforms.linux,api),windows:wrapPlatform(platforms.windows,api)};
  if(adapters[role.os]?.ready!==true)fail("Reviewed platform adapter not ready");
  // Only coordinator may take the exclusive lease, admit and boot; no
  // separate live registration path or arbitrary adapter invocation.
  const runner=createCoordinator({store,linux,adapters,resources,operationMs,
    checkQueued:(r,signal)=>api.checkQueued(r,signal),readJob:(r,signal)=>api.readJob(r,signal)});
  return runner.runNext([review]);
}
async function main(){
  if(process.platform!=="win32"||process.argv.length!==5||process.argv[2]!=="--execute-reviewed-ci")fail("Explicit reviewed CI execution required");
  const local=process.env.LOCALAPPDATA;
  if(!local||!path.isAbsolute(local))fail("Host local application directory unavailable");
  const base=path.join(local,"PharaRunner"),trusted=path.join(base,"trusted");
  if(!equalPath(path.resolve(__dirname),path.resolve(trusted)))fail("Run only the reviewed host bundle, never a project checkout");
  const bundle=verifyBundle(trusted,process.argv[4]);
  const review=loadApprovedReview(path.join(base,"approved"),process.argv[3]);
  // Fixed verified modules only. Review JSON cannot select paths or commands.
  const linuxModule=require(path.join(bundle.root,"linux-adapter.cjs")),windowsModule=require(path.join(bundle.root,"windows-adapter.cjs"));
  if(typeof linuxModule.createLinuxAdapter!=="function"||typeof windowsModule.createWindowsAdapter!=="function")fail("Reviewed adapter factories unavailable");
  const hostConfig=Object.freeze({hostRoot:base,linux:Object.freeze(bundle.linux)});
  // Constructors must be inert: no subprocess, network or registration until
  // a reviewed coordinator operation is invoked with an owning lease.
  const platforms={linux:linuxModule.createLinuxAdapter(hostConfig),windows:windowsModule.createWindowsAdapter(hostConfig)};
  const stateDirectory=path.join(base,"state"),store=new FileLeaseStore(stateDirectory);
  const resources=resourceProvider({platforms,stateDirectory});
  const result=await runApprovedOneShot({review,api:createHostRunnerApi(),platforms,store,linux:bundle.linux,resources});
  process.stdout.write(JSON.stringify(result)+"\n");
  if(result.status!=="success")process.exitCode=1;
}
module.exports={verifyBundle,loadApprovedReview,wrapPlatform,resourceProvider,runApprovedOneShot};
if(require.main===module)main().catch(()=>{process.stderr.write("Approved one-shot CI refused or failed; inspect non-secret lease and reviewed adapter readiness.\n");process.exitCode=1;});
