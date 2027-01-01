"use strict";
const {test}=require("node:test");
const assert=require("node:assert/strict");
const {createHash,generateKeyPairSync,sign}=require("node:crypto");
const fs=require("node:fs"),path=require("node:path"),os=require("node:os");
const {signedPayload}=require("./manifest.cjs");
const {notes}=require("./change-gate.cjs");
const {acquire}=require("./mirror-assets.cjs");
const {privateKey,publicKey}=generateKeyPairSync("rsa",{modulusLength:2048});
const key=publicKey.export({format:"der",type:"spki"}).toString("base64"),sha="a".repeat(40),cert="b".repeat(64),repo="FRIENDLY-FIRE-Games/Phara",tag="v1.0.301";
const digest=b=>createHash("sha256").update(b).digest("hex");
const TIME=Date.parse("2026-12-30T00:00:00Z");
const at=(attempt,seconds)=>new Date(TIME+((attempt-1)*600+seconds)*1000).toISOString().replace(".000Z","Z");
const timedRun=(run,attempt)=>({...run,run_attempt:attempt,run_started_at:at(attempt,0),updated_at:at(attempt,100)});
const timedJob=(job,attempt,id)=>({...job,id,run_attempt:attempt,runner_id:1000+attempt,created_at:at(attempt,5),started_at:at(attempt,10),completed_at:at(attempt,50),steps:job.steps.map((step,i)=>({...step,number:i+1,started_at:at(attempt,11+i*10),completed_at:at(attempt,21+i*10)}))});
function fixture(){
 const inputs={repo,repoId:"1480755663",sha,build:301,version:"1.0.301",run:7,runNumber:3,attempt:1,key,mode:"0",cert},files=new Map(),assets=[],catalog={},sums=[],downloads=[];
 const add=(name,bytes)=>{const a={id:assets.length+1,name,size:bytes.length,state:"uploaded",digest:`sha256:${digest(bytes)}`};assets.push(a);files.set(a.id,bytes);};
 for(const [platform,name] of [["windows","Phara-Setup.exe"],["android","Phara.apk"]]){const bytes=Buffer.from(`synthetic ${platform}`),r={platform,version:tag.slice(1),build:301,size:bytes.length,sha256:digest(bytes)};r.signature=sign("sha256",Buffer.from(signedPayload(r)),privateKey).toString("base64");catalog[platform]=r;add(name,bytes);sums.push(`${r.sha256}  ${name}`);}
 const updateCatalog=()=>{const bytes=Buffer.from(JSON.stringify(catalog)+"\n"),s=Buffer.from([...sums,`${digest(bytes)}  latest.json`].join("\n")+"\n");for(const [name,value] of [["latest.json",bytes],["SHA256SUMS",s]]){const a=assets.find(x=>x.name===name);if(!a)add(name,value);else{a.size=value.length;a.digest=`sha256:${digest(value)}`;files.set(a.id,value);}}};updateCatalog();
 const latest={id:4,tag_name:tag,draft:false,prerelease:false,immutable:true,name:"Phara 1.0.301",author:{login:"github-actions[bot]"},published_at:"2026-12-30T00:00:00Z",body:notes(sha,"0",key,cert),assets};
 const ref={ref:`refs/tags/${tag}`,object:{type:"commit",sha}},run=timedRun({id:7,head_sha:sha,head_branch:"main",head_repository:{full_name:repo,id:1480755663},repository:{full_name:repo,id:1480755663},path:".github/workflows/native-release-workflow.yml",event:"workflow_run",run_number:3,run_attempt:1,status:"completed",conclusion:"failure"},1);
 const job=timedJob({id:100,name:"publish",run_id:7,run_attempt:1,head_sha:sha,status:"completed",conclusion:"success",steps:[{name:"Authenticate exact original producer attempt and signed release bytes",status:"completed",conclusion:"success"},{name:"Sign release manifest and publish GitHub Release",status:"completed",conclusion:"success"}]},1,100),jobs={total_count:1,jobs:[job]},attemptRuns=new Map([[1,run]]),attemptJobs=new Map([[1,jobs]]);
 const io={publicRepo:()=>true,head:()=>sha,run:a=>attemptRuns.get(a),jobs:a=>attemptJobs.get(a),latest:()=>structuredClone(latest),releases:()=>[structuredClone(latest)],tag:()=>ref,download:(id,file)=>{downloads.push(id);fs.writeFileSync(file,files.get(id),{flag:"wx"});}};
 return {inputs,io,latest,ref,run,job,jobs,attemptRuns,attemptJobs,files,assets,downloads,catalog,updateCatalog};
}
async function isolated(fn){const parent=path.resolve(os.tmpdir()),dir=fs.mkdtempSync(path.join(parent,"phara-mirror-fixture-"));try{return await fn(path.join(dir,"release"));}finally{assert.equal(path.dirname(path.resolve(dir)),parent);assert.ok(path.basename(dir).startsWith("phara-mirror-fixture-"));fs.rmSync(dir,{recursive:true,force:true});}}
test("same immutable assets verify on initial and later mirror-only retry, original failed run publication still exact",async()=>{
 for(const attempt of [1,2]){const f=fixture();f.inputs.attempt=attempt;if(attempt===2){f.attemptRuns.set(2,timedRun(f.run,2));f.attemptJobs.set(2,{total_count:1,jobs:[structuredClone(f.job)]});}await isolated(async dir=>{const source=await acquire(f.inputs,f.io,dir);assert.equal(source.build,301);assert.deepEqual(f.downloads,[3,4,1,2]);for(const a of f.assets)assert.equal(`sha256:${digest(fs.readFileSync(path.join(dir,a.name)))}`,a.digest);});}
});
test("wrong original run/job, mutable/foreign/superseded release, forged signature/digest deny before transfer",async()=>{
 const mutations=[f=>f.inputs.run=8,f=>f.inputs.attempt=0,f=>f.inputs.sha="f".repeat(40),f=>f.run.run_attempt=2,f=>f.run.repository.id=1,f=>f.job.conclusion="failure",f=>f.job.steps[0].conclusion="failure",f=>f.jobs.total_count=2,f=>f.latest.immutable=false,f=>f.latest.author.login="owner",f=>f.ref.object.sha="e".repeat(40),f=>f.catalog.windows.signature=Buffer.alloc(256).toString("base64"),f=>f.files.set(1,Buffer.from("bad same asset")),f=>f.io.releases=()=>[f.latest,{...f.latest,id:5,tag_name:"v1.0.401"}],f=>{let called=0;f.io.latest=()=>++called===1?structuredClone(f.latest):{...f.latest,id:5};}];
 for(const mutate of mutations){const f=fixture();mutate(f);if(f.catalog.windows.signature===Buffer.alloc(256).toString("base64"))f.updateCatalog();await isolated(dir=>assert.rejects(acquire(f.inputs,f.io,dir),undefined,mutate.toString()));}
});

