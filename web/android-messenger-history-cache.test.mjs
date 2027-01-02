import {test} from "node:test";
import assert from "node:assert/strict";
import {readAndroidHistory} from "./src/messenger/android-history-cache.ts";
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
