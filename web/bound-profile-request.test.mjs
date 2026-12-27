import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/bound-profile-request.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {boundProfileRequest}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const actor={epoch:4,accountId:7,serverScope:"server-a"};
test("actual own-profile adapter uses only existing routes and bound exact account, no arbitrary request",async()=>{
 const calls=[];const api=boundProfileRequest(()=>actor,()=>assert.fail("unexpected auth loss"),async(route,init)=>{calls.push({route,init});return Response.json({id:7,version:2});});
 await api("/api/auth/profile");await api("/api/auth/profile",{displayName:"Example",handle:"fixture",version:1},"PUT");await api("/api/auth/profile/avatar?version=2",undefined,"DELETE");
 assert.deepEqual(calls.map(c=>[c.route,c.init.method]),[["/api/auth/profile","GET"],["/api/auth/profile","PUT"],["/api/auth/profile/avatar?version=2","DELETE"]]);
 for(const {init} of calls){assert.equal(init.headers.get("X-Phara-Account"),"7");assert.equal(init.credentials,"same-origin");assert.equal(init.cache,"no-store");assert.equal(init.redirect,"error");}
 assert.deepEqual(JSON.parse(calls[1].init.body),{displayName:"Example",handle:"fixture",version:1});
 for(const [route,body,method] of [["https://other.invalid/api/auth/profile",undefined,"GET"],["/api/auth/profile?other=1",undefined,"GET"],["/api/auth/logout",{},"POST"],["/api/auth/profile/avatar?version=2&extra=1",undefined,"DELETE"],["/api/auth/profile",{displayName:"x",handle:"y",version:1,admin:true},"PUT"],["/api/auth/profile",{displayName:"x",handle:"y",version:0},"PUT"]])await assert.rejects(()=>api(route,body,method),/profile-route/);
 assert.equal(calls.length,3);
});
test("stale server/account/epoch cannot update profile or invalidate newer account; current 401 does",async()=>{
 let current=actor,revoked=0,respond;const api=boundProfileRequest(()=>current,()=>revoked++,()=>new Promise(resolve=>respond=resolve));
 const pending=api("/api/auth/profile");current={...actor,serverScope:"server-b"};respond(Response.json({error:"auth"},{status:401}));await assert.rejects(pending,/auth/);assert.equal(revoked,0);
 const fresh=api("/api/auth/profile");respond(Response.json({error:"auth"},{status:401}));await assert.rejects(fresh,/auth/);assert.equal(revoked,1);
 current=actor;const apiAfterParse=boundProfileRequest(()=>current,()=>revoked++,async()=>({status:200,ok:true,json:async()=>{current={...actor,epoch:5};return {id:7};}}));await assert.rejects(()=>apiAfterParse("/api/auth/profile"),/auth/);
 current=undefined;await assert.rejects(()=>api("/api/auth/profile"),/auth/);
});
