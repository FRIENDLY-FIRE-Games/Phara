"use strict";
// Review-only disposition, not a workflow, permission, signing or publish API.
// Every IO member must come from independently authenticated GitHub/native
// observations in a future protected adapter. No caller/renderer data.
const {createHash,createPublicKey}=require("node:crypto");
const A=require("./native-only-admission.cjs"),P=require("./platform-release.cjs");
const {sameRepo}=require("./deployment-gate.cjs");
const HASH=/^[a-f0-9]{64}$/,WORKFLOW=".github/workflows/native-platform-release-workflow.yml";
const positive=v=>Number.isSafeInteger(v)&&v>0;
const digest=b=>createHash("sha256").update(b).digest("hex");
const stable=v=>v&&typeof v==="object"&&!Array.isArray(v)?Object.fromEntries(Object.keys(v).sort().map(k=>[k,stable(v[k])])):v;
const canonical=v=>JSON.stringify(stable(v))+"\n";
function need(v,m){if(!v)throw Error("Native retry review refused: "+m);}
function stamp(v){need(typeof v==="string"&&/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/.test(v),"invalid job timestamp");const n=Date.parse(v);need(Number.isFinite(n)&&new Date(n).toISOString()===v.replace("Z",".000Z"),"invalid job timestamp");return n;}
function run(pin,r,attempt){need(r?.id===pin.run&&r.run_number===pin.runNumber&&r.run_attempt===attempt&&r.head_sha===pin.source&&r.head_branch==="main"&&r.path===WORKFLOW&&r.event==="workflow_dispatch"&&sameRepo(r.repository)&&sameRepo(r.head_repository),"wrong original/current run");}
function jobs(page){need(Array.isArray(page?.jobs)&&page.total_count===page.jobs.length&&page.jobs.length<=100&&new Set(page.jobs.map(j=>j.name)).size===page.jobs.length,"incomplete/ambiguous job page");return page.jobs;}
function actual(j,pin,attempt,r){need(j&&positive(j.id)&&positive(j.runner_id)&&j.run_id===pin.run&&j.run_attempt===attempt&&j.head_sha===pin.source&&j.status==="completed","job identity or original attempt differs");const start=stamp(j.started_at),end=stamp(j.completed_at);need(stamp(r.run_started_at)<=start&&start<=end&&end<=stamp(r.updated_at),"copied or out-of-interval execution");return j;}
function step(j,name){const s=j.steps?.filter(x=>x.name===name)??[];return s.length===1&&s[0].status==="completed"&&s[0].conclusion==="success"&&stamp(j.started_at)<=stamp(s[0].started_at)&&stamp(s[0].started_at)<=stamp(s[0].completed_at)&&stamp(s[0].completed_at)<=stamp(j.completed_at);}
function artifact(a,pin,id,hash,name,max=536870912){const w=a?.workflow_run;need(a?.id===id&&a.name===name&&a.digest==="sha256:"+hash&&a.expired===false&&positive(a.size_in_bytes)&&a.size_in_bytes<=max&&w?.id===pin.run&&w.head_sha===pin.source&&w.head_branch==="main"&&w.repository_id===1480755663&&w.head_repository_id===1480755663,"original artifact metadata differs");}
function keyHash(key){const k=createPublicKey({key:Buffer.from(key,"base64"),format:"der",type:"spki"});need(k.asymmetricKeyType==="rsa"&&k.asymmetricKeyDetails.modulusLength>=2048,"invalid release public key");return digest(k.export({type:"spki",format:"der"}));}
function validateOriginal(pin,current,io){
 need(pin&&Object.keys(pin).sort().join(",")==="attempt,build,mode,platform,receiptArtifactDigest,receiptArtifactId,receiptSHA,run,runNumber,source,tree"&&[pin.run,pin.runNumber,pin.attempt,pin.receiptArtifactId].every(positive)&&positive(current.attempt)&&pin.attempt<current.attempt&&current.attempt<100&&[pin.source,pin.tree,pin.receiptArtifactDigest,pin.receiptSHA].every(x=>HASH.test(x)),"invalid explicit original pin");
 P.tag(pin.platform,pin.build);need(["0","1"].includes(pin.mode)&&current.run===pin.run&&current.runNumber===pin.runNumber&&current.source===pin.source&&current.platform===pin.platform&&current.mode===pin.mode&&current.build===pin.build,"different retry release identity");
 const source=io.commit(pin.source);need(io.main()===pin.source&&io.head()===pin.source&&io.tree(pin.source)===pin.tree&&source.sha===pin.source&&source.tree?.sha===pin.tree&&source.verification?.verified===true&&source.verification.reason==="valid","current signed main changed");
 const ref=io.tag(P.tag(pin.platform,pin.build));need(ref?.ref==="refs/tags/"+P.tag(pin.platform,pin.build)&&ref.object?.type==="commit"&&ref.object.sha===pin.source,"owner tag changed");
 const original=io.run(pin.attempt);run(pin,original,pin.attempt);need(original.status==="completed"&&original.conclusion==="failure","original must be a failed publication run");
 const retry=io.run(current.attempt);run(pin,retry,current.attempt);need(retry.status==="in_progress"&&stamp(retry.run_started_at)>=stamp(original.updated_at),"retry attempt not current");
 const all=jobs(io.jobs(pin.attempt)),required=["prepare","native-observe",...(pin.platform==="windows"?["windows"]:["android-build","android-sign"]),"producer-attest"];
 const expectedSteps={"prepare":["Test release and selected platform contracts","Prepare exact selected release admission"],"native-observe":["Authenticate native-only compatible server before signing"],"windows":["Build and verify exact Windows installer"],"android-build":["Test and assemble unsigned APK (no production secrets)"],"android-sign":["Prepare signer and verify exact unsigned artifact","Sign verified APK using stable protected identity"],"producer-attest":["Upload immutable selected producer attestation"]};
 for(const n of required){const j=actual(all.find(v=>v.name===n),pin,pin.attempt,original);need(j.conclusion==="success"&&expectedSteps[n].every(s=>step(j,s)),"original required producer execution absent");}
 for(const n of pin.platform==="windows"?["android-build","android-sign"]:["windows"]){const j=all.find(v=>v.name===n);need(j?.status==="completed"&&j.conclusion==="skipped","unexpected sibling producer");}
 artifact(io.artifact(pin.receiptArtifactId),pin,pin.receiptArtifactId,pin.receiptArtifactDigest,"phara-native-producer-"+pin.attempt,1048576);
 // Future adapter verifies actual downloaded ZIP SHA, exact one regular member,
 // bounded size and extraction. This pure review does not implement network IO.
 const receipt=io.readVerifiedAttestation(pin),x=JSON.parse(receipt.toString("utf8"));
 need(Buffer.isBuffer(receipt)&&receipt.length>0&&receipt.length<=16384&&digest(receipt)===pin.receiptSHA&&receipt.toString("utf8")===canonical(x),"attestation bytes differ");
 const fields="artifactBytes,artifactDigest,artifactId,artifactSHA,attempt,build,cert,compatibilityRun,format,keySHA,mode,originalAnchors,originalObservation,platform,reviewDigest,run,runNumber,source,tree"+(pin.platform==="android"?",unsignedDigest,unsignedId,unsignedSHA":"");
 need(Object.keys(x).sort().join(",")===fields&&x.format===1&&["attempt","build","mode","platform","run","runNumber","source","tree"].every(f=>x[f]===pin[f])&&[x.artifactDigest,x.artifactSHA,x.cert,x.keySHA,x.originalAnchors,x.originalObservation,x.reviewDigest].every(v=>HASH.test(v))&&positive(x.artifactId)&&positive(x.artifactBytes)&&x.artifactBytes<=536870912&&positive(x.compatibilityRun)&&x.artifactId!==pin.receiptArtifactId,"original producer attestation invalid");
 const admission=io.admission();need(admission.source===pin.source&&admission.platform===pin.platform&&admission.mode===pin.mode&&admission.reviewDigest===x.reviewDigest&&admission.compatibilityRun===x.compatibilityRun&&keyHash(current.key)===x.keySHA&&current.cert===x.cert,"current protected admission or signing key differs");
 artifact(io.artifact(x.artifactId),pin,x.artifactId,x.artifactDigest,"phara-"+pin.platform+"-"+pin.attempt);
 const verified=io.verifyOriginalPackage(x);need(verified.sha===x.artifactSHA&&verified.size===x.artifactBytes,"original package bytes differ");
 if(pin.platform==="android"){need(positive(x.unsignedId)&&x.unsignedId!==pin.receiptArtifactId&&x.unsignedId!==x.artifactId&&HASH.test(x.unsignedDigest)&&HASH.test(x.unsignedSHA),"unsigned identity invalid");artifact(io.artifact(x.unsignedId),pin,x.unsignedId,x.unsignedDigest,"phara-android-unsigned-"+pin.attempt);need(verified.unsignedSHA===x.unsignedSHA&&verified.cert===x.cert,"actual signed/unsigned link differs");}
 return Object.freeze({receipt:x,admission});
}
// Verify exact original producer plus a new authenticated nonce-bound
// observation under current host lock. Output is a disposition only.
function disposition(pin,current,io,now=Date.now(),serverPin){
 const {receipt:r,admission}=validateOriginal(pin,current,io);
 const observed=A.parseObservation(io.freshObservation(),{source:pin.source,nonce:current.nonce,platform:pin.platform,mode:pin.mode,key:current.key},now,serverPin);
 need(observed.anchors===r.originalAnchors&&observed.release===admission.server&&observed.receiptSHA256!==r.originalObservation,"fresh compatible lock observation differs");
 const finalCurrent=()=>{const ref=io.tag(P.tag(pin.platform,pin.build));need(io.main()===pin.source&&io.head()===pin.source&&ref?.ref==="refs/tags/"+P.tag(pin.platform,pin.build)&&ref.object?.type==="commit"&&ref.object.sha===pin.source,"main or owner tag changed before retry disposition");};
 const history=io.releaseHistory();need(Array.isArray(history)&&history.length<=10000,"incomplete release history");
 const tag=P.tag(pin.platform,pin.build),matches=history.filter(v=>v?.tag_name===tag),live=observed.catalog[pin.platform];
 need(matches.length<=1,"ambiguous release tag");
 if(!matches.length){
   // Trusted future adapter scans all previous actual executions and refuses
   // partial success/ambiguous side effect; it must not treat a failed job's
   // completed publication step as absence.
   need(io.priorPublicationState()==="failed-without-successful-publication","prior publication result not definitively absent");
   P.requireNext(pin.platform,pin.build,history,live.build);
   finalCurrent();
   return "review-publication-retry";
 }
 const release=matches[0];
 // Never create/recreate any existing record, including draft/prerelease.
 // The existing unique actual publication verifier and manifest proof MUST
 // authenticate an exact immutable release. This is separate mirror-only lane.
 need(release.draft===false&&release.prerelease===false&&release.immutable===true,"partial or mutable release exists");
 const prior=io.verifiedExistingPublication(release,r);need(prior?.releaseId===release.id&&prior.artifactSHA===r.artifactSHA&&prior.size===r.artifactBytes&&prior.actualUniquePublication===true,"existing publication not proven");
 need(P.highWater(pin.platform,history)===pin.build&&live.build<=pin.build,"release is no longer frontier");
 if(live.build===pin.build){need(live.sha256===r.artifactSHA&&live.size===r.artifactBytes,"existing mirror bytes differ");finalCurrent();return "review-already-mirrored-verify-only";}
 finalCurrent();return "review-mirror-only";
}
module.exports={canonical,validateOriginal,disposition};
