"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),fs=require("node:fs"),path=require("node:path"),os=require("node:os"),{generateKeyPairSync,randomUUID}=require("node:crypto"),{spawnSync}=require("node:child_process");
const C=require("./client-cache-cold-packaged-contract.cjs");
function manifest(){
 const d=(name,size=1)=>({name,size,sha256:C.hash(Buffer.from(name))}),exe=d(C.EXE,1000000),archive=d("app.asar"),runtime=[exe,{...archive,name:"resources/app.asar"}];
 return {schema:1,purpose:C.PURPOSE,nonce:randomUUID(),appId:C.APP_ID,product:C.PRODUCT,electron:C.VERSION,installer:d(C.INSTALLER,1000000),exe,archive,entries:C.ENTRIES.map(n=>d(n)),runtime};
}
test("ephemeral manifest signature binds exact installer exe ASAR members runtime tree and nonce",()=>{
 const value=manifest(),pair=generateKeyPairSync("ed25519"),pub=pair.publicKey.export({format:"der",type:"spki"}).toString("base64"),envelope=C.signManifest(value,pair.privateKey);
 assert.deepEqual(C.verifyManifest(envelope.raw,envelope.signature,pub,value.nonce),value);
 const altered=Buffer.from(envelope.raw);altered[altered.length-2]^=1;assert.throws(()=>C.verifyManifest(altered,envelope.signature,pub,value.nonce));
 const signature=Buffer.from(envelope.signature);signature[0]^=1;assert.throws(()=>C.verifyManifest(envelope.raw,signature,pub,value.nonce));
 assert.throws(()=>C.verifyManifest(envelope.raw,envelope.signature,pub,randomUUID()));
 const other=generateKeyPairSync("ed25519");assert.throws(()=>C.verifyManifest(envelope.raw,envelope.signature,other.publicKey.export({format:"der",type:"spki"}).toString("base64"),value.nonce));
 for(const invalid of [{...value,entries:value.entries.slice(1)},{...value,runtime:value.runtime.slice().reverse()},{...value,runtime:[...value.runtime,{name:"../outside",size:1,sha256:"a".repeat(64)}]},{...value,appId:"games.friendlyfire.phara"},{...value,archive:{...value.archive,sha256:"a".repeat(64)}}])assert.throws(()=>C.signManifest(invalid,pair.privateKey));
});
test("physical file and exact runtime-tree integrity detect tampering and extra files",async t=>{
 const root=await fs.promises.realpath(os.tmpdir()),base=await fs.promises.mkdtemp(path.join(root,"phara-cold-artifact-test-"));
 t.after(async()=>{assert.equal(path.dirname(await fs.promises.realpath(base)).toLowerCase(),root.toLowerCase());assert.ok(path.basename(base).startsWith("phara-cold-artifact-test-"));await fs.promises.rm(base,{recursive:true,force:true});});
 await fs.promises.mkdir(path.join(base,"resources"));const exe=path.join(base,C.EXE),archive=path.join(base,"resources","app.asar");
 await fs.promises.writeFile(exe,"synthetic exe");await fs.promises.writeFile(archive,"synthetic archive");
 const baseline=await C.runtimeTree(fs,base);assert.equal(baseline.length,2);
 assert.equal((await C.physicalFile(fs,exe,100)).sha256,C.hash(Buffer.from("synthetic exe")));
 await fs.promises.writeFile(archive,"modified archive");assert.notDeepEqual(await C.runtimeTree(fs,base),baseline);
 await fs.promises.writeFile(archive,"synthetic archive");
 await fs.promises.writeFile(path.join(base,"Uninstall "+C.PRODUCT+".exe"),"fixture uninstall");assert.deepEqual(await C.runtimeTree(fs,base,{installed:true}),baseline);
 await fs.promises.writeFile(path.join(base,"unexpected.dll"),"extra");assert.notDeepEqual(await C.runtimeTree(fs,base,{installed:true}),baseline);
});
test("ordinary package explicit allowlist excludes every fixture entry and nonhosted launcher refuses",()=>{
 assert.doesNotThrow(()=>C.assertOrdinaryPackageExclusion(require("./package.json")));
 assert.throws(()=>C.assertOrdinaryPackageExclusion({build:{files:["main.cjs","client-cache-cold-packaged-main.cjs"]}}));
 assert.throws(()=>C.assertOrdinaryPackageExclusion({build:{files:["*.cjs"]}}));
 assert.equal(C.packageMetadata().main,"client-cache-cold-packaged-main.cjs");assert.notEqual(C.APP_ID,require("./package.json").build.appId);
 const child=spawnSync(process.execPath,[path.join(__dirname,"client-cache-cold-packaged-run.cjs")],{env:{...process.env,GITHUB_ACTIONS:"false"},encoding:"utf8",timeout:5000});
 assert.notEqual(child.status,0);assert.match(child.stderr,/hosted-only disposable Windows fixture/);
});
