"use strict";
const {REPO,REPO_ID,SHA,sameRepo,exactJob,actualDeployment}=require('./deployment-gate.cjs');
// Older manually activated 74/13 server is historical compatibility evidence
// only; its official run was BUILD ONLY. It cannot authorize the grouped new
// cache APIs. Fill the new immutable pin after the reviewed actual successful
// same_schema_release deploy + verified official artifact + locked observation.
const HISTORICAL_SOURCE='9f02f3c09421794f0db4c64edd5fd5f4aa9243e61c6a6b5b7925576c4aab7f0c';
const SERVER=null;
const HEX=/^[a-f0-9]{64}$/,IMAGE=/^sha256:[a-f0-9]{64}$/,positive=v=>Number.isSafeInteger(v)&&v>0;
function need(v,m){if(!v)throw Error(`Bundled successor admission refused: ${m}`);}
function requireServer(pin=SERVER){
 need(pin&&Object.keys(pin).sort().join(',')==='appArchiveSHA256,appConfigID,appImage,appManifestID,artifactId,artifactSHA256,attempt,backupArchiveSHA256,backupConfigID,backupManifestID,deployRun,markerSHA256,observationSHA256,schema,source,tree','actual successor deployment pin not yet registered');
 need(HEX.test(pin.source)&&pin.source!==HISTORICAL_SOURCE&&HEX.test(pin.tree)&&positive(pin.deployRun)&&positive(pin.attempt)&&pin.attempt<100&&positive(pin.artifactId)&&[pin.artifactSHA256,pin.appArchiveSHA256,pin.backupArchiveSHA256,pin.observationSHA256].every(v=>HEX.test(v))&&[pin.appImage,pin.appConfigID,pin.appManifestID,pin.backupConfigID,pin.backupManifestID].every(v=>IMAGE.test(v))&&[pin.appConfigID,pin.appManifestID].includes(pin.appImage)&&pin.schema?.workspace===74&&pin.schema?.messenger===13&&Object.keys(pin.schema).sort().join(',')==='messenger,workspace'&&Object.keys(pin.markerSHA256??{}).sort().join(',')==='presence,voice'&&Object.values(pin.markerSHA256).every(v=>HEX.test(v)),'invalid exact 74/13 successor deployment identity');return pin;
}
function verifyActualDeployment(i,io,pin=SERVER){
 const s=requireServer(pin);need(i.repo===REPO&&i.repoId===String(REPO_ID)&&SHA.test(i.source)&&io.main()===i.source&&io.head()===i.source&&io.ancestor(s.source,i.source)&&io.tree(s.source)===s.tree,'exact protected main/server ancestry required');
 const signed=io.commit(s.source);need(signed.sha===s.source&&signed.verification?.verified===true&&signed.verification.reason==='valid','server source signature not verified');
 const run=io.run(s.deployRun),jobs=io.jobs(run.id,run.run_attempt);need(run.id===s.deployRun&&run.run_attempt===s.attempt&&run.event==='workflow_dispatch'&&actualDeployment(run,jobs,s.source)&&exactJob(jobs,run,'build',['Build release (no deployment credentials)','Build-only exact official artifact receipt (no deployment credentials)'])&&exactJob(jobs,run,'deploy',['Verify exact post-maintenance 74/13 controller sources before SSH','Verify the exact deployment artifact on a fresh runner','Deploy over SSH','Check public HTTPS']),'actual exact successful same-schema deployment absent');
 const a=io.artifact(s.artifactId);need(a.id===s.artifactId&&a.name===`phara-deploy-${s.attempt}`&&a.digest===`sha256:${s.artifactSHA256}`&&a.expired===false&&a.workflow_run?.id===s.deployRun&&a.workflow_run.head_sha===s.source&&a.workflow_run.head_branch==='main'&&a.workflow_run.repository_id===REPO_ID&&a.workflow_run.head_repository_id===REPO_ID,'official original server artifact differs');
 need(io.main()===i.source,'main changed');return s;
}
module.exports={SERVER,HISTORICAL_SOURCE,requireServer,verifyActualDeployment};
// Only the checked-in reviewed immutable pin; no environment or caller-supplied
// replacement. Used by the isolated successor fixture's exact artifact checkout.
if(require.main===module){try{if(process.argv.length!==2)throw Error('fixed successor pin read only');process.stdout.write(JSON.stringify(requireServer()));}catch(e){console.error(e.message);process.exitCode=1;}}
