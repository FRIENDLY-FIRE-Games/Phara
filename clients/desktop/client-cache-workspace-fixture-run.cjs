"use strict";
// Invoked only by the fresh synthetic Go PG/TLS fixture, no real app data/device.
const assert=require("node:assert/strict"),fs=require("node:fs/promises"),path=require("node:path"),os=require("node:os");
const {createCipheriv,createDecipheriv,randomBytes}=require("node:crypto");
const codec=require("../../web/src/client-cache-domain.ts");
const {createWindowsUIRestorationHost}=require("./client-cache-host.cjs");
const {windowsSafeStorageProtector,DIRECTORY}=require("./client-cache-store.cjs");
const {createWorkspaceFixtureVerifier}=require("./client-cache-workspace-fixture.cjs");
async function main(){
 let input="";for await(const chunk of process.stdin){input+=chunk;if(input.length>2048)throw Error("fixture-input");}const {origin,cookie,profileId,tabId}=JSON.parse(input);assert.ok(/^https:\/\/127\.0\.0\.1:[1-9]\d{3,4}$/.test(origin));
 const base=await fs.mkdtemp(path.join(await fs.realpath(os.tmpdir()),"phara-cache-tls-fixture-")),directory=path.join(base,DIRECTORY);await fs.mkdir(directory);
 try{
 const secret=randomBytes(32),protector=windowsSafeStorageProtector({isAsyncEncryptionAvailable:async()=>true,encryptStringAsync:async value=>{const iv=randomBytes(12),c=createCipheriv("aes-256-gcm",secret,iv),encrypted=Buffer.concat([c.update(value),c.final()]);return Buffer.concat([iv,c.getAuthTag(),encrypted]);},decryptStringAsync:async blob=>{const d=createDecipheriv("aes-256-gcm",secret,blob.subarray(0,12));d.setAuthTag(blob.subarray(12,28));return {result:Buffer.concat([d.update(blob.subarray(28)),d.final()]).toString(),shouldReEncrypt:false};}},"win32");
 const metadata={schema:1,type:"workspace",view:"tasks",spaceId:1,tasks:{layout:"board",cardId:1}},subject={kind:"workspace-ui",spaceId:1};
 const server={id:profileId,origin,profileId},tab={id:tabId},frame={processId:17,routingId:19,url:origin+"/?space=1"},contents={mainFrame:frame,isDestroyed:()=>false};
 const entry={server,tab,documentGeneration:1,context:{signedIn:true,accountId:4,spaceId:1},view:{webContents:contents}},event={sender:contents,senderFrame:frame},registry={get:id=>id===server.id?server:undefined,tab:(s,id)=>s===server&&id===tab.id?tab:undefined};
 const session={cookies:{get:async()=>[{secure:true,httpOnly:true,hostOnly:true,path:"/",value:cookie}]}},verifyLive=createWorkspaceFixtureVerifier({enabled:true,codec,origin});assert.ok(verifyLive);
 const make=()=>createWindowsUIRestorationHost({enabled:true,platform:"win32",codec,protector,directory,readContext:()=>({entry,registry,activeEntry:entry,available:true,validated:true,session,epoch:1,selectionGeneration:1,workspaceView:"tasks",subject,metadata}),verifyLive});
 const host=make();assert.equal(await host.invoke(event,"remember"),true);assert.deepEqual(await make().invoke(event,"restore"),codec.validateUIRestoration(metadata));
 frame.url=origin+"/?space=1&task=2";assert.equal(await host.invoke(event,"restore"),undefined);frame.url=origin+"/?space=1";
 // Server fixture revokes/rejoins after the first read proof, before second.
 assert.equal(await host.invoke(event,"restore"),undefined);assert.deepEqual(await fs.readdir(directory),[]);
 process.stdout.write("proof-bridge-fixture: PASS\n");
 }finally{assert.ok(path.basename(base).startsWith("phara-cache-tls-fixture-"));assert.equal(path.dirname(base).toLowerCase(),(await fs.realpath(os.tmpdir())).toLowerCase());await fs.rm(base,{recursive:true,force:true});}
}
main().catch(()=>{process.stderr.write("proof-bridge-fixture: FAIL (redacted)\n");process.exitCode=1;});
