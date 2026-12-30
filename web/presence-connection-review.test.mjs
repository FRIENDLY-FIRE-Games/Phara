import {test} from "node:test";
import assert from "node:assert/strict";
import {createPresenceConnectionReview,parsePresenceConnectionReview,presenceConnectionReviewTransport} from "./src/presence-connection-review.ts";
const scope="10000000-0000-4000-8000-000000000001",handle="A".repeat(43),identity={serverScope:scope,accountId:7,epoch:1};
const reply=(status="away",connect=false)=>({serverScope:scope,accountId:7,status,...(connect?{handle,heartbeatAfterMs:15000}:{})});
function fixtureClock(){let next;return {set(fn,delay){assert.equal(delay,15000);next=fn;return fn;},clear(id){if(next===id)next=undefined;},fire:async()=>{const fn=next;next=undefined;assert.ok(fn);fn();await new Promise(r=>setImmediate(r));},get pending(){return !!next;}};}
test("strict confirmed owner status and opaque handle only",()=>{
 assert.equal(parsePresenceConnectionReview(reply("away",true),identity,"connect").status,"away");for(const v of [{...reply("online",true),leaseId:"secret"},{...reply("online",true),accountId:8},{...reply("online",true),handle:"bad"},{...reply("online",true),heartbeatAfterMs:1},{...reply("online"),serverScope:"wrong"}])assert.throws(()=>parsePresenceConnectionReview(v,identity,v.handle?"connect":"heartbeat"));
});
test("background connect and untrusted activity do not claim online; exact monotonic pulse and own status",async()=>{
 const clock=fixtureClock(),calls=[],confirmed=[];let next="away";
 const bridge=createPresenceConnectionReview({identity:()=>identity,clock,confirmed:v=>confirmed.push(v),transport:async(_id,op,body)=>{calls.push({op,body});return op==="close"?undefined:reply(next,op==="connect");}});
 assert.equal(await bridge.start(),true);assert.equal(bridge.currentHandle(identity),handle);assert.equal(bridge.currentHandle({...identity,epoch:2}),undefined);assert.deepEqual(calls[0],{op:"connect",body:{}});assert.deepEqual(confirmed,["away"]);bridge.activity({type:"pointerdown",isTrusted:false});await clock.fire();assert.deepEqual(calls[1].body,{handle,sequence:1,activity:false});
 bridge.activity({type:"mousemove",isTrusted:true});bridge.activity({type:"keydown",repeat:true,isTrusted:true});await clock.fire();assert.deepEqual(calls[2].body,{handle,sequence:2,activity:false});
 bridge.activity({type:"pointerdown",isTrusted:true});next="online";await clock.fire();assert.deepEqual(calls[3].body,{handle,sequence:3,activity:true});assert.deepEqual(confirmed,["away","online"]);await clock.fire();assert.deepEqual(calls[4].body,{handle,sequence:4,activity:false});await bridge.stop();assert.equal(bridge.currentHandle(identity),undefined);assert.deepEqual(calls[5],{op:"close",body:{handle}});assert.equal(clock.pending,false);assert.equal(confirmed.at(-1),undefined);
});
test("foreign identity change and lost response clear unknown, never close with new cookie or retry",async()=>{
 const clock=fixtureClock(),calls=[],confirmed=[];let id={...identity};const bridge=createPresenceConnectionReview({identity:()=>id,clock,confirmed:v=>confirmed.push(v),transport:async(_id,op,body)=>{calls.push({op,body});if(op==="heartbeat")throw Error("offline");return reply("online",true);}});
 await bridge.start();id={...id,accountId:8,epoch:2};await clock.fire();assert.equal(calls.length,1);assert.equal(confirmed.at(-1),undefined);assert.equal(clock.pending,false);
 id={...identity};await bridge.start();await clock.fire();assert.equal(calls.at(-1).op,"heartbeat");assert.equal(clock.pending,false);assert.equal(confirmed.at(-1),undefined);
});
test("concurrent start and delayed stale connection cannot replace current owner",async()=>{
 const clock=fixtureClock(),calls=[],confirmed=[];let id={...identity},finish;const bridge=createPresenceConnectionReview({identity:()=>id,clock,confirmed:v=>confirmed.push(v),transport:async(_id,op)=>{calls.push(op);if(op==="connect")return await new Promise(resolve=>finish=resolve);}});
 const first=bridge.start(),second=bridge.start();await new Promise(r=>setImmediate(r));assert.equal(calls.length,1);id.epoch++;finish(reply("online",true));assert.equal(await first,false);assert.equal(await second,false);assert.deepEqual(confirmed,[]);assert.equal(clock.pending,false);
});
test("fixed same-origin scoped endpoints no raw IDs/status/timestamps",async()=>{let call;const transport=presenceConnectionReviewTransport(async(url,init)=>{call={url,init};return new Response(JSON.stringify(reply("away",true)),{status:200});});await transport(identity,"connect",{},new AbortController().signal);assert.equal(call.url,"/api/auth/personal/presence-review/connect");assert.equal(call.init.headers["X-Phara-Account"],"7");assert.equal(call.init.headers["X-Phara-Presence-Scope"],scope);assert.equal(call.init.cache,"no-store");assert.equal(call.init.credentials,"same-origin");assert.deepEqual(JSON.parse(call.init.body),{});});
