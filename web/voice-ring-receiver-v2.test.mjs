import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({stdin:{contents:'export * from "./voice-ring-receiver-v2.ts";',resolveDir:new URL("./src/messenger/",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,""),loader:"ts"},bundle:true,format:"esm",platform:"node",write:false});
const {createRingReceiverV2}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const id=n=>"00000000-0000-4000-8000-"+String(n).padStart(12,"0");
test("v2 actual app acceptance controls ACK; wrong nonce/dispatch or changed handle cannot ACK",()=>{
 let now=1000,handle="A".repeat(43),show=true,seen=[],sent=[];
 const receiver=createRingReceiverV2(handle,()=>now,()=>handle,frame=>sent.push(frame),(event,dispatch)=>{seen.push([event,dispatch]);return show;});
 const challenge=(n)=>({type:"ring.receiver.challenge.v2",connection:id(1),challenge:id(n),expiresAt:now+1500});
 const delivery=(n,d)=>({type:"ring.receiver.delivery.v2",connection:id(1),challenge:id(n),dispatch:id(d),nonce:id(100+d),event:{type:"voice.ring",ringId:id(d)}});
 assert.equal(receiver.receive(challenge(2)),true);
 assert.deepEqual(sent[0],{type:"ring.receiver.echo.v2",connection:id(1),challenge:id(2)});
 assert.equal(receiver.receive(delivery(2,3)),true);
 assert.equal(seen.length,1);assert.deepEqual(sent[1],{type:"ring.receiver.ack.v2",connection:id(1),challenge:id(2),dispatch:id(3),nonce:id(103)});
 show=false;assert.equal(receiver.receive(challenge(4)),true);assert.equal(receiver.receive(delivery(4,5)),true);assert.equal(sent.length,3);assert.equal(seen.length,2);
 assert.equal(receiver.receive(challenge(6)),true);handle="B".repeat(43);assert.equal(receiver.receive(delivery(6,7)),false);assert.equal(sent.length,4);
});
test("expired challenge and duplicate delivery fail closed",()=>{
 let now=1000,sent=[],h="A".repeat(43);
 const r=createRingReceiverV2(h,()=>now,()=>h,x=>sent.push(x),()=>true);
 assert.equal(r.receive({type:"ring.receiver.challenge.v2",connection:id(1),challenge:id(2),expiresAt:1500}),true);
 now=1600;assert.equal(r.receive({type:"ring.receiver.delivery.v2",connection:id(1),challenge:id(2),dispatch:id(3),nonce:id(4),event:{type:"voice.ring",ringId:id(3)}}),false);assert.equal(sent.length,1);
});
