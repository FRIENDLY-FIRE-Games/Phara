import {test} from "node:test";
import assert from "node:assert/strict";
import {readAndroidHistory,readAndroidOlderHistory} from "./src/messenger/android-history-cache.ts";
function port(){return {onmessage:null,sent:[],postMessage(v){this.sent.push(JSON.parse(v));},respond(v){this.onmessage?.({data:JSON.stringify(v)});}};}
const scope="11111111-1111-4111-8111-111111111111",channel="22222222-2222-4222-8222-222222222222";
test("fixed correlation only, current scoped result and no guest query parameters",async()=>{
 const p=port(),first=readAndroidHistory(p),id=p.sent[0].id;assert.deepEqual(Object.keys(p.sent[0]).sort(),["action","id"]);
 p.respond({id:"old",action:"messengerHistoryResult",page:{messages:["stale"]},source:"replay",accountId:7,serverScope:scope,channelId:channel});
 p.respond({id,action:"messengerHistoryResult",page:{messages:[]},source:"replay",accountId:7,serverScope:scope,channelId:channel});
 assert.deepEqual(await first,{page:{messages:[]},source:"replay",accountId:7,serverScope:scope,channelId:channel});assert.equal(p.onmessage,null);
});
test("abort, concurrent calls, timeout and stale callback ordinary fallback",async()=>{
 const p=port(),controller=new AbortController(),first=readAndroidHistory(p,controller.signal);assert.equal(await readAndroidHistory(p),undefined);
 controller.abort();assert.equal(await first,undefined);const second=readAndroidHistory(p,undefined,10);
 p.respond({id:p.sent[0].id,action:"messengerHistoryResult",page:{messages:[]},source:"snapshot",accountId:7,serverScope:scope,channelId:channel});
 assert.equal(await second,undefined);assert.equal(p.onmessage,null);
});

test("older page typed positive before and exact response correlation",async()=>{
 const p=port();for(const invalid of [0,-1,1.5,"3",Number.MAX_SAFE_INTEGER+1])assert.equal(await readAndroidOlderHistory(p,invalid),undefined);assert.equal(p.sent.length,0);
 const promise=readAndroidOlderHistory(p,5),req=p.sent[0];assert.deepEqual(Object.keys(req).sort(),["action","before","id"]);assert.equal(req.action,"readOlder");assert.equal(req.before,5);
 const reply={id:req.id,action:"messengerHistoryResult",page:{messages:[],serverCursor:9,more:false},source:"older-304",accountId:7,serverScope:"11111111-1111-4111-8111-111111111111",channelId:"22222222-2222-4222-8222-222222222222",before:5};
 p.respond(reply);assert.deepEqual(await promise,{page:reply.page,source:"older-304",accountId:7,serverScope:reply.serverScope,channelId:reply.channelId,before:5});
 for(const invalid of [{before:4,source:"older-304"},{before:5,source:"replay"}]){const next=readAndroidOlderHistory(p,5);p.respond({...reply,id:p.sent.at(-1).id,...invalid});assert.equal(await next,undefined);}
});