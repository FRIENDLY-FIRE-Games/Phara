"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),fs=require("node:fs"),path=require("node:path"),crypto=require("node:crypto");
const {createPersonalPageBroker,capturePersonalPage,purgePersonalPage}=require("./workspace-personal-page-cache-broker.cjs");
const uid=n=>["00000000-0000-4000-8000",String(n).padStart(12,"0")].join("-"),origin="https://fixture.invalid",scope=uid(1),profileId=uid(2),tabId=uid(3);
const note={id:1,source:"document",spaceId:7,documentId:8,title:"private synthetic inbox",kind:"document-mention",createdAt:"2026-01-01T00:00:00Z",readAt:null};
const nav={visibleTabs:["overview","tasks"],recentSpaces:[7]};
function tag(account,route,v){const [p,q=""]=route.split("?");return '"phara-personal-page-v1-'+crypto.createHash("sha256").update(["phara-personal-page-v1",account,p,q,""].join("\0")).update(JSON.stringify(v)).digest("hex")+'"';}
function fixture(t){
 const root=fs.realpathSync.native(fs.mkdtempSync(path.join(__dirname,"personal-page-fixture-")));t.after(()=>{assert.equal(path.dirname(root),__dirname);fs.rmSync(root,{recursive:true});});
 const key=crypto.randomBytes(32),safeStorage={isEncryptionAvailable:()=>true,encryptString(text){const n=crypto.randomBytes(12),c=crypto.createCipheriv("aes-256-gcm",key,n);return Buffer.concat([n,c.update(text),c.final(),c.getAuthTag()]);},decryptString(b){const d=crypto.createDecipheriv("aes-256-gcm",key,b.subarray(0,12));d.setAuthTag(b.subarray(-16));return Buffer.concat([d.update(b.subarray(12,-16)),d.final()]).toString();}};
 let account=7,cookie="B".repeat(43),mode="normal",inbox={unread:1,notifications:[note],next:null},navigation=nav,stale=false;const calls=[];let b={origin,profileId,tabId,accountHint:7,lane:"navigation",documentGeneration:1,serverEpoch:1,frameURL:origin+"/",session:{cookies:{async get(){return [{secure:true,httpOnly:true,hostOnly:true,path:"/",value:cookie}];}}}};
 const json=(value,etag)=>new Response(JSON.stringify(value)+"\n",{headers:{"Cache-Control":"no-store",...(etag?{ETag:etag}:{})}});
 const fetcher=async(url,o)=>{const u=new URL(url),route=u.pathname+u.search;assert.equal(u.origin,origin);assert.equal(o.headers.Cookie,"__Host-phara_session="+cookie);calls.push({route,tag:o.headers["If-None-Match"]});if(route==="/api/auth/session")return mode==="logout"?new Response(null,{status:401}):json({accountId:account,serverScope:scope});assert.equal(o.headers["X-Phara-Account"],String(account));assert.equal(o.headers["X-Phara-Personal-Page-Cache"],"1");if(stale)b={...b,documentGeneration:b.documentGeneration+1};if(mode==="deny")return new Response(null,{status:403});let v=route==="/api/auth/navigation"?navigation:inbox;const e=tag(account,route,v);if(mode==="old")return json(v);if(mode==="forged")return json(v,e.replace(/[0-9a-f]{64}/,"f".repeat(64)));return o.headers["If-None-Match"]===e?new Response(null,{status:304,headers:{ETag:e,"Cache-Control":"no-store"}}):json(v,e);};
 const open=()=>createPersonalPageBroker({privateRoot:root,safeStorage,capture:()=>b,fetcher,onSessionDenied:()=>purgePersonalPage(root,b)});
 return {root,open,calls,bind:v=>b={...b,...v},mode:v=>mode=v,inbox:v=>inbox=v,navigation:v=>navigation=v,account:v=>account=v,stale:v=>stale=v,files:()=>{const d=path.join(root,"workspace-personal-page-v1");return fs.existsSync(d)?fs.readdirSync(d).map(n=>path.join(d,n)):[];}};
}
test("exact restart 304 for navigation, inbox and separate unread inbox with encrypted cache",async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).source,"live-200");assert.equal((await f.open().read()).source,"live-304");
 f.bind({lane:"inbox"});assert.deepEqual((await f.open().read()).page.notifications,[note]);assert.equal((await f.open().read()).source,"live-304");
 f.bind({lane:"unread"});assert.equal((await f.open().read()).source,"live-200");assert.equal((await f.open().read()).source,"live-304");assert.equal(f.files().length,3);
 for(const p of f.files())assert.equal(fs.readFileSync(p).includes(Buffer.from(note.title)),false);
 assert.deepEqual(f.calls.filter(x=>x.route.includes("content-notifications")).map(x=>x.route),["/api/content-notifications","/api/content-notifications","/api/content-notifications?unread=1","/api/content-notifications?unread=1"]);
});
test("revoked item changes tag; old server falls back; denied lane purges only exact record",async t=>{
 const f=fixture(t);await f.open().read();f.bind({lane:"inbox"});await f.open().read();f.inbox({unread:0,next:null});const changed=await f.open().read();assert.equal(changed.source,"live-200");assert.equal(changed.page.notifications,undefined);f.mode("deny");assert.equal(await f.open().read(),undefined);assert.equal(f.files().length,1);f.mode("old");f.bind({lane:"navigation"});assert.equal(await f.open().read(),undefined);assert.equal(f.files().length,0);
});
test("forged tag/current account or route mismatch/stale window never releases cached bytes",async t=>{
 const f=fixture(t);await f.open().read();f.mode("forged");f.navigation({visibleTabs:[],recentSpaces:[]});assert.equal(await f.open().read(),undefined);f.mode("normal");await f.open().read();f.account(8);assert.equal(await f.open().read(),undefined);f.account(7);f.stale(true);assert.equal(await f.open().read(),undefined);f.stale(false);f.bind({frameURL:origin+"/messenger/"});assert.equal(await f.open().read(),undefined);f.bind({frameURL:origin+"/"});f.mode("logout");assert.equal(await f.open().read(),undefined);assert.equal(f.files().length,0);
});
test("trusted active main-frame capture permits only fixed workspace lane",()=>{
 const session={},server={origin,profileId},tab={id:tabId},contents={mainFrame:{url:origin+"/"},session,isDestroyed:()=>false};const e={server,tab,view:{webContents:contents},documentGeneration:1,context:{signedIn:true,accountId:7}};let active=e;
 const capture=capturePersonalPage({event:{},guest:()=>e,activeEntry:()=>active,profile:()=>session,epoch:()=>0,validated:()=>true,closing:()=>false,lane:"inbox"});assert.equal(capture().route,"/api/content-notifications");contents.mainFrame.url=origin+"/?service=launcher";assert.throws(capture);contents.mainFrame.url=origin+"/";active=undefined;assert.throws(capture);
});
