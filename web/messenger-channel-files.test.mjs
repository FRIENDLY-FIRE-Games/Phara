import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/messenger/channel-files.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {decodeChannelFiles,channelFilesPage,sameFilesScope}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const channel={id:id(1),kind:"text",visibility:"private",creatorId:7,version:4,member:true,canManage:true};
const row=(seq,position=1)=>({messageId:id(100+seq),messageSeq:seq,position,attachment:{id:id(1000+seq*4+position),filename:"file.txt",size:1,contentType:"text/plain"}});
const receipt=files=>({channelId:channel.id,channelVersion:channel.version,files});
test("complete scoped files snapshot and actual count, bounded local pagination",()=>{
 const files=Array.from({length:41},(_,i)=>row(41-i));assert.deepEqual(decodeChannelFiles(receipt([]),channel),[]);assert.deepEqual(decodeChannelFiles(receipt(files),channel),files);assert.equal(channelFilesPage(files,0).items.length,20);assert.equal(channelFilesPage(files,1).items.length,20);assert.deepEqual(channelFilesPage(files,2).items,files.slice(40));assert.equal(channelFilesPage(files,99).index,2);assert.equal(channelFilesPage([],99).pages,1);assert.equal(channelFilesPage(files,-1).index,0);assert.equal(channelFilesPage(files,NaN).index,0);
 const max=Array.from({length:256},(_,i)=>row(256-i));assert.equal(decodeChannelFiles(receipt(max),channel).length,256);
});
test("unknown/malformed/stale/foreign or partial-looking data never becomes a count",()=>{
 const a=row(3),b=row(2);for(const malformed of [undefined,null,{}, {...receipt([a]),channelId:id(2)},{...receipt([a]),channelVersion:3},{...receipt([a]),count:1},receipt([a,a]),receipt([b,a]),receipt([{...a,position:5}]),receipt([{...a,threadRootId:"bad"}]),receipt([{...a,attachment:{...a.attachment,data:"secret"}}]),receipt([{...a,attachment:{...a.attachment,filename:"../unsafe"}}]),receipt([{...a,attachment:{...a.attachment,id:id(0),contentType:"text/html"}}]),receipt([{...a,attachment:{...a.attachment,size:0}}]),receipt([{...a,attachment:{...a.attachment,url:"https://evil.invalid"}}]),receipt([{...a},{...b,messageId:a.messageId}]),receipt(Array.from({length:257},(_,i)=>row(257-i)))])assert.equal(decodeChannelFiles(malformed,channel),undefined);
});
test("exact actor, server, epoch and current channel authority only",()=>{
 const scope={channel,accountId:7,serverScope:id(10),epoch:1};assert.equal(sameFilesScope(scope,{...scope,channel:{...channel}}),true);for(const other of [undefined,{...scope,accountId:8},{...scope,serverScope:id(11)},{...scope,epoch:2},{...scope,channel:{...channel,version:5}},{...scope,channel:{...channel,member:false}}])assert.equal(sameFilesScope(scope,other),false);
});
