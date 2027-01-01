import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {fileURLToPath} from "node:url";
const root=fileURLToPath(new URL("./src/messenger/",import.meta.url));
const code=(await build({stdin:{contents:'export {channelMentionContext,prepareCapabilityMessage} from "./channel-mention-client.ts";export {prepareMessage} from "./message-model.ts";',resolveDir:root},bundle:true,format:"esm",write:false})).outputFiles[0].text;
const {channelMentionContext,prepareCapabilityMessage,prepareMessage}=await import("data:text/javascript;base64,"+Buffer.from(code).toString("base64"));
const scope="11111111-1111-1111-1111-111111111111",session={accountId:7,serverScope:scope,platformAdmin:false,capabilities:["channel-mention-send-v1","channel-mention-here-v1"]},channel={id:"22222222-2222-2222-2222-222222222222",kind:"text",visibility:"private",member:true,version:1,creatorId:7,canManage:false};
const body=kind=>({type:"doc",content:[{type:"paragraph",content:[{type:"channelMention",attrs:{kind,serverScope:scope}}]}]});
test("typed mention requires explicit capability current channel and online context",()=>{
 for(const kind of ["all","here"]){
  const typed=body(kind);assert.equal(prepareMessage(typed,scope).valid,false);assert.equal(prepareCapabilityMessage(typed,scope,channelMentionContext(session,channel,1,true)).valid,true);
  for(const c of [channelMentionContext({...session,capabilities:[]},channel,1,true),channelMentionContext(session,{...channel,member:false},1,true),channelMentionContext(session,{...channel,kind:"direct",visibility:"direct"},1,true),channelMentionContext(session,channel,1,false),channelMentionContext(session,channel,1,true,{kind:"forward"})])assert.equal(prepareCapabilityMessage(typed,scope,c).valid,false);
 }
 assert.equal(prepareCapabilityMessage(body("here"),scope,channelMentionContext({...session,capabilities:["channel-mention-send-v1"]},channel,1,true)).valid,false);
 const text={type:"doc",content:[{type:"paragraph",content:[{type:"text",text:"@all @here"}]}]};assert.deepEqual(prepareCapabilityMessage(text,scope,channelMentionContext(session,channel,1,true)).body,text);
});
