import {test} from "node:test";
import assert from "node:assert/strict";
import {parsePresenceReviewCapabilities,parseDirectPresenceReview,createDirectPresenceReviewModel,createSelectedDirectPresenceRefresh} from "./src/presence-composition-review.ts";
const scope="10000000-0000-4000-8000-000000000001",channel="10000000-0000-4000-8000-000000000002";
const selected={serverScope:scope,accountId:7,epoch:1,channel,peer:8};
const reply=(projection={status:"online"})=>({serverScope:scope,viewer:7,channel,peer:8,projection});
test("capability is explicitly distinct and default absent, wrong scope and private fields deny",()=>{
 assert.equal(parsePresenceReviewCapabilities(undefined),undefined);assert.equal(parsePresenceReviewCapabilities({version:1,scope,self:false,direct:true}),undefined);assert.equal(parsePresenceReviewCapabilities({version:1,scope,self:true,direct:true},channel),undefined);assert.equal(parsePresenceReviewCapabilities({version:1,scope,self:true,direct:true,device:7}),undefined);assert.deepEqual(parsePresenceReviewCapabilities({version:1,scope,self:true,direct:false},scope),{scope,self:true,direct:false});
});
test("selected DM exact response, no last seen when active and no private fields",()=>{
 assert.deepEqual(parseDirectPresenceReview(reply(),selected),{status:"online"});assert.throws(()=>parseDirectPresenceReview({...reply(),peer:9},selected));assert.throws(()=>parseDirectPresenceReview(reply({status:"online",lastConfirmedOnline:"2026-01-01T00:00:00Z"}),selected));assert.throws(()=>parseDirectPresenceReview(reply({status:"offline",lease:"secret"}),selected));assert.deepEqual(parseDirectPresenceReview(reply({status:"offline",lastConfirmedOnline:"2026-01-01T00:00:00Z"}),selected),{status:"offline",lastConfirmedOnline:"2026-01-01T00:00:00Z"});
});
test("no transport default; delayed result denied after scope/member/selection or session changes",async()=>{
 let current={...selected},visible,resolve;const absent=createDirectPresenceReviewModel(()=>current,undefined,v=>visible=v);assert.equal(await absent.refresh(),false);assert.equal(visible,undefined);
 const model=createDirectPresenceReviewModel(()=>current,()=>new Promise(r=>resolve=r),v=>visible=v);let p=model.refresh();current={...current,epoch:2};resolve(reply());assert.equal(await p,false);assert.equal(visible,undefined);current={...selected};p=model.refresh();resolve(reply());assert.equal(await p,true);assert.equal(visible.status,"online");model.clear();assert.equal(visible,undefined);p=model.refresh();model.clear();resolve(reply());assert.equal(await p,false);assert.equal(visible,undefined);model.dispose();
});

function manualDirectClock(){
 let now=0,id=0,timers=new Map();
 return {now:()=>now,set:(fn,delay)=>{const key=++id;timers.set(key,{fn,at:now+delay});return key;},clear:key=>timers.delete(key),advance(ms,run=true){now+=ms;if(run)for(const [key,value] of [...timers])if(value.at<=now&&timers.has(key)){timers.delete(key);value.fn();}},size:()=>timers.size};
}
test("selected DM event refresh is single-flight, expiry only and never retries or polls",async()=>{
 const clock=manualDirectClock();let current={...selected},shown,requests=0,resolve;
 const model=createSelectedDirectPresenceRefresh(()=>current,()=>{requests++;return new Promise(r=>resolve=r);},v=>shown=v,clock);
 let first=model.refresh();assert.equal(await model.refresh(),false);assert.equal(requests,1);
 clock.advance(100);resolve(reply());assert.equal(await first,true);assert.equal(shown.status,"online");
 assert.equal(await model.refresh(),false);assert.equal(await model.invalidateChannel(channel.replace("002","003")),false);assert.equal(shown.status,"online");
 assert.equal(await model.invalidateChannel(channel),false);assert.equal(shown,undefined);assert.equal(clock.size(),0);
 clock.advance(3400);first=model.refresh();resolve(reply({status:"dnd"}));assert.equal(await first,true);assert.equal(shown.status,"dnd");
 // Throttled browser timer must not allow repaint past the original request deadline.
 clock.advance(2001,false);assert.equal(model.snapshot(),undefined);assert.equal(shown,undefined);assert.equal(requests,2);assert.equal(clock.size(),0);
 clock.advance(120000);assert.equal(requests,2);assert.equal(shown,undefined);
 model.clear();
});
test("local rolling event budget spans channel/account switches, drops rather than queues, unknown visibility clears",async()=>{
 const clock=manualDirectClock();let current={...selected},shown,requests=0;
 const model=createSelectedDirectPresenceRefresh(()=>current,async s=>{requests++;return {serverScope:s.serverScope,viewer:s.accountId,channel:s.channel,peer:s.peer,projection:{status:"online"}};},v=>shown=v,clock);
 for(let i=0;i<16;i++){if(i)clock.advance(3500);current={...selected,accountId:i%2?7:9};assert.equal(await model.refresh(),true);}
 clock.advance(3500);assert.equal(await model.refresh(),false);assert.equal(requests,16);assert.equal(shown,undefined);assert.equal(clock.size(),0);
 clock.advance(4100);assert.equal(await model.refresh(),true);assert.equal(requests,17);
 current=undefined;assert.equal(await model.refresh(),false);assert.equal(shown,undefined);clock.advance(60000);assert.equal(requests,17);
});
test("invalidation or hidden current identity defeats late in-flight response and no future status",async()=>{
 const clock=manualDirectClock();let current={...selected},shown,resolve;
 const model=createSelectedDirectPresenceRefresh(()=>current,()=>new Promise(r=>resolve=r),v=>shown=v,clock);
 let first=model.refresh();assert.equal(await model.invalidateChannel(channel),false);resolve(reply());assert.equal(await first,false);assert.equal(shown,undefined);
 clock.advance(3500);first=model.refresh();clock.advance(2001,false);resolve(reply());assert.equal(await first,false);assert.equal(shown,undefined);
 clock.advance(1499);first=model.refresh();current=undefined;resolve(reply());assert.equal(await first,false);assert.equal(shown,undefined);
});