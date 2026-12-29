"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os");
const {randomBytes,createCipheriv,createDecipheriv,createHash}=require("node:crypto");
const codec=require("../../web/src/client-cache-domain.ts"); // Node 24 shared exact structural DTO codec, not a second schema
const {WindowsUIRestorationStore,windowsSafeStorageProtector,vaultFileSystem,pathDiagnostic,DIRECTORY,FILE,MAX_RECORDS,MAX_ENVELOPE,MAX_AGE}=require("./client-cache-store.cjs");
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope={origin:"https://vault-fixture.invalid:8443",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3};
const key=(spaceId=11,s=scope)=>({scope:s,tabId:id(3),subject:{kind:"workspace-ui",spaceId}});
const view=(spaceId=11,cardId=987654321)=>({schema:1,type:"workspace",view:"tasks",spaceId,tasks:{layout:"board",cardId},scroll:{anchorId:cardId,offset:12}});
const now=1_800_000_000_000,point=(delta=0)=>({bootId:id(50),wallMs:now+delta,monoMs:100_000+delta});
function evidence(k=key(),v=view(k.subject.spaceId??11)){return {key:k,bindingId:id(4),sessionBinding:id(5),sessionEpoch:k.scope.authGeneration,permissionEpoch:9,permissionLineage:id(60),sessionExpiresAt:now+3*MAX_AGE,receiptExpiresAt:now+3*MAX_AGE,previouslyAuthorized:true,metadataDigest:createHash("sha256").update(codec.encodeUIRestoration(v)).digest("hex"),liveAuthorization:point(0),clock:point(1000)};}
// Synthetic OS protector substitute, ephemeral AES key only. Never actual DPAPI/app storage.
function fakeSafeStorage(){const secret=randomBytes(32);let enabled=true;return {setEnabled(value){enabled=value;},isAsyncEncryptionAvailable:async()=>enabled,async encryptStringAsync(text){const n=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,n),b=Buffer.concat([c.update(text,"utf8"),c.final()]);return Buffer.concat([n,c.getAuthTag(),b]);},async decryptStringAsync(blob){const d=createDecipheriv("aes-256-gcm",secret,blob.subarray(0,12));d.setAuthTag(blob.subarray(12,28));return {result:Buffer.concat([d.update(blob.subarray(28)),d.final()]).toString("utf8"),shouldReEncrypt:false};}};}
async function fixture(t){const tempRoot=await fs.realpath(os.tmpdir()),base=await fs.mkdtemp(path.join(tempRoot,"phara-ui-vault-fixture-")),directory=path.join(base,DIRECTORY);await fs.mkdir(directory,{mode:0o700});t.after(async()=>{const resolved=path.resolve(base),temp=path.resolve(tempRoot);assert.ok(path.relative(temp,resolved).startsWith("phara-ui-vault-fixture-"));assert.equal(path.dirname(resolved).toLowerCase(),temp.toLowerCase());await fs.rm(resolved,{recursive:true,force:true});});const safe=fakeSafeStorage(),protector=windowsSafeStorageProtector(safe,"win32"),state={value:evidence()},create=(authority=()=>state.value)=>new WindowsUIRestorationStore({directory,protector,codec,authority});return {base,directory,file:path.join(directory,FILE),safe,protector,state,create,store:create()};}
const visible=async(store,k)=>{const v=await store.read(k);return v?.tasks?.cardId;};
test("wrapped encrypted UI-only record persists across adapter restart with exact live verified binding",async t=>{
 const f=await fixture(t),k=key();assert.equal(await f.store.write(k,view()),true);const disk=await fs.readFile(f.file);assert.ok(disk.length<MAX_ENVELOPE);const text=disk.toString("utf8");assert.ok(!text.includes(scope.origin));assert.ok(!text.includes(scope.serverInstance));assert.ok(!text.includes('"cardId"'));assert.ok(!text.includes('"workspace"'));assert.deepEqual(Object.keys(JSON.parse(text)).sort(),["ciphertext","nonce","schema","tag","wrapped"]);
 assert.equal(await visible(f.create(),k),987654321);assert.equal(await f.store.write(k,view(11,99999)),false);f.state.value=evidence(k,view(11,12345));assert.equal(await f.store.write(k,view(11,12345)),true);const next=await fs.readFile(f.file);assert.notDeepEqual(next,disk);assert.notEqual(JSON.parse(text).wrapped,JSON.parse(next).wrapped);assert.equal(await visible(f.create(),k),12345);assert.deepEqual(await fs.readdir(f.directory),[FILE]);
 assert.equal(await f.store.write(k,{...view(),message:"private payload"}),false);assert.equal(await f.store.write(k,view(12)),false);assert.equal(await visible(f.store,k),12345);
});
test("foreign exact origin/port/server/profile/platform/account/generation, session and permission cannot decrypt/read or overwrite",async t=>{
 const f=await fixture(t),original=key();assert.ok(await f.store.write(original,view()));const disk=await fs.readFile(f.file);
 for(const other of [{...scope,origin:"https://vault-fixture.invalid:9443"},{...scope,serverInstance:id(8)},{...scope,profile:{...scope.profile,id:id(8)}},{...scope,profile:{platform:"android",id:id(2)}},{...scope,accountId:8},{...scope,authGeneration:4}]){const k=key(11,other);f.state.value=evidence(k);assert.equal(await f.store.read(k),undefined);assert.equal(await f.store.write(k,view()),false);assert.deepEqual(await fs.readFile(f.file),disk);}
 for(const changed of [{sessionBinding:id(8)},{permissionEpoch:10},{sessionEpoch:7},{sessionExpiresAt:now+MAX_AGE},{previouslyAuthorized:false},{metadataDigest:"a".repeat(64)}]){f.state.value={...evidence(),...changed};assert.equal(await f.store.read(original),undefined);}
 f.state.value=evidence();const otherTab={...original,tabId:id(99)};f.state.value=evidence(otherTab);assert.equal(await f.store.read(otherTab),undefined);f.state.value=evidence();assert.equal(await visible(f.store,original),987654321);
});
test("no live auth, expired scope/record, rollback or unavailable Windows protector fails closed",async t=>{
 const f=await fixture(t),k=key();f.state.value={...evidence(),liveAuthorization:undefined};assert.equal(await f.store.write(k,view()),false);assert.deepEqual(await fs.readdir(f.directory),[]);
 f.state.value=evidence();assert.ok(await f.store.write(k,view()));for(const changed of [{clock:point(60_000)},{clock:point(-1)},{clock:{...point(1000),bootId:id(99)}},{clock:{...point(1000),wallMs:now+20_000}},{sessionExpiresAt:now+999}]){f.state.value={...evidence(),...changed};assert.equal(await f.store.read(k),undefined);}
 // Fresh live auth cannot renew the already-expired persisted record; no offline grant path.
 f.state.value={...evidence(),liveAuthorization:point(MAX_AGE+1000),clock:point(MAX_AGE+2000)};assert.equal(await f.store.read(k),undefined);
 f.state.value=evidence();f.safe.setEnabled(false);assert.equal(await f.store.read(k),undefined);assert.equal(await f.store.write(k,view()),false);assert.equal(await windowsSafeStorageProtector(f.safe,"linux").available(),false);assert.ok(await f.store.purge());assert.deepEqual(await fs.readdir(f.directory),[]);
});
test("bounded latest-written record vault eviction and no content keys or oversized DTO",async t=>{
 const f=await fixture(t);for(let n=1;n<=MAX_RECORDS+1;n++){const k=key(n);f.state.value=evidence(k,view(n,n+100));assert.ok(await f.store.write(k,view(n,n+100)));}
 f.state.value=evidence(key(1));assert.equal(await f.store.read(key(1)),undefined);for(let n=2;n<=MAX_RECORDS+1;n++){const k=key(n);f.state.value=evidence(k,view(n,n+100));assert.equal(await visible(f.store,k),n+100);}
 const k=key(20);f.state.value=evidence(k);assert.equal(await f.store.write(k,{...view(20),tasks:{layout:"board",timeline:{expanded:Array.from({length:513},(_,i)=>i+1),origin:0,scale:0}}}),false);
 const content={...k,subject:{kind:"task-detail",spaceId:20,taskId:1}};f.state.value=evidence(content);assert.equal(await f.store.write(content,view(20)),false);assert.equal(await f.store.read(content),undefined);assert.ok((await fs.stat(f.file)).size<MAX_ENVELOPE);
});
test("corrupt/tampered/oversize envelope fails closed and cannot replace until explicit purge",async t=>{
 const f=await fixture(t),k=key();assert.ok(await f.store.write(k,view()));const disk=await fs.readFile(f.file);for(const field of ["tag","ciphertext","wrapped","nonce"]){const envelope=JSON.parse(disk.toString());const bytes=Buffer.from(envelope[field],"base64");bytes[0]^=1;envelope[field]=bytes.toString("base64");const bad=Buffer.from(JSON.stringify(envelope));await fs.writeFile(f.file,bad);assert.equal(await f.store.read(k),undefined);assert.equal(await f.store.write(k,view(11,111)),false);assert.deepEqual(await fs.readFile(f.file),bad);}
 await fs.writeFile(f.file,Buffer.alloc(MAX_ENVELOPE+1));assert.equal(await f.store.read(k),undefined);assert.equal(await f.store.write(k,view()),false);assert.ok(await f.store.purge());assert.deepEqual(await fs.readdir(f.directory),[]);assert.ok(await f.store.write(k,view()));
});
test("stale scope before/after atomic commit and queued purge never release or leave live record",async t=>{
 const f=await fixture(t),k=key();for(const at of [3,6]){let calls=0;f.state.value=evidence();const s=f.create(()=>{if(++calls===at)f.state.value={...f.state.value,bindingId:id(99)};return f.state.value;});assert.equal(await s.write(k,view()),false);assert.deepEqual(await fs.readdir(f.directory),[]);}
 f.state.value=evidence();assert.ok(await f.store.write(k,view()));let calls=0;const late=f.create(()=>{if(++calls===3)f.state.value={...f.state.value,permissionEpoch:10};return f.state.value;});assert.equal(await late.read(k),undefined);f.state.value=evidence();f.state.value=evidence(k,view(11,111));const pending=f.store.write(k,view(11,111)),purge=f.store.purge();assert.equal(await pending,false);assert.equal(await purge,true);assert.deepEqual(await fs.readdir(f.directory),[]);
});
test("exact directory and regular single-link file only; purge does not follow hardlink or unknown file",async t=>{
 const f=await fixture(t),k=key(),sentinel=path.join(f.base,"outside-sentinel.txt");await fs.writeFile(sentinel,"do not touch");await fs.link(sentinel,f.file);assert.equal(await f.store.read(k),undefined);assert.equal(await f.store.write(k,view()),false);assert.equal(await f.store.purge(),false);assert.equal(await fs.readFile(sentinel,"utf8"),"do not touch");await fs.unlink(f.file);
 assert.throws(()=>new WindowsUIRestorationStore({directory:path.join(f.base,"verified-installer-v1"),protector:f.protector,codec,authority:()=>f.state.value}));
 assert.ok(await f.store.write(k,view()));const orphan=path.join(f.directory,`.vault-${id(88)}.tmp`),unrelated=path.join(f.directory,"unrelated.bin");await fs.writeFile(orphan,Buffer.from("synthetic encrypted orphan"));await fs.writeFile(unrelated,"keep");assert.ok(await f.store.purge());assert.equal(await fs.readFile(unrelated,"utf8"),"keep");assert.deepEqual(await fs.readdir(f.directory),["unrelated.bin"]);
});

