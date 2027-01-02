import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const result=await build({entryPoints:["src/messenger/discussions.ts"],bundle:true,format:"esm",platform:"node",write:false});
const {decodeDiscussionPage,discussionAvailable,discussionReplyCount}=await import("data:text/javascript;base64,"+Buffer.from(result.outputFiles[0].text).toString("base64"));
const id=n=>"10000000-0000-4000-8000-"+String(n).padStart(12,"0"),row={channelId:id(1),rootId:id(2),rootDeleted:false,authorId:1,rootAt:"2026-12-30T12:00:00Z",text:"A test",replyCount:3,lastAt:"2026-12-31T12:00:00Z",participantIds:[1,2],unread:2,channelVersion:3},page={rows:[row],people:[{accountId:1,displayName:"User",handle:"user"},{accountId:2,displayName:"Other",handle:"other"}],more:false};
test("discussion list validates real participants, reply/unread counts and membership version",()=>{
 assert.deepEqual(decodeDiscussionPage(page),page);
 assert.equal(discussionAvailable(row,{id:id(1),member:true,version:3}),true);
 for(const ch of [undefined,{id:id(1),member:false,version:3},{id:id(1),member:true,version:4},{id:id(3),member:true,version:3}])assert.equal(discussionAvailable(row,ch),false);
 for(const invalid of [{...row,unread:4},{...row,participantIds:[1,1]},{...row,participantIds:[1,2,3,4]},{...row,rootAt:"bad"},{...row,channelVersion:0},{...row,lastAt:undefined}])assert.equal(decodeDiscussionPage({...page,rows:[invalid]}),undefined);
 assert.equal(decodeDiscussionPage({...page,people:[...page.people,{accountId:99,displayName:"Unrequested",handle:"private"}]}),undefined);
 assert.equal(decodeDiscussionPage({...page,rows:[row,row]}),undefined);
});
test("reply totals use natural Russian singular, few and many forms",()=>{
 for(const [count,label] of [[0,"0 ответов"],[1,"1 ответ"],[2,"2 ответа"],[5,"5 ответов"],[11,"11 ответов"],[21,"21 ответ"],[24,"24 ответа"],[101,"101 ответ"]])assert.equal(discussionReplyCount(count),label);
});
test("deleted root is neutral and old context cannot expose author or text",()=>{
 const deleted={channelId:id(1),rootId:id(2),rootDeleted:true,replyCount:1,lastAt:row.lastAt,participantIds:[2],unread:1,channelVersion:3};
 assert.ok(decodeDiscussionPage({rows:[deleted],people:[page.people[1]],more:false}));
 for(const extra of [{authorId:1},{text:"secret"},{rootAt:row.rootAt}])assert.equal(decodeDiscussionPage({rows:[{...deleted,...extra}],people:[],more:false}),undefined);
});
