"use strict";
const test=require("node:test"),assert=require("node:assert/strict"),fs=require("node:fs"),path=require("node:path"),crypto=require("node:crypto");
const {createMemberListBroker,captureMemberList,purgeMemberList}=require("./messenger-member-list-cache-broker.cjs");
const uid=n=>["00000000-0000-4000-8000",String(n).padStart(12,"0")].join("-"),origin="https://fixture.invalid",scope=uid(1),profileId=uid(2),tabId=uid(3);
const channel=n=>({id:uid(10),kind:"text",visibility:"private",name:"synthetic private "+n,description:"",emoji:"",creatorId:7,version:n,member:true,canManage:true,unread:0});
function fixture(t){
 const root=fs.realpathSync.native(fs.mkdtempSync(path.join(__dirname,"member-list-fixture-")));t.after(()=>{assert.equal(path.dirname(root),__dirname);fs.rmSync(root,{recursive:true});});
 const key=crypto.randomBytes(32),safeStorage={isEncryptionAvailable:()=>true,encryptString(text){const n=crypto.randomBytes(12),c=crypto.createCipheriv("aes-256-gcm",key,n);return Buffer.concat([n,c.update(text),c.final(),c.getAuthTag()]);},decryptString(b){const d=crypto.createDecipheriv("aes-256-gcm",key,b.subarray(0,12));d.setAuthTag(b.subarray(-16));return Buffer.concat([d.update(b.subarray(12,-16)),d.final()]).toString();}};
 let version=1,account=7,cookie="B".repeat(43),denied=false,stale=false;const calls=[];let b={origin,profileId,tabId,documentGeneration:1,serverEpoch:1,frameURL:origin+"/messenger/",session:{cookies:{async get(){return [{secure:true,httpOnly:true,hostOnly:true,path:"/",value:cookie}];}}}};
 const json=(value,tag)=>new Response(JSON.stringify(value),{headers:{"Cache-Control":"no-store",...(tag?{ETag:tag}:{})}});
 const fetcher=async(url,o)=>{const u=new URL(url);assert.equal(u.origin,origin);assert.equal(o.headers.Cookie,"__Host-phara_session="+cookie);calls.push({path:u.pathname,tag:o.headers["If-None-Match"]});if(u.pathname.endsWith("/session"))return denied?new Response(null,{status:401}):json({accountId:account,serverScope:scope,capabilities:["receipts-v1"]});if(stale)b={...b,documentGeneration:b.documentGeneration+1};assert.equal(o.headers["X-Phara-Account"],String(account));const tag='"phara-member-list-v1-'+String(version).padStart(64,"0")+'"';return o.headers["If-None-Match"]===tag?new Response(null,{status:304,headers:{ETag:tag,"Cache-Control":"no-store"}}):json({channels:[channel(version)]},tag);};
 const open=()=>createMemberListBroker({privateRoot:root,safeStorage,capture:()=>b,fetcher,onSessionDenied:()=>purgeMemberList(root,b)});
 return {root,open,calls,version:v=>version=v,account:v=>account=v,denied:v=>denied=v,stale:v=>stale=v,files:()=>{const d=path.join(root,"messenger-member-list-v1");return fs.existsSync(d)?fs.readdirSync(d).map(n=>path.join(d,n)):[];}};
}
test("cold process uses exact authenticated 304 and no plaintext file",async t=>{
 const f=fixture(t),a=await f.open().read();assert.equal(a.source,"live-200");assert.equal(a.channels[0].name,"synthetic private 1");assert.equal(f.files().length,1);const disk=fs.readFileSync(f.files()[0]);assert.equal(disk.includes(Buffer.from("synthetic private 1")),false);
 const b=await f.open().read();assert.equal(b.source,"live-304");assert.equal(b.channels[0].version,1);assert.ok(f.calls.filter(x=>x.path.endsWith("/channels")).at(-1).tag);f.version(2);const c=await f.open().read();assert.equal(c.source,"live-200");assert.equal(c.channels[0].version,2);
});
test("different account separate record, denial purges and stale frame never publishes",async t=>{
 const f=fixture(t);assert.equal((await f.open().read()).accountId,7);f.account(8);const b=await f.open().read();assert.equal(b.source,"live-200");assert.equal(b.accountId,8);assert.equal(f.files().length,2);
 f.stale(true);assert.equal(await f.open().read(),undefined);f.stale(false);f.denied(true);assert.equal(await f.open().read(),undefined);assert.equal(f.files().length,0);
});
test("cold native main frame allowed only for exact verified active assigned guest",()=>{
 const session={},server={origin,profileId},tab={id:tabId},contents={mainFrame:{url:origin+"/messenger/"},session,isDestroyed:()=>false};const e={server,tab,view:{webContents:contents},documentGeneration:1};let active=e;
 const capture=captureMemberList({event:{},guest:()=>e,activeEntry:()=>active,profile:()=>session,epoch:()=>0,validated:()=>true,closing:()=>false});assert.equal(capture().accountHint,undefined);contents.mainFrame.url=origin+"/";assert.throws(capture);contents.mainFrame.url=origin+"/messenger/";active=undefined;assert.throws(capture);
});
