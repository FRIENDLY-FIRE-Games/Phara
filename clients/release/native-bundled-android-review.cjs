"use strict";
const {createHash}=require("node:crypto"),{REPO,REPO_ID,SHA,sameRepo,exactJob}=require("./deployment-gate.cjs"),S=require("./native-bundled-server-successor.cjs");
const SERVER=S.SERVER;
const PACKAGE_PATHS=Object.freeze(["clients/android","web",".github/workflows/native-android-ci.yml",".github/workflows/native-platform-release-workflow.yml"]);
const PACKAGE_STEP="Verify exact installed bundled Android package, profile provider and actual KeyStore restart";
const COMPAT_STEP="Verify selected bundled Android renderer against actual backend, authenticated restart 304 and revoke";
// No historical mode0 provider, Windows run or test fixture can fill these.
// Pin only after reviewing exact completed same-repository jobs with real evidence.
const REVIEW_PIN=Object.freeze({"attempt":1,"branch":"dev-check/android-bundled-package-review","head":"0779f6cdc989aa1adc47e248bb42d74ded4ade96c59380b70c9a85dd227460af","mode":"1","path":".github/workflows/native-android-bundled-package-review.yml","platform":"android","reviewed":"0779f6cdc989aa1adc47e248bb42d74ded4ade96c59380b70c9a85dd227460af","run":53248025125,"tree":"78e165e426f0b332926c9d808db362b0b0f1ccbfd2d681c2e474e0231dc7e0cb"}),COMPATIBILITY_PIN=Object.freeze({"attempt":1,"branch":"dev-check/native-android-bundled-discussion-a4313","head":"3acc287ca911788a5df69953b3d600cd33ebecc7995e7949f0ac090942b80d2c","mode":"1","path":".github/workflows/native-android-bundled-current-server-successor.yml","platform":"android","reviewed":"0779f6cdc989aa1adc47e248bb42d74ded4ade96c59380b70c9a85dd227460af","run":53263040222,"server":"a4313ce1efc8db8183962b00b9167ea1714288ef22536284f0edc28521fc4cd4","tree":"32c057e9adeadd73f42038079a227e8e51045b92c51559a672bfbde8e80f9100"});
const positive=x=>Number.isSafeInteger(x)&&x>0;
function need(value,reason){if(!value)throw Error("Bundled Android admission refused: "+reason);}
function common(p){return p&&p.platform==="android"&&p.mode==="1"&&SHA.test(p.reviewed)&&SHA.test(p.head)&&SHA.test(p.tree)&&positive(p.run)&&positive(p.attempt)&&p.attempt<100&&typeof p.branch==="string"&&p.branch.startsWith("dev-check/");}
function actual(p,io,job,steps){
 const r=io.run(p.run),jobs=io.jobs(r.id,r.run_attempt);
 return r.id===p.run&&r.run_attempt===p.attempt&&r.head_sha===p.head&&r.head_branch===p.branch&&r.path===p.path&&sameRepo(r.repository)&&sameRepo(r.head_repository)&&r.event==="push"&&r.status==="completed"&&r.conclusion==="success"&&exactJob(jobs,r,job,steps);
}
function review(i,io,pin=REVIEW_PIN,serverPin=SERVER){
 need(i.repo===REPO&&i.repoId===String(REPO_ID)&&i.platform==="android"&&i.mode==="1"&&SHA.test(i.source)&&i.event==="workflow_dispatch"&&i.explicitNativeOnly===true,"explicit Android mode1 required");
 need(common(pin)&&pin.path===".github/workflows/native-android-bundled-package-review.yml","actual installed bundled package run not yet registered");
 need(io.main()===i.source&&io.head()===i.source,"current main");
 const c=io.commit(i.source);need(c.sha===i.source&&c.verification?.verified===true&&c.verification.reason==="valid","verified main");
 const server=S.verifyActualDeployment(i,io,serverPin);need(io.ancestor(pin.reviewed,pin.head)&&io.ancestor(pin.reviewed,i.source)&&io.tree(pin.head)===pin.tree&&io.exactInputsMatch(pin.reviewed,pin.head,PACKAGE_PATHS)&&io.exactInputsMatch(pin.reviewed,i.source,PACKAGE_PATHS),"exact package input drift");
 need(actual(pin,io,"android-bundled-package",["Exact SDK36 and pinned Gradle","Build and sign exact bundled package and separate instrumentation",PACKAGE_STEP]),"actual exact signed Android package/restart proof absent");
 const evidence={source:i.source,server:server.source,mode:"1",platform:"android",actualDeployRun:server.deployRun,deployAttempt:server.attempt,officialArtifactSHA256:server.artifactSHA256,priorObservationSHA256:server.observationSHA256,reviewedNativeTree:pin.tree,nativeTestRun:pin.run};
 return {evidence,digest:createHash("sha256").update(JSON.stringify(evidence)).digest("hex"),publicationAllowed:false};
}
function compatibility(i,io,pin=COMPATIBILITY_PIN,reviewPin=REVIEW_PIN,serverPin=SERVER){
 const server=S.requireServer(serverPin);
 need(i.platform==="android"&&i.mode==="1"&&common(reviewPin)&&common(pin)&&pin.reviewed===reviewPin.reviewed&&pin.server===server.source&&pin.path===".github/workflows/native-android-bundled-current-server-successor.yml","actual bundled Android backend compatibility not yet registered");
 need(io.tree(pin.head)===pin.tree&&io.ancestor(server.source,pin.head)&&io.ancestor(pin.reviewed,pin.head)&&io.exactInputsMatch(pin.reviewed,pin.head,PACKAGE_PATHS),"backend fixture package drift");
 need(actual(pin,io,"android-bundled-current-server",["Actual deployed successor 74/13 artifact with exact bundled Android inputs",COMPAT_STEP]),"actual backend/renderer/restart proof absent");
 return pin.run;
}
module.exports={SERVER,PACKAGE_PATHS,PACKAGE_STEP,COMPAT_STEP,REVIEW_PIN,COMPATIBILITY_PIN,review,compatibility};
