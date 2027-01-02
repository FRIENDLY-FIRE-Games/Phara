import {test} from "node:test";
import assert from "node:assert/strict";
import {readAndroidMemberList} from "./src/messenger/android-member-list-cache.ts";
function port(){return {onmessage:null,sent:[],postMessage(v){this.sent.push(JSON.parse(v));},respond(v){this.onmessage?.({data:JSON.stringify(v)});}};}
const scope="11111111-1111-4111-8111-111111111111";
test("joined-only fixed request and return exact current correlation",async()=>{const p=port(),first=readAndroidMemberList(p),id=p.sent[0].id;assert.deepEqual(Object.keys(p.sent[0]).sort(),["action","id"]);p.respond({id:"old",action:"messengerMemberListResult",channels:["stale"],source:"live-304",accountId:7,serverScope:scope});p.respond({id,action:"messengerMemberListResult",channels:[],source:"live-304",accountId:7,serverScope:scope});assert.deepEqual(await first,{channels:[],source:"live-304",accountId:7,serverScope:scope});assert.equal(p.onmessage,null);});
test("abort, timeout, invalid action and old callback cannot release stale list",async()=>{const p=port(),c=new AbortController(),first=readAndroidMemberList(p,c.signal);c.abort();assert.equal(await first,undefined);const second=readAndroidMemberList(p,undefined,10);p.respond({id:p.sent[0].id,action:"messengerMemberListResult",channels:[],source:"live-304",accountId:7,serverScope:scope});assert.equal(await second,undefined);assert.equal(p.onmessage,null);});
