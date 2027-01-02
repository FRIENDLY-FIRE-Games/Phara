"use strict";
const {createHash}=require("node:crypto"),{REPO,REPO_ID,SHA,sameRepo,exactJob}=require("./deployment-gate.cjs"),S=require("./native-bundled-server-successor.cjs");
const SERVER=S.SERVER;
const PACKAGE_PATHS=Object.freeze(["clients/android","web",".github/workflows/native-android-ci.yml",".github/workflows/native-platform-release-workflow.yml"]);
const PACKAGE_STEP="Verify exact installed bundled Android package, profile provider and actual KeyStore restart";
const COMPAT_STEP="Verify selected bundled Android renderer against actual backend, authenticated restart 304 and revoke";
// No historical mode0 provider, Windows run or test fixture can fill these.
// Pin only after reviewing exact completed same-repository jobs with real evidence.
const REVIEW_PIN=Object.freeze({"attempt":1,"branch":"dev-check/android-bundled-calendar-package-e852","head":"b1e4cc8b5daa926e36abf2eea161a3466799cc85cd1a4f071c5051d157ca25cf","mode":"1","path":".github/workflows/native-android-bundled-calendar-package-review.yml","platform":"android","reviewed":"e85295970c0d34a220490d79a7c5c095db6e0d48109a014a2304857c4b26b532","run":53286659593,"tree":"171498f67549334c95480eef7fc28243cc5e197cd8c75b47503f8027864cb565"}),COMPATIBILITY_PIN=Object.freeze({"attempt":1,"branch":"dev-check/native-android-bundled-calendar-e852","head":"2128555160aa987e5415b066cbc36ea1fb457caacd0df66f80dc0eb4d90c82cb","mode":"1","path":".github/workflows/native-android-bundled-calendar-current-server.yml","platform":"android","reviewed":"e85295970c0d34a220490d79a7c5c095db6e0d48109a014a2304857c4b26b532","run":53302952069,"server":"857dcb17fe3545ce129bf35602fbf53112ba79def47c2c9a2afd53d616a54bf3","tree":"cb8796a9773157494dff41d48ad54dc3a22beee28308eec8cf294cc75ff73e9f"});
const positive=x=>Number.isSafeInteger(x)&&x>0;
function need(value,reason){if(!value)throw Error("Bundled Android admission refused: "+reason);}
function common(p){return p&&p.platform==="android"&&p.mode==="1"&&SHA.test(p.reviewed)&&SHA.test(p.head)&&SHA.test(p.tree)&&positive(p.run)&&positive(p.attempt)&&p.attempt<100&&typeof p.branch==="string"&&p.branch.startsWith("dev-check/");}
function actual(p,io,job,steps){
 const r=io.run(p.run),jobs=io.jobs(r.id,r.run_attempt);
 return r.id===p.run&&r.run_attempt===p.attempt&&r.head_sha===p.head&&r.head_branch===p.branch&&r.path===p.path&&sameRepo(r.repository)&&sameRepo(r.head_repository)&&r.event==="push"&&r.status==="completed"&&r.conclusion==="success"&&exactJob(jobs,r,job,steps);
}
function review(i,io,pin=REVIEW_PIN,serverPin=SERVER){
 need(i.repo===REPO&&i.repoId===String(REPO_ID)&&i.platform==="android"&&i.mode==="1"&&SHA.test(i.source)&&i.event==="workflow_dispatch"&&i.explicitNativeOnly===true,"explicit Android mode1 required");
 need(common(pin)&&pin.path===".github/workflows/native-android-bundled-calendar-package-review.yml","actual installed bundled package run not yet registered");
 need(io.main()===i.source&&io.head()===i.source,"current main");
 const c=io.commit(i.source);need(c.sha===i.source&&c.verification?.verified===true&&c.verification.reason==="valid","verified main");
 const server=S.verifyActualDeployment(i,io,serverPin);need(io.ancestor(pin.reviewed,pin.head)&&io.ancestor(pin.reviewed,i.source)&&io.tree(pin.head)===pin.tree&&io.exactInputsMatch(pin.reviewed,pin.head,PACKAGE_PATHS)&&io.exactInputsMatch(pin.reviewed,i.source,PACKAGE_PATHS),"exact package input drift");
 need(actual(pin,io,"android-bundled-package",["Exact SDK36 and pinned Gradle","Build and sign exact bundled package and separate instrumentation",PACKAGE_STEP,"Verify Calendar online-only and no offline bridge in exact installed package"]),"actual exact signed Android package/restart proof absent");
 const evidence={source:i.source,server:server.source,mode:"1",platform:"android",actualDeployRun:server.deployRun,deployAttempt:server.attempt,officialArtifactSHA256:server.artifactSHA256,priorObservationSHA256:server.observationSHA256,reviewedNativeTree:pin.tree,nativeTestRun:pin.run};
 return {evidence,digest:createHash("sha256").update(JSON.stringify(evidence)).digest("hex"),publicationAllowed:false};
}
function compatibility(i,io,pin=COMPATIBILITY_PIN,reviewPin=REVIEW_PIN,serverPin=SERVER){
 const server=S.requireServer(serverPin);
 need(i.platform==="android"&&i.mode==="1"&&common(reviewPin)&&common(pin)&&pin.reviewed===reviewPin.reviewed&&pin.server===server.source&&pin.path===".github/workflows/native-android-bundled-calendar-current-server.yml"&&pin.branch==="dev-check/native-android-bundled-calendar-e852","actual bundled Android backend compatibility not yet registered");
 need(io.tree(pin.head)===pin.tree&&io.ancestor(server.source,pin.head)&&io.ancestor(pin.reviewed,pin.head)&&io.exactInputsMatch(pin.reviewed,pin.head,PACKAGE_PATHS),"backend fixture package drift");
 need(actual(pin,io,"android-bundled-calendar-current-server",["Actual deployed Calendar 75/13 artifact with exact bundled Android inputs",COMPAT_STEP,"Verify selected Calendar ordinary online and old account isolation"]),"actual backend/renderer/restart proof absent");
 return pin.run;
}
module.exports={SERVER,PACKAGE_PATHS,PACKAGE_STEP,COMPAT_STEP,REVIEW_PIN,COMPATIBILITY_PIN,review,compatibility};
