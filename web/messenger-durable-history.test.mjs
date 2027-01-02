import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:["src/messenger/durable-history.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {seedDurableHistory,readDurableHistory,reconcileDurableHistory,durableHistoryView,syncDurableRecentHistory}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const key={scope:{origin:"https://phara.example",serverInstance:id(1),profile:{platform:"windows",id:id(2)},accountId:7,authGeneration:3},tabId:id(4),subject:{kind:"message-history",channelId:id(5),limit:50,membershipGeneration:2}};
const msg=n=>({id:id(100+n),channelId:id(5),messageSeq:n,authorId:7,createdAt:"2026-01-01T10:00:00Z",version:1,schemaVersion:1,body:{type:"doc",content:[{type:"paragraph",content:[{type:"text",text:"message "+n}]}]},plainText:"message "+n});
const seed=()=>seedDurableHistory(key,{messages:[msg(1),msg(2)],serverCursor:5,more:false});
test("serialized record restores and only events are merged after restart",()=>{
 const record=readDurableHistory(key,JSON.parse(JSON.stringify(seed())));
 const result=reconcileDurableHistory(key,record,[{events:[{eventSeq:6,type:"message.created",message:msg(3)}],cursor:6,more:true},{events:[{eventSeq:7,type:"message.deleted",messageIds:[msg(1).id]},{eventSeq:8,type:"reaction.changed",messageIds:[msg(2).id]}],cursor:8,more:false}]);
 assert.deepEqual(result.record.messages.map(m=>m.messageSeq),[2,3]);assert.equal(result.record.cursor,8);assert.deepEqual(result.statusIDs,[msg(2).id]);assert.deepEqual(durableHistoryView(result.record).messages.map(m=>m.messageSeq),[2,3]);assert.equal(record.cursor,5);
});
test("empty replay restores without a history request; incomplete replay never checkpoints",()=>{
 const record=seed();const result=reconcileDurableHistory(key,record,[{events:[],cursor:5,more:false}]);assert.deepEqual(result.record,record);
 assert.equal(reconcileDurableHistory(key,record,[{events:[],cursor:6,more:true}]),undefined);assert.equal(reconcileDurableHistory(key,record,[{events:[],cursor:4,more:false}]),undefined);
});
test("different account, profile, auth and channel membership reject old records",()=>{
 for(const patch of [{scope:{...key.scope,accountId:8}},{scope:{...key.scope,authGeneration:4}},{scope:{...key.scope,profile:{platform:"windows",id:id(9)}}},{subject:{...key.subject,membershipGeneration:3}}]){
  assert.equal(readDurableHistory({...key,...patch},seed()),undefined);
 }
 const record=seed();record.messages[0].receiptToken="not-for-disk";assert.equal(readDurableHistory(key,record),undefined);
});
test("tail bounded; no thread replies or unknown fields stored",()=>{
 const record=seedDurableHistory(key,{messages:Array.from({length:50},(_,i)=>msg(i+1)),serverCursor:50,more:false});
 const result=reconcileDurableHistory(key,record,[{events:[{eventSeq:51,type:"message.created",message:{...msg(51),threadRootId:msg(1).id}},{eventSeq:52,type:"message.created",message:{...msg(52),arbitraryCapability:"private"}}],cursor:52,more:false}]);assert.equal(result.record.messages.length,50);assert.equal(result.record.messages[0].messageSeq,2);assert.equal(result.record.messages.at(-1).messageSeq,52);assert.equal(result.record.messages.at(-1).arbitraryCapability,undefined);assert.equal(durableHistoryView(result.record).before,2);
});

test("transient new row deleted on later replay page does not evict prior history",()=>{
 const record=seedDurableHistory(key,{messages:Array.from({length:50},(_,i)=>msg(i+1)),serverCursor:50,more:false});
 const result=reconcileDurableHistory(key,record,[{events:[{eventSeq:51,type:"message.created",message:msg(51)}],cursor:51,more:true},{events:[{eventSeq:52,type:"message.hidden",messageIds:[msg(51).id]}],cursor:52,more:false}]);
 assert.equal(result.record.messages.length,50);assert.equal(result.record.messages[0].messageSeq,1);assert.equal(result.record.more,false);
});
test("restart orchestration performs full history exactly once, then only requests event deltas",async()=>{
 let disk,live=true,requests=[],rows=[msg(1),msg(2)];
 const transport=()=>({current(){if(!live)throw Error("revoked");},async read(){return disk?JSON.parse(disk):undefined;},async write(record){disk=JSON.stringify(record);},async remove(){disk=undefined;},async history(){requests.push("history");return {messages:rows,more:false,serverCursor:5};},async events(after){requests.push("events:"+after);return {events:[{eventSeq:6,type:"message.created",message:msg(3)}],cursor:6,more:false};},isCursorReset:e=>e.message==="gap",isDenied:e=>e.message==="denied"});
 assert.equal((await syncDurableRecentHistory(key,transport())).source,"snapshot");
 const restored=await syncDurableRecentHistory(key,transport());
 assert.equal(restored.source,"replay");assert.deepEqual(restored.page.messages.map(m=>m.id),[msg(1).id,msg(2).id,msg(3).id]);assert.deepEqual(requests,["history","events:5"]);
 const denied=transport();denied.events=async()=>{throw Error("denied")};await assert.rejects(syncDurableRecentHistory(key,denied),/denied/);assert.equal(disk,undefined);
});
test("authorized new tab reuses the same profile/channel data namespace",()=>{
 assert.ok(readDurableHistory({...key,tabId:id(99)},seed()));
});