test("reparse/symlink directory cannot redirect encrypted cache or purge to another folder",async t=>{
 const f=await fixture(t),holder=path.join(f.base,"junction-holder"),target=path.join(f.base,"different-target"),link=path.join(holder,DIRECTORY);await fs.mkdir(holder);await fs.mkdir(target);
 try{await fs.symlink(target,link,process.platform==="win32"?"junction":"dir");}catch(e){if(["EPERM","EACCES","ENOSYS"].includes(e.code)){t.skip("synthetic junction unsupported");return;}throw e;}
 const store=new WindowsUIRestorationStore({directory:link,protector:f.protector,codec,authority:()=>f.state.value});assert.equal(await store.write(key(),view()),false);assert.equal(await store.read(key()),undefined);assert.equal(await store.purge(),false);assert.deepEqual(await fs.readdir(target),[]);
});
test("async provider only: missing/throwing provider and rotation requests fail closed without legacy fallback",async t=>{
 const f=await fixture(t),k=key();let deprecated=0;
 const oldOnly={isEncryptionAvailable(){deprecated++;return true;},encryptString(){deprecated++;return Buffer.alloc(40);},decryptString(){deprecated++;return "";}};
 const absent=windowsSafeStorageProtector(oldOnly,"win32");assert.equal(await absent.available(),false);await assert.rejects(absent.wrap(Buffer.alloc(32)));assert.equal(deprecated,0);
 const realAvailability=f.safe.isAsyncEncryptionAvailable;f.safe.isAsyncEncryptionAvailable=async()=>{throw Error("fixture provider unavailable");};assert.equal(await f.store.write(k,view()),false);assert.deepEqual(await fs.readdir(f.directory),[]);f.safe.isAsyncEncryptionAvailable=realAvailability;assert.ok(await f.store.write(k,view()));
 const decrypt=f.safe.decryptStringAsync;f.safe.decryptStringAsync=async(blob)=>({...await decrypt(blob),shouldReEncrypt:true});assert.equal(await f.store.read(k),undefined);assert.equal(await f.store.write(k,view()),false);f.safe.decryptStringAsync=decrypt;assert.equal(await visible(f.store,k),view().tasks.cardId);
});
test("revocation while async provider wraps key cannot commit a stale encrypted vault",async t=>{
 const f=await fixture(t),k=key();let enter,release;const entered=new Promise(r=>enter=r),hold=new Promise(r=>release=r),encrypt=f.safe.encryptStringAsync;
 f.safe.encryptStringAsync=async value=>{enter();await hold;return encrypt(value);};const pending=f.store.write(k,view());await entered;const purge=f.store.purge();release();assert.equal(await pending,false);assert.equal(await purge,true);assert.deepEqual(await fs.readdir(f.directory),[]);
});
test("Electron vault requires original-fs physical filesystem and never falls back to virtual ASAR fs",()=>{
 const calls=[],physical={promises:{native:true}};const load=name=>{calls.push(name);return physical;};assert.equal(vaultFileSystem({electron:"45.8.2"},load),physical.promises);assert.deepEqual(calls,["original-fs"]);calls.length=0;assert.equal(vaultFileSystem({},load),physical.promises);assert.deepEqual(calls,["node:fs"]);calls.length=0;assert.throws(()=>vaultFileSystem({electron:"45.8.2"},name=>{calls.push(name);throw Error("unavailable");}));assert.deepEqual(calls,["original-fs"]);
});
test("empty original physical directory accepted, missing directory and hostile path diagnostics fail closed",async t=>{
 const f=await fixture(t),k=key();const empty=await f.store._load({key:k});assert.deepEqual(empty.vault.records,[]);assert.equal(typeof empty.dir.ino,"bigint");assert.ok(empty.dir.ino>0n);await fs.rmdir(f.directory);await assert.rejects(f.store._load({key:k}),e=>{assert.equal(pathDiagnostic(e),"CACHE_DIR_REALPATH/ENOENT");return true;});assert.equal(await f.store.write(k,view()),false);await fs.mkdir(f.directory);assert.ok(await f.store.write(k,view()));assert.equal(pathDiagnostic(Object.assign(Error("private path"),{code:"secret-file-name"})),"redacted");
});