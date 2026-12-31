import {test} from "node:test";
import assert from "node:assert/strict";
import {ReviewQuietReceiverStopFence} from "./src/messenger/quiet-receiver-review.ts";
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const scope="exact-voice-scope",baseline={global:7,own:0};
const event={type:"fence",eventId:id(1),nonce:id(2),kind:"global",generation:8};
test("stop real callback before exact ACK; old socket cannot play or ACK twice",()=>{
 const f=new ReviewQuietReceiverStopFence(scope,baseline),order=[];assert.equal(f.permitsOptionalRing(scope,baseline),true);
 assert.equal(f.accept(scope,event,s=>{assert.equal(s,scope);assert.equal(f.permitsOptionalRing(scope,baseline),false);order.push("stop");return true;},ack=>order.push(ack)),true);
 assert.deepEqual(order,["stop",{type:"fence.ack",eventId:event.eventId,nonce:event.nonce}]);assert.equal(f.accept(scope,event,()=>{throw Error("repeat stop");},()=>assert.fail("repeat ACK")),false);
 assert.equal(f.permitsOptionalRing(scope,{global:8,own:0}),false,"old socket never reopens");
});
test("invalid/gap/stale frames stop optional activity but never ACK; wrong scope does not touch new UI",()=>{
 for(const invalid of [{...event,generation:9},{...event,generation:7},{...event,schedule:"private"},{...event,nonce:"bad"}]){
  let stopped=0;const f=new ReviewQuietReceiverStopFence(scope,baseline);assert.equal(f.accept(scope,invalid,()=>{stopped++;return true;},()=>assert.fail("invalid ACK")),false);assert.equal(stopped,1);assert.equal(f.permitsOptionalRing(scope,baseline),false);
 }
 const f=new ReviewQuietReceiverStopFence(scope,baseline);assert.equal(f.accept("different",event,()=>assert.fail("wrong scope stop"),()=>assert.fail("wrong scope ACK")),false);
});
test("failed stop or disconnected ACK leaves instance sealed, and close never ACKs",()=>{
 for(const stop of [()=>false,()=>{throw Error("stop failed");}]){const f=new ReviewQuietReceiverStopFence(scope,baseline);assert.equal(f.accept(scope,event,stop,()=>assert.fail("stop failed ACK")),false);assert.equal(f.permitsOptionalRing(scope,baseline),false);}
 const f=new ReviewQuietReceiverStopFence(scope,baseline);assert.equal(f.accept(scope,event,()=>true,()=>{throw Error("disconnected");}),false);assert.equal(f.permitsOptionalRing(scope,baseline),false);
 const fresh=new ReviewQuietReceiverStopFence(scope,{global:8,own:0});let stopped=0;fresh.close(scope,()=>{stopped++;return true;});assert.equal(stopped,1);assert.equal(fresh.permitsOptionalRing(scope,{global:8,own:0}),false);
});
