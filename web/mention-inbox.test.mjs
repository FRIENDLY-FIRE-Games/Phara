import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const root=fileURLToPath(new URL("./src/messenger/",import.meta.url));
const code=(await build({stdin:{contents:'export * from "./mention-inbox-model.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const {decodeMentionInbox,mentionInboxRoute,mentionRowAvailable}=await import("data:text/javascript;base64,"+Buffer.from(code).toString("base64"));
const scope="11111111-1111-1111-1111-111111111111",channelId="22222222-2222-2222-2222-222222222222",messageId="33333333-3333-3333-3333-333333333333",session={accountId:7,serverScope:scope,platformAdmin:false,capabilities:[]},channel={id:channelId,kind:"text",visibility:"private",member:true,version:2,creatorId:8,canManage:false};
const row={channelId,messageId,channelVersion:2,authorId:8,createdAt:"2027-01-02T00:00:00.001001Z",text:"@all",reasons:1},page={serverScope:scope,accountId:7,rows:[row],more:false};
test("mention inbox requires exact current subject, scope, shape and channel authority",()=>{
 assert.equal(decodeMentionInbox(page,session).rows.length,1);assert.equal(mentionRowAvailable(row,channel),true);
 for(const c of [undefined,{...channel,member:false},{...channel,version:3},{...channel,kind:"direct",visibility:"direct"}])assert.equal(mentionRowAvailable(row,c),false);
 for(const p of [{...page,accountId:8},{...page,serverScope:channelId},{...page,token:"bad"},{...page,rows:[{...row,authorId:7}]},{...page,rows:[{...row,reasons:4}]},{...page,rows:[row,row]},{...page,more:true}])assert.throws(()=>decodeMentionInbox(p,session));
 const before=Date.parse("2027-01-02T00:00:00Z")*1000+1001,cursor={before,id:messageId};assert.equal(mentionInboxRoute(cursor),`/mentions?before=${before}&id=${messageId}`);assert.throws(()=>decodeMentionInbox(page,session,cursor));
 assert.throws(()=>mentionInboxRoute({before:0,id:messageId}));assert.throws(()=>mentionInboxRoute({before,id:"../"}));
});