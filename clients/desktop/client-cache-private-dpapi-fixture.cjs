"use strict";
// Test-only, actual DPAPI provider passed by the existing hosted no-window smoke.
// This is NOT a native persistence adapter, a production path or a real live
// server receipt. Linux actual PG content provenance is a separate CI fixture.
const assert=require("node:assert/strict"),path=require("node:path"),{createHash}=require("node:crypto");
const {vaultFileSystem}=require("./client-cache-store.cjs");
const {PURPOSE,MAX_ENVELOPE,encodeSnapshot,decodeSnapshot,snapshotKey,privateProof,sealPrivateRecord,openPrivateRecord,encodePrivateEnvelope,decodePrivateEnvelope,wipePrivateRecord}=require("./client-cache-private-draft.cjs");
const MESSAGE_FIXTURE_DIR="private-message-payload-fixture-v1",DOCUMENT_FIXTURE_DIR="private-document-payload-fixture-v1",PRIVATE_FIXTURE_DIR="private-task-payload-fixture-v1",PRIVATE_FILE="snapshot.bin",PREFIX="phara-cache-dpapi-fixture-";
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const now=1_800_000_000_000,point={bootId:id(99),wallMs:now,monoMs:1000};
// Exact deterministic vector used in Go TestPrivateTaskSnapshotCanonicalFixture.
// The real Go task receipt's live proof is NOT transported between CI jobs.
function privateTaskVector(codec){
 const value={schema:1,target:{kind:"task",spaceId:11,taskId:12,version:4},title:"<Title & 🔒>",text:"text \"quote\" \\ slash\nnext\tline"};
 const raw=encodeSnapshot(codec,value),canonical=Buffer.from('{"schema":1,"target":{"kind":"task","spaceId":11,"taskId":12,"version":4},"title":"<Title & 🔒>","text":"text \\"quote\\" \\\\ slash\\nnext\\tline"}',"utf8");
 assert.ok(raw&&raw.equals(canonical),"exact shared task canonical vector");
 const key=snapshotKey(codec,{scope:{origin:"https://private-task-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3},tabId:id(3),target:value.target});assert.ok(key);
 const proof={purpose:PURPOSE,status:"authorized",key,sessionBinding:id(5),sessionEpoch:3,authorityLineage:id(40),authorityEpoch:8,sessionExpiresAt:now+60_000,receiptExpiresAt:now+30_000,payloadDigest:createHash("sha256").update(raw).digest("hex")};
 return {value,raw,key,proof};
}
function syntheticCurrentProof(codec,key,proof){const current=privateProof(codec,proof,key,point);if(!current)throw Error("synthetic private authority denied");return current;}
function hosted(){return process.platform==="win32"&&!!process.versions.electron&&process.env.GITHUB_ACTIONS==="true"&&process.env.RUNNER_ENVIRONMENT==="github-hosted"&&process.env.RUNNER_OS==="Windows";}
const samePath=(a,b)=>a.toLowerCase()===b.toLowerCase();
const regular=s=>s.isFile()&&!s.isSymbolicLink()&&s.nlink===1n&&s.ino>0n&&s.dev>=0n;
const identity=(a,b)=>a.dev===b.dev&&a.ino===b.ino;
async function directoryIdentity(fs,dir){
 assert.ok(samePath(await fs.realpath(dir),dir));let first;
 for(let current=dir;;){const s=await fs.lstat(current,{bigint:true});assert.ok(s.isDirectory()&&!s.isSymbolicLink());if(!first){assert.ok(s.dev>=0n&&s.ino>0n);first=s;}const parent=path.dirname(current);if(parent===current)break;current=parent;}
 assert.ok(identity(first,await fs.lstat(dir,{bigint:true})));return first;
}
async function verifiedDirectory(fs,base,kind="task"){assert.ok(["task","document","message"].includes(kind));
 assert.ok(hosted(),"actual hosted Windows DPAPI fixture only");const root=process.env.RUNNER_TEMP;assert.ok(root&&path.isAbsolute(root)&&!root.startsWith("\\\\"));
 assert.ok(path.isAbsolute(base)&&samePath(path.resolve(base),base)&&path.basename(base).startsWith(PREFIX)&&samePath(path.dirname(base),await fs.realpath(root))&&samePath(await fs.realpath(base),base));
 const dir=path.join(base,kind==="message"?MESSAGE_FIXTURE_DIR:kind==="document"?DOCUMENT_FIXTURE_DIR:PRIVATE_FIXTURE_DIR);return {dir,info:await directoryIdentity(fs,dir),file:path.join(dir,PRIVATE_FILE)};
}
async function checkDirectory(fs,owner){assert.ok(identity(owner.info,await directoryIdentity(fs,owner.dir)));}
async function infoFile(fs,file){const info=await fs.lstat(file,{bigint:true});assert.ok(regular(info)&&info.size>0n&&info.size<=BigInt(MAX_ENVELOPE));return info;}
async function readOwned(fs,owner){
 await checkDirectory(fs,owner);const pre=await infoFile(fs,owner.file),h=await fs.open(owner.file,"r");try{
 const opened=await h.stat({bigint:true});assert.ok(regular(opened)&&identity(pre,opened)&&pre.size===opened.size);const bytes=Buffer.alloc(Number(pre.size));let pos=0;while(pos<bytes.length){const {bytesRead}=await h.read(bytes,pos,bytes.length-pos,pos);assert.ok(bytesRead>0);pos+=bytesRead;}const after=await infoFile(fs,owner.file),end=await h.stat({bigint:true});assert.ok(identity(pre,after)&&identity(pre,end)&&pre.size===end.size&&pre.size===after.size&&pre.mtimeMs===after.mtimeMs&&pre.mtimeMs===end.mtimeMs);await checkDirectory(fs,owner);return {bytes,info:after};
 }finally{await h.close();}
}
async function writeOwned(fs,owner,bytes){
 assert.ok(Buffer.isBuffer(bytes)&&bytes.length>0&&bytes.length<=MAX_ENVELOPE);await checkDirectory(fs,owner);assert.deepEqual(await fs.readdir(owner.dir),[]);const h=await fs.open(owner.file,"wx",0o600);let first;try{await h.writeFile(bytes);await h.sync();first=await h.stat({bigint:true});assert.ok(regular(first)&&first.size===BigInt(bytes.length));}finally{await h.close();}await checkDirectory(fs,owner);assert.ok(identity(first,await infoFile(fs,owner.file)));return first;
}
async function tamperOwned(fs,owner,prior,bytes){
 await checkDirectory(fs,owner);const pre=await infoFile(fs,owner.file);assert.ok(identity(pre,prior)&&pre.size===BigInt(bytes.length));const h=await fs.open(owner.file,"r+");try{const opened=await h.stat({bigint:true});assert.ok(regular(opened)&&identity(pre,opened));let pos=0;while(pos<bytes.length){const {bytesWritten}=await h.write(bytes,pos,bytes.length-pos,pos);assert.ok(bytesWritten>0);pos+=bytesWritten;}await h.sync();}finally{await h.close();}await checkDirectory(fs,owner);assert.ok(identity(pre,await infoFile(fs,owner.file)));
}
async function purgeOwned(fs,owner,prior){await checkDirectory(fs,owner);const current=await infoFile(fs,owner.file);assert.ok(identity(prior,current));await fs.unlink(owner.file);await checkDirectory(fs,owner);assert.deepEqual(await fs.readdir(owner.dir),[]);}
async function runPrivateTaskPersistenceFixture(base,mode,codec,provider){
 assert.ok(hosted()&&(mode==="write"||mode==="read"));const fs=vaultFileSystem(),owner=await verifiedDirectory(fs,base),vector=privateTaskVector(codec);let record,opened,ownedInfo;
 let calls=0;const verify=(p=vector.proof)=>{calls++;return syntheticCurrentProof(codec,vector.key,p);};
 try{
  const first=verify();if(mode==="write"){
   record=await sealPrivateRecord(vector.raw,first,provider);const encrypted=encodePrivateEnvelope(record);ownedInfo=await writeOwned(fs,owner,encrypted);
   const last=verify();assert.deepEqual(first,last);assert.equal(calls,2);const disk=await readOwned(fs,owner);assert.ok(identity(ownedInfo,disk.info));assert.ok(disk.bytes.equals(encrypted));assert.ok(!disk.bytes.includes(Buffer.from(vector.value.title))&&!disk.bytes.includes(Buffer.from(vector.value.text))&&!disk.bytes.includes(Buffer.from(vector.key.scope.origin))&&!disk.bytes.includes(Buffer.from(vector.proof.payloadDigest)));console.log("private-task-dpapi=PASS-write (synthetic authority)");
  }else{
   const disk=await readOwned(fs,owner);ownedInfo=disk.info;record=decodePrivateEnvelope(codec,disk.bytes);assert.ok(record);opened=await openPrivateRecord(record,first,provider);
   const restored=decodeSnapshot(codec,opened);assert.deepEqual(first,verify());assert.equal(calls,2);assert.deepEqual(restored,vector.value);opened.fill(0);opened=undefined;
   // Distinct content purpose, wrong exact scope and expired evidence deny
   // before decrypt. New valid lineage at same epoch cannot authenticate AAD.
   assert.throws(()=>verify({status:"authorized",metadataDigest:vector.proof.payloadDigest}));
   assert.throws(()=>verify({...vector.proof,key:{...vector.key,scope:{...vector.key.scope,accountId:8}}}));
   assert.throws(()=>verify({...vector.proof,receiptExpiresAt:now}));
   await assert.rejects(openPrivateRecord(record,verify({...vector.proof,authorityLineage:id(41)}),provider));
   const changed=decodePrivateEnvelope(codec,disk.bytes);assert.ok(changed);try{changed.tag[0]^=1;await tamperOwned(fs,owner,ownedInfo,encodePrivateEnvelope(changed));}finally{wipePrivateRecord(changed);}
   const altered=await readOwned(fs,owner),bad=decodePrivateEnvelope(codec,altered.bytes);assert.ok(bad);try{await assert.rejects(openPrivateRecord(bad,verify(),provider));}finally{wipePrivateRecord(bad);}
   await purgeOwned(fs,owner,ownedInfo);ownedInfo=undefined;console.log("private-task-dpapi=PASS-read (synthetic authority; tamper and purge)");
  }
 }catch(e){if(ownedInfo)await purgeOwned(fs,owner,ownedInfo).catch(()=>{});throw e;}finally{vector.raw.fill(0);opened?.fill(0);wipePrivateRecord(record);}
}
async function createHostedPrivateTaskFileFixture(base){return createHostedPrivateFileFixture(base,"task");}
async function createHostedPrivateMessageFileFixture(base){return createHostedPrivateFileFixture(base,"message");}
async function createHostedPrivateDocumentFileFixture(base){return createHostedPrivateFileFixture(base,"document");}
async function createHostedPrivateFileFixture(base,kind){
 const fs=vaultFileSystem(),owner=await verifiedDirectory(fs,base,kind);let known;
 return {async write(bytes){known=await writeOwned(fs,owner,bytes);},async read(){const result=await readOwned(fs,owner);known=result.info;return result.bytes;},async purge(){await checkDirectory(fs,owner);const names=await fs.readdir(owner.dir);if(!names.length){known=undefined;return;}assert.deepEqual(names,[PRIVATE_FILE]);const current=await infoFile(fs,owner.file);if(known)assert.ok(identity(known,current));await purgeOwned(fs,owner,current);known=undefined;}};
}
module.exports={PRIVATE_FIXTURE_DIR,DOCUMENT_FIXTURE_DIR,MESSAGE_FIXTURE_DIR,createHostedPrivateMessageFileFixture,createHostedPrivateDocumentFileFixture,privateTaskVector,syntheticCurrentProof,runPrivateTaskPersistenceFixture,createHostedPrivateTaskFileFixture};