function retryFixture(){
 const f=fixture(),success=structuredClone(f.job);f.inputs.attempt=2;
 f.job.conclusion="failure";f.job.steps[0].conclusion="failure";f.job.steps[1].conclusion="skipped";
 f.attemptRuns.set(2,timedRun(f.run,2));
 const retry=timedJob(success,2,101);f.attemptJobs.set(2,{total_count:1,jobs:[retry]});return {f,retry,success};
}
test("protected publish retry preserves original signed producer and later mirror-only retry",async()=>{
 for(const reuse of [false,true]){const {f,retry}=retryFixture();f.inputs.attempt=3;f.attemptRuns.set(3,timedRun(f.run,3));f.attemptJobs.set(3,reuse?{total_count:1,jobs:[structuredClone(retry)]}:{total_count:0,jobs:[]});await isolated(async dir=>{assert.equal((await acquire(f.inputs,f.io,dir)).build,301);assert.deepEqual(f.downloads,[3,4,1,2]);});}
 const {f}=retryFixture();await isolated(dir=>assert.doesNotReject(acquire(f.inputs,f.io,dir)));
});
test("refuse ambiguous or unauthenticated retry publication before any asset download",async()=>{
 const mutations=[({f})=>f.attemptRuns.get(2).head_sha="f".repeat(40),({f})=>f.attemptRuns.get(2).event="workflow_dispatch",({f})=>f.attemptRuns.get(2).id=8,({retry})=>retry.run_attempt=1,({retry})=>retry.run_id=9,({retry})=>retry.head_sha="e".repeat(40),({retry})=>retry.id=100,({retry})=>retry.steps.shift(),({retry})=>retry.steps[0].status="in_progress",({retry})=>retry.steps[0].conclusion="failure",({retry})=>retry.steps[1].conclusion="failure",({f})=>f.attemptJobs.get(2).total_count=2,({f,retry})=>{f.attemptJobs.get(2).jobs.push({...retry,id:102});f.attemptJobs.get(2).total_count=2;},({f,success})=>Object.assign(f.job,success),({f})=>f.job.steps[1].conclusion="success",({f,retry})=>{f.inputs.attempt=3;f.attemptRuns.set(3,timedRun(f.run,3));f.attemptJobs.set(3,{total_count:1,jobs:[{...retry,id:102}]});},({f,retry})=>{f.inputs.attempt=3;f.attemptRuns.set(3,timedRun(f.run,3));f.attemptJobs.set(3,{total_count:1,jobs:[{...retry,id:102,run_attempt:3}]});}];
 for(const mutate of mutations){const x=retryFixture();mutate(x);await isolated(dir=>assert.rejects(acquire(x.f.inputs,x.f.io,dir),undefined,mutate.toString()));assert.deepEqual(x.f.downloads,[]);}
});

test("GitHub copied successful publication has fresh record ID but exact pre-attempt execution",async()=>{
 const f=fixture();f.inputs.attempt=2;f.attemptRuns.set(2,timedRun(f.run,2));
 const copied={...structuredClone(f.job),id:102,run_attempt:2,created_at:at(2,5)};
 f.attemptJobs.set(2,{total_count:1,jobs:[copied]});
 await isolated(async dir=>{assert.equal((await acquire(f.inputs,f.io,dir)).build,301);assert.deepEqual(f.downloads,[3,4,1,2]);});
});
test("reject altered copy, boundary overlap and a real second execution",async()=>{
 const mutate=[
   c=>c.runner_id++,
   c=>c.completed_at=at(1,51),
   c=>c.steps[0].number=9,
   c=>c.steps[0].started_at=at(1,12),
   c=>c.steps.push({...c.steps[0],number:9}),
   c=>c.steps[0].conclusion="failure",
   c=>c.created_at=at(1,5),
   c=>c.completed_at=at(2,11),
   (c,f)=>Object.assign(c,timedJob(f.job,2,102)),
 ];
 for(const change of mutate){
   const f=fixture();f.inputs.attempt=2;f.attemptRuns.set(2,timedRun(f.run,2));
   const copied={...structuredClone(f.job),id:102,run_attempt:2,created_at:at(2,5)};change(copied,f);
   f.attemptJobs.set(2,{total_count:1,jobs:[copied]});
   await isolated(dir=>assert.rejects(acquire(f.inputs,f.io,dir),undefined,change.toString()));assert.deepEqual(f.downloads,[]);
 }
});