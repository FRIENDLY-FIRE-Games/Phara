import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";
const compiled=await build({entryPoints:["src/messenger/message-model.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {prepareMessage,historyPage,acceptedEvents,mergeMessages,prefixHeights,positionAt,visibleRange,messageURL}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const scope="00000000-0000-4000-8000-000000000001",channel="00000000-0000-4000-8000-000000000002";
const text=(value,marks)=>({type:"text",text:value,...(marks?{marks}:{})});const doc=(...content)=>({type:"doc",content});const para=(...content)=>({type:"paragraph",content});
const message=(seq,version=1)=>({id:`00000000-0000-4000-8000-${String(seq).padStart(12,"0")}`,channelId:channel,messageSeq:seq,authorId:7,createdAt:"2026-01-01T10:00:00Z",version,schemaVersion:1,body:doc(para(text(`message ${seq}`))),plainText:`message ${seq}`});
test("same server Markdown schema, stable person and opaque emoji, safe links",()=>{
 const prepared=prepareMessage(doc(para(text("Bold",[{type:"bold"}]),text(" "),{type:"userMention",attrs:{accountId:7,handleSnapshot:"person",serverScope:scope}},text(" :emoji:abcdefghijklmnopqrstuv:"),{type:"hardBreak"},text("safe",[{type:"link",attrs:{href:"https://example.test/",target:null,rel:null}}])),{type:"codeBlock",attrs:{language:null},content:[text("literal :emoji:abcdefghijklmnopqrstuv:")]}),scope);
 assert.equal(prepared.valid,true);assert.match(prepared.text,/@person/);assert.equal(prepared.body.content[0].content.at(-1).marks[0].attrs.href,"https://example.test/");assert.deepEqual(Object.keys(prepared.body.content[0].content.at(-1).marks[0].attrs),["href"]);
 assert.equal(messageURL("https://user:pass@example.test"),undefined);assert.equal(messageURL("javascript:alert(1)"),undefined);assert.equal(messageURL("https://example.test/path"),"https://example.test/path");
});
test("reject document inserts, forged scope, unsafe marks and oversized/empty messages",()=>{
 for(const body of [doc({type:"heading",attrs:{level:1},content:[text("heading")]}),doc({type:"table",content:[]}),doc(para({type:"userMention",attrs:{accountId:7,handleSnapshot:"person",serverScope:channel}})),doc(para(text("bad",[{type:"link",attrs:{href:"javascript:alert(1)"}}]))),doc(para(text("bad",[{type:"code"},{type:"bold"}]))),doc(para(text("x".repeat(4001)))),doc(para(text("  "))),doc(para(text("bad",[{type:"textStyle",attrs:{color:"#fff"}}])))])assert.equal(prepareMessage(body,scope).valid,false);
 assert.equal(prepareMessage(doc(para(text("😀".repeat(4000)))),scope).valid,true);
});
test("history exclusive cursor and event replay validate actual applied payload, do not infer receipt",()=>{
 assert.equal(historyPage({messages:[message(10),message(11)],before:10,serverCursor:20,more:true},channel).before,10);
 assert.throws(()=>historyPage({messages:[message(11),message(10)],serverCursor:20,more:false},channel));
 const events=[{eventSeq:21,type:"message.created",message:message(12)},{eventSeq:24,type:"message.created",message:message(13)}];
 const first=acceptedEvents({events,cursor:26,more:false},channel,20);assert.equal(first.cursor,26);assert.deepEqual(first.messages.map(m=>m.messageSeq),[12,13]);
 assert.deepEqual(acceptedEvents({events,cursor:26,more:false},channel,24).messages,[]);
 assert.throws(()=>acceptedEvents({events,cursor:22,more:false},channel,20));assert.throws(()=>acceptedEvents({events:[],cursor:20,more:true},channel,20));assert.throws(()=>acceptedEvents({events:[{...events[0],message:{...events[0].message,channelId:scope}}],cursor:21,more:false},channel,20));
 const merged=mergeMessages([message(12),message(13)],[message(12,2),message(11),message(12,1)]);assert.deepEqual(merged.map(m=>[m.messageSeq,m.version]),[[11,1],[12,2],[13,1]]);
});
test("virtualized 10k rows, variable-height prefix and anchor lookup are bounded",()=>{
 const keys=Array.from({length:10_000},(_,i)=>String(i)),heights=new Map([["0",20],["1",200],["5000",400]]);const prefix=prefixHeights(keys,heights,80);
 assert.equal(prefix[1],20);assert.equal(prefix[2],220);assert.equal(positionAt(prefix,219),1);assert.equal(positionAt(prefix,220),2);
 const middle=visibleRange(prefix,prefix[5000],700,8);assert.ok(middle.start<5000&&middle.end>5000);assert.ok(middle.end-middle.start<30);assert.equal(visibleRange([0],0,700).end,0);
 const anchor=5000,offset=15;const newer=prefixHeights(["older",...keys],heights,80);assert.equal(newer[anchor+1]+offset,prefix[anchor]+80+offset);
});
