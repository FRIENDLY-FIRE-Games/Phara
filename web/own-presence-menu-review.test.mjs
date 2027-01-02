import {test} from "node:test";
import assert from "node:assert/strict";
import {parseOwnPresenceReviewSnapshot,createOwnPresenceReviewModel,ownPresenceReviewTransport} from "./src/own-presence-menu-review.ts";
const scope="10000000-0000-4000-8000-000000000001",label="10000000-0000-4000-8000-000000000002";
const identity={serverScope:scope,accountId:7,epoch:1};
const snap=(over={})=>({serverScope:scope,accountId:7,version:1,catalogueVersion:1,mode:"available",status:"offline",selectedLabelId:"",catalogue:[{id:label,name:"Working",emoji:"😀"}],...over});
test("strict own snapshot: actual status remains separate from choice, no foreign/private fields",()=>{
 assert.equal(parseOwnPresenceReviewSnapshot(snap(),identity).status,"offline");
 for(const v of [snap({accountId:8}),snap({status:"online",mode:"dnd"}),snap({status:"away",mode:"dnd"}),snap({mode:"offline"}),snap({lastActivity:123}),snap({version:Number.MAX_SAFE_INTEGER+1}),snap({catalogue:[{id:label,name:"<bad>",emoji:"😀"}]}),snap({catalogue:[{id:label,name:"Working",emoji:"😀"},{id:label,name:"Other",emoji:"😀"}]})])assert.throws(()=>parseOwnPresenceReviewSnapshot(v,identity));
 assert.equal(parseOwnPresenceReviewSnapshot(snap({selectedLabelId:label,catalogue:[]}),identity).selectedLabelId,label);
});
test("mode selection waits for confirmed server result and offline remains derived",async()=>{
 let resolve;const calls=[];const model=createOwnPresenceReviewModel(()=>identity,async(_owner,change)=>{calls.push(change);return change?await new Promise(r=>resolve=r):snap();});
 assert.equal(await model.refresh(),true);const pending=model.selectMode("dnd");assert.equal(model.current().snapshot.status,"offline");assert.equal(model.current().snapshot.mode,"available");assert.equal(model.current().busy,true);assert.equal(await model.selectMode("away"),false);resolve(snap({version:2,mode:"dnd",status:"offline"}));assert.equal(await pending,true);assert.equal(model.current().snapshot.mode,"dnd");assert.equal(model.current().snapshot.status,"offline");assert.deepEqual(calls[1],{kind:"mode",expectedVersion:1,mode:"dnd"});
});
test("label exact catalogue CAS, stale account/epoch response discarded, no rollback",async()=>{
 let id={...identity},resolve,calls=[];const model=createOwnPresenceReviewModel(()=>id,async(owner,change)=>{calls.push({owner,change});return change?await new Promise(r=>resolve=r):snap({version:3,catalogueVersion:4});});
 await model.refresh();assert.equal(await model.selectLabel("bad"),false);const pending=model.selectLabel(label);assert.deepEqual(calls[1].change,{kind:"label",expectedVersion:3,expectedCatalogue:4,labelId:label});id.accountId=9;id.epoch++;resolve(snap({version:4,catalogueVersion:4,selectedLabelId:label}));assert.equal(await pending,false);assert.equal(model.current().snapshot,undefined);
 id={...identity};const model2=createOwnPresenceReviewModel(()=>id,async()=>snap({version:3,catalogueVersion:4}));assert.equal(await model2.refresh(),true);
 let newer=snap({version:3,catalogueVersion:4});const model3=createOwnPresenceReviewModel(()=>id,async()=>newer);await model3.refresh();newer=snap();assert.equal(await model3.refresh(),false);assert.equal(model3.current().snapshot,undefined);
});
test("transport fixed self route, no arbitrary origin/target, no store",async()=>{
 let call;const transport=ownPresenceReviewTransport(async(url,init)=>{call={url,init};return new Response(JSON.stringify(snap()),{status:200});});
 await transport(identity,{kind:"mode",expectedVersion:1,mode:"available"},new AbortController().signal);assert.equal(call.url,"/api/auth/personal/presence-review");assert.equal(call.init.headers["X-Phara-Account"],"7");assert.equal(call.init.headers["X-Phara-Presence-Scope"],scope);assert.equal(call.init.cache,"no-store");assert.equal(call.init.redirect,"error");assert.equal(call.init.credentials,"same-origin");assert.equal(call.init.method,"PUT");assert.deepEqual(JSON.parse(call.init.body),{kind:"mode",expectedVersion:1,mode:"available"});
});

test("DND control requires exact current response header; old server and stale owner do not advertise",async()=>{
 let id={...identity},header="1",body=snap();
 const request=async()=>new Response(JSON.stringify(body),{status:200,headers:header?{"X-Phara-Presence-DND":header}:{}});
 const model=createOwnPresenceReviewModel(()=>id,ownPresenceReviewTransport(request));
 assert.equal(await model.refresh(),true);assert.equal(model.current().dndAvailable,true);
 header="";assert.equal(await model.refresh(),true);assert.equal(model.current().dndAvailable,false);
 header="1, 1";assert.equal(await model.refresh(),true);assert.equal(model.current().dndAvailable,false);
 header="1";body=snap({mode:"dnd",status:"offline",version:2});
 assert.equal(await model.refresh(),true);assert.equal(model.current().snapshot.mode,"dnd");
 assert.equal(model.current().snapshot.status,"offline");id={...id,accountId:8,epoch:2};
 assert.equal(await model.refresh(),false);assert.equal(model.current().dndAvailable,undefined);
});