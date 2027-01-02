"use strict";
// Exact independent Windows bundled lane only. The official build run did not
// deploy the server. An authenticated fresh strict-host observation independently
// verifies the manually activated 74/13 image, schema and markers before any
// publication, and again while holding the existing publication/mirror lock.
const {createHash}=require('node:crypto'),{REPO,REPO_ID,SHA,sameRepo,exactJob}=require('./deployment-gate.cjs');
const SERVER=Object.freeze({source:'9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c',tree:'447437cb5eb8c2c9c35f3ef5460ddd14a78dcc3322c266ffb10649422b7c9435',buildRun:53161331925,buildAttempt:1,schema:Object.freeze({workspace:74,messenger:13}),observedReceipt:'1778ec86701d564474c8d45346a8768f9938004edc7dcf6c48e88e8343a156e2'});
const PACKAGE_PATHS=Object.freeze(['clients/desktop','web','.github/workflows/native-windows-ci.yml','.github/workflows/native-platform-release-workflow.yml']);
const PACKAGED_STEP='Review ordinary packaged Windows main with durable cache across restart';
// Add only after the actual exact package and actual 9f02 backend compatibility
// jobs exist. Nothing from env, caller, PR input or release notes fills these.
const REVIEW_PIN=null,COMPATIBILITY_PIN=null;
const modeAllowed=(platform,mode)=>['windows','android'].includes(platform)&&(mode==='0'||platform==='windows'&&mode==='1');
function need(v,m){if(!v)throw Error(`Bundled Windows admission refused: ${m}`);}
function exactBuild(run,jobs){return run?.id===SERVER.buildRun&&run.run_attempt===SERVER.buildAttempt&&run.path==='.github/workflows/deploy-vps.yml'&&sameRepo(run.repository)&&sameRepo(run.head_repository)&&run.head_sha===SERVER.source&&run.head_branch==='main'&&['push','workflow_dispatch'].includes(run.event)&&run.status==='completed'&&run.conclusion==='success'&&exactJob(jobs,run,'build',['Build release (no deployment credentials)','Build-only exact official artifact receipt (no deployment credentials)'])&&jobs.jobs.filter(j=>j.name==='deploy').length===1&&jobs.jobs.find(j=>j.name==='deploy').status==='completed'&&jobs.jobs.find(j=>j.name==='deploy').conclusion==='skipped'&&(jobs.jobs.find(j=>j.name==='deploy').steps??[]).length===0;}
function review(i,io,pin=REVIEW_PIN){
 need(i.repo===REPO&&i.repoId===String(REPO_ID)&&i.platform==='windows'&&i.mode==='1'&&SHA.test(i.source)&&i.event==='workflow_dispatch'&&i.explicitNativeOnly===true,'explicit Windows mode1 required');
 need(pin&&SHA.test(pin.reviewed)&&SHA.test(pin.tree)&&Number.isSafeInteger(pin.run)&&pin.run>0&&Number.isSafeInteger(pin.attempt)&&pin.attempt>0&&pin.attempt<100&&pin.event==='pull_request'&&typeof pin.branch==='string','actual ordinary packaged-restart run not yet registered');
 need(io.main()===i.source&&io.head()===i.source,'current exact main required');const c=io.commit(i.source);need(c.sha===i.source&&c.verification?.verified===true&&c.verification.reason==='valid','current main not verified');
 need(io.ancestor(SERVER.source,i.source)&&io.tree(SERVER.source)===SERVER.tree&&io.ancestor(pin.reviewed,i.source)&&io.tree(pin.reviewed)===pin.tree,'exact server/package ancestry or tree differs');
 need(io.exactInputsMatch(pin.reviewed,i.source,PACKAGE_PATHS),'bundled package input differs from actual reviewed desktop/web/workflow');
 const build=io.run(SERVER.buildRun);need(exactBuild(build,io.jobs(build.id,build.run_attempt)),'exact official server build receipt absent; not an automated deployment proof');
 const run=io.run(pin.run),jobs=io.jobs(run.id,run.run_attempt);need(run.id===pin.run&&run.run_attempt===pin.attempt&&run.path==='.github/workflows/native-windows-ci.yml'&&sameRepo(run.repository)&&sameRepo(run.head_repository)&&run.head_sha===pin.reviewed&&run.head_branch===pin.branch&&run.event===pin.event&&run.status==='completed'&&run.conclusion==='success'&&exactJob(jobs,run,'windows-installer',['Verify exact original Windows package review checkout','Test release signature and package verification','Build exact local UI and verify isolated bundled Electron runtime','Assemble test-only Windows installer (ephemeral key)','Review packaged task-page cache with actual Windows DPAPI',PACKAGED_STEP]),'actual exact Windows package/DPAPI/restart job absent');
 need(io.main()===i.source,'main changed');
 const evidence={source:i.source,server:SERVER.source,mode:'1',platform:'windows',officialBuildRun:SERVER.buildRun,priorManualObservationSHA256:SERVER.observedReceipt,reviewedNativeTree:pin.tree,nativeTestRun:pin.run};
 return {evidence,digest:createHash('sha256').update(JSON.stringify(evidence)).digest('hex'),publicationAllowed:false};
}
function compatibility(i,io,pin=COMPATIBILITY_PIN,reviewPin=REVIEW_PIN){
 need(i.platform==='windows'&&i.mode==='1'&&reviewPin&&pin&&pin.platform==='windows'&&pin.mode==='1'&&pin.server===SERVER.source&&pin.reviewed===reviewPin.reviewed&&Number.isSafeInteger(pin.run)&&pin.run>0&&Number.isSafeInteger(pin.attempt)&&pin.attempt>0&&pin.attempt<100&&SHA.test(pin.head)&&SHA.test(pin.tree)&&typeof pin.path==='string'&&/^\.github\/workflows\/native-windows-bundled-current-server-[a-z0-9-]+\.yml$/.test(pin.path)&&typeof pin.branch==='string'&&pin.branch.startsWith('dev-check/'),'actual 9f02 backend compatibility run not yet registered');
 need(io.tree(pin.head)===pin.tree&&io.ancestor(SERVER.source,pin.head)&&io.ancestor(pin.reviewed,pin.head)&&io.exactInputsMatch(pin.reviewed,pin.head,PACKAGE_PATHS),'actual compatibility package differs from reviewed bundle');
 const r=io.run(pin.run),jobs=io.jobs(r.id,r.run_attempt);need(r.id===pin.run&&r.run_attempt===pin.attempt&&r.head_sha===pin.head&&r.head_branch===pin.branch&&r.path===pin.path&&sameRepo(r.repository)&&sameRepo(r.head_repository)&&r.event==='push'&&r.status==='completed'&&r.conclusion==='success'&&exactJob(jobs,r,'windows-bundled-current-server',['Actual deployed 74/13 backend artifact with exact bundled UI inputs','Verify authenticated task cache against real server, restart and revoke']),'actual current backend/Windows bundle compatibility proof absent');return pin.run;
}
module.exports={SERVER,PACKAGE_PATHS,PACKAGED_STEP,REVIEW_PIN,COMPATIBILITY_PIN,modeAllowed,exactBuild,review,compatibility};
