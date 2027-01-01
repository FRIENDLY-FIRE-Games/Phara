import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/messenger/message-actions.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {validQuote,makeReference,normalizeContext,normalizePins,decodePinList,eligibleTargets}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const id=n=>`00000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const m={id:id(1),channelId:id(2),version:3,plainText:"A🦑éБ"};
test("quote coordinates use canonical code points and exact version; invalid text range rejected",()=>{
 assert.equal(validQuote({start:1,end:2},m.plainText),true);
 assert.equal(validQuote({start:0,end:6},m.plainText),false);
 assert.equal(validQuote({start:2,end:2},m.plainText),false);
 assert.equal(validQuote({start:-1,end:2},m.plainText),false);
 assert.deepEqual(makeReference(m,"quote",{start:1,end:2}),{kind:"quote",channelId:id(2),messageId:id(1),version:3,quote:{start:1,end:2}});
 assert.equal(makeReference(m,"reply",{start:1,end:2}),undefined);
 assert.equal(makeReference({...m,version:0},"forward"),undefined);
 assert.deepEqual(makeReference(m,"forward"),{kind:"forward",channelId:id(2),messageId:id(1),version:3});
});
test("unavailable source always strips origin text, author, channel, IDs, unexpected properties",()=>{
 const response={messageId:m.id,threadCount:2,reference:{unavailable:true,channelName:"private",channelId:id(4),messageId:id(5),authorId:99,text:"secret"}};
 assert.deepEqual(normalizeContext(response,new Set([m.id])),{messageId:m.id,threadCount:2,reference:{unavailable:true}});
 assert.equal(normalizeContext(response,new Set([id(7)])),undefined);
 assert.equal(normalizeContext({...response,threadCount:-1},new Set([m.id])),undefined);
 const allowed={kind:"quote",channelName:"public",channelId:id(2),messageId:id(9),authorId:2,text:"🦑",version:1};
 assert.deepEqual(normalizeContext({messageId:m.id,threadCount:0,reference:allowed},new Set([m.id]))?.reference,allowed);
 assert.deepEqual(normalizeContext({messageId:m.id,threadCount:0,reference:{...allowed,channelId:"https://bad"}},new Set([m.id]))?.reference,{unavailable:true});
});
test("pin compact metadata ignores body/foreign channel and forwarding accepts only distinct membership",()=>{
 const pin={message:{id:m.id,channelId:id(2),plainText:"hello",body:null,authorId:3},pinnedAt:"2026-01-01T10:00:00Z"};
 const older={...pin,message:{...pin.message,id:id(8),plainText:"older"},pinnedAt:"2025-12-31T10:00:00Z"};assert.deepEqual(normalizePins([pin,pin,{...pin,message:{...pin.message,channelId:id(9)}},older],id(2)),[{id:m.id,channelId:id(2),plainText:"hello",pinnedAt:pin.pinnedAt},{id:id(8),channelId:id(2),plainText:"older",pinnedAt:older.pinnedAt}]);
 assert.deepEqual(eligibleTargets([{id:id(2),member:true},{id:id(3),member:false},{id:id(2),member:true},{id:"bad",member:true}]),[{id:id(2),member:true}]);
});

test("pin list only reports empty for a complete authorized empty response",()=>{
 const pin={message:{id:m.id,channelId:id(2),plainText:"hello",body:null},pinnedAt:"2026-01-01T10:00:00Z"};
 assert.deepEqual(decodePinList([],id(2)),[]);assert.equal(decodePinList([pin],id(2))?.length,1);
 for(const malformed of [undefined,null,{},[pin,pin],[{...pin,message:{...pin.message,channelId:id(3)}}],[{...pin,pinnedAt:"bad"}],Array(101).fill(pin)])assert.equal(decodePinList(malformed,id(2)),undefined);
});

test("thread participant metadata accepts only bounded distinct authorized IDs and real latest timestamp",()=>{
 const requested=new Set([m.id]),base={messageId:m.id,threadCount:4,threadLastAt:"2026-01-01T10:00:00Z"};
 assert.deepEqual(normalizeContext({...base,threadParticipantIds:[2,1,4]},requested),{...base,threadParticipantIds:[2,1,4]});
 for(const value of [[2,2],[0],[1,2,3,4],["2"],[NaN],{id:2},[Number.MAX_SAFE_INTEGER+1]])assert.equal(normalizeContext({...base,threadParticipantIds:value},requested)?.threadParticipantIds,undefined);
 assert.equal(normalizeContext({...base,threadCount:1,threadParticipantIds:[1,2]},requested)?.threadParticipantIds,undefined);
 assert.equal(normalizeContext({...base,threadCount:0,threadParticipantIds:[1]},requested)?.threadLastAt,undefined);
 assert.equal(normalizeContext({...base,threadLastAt:"not-a-date"},requested)?.threadLastAt,undefined);
});