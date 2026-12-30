"use strict";
const {execFileSync}=require("node:child_process");
const {createHash,createPublicKey,verify}=require("node:crypto");
const {signedPayload}=require("./manifest.cjs");
const {verifiedBlocks}=require("../desktop/delta-blockmap.cjs");
const MAX_METADATA=16384;
const SHA=/^(?:[a-f0-9]{40}|[a-f0-9]{64})$/;
const HASH=/^[a-f0-9]{64}$/;
const TAG=/^v1\.0\.([1-9][0-9]{0,9})$/;
const REPO_ID=1480755663;
const ASSETS=["Phara-Setup.exe","Phara.apk","latest.json","SHA256SUMS"].sort();
const NOTES=/^Windows and Android packages for the successfully deployed web commit ((?:[a-f0-9]{40}|[a-f0-9]{64}))\.\nNative release inputs: mode=([01]); rsa-sha256=([a-f0-9]{64}); android-cert-sha256=([a-f0-9]{64})\.\s*$/;
const hash=bytes=>createHash("sha256").update(bytes).digest("hex");
function modeOf(value){if(value===undefined||value==="")return "0";if(value==="0"||value==="1")return value;throw Error("Unknown native build mode");}
function releaseKey(spki){
  const key=createPublicKey({key:Buffer.from(spki||"","base64"),format:"der",type:"spki"});
  if(key.asymmetricKeyType!=="rsa"||key.asymmetricKeyDetails.modulusLength<2048)throw Error("Invalid release public key");
  return {key,fingerprint:hash(key.export({format:"der",type:"spki"}))};
}
function notes(sha,mode,key,cert){
  if(!SHA.test(sha)||!HASH.test(cert))throw Error("Invalid release provenance");
  return `Windows and Android packages for the successfully deployed web commit ${sha}.\nNative release inputs: mode=${modeOf(mode)}; rsa-sha256=${releaseKey(key).fingerprint}; android-cert-sha256=${cert}.`;
}
function buildOf(release){
  const match=TAG.exec(release?.tag_name??"");
  return match&&release.draft===false&&release.prerelease===false&&Number(match[1])<=2100000000?Number(match[1]):null;
}
function sameRelease(a,b){
  if(!a||!b)return false;
  const snapshot=r=>JSON.stringify([r.id,r.tag_name,r.name,r.body,r.draft,r.prerelease,r.immutable,r.author?.login,r.published_at,r.updated_at,
    (r.assets??[]).map(a=>[a.id,a.name,a.size,a.state,a.digest]).sort((a,b)=>a[0]-b[0])]);
  return snapshot(a)===snapshot(b);
}
function provenance(latest, releases, inputs){
  const build=buildOf(latest), metadata=NOTES.exec(latest?.body??"");
  if(!build||!metadata||latest.immutable!==true||!Number.isSafeInteger(latest.id)||latest.id<1||latest.name!==`Phara ${latest.tag_name.slice(1)}`||latest.author?.login!=="github-actions[bot]"||!latest.published_at)return null;
  if(metadata[2]!==modeOf(inputs.mode)||metadata[3]!==releaseKey(inputs.key).fingerprint||metadata[4]!==inputs.cert)return null;
  if(!Array.isArray(releases)||releases.some(r=>buildOf(r)>build))return null;
  const head=releases.filter(r=>r.id===latest.id);
  if(head.length!==1||!sameRelease(head[0],latest))return null;
  const assets=latest.assets??[];
  if(assets.length!==ASSETS.length||new Set(assets.map(a=>a.id)).size!==ASSETS.length||assets.map(a=>a.name).sort().some((name,i)=>name!==ASSETS[i])||assets.some(a=>!Number.isSafeInteger(a.id)||a.id<1||!Number.isSafeInteger(a.size)||a.size<1||a.size>536870912||a.state!=="uploaded"||!/^sha256:[a-f0-9]{64}$/.test(a.digest??"")))return null;
  if(assets.some(a=>["latest.json","SHA256SUMS"].includes(a.name)&&a.size>MAX_METADATA))return null;
  return {sha:metadata[1],build,tag:latest.tag_name,assets};
}
function tagMatches(ref,source){return ref?.ref===`refs/tags/${source.tag}`&&ref.object?.type==="commit"&&ref.object.sha===source.sha;}
function catalogMatches(source, catalogBytes, sumsBytes, spki){
  if(catalogBytes.length>MAX_METADATA||sumsBytes.length>MAX_METADATA)return false;
  const asset=name=>source.assets.find(a=>a.name===name);
  for(const [name,bytes] of [["latest.json",catalogBytes],["SHA256SUMS",sumsBytes]])if(asset(name).size!==bytes.length||asset(name).digest!==`sha256:${hash(bytes)}`)return false;
  const catalog=JSON.parse(catalogBytes.toString("utf8"));
  if(Object.keys(catalog).sort().join(",")!=="android,windows")return false;
  const {key}=releaseKey(spki),sums=[];
  for(const [platform,name] of [["windows","Phara-Setup.exe"],["android","Phara.apk"]]){
    const r=catalog[platform],a=asset(name);
    if(r?.platform!==platform||r.version!==source.tag.slice(1)||r.build!==source.build||r.size!==a.size||`sha256:${r.sha256}`!==a.digest||typeof r.signature!=="string")return false;
    const delta=platform==="windows"&&Object.hasOwn(r,"delta");
    if(Object.keys(r).sort().join(",")!==(delta?"build,delta,platform,sha256,signature,size,version":"build,platform,sha256,signature,size,version"))return false;
    const signature=Buffer.from(r.signature,"base64");
    if(![256,384,512].includes(signature.length)||signature.toString("base64")!==r.signature||!verify("sha256",Buffer.from(signedPayload(r)),key,signature))return false;
    if(delta){try{verifiedBlocks(r,key.export({format:"der",type:"spki"}));}catch{return false;}}
    sums.push(`${r.sha256}  ${name}`);
  }
  sums.push(`${hash(catalogBytes)}  latest.json`);
  return sumsBytes.toString("utf8")===sums.join("\n")+"\n";
}
function matchingRun(r,source,repo){return r?.head_sha===source.sha&&r.head_branch==="main"&&r.head_repository?.full_name===repo&&r.head_repository?.id===REPO_ID&&r.repository?.id===REPO_ID&&r.repository?.full_name===repo&&r.path===".github/workflows/native-release-workflow.yml"&&["workflow_run","workflow_dispatch"].includes(r.event)&&r.status==="completed"&&r.conclusion==="success"&&Number.isSafeInteger(r.id)&&Number.isSafeInteger(r.run_number)&&Number.isInteger(r.run_attempt)&&r.run_attempt>0&&r.run_attempt<100&&Math.floor(source.build/100)===r.run_number&&source.build%100>0&&source.build%100<=r.run_attempt;}
function exactStep(job,name){const steps=(job?.steps??[]).filter(s=>s.name===name);return steps.length===1&&steps[0].conclusion==="success";}
function mirrorSucceeded(publishJobs,mirrorJobs=publishJobs,retry=false){
  const publish=publishJobs.filter(j=>j.name==="publish"),mirrorStep="Publish authenticated update mirror over existing VPS SSH";
  if(publish.length!==1||publish[0].conclusion!=="success"||!exactStep(publish[0],"Sign release manifest and publish GitHub Release"))return false;
  // Historical same-job release proof stays exact, and cannot be mixed with a
  // later retry. New runs independently prove the original publication and
  // the successful separate, verified immutable-asset mirror job.
  const embedded=(publish[0].steps??[]).filter(s=>s.name===mirrorStep);
  const mirrors=mirrorJobs.filter(j=>j.name==="mirror");
  if(embedded.length)return !retry&&embedded.length===1&&embedded[0].conclusion==="success"&&mirrors.length===0;
  return mirrors.length===1&&mirrors[0].conclusion==="success"&&exactStep(mirrors[0],"Download and authenticate published release assets")&&exactStep(mirrors[0],mirrorStep);
}
// Deliberately small allowlist: path alone cannot establish compatibility of
// API/WS/auth/schema changes. Unknown paths, locks, UI, native inputs, workflows,
// migration and release-related files always require a release unless a
// specifically reviewed legacy-web-only file is listed below.
function serverOnlyPath(path){
  if(path==="README.md"||/^docs\/[a-zA-Z0-9_.\/-]+\.md$/.test(path)&&!/(?:api|contract|protocol|release|native)/i.test(path))return true;
  if(/^(?:internal|cmd)\/[a-zA-Z0-9_\/-]+_test\.go$/.test(path))return true;
  return /^internal\/auth\/(?:upload_space(?:_linux|_windows|_other)|mail)\.go$/.test(path)||
    /^deploy\/(?:backup\.py|backup\.Dockerfile|backup\.compose\.yaml|backup-s3-lifecycle\.json|workspace-local-backup\.(?:py|compose\.yaml)|messenger-backup\.(?:py|compose\.yaml)|test-(?:backup-scratch-compose\.sh|workspace-local-backup\.py|messenger-backup\.py)|systemd\/phara-(?:(?:messenger-)?backup)(?:-status)?\.(?:service|timer))$/.test(path);
}
// Mode 0 downloads the UI from the deployed server. These exact messenger
// views, styles and tests are not a native package input in that mode. Do not
// admit arbitrary web paths: the legacy desktop icon, staging script, package
// locks and any new/unknown or native bridge files remain build-required.
const LEGACY_WEB_ONLY=new Set([
  "deploy/load/messenger-voice-ui.mjs",
  "web/messenger-voice-h.test.mjs",
  "web/src/messenger/app.ts",
  "web/src/messenger/index.html",
  "web/src/messenger/messenger.css",
  "web/src/messenger/voice-client.ts",
  "web/src/messenger/voice-panel.css",
  "web/src/messenger/voice-panel.ts",
  "web/src/messenger/voice-shell.ts",
]);
function changesServerOnly(raw,mode){
  if(!raw.length)return true; // exact source or a no-op merge
  const fields=raw.toString("utf8").split("\0");if(fields.pop()!=="")return false;
  let added=false,deleted=false;
  while(fields.length){
    const header=fields.shift(),path=fields.shift();
    const status=/^:(000000|100644|100755) (000000|100644|100755) [a-f0-9]+ [a-f0-9]+ ([AMD])$/.exec(header);
    if(!status||!path||!(serverOnlyPath(path)||mode==="0"&&status[3]==="M"&&LEGACY_WEB_ONLY.has(path))||status[3]==="M"&&status[1]!==status[2])return false;
    added ||= status[3]==="A";deleted ||= status[3]==="D";
  }
  return !(added&&deleted); // ambiguous delete/add pair may be an unrecognized rename
}
function decision(inputs, io){
  if(inputs.event!=="workflow_run")return true; // manual and rehearsal always build
  try{
    if(!["0","1"].includes(inputs.mode)||!SHA.test(inputs.sha)||inputs.repo!=="FRIENDLY-FIRE-Games/Phara"||inputs.repoId!==String(REPO_ID)||!HASH.test(inputs.cert)||!io.publicRepo()||io.main()!==inputs.sha||io.head()!==inputs.sha)return true;
    const latest=io.latest(),source=provenance(latest,io.releases(),inputs);
    if(!source||!tagMatches(io.tag(source.tag),source)||!io.ancestor(source.sha,inputs.sha))return true;
    if(!changesServerOnly(io.diff(source.sha,inputs.sha),inputs.mode))return true;
    const asset=name=>source.assets.find(a=>a.name===name).id;
    if(!catalogMatches(source,io.download(asset("latest.json")),io.download(asset("SHA256SUMS")),inputs.key))return true;
    const runs=io.runs(source.sha).filter(r=>matchingRun(r,source,inputs.repo));
    if(runs.length!==1)return true;
    const run=runs[0],buildAttempt=source.build%100,publication=io.jobs(run.id,buildAttempt),retry=run.run_attempt!==buildAttempt;
    if(!mirrorSucceeded(publication,retry?io.jobs(run.id,run.run_attempt):publication,retry))return true;
    const current=io.latest();
    return !(sameRelease(current,latest)&&tagMatches(io.tag(source.tag),source)&&io.publicRepo()&&io.main()===inputs.sha);
  }catch{return true;} // Unavailable/ambiguous evidence means BUILD, never skip.
}
module.exports={modeOf,notes,provenance,sameRelease,tagMatches,catalogMatches,matchingRun,mirrorSucceeded,changesServerOnly,decision};
if(require.main===module){
  const env=process.env,inputs={event:env.GITHUB_EVENT_NAME,repo:env.GITHUB_REPOSITORY,repoId:env.GITHUB_REPOSITORY_ID,sha:env.RELEASE_SHA,key:env.PHARA_RELEASE_PUBLIC_KEY,mode:env.PHARA_BUNDLED_UI_RELEASE,cert:env.PHARA_ANDROID_CERT_SHA256};
  if(process.argv[2]==="notes")process.stdout.write(notes(inputs.sha,inputs.mode,inputs.key,inputs.cert));
  else {
    const base=`repos/${inputs.repo}`;
    const run=(cmd,args,maxBuffer=8*1024*1024)=>execFileSync(cmd,args,{maxBuffer,timeout:60000,stdio:["ignore","pipe","ignore"]});
    const api=(endpoint,...args)=>JSON.parse(run("gh",["api",`${base}/${endpoint}`,...args]));
    const git=(...args)=>run("git",args);
    const io={publicRepo:()=>{const r=JSON.parse(run("gh",["api",base]));return r.full_name===inputs.repo&&r.id===REPO_ID&&r.private===false&&r.visibility==="public";},main:()=>api("git/ref/heads/main").object.sha,head:()=>git("rev-parse","HEAD").toString().trim(),latest:()=>api("releases/latest"),releases:()=>api("releases?per_page=100","--paginate","--slurp").flat(),tag:tag=>api(`git/ref/tags/${tag}`),ancestor:(a,b)=>{git("merge-base","--is-ancestor",a,b);return true;},diff:(a,b)=>git("diff","--raw","-z","--find-renames","--no-ext-diff",a,b,"--"),download:id=>run("gh",["api",`${base}/releases/assets/${id}`,"-H","Accept: application/octet-stream"],MAX_METADATA),runs:sha=>api(`actions/workflows/native-release-workflow.yml/runs?head_sha=${sha}&branch=main&status=success&per_page=100`,"--paginate","--slurp").flatMap(p=>p.workflow_runs),jobs:(id,attempt)=>api(`actions/runs/${id}/attempts/${attempt}/jobs?per_page=100`,"--paginate","--slurp").flatMap(p=>p.jobs)};
    process.stdout.write(decision(inputs,io)?"true":"false");
  }
}
