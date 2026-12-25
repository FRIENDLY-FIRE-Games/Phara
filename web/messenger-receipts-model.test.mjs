import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
async function compiled(entry){const result=await build({entryPoints:[entry],bundle:true,format:"esm",platform:"node",write:false});return import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));}
const {ReceiptQueue,senderStatus,validSummary,validatedUnread}=await compiled("src/messenger/receipt-model.ts");
const {acceptedEvents}=await compiled("src/messenger/message-model.ts");
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const proof=n=>({messageId:id(n),token:"A".repeat(43)});
test("issued delivery and explicitly visible read are different exact sets, no unseen range",()=>{
 const q=new ReceiptQueue();q.visible(proof(2));assert.equal(q.next("read").length,0,"unissued read cannot queue");q.received(proof(1));q.received(proof(3));q.visible(proof(3));q.visible(proof(3));
 assert.deepEqual(q.next("delivery"),[proof(1),proof(3)]);assert.deepEqual(q.next("read"),[proof(3)]);
 q.confirmed("read",q.next("read"));assert.equal(q.hasRead(id(3)),true);assert.equal(q.hasRead(id(1)),false);assert.deepEqual(q.next("delivery"),[proof(1)]);q.confirmed("delivery",q.next("delivery"));assert.equal(q.pending,false);q.received(proof(3));q.visible(proof(3));assert.equal(q.pending,false);q.clear();assert.equal(q.hasRead(id(3)),false);
});
test("bounded exact proof batches, malformed token rejected and retry preserves exact proof",()=>{
 const q=new ReceiptQueue();q.received({...proof(1),token:"forged"});assert.equal(q.pending,false);
 for(let n=1;n<=220;n++)q.received(proof(n));assert.equal(q.next("delivery").length,100);const batch=q.next("delivery");assert.deepEqual(q.next("delivery"),batch);q.confirmed("delivery",batch);assert.equal(q.next("delivery")[0].messageId,id(101));q.discard("delivery",q.next("delivery"));assert.equal(q.next("delivery").length,20);
});
test("sender symbols only from actual expected server counts; zero denominator never read-all",()=>{
 const summary=(d,r,n=5)=>({expectedRecipientCount:n,deliveredCount:d,readCount:r,reactions:[]});assert.deepEqual(senderStatus(undefined),{symbol:"✓",label:"Отправлено",readAll:false});assert.equal(senderStatus(summary(0,0,0)).label,"Отправлено");assert.equal(senderStatus(summary(2,1)).symbol,"✓");assert.equal(senderStatus(summary(2,1)).partial,"2/5 · 1/5");assert.equal(senderStatus(summary(5,2)).symbol,"✓✓");assert.equal(senderStatus(summary(5,2)).readAll,false);assert.equal(senderStatus(summary(5,5)).readAll,true);assert.equal(validSummary(summary(1,2)),false);assert.equal(validSummary(summary(6,5)),false);
 assert.equal(validSummary({...summary(1,1),reactions:[{emoji:"😀",count:2,reacted:true},{emoji:"😀",count:1,reacted:false}]}),false);
});
test("receipt/reaction replay invalidations have no text or inferred receipt state, unread summary exact",()=>{
 const result=acceptedEvents({events:[{type:"receipt.advanced",eventSeq:9,messageIds:[id(1)]},{type:"reaction.changed",eventSeq:10,messageIds:[id(2),id(1)]}],cursor:11,more:false},id(9),8);assert.deepEqual(result.messages,[]);assert.deepEqual(result.statusIDs,[id(1),id(2)]);assert.equal(result.cursor,11);
 assert.throws(()=>acceptedEvents({events:[{type:"receipt.advanced",eventSeq:9,messageIds:["foreign"]}],cursor:9,more:false},id(9),8));
 const counts={channels:[{channelId:id(1),unread:2},{channelId:id(2),unread:0}],unread:2};assert.deepEqual(validatedUnread(counts),counts);assert.equal(validatedUnread({...counts,unread:3}),undefined);assert.equal(validatedUnread({channels:[counts.channels[0],counts.channels[0]],unread:4}),undefined);
});
