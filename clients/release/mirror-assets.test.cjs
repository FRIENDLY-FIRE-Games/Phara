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
function fixture(){
 const inputs={repo,repoId:"1480755663",sha,build:301,version:"1.0.301",run:7,runNumber:3,attempt:1,key,mode:"0",cert},files=new Map(),assets=[],catalog={},sums=[],downloads=[];
 const add=(name,bytes)=>{const a={id:assets.length+1,name,size:bytes.length,state:"uploaded",digest:`sha256:${digest(bytes)}`};assets.push(a);files.set(a.id,bytes);};
 for(const [platform,name] of [["windows","Phara-Setup.exe"],["android","Phara.apk"]]){const bytes=Buffer.from(`synthetic ${platform}`),r={platform,version:tag.slice(1),build:301,size:bytes.length,sha256:digest(bytes)};r.signature=sign("sha256",Buffer.from(signedPayload(r)),privateKey).toString("base64");catalog[platform]=r;add(name,bytes);sums.push(`${r.sha256}  ${name}`);}
 const updateCatalog=()=>{const bytes=Buffer.from(JSON.stringify(catalog)+"\n"),s=Buffer.from([...sums,`${digest(bytes)}  latest.json`].join("\n")+"\n");for(const [name,value] of [["latest.json",bytes],["SHA256SUMS",s]]){const a=assets.find(x=>x.name===name);if(!a)add(name,value);else{a.size=value.length;a.digest=`sha256:${digest(value)}`;files.set(a.id,value);}}};updateCatalog();
 const latest={id:4,tag_name:tag,draft:false,prerelease:false,immutable:true,name:"Phara 1.0.301",author:{login:"github-actions[bot]"},published_at:"2026-12-30T00:00:00Z",body:notes(sha,"0",key,cert),assets};
 const ref={ref:`refs/tags/${tag}`,object:{type:"commit",sha}},run={id:7,head_sha:sha,head_branch:"main",head_repository:{full_name:repo,id:1480755663},repository:{full_name:repo,id:1480755663},path:".github/workflows/native-release-workflow.yml",event:"workflow_run",run_number:3,run_attempt:1,status:"completed",conclusion:"failure"};
 const job={name:"publish",run_id:7,head_sha:sha,status:"completed",conclusion:"success",steps:[{name:"Sign release manifest and publish GitHub Release",conclusion:"success"}]},jobs={total_count:1,jobs:[job]};
 const io={publicRepo:()=>true,head:()=>sha,run:a=>{assert.equal(a,1);return run;},jobs:a=>{assert.equal(a,1);return jobs;},latest:()=>structuredClone(latest),releases:()=>[structuredClone(latest)],tag:()=>ref,download:(id,file)=>{downloads.push(id);fs.writeFileSync(file,files.get(id),{flag:"wx"});}};
 return {inputs,io,latest,ref,run,job,jobs,files,assets,downloads,catalog,updateCatalog};
}
async function isolated(fn){const parent=path.resolve(os.tmpdir()),dir=fs.mkdtempSync(path.join(parent,"phara-mirror-fixture-"));try{return await fn(path.join(dir,"release"));}finally{assert.equal(path.dirname(path.resolve(dir)),parent);assert.ok(path.basename(dir).startsWith("phara-mirror-fixture-"));fs.rmSync(dir,{recursive:true,force:true});}}
test("same immutable assets verify on initial and later mirror-only retry, original failed run publication still exact",async()=>{
 for(const attempt of [1,2]){const f=fixture();f.inputs.attempt=attempt;await isolated(async dir=>{const source=await acquire(f.inputs,f.io,dir);assert.equal(source.build,301);assert.deepEqual(f.downloads,[3,4,1,2]);for(const a of f.assets)assert.equal(`sha256:${digest(fs.readFileSync(path.join(dir,a.name)))}`,a.digest);});}
});
test("wrong original run/job, mutable/foreign/superseded release, forged signature/digest deny before transfer",async()=>{
 const mutations=[f=>f.inputs.run=8,f=>f.inputs.attempt=0,f=>f.inputs.sha="f".repeat(40),f=>f.run.run_attempt=2,f=>f.run.repository.id=1,f=>f.job.conclusion="failure",f=>f.job.steps[0].conclusion="failure",f=>f.jobs.total_count=2,f=>f.latest.immutable=false,f=>f.latest.author.login="owner",f=>f.ref.object.sha="e".repeat(40),f=>f.catalog.windows.signature=Buffer.alloc(256).toString("base64"),f=>f.files.set(1,Buffer.from("bad same asset")),f=>f.io.releases=()=>[f.latest,{...f.latest,id:5,tag_name:"v1.0.401"}],f=>{let called=0;f.io.latest=()=>++called===1?structuredClone(f.latest):{...f.latest,id:5};}];
 for(const mutate of mutations){const f=fixture();mutate(f);if(f.catalog.windows.signature===Buffer.alloc(256).toString("base64"))f.updateCatalog();await isolated(dir=>assert.rejects(acquire(f.inputs,f.io,dir),undefined,mutate.toString()));}
});
