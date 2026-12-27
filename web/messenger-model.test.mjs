import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
async function compiled(entry){const result=await build({entryPoints:[entry],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));}
const {reconcile,emptyPreferences,moveCategory,moveChannel,deleteCategory,shiftBefore,isUngrouped,ungroupedDestination}=await compiled("src/messenger/model.ts");
const {MessengerAPI,MessengerError}=await compiled("src/messenger/api.ts");
const channel=(id,kind,member=true)=>({id,kind,member,visibility:kind==="direct"?"direct":"public",name:id,description:"",emoji:"",creatorId:7,version:1,canManage:true});
const channels=[channel("a","text"),channel("b","voice"),channel("c","direct"),channel("private-revoked","text",false)];
test("reconcile stable membership, no duplicate or hidden ID, voice and DM defaults",()=>{
 const p={version:2,categories:[{id:"custom",name:"Проект",collapsed:true,channelIds:["a","a","c","private-revoked","missing"]},{id:"custom",name:"duplicate",channelIds:["b"]}],directOrder:["private-revoked","a","c","c"]};
 const result=reconcile(p,channels);assert.deepEqual(result.categories.map(c=>[c.id,c.channelIds]),[["custom",["a"]],["default-text",[]],["default-voice",["b"]]]);assert.deepEqual(result.directOrder,["c"]);assert.equal(result.categories[0].collapsed,true);assert.equal(result.version,2);assert.equal(p.categories[0].channelIds.length,5);
 const refreshed=reconcile(result,[...channels,channel("new","text")]);assert.deepEqual(refreshed.categories[1].channelIds,["new"]);
});
test("category and channel reorder, cross-category move, deletion preserves access, DM stays separate",()=>{
 const p=reconcile({...emptyPreferences(),categories:[...emptyPreferences().categories,{id:"custom",name:"X",collapsed:false,channelIds:[]}]},[...channels,channel("x","text"),channel("d","direct")]);
 let moved=moveChannel(p,"x","custom");assert.deepEqual(moved.categories.find(c=>c.id==="custom").channelIds,["x"]);
 moved=moveCategory(moved,"custom","default-text");assert.equal(moved.categories[0].id,"custom");
 moved=moveChannel(moved,"c","direct","d");assert.deepEqual(moved.directOrder,["c","d"]);
 moved=moveChannel(moved,"d","direct","c");assert.deepEqual(moved.directOrder,["d","c"]);
 assert.equal(moveChannel(moved,"d","custom"),moved);assert.equal(moveChannel(moved,"a","direct"),moved);
 const removed=deleteCategory(moved,"custom",[...channels,channel("x","text"),channel("d","direct")]);assert.ok(removed.categories.find(c=>c.id==="default-text").channelIds.includes("x"));assert.equal(deleteCategory(removed,"default-text",channels),removed);
 assert.equal(shiftBefore(["a","b","c"],"b",-1),"a");assert.equal(shiftBefore(["a","b","c"],"a",-1),null);assert.equal(shiftBefore(["a","b","c"],"b",1),undefined);
});
test("actual API request contract uses fixed local routes, version and account binding, rejects swapped session",async()=>{
 const calls=[];let identity=7,fail=false;
 const api=new MessengerAPI(async(url,init)=>{calls.push({url,init});if(url.endsWith("/session"))return Response.json({accountId:identity,serverScope:"server-a",platformAdmin:false,capabilities:[]});if(fail)return Response.json({error:"version"},{status:409});if(url.includes("/members/")&&init.method==="DELETE")return new Response(null,{status:204});if(url.includes("directory=public"))return Response.json({channels:[]});return Response.json({version:3,categories:[],directOrder:[]});});
 await assert.rejects(()=>api.channels(),e=>e.status===401);await api.session();await api.directory("a&b / привет");assert.equal(calls.at(-1).url,"/api/messenger/v1/channels?directory=public&q=a%26b+%2F+%D0%BF%D1%80%D0%B8%D0%B2%D0%B5%D1%82");
 assert.equal(calls.at(-1).init.headers.get("X-Phara-Account"),"7");assert.equal(calls.at(-1).init.credentials,"same-origin");assert.equal(calls.at(-1).init.headers.get("Authorization"),null);
 await api.savePreferences({...emptyPreferences(),version:2});assert.equal(calls.at(-1).init.method,"PUT");assert.equal(JSON.parse(calls.at(-1).init.body).version,2);
 await api.remove("channel-id",9);assert.equal(calls.at(-1).url,"/api/messenger/v1/channels/channel-id/members/9");assert.throws(()=>api.join("../secret"));await assert.rejects(()=>api.requestJSON("/../auth/session"));
 fail=true;await assert.rejects(()=>api.savePreferences(emptyPreferences()),e=>e instanceof MessengerError&&e.status===409);fail=false;
 identity=8;await assert.rejects(()=>api.session(),e=>e.status===401);await assert.rejects(()=>api.direct(9),e=>e.status===401);
});

test("untouched protocol buckets remain flat, renamed categories preserve contents and collapse",()=>{
 const p={version:3,categories:[{id:"default-text",name:"Team",collapsed:true,channelIds:["a"]},{id:"default-voice",name:"Голосовые",collapsed:false,channelIds:["b"]}],directOrder:["c"]};
 const r=reconcile(p,channels);const group=r.categories.find(c=>c.name==="Team");
 assert.equal(group.id,"legacy-default-text");assert.deepEqual(group.channelIds,["a"]);assert.equal(group.collapsed,true);assert.equal(isUngrouped(group),false);
 assert.equal(ungroupedDestination(r,"text"),"default-text");assert.ok(r.categories.filter(isUngrouped).every(c=>["default-text","default-voice"].includes(c.id)));
});